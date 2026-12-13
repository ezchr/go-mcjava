package server

import (
	"errors"
	"fmt"

	"github.com/ezchr/go-mcjava/limits"
	"github.com/ezchr/go-mcjava/wire"
)

// The serverbound packets of the handshake, login and configuration, read with the limits of the
// client's version (limits.For): each accepts what that version's vanilla server accepts and
// refuses one more (versionlimits_test.go).

type handshakePacket struct {
	protocol int32
	host     string
	port     uint16
	intent   int32
}

// readHandshake reads a handshake; the address limit is that of the protocol it names (255
// before 26.4, 1024 from it).
func readHandshake(body []byte) (handshakePacket, error) {
	r := wire.NewReader(body)
	var h handshakePacket
	h.protocol = r.VarInt()
	h.host = r.String(limits.For(h.protocol).HandshakeHost)
	h.port = r.Uint16()
	h.intent = r.VarInt()
	return h, r.Err
}

// readHello reads login hello: the player name (and a UUID that is not used).
func readHello(body []byte, lim *limits.Set) (string, error) {
	r := wire.NewReader(body)
	name := r.String(lim.LoginName)
	r.UUID()
	return name, r.Err
}

// readKey reads the 26.4 login key packet: the client's X25519 key and the 32-byte signature.
func readKey(body []byte, lim *limits.Set) (peerKey, sig []byte, err error) {
	r := wire.NewReader(body)
	peerKey = r.ByteArray(lim.LoginKey)
	sig = r.Rest()
	if r.Err != nil {
		return nil, nil, r.Err
	}
	if len(sig) != 32 {
		return nil, nil, errors.New("login: bad key signature length")
	}
	return peerKey, sig, nil
}

// readCookieResponse reads a cookie response: the key, and the payload when the client has one.
func readCookieResponse(body []byte, lim *limits.Set) (key string, has bool, payload []byte, err error) {
	r := wire.NewReader(body)
	key = r.String(lim.CookieKey)
	has = r.Bool()
	if has && r.Err == nil {
		payload = append([]byte(nil), r.ByteArray(lim.CookiePayload)...) // the packet buffer is reused
	}
	return key, has, payload, r.Err
}

// readClientInfo reads client_information.
func readClientInfo(r *wire.Reader, lim *limits.Set) ClientInfo {
	return ClientInfo{
		Locale: r.String(lim.ClientLocale), ViewDistance: r.Int8(), ChatMode: r.VarInt(), ChatColours: r.Bool(),
		SkinParts: r.Byte(), MainHand: r.VarInt(), TextFiltering: r.Bool(), AllowListing: r.Bool(),
		ParticleStatus: r.VarInt(),
	}
}

type knownPack struct{ namespace, id, version string }

// readKnownPacks reads select_known_packs.
func readKnownPacks(r *wire.Reader, lim *limits.Set) ([]knownPack, error) {
	n := int(r.VarInt())
	if r.Err != nil {
		return nil, r.Err
	}
	if n < 0 || n > lim.KnownPacks {
		return nil, fmt.Errorf("%d packs", n)
	}
	packs := make([]knownPack, 0, n)
	for j := 0; j < n && r.Err == nil; j++ {
		packs = append(packs, knownPack{r.String(lim.KnownPackNamespace), r.String(lim.KnownPackID), r.String(lim.KnownPackVersion)})
	}
	return packs, r.Err
}
