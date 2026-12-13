package main

import (
	"fmt"
	"sort"
	"strings"
)

// decision is what an older version gets in place of a newest-version entry it lacks.
type decision struct {
	Registry, Entry string
	Target          string // the older version's entry; "" when the entry is dropped (-1)
	Source          string // datafixer, override, registry, rename or family
	Why             string
	Open            string // a proposal waiting for the owner: the question
	Key             string // the override entry that decided it (an entry or a pattern)
	Err             string // undecided
}

const (
	srcDataFixer = "datafixer"
	srcOverride  = "override"
	srcRegistry  = "registry"
	srcRename    = "rename"
	srcFamily    = "family"
)

type gen struct {
	all     []*version // oldest first
	newest  *version
	ov      *overrides
	df      []dfRename
	dfFinal map[string]map[string]string // registry -> old name -> name after every later rename
	guesses map[string]map[string]map[string]*renameGuess
	memo    map[string]*decision
	busy    map[string]bool
	used    map[string]bool // overrides that decided something: "registry|entry"
}

func newGen(all []*version, ov *overrides, df []dfRename) *gen {
	g := &gen{all: all, newest: all[len(all)-1], ov: ov, df: df,
		dfFinal: map[string]map[string]string{}, guesses: map[string]map[string]map[string]*renameGuess{},
		memo: map[string]*decision{}, busy: map[string]bool{}, used: map[string]bool{}}
	sorted := append([]dfRename(nil), df...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Version < sorted[j].Version })
	next := map[string]map[string]string{}
	for _, r := range sorted {
		if r.Registry == "" {
			continue
		}
		if next[r.Registry] == nil {
			next[r.Registry] = map[string]string{}
		}
		next[r.Registry][r.From] = r.To
	}
	for reg, m := range next {
		g.dfFinal[reg] = map[string]string{}
		for from := range m {
			to, seen := from, map[string]bool{}
			for {
				n, ok := m[to]
				if !ok || seen[n] {
					break
				}
				seen[to] = true
				to = n
			}
			g.dfFinal[reg][from] = to
		}
	}
	return g
}

// dataFixerSource is the older version's entry that Mojang's DataFixers rename into entry.
func (g *gen) dataFixerSource(reg, entry string, old *version) (string, *dfRename) {
	var hits []string
	for from, to := range g.dfFinal[reg] {
		if to == entry && old.hasEntry(reg, from) && !g.newest.hasEntry(reg, from) {
			hits = append(hits, from)
		}
	}
	if len(hits) == 0 {
		return "", nil
	}
	sort.Strings(hits)
	for i := range g.df {
		if g.df[i].Registry == reg && g.df[i].From == hits[0] {
			return hits[0], &g.df[i]
		}
	}
	return hits[0], nil
}

// decide is what old gets in place of entry, a newest-version entry of reg that old lacks.
func (g *gen) decide(reg, entry string, old *version) *decision {
	key := old.Pkg + "|" + reg + "|" + entry
	if d, ok := g.memo[key]; ok {
		return d
	}
	if g.busy[key] {
		return &decision{Registry: reg, Entry: entry, Err: "fallback cycle"}
	}
	g.busy[key] = true
	d := g.decideUncached(reg, entry, old)
	delete(g.busy, key)
	g.memo[key] = d
	return d
}

