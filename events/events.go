// Package events compares the wire constants of the supported versions: the numbers sent in
// packets that are neither registry ids nor enums sent by ordinal (entity and level events, game
// event types, animate actions, flag bits, enum ids...), which cmd/eventgen extracts from each
// server jar into vNNN/events_gen.go (WireConstants). Its tests fail when a constant differs
// between two supported versions and Handled does not say how go-mcjava deals with it, and when
// go-mcjava's code writes or compares one of these numbers as a bare literal instead of the
// generated constant.
package events

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Sets is one version's wire constants: set key -> Java name -> value (vNNN.WireConstants).
type Sets map[string]map[string]int64

// File is one version's generated file, read back by ParseFile.
type File struct {
	Version  string
	Protocol int
	Sets     Sets
}

var header = regexp.MustCompile(`from the (\S+) server jar \(protocol (\d+)\)`)

// ParseFile reads the WireConstants table of a generated vNNN/events_gen.go.
func ParseFile(path string) (*File, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	out := &File{Sets: Sets{}}
	if len(f.Comments) > 0 {
		if m := header.FindStringSubmatch(f.Comments[0].Text()); m != nil {
			out.Version = m[1]
			out.Protocol, _ = strconv.Atoi(m[2])
		}
	}
	found := false
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			if len(vs.Names) != 1 || vs.Names[0].Name != "WireConstants" || len(vs.Values) != 1 {
				continue
			}
			found = true
			lit, ok := vs.Values[0].(*ast.CompositeLit)
			if !ok {
				return nil, fmt.Errorf("%s: WireConstants is not a literal", path)
			}
			for _, e := range lit.Elts {
				kv := e.(*ast.KeyValueExpr)
				key, err := strconv.Unquote(kv.Key.(*ast.BasicLit).Value)
				if err != nil {
					return nil, err
				}
				m := map[string]int64{}
				for _, e2 := range kv.Value.(*ast.CompositeLit).Elts {
					kv2 := e2.(*ast.KeyValueExpr)
					name, err := strconv.Unquote(kv2.Key.(*ast.BasicLit).Value)
					if err != nil {
						return nil, err
					}
					v, err := intLit(kv2.Value)
					if err != nil {
						return nil, fmt.Errorf("%s: %s.%s: %v", path, key, name, err)
					}
					m[name] = v
				}
				out.Sets[key] = m
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("%s: no WireConstants", path)
	}
	return out, nil
}

// Decl is a top-level name a hand-written file of a version package declares.
type Decl struct {
	File  string
	Const bool  // an integer constant whose value is Value
	Value int64 // when Const
}

// Declared returns the exported top-level names the Go files of dir declare, but for its _test
// files and the file named skip (events_gen.go). cmd/eventgen does not redeclare a name
// another file has (vNNN/entitydata.go's PoseStanding) when that one is a constant with the
// same value, and fails when it is not; TestDeclared checks the same.
func Declared(dir, skip string) (map[string]Decl, error) {
	out := map[string]Decl{}
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		base := filepath.Base(p)
		if base == skip || strings.HasSuffix(base, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.IsExported() {
					out[d.Name.Name] = Decl{File: base}
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							out[s.Name.Name] = Decl{File: base}
						}
					case *ast.ValueSpec:
						for j, n := range s.Names {
							if !n.IsExported() {
								continue
							}
							dc := Decl{File: base}
							if d.Tok == token.CONST && j < len(s.Values) {
								v, err := intLit(s.Values[j])
								dc.Const, dc.Value = err == nil, v
							}
							out[n.Name] = dc
						}
					}
				}
			}
		}
	}
	return out, nil
}

func intLit(e ast.Expr) (int64, error) {
	neg := false
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.SUB {
		neg, e = true, u.X
	}
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.INT {
		return 0, fmt.Errorf("not an integer literal")
	}
	v, err := strconv.ParseInt(b.Value, 0, 64)
	if neg {
		v = -v
	}
	return v, err
}

// Kinds of Change.
const (
	Changed    = "changed"     // a constant has another value
	Added      = "added"       // a constant the older version does not have
	Removed    = "removed"     // a constant the newer version does not have
	SetAdded   = "set added"   // a set the older version does not have
	SetRemoved = "set removed" // a set the newer version does not have
)

// Change is one difference between two versions' wire constants.
type Change struct {
	Set, Name string // Name is empty for a whole set
	What      string
	Old, New  int64
	Count     int // constants of an added or removed set
}

// Key is the change's key in Handled and the reports: "set.NAME", or the set for a whole set.
func (c Change) Key() string {
	if c.Name == "" {
		return c.Set
	}
	return c.Set + "." + c.Name
}

