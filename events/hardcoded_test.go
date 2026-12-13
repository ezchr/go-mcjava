package events

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestNoHardCodedWireConstants fails when go-mcjava's code writes or compares a wire constant as
// a bare number: a literal written with a wire.Writer method (or in a []byte body) before the
// packet id it is sent as, or compared with a number read by a wire.Reader in a case or if of the
// packet id it came in, whose value is a constant of a set sent in that packet (in the version
// package the packet id comes from: v777.ClientboundPlayGameEvent checks 26.3's). A function
// named after the packet (OpenSignEditor, ReadSignUpdate) counts as that packet. Enum bit sets
// are left out (their wire values are masks). A number that is not one of the set's constants
// should be a named value.
func TestNoHardCodedWireConstants(t *testing.T) {
	sets := packetSets()
	var hits []string
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != ".." && (strings.HasPrefix(name, ".") || name == "testdata" || name == "latest" || versionPkg.MatchString(name)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if generated.Match(src) {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			return err
		}
		for _, h := range hardCoded(f, sets) {
			p := fset.Position(h.pos)
			hits = append(hits, filepath.ToSlash(p.Filename)+":"+strconv.Itoa(p.Line)+": "+h.msg)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(hits)
	for _, h := range hits {
		t.Error(h)
	}
}

var (
	versionPkg  = regexp.MustCompile(`^v\d+$`)
	generated   = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)
	packetIdent = regexp.MustCompile(`^(Clientbound|Serverbound)(Play|Configuration|Login|Status|Handshake)([A-Z]\w*)$`)
	javaPacket  = regexp.MustCompile(`(?:^|\.)(Clientbound|Serverbound)?(\w+?)Packet$`)

	writeMethods = map[string]bool{"Byte": true, "Int8": true, "Int16": true, "Uint16": true, "Int32": true, "Int64": true, "VarInt": true, "VarLong": true}
	readMethods  = map[string]bool{"Byte": true, "Int8": true, "Int16": true, "Uint16": true, "Int32": true, "Int64": true, "VarInt": true, "VarLong": true}
)

// wireSet is a set of one version sent in a packet.
type wireSet struct {
	pkg, key, prefix string
	byValue          map[int64][]string
}

// packetSets maps "<version package> <direction><stem>" (v778 ClientboundGameEvent) to the sets
// sent in that packet; a Java packet without a direction (ClientIntentionPacket) is listed under
// both.
func packetSets() map[string][]wireSet {
	out := map[string][]wireSet{}
	for _, s := range supported {
		for key, about := range s.about {
			if strings.HasSuffix(key, "#bit") || len(about.Packets) == 0 {
				continue
			}
			ws := wireSet{pkg: s.pkg, key: key, prefix: about.Prefix, byValue: map[int64][]string{}}
			for name, v := range s.sets[key] {
				ws.byValue[v] = append(ws.byValue[v], name)
			}
			for _, p := range about.Packets {
				m := javaPacket.FindStringSubmatch(p)
				if m == nil {
					continue
				}
				dirs := []string{m[1]}
				if m[1] == "" {
					dirs = []string{"Clientbound", "Serverbound"}
				}
				for _, d := range dirs {
					out[s.pkg+" "+d+m[2]] = append(out[s.pkg+" "+d+m[2]], ws)
				}
			}
		}
	}
	return out
}

type hit struct {
	pos token.Pos
	msg string
}

// hardCoded finds the bare wire constants in a file.
// fileCtx is what the check knows of a file: each node's parent, and the version packages it
// imports by local name (jbot262 imports v776 as v777).
type fileCtx struct {
	parents  map[ast.Node]ast.Node
	versions map[string]string
}

// setsFor returns the sets sent in packet p; a move packet's variants (MovePlayerPosRot) share
// the sets of the class they are nested in.
func setsFor(sets map[string][]wireSet, p string) []wireSet {
	if s, ok := sets[p]; ok {
		return s
	}
	return sets[moveVariant.ReplaceAllString(p, "")]
}

var moveVariant = regexp.MustCompile(`(Pos|PosRot|Rot|StatusOnly)$`)

func hardCoded(f *ast.File, sets map[string][]wireSet) []hit {
	fc := &fileCtx{parents: map[ast.Node]ast.Node{}, versions: map[string]string{"v776": "v776", "v777": "v777", "v778": "v778"}}
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		base := path[strings.LastIndexByte(path, '/')+1:]
		if !versionPkg.MatchString(base) {
			continue
		}
		local := base
		if im.Name != nil {
			local = im.Name.Name
		}
		fc.versions[local] = base
	}
	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if len(stack) > 0 {
			fc.parents[n] = stack[len(stack)-1]
		}
		stack = append(stack, n)
		return true
	})
	// names assigned a number read from the wire (ev := r.Byte())
	readVars := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == len(a.Rhs) {
			for i, r := range a.Rhs {
				if id, ok := a.Lhs[i].(*ast.Ident); ok && isRead(r) {
					readVars[id.Name] = true
				}
			}
		}
		return true
	})
	readValue := func(e ast.Expr) bool {
		if id, ok := e.(*ast.Ident); ok {
			return readVars[id.Name]
		}
		return isRead(e)
	}
	var out []hit
	check := func(lit ast.Expr, write bool) {
		v, err := intLit(lit)
		if err != nil {
			return
		}
		var packets []string
		if write {
			packets = fc.writeContext(lit)
		} else {
			packets = fc.readContext(lit)
		}
		seen := map[string]bool{}
		for _, p := range packets {
			for _, s := range setsFor(sets, p) {
				names := s.byValue[v]
				if len(names) == 0 || seen[s.key] {
					continue
				}
				seen[s.key] = true
				sort.Strings(names)
				var gos []string
				for _, n := range names {
					gos = append(gos, s.pkg+"."+GoName(s.prefix, n))
				}
				out = append(out, hit{lit.Pos(), strconv.Itoa(int(v)) + " in " + strings.SplitN(p, " ", 2)[1] + " is " + s.key + " " +
					strings.Join(names, "/") + ": use " + strings.Join(gos, " or ") + " (or a named value if it is not that)"})
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && writeMethods[sel.Sel.Name] && len(n.Args) == 1 {
				check(n.Args[0], true)
			}
			for _, a := range n.Args {
				if c, ok := a.(*ast.CompositeLit); ok && isByteSlice(c.Type) {
					for _, e := range c.Elts {
						check(e, true)
					}
				}
			}
		case *ast.BinaryExpr:
			if n.Op == token.EQL || n.Op == token.NEQ {
				if readValue(n.X) {
					check(n.Y, false)
				} else if readValue(n.Y) {
					check(n.X, false)
				}
			}
		case *ast.SwitchStmt:
			if n.Tag != nil && readValue(n.Tag) {
				for _, s := range n.Body.List {
					for _, e := range s.(*ast.CaseClause).List {
						check(e, false)
					}
				}
			}
		}
		return true
	})
	return out
}