func (g *gen) decideUncached(reg, entry string, old *version) *decision {
	d := &decision{Registry: reg, Entry: entry}
	// 1. Mojang's own rename.
	if from, r := g.dataFixerSource(reg, entry, old); from != "" {
		d.Target, d.Source = from, srcDataFixer
		if r != nil {
			d.Why = fmt.Sprintf("%s at data version %d (%q)", r.Fix, r.Version, r.Desc)
		}
		if err := g.accept(reg, entry, from, old); err != "" {
			d.Target, d.Err = "", err
		}
		return d
	}
	// 2. The override file.
	if ov, key, ok := g.override(reg, entry); ok {
		g.used[reg+"|"+key] = true
		d.Source, d.Open, d.Key = srcOverride, ov.Open, key
		decided := ""
		if ov.Decided != "" {
			decided = " (decided: " + ov.Decided + ")"
		}
		if ov.Drop != "" {
			d.Why = ov.Drop + decided
			if reg == "minecraft:block" {
				d.Err = "a block can't be dropped: a chunk needs a state in its place"
			}
			return d
		}
		d.Why = ov.Why + decided
		for _, c := range ov.Use {
			t := g.resolve(reg, c, old)
			if t == "" {
				continue
			}
			if err := g.accept(reg, entry, t, old); err != "" {
				d.Err = fmt.Sprintf("override %s: %s", c, err)
				return d
			}
			d.Target = t
			if t != c {
				d.Why = strings.TrimSpace(d.Why + fmt.Sprintf(" (%s via %s's stand-in)", t, c))
			}
			return d
		}
		d.Err = fmt.Sprintf("override: none of %v exists in %s or has a stand-in there", ov.Use, old.Name)
		return d
	}
	// 3. A registry that is not sent.
	if p, ok := g.ov.Registries[reg]; ok {
		d.Source, d.Why = srcRegistry, p.Drop
		return d
	}
	// 4. The family heuristic.
	for _, c := range g.family(reg, entry, old) {
		t := g.resolve(reg, c.name, old)
		if t == "" || g.accept(reg, entry, t, old) != "" {
			continue
		}
		d.Target, d.Source, d.Why = t, c.source, c.why
		if t != c.name {
			d.Why += fmt.Sprintf(" (%s via %s's stand-in)", t, c.name)
		}
		return d
	}
	if reg == "minecraft:sound_event" {
		d.Source, d.Why = srcFamily, "no counterpart: older clients have no such sound, and the stand-ins they get make none"
		return d
	}
	d.Err = "no fallback: add it to version/fallback_overrides.json"
	return d
}

// override is the override file's decision for entry: its own, else the most specific pattern
// ("minecraft:*_wool_slab") that matches it, with the "*" of the stand-ins filled in.
func (g *gen) override(reg, entry string) (entryOverride, string, bool) {
	if ov, ok := g.ov.Entries[reg][entry]; ok {
		return ov, entry, true
	}
	best, wild := "", ""
	for key := range g.ov.Entries[reg] {
		i := strings.IndexByte(key, '*')
		if i < 0 {
			continue
		}
		pre, suf := key[:i], key[i+1:]
		if len(entry) >= len(pre)+len(suf) && strings.HasPrefix(entry, pre) && strings.HasSuffix(entry, suf) {
			if len(key) > len(best) || (len(key) == len(best) && key < best) {
				best, wild = key, entry[len(pre):len(entry)-len(suf)]
			}
		}
	}
	if best == "" {
		return entryOverride{}, "", false
	}
	ov := g.ov.Entries[reg][best]
	use := make([]string, len(ov.Use))
	for i, u := range ov.Use {
		use[i] = strings.Replace(u, "*", wild, 1)
	}
	ov.Use = use
	return ov, best, true
}

// resolve is the older version's entry for name: name itself, or its stand-in when name is
// newer content. "" when there is none.
func (g *gen) resolve(reg, name string, old *version) string {
	if old.hasEntry(reg, name) {
		return name
	}
	if g.newest.hasEntry(reg, name) {
		if d := g.decide(reg, name, old); d.Err == "" {
			return d.Target
		}
	}
	return ""
}

// accept checks a stand-in: not air for a block, the same option layout for a particle.
func (g *gen) accept(reg, entry, target string, old *version) string {
	switch reg {
	case "minecraft:block":
		switch target {
		case "minecraft:air", "minecraft:cave_air", "minecraft:void_air":
			return "a block never falls back to air"
		}
	case "minecraft:particle_type":
		ns, ok1 := g.newest.particles[entry]
		os, ok2 := old.particles[target]
		if ok1 && ok2 && ns != os {
			return fmt.Sprintf("%s's options (%q) differ from %s's (%q)", entry, ns, target, os)
		}
	}
	return ""
}

