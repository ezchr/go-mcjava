package play

import (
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
	props := int32(0) // bit 0 on ground, bit 1 a stepped delta
	if m.OnGround {
		props = 1
	}
	if m.Ticks > 0 {
		props |= 1 << 1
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
// the max speed per axis, a VarInt count and the randomisation (0: gaussian); 26.2: one max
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
	w.VarInt(0)
}

// OpenSignEditor writes open_sign_editor: 26.2 the position and an isFrontText bool, 26.3 on the
// position and a SignTextSlot (0 back, 1 front).
func OpenSignEditor(w *wire.Writer, v *version.Version, x, y, z int, front bool) {
	w.Position(x, y, z)
	if before26_3(v) {
		w.Bool(front)
		return
	}
	if front {
		w.VarInt(1)
	} else {
		w.VarInt(0)
	}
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
		front = r.VarInt() == 1
	}
	return
}

// Animate actions in the 26.3 numbering (26.3 moved arm swings to swing_animation).
const (
	AnimateWakeUp           byte = 0
	AnimateCriticalHit      byte = 1
	AnimateMagicCriticalHit byte = 2
)

var animate262 = [...]byte{AnimateWakeUp: 2, AnimateCriticalHit: 4, AnimateMagicCriticalHit: 5}

// Animate writes animate with an action in the 26.3 numbering (26.2 numbers them 2 wake up, 4
// critical hit, 5 magic critical hit). false: nothing was written.
func Animate(w *wire.Writer, v *version.Version, id int32, action byte) bool {
	if before26_3(v) {
		if int(action) >= len(animate262) {
			return false
		}
		action = animate262[action]
	}
	w.VarInt(id)
	w.Byte(action)
	return true
}

// Swing writes an arm swing of entity id and returns the packet (newest ids) to send it as:
// swing_animation (the hand, SwingAnimationType.WHACK, vanilla's 6 ticks) from 26.3 on, animate
// with action 0 (main hand) or 3 (off hand) for 26.2.
func Swing(w *wire.Writer, v *version.Version, id int32, offHand bool) int32 {
	w.VarInt(id)
	if before26_3(v) {
		if offHand {
			w.Byte(3)
		} else {
			w.Byte(0)
		}
		return v778.ClientboundPlayAnimate
	}
	if offHand {
		w.VarInt(1)
	} else {
		w.VarInt(0)
	}
	w.VarInt(1) // WHACK
	w.VarInt(6) // ticks
	return v778.ClientboundPlaySwingAnimation
}
