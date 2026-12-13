package limits

import (
	"reflect"
	"strings"
)

// Set is the limits of one version that go-mcjava's readers check. Each field's tag says where
// it comes from (limit: a Pick selector into the version's table) and which packages read it
// (reader). Every package named there has a limit test (limitstest.Run) that checks its reader
// accepts the limit of each supported version and refuses one more, so a limit a new version
// changes fails that test until the reader takes the version's value.
//
// optional:"" marks a limit of a packet only some versions have: 0 in the others.
//
// To add one: add the field with its tags, make the reader use For(protocol).Field, and add its
// probe to the reader package's limit test.
type Set struct {
	// Protocol is the version's protocol number.
	Protocol int32

	// HandshakeHost is the longest server address in the handshake, in UTF-16 units: 255
	// before 26.4, 1024 from 26.4.
	HandshakeHost int `limit:"network.protocol.handshake.ClientIntentionPacket.STREAM_CODEC r:Utf#0" reader:"server"`
	// LoginName is the longest player name in login hello.
	LoginName int `limit:"network.protocol.login.ServerboundHelloPacket.STREAM_CODEC r:Utf#0" reader:"server"`
	// LoginKey is the largest X25519 public key in the 26.4 login key packet, in bytes.
	LoginKey int `limit:"network.protocol.login.ServerboundKeyPacket.STREAM_CODEC r:ByteArray@clientKey#0" reader:"server" optional:""`
	// CookieKey and CookiePayload limit a cookie response.
	CookieKey     int `limit:"network.protocol.cookie.ServerboundCookieResponsePacket.STREAM_CODEC r:Utf#0" reader:"server"`
	CookiePayload int `limit:"network.protocol.cookie.ServerboundCookieResponsePacket.STREAM_CODEC r:ByteArray#0" reader:"server"`
	// ClientLocale is the longest language code in client_information.
	ClientLocale int `limit:"server.level.ClientInformation.<init>(FriendlyByteBuf) r:Utf#0" reader:"server"`
	// KnownPacks is the most packs in select_known_packs, the others the longest strings of one.
	KnownPacks         int `limit:"network.protocol.configuration.ServerboundSelectKnownPacks.STREAM_CODEC r:list#0" reader:"server"`
	KnownPackNamespace int `limit:"network.protocol.configuration.ServerboundSelectKnownPacks.STREAM_CODEC r:Utf@namespace#0" reader:"server"`
	KnownPackID        int `limit:"network.protocol.configuration.ServerboundSelectKnownPacks.STREAM_CODEC r:Utf@id#0" reader:"server"`
	KnownPackVersion   int `limit:"network.protocol.configuration.ServerboundSelectKnownPacks.STREAM_CODEC r:Utf@version#0" reader:"server"`

	// ChatMessage is the longest chat message.
	ChatMessage int `limit:"network.protocol.game.ServerboundChatPacket.STREAM_CODEC r:Utf#0" reader:"play"`
	// SignLine is the longest line of a sign_update.
	SignLine int `limit:"network.protocol.game.ServerboundSignUpdatePacket.STREAM_CODEC r:Utf#0" reader:"play"`

	// ChunkData is the largest section data of a chunk, in bytes (26.2 checks it by hand).
	ChunkData int `limit:"network.protocol.game.ClientboundLevelChunkWithLightPacket.STREAM_CODEC r:ByteArray@chunkData#0 | network.protocol.game.ClientboundLevelChunkWithLightPacket.STREAM_CODEC r:max@chunkData#0" reader:"chunk"`
	// LightData is the largest light nibble array, in bytes.
	LightData int `limit:"network.protocol.game.ClientboundLightUpdatePacketData.DATA_LAYER_STREAM_CODEC r:ByteArray#0" reader:"chunk"`
	// NBTDepth is how deep network NBT may nest.
	NBTDepth int `limit:"const:nbt.NbtAccounter.MAX_STACK_DEPTH" reader:"chunk,item"`

	// The item components' lists and strings.
	Lore                     int `limit:"core.component.DataComponents.LORE r:list#0" reader:"item"`
	Container                int `limit:"core.component.DataComponents.CONTAINER r:list#0" reader:"item"`
	ChargedProjectiles       int `limit:"core.component.DataComponents.CHARGED_PROJECTILES r:list#0" reader:"item"`
	FireworkExplosions       int `limit:"core.component.DataComponents.FIREWORKS r:list#0" reader:"item"`
	ComponentPredicates      int `limit:"core.component.DataComponents.CAN_BREAK r:list#0" reader:"item"` // per block predicate
	ProfileName              int `limit:"core.component.DataComponents.PROFILE r:Utf#0" reader:"item"`
	ProfileProperties        int `limit:"core.component.DataComponents.PROFILE r:count#0" reader:"item"`
	ProfilePropertyName      int `limit:"core.component.DataComponents.PROFILE r:Utf#1" reader:"item"`
	ProfilePropertyValue     int `limit:"core.component.DataComponents.PROFILE r:Utf#2" reader:"item"`
	ProfilePropertySignature int `limit:"core.component.DataComponents.PROFILE r:Utf#3" reader:"item"`
	BookPages                int `limit:"core.component.DataComponents.WRITABLE_BOOK_CONTENT r:list#0" reader:"item"`
	BookPage                 int `limit:"core.component.DataComponents.WRITABLE_BOOK_CONTENT r:Utf#0" reader:"item"`
	BookTitle                int `limit:"core.component.DataComponents.WRITTEN_BOOK_CONTENT r:Utf#0" reader:"item"`
	HashedComponents         int `limit:"network.HashedStack.STREAM_CODEC r:map#0" reader:"item"`
	HashedRemoved            int `limit:"network.HashedStack.STREAM_CODEC r:list#0" reader:"item"`
	// PotDecorations is the most sherds of 26.2's pot_decorations list (26.3 sends four
	// optional items instead).
	PotDecorations int `limit:"core.component.DataComponents.POT_DECORATIONS r:list#0" reader:"item" optional:""`

	// Decompressed is the largest packet after decompression, FrameLengthBytes the most bytes
	// of a frame's length (the largest frame is 1<<(7*FrameLengthBytes) - 1).
	Decompressed     int `limit:"const:network.CompressionDecoder.MAXIMUM_UNCOMPRESSED_LENGTH" reader:"wire"`
	FrameLengthBytes int `limit:"const:network.Varint21FrameDecoder.MAX_VARINT21_BYTES" reader:"wire"`
}

