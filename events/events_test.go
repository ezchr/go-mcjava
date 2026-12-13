package events

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	v776 "github.com/ezchr/go-mcjava/v776"
	v777 "github.com/ezchr/go-mcjava/v777"
	v778 "github.com/ezchr/go-mcjava/v778"
)

// supported are the version packages, oldest first. Adding a version: append it here and in
// cmd/eventgen's -versions, regenerate, and say in Handled how each difference is dealt with.
var supported = []struct {
	pkg   string
	sets  Sets
	about map[string]setInfo
}{
	{"v776", v776.WireConstants, info(v776.WireConstantSets)},
	{"v777", v777.WireConstants, info(v777.WireConstantSets)},
	{"v778", v778.WireConstants, info(v778.WireConstantSets)},
}

// setInfo is a version package's WireConstantSet.
type setInfo struct {
	Rule, Type, Prefix string
	Packets            []string
}

func info[S ~struct {
	Rule, Type, Prefix string
	Packets            []string
}](m map[string]S) map[string]setInfo {
	out := map[string]setInfo{}
	for k, s := range m {
		out[k] = setInfo(s)
	}
	return out
}

// TestWireConstantsHandled fails on a difference between two consecutive supported versions that
// Handled does not cover, and on a Handled entry that matches no difference.
func TestWireConstantsHandled(t *testing.T) {
	used := map[string]bool{}
	for i := 1; i < len(supported); i++ {
		a, b := supported[i-1], supported[i]
		for _, c := range Diff(a.sets, b.sets) {
			k := c.Key()
			if _, ok := Handled[k]; ok {
				used[k] = true
				continue
			}
			found := false
			for p := range Handled {
				if Covers(p, c) {
					used[p], found = true, true
				}
			}
			if !found {
				t.Errorf("%s -> %s: %s %s (%d -> %d) is not in Handled: convert it in package version (WireConstant, wireRenames) or write how go-mcjava deals with it",
					a.pkg, b.pkg, k, c.What, c.Old, c.New)
			}
		}
	}
	for k := range Handled {
		if !used[k] {
			t.Errorf("Handled[%q] matches no difference between the supported versions", k)
		}
	}
}

