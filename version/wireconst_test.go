package version

import (
	"testing"

	v778 "github.com/ezchr/go-mcjava/v778"
)

func TestWireRenames(t *testing.T) {
	for p, sets := range wireRenames {
		for set, names := range sets {
			for newest, old := range names {
				if _, ok := v778.WireConstants[set][newest]; !ok {
					t.Errorf("%d: %s.%s is not a newest constant", p, set, newest)
				}
				if _, ok := wireConstants[p][set][old]; !ok {
					t.Errorf("%d: %s.%s (for %s) is not one of its constants", p, set, old, newest)
				}
			}
		}
	}
}

func TestWireConstantOf(t *testing.T) {
	const (
		animate     = "network.protocol.game.ClientboundAnimatePacket"
		levelEvent  = "world.level.block.LevelEvent"
		entityEvent = "world.entity.EntityEvent"
		action      = "network.protocol.game.ServerboundPlayerActionPacket$Action#id"
	)
	for _, c := range []struct {
		v      *Version
		set    string
		newest int64
		want   int64
		ok     bool
	}{
		{Newest, animate, v778.AnimateCriticalHit, 1, true},
		{V777, animate, v778.AnimateCriticalHit, 1, true},
		{V776, animate, v778.AnimateWakeUp, 2, true},
		{V776, animate, v778.AnimateCriticalHit, 4, true},
		{V776, animate, v778.AnimateMagicCriticalHit, 5, true},
		{V776, animate, 7, 0, false},
		{V776, levelEvent, v778.LevelEventParticlesAndSoundDestroyBlock, 2001, true},
		{V776, levelEvent, v778.LevelEventParticlesDestroyBlock, 2001, true},
		{V777, levelEvent, v778.LevelEventParticlesDestroyBlock, 2014, true},
		{V776, levelEvent, v778.LevelEventParticlesWaxOn, 3003, true},
		{V777, levelEvent, v778.LevelEventSoundIcicleLand, 0, false},
		{V776, entityEvent, v778.EntityEventBoatSink, 0, false},
		{V777, entityEvent, v778.EntityEventBoatSink, 71, true},
		{V777, action, v778.PlayerActionActionCancelUseItem, 0, false},
		{V777, action, v778.PlayerActionActionSwapItemWithOffhand, 7, true},
		{V776, action, v778.PlayerActionActionSwapItemWithOffhand, 6, true},
		{V776, action, v778.PlayerActionActionChangeDestroyDirection, 0, false},
	} {
		got, ok := c.v.WireConstantOf(c.set, c.newest)
		if got != c.want || ok != c.ok {
			t.Errorf("%s WireConstantOf(%s, %d) = %d, %v; want %d, %v", c.v.Name, c.set, c.newest, got, ok, c.want, c.ok)
		}
	}
	if got, ok := V776.WireConstant(levelEvent, "PARTICLES_AND_SOUND_DESTROY_BLOCK"); got != 2001 || !ok {
		t.Errorf("26.2 PARTICLES_AND_SOUND_DESTROY_BLOCK = %d, %v", got, ok)
	}
	for _, c := range []struct {
		v           *Version
		set         string
		value, want int64
		ok          bool
	}{
		{Newest, action, 7, 7, true},
		{V777, action, 7, 8, true},
		{V776, action, 1, 2, true},
		{V776, action, 6, 8, true},
		{V776, action, 7, 9, true},
		{V776, action, 8, 0, false},
		{V776, levelEvent, 2001, 2001, true},
		{V776, levelEvent, 3003, 3003, true},
		{V776, animate, 4, 1, true},
		{V776, animate, 0, 0, false}, // SWING_MAIN_HAND: swing_animation from 26.3 on
	} {
		got, ok := c.v.NewestWireConstant(c.set, c.value)
		if got != c.want || ok != c.ok {
			t.Errorf("%s NewestWireConstant(%s, %d) = %d, %v; want %d, %v", c.v.Name, c.set, c.value, got, ok, c.want, c.ok)
		}
	}
}