// Field describes one of Set's limits.
type Field struct {
	Name     string   // the Set field
	Selector string   // where it is picked from (see Pick)
	Readers  []string // the packages whose readers check it
	Optional bool     // 0 in the versions without it
}

// Fields lists Set's limits in declaration order.
func Fields() []Field {
	var out []Field
	t := reflect.TypeOf(Set{})
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if sel, ok := f.Tag.Lookup("limit"); ok {
			_, opt := f.Tag.Lookup("optional")
			out = append(out, Field{Name: f.Name, Selector: sel, Readers: strings.Split(f.Tag.Get("reader"), ","), Optional: opt})
		}
	}
	return out
}

// Get returns a Set field's value by name (ok false if there is no such field).
func (s *Set) Get(name string) (int, bool) {
	v := reflect.ValueOf(s).Elem().FieldByName(name)
	if !v.IsValid() || v.Kind() != reflect.Int {
		return 0, false
	}
	return int(v.Int()), true
}

// NewSet picks Set's fields from a table. The errors are the fields it has no value for (an
// optional field missing is not one).
func NewSet(t *Table) (*Set, []error) {
	s := &Set{Protocol: int32(t.Protocol)}
	v := reflect.ValueOf(s).Elem()
	var errs []error
	for _, f := range Fields() {
		n, err := Pick(t, f.Selector)
		if err != nil {
			if !f.Optional {
				errs = append(errs, err)
			}
			continue
		}
		v.FieldByName(f.Name).SetInt(n)
	}
	return s, errs
}
