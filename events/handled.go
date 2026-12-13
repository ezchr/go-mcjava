package events

// Prefixes of the values of Handled.
const (
	// byName: go-mcjava converts the constants by their Java name (package version's
	// WireConstant, WireConstantOf and NewestWireConstant); the value says where.
	byName = "converted by name: "
	// newer: constants or sets an older version does not have. version.WireConstant reports false
	// for its clients: don't send them.
	newer = "only in the newer version: "
	// unhandled: go-mcjava does not send or read these numbers; the value says why that is fine.
	unhandled = "unhandled: "
)

// Handled says how go-mcjava deals with each difference between two consecutive supported
// versions. Keys are the reports' (events/diff_O_N.md): "set.NAME", or the set for a whole set; a
// key with * is a pattern (see Covers: a changed or removed constant needs its own key or its
// set's key and ".*"). TestWireConstantsHandled fails on a difference no entry covers and on an
// entry that covers none.
//
// For a new version: run cmd/eventgen, read the new report, convert what go-mcjava writes or
// reads (package version, play), and add an entry for each difference.
var Handled = map[string]string{
	// Renumbered sets go-mcjava writes or reads.
	"network.protocol.game.ClientboundAnimatePacket.*":                byName + "play.Animate (26.3 renumbered the actions when arm swings moved to swing_animation; play.Swing sends 26.2 its SWING_MAIN_HAND/SWING_OFF_HAND)",
	"network.protocol.game.ServerboundPlayerActionPacket$Action#id.*": byName + "play.PlayerAction turns a client's action into the newest numbering (26.3 added CHANGE_DESTROY_DIRECTION at 1, 26.4 CANCEL_USE_ITEM at 7)",
	"world.level.block.LevelEvent.PARTICLES_DESTROY_BLOCK":            byName + "26.3 made 2014 the block break particles alone and renamed 2001 (particles and break sound) PARTICLES_AND_SOUND_DESTROY_BLOCK; 26.2 has no particles-only event, so version.WireConstant gives its clients 2001 for both (with the sound)",
	"world.level.block.LevelEvent.PARTICLES_AND_SOUND_DESTROY_BLOCK":  byName + "26.2's PARTICLES_DESTROY_BLOCK (2001), renamed; version.wireRenames",
	"world.level.block.LevelEvent.PARTICLES_AND_SOUND_WAX_ON":         byName + "renamed PARTICLES_WAX_ON in 26.3, which no longer plays the wax-on sound (the server plays it); version.wireRenames gives 26.2 clients 3003, with the sound",
	"world.level.block.LevelEvent.PARTICLES_WAX_ON":                   byName + "26.2's PARTICLES_AND_SOUND_WAX_ON (3003, which plays the sound too); version.wireRenames",
	"world.level.block.LevelEvent.SOUND_DISPENSER_PROJECTILE_LAUNCH":  "removed in 26.4 (vanilla plays the sound with a sound packet, which every version has): version.WireConstant has it for 26.3 and older clients only",
	"world.level.block.LevelEvent.SOUND_FIREWORK_SHOOT":               "removed in 26.4 (vanilla plays the sound with a sound packet, which every version has): version.WireConstant has it for 26.3 and older clients only",
	"world.level.block.LevelEvent.SOUND_WIND_CHARGE_SHOOT":            "removed in 26.4 (vanilla plays the sound with a sound packet, which every version has): version.WireConstant has it for 26.3 and older clients only",
	"world.level.block.LevelEvent.PARTICLES_*":                        newer + "level events added in that version",
	"world.level.block.LevelEvent.SOUND_*":                            newer + "level events added in that version",
	"world.entity.EntityEvent.BOAT_*":                                 newer + "26.3's boat sinking and launch events",

	// Sets of packets or fields new in that version, written by version-aware writers.
	"network.protocol.game.ClientboundMoveEntityPacket":                          newer + "26.3's move_entity properties (on ground, step count; 26.2 sends a bool): play.MoveEntityPos and MoveEntityPosRot",
	"network.protocol.game.ClientboundLevelParticlesPacket$RandomizationType#id": newer + "play.LevelParticles writes DEFAULT to 26.3 on; 26.2's level_particles has none",
	"world.level.block.entity.SignTextSlot#id":                                   newer + "26.3's sign side (26.2: an isFrontText bool): play.OpenSignEditor and ReadSignUpdate",
	"world.entity.PositionPath$Type#id":                                          newer + "26.3's entity_position_sync path (26.2 has a position): play.EntityPositionSync and SteppedPath",
	"network.protocol.login.ConnectionOptionsPacket":                             newer + "26.4's apply_options and login_finished option flags: the server's 26.4 login (server/auth778.go, server/server.go)",

	// Numbers go-mcjava does not send.
	"core.component.BlockTransformer$*#id":                          unhandled + "26.3's block_transformer data: items carry it by registry id and the entries come in registry_data, which go-mcjava sends from each version's vanilla data",
	"world.inventory.AbstractContainerMenu.CONTAINER_CLICK_*":       unhandled + "26.3 named container_click's buttons 0 and 1, which 26.2 sends too",
	"world.inventory.BrewingStandMenu.DATA_COUNT":                   unhandled + "26.3's brewing stand menu has 4 data slots, 26.2's 2: don't send 26.2 clients container_set_data 2 or 3 (go-mcjava has no brewing stand)",
	"world.level.block.entity.BrewingStandBlockEntity.DATA_TOTAL_*": unhandled + "26.3's new brewing stand data slots (total brew time, total fuel uses); see BrewingStandMenu.DATA_COUNT",
	"world.level.block.entity.JukeboxBlockEntity":                   unhandled + "26.4's jukebox menu (its playlist position data slot); go-mcjava has no jukebox menu",
	"world.level.pathfinder.PathType#id.*":                          unhandled + "debug path data only, which go-mcjava does not send (26.4 replaced trapdoor, honey and cocoa nodes with drop-down, sticky and avoid-in-air)",
}
