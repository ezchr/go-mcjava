package play

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

func hexOf(f func(w *wire.Writer)) string {
	var w wire.Writer
	f(&w)
	return hex.EncodeToString(w.B)
}

// Parser ids and properties from the registries reports of each version.
func TestWriteArgument(t *testing.T) {
	for _, c := range []struct {
		v    *version.Version
		a    Argument
		want string
	}{
		{version.Newest, ArgWord, "3e"},
		{version.Newest, ArgGreedy, "14"},
		{version.Newest, ArgInteger, "1800"},
		{version.Newest, ArgEntity, "0c03"},
		{version.Newest, ArgVec3, "3d01"},
		{version.Newest, ArgBool, "04"},
		{version.V777, ArgWord, "0500"},
		{version.V777, ArgGreedy, "0502"},
		{version.V777, ArgDouble, "0200"},
		{version.V777, ArgVec3, "0a"},
		{version.V776, ArgEntity, "0603"},
	} {
		if got := hexOf(func(w *wire.Writer) { WriteArgument(w, c.v, c.a, 3) }); got != c.want {
			t.Errorf("%s arg %d: %s, want %s", c.v.Name, c.a, got, c.want)
		}
	}
}

func TestPlayerAction(t *testing.T) {
	for _, c := range []struct {
		v        *version.Version
		in, want int32
	}{
		{version.Newest, 7, 7}, {version.Newest, 9, 9},
		{version.V777, 6, 6}, {version.V777, 7, 8}, {version.V777, 8, 9},
		{version.V776, 0, 0}, {version.V776, 1, 2}, {version.V776, 6, 8}, {version.V776, 7, 9},
		{version.V776, 8, -1}, {version.V777, 9, -1}, {version.Newest, 10, -1},
	} {
		if got := PlayerAction(c.v, c.in); got != c.want {
			t.Errorf("%s %d: %d, want %d", c.v.Name, c.in, got, c.want)
		}
	}
}

// 26.4 drops the seed (8 bytes) and the debug flag; the position sync gains 4 bytes of head yaw.
func TestLayouts(t *testing.T) {
	s := &SpawnInfo{Dimension: "minecraft:overworld", PreviousGameMode: -1, SeaLevel: 63}
	n := hexOf(func(w *wire.Writer) { WriteSpawnInfo(w, version.Newest, s) })
	o := hexOf(func(w *wire.Writer) { WriteSpawnInfo(w, version.V777, s) })
	if len(o)-len(n) != 2*9 {
		t.Errorf("spawn info: %s vs %s", n, o)
	}
	var a, b, c wire.Writer
	EntityPositionSync(&a, version.Newest, 1, 0, 0, 0, 1, 2, 3, true)
	EntityPositionSync(&b, version.V777, 1, 0, 0, 0, 1, 2, 3, true)
	if len(a.B)-len(b.B) != 4 || !bytes.Equal(a.B[:len(b.B)-1], b.B[:len(b.B)-1]) {
		t.Errorf("position sync: %x vs %x", a.B, b.B)
	}
	EntityPositionSync(&c, version.V776, 1, 1, 2, 3, 4, 5, 6, true)
	want262 := "01" + "3ff0000000000000" + "4000000000000000" + "4008000000000000" +
		strings.Repeat("0000000000000000", 3) + "40800000" + "40a00000" + "01"
	if hex.EncodeToString(c.B) != want262 {
		t.Errorf("26.2 position sync: %x, want %s", c.B, want262)
	}
	// 26.2: game modes as bytes, no previous mode as -1; 26.3: VarInts, none as 0.
	s.GameMode = 1
	if got := hexOf(func(w *wire.Writer) { WriteSpawnInfo(w, version.V776, s) }); !strings.Contains(got, "0000000000000000"+"01ff"+"00") {
		t.Errorf("26.2 spawn info: %s", got)
	}
	if got := hexOf(func(w *wire.Writer) { WriteSpawnInfo(w, version.V777, s) }); !strings.Contains(got, "0000000000000000"+"0100"+"00") {
		t.Errorf("26.3 spawn info: %s", got)
	}
	if AddEntityMotion(&a, version.V777, 1, 0, 0, 0) {
		t.Error("add_entity_motion for 26.3")
	}
}

// Parsers whose properties changed in 26.4, from their 26.3 form (ids from the registries
// reports: 26.4 time 58, vec2 60, loot_table 32, slot_source 50, resource 43; 26.3 time 43,
// vec2 11, resource_key 47).
func TestWriteParser(t *testing.T) {
	for _, c := range []struct {
		v     *version.Version
		name  string
		props string
		want  string
	}{
		{version.Newest, "minecraft:time", "00000014", "3a0100000014"}, // a minimum of 20 ticks
		{version.V777, "minecraft:time", "00000014", "2b00000014"},
		{version.Newest, "minecraft:vec2", "", "3c01"},
		{version.V777, "minecraft:vec2", "", "0b"},
		{version.Newest, "minecraft:loot_table", "", "2002"},
		{version.Newest, "minecraft:slot_source", "", "3205"},
		{version.Newest, "minecraft:resource_key", "0b6d696e6563726166743a78", "2b0b6d696e6563726166743a78"},
		{version.V777, "minecraft:resource_key", "0b6d696e6563726166743a78", "2f0b6d696e6563726166743a78"},
		{version.Newest, "brigadier:float", "0100000000", "0f0100000000"},
	} {
		props, _ := hex.DecodeString(c.props)
		if got := hexOf(func(w *wire.Writer) { WriteParser(w, c.v, c.name, props) }); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.v.Name, c.name, got, c.want)
		}
	}
}

func TestWriteSuggestion(t *testing.T) {
	if got := hexOf(func(w *wire.Writer) { WriteSuggestion(w, version.Newest, "minecraft:summonable_entities") }); got != "02" {
		t.Errorf("26.4: %s", got)
	}
	if got := hexOf(func(w *wire.Writer) { WriteSuggestion(w, version.V777, "minecraft:available_sounds") }); got != "1a"+hex.EncodeToString([]byte("minecraft:available_sounds")) {
		t.Errorf("26.3: %s", got)
	}
}

// bubble_column_up (84) and current_down (83) carry a float in 26.4 only; flame has no data.
func TestWriteParticle(t *testing.T) {
	for _, c := range []struct {
		v    *version.Version
		name string
		data string
		want string
	}{
		{version.Newest, "minecraft:current_down", "", "533f000000"},
		{version.Newest, "minecraft:bubble_column_up", "3e800000", "543e800000"},
		{version.V777, "minecraft:bubble_column_up", "3e800000", "54"},
		{version.V777, "minecraft:flame", "", "27"},
	} {
		data, _ := hex.DecodeString(c.data)
		if got := hexOf(func(w *wire.Writer) { WriteParticle(w, c.v, c.name, data) }); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.v.Name, c.name, got, c.want)
		}
	}
}

// 26.3 ends explode with the play-sound flag; 26.2 has none.
func TestExplode262(t *testing.T) {
	e := &Explosion{Sound: []byte{1}, Particle: []byte{2}, BlockParticles: []byte{0}}
	a := hexOf(func(w *wire.Writer) { Explode(w, version.V777, e) })
	b := hexOf(func(w *wire.Writer) { Explode(w, version.V776, e) })
	if a != b+"01" {
		t.Errorf("26.3 %s, 26.2 %s", a, b)
	}
}
