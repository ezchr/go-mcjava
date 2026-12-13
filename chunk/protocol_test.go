package chunk

import (
	"bytes"
	"testing"

	"github.com/ezchr/go-mcjava/wire"
)

// TestProtocolLayoutsBytes encodes one column, byte for byte, for each protocol and decodes it
// back with a decoder of the same protocol. The section holds two biomes (lower half plains,
// upper half biome 7), so 26.4 (778) writes per-block biomes and 26.3 (777) and 26.2 (776) the
// 4x4x4 cells; the sky light has one empty section, which 26.3 and 26.4 send as a byte mask and
// 26.2 as a long array.
func TestProtocolLayoutsBytes(t *testing.T) {
	var s Section
	s.Fill(air, plains)
	for i := 32; i < SectionBiomes; i++ {
		s.Biomes[i] = 7
	}
	cells := []byte{1, 2, plains, 7, 0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0}
	fine := []byte{1, 2, plains, 7}
	for i := 0; i < 64; i++ {
		b := byte(0)
		if i >= 32 {
			b = 0xff
		}
		fine = append(fine, b, b, b, b, b, b, b, b)
	}
	byteMasks := []byte{0, 0, 1, 0x02, 0, 0, 0}
	longMasks := []byte{0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0x02, 0, 0, 0}
	for _, tc := range []struct {
		protocol int32
		biomes   []byte
		light    []byte
	}{
		{776, cells, longMasks},
		{777, cells, byteMasks},
		{778, fine, byteMasks},
	} {
		sec := append([]byte{0, 0, 0, 0, 0, 0}, tc.biomes...) // counts, single-value air
		want := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0}             // x, z, no heightmaps
		want = wire.AppendVarInt(want, int32(len(sec)))
		want = append(want, sec...)
		want = append(want, 0) // no block entities
		want = append(want, tc.light...)

		c := Column{Sections: []Section{s}, SkyLight: []Light{{}, {State: LightEmpty}, {}}, BlockLight: make([]Light, 3)}
		var w wire.Writer
		enc := NewEncoder(tc.protocol, VanillaBlockStates, VanillaBiomes)
		if enc.Protocol() != tc.protocol {
			t.Fatalf("%d: encoder protocol %d", tc.protocol, enc.Protocol())
		}
		if err := enc.Encode(&w, &c); err != nil {
			t.Fatalf("%d: %v", tc.protocol, err)
		}
		if !bytes.Equal(w.B, want) {
			i := firstDiff(w.B, want)
			t.Fatalf("%d: differs at byte %d of %d/%d", tc.protocol, i, len(w.B), len(want))
		}
		var got Column
		r := wire.NewReader(w.B)
		if err := NewDecoder(tc.protocol, VanillaBlockStates, VanillaBiomes).Decode(r, &got); err != nil {
			t.Fatalf("%d: decode: %v", tc.protocol, err)
		}
		if r.Len() != 0 || len(got.Sections) != 1 || got.Sections[0].Biomes != s.Biomes || got.SkyLight[1].State != LightEmpty {
			t.Fatalf("%d: decoded column differs", tc.protocol)
		}
		if (tc.protocol >= 778) != (len(got.Sections[0].BlockBiomes) == SectionBlocks) {
			t.Fatalf("%d: per-block biomes %d", tc.protocol, len(got.Sections[0].BlockBiomes))
		}
	}
}

// An encoder or decoder without a known protocol is a mistake, not the newest layout.
func TestUnknownProtocolPanics(t *testing.T) {
	for _, p := range []int32{0, 775, 779} {
		for name, f := range map[string]func(){
			"encoder": func() { NewEncoder(p, VanillaBlockStates, VanillaBiomes) },
			"decoder": func() { NewDecoder(p, VanillaBlockStates, VanillaBiomes) },
		} {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s for protocol %d did not panic", name, p)
					}
				}()
				f()
			}()
		}
	}
}
