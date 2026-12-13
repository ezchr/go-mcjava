// Package limits holds the length and size limits of every codec of each supported Minecraft
// version, as extracted from Mojang's server jar by cmd/limitgen (the tables are
// vNNN/limits_gen.go), compares versions, and gives go-mcjava's readers the limits of the
// client's version (For).
//
// A table maps a codec, by its layout key (the same keys as package layout: a packet's or
// codec's static field, a buffer method, a codec class), to its limits in bytecode order. Each
// limit is a token:
//
//	[r:|w:]Kind(args)[@field]
//
//	Utf(255)            a string of at most 255 UTF-16 units (stringUtf8, readUtf, Utf8String.read)
//	ByteArray(5120)     a byte array of at most 5120 bytes (byteArray, readByteArray); * is the rest of the packet
//	list(256) map(16)   a collection or map of at most 256 entries (list, collection, map); * is none
//	count(16)           a count read or written by hand (ByteBufCodecs.readCount/writeCount)
//	Nbt(2097152,512)    NBT read with that byte quota and depth (NbtAccounter); * is unlimitedHeap
//	FixedByteArray(256) FixedBitSet(20) fixedList(3)   a fixed size, not a maximum
//	VarIntArray(n) Json(n) PublicKey(n) lengthPrefixed(n)   the other limit-taking codecs
//	max(8388608)        a constant a decoder or encoder compares a value against by hand
//
// r: is a limit of the decoder only (a hand-written read), w: of the encoder only; without a
// prefix it is a stream codec's, which both sides use. @field is the field the limit applies to
// when the codec names it (StreamCodec.composite's getters, a putfield after a read, a getfield
// before a write).
//
// The read side (Read) is what a receiver accepts: for a serverbound packet the limit the
// vanilla server enforces, for a clientbound one the vanilla client's.
package limits

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/ezchr/go-mcjava/layout"
)

// Token is one limit of a codec.
type Token struct {
	Side  byte     // 0 (both), 'r' or 'w'
	Kind  string   // Utf, ByteArray, list...
	Args  []string // numbers, "*" for no limit, "?" when not a constant
	Field string
}

func (t Token) String() string {
	s := ""
	if t.Side != 0 {
		s = string(t.Side) + ":"
	}
	s += t.Kind + "(" + strings.Join(t.Args, ",") + ")"
	if t.Field != "" {
		s += "@" + t.Field
	}
	return s
}

// ParseToken parses a token of a signature.
func ParseToken(s string) (Token, error) {
	var t Token
	if len(s) > 2 && (s[0] == 'r' || s[0] == 'w') && s[1] == ':' {
		t.Side, s = s[0], s[2:]
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s, t.Field = s[:i], s[i+1:]
	}
	open := strings.IndexByte(s, '(')
	if open <= 0 || !strings.HasSuffix(s, ")") {
		return t, fmt.Errorf("limits: bad token %q", s)
	}
	t.Kind = s[:open]
	if a := s[open+1 : len(s)-1]; a != "" {
		t.Args = strings.Split(a, ",")
	}
	return t, nil
}