func isRead(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 0 {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	return ok && readMethods[sel.Sel.Name]
}

func isByteSlice(e ast.Expr) bool {
	a, ok := e.(*ast.ArrayType)
	if !ok || a.Len != nil {
		return false
	}
	id, ok := a.Elt.(*ast.Ident)
	return ok && id.Name == "byte"
}

// packetsIn lists the packet ids n refers to, as "<version package> <direction><stem>".
func (fc *fileCtx) packetsIn(n ast.Node) []string {
	var out []string
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if m := packetIdent.FindStringSubmatch(n.Sel.Name); m != nil {
				pkg := "v778" // latest, or a package of the module
				if id, ok := n.X.(*ast.Ident); ok && fc.versions[id.Name] != "" {
					pkg = fc.versions[id.Name]
				}
				out = append(out, pkg+" "+m[1]+m[3])
			}
			return false
		case *ast.Ident:
			if m := packetIdent.FindStringSubmatch(n.Name); m != nil {
				out = append(out, "v778 "+m[1]+m[3])
			}
		}
		return true
	})
	return out
}

// writeContext finds the packet a written literal goes in: the first packet id in its statement
// or a later one of the same block, else of the enclosing blocks (after the statement holding
// the literal: its other branches are other packets); else the function's name.
func (fc *fileCtx) writeContext(lit ast.Node) []string {
	n := lit
	for p := fc.parents[n]; p != nil; n, p = p, fc.parents[p] {
		var list []ast.Stmt
		switch p := p.(type) {
		case *ast.BlockStmt:
			list = p.List
		case *ast.CaseClause:
			list = p.Body
			if ps := fc.packetsIn(&ast.CompositeLit{Elts: p.List}); len(ps) > 0 && contains(list, n) {
				return ps
			}
		case *ast.CommClause:
			list = p.Body
		case *ast.FuncDecl:
			return named(p.Name.Name)
		case *ast.FuncLit:
			return nil
		}
		for i, s := range list {
			if s != n {
				continue
			}
			if compound(s) {
				i++
			}
			for _, s := range list[i:] {
				if ps := fc.packetsIn(s); len(ps) > 0 {
					return ps
				}
			}
		}
	}
	return nil
}

