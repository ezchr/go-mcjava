package layout

import (
	"fmt"
	"path"
	"strings"
	"testing"
)

// Supported are the protocol packages with a layout_gen.json, oldest first. Add a new version
// here when its signatures are generated (see the README's generator section).
var Supported = []string{"v776", "v777", "v778"}

func load(t *testing.T, pkg string) *File {
	t.Helper()
	f, err := Load("../" + pkg + "/layout_gen.json")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestLayoutsHandled fails when a packet or codec signature differs between two consecutive
// supported versions and Handled has no entry for it, and when an entry of Handled matches no
// difference.
func TestLayoutsHandled(t *testing.T) {
	used := map[string]bool{}
	for i := 1; i < len(Supported); i++ {
		a, b := load(t, Supported[i-1]), load(t, Supported[i])
		for _, c := range Diff(a, b) {
			if c.What != "changed" {
				continue // new and removed packets are a matter of ids (cmd/javagen, version)
			}
			if _, ok := Handled[c.Key]; ok {
				used[c.Key] = true
				continue
			}
			found := false
			for k := range Handled {
				if ok, _ := path.Match(k, c.Key); ok {
					used[k], found = true, true
				}
			}
			if !found {
				t.Errorf("%s -> %s: %s (%s) changed and has no entry in layout.Handled:\n\t%s", a.Version, b.Version, c.Key, c.Kind, c.Hunks)
			}
		}
	}
	for k := range Handled {
		if !used[k] {
			t.Errorf("layout.Handled has %q, which matches no changed codec", k)
		}
	}
}

// The known 26.3 -> 26.4 changes are found.
func TestKnown264(t *testing.T) {
	a, b := load(t, "v777"), load(t, "v778")
	ch := map[string]string{}
	for _, c := range Diff(a, b) {
		ch[c.Key] = c.What + " " + c.Hunks
	}
	for key, want := range map[string]string{
		"world.item.component.Consumable.STREAM_CODEC":                           "+[optional]",
		"network.protocol.game.ClientboundEntityPositionSyncPacket.STREAM_CODEC": "+[Float]",
		"network.protocol.game.CommonPlayerSpawnInfo.STREAM_CODEC":               "-[Long]",
		"world.item.equipment.Equippable.STREAM_CODEC":                           "+[optional]",
		"world.level.chunk.Strategy":                                             "m:createForBiomes",
	} {
		if !strings.Contains(ch[key], want) {
			t.Errorf("%s: %q, want it to contain %q", key, ch[key], want)
		}
	}
	if s := fmt.Sprint(ch["network.protocol.game.CommonPlayerSpawnInfo.STREAM_CODEC"]); strings.Count(s, "-[") != 2 {
		t.Errorf("spawn info: want the seed and the debug flag gone: %s", s)
	}
}

func TestHunks(t *testing.T) {
	if got := Hunks("a b c", "a x c"); got != "after a: -[b] +[x] (before c)" {
		t.Errorf("%q", got)
	}
	if got := Hunks("a b", "a b"); got != "" {
		t.Errorf("%q", got)
	}
}
