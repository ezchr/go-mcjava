package version

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	v776 "github.com/ezchr/go-mcjava/v776"
	v777 "github.com/ezchr/go-mcjava/v777"
	v778 "github.com/ezchr/go-mcjava/v778"
)

const regenerate = "run cmd/renamegen, then cmd/remapgen (README, Generators)"

// decided is cmd/renamegen's output for one older version (vNNN/fallback_gen.go).
type decided struct {
	v           *Version
	fallbacks   map[string]map[string]fallbackEntry
	dropped     map[string]map[string]string
	droppedRegs map[string]string
	packets     []droppedPacket
}

type fallbackEntry struct{ Entry, Source string }

type droppedPacket struct {
	Phase, Direction, Name string
	ID                     int32
	Reason                 string
}

func newDecided[F ~struct{ Entry, Source string }, P ~struct {
	Phase, Direction, Name string
	ID                     int32
	Reason                 string
}](v *Version, f map[string]map[string]F, dropped map[string]map[string]string, regs map[string]string, packets []P) decided {
	d := decided{v: v, fallbacks: map[string]map[string]fallbackEntry{}, dropped: dropped, droppedRegs: regs}
	for reg, m := range f {
		d.fallbacks[reg] = map[string]fallbackEntry{}
		for e, fb := range m {
			d.fallbacks[reg][e] = fallbackEntry(fb)
		}
	}
	for _, p := range packets {
		d.packets = append(d.packets, droppedPacket(p))
	}
	return d
}

func older() []decided {
	return []decided{
		newDecided(V777, v777.Fallbacks(), v777.Dropped(), v777.DroppedRegistries(), v777.DroppedPackets()),
		newDecided(V776, v776.Fallbacks(), v776.Dropped(), v776.DroppedRegistries(), v776.DroppedPackets()),
	}
}