// compound reports whether s holds other statements.
func compound(s ast.Stmt) bool {
	switch s.(type) {
	case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.LabeledStmt:
		return true
	}
	return false
}

// readContext finds the packet a compared literal came in: an enclosing case or if on the
// packet id, else the function's name.
func (fc *fileCtx) readContext(lit ast.Node) []string {
	n := lit
	for p := fc.parents[n]; p != nil; n, p = p, fc.parents[p] {
		switch p := p.(type) {
		case *ast.CaseClause:
			if ps := fc.packetsIn(&ast.CompositeLit{Elts: p.List}); len(ps) > 0 && contains(p.Body, n) {
				return ps
			}
		case *ast.IfStmt:
			if ps := fc.packetsIn(p.Cond); len(ps) > 0 && n == p.Body {
				return ps
			}
		case *ast.FuncDecl:
			return named(p.Name.Name)
		case *ast.FuncLit:
			return nil
		}
	}
	return nil
}

func contains(list []ast.Stmt, n ast.Node) bool {
	for _, s := range list {
		if s == n {
			return true
		}
	}
	return false
}

// named is the packet a function is named after (OpenSignEditor, ReadSignUpdate), in every
// version and direction.
func named(fn string) []string {
	stem := strings.TrimPrefix(strings.TrimPrefix(fn, "Read"), "Write")
	if stem == "" || !ast.IsExported(fn) {
		return nil
	}
	var out []string
	for _, s := range supported {
		out = append(out, s.pkg+" Clientbound"+stem, s.pkg+" Serverbound"+stem)
	}
	return out
}

// TestHardCodedFinds runs the check on code like go-mcjava's before the generated constants.
func TestHardCodedFinds(t *testing.T) {
	const src = `package p

import v777 "github.com/ezchr/go-mcjava/v776" // like jbot262: v777 is 26.2 here

func Swing(w *wire.Writer, old bool, id int32, offHand bool) int32 {
	w.VarInt(id)
	if old {
		if offHand { w.Byte(3) } else { w.Byte(0) }
		return v776.ClientboundPlayAnimate
	}
	w.VarInt(1) // WHACK
	w.VarInt(6) // ticks
	return v778.ClientboundPlaySwingAnimation
}

func f() {
	w.Byte(13)
	w.Float32(0)
	send(v778.ClientboundPlayGameEvent)
	switch id {
	case v777.ClientboundPlayGameEvent:
		switch ev := r.Byte(); ev {
		case 13:
		case 99:
		}
	}
	select {
	case <-tick:
		w.Byte(99)
		w.VarInt(0)
		c.Send(v777.ServerboundPlayUseItem, w.B)
	}
	c.Send(v778.ClientboundLoginApplyOptions, []byte{1})
	w.Byte(3) // SWING_OFF_HAND in 26.2 only
	c.Send(v777.ClientboundPlayAnimate, w.B)
	w.Byte(1) // on ground
	c.Send(v777.ServerboundPlayMovePlayerPosRot, w.B)
}

func ReadSignUpdate(r *wire.Reader) bool { return r.VarInt() == 1 }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, h := range hardCoded(f, packetSets()) {
		got = append(got, fset.Position(h.pos).Line)
	}
	sort.Ints(got)
	want := []int{8, 8, 11, 17, 23, 30, 33, 34, 36, 40}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hits on lines %v, want %v", got, want)
	}
}
