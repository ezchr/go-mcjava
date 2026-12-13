// renamegen finds the registry entries, block states and packets that are new, renamed or
// removed between the supported versions, and decides what an older client gets in place of each
// newest-version entry it lacks. It writes:
//
//   - vNNN/fallback_gen.go for every older version: the stand-ins (read by cmd/remapgen, which
//     bakes them into the remap tables, and by package version for the registries sent in
//     configuration), the entries and packets that are not sent and why, and the renames;
//   - version/renames_A_B.md for every pair of neighbouring versions: every new, removed and
//     renamed entry per registry with the stand-in each older client gets and where it comes from.
//
// A stand-in comes, in order, from Mojang's DataFixer renames (read from the newest server jar),
// version/fallback_overrides.json (hand-made decisions, also the ones still open for the owner),
// a registry policy there (registries never sent to clients), and the family heuristic: the same
// thing without a dye colour or with a material stand-in (poplar -> birch), the block of the same
// shape and properties, the entity of the same class line, the sound the stand-in block's sound
// type plays in the older jar. An entry none of these decide is an error: nothing falls back to
// air or id 0 unnoticed.
//
//	go run ./cmd/renamegen 26.2 26.3 26.4     # the versions' folders under -cache
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	home, _ := os.UserHomeDir()
	cache := flag.String("cache", filepath.Join(home, ".cache", "go-mcjava"), "folder with one tools/fetchjar.sh folder per version (server.jar and generated/reports)")
	root := flag.String("root", ".", "the go-mcjava checkout")
	ovPath := flag.String("overrides", "", "the override file (default ROOT/version/fallback_overrides.json)")
	flag.Parse()
	if flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "usage: renamegen [-cache DIR] [-root DIR] VERSION VERSION... (e.g. 26.2 26.3 26.4)")
		os.Exit(2)
	}
	if *ovPath == "" {
		*ovPath = filepath.Join(*root, "version", "fallback_overrides.json")
	}
	var all []*version
	for _, name := range flag.Args() {
		v, err := loadVersion(filepath.Join(*cache, name), *root)
		if err != nil {
			fatalf("%s: %v", name, err)
		}
		all = append(all, v)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Protocol < all[j].Protocol })
	newest := all[len(all)-1]
	df, err := dataFixerRenames(newest.jar)
	if err != nil {
		fatalf("%s DataFixers: %v", newest.Name, err)
	}
	ov, err := loadOverrides(*ovPath)
	if err != nil {
		fatalf("%v", err)
	}
	g := newGen(all, ov, df)

	var errs []string
	results := map[string]*result{}
	for _, old := range all[:len(all)-1] {
		r := g.run(old)
		results[old.Pkg] = r
		errs = append(errs, r.errs...)
	}
	errs = append(errs, g.checkOverrides(results)...)
	if len(errs) > 0 {
		sort.Strings(errs)
		fatalf("%d problems:\n  %s", len(errs), strings.Join(errs, "\n  "))
	}
	for _, old := range all[:len(all)-1] {
		path := filepath.Join(*root, old.Pkg, "fallback_gen.go")
		if err := os.WriteFile(path, g.goFile(old, results[old.Pkg]), 0o644); err != nil {
			fatalf("%v", err)
		}
		r := results[old.Pkg]
		fmt.Printf("%s: %d stand-ins, %d dropped entries, %d registries it lacks, %d packets handled per version, %d open\n",
			path, r.count(func(d *decision) bool { return d.Target != "" }), r.count(func(d *decision) bool { return d.Target == "" }),
			len(r.newRegs), len(r.packets), r.count(func(d *decision) bool { return d.Open != "" }))
	}
	for i := 0; i+1 < len(all); i++ {
		a, b := all[i], all[i+1]
		path := filepath.Join(*root, "version", fmt.Sprintf("renames_%d_%d.md", a.Protocol, b.Protocol))
		if err := os.WriteFile(path, g.report(a, b, results), 0o644); err != nil {
			fatalf("%v", err)
		}
		fmt.Println(path)
	}
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "renamegen: "+format+"\n", a...)
	os.Exit(1)
}

// result is the decisions for one older version.
type result struct {
	old       *version
	decisions map[string]map[string]*decision // registry -> newest entry
	newRegs   map[string]string               // registries the version lacks -> why
	packets   []droppedPacket
	renamed   map[string]map[string]string // registry -> old entry -> newest entry
	errs      []string
}

type droppedPacket struct {
	Phase, Dir, Name string
	ID               int32
	Reason           string
}

func (r *result) count(f func(*decision) bool) int {
	n := 0
	for _, m := range r.decisions {
		for _, d := range m {
			if f(d) {
				n++
			}
		}
	}
	return n
}

// firstWith is the oldest version that has the registry.
func (g *gen) firstWith(reg string) *version {
	for _, v := range g.all {
		if v.hasReg(reg) {
			return v
		}
	}
	return g.newest
}

// regToken is a registry's name as layoutgen writes its key (Registries.NAME).
func regToken(reg string) string {
	_, p := splitNS(reg)
	p = strings.TrimPrefix(p, "worldgen/")
	return strings.ToUpper(strings.ReplaceAll(p, "/", "_"))
}

