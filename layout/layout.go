// Package layout holds the wire shape of every packet and stream codec of a Minecraft version, as
// extracted from Mojang's server jar by cmd/layoutgen, and compares two versions. The signature
// files live next to the generated ids (v778/layout_gen.json and so on). The test in this
// package fails when a codec differs between two supported versions and go-mcjava has not
// registered how it handles that (see Handled).
package layout

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// File is one version's signatures.
type File struct {
	Version  string            `json:"version"`
	Protocol int               `json:"protocol"`
	Entries  map[string]*Entry `json:"entries"`
}

// Entry is the signature of one codec.
//
// Kind is "packet" (a packet's STREAM_CODEC), "codec" (any other static field built from stream
// codecs: ItemStack.STREAM_CODEC, DataComponents.FOOD, ParticleTypes.DUST...), "method" (a buffer
// writer of another class that a codec calls, or that a packet runs when it is built: chunk
// sections, palettes), "class" (a named StreamCodec class), "enum" (an enum sent by ordinal: its
// constants in order) or "shape" (a class whose numbers decide a layout, such as the chunk
// palette strategies: its constants and calls).
//
// Sig is the normalized wire shape, space-separated tokens in bytecode order (write side only):
//
//	VarInt Utf Float ...     a primitive, written by hand (buf.writeVarInt) or by ByteBufCodecs.VAR_INT
//	BlockPos UUID Identifier the same for these common types
//	optional list map idmap  ByteBufCodecs.optional / writeNullable, list / writeCollection, map,
//	                         and an enum or id map sent as a VarInt
//	codec:Owner.FIELD        a reference to another stream codec (an entry when it is in net.minecraft)
//	fn:Owner.method          any other codec factory or combinator (ByteBufCodecs.registry...)
//	call:Owner.method(...)   a call into another class's buffer writer (an entry of kind "method")
//	class:Owner              a StreamCodec class instantiated (an entry of kind "class")
//	buf:writeX               a buffer write with no primitive token
//	reg:NAME                 a registry key (Registries.NAME), as in ByteBufCodecs.registry(...)
//
// Lambdas, anonymous classes and the codec's own class's methods are inlined, so a signature does
// not depend on javac's numbering; combinators that do not change the bytes (composite, map, of)
// are left out.
type Entry struct {
	Kind  string `json:"kind"`
	Phase string `json:"phase,omitempty"` // packets: play, configuration, common, login...
	Dir   string `json:"dir,omitempty"`   // packets: clientbound or serverbound
	Sig   string `json:"sig"`
}

// Load reads a signature file.
func Load(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &f, nil
}

// Write writes f with one entry per line, sorted, so the files diff well in git.
func (f *File) Write(path string) error {
	var sb strings.Builder
	fmt.Fprintf(&sb, "{\"version\":%q,\"protocol\":%d,\"entries\":{\n", f.Version, f.Protocol)
	keys := make([]string, 0, len(f.Entries))
	for k := range f.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		kb, _ := json.Marshal(k)
		eb, _ := json.Marshal(f.Entries[k])
		sb.Write(kb)
		sb.WriteByte(':')
		sb.Write(eb)
		if i < len(keys)-1 {
			sb.WriteByte(',')
		}
		sb.WriteByte('\n')
	}
	sb.WriteString("}}\n")
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

// Change is one codec that differs between two versions.
type Change struct {
	Key   string
	Kind  string // of the newer entry, or the older one when removed
	Phase string
	Dir   string
	What  string // "changed", "added" or "removed"
	Hunks string // for "changed": the token edits, e.g. "-[buf:writeLong] +[codec:X]"
}

// Diff lists the entries that differ between old and new, packets first, then by key.
func Diff(old, new *File) []Change {
	var out []Change
	for k, n := range new.Entries {
		o, ok := old.Entries[k]
		switch {
		case !ok:
			out = append(out, Change{Key: k, Kind: n.Kind, Phase: n.Phase, Dir: n.Dir, What: "added"})
		case o.Sig != n.Sig:
			out = append(out, Change{Key: k, Kind: n.Kind, Phase: n.Phase, Dir: n.Dir, What: "changed", Hunks: Hunks(o.Sig, n.Sig)})
		}
	}
	for k, o := range old.Entries {
		if _, ok := new.Entries[k]; !ok {
			out = append(out, Change{Key: k, Kind: o.Kind, Phase: o.Phase, Dir: o.Dir, What: "removed"})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		pi, pj := out[i].Kind == "packet", out[j].Kind == "packet"
		if pi != pj {
			return pi
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// Hunks returns the token edits that turn a into b (longest common subsequence), with one token
// of context on each side of an edit.
func Hunks(a, b string) string {
	x, y := strings.Fields(a), strings.Fields(b)
	n, m := len(x), len(y)
	l := make([][]int, n+1)
	for i := range l {
		l[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if x[i] == y[j] {
				l[i][j] = l[i+1][j+1] + 1
			} else {
				l[i][j] = max(l[i+1][j], l[i][j+1])
			}
		}
	}
	var parts []string
	var del, ins []string
	last := ""
	flush := func(next string) {
		if len(del) == 0 && len(ins) == 0 {
			return
		}
		var s []string
		if last != "" {
			s = append(s, "after "+last+":")
		}
		if len(del) > 0 {
			s = append(s, "-["+strings.Join(del, " ")+"]")
		}
		if len(ins) > 0 {
			s = append(s, "+["+strings.Join(ins, " ")+"]")
		}
		if next != "" {
			s = append(s, "(before "+next+")")
		}
		parts = append(parts, strings.Join(s, " "))
		del, ins = nil, nil
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && x[i] == y[j]:
			flush(x[i])
			last = x[i]
			i++
			j++
		case j < m && (i == n || l[i][j+1] >= l[i+1][j]):
			ins = append(ins, y[j])
			j++
		default:
			del = append(del, x[i])
			i++
		}
	}
	flush("")
	return strings.Join(parts, "; ")
}
