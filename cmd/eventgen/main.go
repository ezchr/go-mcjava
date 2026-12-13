// Command eventgen extracts from Minecraft server jars the numeric constants that travel on the
// wire but are neither registry ids nor enums sent by ordinal: entity events, level events, game
// event types, animate actions, ability and other flag bits, objective and team methods, enum
// ids, block events, container data ids... It writes each version's as Go constants and tables
// (vNNN/events_gen.go) and reports the differences between consecutive versions
// (events/diff_O_N.md; package events tests that each is handled).
//
//	eventgen -versions 26.2:v776,26.3:v777,26.4:v778        # oldest first, jars from tools/fetchjar.sh
//	eventgen -diff v777/events_gen.go,v778/events_gen.go    # compare two generated files
//
// javac inlines constants, so the bytecode never says which constant a packet carries; rules
// find the sets instead (see rules.go). Every version's jar is read with the sets any version's
// rules found, so the tables of all supported versions are regenerated together. -v lists each
// set and the rule that found it.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ezchr/go-mcjava/events"
)

type version struct {
	name, pkg string
	protocol  int
	sets      []*set
}

func main() {
	versions := flag.String("versions", "", "the supported versions, oldest first: 26.2:v776,26.3:v777,...")
	cache := flag.String("cache", filepath.Join(os.Getenv("HOME"), ".cache", "go-mcjava"), "where tools/fetchjar.sh put the jars (VERSION/server.jar)")
	root := flag.String("root", ".", "the module's root directory")
	diff := flag.String("diff", "", "old.go,new.go: compare two generated files")
	report := flag.String("report", "", "with -diff: write the markdown report here (default stdout)")
	verbose := flag.Bool("v", false, "list every set and the rule that found it")
	flag.Parse()
	switch {
	case *versions != "":
		var vs []*version
		for _, p := range strings.Split(*versions, ",") {
			name, pkg, ok := strings.Cut(p, ":")
			if !ok {
				log.Fatalf("-versions: %q is not VERSION:PACKAGE", p)
			}
			vs = append(vs, &version{name: name, pkg: pkg})
		}
		if err := generate(vs, *cache, *root, *verbose); err != nil {
			log.Fatal(err)
		}
	case *diff != "":
		p := strings.Split(*diff, ",")
		if len(p) != 2 {
			log.Fatal("-diff old.go,new.go")
		}
		a, err := events.ParseFile(p[0])
		if err != nil {
			log.Fatal(err)
		}
		b, err := events.ParseFile(p[1])
		if err != nil {
			log.Fatal(err)
		}
		w := io.Writer(os.Stdout)
		if *report != "" {
			fh, err := os.Create(*report)
			if err != nil {
				log.Fatal(err)
			}
			defer fh.Close()
			w = fh
		}
		events.WriteReport(w, a, b)
	default:
		flag.Usage()
		os.Exit(2)
	}
}