// Diff lists the differences between old and new, by key.
func Diff(old, new Sets) []Change {
	var out []Change
	for k, n := range new {
		o, ok := old[k]
		if !ok {
			out = append(out, Change{Set: k, What: SetAdded, Count: len(n)})
			continue
		}
		for name, v := range n {
			ov, ok := o[name]
			switch {
			case !ok:
				out = append(out, Change{Set: k, Name: name, What: Added, New: v})
			case ov != v:
				out = append(out, Change{Set: k, Name: name, What: Changed, Old: ov, New: v})
			}
		}
		for name, v := range o {
			if _, ok := n[name]; !ok {
				out = append(out, Change{Set: k, Name: name, What: Removed, Old: v})
			}
		}
	}
	for k, o := range old {
		if _, ok := new[k]; !ok {
			out = append(out, Change{Set: k, What: SetRemoved, Count: len(o)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}

// Lookup returns how go-mcjava handles a change: its entry in Handled (see Covers).
func Lookup(c Change) (string, bool) {
	if h, ok := Handled[c.Key()]; ok {
		return h, true
	}
	best := ""
	for k := range Handled {
		// the longest covering pattern is the most specific; ties by name
		if Covers(k, c) && (len(k) > len(best) || len(k) == len(best) && k < best) {
			best = k
		}
	}
	if best == "" {
		return "", false
	}
	return Handled[best], true
}

// Covers reports whether the Handled key k covers c: c's own key, or a pattern (* is any run of
// characters but a dot) matching it. A pattern covers added constants and added or removed sets;
// a changed or removed constant only by its set's key and ".*" (go-mcjava converts that whole
// set by name), so a renumbering or a rename is always looked at.
func Covers(k string, c Change) bool {
	if k == c.Key() {
		return true
	}
	if !strings.Contains(k, "*") || !match(k, c.Key()) {
		return false
	}
	switch c.What {
	case Changed, Removed:
		return k == c.Set+".*"
	}
	return true
}

// match is path.Match for keys: * matches any run of characters but a dot.
func match(pattern, key string) bool {
	re := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `[^.]*`) + "$"
	ok, _ := regexp.MatchString(re, key)
	return ok
}

// WriteReport writes the markdown report of the differences between two versions
// (events/diff_O_N.md), each with how go-mcjava handles it.
func WriteReport(w io.Writer, a, b *File) {
	ch := Diff(a.Sets, b.Sets)
	fmt.Fprintf(w, "# Wire constant changes %s (%d) -> %s (%d)\n\n", a.Version, a.Protocol, b.Version, b.Protocol)
	fmt.Fprintf(w, "Generated by cmd/eventgen. %d differences. After each key: how go-mcjava handles it (events.Handled).\n\n", len(ch))
	for _, sec := range []struct{ title, what string }{
		{"Changed values", Changed}, {"Added constants", Added}, {"Removed constants", Removed},
		{"Added sets", SetAdded}, {"Removed sets", SetRemoved},
	} {
		var rows []Change
		for _, c := range ch {
			if c.What == sec.what {
				rows = append(rows, c)
			}
		}
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(w, "## %s (%d)\n\n", sec.title, len(rows))
		for _, c := range rows {
			h := ""
			if hd, ok := Lookup(c); ok {
				h = ": " + hd
			}
			switch c.What {
			case Changed:
				fmt.Fprintf(w, "- `%s` %d -> %d%s\n", c.Key(), c.Old, c.New, h)
			case Added:
				fmt.Fprintf(w, "- `%s` = %d%s\n", c.Key(), c.New, h)
			case Removed:
				fmt.Fprintf(w, "- `%s` (was %d)%s\n", c.Key(), c.Old, h)
			default:
				fmt.Fprintf(w, "- `%s` (%d constants)%s\n", c.Key(), c.Count, h)
			}
		}
		fmt.Fprintln(w)
	}
}

// GoName is the Go constant of a set's Java name: the set's prefix (WireConstantSet.Prefix) and
// the name in camel case, without repeating the prefix when the name starts with it
// (LivingEntity + LIVING_ENTITY_FLAG_IS_USING -> LivingEntityFlagIsUsing).
func GoName(prefix, java string) string {
	var b strings.Builder
	for _, w := range strings.Split(java, "_") {
		if w == "" {
			continue
		}
		b.WriteString(strings.ToUpper(w[:1]))
		b.WriteString(strings.ToLower(w[1:]))
	}
	c := b.String()
	if strings.HasPrefix(c, prefix) {
		return c
	}
	return prefix + c
}
