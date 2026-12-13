// Package version lets a server written against the newest protocol (v778, Java 26.4) talk to
// clients of older versions. The server keeps using v778 ids everywhere; a Version turns them into
// the client's ids where they are written (packet ids, block states, registry entries) and turns the
// client's packet ids back. Packets whose layout changed between versions are written by the caller
// per version (see Version.Protocol).
//
// Content an old client doesn't have gets the stand-in cmd/renamegen chose for it
// (vNNN/fallback_gen.go, from Mojang's renames, version/fallback_overrides.json and a family
// heuristic; see StandIn), or maps to -1 where renamegen dropped it: such packets or entries are
// not sent. A block always has a stand-in. version/renames_*.md lists every decision.
package version

import (
	v776 "github.com/ezchr/go-mcjava/v776"
	v777 "github.com/ezchr/go-mcjava/v777"
	v778 "github.com/ezchr/go-mcjava/v778"
)

// Packet is a packet id and body.
type Packet struct {
	ID   int32
	Body []byte
}

// Version is a protocol version clients may join with.
type Version struct {
	// Protocol is the protocol number (778 for 26.4).
	Protocol int32
	// Name is the game version, as in the vanilla core pack ("26.3").
	Name string
	// BlockStates and Biomes are the registry sizes that set a chunk's direct palette widths.
	BlockStates, Biomes int

	native           bool
	cbConfig, cbPlay []int32 // newest id -> this version's
	sbConfig, sbPlay []int32 // this version's id -> newest
	blocks           []int32
	builtin          map[string][]int32
	synced           map[string][]int32
	configuration    func() []Packet
	fullRegistries   func() [][]byte
	registries       map[string][]string
	builtinIDs       map[string]map[string]int32
	fallbacks        map[string]map[string]string // registry -> newest entry -> this version's stand-in
	syncedBuiltin    map[string]map[string]int32  // registries the newest version syncs and this one has built in
}

// Newest is the protocol the server is written against.
var Newest = &Version{
	Protocol: 778, Name: "26.4", BlockStates: 37840, Biomes: len(v778.Registries["minecraft:worldgen/biome"]),
	native:         true,
	registries:     v778.Registries,
	builtinIDs:     v778.Builtin,
	fullRegistries: v778.FullRegistryData,
	configuration: func() []Packet {
		var out []Packet
		for _, p := range v778.VanillaConfiguration() {
			out = append(out, Packet{p.ID, p.Body})
		}
		return out
	},
}

// V777 is Java 26.3.
var V777 = &Version{
	Protocol: 777, Name: "26.3", BlockStates: 35723, Biomes: len(v777.Registries["minecraft:worldgen/biome"]),
	cbConfig: v777.ClientboundConfiguration(), cbPlay: v777.ClientboundPlay(),
	sbConfig: v777.ServerboundConfiguration(), sbPlay: v777.ServerboundPlay(),
	blocks: v777.BlockStates(), builtin: v777.BuiltinRemap(),
	fallbacks:      standIns(v777.Fallbacks()),
	syncedBuiltin:  v777.SyncedBuiltin(),
	registries:     v777.Registries,
	builtinIDs:     v777.Builtin,
	fullRegistries: v777.FullRegistryData,
	configuration: func() []Packet {
		var out []Packet
		for _, p := range v777.VanillaConfiguration() {
			out = append(out, Packet{p.ID, p.Body})
		}
		return out
	},
}

// V776 is Java 26.2.
var V776 = &Version{
	Protocol: 776, Name: "26.2", BlockStates: 32366, Biomes: len(v776.Registries["minecraft:worldgen/biome"]),
	cbConfig: v776.ClientboundConfiguration(), cbPlay: v776.ClientboundPlay(),
	sbConfig: v776.ServerboundConfiguration(), sbPlay: v776.ServerboundPlay(),
	blocks: v776.BlockStates(), builtin: v776.BuiltinRemap(),
	fallbacks:      standIns(v776.Fallbacks()),
	syncedBuiltin:  v776.SyncedBuiltin(),
	registries:     v776.Registries,
	builtinIDs:     v776.Builtin,
	fullRegistries: v776.FullRegistryData,
	configuration: func() []Packet {
		var out []Packet
		for _, p := range v776.VanillaConfiguration() {
			out = append(out, Packet{p.ID, p.Body})
		}
		return out
	},
}

// All is every supported version, newest first.
var All = []*Version{Newest, V777, V776}

func init() {
	for _, v := range All[1:] {
		v.synced = v.syncedRemap(Newest.registries)
	}
}

// ByProtocol returns the version with this protocol number, or nil.
func ByProtocol(p int32) *Version {
	for _, v := range All {
		if v.Protocol == p {
			return v
		}
	}
	return nil
}

// Native reports whether v is the protocol the server is written against (nothing to remap).
func (v *Version) Native() bool { return v.native }

// Configuration is the vanilla configuration packets for this version (see v778.VanillaConfiguration),
// with this version's ids.
func (v *Version) Configuration() []Packet { return v.configuration() }

// FullRegistryData is the bodies of the configuration's registry_data packets with every entry's
// data, for clients without the vanilla core pack (such as older clients behind ViaBackwards).
func (v *Version) FullRegistryData() [][]byte { return v.fullRegistries() }

func lookup(t []int32, id int32) int32 {
	if id < 0 || int(id) >= len(t) {
		return -1
	}
	return t[id]
}