// TestStandIns fails when a newest-version entry an older version lacks has neither a stand-in
// nor a reason to drop it, when the remap tables don't follow the decisions, and when a decision
// is about an entry that is no longer new.
func TestStandIns(t *testing.T) {
	for _, d := range older() {
		v := d.v
		// check compares this version's id for a newest entry with what renamegen decided.
		check := func(reg, name string, got int32, oldID func(string) (int32, bool)) {
			if id, ok := oldID(name); ok {
				if got != id {
					t.Errorf("%s %s %s: mapped to %d, want %d (the same name)", v.Name, reg, name, got, id)
				}
				return
			}
			if fb, ok := d.fallbacks[reg][name]; ok {
				id, ok := oldID(fb.Entry)
				switch {
				case !ok:
					t.Errorf("%s %s %s: the stand-in %s is not in %s: %s", v.Name, reg, name, fb.Entry, v.Name, regenerate)
				case got != id:
					t.Errorf("%s %s %s: mapped to %d, not to its stand-in %s (%d): %s", v.Name, reg, name, got, fb.Entry, id, regenerate)
				}
				return
			}
			if _, ok := d.dropped[reg][name]; ok {
				if got != -1 {
					t.Errorf("%s %s %s: dropped, but mapped to %d: %s", v.Name, reg, name, got, regenerate)
				}
				return
			}
			t.Errorf("%s %s %s: %s has neither the entry nor a stand-in nor a reason to drop it: %s, and decide it in version/fallback_overrides.json if it asks", v.Name, reg, name, v.Name, regenerate)
		}

		// Built-in registries with names in the vNNN packages.
		for reg, entries := range v778.Builtin {
			old, ok := v.builtinIDs[reg]
			if !ok {
				t.Errorf("%s: no names of built-in registry %s", v.Name, reg)
				continue
			}
			for name, nid := range entries {
				check(reg, name, v.Builtin(reg, nid), func(n string) (int32, bool) { id, ok := old[n]; return id, ok })
			}
		}
		// The other built-in registries (no names here): every -1 is a dropped entry.
		for reg, table := range v.builtin {
			if _, ok := v778.Builtin[reg]; ok {
				continue
			}
			none := 0
			for _, id := range table {
				if id < 0 {
					none++
				}
			}
			switch {
			case d.droppedRegs[reg] != "":
				if none != len(table) {
					t.Errorf("%s %s: %s lacks the registry, yet %d ids map: %s", v.Name, reg, v.Name, len(table)-none, regenerate)
				}
			case none != len(d.dropped[reg]):
				t.Errorf("%s %s: %d ids map to -1, %d entries are dropped: %s", v.Name, reg, none, len(d.dropped[reg]), regenerate)
			}
		}
		for reg := range d.droppedRegs {
			if _, ok := v.builtin[reg]; ok {
				continue
			}
			if _, ok := v778.Registries[reg]; !ok {
				t.Errorf("%s %s: dropped registry the newest version has neither built in nor synced: %s", v.Name, reg, regenerate)
			}
		}

		// Registries sent in configuration.
		for reg, entries := range v778.Registries {
			var oldID func(string) (int32, bool)
			switch {
			case v.registries[reg] != nil:
				oldID = func(n string) (int32, bool) { id := v.RegistryID(reg, n); return id, id >= 0 }
			case v.syncedBuiltin[reg] != nil:
				oldID = func(n string) (int32, bool) { id, ok := v.syncedBuiltin[reg][n]; return id, ok }
			default:
				if d.droppedRegs[reg] == "" {
					t.Errorf("%s: %s lacks synced registry %s, and renamegen gives no reason: %s", v.Name, v.Name, reg, regenerate)
				}
				for i := range entries {
					if got := v.Synced(reg, int32(i)); got != -1 {
						t.Errorf("%s %s %s: mapped to %d in a registry the version lacks", v.Name, reg, entries[i], got)
					}
				}
				continue
			}
			for i, name := range entries {
				check(reg, name, v.Synced(reg, int32(i)), oldID)
			}
		}

		// Decisions about entries that are not new (any more).
		for _, m := range []map[string][]string{keysOf(d.fallbacks), keysOf(d.dropped)} {
			for reg, names := range m {
				if !named(reg) {
					if _, ok := v.builtin[reg]; !ok {
						t.Errorf("%s %s: decisions for a registry %s doesn't have: %s", v.Name, reg, Newest.Name, regenerate)
					}
					continue
				}
				for _, e := range names {
					if !Newest.has(reg, e) {
						t.Errorf("%s %s %s: decided, but %s has no such entry: %s", v.Name, reg, e, Newest.Name, regenerate)
					}
					if v.has(reg, e) {
						t.Errorf("%s %s %s: decided, but %s has the entry: %s", v.Name, reg, e, v.Name, regenerate)
					}
				}
			}
		}
		if len(d.dropped["minecraft:block"]) > 0 {
			t.Errorf("%s: blocks dropped (a chunk needs a state in their place): %v", v.Name, d.dropped["minecraft:block"])
		}

		// Block states: every newest state has one of this version, and only air is air.
		if len(v.blocks) != Newest.BlockStates {
			t.Errorf("%s: %d block states in the table, the newest version has %d: run cmd/remapgen", v.Name, len(v.blocks), Newest.BlockStates)
		}
		for s, o := range v.blocks {
			if o < 0 || int(o) >= v.BlockStates || (s > 0 && o == 0) {
				t.Errorf("%s: block state %d maps to %d", v.Name, s, o)
			}
		}

		// Packets: every packet the remap drops is listed with how it is handled, and nothing else.
		listed := map[string]bool{}
		for _, p := range d.packets {
			listed[p.Phase+"/"+p.Direction+"/"+itoa(p.ID)] = true
		}
		for _, ph := range []struct {
			phase  string
			cb, sb []int32
		}{{"configuration", v.cbConfig, v.sbConfig}, {"play", v.cbPlay, v.sbPlay}} {
			for dir, table := range map[string][]int32{"clientbound": ph.cb, "serverbound": ph.sb} {
				for id, o := range table {
					key := ph.phase + "/" + dir + "/" + itoa(int32(id))
					if o < 0 && !listed[key] {
						t.Errorf("%s: %s packet %#x is dropped without a reason: %s", v.Name, key, id, regenerate)
					}
					if o >= 0 && listed[key] {
						t.Errorf("%s: %s packet %#x is listed as dropped but maps to %#x: %s", v.Name, key, id, o, regenerate)
					}
				}
			}
		}
	}
}