type cand struct{ name, source, why string }

// heuristic lists the registries the family heuristic may choose stand-ins in. The others carry
// a value whose layout is tied to the entry (data components, command parsers, menus...): a
// stand-in there needs a decision in the override file.
var heuristic = map[string]bool{
	"minecraft:item": true, "minecraft:block": true, "minecraft:sound_event": true,
	"minecraft:custom_stat": true, "minecraft:particle_type": true, "minecraft:entity_type": true,
	"minecraft:potion": true, "minecraft:mob_effect": true, "minecraft:jukebox_song": true,
}

var colours = []string{"light_blue", "light_gray", "white", "orange", "magenta", "yellow", "lime", "pink",
	"gray", "cyan", "purple", "blue", "brown", "green", "red", "black"}

func splitNS(name string) (ns, path string) {
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return name[:i], name[i+1:]
	}
	return "minecraft", name
}

// stripColour returns path without a leading dye colour, and the colour.
func stripColour(path string) (string, string) {
	for _, c := range colours {
		if strings.HasPrefix(path, c+"_") {
			return path[len(c)+1:], c
		}
	}
	return path, ""
}

// alias is a name with one material word replaced.
type alias struct{ name, why string }

// aliases returns path with one material word replaced by each of its stand-ins.
func (g *gen) aliases(path string) []alias {
	toks := strings.Split(path, "_")
	var out []alias
	for i, t := range toks {
		for _, alt := range g.ov.Materials[t] {
			n := append(append(append([]string(nil), toks[:i]...), alt), toks[i+1:]...)
			out = append(out, alias{strings.Join(n, "_"), "material " + t + " -> " + alt})
		}
	}
	return out
}

// deletions returns path with one word left out, left to right.
func deletions(path string) []string {
	toks := strings.Split(path, "_")
	if len(toks) < 2 {
		return nil
	}
	var out []string
	for i := range toks {
		n := append(append([]string(nil), toks[:i]...), toks[i+1:]...)
		out = append(out, strings.Join(n, "_"))
	}
	return out
}

// family lists stand-in candidates for entry, best first.
func (g *gen) family(reg, entry string, old *version) []cand {
	if !heuristic[reg] {
		return nil
	}
	var out []cand
	add := func(name, why string) {
		if name != "" && name != entry {
			out = append(out, cand{name, srcFamily, why})
		}
	}
	if gs := g.guess(old, reg, entry); gs != nil && gs.Likely {
		out = append(out, cand{gs.From, srcRename, "likely rename: " + gs.Evidence})
	}
	ns, path := splitNS(entry)
	id := func(p string) string { return ns + ":" + p }
	switch reg {
	case "minecraft:sound_event":
		out = append(out, g.soundCands(path, old)...)
		return out
	case "minecraft:entity_type":
		for _, a := range g.aliases(path) {
			add(id(a.name), a.why)
		}
		out = append(out, g.entityCands(entry, old)...)
		return out
	case "minecraft:item":
		if strings.HasSuffix(path, "_spawn_egg") {
			if t := g.resolve("minecraft:entity_type", id(strings.TrimSuffix(path, "_spawn_egg")), old); t != "" {
				_, tp := splitNS(t)
				add(id(tp+"_spawn_egg"), "the spawn egg of the entity's stand-in")
			}
		}
		if g.newest.hasEntry("minecraft:block", entry) {
			if t := g.resolve("minecraft:block", entry, old); t != "" && old.hasEntry(reg, t) {
				add(t, "the block's stand-in")
			}
		}
		for _, s := range []string{"_slab", "_stairs", "_wall"} {
			if strings.HasSuffix(path, s) {
				add(id(strings.TrimSuffix(path, s)), "the full block of the "+s[1:])
			}
		}
	case "minecraft:jukebox_song":
		if t := g.resolve("minecraft:item", id("music_disc_"+path), old); strings.HasPrefix(t, "minecraft:music_disc_") {
			add(id(strings.TrimPrefix(t, "minecraft:music_disc_")), "the song of the disc's stand-in")
		}
	case "minecraft:potion":
		for _, p := range []string{"long_", "strong_"} {
			if strings.HasPrefix(path, p) {
				if t := g.resolve(reg, id(strings.TrimPrefix(path, p)), old); t != "" {
					_, tp := splitNS(t)
					add(id(p+tp), "the "+strings.TrimSuffix(p, "_")+" form of the base potion's stand-in")
					add(t, "the base potion's stand-in")
				}
			}
		}
	}
	base, colour := stripColour(path)
	if colour != "" {
		add(id(base), "the same without the colour")
	}
	for _, p := range []string{path, base} {
		for _, a := range g.aliases(p) {
			add(id(a.name), a.why)
		}
	}
	if reg == "minecraft:block" {
		out = append(out, g.blockShapeCands(entry, old)...)
		return out
	}
	if reg == "minecraft:particle_type" {
		out = append(out, g.particleCands(entry, old)...)
	}
	for _, p := range deletions(path) {
		add(id(p), "the same without one word")
	}
	return out
}

