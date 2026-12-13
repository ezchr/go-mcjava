package play

import (
	v776 "github.com/ezchr/go-mcjava/v776"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// Move is a relative entity move (move_entity_pos, move_entity_pos_rot, move_entity_rot): the
// position delta in 1/4096 blocks and the rotation in 1/256 turns.
type Move struct {
	ID         int32
	DX, DY, DZ int16
	Yaw, Pitch byte
	OnGround   bool
	// Ticks > 0 makes the delta a stepped VecDelta over that many ticks (26.3 on; a 26.2 client
	// moves at once). StartImmediately is sent to 26.4 clients only.
	Ticks            int32
	StartImmediately bool
}

// moveHead writes what comes before the rotation in move_entity_pos and move_entity_pos_rot.
func moveHead(w *wire.Writer, v *version.Version, m *Move) {
	w.VarInt(m.ID)
	if before26_3(v) {
		w.Int16(m.DX)
		w.Int16(m.DY)
		w.Int16(m.DZ)
		return
	}
	props := int32(0) // on ground, then the step count from bit 1 (one step: a stepped delta)
	if m.OnGround {
		props = v778.MoveEntityOnGroundFlag
	}
	if m.Ticks > 0 {
		props |= 1 << v778.MoveEntityStepCountOffset
	}
	w.VarInt(props)
	if m.Ticks > 0 {
		SteppedDeltaFlag(w, v, m.StartImmediately)
		w.VarInt(m.Ticks)
	}
	w.Int16(m.DX)
	w.Int16(m.DY)
	w.Int16(m.DZ)
}

// MoveEntityPos writes move_entity_pos for a client of version v. 26.2: id, delta, onGround;
// 26.3 on: id, flags (on ground, stepped), the step, delta.
func MoveEntityPos(w *wire.Writer, v *version.Version, m *Move) {
	moveHead(w, v, m)
	if before26_3(v) {
		w.Bool(m.OnGround)
	}
}

// MoveEntityPosRot writes move_entity_pos_rot (see MoveEntityPos) with the yaw and pitch after
// the delta.
func MoveEntityPosRot(w *wire.Writer, v *version.Version, m *Move) {
	moveHead(w, v, m)
	w.Byte(m.Yaw)
	w.Byte(m.Pitch)
	if before26_3(v) {
		w.Bool(m.OnGround)
	}
}

// MoveEntityRot writes move_entity_rot: 26.2 id, yaw, pitch, onGround; 26.3 on id, onGround,
// yaw, pitch.
func MoveEntityRot(w *wire.Writer, v *version.Version, m *Move) {
	w.VarInt(m.ID)
	if before26_3(v) {
		w.Byte(m.Yaw)
		w.Byte(m.Pitch)
		w.Bool(m.OnGround)
		return
	}
	w.Bool(m.OnGround)
	w.Byte(m.Yaw)
	w.Byte(m.Pitch)
}

// Particles is a level_particles packet. Options is the encoded ParticleOptions: the particle
// type id in the client version's ids, then its data (see WriteParticle).
type Particles struct {
	OverrideLimiter, AlwaysShow bool
	X, Y, Z                     float64
	DX, DY, DZ                  float32 // the spread, or the direction with Count 0
	MaxSpeed                    float32
	Count                       int32
	Options                     []byte
}

// LevelParticles writes level_particles for a client of version v. 26.3 on: the particle first,
// the max speed per axis, a VarInt count and the randomisation (DEFAULT); 26.2: one max
// speed, an int count and the particle last.
func LevelParticles(w *wire.Writer, v *version.Version, p *Particles) {
	old := before26_3(v)
	if !old {
		w.Raw(p.Options)
	}
	w.Bool(p.OverrideLimiter)
	w.Bool(p.AlwaysShow)
	w.Float64(p.X)
	w.Float64(p.Y)
	w.Float64(p.Z)
	w.Float32(p.DX)
	w.Float32(p.DY)
	w.Float32(p.DZ)
	w.Float32(p.MaxSpeed)
	if old {
		w.Int32(p.Count)
		w.Raw(p.Options)
		return
	}
	w.Float32(p.MaxSpeed)
	w.Float32(p.MaxSpeed)
	w.VarInt(p.Count)
	w.VarInt(v778.LevelParticlesRandomizationTypeDefault)
}

// OpenSignEditor writes open_sign_editor: 26.2 the position and an isFrontText bool, 26.3 on the
// position and a SignTextSlot.
func OpenSignEditor(w *wire.Writer, v *version.Version, x, y, z int, front bool) {
	w.Position(x, y, z)
	if before26_3(v) {
		w.Bool(front)
		return
	}
	slot := int32(v778.SignTextSlotBack)
	if front {
		slot = v778.SignTextSlotFront
	}
	w.VarInt(slot)
}

// ReadSignUpdate reads a sign_update body: 26.2 has the front flag before the four lines, 26.3
// on a SignTextSlot after them.
func ReadSignUpdate(r *wire.Reader, v *version.Version) (x, y, z int, lines [4]string, front bool) {
	x, y, z = r.Position()
	if before26_3(v) {
		front = r.Bool()
	}
	for i := range lines {
		lines[i] = r.String(384) // vanilla's limit, in UTF-16 units
	}
	if !before26_3(v) {
		front = r.VarInt() == v778.SignTextSlotFront
	}
	return
}

// Animate actions in the newest numbering (26.3 renumbered them when it moved arm swings to
// swing_animation).
const (
	AnimateWakeUp           byte = v778.AnimateWakeUp
	AnimateCriticalHit      byte = v778.AnimateCriticalHit
	AnimateMagicCriticalHit byte = v778.AnimateMagicCriticalHit
)

const animateActions = "network.protocol.game.ClientboundAnimatePacket"

// Animate writes animate with an action in the newest numbering, converted for v (26.2 numbers
// them 2 wake up, 4 critical hit, 5 magic critical hit). false: v has no such action and nothing
// was written.
func Animate(w *wire.Writer, v *version.Version, id int32, action byte) bool {
	if v == nil {
		v = version.Newest
	}
	a, ok := v.WireConstantOf(animateActions, int64(action))
	if !ok {
		return false
	}
	w.VarInt(id)
	w.Byte(byte(a))
	return true
}

// Swing writes an arm swing of entity id and returns the packet (newest ids) to send it as:
// swing_animation (the hand, SwingAnimationType.WHACK, vanilla's 6 ticks) from 26.3 on, animate
// with SWING_MAIN_HAND or SWING_OFF_HAND for 26.2.
func Swing(w *wire.Writer, v *version.Version, id int32, offHand bool) int32 {
	w.VarInt(id)
	if before26_3(v) {
		action := byte(v776.AnimateSwingMainHand)
		if offHand {
			action = v776.AnimateSwingOffHand
		}
		w.Byte(action)
		return v778.ClientboundPlayAnimate
	}
	hand := int32(v778.InteractionHandMainHand)
	if offHand {
		hand = v778.InteractionHandOffHand
	}
	w.VarInt(hand)
	w.VarInt(v778.SwingAnimationTypeWhack)
	w.VarInt(6) // ticks
	return v778.ClientboundPlaySwingAnimation
}
