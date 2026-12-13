package play

import (
	"encoding/hex"
	"testing"

	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

func TestEntityLayouts(t *testing.T) {
	m := &Move{ID: 5, DX: 1, DY: -1, DZ: 2, Yaw: 0x40, Pitch: 0x80, OnGround: true}
	st := &Move{ID: 5, DX: 1, DY: -1, DZ: 2, Ticks: 3, StartImmediately: true}
	lp := &Particles{OverrideLimiter: true, X: 1, Y: 2, Z: 3, DX: 0.5, MaxSpeed: 1, Count: 2, Options: []byte{0x2a}}
	const xyz = "3ff0000000000000" + "4000000000000000" + "4008000000000000"
	for _, c := range []struct {
		name string
		f    func(w *wire.Writer)
		want string
	}{
		{"pos 26.2", func(w *wire.Writer) { MoveEntityPos(w, version.V776, m) }, "05" + "0001ffff0002" + "01"},
		{"pos 26.3", func(w *wire.Writer) { MoveEntityPos(w, version.V777, m) }, "05" + "01" + "0001ffff0002"},
		{"pos_rot 26.2", func(w *wire.Writer) { MoveEntityPosRot(w, version.V776, m) }, "05" + "0001ffff0002" + "4080" + "01"},
		{"pos_rot 26.4", func(w *wire.Writer) { MoveEntityPosRot(w, version.Newest, m) }, "05" + "01" + "0001ffff0002" + "4080"},
		{"stepped 26.2", func(w *wire.Writer) { MoveEntityPos(w, version.V776, st) }, "05" + "0001ffff0002" + "00"},
		{"stepped 26.3", func(w *wire.Writer) { MoveEntityPos(w, version.V777, st) }, "05" + "02" + "03" + "0001ffff0002"},
		{"stepped 26.4", func(w *wire.Writer) { MoveEntityPos(w, version.Newest, st) }, "05" + "02" + "01" + "03" + "0001ffff0002"},
		{"rot 26.2", func(w *wire.Writer) { MoveEntityRot(w, version.V776, m) }, "05" + "4080" + "01"},
		{"rot 26.4", func(w *wire.Writer) { MoveEntityRot(w, version.Newest, m) }, "05" + "01" + "4080"},
		{"particles 26.2", func(w *wire.Writer) { LevelParticles(w, version.V776, lp) },
			"0100" + xyz + "3f000000" + "00000000" + "00000000" + "3f800000" + "00000002" + "2a"},
		{"particles 26.3", func(w *wire.Writer) { LevelParticles(w, version.V777, lp) },
			"2a" + "0100" + xyz + "3f000000" + "00000000" + "00000000" + "3f8000003f8000003f800000" + "02" + "00"},
		{"sign 26.2", func(w *wire.Writer) { OpenSignEditor(w, version.V776, 0, 0, 0, true) }, "0000000000000000" + "01"},
		{"sign 26.4 back", func(w *wire.Writer) { OpenSignEditor(w, version.Newest, 0, 0, 0, false) }, "0000000000000000" + "00"},
		{"animate 26.2", func(w *wire.Writer) { Animate(w, version.V776, 7, AnimateCriticalHit) }, "0704"},
		{"animate 26.4", func(w *wire.Writer) { Animate(w, version.Newest, 7, AnimateCriticalHit) }, "0701"},
	} {
		if got := hexOf(c.f); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	var w wire.Writer
	if id := Swing(&w, version.V776, 7, true); id != v778.ClientboundPlayAnimate || hex.EncodeToString(w.B) != "0703" {
		t.Errorf("26.2 swing: %d %x", id, w.B)
	}
	w.B = w.B[:0]
	if id := Swing(&w, version.Newest, 7, false); id != v778.ClientboundPlaySwingAnimation || hex.EncodeToString(w.B) != "07000106" {
		t.Errorf("26.4 swing: %d %x", id, w.B)
	}
}

func TestReadSignUpdate(t *testing.T) {
	for _, v := range []*version.Version{version.V776, version.V777, version.Newest} {
		var w wire.Writer
		w.Position(1, 2, 3)
		if before26_3(v) {
			w.Bool(true)
		}
		for _, l := range []string{"a", "b", "c", "d"} {
			w.String(l)
		}
		if !before26_3(v) {
			w.VarInt(1)
		}
		r := wire.NewReader(w.B)
		x, y, z, lines, front := ReadSignUpdate(r, v)
		if r.Err != nil || x != 1 || y != 2 || z != 3 || lines != [4]string{"a", "b", "c", "d"} || !front {
			t.Errorf("%d: %d %d %d %q %v %v", v.Protocol, x, y, z, lines, front, r.Err)
		}
	}
}