func keysOf[V any](m map[string]map[string]V) map[string][]string {
	out := map[string][]string{}
	for reg, es := range m {
		for e := range es {
			out[reg] = append(out[reg], e)
		}
	}
	return out
}

func itoa(i int32) string { return strconv.Itoa(int(i)) }

// named reports whether the vNNN packages have the entry names of a registry (the others are
// built-in registries only cmd/remapgen sees by name).
func named(reg string) bool {
	_, b := v778.Builtin[reg]
	_, s := v778.Registries[reg]
	return b || s
}

// has reports whether d's version has a newest-version entry. Without names, an entry renamegen
// made no decision about is one the version has.
func (d decided) has(reg, entry string) bool {
	if named(reg) {
		return d.v.has(reg, entry)
	}
	_, f := d.fallbacks[reg][entry]
	_, x := d.dropped[reg][entry]
	return !f && !x
}

// overrideFile is version/fallback_overrides.json (cmd/renamegen reads it; see there).
type overrideFile struct {
	Comment    []string            `json:"_comment"`
	Materials  map[string][]string `json:"materials"`
	Registries map[string]struct {
		Drop string `json:"drop"`
	} `json:"registries"`
	Entries map[string]map[string]struct {
		Use     []string `json:"use"`
		Drop    string   `json:"drop"`
		Why     string   `json:"why"`
		Open    string   `json:"open"`
		Decided string   `json:"decided"`
	} `json:"entries"`
	Packets map[string]string `json:"packets"`
}

