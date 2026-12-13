package limits

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/layout"
	"github.com/ezchr/go-mcjava/version"
)

// TestTables checks that there is a table for every supported version, oldest first, and that
// every Set field has a value in each.
func TestTables(t *testing.T) {
	for _, err := range Errors() {
		t.Error(err)
	}
	if len(Tables) != len(version.All) {
		t.Fatalf("%d limit tables for %d versions: add the new version's vNNN/limits_gen.go to Tables", len(Tables), len(version.All))
	}
	for i, tb := range Tables {
		v := version.ByProtocol(int32(tb.Protocol))
		if v == nil || v.Name != tb.Version {
			t.Errorf("table %s (%d) is not a supported version", tb.Version, tb.Protocol)
		}
		if i > 0 && tb.Protocol <= Tables[i-1].Protocol {
			t.Errorf("Tables are not oldest first: %d after %d", tb.Protocol, Tables[i-1].Protocol)
		}
		if len(tb.Sigs) < 100 || len(tb.Consts) < 20 {
			t.Errorf("%s: %d codecs and %d constants: a broken extraction?", tb.Version, len(tb.Sigs), len(tb.Consts))
		}
	}
}

// TestFor checks the version a protocol gets the limits of, with the handshake host limit 26.4
// raised.
func TestFor(t *testing.T) {
	for p, want := range map[int32]int{0: 255, 776: 255, 777: 255, 778: 1024, math.MaxInt32: 1024} {
		if got := For(p).HandshakeHost; got != want {
			t.Errorf("For(%d).HandshakeHost = %d, want %d", p, got, want)
		}
	}
	if Newest() != For(math.MaxInt32) {
		t.Error("Newest is not the newest version's limits")
	}
	if For(777).LoginKey != 0 || For(778).LoginKey != 256+128 {
		t.Errorf("LoginKey: %d in 26.3, %d in 26.4", For(777).LoginKey, For(778).LoginKey)
	}
}

// TestKnownChange checks that the 26.4 handshake host limit (255 -> 1024) shows in the diff, on
// both the codec and the constant.
func TestKnownChange(t *testing.T) {
	var codec, constant bool
	for _, c := range Diff(Tables[1], Tables[2]) {
		switch c.Key {
		case "network.protocol.handshake.ClientIntentionPacket.STREAM_CODEC":
			codec = c.What == "changed" && c.Read == "-[Utf(255)] +[Utf(1024)]"
		case "const:network.protocol.handshake.ClientIntentionPacket.MAX_HOST_LENGTH":
			constant = c.What == "changed" && c.Old == "255" && c.New == "1024"
		}
	}
	if !codec || !constant {
		t.Errorf("26.3 -> 26.4 does not show the handshake host limit 255 -> 1024 (codec %v, constant %v)", codec, constant)
	}
}

func TestPick(t *testing.T) {
	tb := &Table{Version: "test", Sigs: map[string]string{
		"A": "w:Utf(32767)@host r:Utf(255) list(8)@x list(16)@y Nbt(2097152,512)@tag",
		"B": "r:max(2097152)@data r:ByteArray(2048)@light",
	}, Consts: map[string]int64{"C.MAX": 7}}
	for sel, want := range map[string]int64{
		"A r:Utf#0":                             255,
		"A w:Utf#0":                             32767,
		"A r:list#1":                            16,
		"A r:list@y#0":                          16,
		"A r:Nbt#0.1":                           512,
		"const:C.MAX":                           7,
		"B r:ByteArray@data#0 | B r:max@data#0": 2097152,
	} {
		if got, err := Pick(tb, sel); err != nil || got != want {
			t.Errorf("Pick(%q) = %d, %v; want %d", sel, got, err, want)
		}
	}
	for _, sel := range []string{"A r:Utf#1", "A w:list@z#0", "B r:ByteArray@data#0", "Z r:Utf#0", "const:D", "A Utf#0"} {
		if v, err := Pick(tb, sel); err == nil {
			t.Errorf("Pick(%q) = %d, want an error", sel, v)
		}
	}
}

func TestParseToken(t *testing.T) {
	for _, s := range []string{"Utf(255)", "r:Utf(255)", "w:Nbt(*,512)@tag", "FixedBitSet(20)@acknowledged", "list(*)"} {
		tk, err := ParseToken(s)
		if err != nil || tk.String() != s {
			t.Errorf("ParseToken(%q) = %v, %v", s, tk, err)
		}
	}
	if _, err := ParseToken("Utf"); err == nil {
		t.Error("ParseToken(Utf) did not fail")
	}
}

// needsHandling reports whether a change between two versions needs a Handled entry: a limit
// that changed, or a codec that exists in both versions but has limits in one only. A codec
// that is new (or gone) has no older (newer) form to compare, and its layout change is
// layout.Handled's.
func needsHandling(c Change, la, lb *layout.File) bool {
	switch c.What {
	case "changed":
		return true
	case "added":
		_, ok := la.Entries[c.Key]
		return ok
	case "removed":
		_, ok := lb.Entries[c.Key]
		return ok
	}
	return false
}

// TestLimitsHandled fails when a limit differs between two supported versions and Handled has no
// entry for it: go-mcjava has to take the limit per version (a Set field, its readers' tests
// check it) or say why it doesn't need to. It also fails on entries that match no change, on
// entries naming no Set field, and on a Set field that differs between versions with no entry.
func TestLimitsHandled(t *testing.T) {
	used := map[string]bool{}
	named := map[string]bool{}
	for i := 1; i < len(Tables); i++ {
		a, b := Tables[i-1], Tables[i]
		la, err := layout.Load(fmt.Sprintf("../v%d/layout_gen.json", a.Protocol))
		if err != nil {
			t.Fatal(err)
		}
		lb, err := layout.Load(fmt.Sprintf("../v%d/layout_gen.json", b.Protocol))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range Diff(a, b) {
			if !needsHandling(c, la, lb) {
				continue
			}
			k, h, ok := match(c.Key)
			if !ok {
				t.Errorf("%s -> %s: %s %s (read %s, write %s) is not in limits.Handled", a.Version, b.Version, c.Key, c.What, c.Read, c.Write)
				continue
			}
			used[k] = true
			if f, ok := strings.CutPrefix(h, "Set."); ok {
				f, _, _ = strings.Cut(f, ":")
				named[f] = true
				if _, ok := (&Set{}).Get(f); !ok {
					t.Errorf("Handled[%q] names Set.%s, which is not a limit of Set", k, f)
				}
			}
		}
		sa, sb := For(int32(a.Protocol)), For(int32(b.Protocol))
		for _, f := range Fields() {
			va, _ := sa.Get(f.Name)
			vb, _ := sb.Get(f.Name)
			if va != vb && !named[f.Name] {
				t.Errorf("Set.%s is %d in %s and %d in %s, but no Handled entry names it", f.Name, va, a.Version, vb, b.Version)
			}
		}
	}
	for k := range Handled {
		if !used[k] {
			t.Errorf("Handled[%q] matches no change between supported versions: remove it", k)
		}
	}
}