// blockShapeCands: an older block with the same properties and the same last word (slab,
// stairs, wall, leaves...) that shares another word of the name, so the client predicts the
// same collisions.
func (g *gen) blockShapeCands(entry string, old *version) []cand {
	nb, ok := g.newest.blocks[entry]
	if !ok {
		return nil
	}
	_, path := splitNS(entry)
	toks := strings.Split(path, "_")
	shape := toks[len(toks)-1]
	words := map[string]bool{}
	for _, t := range toks[:len(toks)-1] {
		words[t] = true
	}
	sig := nb.propSig()
	type scored struct {
		name  string
		score int
	}
	var best []scored
	for name, ob := range old.blocks {
		_, op := splitNS(name)
		ot := strings.Split(op, "_")
		if ot[len(ot)-1] != shape || ob.propSig() != sig {
			continue
		}
		s := 0
		for _, t := range ot[:len(ot)-1] {
			if words[t] {
				s++
			}
		}
		if s > 0 {
			best = append(best, scored{name, s})
		}
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].score != best[j].score {
			return best[i].score > best[j].score
		}
		return best[i].name < best[j].name
	})
	var out []cand
	for _, b := range best {
		out = append(out, cand{b.name, srcFamily, "same shape and properties (" + shape + ")"})
	}
	return out
}

// particleCands: an older particle with the same last word and the same options.
func (g *gen) particleCands(entry string, old *version) []cand {
	sig, ok := g.newest.particles[entry]
	if !ok {
		return nil
	}
	_, path := splitNS(entry)
	toks := strings.Split(path, "_")
	last := toks[len(toks)-1]
	var names []string
	for _, n := range old.regs["minecraft:particle_type"] {
		_, p := splitNS(n)
		if strings.HasSuffix(p, "_"+last) || p == last {
			if s, ok := old.particles[n]; ok && s == sig {
				names = append(names, n)
			}
		}
	}
	sort.Slice(names, func(i, j int) bool { return similarity(path, names[i]) > similarity(path, names[j]) })
	var out []cand
	for _, n := range names {
		out = append(out, cand{n, srcFamily, "same kind (" + last + ") and options"})
	}
	return out
}

