package limits

import (
	"path"
	"sort"
)

// Handled maps a codec (layout key) or constant (const:NAME) whose limits differ between two
// supported versions to how go-mcjava deals with it: the Set field its readers or writers take
// per version ("Set.Field: ..."), or why none is needed. A key may be a path.Match pattern.
// TestLimitsHandled fails when a changed limit has no entry, and when an entry matches no change.
var Handled = map[string]string{
	// 26.2 -> 26.3
	"network.protocol.game.ClientboundLevelChunkWithLightPacket.STREAM_CODEC":        "Set.ChunkData: the same 2097152 bytes, checked by hand in 26.2 and by the byte array codec from 26.3 (chunk.Decoder.readData)",
	"network.protocol.game.ServerboundSignUpdatePacket.STREAM_CODEC":                 "Set.SignLine: 384 in every version (play.ReadSignUpdate); 26.3 reads the four lines as a fixed list and its client checks 384 when it writes",
	"core.component.DataComponents.POT_DECORATIONS":                                  "Set.PotDecorations: 26.2's list of at most 4 sherds (item schema kPotDecor); 26.3 sends four optional items, without a limit",
	"world.level.block.entity.PotDecorations.STREAM_CODEC":                           "Set.PotDecorations: the codec of DataComponents.POT_DECORATIONS",
	"network.protocol.game.ClientboundChunksBiomesPacket.STREAM_CODEC":               "writer only: 26.3's server checks the 2097152 bytes every version's client reads; go-mcjava sends no chunks_biomes",
	"network.protocol.game.ClientboundPlayerChatPacket.STREAM_CODEC":                 "writer only: 26.3's server checks the 20 last-seen signatures every version's client reads; go-mcjava sends no player_chat",
	"network.protocol.game.ClientboundPlayerInfoUpdatePacket$Action.INITIALIZE_CHAT": "writer only: 26.3's server checks the 512-byte key and 4096-byte signature every version's client reads; go-mcjava sends no chat sessions",
	"network.protocol.game.ServerboundChatCommandSignedPacket.STREAM_CODEC":          "writer only: the 26.3 client checks the 8 argument signatures every version's server reads; go-mcjava reads no signed commands",
	"network.protocol.game.ServerboundChatSessionUpdatePacket.STREAM_CODEC":          "writer only: the 26.3 client checks the key sizes every version's server reads; go-mcjava reads no chat sessions",

	// 26.3 -> 26.4
	"network.protocol.handshake.ClientIntentionPacket.STREAM_CODEC":          "Set.HandshakeHost: 255 before 26.4, 1024 from it (server.readHandshake takes the limit of the protocol in the handshake)",
	"const:network.protocol.handshake.ClientIntentionPacket.MAX_HOST_LENGTH": "Set.HandshakeHost: the constant of ClientIntentionPacket.STREAM_CODEC",
	"network.protocol.login.ServerboundKeyPacket.STREAM_CODEC":               "Set.LoginKey: 26.4's key exchange (an X25519 key of at most 384 bytes, server.readKey); 26.3's RSA key packet reads without a limit",
	"network.protocol.common.ServerboundCustomPayloadPacket.STREAM_CODEC":    "the payloads 26.4 added (minecraft:mod_list: map(8192) of mods, map(32) of Utf(128) properties): go-mcjava reads no serverbound custom payload, it skips them whole",
}

// Lookup returns the Handled entry for key (exact, then a matching pattern).
func Lookup(key string) (string, bool) {
	_, h, ok := match(key)
	return h, ok
}

// match is Lookup with the Handled key that matched.
func match(key string) (k, h string, ok bool) {
	if h, ok := Handled[key]; ok {
		return key, h, true
	}
	keys := make([]string, 0, len(Handled))
	for k := range Handled {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if ok, _ := path.Match(k, key); ok {
			return k, Handled[k], true
		}
	}
	return "", "", false
}