// generate discovers the specs in every jar, reads them all from every jar, and writes the
// version packages' tables and the reports.
func generate(vs []*version, cache, root string, verbose bool) error {
	specs := map[string][]*spec{}
	byID := map[string]*spec{}
	for _, v := range vs {
		x, err := load(filepath.Join(cache, v.name, "server.jar"))
		if err != nil {
			return err
		}
		x.verbose = verbose
		x.scan()
		for _, sp := range x.discover() {
			if o, ok := byID[sp.id()]; ok { // seen in an older version: newer details win
				for p := range o.Packets {
					if sp.Packets == nil {
						sp.Packets = map[string]bool{}
					}
					sp.Packets[p] = true
				}
				if sp.Field == "" {
					sp.Field = o.Field
				}
				*o = *sp
				continue
			}
			byID[sp.id()] = sp
			specs[sp.Key] = append(specs[sp.Key], sp)
		}
	}
	var all [][]*set
	for _, v := range vs {
		x, err := load(filepath.Join(cache, v.name, "server.jar"))
		if err != nil {
			return err
		}
		x.verbose = verbose
		x.scan()
		v.sets = x.read(specs)
		v.protocol = x.protocol
		if x.version != v.name {
			return fmt.Errorf("%s/server.jar is %s", v.name, x.version)
		}
		all = append(all, v.sets)
	}
	pre, err := prefixes(all)
	if err != nil {
		return err
	}
	for _, v := range vs {
		n := 0
		for _, s := range v.sets {
			s.Prefix = pre[s.Key]
			n += len(s.Values)
			if verbose {
				fmt.Printf("%s %-26s %-75s %-5s %3d  %s\n", v.name, s.Rule, s.Key, s.Type, len(s.Values), strings.Join(s.Packets, " "))
			}
		}
		dir := filepath.Join(root, v.pkg)
		declared, err := events.Declared(dir, "events_gen.go")
		if err != nil {
			return err
		}
		src, err := emit(v, v.sets, declared)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "events_gen.go"), src, 0o644); err != nil {
			return err
		}
		log.Printf("%s (%d): %d sets, %d constants", v.name, v.protocol, len(v.sets), n)
	}
	for i := 1; i < len(vs); i++ {
		a, b := vs[i-1], vs[i]
		path := filepath.Join(root, "events", fmt.Sprintf("diff_%d_%d.md", a.protocol, b.protocol))
		fh, err := os.Create(path)
		if err != nil {
			return err
		}
		events.WriteReport(fh, a.file(), b.file())
		if err := fh.Close(); err != nil {
			return err
		}
	}
	return nil
}

func (v *version) file() *events.File {
	f := &events.File{Version: v.name, Protocol: v.protocol, Sets: events.Sets{}}
	for _, s := range v.sets {
		f.Sets[s.Key] = s.Values
	}
	return f
}

type extractor struct {
	classes   map[string]*class
	names     []string                   // every net/minecraft class, sorted
	holders   map[string][]string        // a type descriptor -> the network classes with a field of it
	idFields  map[string]map[string]bool // enum -> the int fields it is sent by
	ownField  map[string]string          // enum -> the int field its own stream codec sends
	byOrdinal map[string]bool            // enums a packet sends by ordinal (readEnum...)
	version   string
	protocol  int
	verbose   bool
}

func (x *extractor) warn(format string, args ...any) {
	if x.verbose {
		log.Printf("%s: "+format, append([]any{x.version}, args...)...)
	}
}

func load(path string) (*extractor, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	x := &extractor{classes: map[string]*class{}, holders: map[string][]string{}}
	for _, zf := range z.File {
		if zf.Name == "version.json" {
			rc, err := zf.Open()
			if err != nil {
				return nil, err
			}
			var v struct {
				Name     string `json:"name"`
				Protocol int    `json:"protocol_version"`
			}
			err = json.NewDecoder(rc).Decode(&v)
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("%s: version.json: %w", path, err)
			}
			x.version, x.protocol = v.Name, v.Protocol
		}
		if !strings.HasPrefix(zf.Name, "net/minecraft/") || !strings.HasSuffix(zf.Name, ".class") {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		c, err := parseClass(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", zf.Name, err)
		}
		x.classes[c.name] = c
		x.names = append(x.names, c.name)
	}
	if x.protocol == 0 {
		return nil, fmt.Errorf("%s: no version.json", path)
	}
	sort.Strings(x.names)
	for _, n := range x.names {
		if !strings.HasPrefix(n, "net/minecraft/network/") {
			continue
		}
		seen := map[string]bool{}
		for _, f := range x.classes[n].fields {
			if f.access&0x8 == 0 && strings.HasPrefix(f.desc, "L") && !seen[f.desc] {
				seen[f.desc] = true
				x.holders[f.desc] = append(x.holders[f.desc], n)
			}
		}
	}
	return x, nil
}

func top(name string) string {
	if i := strings.IndexByte(name, '$'); i >= 0 {
		return name[:i]
	}
	return name
}