// entityCands follows the class chain: the older type of the nearest superclass (a frostbite is a
// RangedZombie, which is a Zombie: zombie), else a type of the same superclass with a similar
// name. Entity data fields belong to classes, so a stand-in of the same class line keeps them
// valid.
func (g *gen) entityCands(entry string, old *version) []cand {
	chain := g.newest.chains[entry]
	if len(chain) < 2 || old.chains == nil {
		return nil
	}
	count := map[string]int{}
	for _, c := range old.chains {
		for _, k := range c {
			count[k]++
		}
	}
	_, path := splitNS(entry)
	var out []cand
	for _, anc := range chain[1:] {
		if count[anc] > 12 { // monster, mob, entity...: too general to keep anything
			break
		}
		var exact, siblings []string
		for t, c := range old.chains {
			if c[0] == anc {
				exact = append(exact, t)
			} else if len(c) > 1 && c[1] == anc {
				siblings = append(siblings, t)
			}
		}
		sort.Strings(exact)
		for _, t := range exact {
			out = append(out, cand{t, srcFamily, "class chain: " + strings.Join(chain, " < ") + "; " + t + " is a " + anc})
		}
		sort.Slice(siblings, func(i, j int) bool { return similarity(path, siblings[i]) > similarity(path, siblings[j]) })
		for _, t := range siblings {
			if similarity(path, t) >= 0.3 {
				out = append(out, cand{t, srcFamily, "class chain: both are a " + anc + ", similar name"})
			}
		}
	}
	return out
}

// soundCands: a block sound becomes the sound its stand-in block plays in the older version
// (read from the older jar's SoundType), an entity or item sound the same sound of the stand-in
// entity or item.
func (g *gen) soundCands(path string, old *version) []cand {
	var out []cand
	add := func(p, why string) { out = append(out, cand{"minecraft:" + p, srcFamily, why}) }
	parts := strings.SplitN(path, ".", 3)
	if parts[0] == "music_disc" && len(parts) == 2 {
		if t := g.resolve("minecraft:item", "minecraft:music_disc_"+parts[1], old); strings.HasPrefix(t, "minecraft:music_disc_") {
			add("music_disc."+strings.TrimPrefix(t, "minecraft:music_disc_"), "the song of the disc's stand-in")
		}
		return out
	}
	if strings.HasPrefix(path, "entity.parrot.imitate.") {
		mob := strings.TrimPrefix(path, "entity.parrot.imitate.")
		if t := g.subject("minecraft:entity_type", mob, old); len(t) > 0 {
			add("entity.parrot.imitate."+t[0], "the imitation of the mob's stand-in")
		}
		return out
	}
	if len(parts) < 3 {
		return nil
	}
	reg := map[string]string{"block": "minecraft:block", "entity": "minecraft:entity_type", "item": "minecraft:item"}[parts[0]]
	if reg == "" {
		return nil
	}
	for _, s := range g.subject(reg, parts[1], old) {
		if reg == "minecraft:block" {
			if ev := old.sounds[s][parts[2]]; ev != "" {
				out = append(out, cand{ev, srcFamily, fmt.Sprintf("the %s sound of %s's sound type in %s", parts[2], s, old.Name)})
			}
		}
		add(parts[0]+"."+s+"."+parts[2], "the same sound of "+s)
	}
	return out
}

// subject lists the older version's names for a block, entity or item a sound belongs to: the
// thing itself, its stand-in, or the same without a colour, with a material alias or without a
// word.
func (g *gen) subject(reg, name string, old *version) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] && old.hasEntry(reg, "minecraft:"+p) {
			seen[p] = true
			out = append(out, p)
		}
	}
	add(name)
	if g.newest.hasEntry(reg, "minecraft:"+name) && !old.hasEntry(reg, "minecraft:"+name) {
		if d := g.decide(reg, "minecraft:"+name, old); d.Err == "" && d.Target != "" {
			add(strings.TrimPrefix(d.Target, "minecraft:"))
		}
	}
	base, _ := stripColour(name)
	add(base)
	for _, p := range []string{name, base} {
		for _, a := range g.aliases(p) {
			add(a.name)
		}
	}
	for _, p := range deletions(name) {
		add(p)
	}
	return out
}
