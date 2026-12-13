package wire

import (
	"math/bits"
	"testing"

	"github.com/ezchr/go-mcjava/limits/limitstest"
)

// TestVersionLimits checks the frame and decompression bounds against every supported version:
// Conn reads all versions with the same ones.
func TestVersionLimits(t *testing.T) {
	limitstest.Run(t, "wire", map[string]any{
		"Decompressed":     limitstest.Fixed(MaxDecompressed),
		"FrameLengthBytes": limitstest.Fixed((bits.Len(MaxFrame) + 6) / 7),
	})
}