// TestOverridesNotStale fails when version/fallback_overrides.json holds a decision nothing needs
// any more (the entry is gone, or every supported version has it), or one the generated files
// don't follow.
func TestOverridesNotStale(t *testing.T) {
	b, err := os.ReadFile("fallback_overrides.json")
	if err != nil {
		t.Fatal(err)
	}
	var ov overrideFile
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ov); err != nil {
		t.Fatal(err)
	}
	all := older()

	// newestEntries lists a registry's entries in the newest version.
	newestEntries := func(reg string) []string {
		if m, ok := v778.Builtin[reg]; ok {
			var out []string
			for e := range m {
				out = append(out, e)
			}
			return out
		}
		if l, ok := v778.Registries[reg]; ok {
			return l
		}
		// A built-in registry without names here: the entries some older version decided.
		seen := map[string]bool{}
		var out []string
		for _, d := range all {
			for _, m := range []map[string][]string{keysOf(d.fallbacks), keysOf(d.dropped)} {
				for _, e := range m[reg] {
					if !seen[e] {
						seen[e] = true
						out = append(out, e)
					}
				}
			}
		}
		return out
	}
	// match returns the override key that decides entry (the exact one, else the longest
	// pattern) and the text the '*' stands for.
	match := func(reg, entry string) (key, wild string) {
		if _, ok := ov.Entries[reg][entry]; ok {
			return entry, ""
		}
		for k := range ov.Entries[reg] {
			i := strings.IndexByte(k, '*')
			if i < 0 {
				continue
			}
			pre, suf := k[:i], k[i+1:]
			if len(entry) >= len(pre)+len(suf) && strings.HasPrefix(entry, pre) && strings.HasSuffix(entry, suf) {
				if len(k) > len(key) || (len(k) == len(key) && k < key) {
					key, wild = k, entry[len(pre):len(entry)-len(suf)]
				}
			}
		}
		return key, wild
	}

	used := map[string]bool{}
	for reg, m := range ov.Entries {
		for key, o := range m {
			if (len(o.Use) == 0) == (o.Drop == "") {
				t.Errorf("override %s %s: give exactly one of use and drop", reg, key)
			}
			if o.Open != "" && o.Decided != "" {
				t.Errorf("override %s %s: open and decided at once", reg, key)
			}
			if !strings.Contains(key, "*") && !contains(newestEntries(reg), key) {
				t.Errorf("override %s %s: stale, %s has no such entry (or no older version lacks it)", reg, key, Newest.Name)
			}
		}
	}
	for reg := range ov.Entries {
		for _, e := range newestEntries(reg) {
			key, wild := match(reg, e)
			if key == "" {
				continue
			}
			o := ov.Entries[reg][key]
			for _, d := range all {
				if d.has(reg, e) || d.droppedRegs[reg] != "" {
					continue // it has the entry, or lacks the whole registry
				}
				used[reg+"|"+key] = true
				if o.Drop != "" {
					if why, ok := d.dropped[reg][e]; !ok || !strings.HasPrefix(why, "override: ") {
						t.Errorf("override %s %s (%s): %s doesn't drop it by the override: %s", reg, key, e, d.v.Name, regenerate)
					}
					continue
				}
				fb, ok := d.fallbacks[reg][e]
				if !ok || fb.Source != "override" {
					t.Errorf("override %s %s (%s): %s doesn't use the override (%+v): %s", reg, key, e, d.v.Name, fb, regenerate)
					continue
				}
				// The first stand-in the version has, or has a stand-in for, is the one.
				want := ""
				for _, u := range o.Use {
					u = strings.Replace(u, "*", wild, 1)
					if f, ok := d.fallbacks[reg][u]; ok {
						want = f.Entry
					} else if d.has(reg, u) {
						want = u
					}
					if want != "" {
						break
					}
				}
				if fb.Entry != want {
					t.Errorf("override %s %s (%s): %s gets %s, the override says %s: %s", reg, key, e, d.v.Name, fb.Entry, want, regenerate)
				}
			}
		}
	}
	for reg, m := range ov.Entries {
		for key := range m {
			if !used[reg+"|"+key] {
				t.Errorf("override %s %s: stale, no entry of %s that an older version lacks uses it", reg, key, Newest.Name)
			}
		}
	}

	// Registry policies: the registry exists and some entry was dropped by it.
	for reg := range ov.Registries {
		ok := false
		for _, d := range all {
			for _, why := range d.dropped[reg] {
				ok = ok || strings.HasPrefix(why, "registry: ")
			}
		}
		if !ok {
			t.Errorf("registry policy %s: stale, no entry relies on it", reg)
		}
	}

	// Materials: some new entry has the word.
	for m := range ov.Materials {
		ok := false
		for _, d := range all {
			for _, es := range keysOf(d.fallbacks) {
				for _, e := range es {
					_, path, _ := strings.Cut(e, ":")
					ok = ok || contains(strings.Split(path, "_"), m)
				}
			}
		}
		if !ok {
			t.Errorf("material %s: stale, no new entry has the word", m)
		}
	}

	// Packets: each is listed by some version with the override's text, and every listed one has one.
	for key, why := range ov.Packets {
		ok := false
		for _, d := range all {
			for _, p := range d.packets {
				if p.Phase+"/"+p.Direction+"/"+p.Name == key {
					ok = true
					if p.Reason != why {
						t.Errorf("packet %s: %s says %q: %s", key, d.v.Name, p.Reason, regenerate)
					}
				}
			}
		}
		if !ok {
			t.Errorf("packet %s: stale, every older version has it", key)
		}
	}
	for _, d := range all {
		for _, p := range d.packets {
			if _, ok := ov.Packets[p.Phase+"/"+p.Direction+"/"+p.Name]; !ok {
				t.Errorf("%s: packet %s/%s/%s has no entry in version/fallback_overrides.json", d.v.Name, p.Phase, p.Direction, p.Name)
			}
		}
	}
}

func contains(s []string, x string) bool {
	for _, e := range s {
		if e == x {
			return true
		}
	}
	return false
}

// TestOpenDecisions lists the stand-ins the owner has not confirmed yet.
func TestOpenDecisions(t *testing.T) {
	b, err := os.ReadFile("fallback_overrides.json")
	if err != nil {
		t.Fatal(err)
	}
	var ov overrideFile
	if err := json.Unmarshal(b, &ov); err != nil {
		t.Fatal(err)
	}
	var open []string
	for reg, m := range ov.Entries {
		for key, o := range m {
			if o.Open != "" {
				open = append(open, reg+" "+key+": "+o.Open)
			}
		}
	}
	sort.Strings(open)
	for _, o := range open {
		t.Log("open: " + o)
	}
	t.Logf("%d open decisions", len(open))
}
