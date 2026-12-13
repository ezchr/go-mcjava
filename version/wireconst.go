package version

import (
	v776 "github.com/ezchr/go-mcjava/v776"
	v777 "github.com/ezchr/go-mcjava/v777"
	v778 "github.com/ezchr/go-mcjava/v778"
)

// Wire constants are the numbers in packet bodies that are neither registry ids nor enums sent by
// ordinal: entity and level events, game event types, animate actions, flag bits, enum ids...
// cmd/eventgen extracts each version's from its server jar (vNNN/events_gen.go, by set and Java
// name). A server writes the newest version's constant and converts it for the client here:
// 26.3 renumbered the animate actions (critical hit 4 -> 1), 26.3 and 26.4 the player actions,
// and newer level and entity events don't exist for older clients. Package events lists every
// difference and how go-mcjava handles it.

var wireConstants = map[int32]map[string]map[string]int64{
	778: v778.WireConstants,
	777: v777.WireConstants,
	776: v776.WireConstants,
}

// wireRenames are constants a version names differently than the newest version: protocol ->
// set -> newest Java name -> the name in that version.
var wireRenames = map[int32]map[string]map[string]string{
	776: {
		"world.level.block.LevelEvent": {
			// 26.3 renamed 2001 (particles and break sound) and added 2014 for the particles
			// alone; 26.2 has no particles-only event, so PARTICLES_DESTROY_BLOCK keeps its name
			// and gives 2001 (with the sound).
			"PARTICLES_AND_SOUND_DESTROY_BLOCK": "PARTICLES_DESTROY_BLOCK",
			// 26.3 made 3003 particles only (the copper golem plays the sound itself); 26.2's
			// 3003 plays the wax-on sound too.
			"PARTICLES_WAX_ON": "PARTICLES_AND_SOUND_WAX_ON",
		},
	},
}

// wireByValue is each version's constants by set and value: the Java names with it.
var wireByValue = func() map[int32]map[string]map[int64][]string {
	out := map[int32]map[string]map[int64][]string{}
	for p, sets := range wireConstants {
		out[p] = map[string]map[int64][]string{}
		for set, names := range sets {
			m := map[int64][]string{}
			for name, value := range names {
				m[value] = append(m[value], name)
			}
			out[p][set] = m
		}
	}
	return out
}()

var newestByValue = wireByValue[Newest.Protocol]

// WireConstant returns this version's number of a wire constant by its set and newest Java name
// ("world.entity.EntityEvent", "DEATH"; the keys of latest.WireConstants). ok is false when the
// version does not have it (an event added after it): don't send it.
func (v *Version) WireConstant(set, name string) (value int64, ok bool) {
	if old, ok := wireRenames[v.Protocol][set][name]; ok {
		name = old
	}
	value, ok = wireConstants[v.Protocol][set][name]
	return value, ok
}

// WireConstantOf converts the newest version's number of a constant in set to this version's
// (play.Animate: v778.AnimateCriticalHit 1 is 4 for 26.2). ok is false when the newest version
// has no constant with that number, or this version has none of the constants with it (or
// they differ here).
func (v *Version) WireConstantOf(set string, newest int64) (value int64, ok bool) {
	if v.native {
		_, ok = newestByValue[set][newest]
		return newest, ok
	}
	for i, name := range newestByValue[set][newest] {
		x, has := v.WireConstant(set, name)
		if !has || i > 0 && x != value {
			return 0, false
		}
		value, ok = x, true
	}
	return value, ok
}

// NewestWireConstant converts this version's number of a constant in set (one a client sent:
// play.PlayerAction) to the newest version's. ok is false when this version has no constant with
// that number, or the newest version has none of the constants with it (or they differ there).
func (v *Version) NewestWireConstant(set string, value int64) (newest int64, ok bool) {
	if v.native {
		_, ok = newestByValue[set][value]
		return value, ok
	}
	for i, name := range wireByValue[v.Protocol][set][value] {
		for n, old := range wireRenames[v.Protocol][set] {
			if old == name {
				name = n
				break
			}
		}
		x, has := wireConstants[Newest.Protocol][set][name]
		if !has || i > 0 && x != newest {
			return 0, false
		}
		newest, ok = x, true
	}
	return newest, ok
}