// Parse splits a signature into tokens.
func Parse(sig string) ([]Token, error) {
	var out []Token
	for _, f := range strings.Fields(sig) {
		t, err := ParseToken(f)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// View is the limits one side of a codec checks ('r': the decoder, 'w': the encoder), as
// Kind(args) without field names, so that a codec rewritten from hand-written reads to a stream
// codec of the same limits reads the same.
func View(sig string, side byte) []string {
	ts, _ := Parse(sig)
	var out []string
	for _, t := range ts {
		if t.Side == 0 || t.Side == side {
			t.Side, t.Field = 0, ""
			out = append(out, t.String())
		}
	}
	return out
}

// Table is one version's limits (the vNNN/limits_gen.go of that version).
type Table struct {
	Version  string
	Protocol int
	Sigs     map[string]string // layout key -> tokens
	Consts   map[string]int64  // the jar's named limit constants (Owner.MAX_...)
}

// Value returns the number of a token argument: "*" is no limit (math.MaxInt32, or
// math.MaxInt64 for an NBT quota).
func Value(kind, arg string) (int64, error) {
	if arg == "*" {
		if kind == "Nbt" {
			return math.MaxInt64, nil
		}
		return math.MaxInt32, nil
	}
	return strconv.ParseInt(arg, 10, 64)
}

// Pick returns the limit a selector names in t:
//
//	KEY r:Kind#i         the argument of the i-th Kind token of KEY's read side (w: the write side)
//	KEY r:Kind#i.a       its argument a (Nbt(quota,depth): .1 is the depth)
//	KEY r:Kind@field#i   the i-th Kind token on field
//	const:NAME           a named constant (Table.Consts)
//	SEL | SEL            the first of them t has (a limit a version moved to another codec)
func Pick(t *Table, sel string) (int64, error) {
	var err error
	for _, alt := range strings.Split(sel, "|") {
		var v int64
		if v, err = pick(t, strings.TrimSpace(alt)); err == nil {
			return v, nil
		}
	}
	return 0, err
}

func pick(t *Table, sel string) (int64, error) {
	if name, ok := strings.CutPrefix(sel, "const:"); ok {
		v, ok := t.Consts[name]
		if !ok {
			return 0, fmt.Errorf("limits: %s has no constant %s", t.Version, name)
		}
		return v, nil
	}
	key, spec, ok := strings.Cut(sel, " ")
	if !ok || len(spec) < 3 || spec[1] != ':' {
		return 0, fmt.Errorf("limits: bad selector %q", sel)
	}
	sig, ok := t.Sigs[key]
	if !ok {
		return 0, fmt.Errorf("limits: %s has no limits for %s", t.Version, key)
	}
	kind, rest, _ := strings.Cut(spec[2:], "#")
	kind, field, byField := strings.Cut(kind, "@")
	idx, arg := rest, "0"
	if a, b, ok := strings.Cut(rest, "."); ok {
		idx, arg = a, b
	}
	n, err1 := strconv.Atoi(idx)
	ai, err2 := strconv.Atoi(arg)
	if err1 != nil || err2 != nil {
		return 0, fmt.Errorf("limits: bad selector %q", sel)
	}
	ts, err := Parse(sig)
	if err != nil {
		return 0, err
	}
	for _, tk := range ts {
		if tk.Side != 0 && tk.Side != spec[0] || tk.Kind != kind || byField && tk.Field != field {
			continue
		}
		if n > 0 {
			n--
			continue
		}
		if ai >= len(tk.Args) {
			break
		}
		return Value(kind, tk.Args[ai])
	}
	return 0, fmt.Errorf("limits: %s: %q matches nothing in %q", t.Version, sel, sig)
}

// Change is one codec (or constant) whose limits differ between two versions.
type Change struct {
	Key string // a layout key, or const:NAME
	// What is "changed" (a limit of the decoder or the encoder differs: a value, or a limit
	// added or dropped), "reshaped" (the same limits, on fields added, removed or moved),
	// "added" or "removed" (the codec has limits in one version only).
	What string
	// For "changed": each side's limits only one version has (-[old] +[new]); for "reshaped":
	// the token edits (layout.Hunks). Empty when that side is the same.
	Read, Write string
	Old, New    string // the signatures (or constant values)
}

// distinct is the sorted set of a view's tokens.
func distinct(view []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range view {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// setDiff is "-[a b] +[c]": the tokens only in a, then only in b (both sorted sets).
func setDiff(a, b []string) string {
	in := func(s []string, t string) bool {
		i := sort.SearchStrings(s, t)
		return i < len(s) && s[i] == t
	}
	var del, ins []string
	for _, t := range a {
		if !in(b, t) {
			del = append(del, t)
		}
	}
	for _, t := range b {
		if !in(a, t) {
			ins = append(ins, t)
		}
	}
	var p []string
	if len(del) > 0 {
		p = append(p, "-["+strings.Join(del, " ")+"]")
	}
	if len(ins) > 0 {
		p = append(p, "+["+strings.Join(ins, " ")+"]")
	}
	return strings.Join(p, " ")
}

// Diff lists the codecs whose limits differ between old and new, and the named constants that
// differ, sorted by key.
func Diff(old, new *Table) []Change {
	var out []Change
	for k, n := range new.Sigs {
		o, ok := old.Sigs[k]
		if !ok {
			out = append(out, Change{Key: k, What: "added", New: n})
			continue
		}
		or, nr, ow, nw := View(o, 'r'), View(n, 'r'), View(o, 'w'), View(n, 'w')
		c := Change{Key: k, Old: o, New: n, Read: setDiff(distinct(or), distinct(nr)), Write: setDiff(distinct(ow), distinct(nw)), What: "changed"}
		if c.Read == "" && c.Write == "" {
			c.What = "reshaped"
			c.Read = layout.Hunks(strings.Join(or, " "), strings.Join(nr, " "))
			c.Write = layout.Hunks(strings.Join(ow, " "), strings.Join(nw, " "))
		}
		if c.Read != "" || c.Write != "" {
			out = append(out, c)
		}
	}
	for k, o := range old.Sigs {
		if _, ok := new.Sigs[k]; !ok {
			out = append(out, Change{Key: k, What: "removed", Old: o})
		}
	}
	for k, n := range new.Consts {
		o, ok := old.Consts[k]
		switch {
		case !ok:
			out = append(out, Change{Key: "const:" + k, What: "added", New: fmt.Sprint(n)})
		case o != n:
			out = append(out, Change{Key: "const:" + k, What: "changed", Read: fmt.Sprintf("%d -> %d", o, n), Old: fmt.Sprint(o), New: fmt.Sprint(n)})
		}
	}
	for k, o := range old.Consts {
		if _, ok := new.Consts[k]; !ok {
			out = append(out, Change{Key: "const:" + k, What: "removed", Old: fmt.Sprint(o)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
