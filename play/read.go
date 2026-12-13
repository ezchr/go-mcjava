package play

import (
	"github.com/ezchr/go-mcjava/limits"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// limitsOf is the limits of version v (nil: the newest).
func limitsOf(v *version.Version) *limits.Set {
	if v == nil {
		return limits.Newest()
	}
	return limits.For(v.Protocol)
}

// ReadChatMessage reads the message of a chat packet (the rest, the signature and the
// acknowledgements, is left in r).
func ReadChatMessage(r *wire.Reader, v *version.Version) string {
	return r.String(limitsOf(v).ChatMessage)
}
