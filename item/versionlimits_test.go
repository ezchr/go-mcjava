package item

import (
	"errors"
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/limits/limitstest"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// TestVersionLimits checks that stacks from a client (or a server) of each version are read with
// that version's component limits: a value at the limit is kept, one over it refused.
func TestVersionLimits(t *testing.T) {
	stone := v778.Builtin["minecraft:item"]["minecraft:stone"]
	str := func(n int) string { return strings.Repeat("a", n) }
	// stack is a stone with component t (a newest type) of value, in the wire form of p's
	// version; delimited is the client's form.
	stack := func(p *Proto, t int32, value []byte, delimited bool) []byte {
		ct := t
		if p != nil {
			ct = mapID(p.comps, t)
		}
		var w wire.Writer
		w.VarInt(1)
		w.VarInt(p.Item(stone))
		w.VarInt(1)
		w.VarInt(0)
		w.VarInt(ct)
		if delimited {
			w.VarInt(int32(len(value)))
		}
		w.Raw(value)
		return w.B
	}
	// component probes component t: value(p, n) is its value with n of what is limited.
	component := func(t int32, value func(p *Proto, n int) []byte) limitstest.Probe {
		return func(proto int32, n int) error {
			p := For(version.ByProtocol(proto))
			for _, delimited := range []bool{false, true} {
				var s Stack
				r := wire.NewReader(stack(p, t, value(p, n), delimited))
				if delimited {
					s.DecodeUntrustedFor(r, p)
				} else {
					s.DecodeFor(r, p)
				}
				if r.Err != nil {
					return r.Err
				}
				if !s.Added.Has(t) && s.rawIndex(t) < 0 {
					return errors.New("component left out")
				}
			}
			return nil
		}
	}
	list := func(n int, elem func(w *wire.Writer)) []byte {
		var w wire.Writer
		w.VarInt(int32(n))
		for range n {
			elem(&w)
		}
		return w.B
	}
	profile := func(name string, props int, pname, pvalue, psig string) []byte {
		var w wire.Writer
		w.Bool(true) // a complete profile: id, name, properties
		w.UUID([16]byte{1})
		w.String(name)
		w.VarInt(int32(props))
		for range props {
			w.String(pname)
			w.String(pvalue)
			w.Bool(psig != "")
			if psig != "" {
				w.String(psig)
			}
		}
		for range 4 {
			w.Bool(false) // body, cape, elytra, model
		}
		return w.B
	}
	hashed := func(added, removed int) limitstest.Probe {
		return func(proto int32, n int) error {
			p := For(version.ByProtocol(proto))
			var w wire.Writer
			w.Bool(true)
			w.VarInt(p.Item(stone))
			w.VarInt(1)
			a, rm := added, removed
			if a < 0 {
				a = n
			} else {
				rm = n
			}
			w.VarInt(int32(a))
			for range a {
				w.VarInt(0)
				w.Int32(0)
			}
			w.VarInt(int32(rm))
			for range rm {
				w.VarInt(0)
			}
			var h HashedStack
			r := wire.NewReader(w.B)
			h.DecodeFor(r, p)
			return r.Err
		}
	}
	limitstest.Run(t, "item", map[string]any{
		"Lore": component(CompLore, func(_ *Proto, n int) []byte {
			return list(n, func(w *wire.Writer) { w.Raw([]byte{nbtString, 0, 1, 'a'}) })
		}),
		"Container": component(CompContainer, func(_ *Proto, n int) []byte {
			return list(n, func(w *wire.Writer) { w.Bool(false) })
		}),
		"ChargedProjectiles": component(CompChargedProjectiles, func(p *Proto, n int) []byte {
			return list(n, func(w *wire.Writer) {
				w.VarInt(p.Item(stone))
				w.VarInt(1)
				w.VarInt(0)
				w.VarInt(0)
			})
		}),
		"FireworkExplosions": component(CompFireworks, func(_ *Proto, n int) []byte {
			return append([]byte{1}, list(n, func(w *wire.Writer) { w.Raw([]byte{0, 0, 0, 0, 0}) })...)
		}),
		"ComponentPredicates": component(CompCanBreak, func(_ *Proto, n int) []byte {
			// One block predicate: no blocks, properties or NBT, no exact components, n
			// predicates of type 0 with a byte tag.
			return append([]byte{1, 0, 0, 0, 0}, list(n, func(w *wire.Writer) { w.Raw([]byte{1, 0, 1, 0}) })...)
		}),
		"ProfileName": component(CompProfile, func(_ *Proto, n int) []byte {
			return profile(str(n), 0, "", "", "")
		}),
		"ProfileProperties": component(CompProfile, func(_ *Proto, n int) []byte {
			return profile("a", n, "textures", "v", "")
		}),
		"ProfilePropertyName": component(CompProfile, func(_ *Proto, n int) []byte {
			return profile("a", 1, str(n), "v", "")
		}),
		"ProfilePropertyValue": component(CompProfile, func(_ *Proto, n int) []byte {
			return profile("a", 1, "textures", str(n), "")
		}),
		"ProfilePropertySignature": component(CompProfile, func(_ *Proto, n int) []byte {
			return profile("a", 1, "textures", "v", str(n))
		}),
		"BookPages": component(CompWritableBookContent, func(_ *Proto, n int) []byte {
			return list(n, func(w *wire.Writer) {
				w.String("a")
				w.Bool(false)
			})
		}),
		"BookPage": component(CompWritableBookContent, func(_ *Proto, n int) []byte {
			return list(1, func(w *wire.Writer) {
				w.String(str(n))
				w.Bool(false)
			})
		}),
		"BookTitle": component(CompWrittenBookContent, func(_ *Proto, n int) []byte {
			var w wire.Writer
			w.String(str(n))
			w.Bool(false)
			w.String("author")
			w.VarInt(0)
			w.VarInt(0)
			w.Bool(false)
			return w.B
		}),
		"PotDecorations": component(CompPotDecorations, func(p *Proto, n int) []byte {
			return list(n, func(w *wire.Writer) { w.VarInt(p.Item(stone)) }) // 26.2's list of item ids
		}),
		"HashedComponents": hashed(-1, 0),
		"HashedRemoved":    hashed(0, -1),
		"NBTDepth":         limitstest.Fixed(maxNBTDepth),
	})
}