func short(name string) string {
	return strings.ReplaceAll(strings.TrimPrefix(name, "net/minecraft/"), "/", ".")
}

// emit writes a version package's events_gen.go. A Go name another file of the package declares
// (declared) is left out when that is a constant with the same value, else it is an error.
func emit(v *version, sets []*set, declared map[string]events.Decl) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by cmd/eventgen from the %s server jar (protocol %d). DO NOT EDIT.\n\n", v.name, v.protocol)
	fmt.Fprintf(&b, "package %s\n\n", v.pkg)
	b.WriteString(`// Wire constants: numbers sent in packets that are neither registry ids nor enums sent by
// ordinal (entity and level events, game event types, animate actions, flag bits, enum ids...).
// Each set is a Java class's constants (an enum's: the number each constant is sent as); a Go
// constant is the set's prefix and the Java name in camel case. WireConstants has them by the
// set's key and Java name: package version converts them between versions by name, and package
// events compares the versions.

`)
	for _, s := range sets {
		where := ""
		if len(s.Packets) > 0 {
			where = "; sent in " + strings.Join(s.Packets, ", ")
		}
		fmt.Fprintf(&b, "// %s (%s, %s%s).\n", s.Key, s.Rule, s.Type, where)
		var lines, also []string
		for _, n := range s.Order {
			g := events.GoName(s.Prefix, n)
			if d, ok := declared[g]; ok {
				if !d.Const || d.Value != s.Values[n] {
					return nil, fmt.Errorf("%s/%s declares %s, the Go name of %s.%s = %d: rename one", v.pkg, d.File, g, s.Key, n, s.Values[n])
				}
				also = append(also, g+" ("+d.File+")")
				continue
			}
			lines = append(lines, fmt.Sprintf("\t%s = %d // %s\n", g, s.Values[n], n))
		}
		if len(also) > 0 {
			b.WriteString(wrap("Declared by hand with the same values: "+strings.Join(also, ", ")+".", "// ", 96))
		}
		if len(lines) > 0 {
			b.WriteString("const (\n" + strings.Join(lines, "") + ")\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(`// WireConstantSet describes a set of WireConstants.
type WireConstantSet struct {
	Rule    string   // the cmd/eventgen rules that read the set in this version
	Type    string   // the values' Java type: byte, short, int, long or mixed (enum numbers: int)
	Prefix  string   // the prefix of the set's Go constants
	Packets []string // the Java packets with a field of the set's class, or the packet it is (nested in)
}

// WireConstants are the constants above: set key -> Java name -> value.
var WireConstants = map[string]map[string]int64{
`)
	for _, s := range sets {
		fmt.Fprintf(&b, "\t%q: {\n", s.Key)
		for _, n := range s.Order {
			fmt.Fprintf(&b, "\t\t%q: %d,\n", n, s.Values[n])
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n\n// WireConstantSets describes each set of WireConstants.\nvar WireConstantSets = map[string]WireConstantSet{\n")
	for _, s := range sets {
		var ps []string
		for _, p := range s.Packets {
			ps = append(ps, fmt.Sprintf("%q", p))
		}
		pl := "nil"
		if len(ps) > 0 {
			pl = "[]string{" + strings.Join(ps, ", ") + "}"
		}
		fmt.Fprintf(&b, "\t%q: {%q, %q, %q, %s},\n", s.Key, s.Rule, s.Type, s.Prefix, pl)
	}
	b.WriteString("}\n")
	src, err := format.Source(b.Bytes())
	if err != nil {
		return b.Bytes(), err
	}
	return src, nil
}

// wrap breaks text into lines of at most width bytes, each starting with prefix.
func wrap(text, prefix string, width int) string {
	var b strings.Builder
	line := prefix
	for _, w := range strings.Fields(text) {
		if len(line) > len(prefix) && len(line)+1+len(w) > width {
			b.WriteString(line + "\n")
			line = prefix
		}
		if len(line) > len(prefix) {
			line += " "
		}
		line += w
	}
	b.WriteString(line + "\n")
	return b.String()
}
