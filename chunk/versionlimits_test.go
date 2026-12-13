package chunk

import (
	"testing"

	"github.com/ezchr/go-mcjava/limits/limitstest"
	"github.com/ezchr/go-mcjava/wire"
)

// TestVersionLimits checks that the decoder takes the server version's limits: it accepts each
// version's and refuses one more.
func TestVersionLimits(t *testing.T) {
	array := func(n int) *wire.Reader {
		var w wire.Writer
		w.ByteArray(make([]byte, n))
		return wire.NewReader(w.B)
	}
	limitstest.Run(t, "chunk", map[string]any{
		"ChunkData": limitstest.Probe(func(p int32, n int) error {
			r := array(n)
			NewDecoder(p, VanillaBlockStates, VanillaBiomes).readData(r)
			return r.Err
		}),
		"LightData": limitstest.Probe(func(p int32, n int) error {
			r := array(n)
			NewDecoder(p, VanillaBlockStates, VanillaBiomes).readLight(r)
			return r.Err
		}),
		"NBTDepth": limitstest.Fixed(maxNBTDepth),
	})
}