// TestReports checks that events/diff_O_N.md are the reports of the generated tables, with
// Handled's current text.
func TestReports(t *testing.T) {
	for i := 1; i < len(supported); i++ {
		a, err := ParseFile(filepath.Join("..", supported[i-1].pkg, "events_gen.go"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseFile(filepath.Join("..", supported[i].pkg, "events_gen.go"))
		if err != nil {
			t.Fatal(err)
		}
		var want bytes.Buffer
		WriteReport(&want, a, b)
		name := fmt.Sprintf("diff_%d_%d.md", a.Protocol, b.Protocol)
		got, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(got, want.Bytes()) {
			t.Errorf("events/%s is not the current report (err %v): go run ./cmd/eventgen -diff %s/events_gen.go,%s/events_gen.go -report events/%s",
				name, err, supported[i-1].pkg, supported[i].pkg, name)
		}
	}
}

// TestParseFile reads each generated file back and compares it with the compiled table.
func TestParseFile(t *testing.T) {
	for _, s := range supported {
		f, err := ParseFile(filepath.Join("..", s.pkg, "events_gen.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(f.Sets, s.sets) {
			t.Errorf("%s: ParseFile differs from WireConstants", s.pkg)
		}
		if f.Protocol == 0 || f.Version == "" || "v"+fmt.Sprint(f.Protocol) != s.pkg {
			t.Errorf("%s: header version %q protocol %d", s.pkg, f.Version, f.Protocol)
		}
	}
}

// TestDeclared checks the constants cmd/eventgen left out because a hand-written file of the
// version package declares them: they must still have the jar's values.
func TestDeclared(t *testing.T) {
	for _, s := range supported {
		decl, err := Declared(filepath.Join("..", s.pkg), "events_gen.go")
		if err != nil {
			t.Fatal(err)
		}
		for key, names := range s.sets {
			for name, value := range names {
				g := GoName(s.about[key].Prefix, name)
				if d, ok := decl[g]; ok && (!d.Const || d.Value != value) {
					t.Errorf("%s/%s: %s is %s.%s = %d in the jar", s.pkg, d.File, g, key, name, value)
				}
			}
		}
	}
}

// TestKnown pins differences the play package relies on.
func TestKnown(t *testing.T) {
	const animate = "network.protocol.game.ClientboundAnimatePacket"
	for _, c := range []struct {
		sets      Sets
		set, name string
		want      int64
	}{
		{v776.WireConstants, animate, "CRITICAL_HIT", 4},
		{v777.WireConstants, animate, "CRITICAL_HIT", 1},
		{v776.WireConstants, animate, "SWING_OFF_HAND", 3},
		{v778.WireConstants, "world.level.block.LevelEvent", "PARTICLES_AND_SOUND_DESTROY_BLOCK", 2001},
		{v776.WireConstants, "world.level.block.LevelEvent", "PARTICLES_DESTROY_BLOCK", 2001},
		{v778.WireConstants, "world.entity.EntityEvent", "DEATH", 3},
		{v778.WireConstants, "network.protocol.game.ClientboundGameEventPacket$Type", "LEVEL_CHUNKS_LOAD_START", 13},
		{v778.WireConstants, "network.protocol.game.ClientboundPlayerAbilitiesPacket", "FLAG_CAN_FLY", 4},
	} {
		if got, ok := c.sets[c.set][c.name]; !ok || got != c.want {
			t.Errorf("%s.%s = %d (%v), want %d", c.set, c.name, got, ok, c.want)
		}
	}
	if _, ok := v777.WireConstants[animate]["SWING_MAIN_HAND"]; ok {
		t.Error("26.3 still has SWING_MAIN_HAND")
	}
}

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, key string
		want         bool
	}{
		{"world.entity.EntityEvent.*", "world.entity.EntityEvent.BOAT_SINK", true},
		{"world.entity.EntityEvent.*", "world.entity.EntityEvent", false},
		{"world.*.PathType#id.*", "world.level.pathfinder.PathType#id.COCOA", false},
		{"world.level.*.PathType#id.*", "world.level.pathfinder.PathType#id.COCOA", true},
	} {
		if got := match(c.pattern, c.key); got != c.want {
			t.Errorf("match(%q, %q) = %v", c.pattern, c.key, got)
		}
	}
}

func TestGoName(t *testing.T) {
	for _, c := range [][3]string{
		{"Animate", "SWING_MAIN_HAND", "AnimateSwingMainHand"},
		{"LivingEntity", "LIVING_ENTITY_FLAG_IS_USING", "LivingEntityFlagIsUsing"},
		{"GameEvent", "LEVEL_CHUNKS_LOAD_START", "GameEventLevelChunksLoadStart"},
	} {
		if got := GoName(c[0], c[1]); got != c[2] {
			t.Errorf("GoName(%q, %q) = %q", c[0], c[1], got)
		}
	}
	if !strings.HasPrefix(GoName("X", "A__B"), "XAB") {
		t.Error("GoName keeps empty words")
	}
}

func TestCovers(t *testing.T) {
	const le = "world.level.block.LevelEvent"
	for _, c := range []struct {
		k    string
		c    Change
		want bool
	}{
		{le + ".SOUND_*", Change{Set: le, Name: "SOUND_ICICLE_LAND", What: Added}, true},
		{le + ".SOUND_*", Change{Set: le, Name: "SOUND_FIREWORK_SHOOT", What: Removed}, false},
		{le + ".SOUND_*", Change{Set: le, Name: "SOUND_X", What: Changed}, false},
		{le + ".*", Change{Set: le, Name: "SOUND_X", What: Changed}, true},
		{le + ".SOUND_X", Change{Set: le, Name: "SOUND_X", What: Changed}, true},
		{"core.component.BlockTransformer$*#id", Change{Set: "core.component.BlockTransformer$DropStrategy#id", What: SetAdded}, true},
		{"world.*", Change{Set: le, What: SetAdded}, false},
	} {
		if got := Covers(c.k, c.c); got != c.want {
			t.Errorf("Covers(%q, %s %s) = %v", c.k, c.c.Key(), c.c.What, got)
		}
	}
}
