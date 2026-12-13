package server

import (
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/limits"
	"github.com/ezchr/go-mcjava/limits/limitstest"
	"github.com/ezchr/go-mcjava/wire"
)

// TestVersionLimits checks that the handshake, login and configuration readers accept each
// version's limits and refuse one more.
func TestVersionLimits(t *testing.T) {
	str := func(n int) string { return strings.Repeat("a", n) }
	clientInfo := func(locale string) []byte {
		var w wire.Writer
		w.String(locale)
		w.Byte(10) // view distance
		w.VarInt(0)
		w.Bool(true)
		w.Byte(0x7f)
		w.VarInt(1)
		w.Bool(false)
		w.Bool(true)
		w.VarInt(0)
		return w.B
	}
	knownPacks := func(n int, ns, id, ver string) []byte {
		var w wire.Writer
		w.VarInt(int32(n))
		for range n {
			w.String(ns)
			w.String(id)
			w.String(ver)
		}
		return w.B
	}
	readPacks := func(p int32, b []byte) error {
		_, err := readKnownPacks(wire.NewReader(b), limits.For(p))
		return err
	}
	limitstest.Run(t, "server", map[string]any{
		"HandshakeHost": limitstest.Probe(func(p int32, n int) error {
			var w wire.Writer
			w.VarInt(p)
			w.String(str(n))
			w.Uint16(25565)
			w.VarInt(2)
			_, err := readHandshake(w.B)
			return err
		}),
		"LoginName": limitstest.Probe(func(p int32, n int) error {
			var w wire.Writer
			w.String(str(n))
			w.UUID([16]byte{})
			_, err := readHello(w.B, limits.For(p))
			return err
		}),
		"LoginKey": limitstest.Probe(func(p int32, n int) error {
			var w wire.Writer
			w.ByteArray(make([]byte, n))
			w.B = append(w.B, make([]byte, 32)...)
			_, _, err := readKey(w.B, limits.For(p))
			return err
		}),
		"CookieKey": limitstest.Probe(func(p int32, n int) error {
			var w wire.Writer
			w.String(str(n))
			w.Bool(false)
			_, _, _, err := readCookieResponse(w.B, limits.For(p))
			return err
		}),
		"CookiePayload": limitstest.Probe(func(p int32, n int) error {
			var w wire.Writer
			w.String("minecraft:k")
			w.Bool(true)
			w.ByteArray(make([]byte, n))
			_, _, _, err := readCookieResponse(w.B, limits.For(p))
			return err
		}),
		"ClientLocale": limitstest.Probe(func(p int32, n int) error {
			r := wire.NewReader(clientInfo(str(n)))
			readClientInfo(r, limits.For(p))
			return r.Err
		}),
		"KnownPacks": limitstest.Probe(func(p int32, n int) error {
			return readPacks(p, knownPacks(n, "minecraft", "core", "26.4"))
		}),
		"KnownPackNamespace": limitstest.Probe(func(p int32, n int) error {
			return readPacks(p, knownPacks(1, str(n), "core", "26.4"))
		}),
		"KnownPackID": limitstest.Probe(func(p int32, n int) error {
			return readPacks(p, knownPacks(1, "minecraft", str(n), "26.4"))
		}),
		"KnownPackVersion": limitstest.Probe(func(p int32, n int) error {
			return readPacks(p, knownPacks(1, "minecraft", "core", str(n)))
		}),
	})
}
