package item

import (
	"testing"

	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// The equippable component in each version's form, read the way Mojang's Equippable.STREAM_CODEC
// does: 26.4 (778) has a presence flag before the equip sound and before the shearing sound, 26.3
// and 26.2 have neither. A client that reads it otherwise is kicked with "Failed to decode packet".
func TestEquippableWireForm(t *testing.T) {
	e := &Equippable{Slot: EquipSlotHead, EquipSound: "minecraft:item.armor.equip_diamond", Model: "test:ruby",
		Dispensable: true, Swappable: true, DamageOnHurt: true}
	for _, c := range []struct {
		p   *Proto
		opt bool
	}{{nil, true}, {For(version.Newest), true}, {For(version.V777), false}, {For(version.V776), false}} {
		var s Stack
		s.Count, s.ID = 1, 1
		s.Equippable = e
		s.Add(CompEquippable)
		var w wire.Writer
		s.EncodeFor(&w, c.p)
		r := wire.NewReader(w.B)
		r.VarInt() // count
		r.VarInt() // item
		if a, d := r.VarInt(), r.VarInt(); a != 1 || d != 0 {
			t.Fatalf("%d: patch %d/%d", c.p.protocol(), a, d)
		}
		r.VarInt() // component type
		sound := func(what string) {
			if c.opt && !r.Bool() {
				t.Fatalf("%d: no %s", c.p.protocol(), what)
			}
			if r.VarInt() != 0 {
				t.Fatalf("%d: %s not inline", c.p.protocol(), what)
			}
			r.String(32767)
			if r.Bool() {
				r.Float32()
			}
		}
		if slot := r.VarInt(); slot != EquipSlotHead {
			t.Fatalf("%d: slot %d", c.p.protocol(), slot)
		}
		sound("equip sound")
		if !r.Bool() || r.String(32767) != "test:ruby" {
			t.Fatalf("%d: asset", c.p.protocol())
		}
		if r.Bool() || r.Bool() { // camera overlay, allowed entities
			t.Fatalf("%d: overlay or entities", c.p.protocol())
		}
		for range 5 {
			r.Bool()
		}
		sound("shearing sound")
		if r.Err != nil || r.Off != len(w.B) {
			t.Fatalf("%d: %v, %d of %d bytes read", c.p.protocol(), r.Err, r.Off, len(w.B))
		}
		var back Stack
		back.DecodeFor(wire.NewReader(w.B), c.p)
		if back.Equippable == nil || *back.Equippable != *e {
			t.Errorf("%d: decoded %+v", c.p.protocol(), back.Equippable)
		}
	}
}
