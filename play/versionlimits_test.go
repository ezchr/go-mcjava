package play

import (
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/limits/limitstest"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// TestVersionLimits checks that the play readers accept each version's limits and refuse one
// more.
func TestVersionLimits(t *testing.T) {
	limitstest.Run(t, "play", map[string]any{
		"SignLine": limitstest.Probe(func(p int32, n int) error {
			v := version.ByProtocol(p)
			var w wire.Writer
			w.Position(1, 2, 3)
			if before26_3(v) {
				w.Bool(true)
			}
			w.String(strings.Repeat("a", n))
			for range 3 {
				w.String("")
			}
			if !before26_3(v) {
				w.VarInt(0)
			}
			r := wire.NewReader(w.B)
			ReadSignUpdate(r, v)
			return r.Err
		}),
		"ChatMessage": limitstest.Probe(func(p int32, n int) error {
			var w wire.Writer
			w.String(strings.Repeat("a", n))
			r := wire.NewReader(w.B)
			ReadChatMessage(r, version.ByProtocol(p))
			return r.Err
		}),
	})
}
