package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/ezchr/go-mcjava/layout"
)

func errf(format string, a ...any) error { return fmt.Errorf(format, a...) }

// version is everything renamegen knows about one Minecraft version.
type version struct {
	Name     string // "26.4"
	Protocol int    // 778
	World    int    // data version (version.json world_version)
	Pkg      string // "v778"

	// regs holds every registry by name, entries in protocol id order: the built-in ones from
	// registries.json and the ones sent in configuration from vNNN/registries.go.
	regs    map[string][]string
	synced  map[string]bool // which of regs are sent in configuration
	has     map[string]map[string]bool
	blocks  map[string]blockInfo
	packets map[string]map[string]map[string]int32 // phase -> direction -> name -> id

	chains    map[string][]string          // entity type -> class chain (vNNN/entitydata_gen.go)
	particles map[string]string            // particle type -> option codec signature (vNNN/layout_gen.json)
	wire      map[string]bool              // reg:NAME tokens of the layouts: registries ids of which are sent
	sounds    map[string]map[string]string // block -> sound slot -> sound event (from the jar)
	jar       *jar
}

type blockInfo struct {
	Props map[string][]string
}

// propSig is a block's property names and values, as one comparable string.
func (b blockInfo) propSig() string {
	var keys []string
	for k := range b.Props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		vs := append([]string(nil), b.Props[k]...)
		sort.Strings(vs)
		sb.WriteString(k + "=" + strings.Join(vs, ",") + ";")
	}
	return sb.String()
}

func (v *version) String() string { return v.Name }

// hasEntry reports whether the version has the registry entry.
func (v *version) hasEntry(reg, entry string) bool { return v.has[reg][entry] }

// hasReg reports whether the version has the registry (of either kind).
func (v *version) hasReg(reg string) bool { _, ok := v.regs[reg]; return ok }

func (v *version) kind(reg string) string {
	if !v.hasReg(reg) {
		return "none"
	}
	if v.synced[reg] {
		return "synced"
	}
	return "built-in"
}

// loadVersion reads a version from its fetchjar.sh folder (server.jar, generated/reports) and its
// vNNN package folder.
func loadVersion(dir, root string) (*version, error) {
	j, err := openJar(filepath.Join(dir, "server.jar"))
	if err != nil {
		return nil, err
	}
	b, err := j.read("version.json")
	if err != nil {
		return nil, err
	}
	var vj struct {
		Name     string `json:"name"`
		World    int    `json:"world_version"`
		Protocol int    `json:"protocol_version"`
	}
	if err := json.Unmarshal(b, &vj); err != nil {
		return nil, err
	}
	v := &version{Name: vj.Name, Protocol: vj.Protocol, World: vj.World, Pkg: fmt.Sprintf("v%d", vj.Protocol),
		regs: map[string][]string{}, synced: map[string]bool{}, has: map[string]map[string]bool{}, jar: j}
	reports := filepath.Join(dir, "generated", "reports")

	var regs map[string]struct {
		Entries map[string]struct {
			ID int32 `json:"protocol_id"`
		} `json:"entries"`
	}
	if err := loadJSON(filepath.Join(reports, "registries.json"), &regs); err != nil {
		return nil, fmt.Errorf("%s: %v (run the data generator: see README, Adding a version)", v.Name, err)
	}
	for name, r := range regs {
		list := make([]string, len(r.Entries))
		for e, id := range r.Entries {
			if int(id.ID) >= len(list) {
				return nil, fmt.Errorf("%s %s: id %d out of range", v.Name, name, id.ID)
			}
			list[id.ID] = e
		}
		v.regs[name] = list
	}
	pkgDir := filepath.Join(root, v.Pkg)
	synced, err := parseStringSliceMap(filepath.Join(pkgDir, "registries.go"), "Registries")
	if err != nil {
		return nil, fmt.Errorf("%s: %v (run cmd/javagen first)", v.Name, err)
	}
	for name, list := range synced {
		if _, dup := v.regs[name]; dup {
			continue // built-in and sent in configuration: the ids are the built-in ones
		}
		v.regs[name] = list
		v.synced[name] = true
	}
	for name, list := range v.regs {
		m := make(map[string]bool, len(list))
		for _, e := range list {
			m[e] = true
		}
		v.has[name] = m
	}

	var blocks map[string]struct {
		Properties map[string][]string `json:"properties"`
	}
	if err := loadJSON(filepath.Join(reports, "blocks.json"), &blocks); err != nil {
		return nil, err
	}
	v.blocks = map[string]blockInfo{}
	for name, bl := range blocks {
		v.blocks[name] = blockInfo{Props: bl.Properties}
	}

	var packets map[string]map[string]map[string]struct {
		ID int32 `json:"protocol_id"`
	}
	if err := loadJSON(filepath.Join(reports, "packets.json"), &packets); err != nil {
		return nil, err
	}
	v.packets = map[string]map[string]map[string]int32{}
	for ph, dirs := range packets {
		v.packets[ph] = map[string]map[string]int32{}
		for d, ps := range dirs {
			v.packets[ph][d] = map[string]int32{}
			for n, p := range ps {
				v.packets[ph][d][n] = p.ID
			}
		}
	}

	if chains, err := parseStringSliceMap(filepath.Join(pkgDir, "entitydata_gen.go"), "EntityTypeClasses"); err == nil {
		v.chains = chains
	} else {
		warnf("%s: no entity class chains (%v): run cmd/entitydatagen; entity types fall back by name only", v.Name, err)
	}
	if lf, err := layout.Load(filepath.Join(pkgDir, "layout_gen.json")); err == nil {
		v.particles = map[string]string{}
		v.wire = map[string]bool{}
		const pt = "core.particles.ParticleTypes."
		for k, e := range lf.Entries {
			if strings.HasPrefix(k, pt) {
				v.particles["minecraft:"+strings.ToLower(k[len(pt):])] = e.Sig
			}
			for _, t := range strings.Fields(e.Sig) {
				if strings.HasPrefix(t, "reg:") {
					v.wire[t[4:]] = true
				}
			}
		}
	} else {
		warnf("%s: no layouts (%v): run cmd/layoutgen; particle option shapes are not checked", v.Name, err)
	}
	if v.sounds, err = blockSounds(j); err != nil {
		return nil, err
	}
	return v, nil
}

func loadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %v", path, err)
	}
	return nil
}

// parseStringSliceMap reads `var name = map[string][]string{...}` from a generated Go file.
func parseStringSliceMap(path, name string) (map[string][]string, error) {
	lit, err := findVar(path, name)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil, fmt.Errorf("%s: %s: not a keyed element", path, name)
		}
		k, err := strLit(kv.Key)
		if err != nil {
			return nil, err
		}
		inner, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			return nil, fmt.Errorf("%s: %s[%s]: not a literal", path, name, k)
		}
		list := []string{}
		for _, e := range inner.Elts {
			s, err := strLit(e)
			if err != nil {
				return nil, err
			}
			list = append(list, s)
		}
		out[k] = list
	}
	return out, nil
}

func findVar(path, name string) (*ast.CompositeLit, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return nil, err
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if n.Name == name && i < len(vs.Values) {
					if lit, ok := vs.Values[i].(*ast.CompositeLit); ok {
						return lit, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("%s: no var %s", path, name)
}

func strLit(e ast.Expr) (string, error) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", fmt.Errorf("not a string literal")
	}
	return strconv.Unquote(b.Value)
}

func warnf(format string, a ...any) { fmt.Fprintf(os.Stderr, "renamegen: "+format+"\n", a...) }