// ClientboundConfig is this version's id of a newest-version clientbound configuration packet.
func (v *Version) ClientboundConfig(id int32) int32 {
	if v.native {
		return id
	}
	return lookup(v.cbConfig, id)
}

// ServerboundConfig is the newest-version id of this version's serverbound configuration packet.
func (v *Version) ServerboundConfig(id int32) int32 {
	if v.native {
		return id
	}
	return lookup(v.sbConfig, id)
}

// ClientboundPlay is this version's id of a newest-version clientbound play packet (-1: none).
func (v *Version) ClientboundPlay(id int32) int32 {
	if v.native {
		return id
	}
	return lookup(v.cbPlay, id)
}

// ServerboundPlay is the newest-version id of this version's serverbound play packet (-1: the
// newest version has no such packet; handle it by this version's id).
func (v *Version) ServerboundPlay(id int32) int32 {
	if v.native {
		return id
	}
	return lookup(v.sbPlay, id)
}

// BlockState is this version's id of a newest-version block state. Blocks the version lacks map
// to their stand-in (see StandIn), in the state with the most properties in common. A state out of
// range is -1.
func (v *Version) BlockState(state int32) int32 {
	if v.native {
		return state
	}
	return lookup(v.blocks, state)
}

// Builtin is this version's id of a newest-version entry of a built-in registry
// (minecraft:item, minecraft:entity_type, minecraft:sound_event...), or -1.
func (v *Version) Builtin(registry string, id int32) int32 {
	if v.native {
		return id
	}
	return lookup(v.builtin[registry], id)
}

// BuiltinTable is the remap table of a built-in registry for hot paths: this version's id is
// t[newestID] (-1: none). It is nil for the newest version: ids stay as they are. A registry
// neither version has gets an empty table (every id -1).
func (v *Version) BuiltinTable(registry string) []int32 {
	if v.native {
		return nil
	}
	if t, ok := v.builtin[registry]; ok {
		return t
	}
	return []int32{}
}

// Map applies a table from BuiltinTable or SyncedTable (nil: unchanged).
func Map(t []int32, id int32) int32 {
	if t == nil {
		return id
	}
	return lookup(t, id)
}

// Synced is this version's id of a newest-version entry of a registry sent in configuration
// (minecraft:worldgen/biome, minecraft:damage_type, minecraft:dimension_type...), or -1.
func (v *Version) Synced(registry string, id int32) int32 {
	if v.native {
		return id
	}
	return lookup(v.synced[registry], id)
}

// SyncedTable is like BuiltinTable for a synchronised registry.
func (v *Version) SyncedTable(registry string) []int32 {
	if v.native {
		return nil
	}
	if t, ok := v.synced[registry]; ok {
		return t
	}
	return []int32{}
}

// BuiltinID is this version's id of a built-in registry entry by name, or -1.
func (v *Version) BuiltinID(registry, entry string) int32 {
	if id, ok := v.builtinIDs[registry][entry]; ok {
		return id
	}
	return -1
}

// RegistryID is this version's id of a synchronised registry entry by name, or -1.
func (v *Version) RegistryID(registry, entry string) int32 {
	for i, e := range v.registries[registry] {
		if e == entry {
			return int32(i)
		}
	}
	return -1
}

// StandIn is the entry this version has for a newest-version entry, by name: the entry itself,
// or the stand-in cmd/renamegen chose (vNNN/fallback_gen.go). ok is false when the version gets
// nothing in its place (the entry is not sent). Look the result up with BuiltinID or RegistryID.
func (v *Version) StandIn(registry, entry string) (standIn string, ok bool) {
	if v.has(registry, entry) {
		return entry, true
	}
	standIn, ok = v.fallbacks[registry][entry]
	return standIn, ok
}

func (v *Version) has(registry, entry string) bool {
	if _, ok := v.builtinIDs[registry][entry]; ok {
		return true
	}
	if _, ok := v.syncedBuiltin[registry][entry]; ok {
		return true
	}
	return v.RegistryID(registry, entry) >= 0
}

// fallback is vNNN.Fallback.
type fallback interface {
	~struct{ Entry, Source string }
}

// standIns takes the stand-in names out of a vNNN.Fallbacks map.
func standIns[F fallback](f map[string]map[string]F) map[string]map[string]string {
	out := map[string]map[string]string{}
	for reg, m := range f {
		out[reg] = map[string]string{}
		for e, fb := range m {
			out[reg][e] = struct{ Entry, Source string }(fb).Entry
		}
	}
	return out
}

// syncedRemap maps the entries of the newest version's synchronised registries to this version's
// by name, or to their stand-ins. A registry this version has as a built-in one (26.2's
// decorated_pot_pattern) maps to its built-in ids.
func (v *Version) syncedRemap(newest map[string][]string) map[string][]int32 {
	out := map[string][]int32{}
	for name, entries := range newest {
		idx := map[string]int32{}
		if old, ok := v.registries[name]; ok {
			for i, e := range old {
				idx[e] = int32(i)
			}
		} else {
			idx = v.syncedBuiltin[name]
		}
		t := make([]int32, len(entries))
		for i, e := range entries {
			t[i] = -1
			if s, ok := v.StandIn(name, e); ok {
				if o, ok := idx[s]; ok {
					t[i] = o
				}
			}
		}
		out[name] = t
	}
	return out
}