func (g *gen) run(old *version) *result {
	r := &result{old: old, decisions: map[string]map[string]*decision{}, newRegs: map[string]string{}, renamed: map[string]map[string]string{}}
	var regs []string
	for reg := range g.newest.regs {
		regs = append(regs, reg)
	}
	sort.Strings(regs)
	for _, reg := range regs {
		if !old.hasReg(reg) {
			why := fmt.Sprintf("%s has no %s registry (new in %s)", old.Name, reg, g.firstWith(reg).Name)
			if g.newest.wire[regToken(reg)] {
				why += ": what carries its ids (a packet field, a component) is written per version or left out"
			} else {
				why += ": no packet carries its ids"
			}
			r.newRegs[reg] = why
			continue
		}
		for _, e := range g.newest.regs[reg] {
			if old.hasEntry(reg, e) {
				continue
			}
			d := g.decide(reg, e, old)
			if r.decisions[reg] == nil {
				r.decisions[reg] = map[string]*decision{}
			}
			r.decisions[reg][e] = d
			if d.Err != "" {
				r.errs = append(r.errs, fmt.Sprintf("%s: %s %s: %s", old.Name, reg, e, d.Err))
			}
		}
		for _, gs := range g.renamesOf(old, g.newest, reg) {
			if gs.Likely {
				if r.renamed[reg] == nil {
					r.renamed[reg] = map[string]string{}
				}
				r.renamed[reg][gs.From] = gs.To
			}
		}
	}
	// Packets: the phases remapgen maps by name (login and the handshake are written per version).
	for _, ph := range []string{"configuration", "play"} {
		for _, dir := range []string{"clientbound", "serverbound"} {
			from, to := g.newest, old // clientbound: newest ids the old version lacks
			if dir == "serverbound" {
				from, to = old, g.newest // serverbound: old ids the newest lacks
			}
			var names []string
			for n := range from.packets[ph][dir] {
				if _, ok := to.packets[ph][dir][n]; !ok {
					names = append(names, n)
				}
			}
			sort.Strings(names)
			for _, n := range names {
				key := ph + "/" + dir + "/" + n
				why, ok := g.ov.Packets[key]
				if !ok {
					r.errs = append(r.errs, fmt.Sprintf("%s: packet %s: no entry in the override file's packets: say how it is handled for %s", old.Name, key, old.Name))
					continue
				}
				g.used["packet|"+key] = true
				r.packets = append(r.packets, droppedPacket{ph, dir, n, from.packets[ph][dir][n], why})
			}
		}
	}
	return r
}

// checkOverrides finds stale and wrong overrides: entries that are not new anywhere, decided by
// DataFixer, policies for registries that are sent on the wire or have nothing new, unused
// materials.
func (g *gen) checkOverrides(results map[string]*result) []string {
	var errs []string
	for reg, m := range g.ov.Entries {
		for e := range m {
			if !strings.Contains(e, "*") && !g.newest.hasEntry(reg, e) {
				errs = append(errs, fmt.Sprintf("override %s %s: stale, %s has no such entry", reg, e, g.newest.Name))
				continue
			}
			if !g.used[reg+"|"+e] {
				why := "every older version has it"
				if strings.Contains(e, "*") {
					why = "no new entry matches it"
				}
				for _, r := range results {
					if d := r.decisions[reg][e]; d != nil && d.Source == srcDataFixer {
						why = "Mojang's DataFixer renames decide it"
					}
				}
				errs = append(errs, fmt.Sprintf("override %s %s: stale, %s", reg, e, why))
			}
		}
	}
	for reg := range g.ov.Registries {
		if !g.newest.hasReg(reg) {
			errs = append(errs, fmt.Sprintf("registry policy %s: stale, %s has no such registry", reg, g.newest.Name))
			continue
		}
		if g.newest.wire != nil && g.newest.wire[regToken(reg)] {
			errs = append(errs, fmt.Sprintf("registry policy %s: %s sends its ids (reg:%s in its layouts): decide its entries one by one", reg, g.newest.Name, regToken(reg)))
		}
		used := false
		for _, r := range results {
			for _, d := range r.decisions[reg] {
				if d.Source == srcRegistry {
					used = true
				}
			}
		}
		if !used {
			errs = append(errs, fmt.Sprintf("registry policy %s: stale, no entry relies on it", reg))
		}
	}
	for m := range g.ov.Materials {
		used := false
		for _, r := range results {
			for _, ds := range r.decisions {
				for e := range ds {
					_, p := splitNS(e)
					for _, t := range strings.FieldsFunc(p, func(c rune) bool { return c == '_' || c == '.' }) {
						if t == m {
							used = true
						}
					}
				}
			}
		}
		if !used {
			errs = append(errs, fmt.Sprintf("material %s: stale, no new entry has the word", m))
		}
	}
	for k := range g.ov.Packets {
		if !g.used["packet|"+k] {
			errs = append(errs, fmt.Sprintf("packet %s: stale, every older version has it", k))
		}
	}
	return errs
}
