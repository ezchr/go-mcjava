package layout

import "path"

// Prefixes of the values of Handled.
const (
	// same: the wire form did not change; the code was rewritten (a hand-written write() became
	// an equivalent stream codec, an enum or id codec changed class). The reason says why.
	same = "same wire: "
	// unhandled: the form changed, and go-mcjava does not need a version-aware writer for it.
	unhandled = "unhandled: "
)

const refactor = same + "a hand-written write() or writeEnum/writeCollection replaced by stream codecs of the same tokens (see the hunks: the call and the codec have equal signatures)"

// Handled maps a codec whose layout differs between two supported versions to how go-mcjava deals
// with it: the version-aware writer (or reader) that writes each version's layout, or why none is
// needed ("same wire: ...", "unhandled: ..."). Keys are layout keys (see layoutgen's report); a
// key may be a path.Match pattern. TestLayoutsHandled fails when a changed codec has no entry, and
// when an entry matches no change (so the list does not rot).
//
// For a new version: run layoutgen, read the report, write the writers, and add an entry for each
// new key it lists.
var Handled = map[string]string{
	// Packet ids of each phase (the order of the protocol templates).
	"network.protocol.*Protocols.*_TEMPLATE": "packet ids: cmd/javagen (vNNN/packetid.go), cmd/remapgen and package version",

	// Play packets with version-aware writers (package play).
	"network.protocol.game.CommonPlayerSpawnInfo.STREAM_CODEC":                        "play.WriteSpawnInfo",
	"network.protocol.game.ClientboundLoginPacket.STREAM_CODEC":                       "play.WriteSpawnInfo (the spawn info; the rest is the same)",
	"network.protocol.game.ClientboundRespawnPacket.STREAM_CODEC":                     "play.WriteSpawnInfo",
	"network.protocol.game.ClientboundEntityPositionSyncPacket.STREAM_CODEC":          "play.EntityPositionSync, play.SteppedPath",
	"world.entity.PositionPath$Stepped.STREAM_CODEC":                                  "play.SteppedPath",
	"network.protocol.game.VecDelta.write(FriendlyByteBuf,VecDelta)":                  "play.MoveEntityPos, play.MoveEntityPosRot (play.SteppedDeltaFlag)",
	"network.protocol.game.ClientboundMoveEntityPacket$*.STREAM_CODEC":                "play.MoveEntityPos, play.MoveEntityPosRot, play.MoveEntityRot",
	"network.protocol.game.ClientboundExplodePacket.STREAM_CODEC":                     "play.Explode (play.AddEntityMotion for 26.4's knockback)",
	"network.protocol.common.ClientboundTransferPacket.STREAM_CODEC":                  "play.Transfer",
	"core.particles.ParticleTypes.BUBBLE_COLUMN_UP":                                   "play.WriteParticle (a float in 26.4 only)",
	"core.particles.ParticleTypes.CURRENT_DOWN":                                       "play.WriteParticle (a float in 26.4 only)",
	"network.protocol.game.ClientboundLevelParticlesPacket.STREAM_CODEC":              "play.LevelParticles",
	"network.protocol.game.ClientboundOpenSignEditorPacket.STREAM_CODEC":              "play.OpenSignEditor",
	"network.protocol.game.ServerboundSignUpdatePacket.STREAM_CODEC":                  "play.ReadSignUpdate",
	"network.protocol.game.ServerboundPlayerActionPacket$Action#enum":                 "play.PlayerAction",
	"network.protocol.game.ClientboundCommandsPacket.STREAM_CODEC":                    "play.WriteArgument, WriteParser, WriteSuggestion, CommandsInConfiguration (26.3 and 26.4 only regrouped the node list: RAW_STREAM_CODEC is 26.3's entry list)",
	"network.protocol.game.ClientboundPlayerInfoUpdatePacket$Action.UPDATE_GAME_MODE": same + "GameType.STREAM_CODEC is the VarInt id written before",

	// Items, recipes and chunks.
	"world.item.component.Consumable.STREAM_CODEC":                          "item: schema.go consumable (optNew 778) and Stack.SetConsumable",
	"world.item.equipment.Equippable.STREAM_CODEC":                          "item: Stack.Equippable (writeEquippable) and schema.go equippable",
	"world.item.component.TooltipDisplay.STREAM_CODEC":                      "item: schema.go tooltip_display and Stack.TooltipDisplay",
	"world.item.Instrument.DIRECT_STREAM_CODEC":                             "item: schema.go instrument (onlyNew 777)",
	"world.item.consume_effects.TeleportRandomlyConsumeEffect.STREAM_CODEC": "item: schema.go consume effects (onlyNew 777)",
	"world.item.equipment.trim.TrimMaterial.DIRECT_STREAM_CODEC":            "item: schema.go nTrimMaterial (oldNew 777)",
	"world.level.block.entity.PotDecorations.STREAM_CODEC":                  "item: schema.go pot_decorations (kPotDecor)",
	"world.item.crafting.display.SlotDisplay$TagSlotDisplay.STREAM_CODEC":   "recipe: Slot.EncodeFor/DecodeFor (a tag key for 26.2, a holder set from 26.3)",
	"world.level.chunk.Strategy":                                            "chunk: per-block biomes for 26.4 (NewEncoder/NewDecoder by protocol, strategy.go)",
	"world.level.chunk.PalettedContainerFactory":                            "chunk: per-block biomes for 26.4 (NewEncoder/NewDecoder by protocol, strategy.go)",

	// Login and handshake (package server).
	"network.protocol.login.ClientboundLoginFinishedPacket.STREAM_CODEC": "server: the 26.4 login (connection options flags), newLogin in server.go",
	"network.protocol.login.ServerboundKeyPacket.STREAM_CODEC":           "server: the 26.4 login (X25519 key exchange), newLogin in server.go",
	"network.protocol.handshake.ClientIntentionPacket.STREAM_CODEC":      same + "ClientIntent.STREAM_CODEC is the VarInt intent; server.go allows 26.4's 1024-character host",

	// Same bytes, rewritten code.
	"network.protocol.game.ClientboundBlockUpdatePacket.STREAM_CODEC":                    same + "Block.BLOCK_STATE_REGISTRY_STREAM_CODEC is the VarInt id map it replaced",
	"network.protocol.game.ClientboundAddTransientBlockPacket.STREAM_CODEC":              same + "Block.BLOCK_STATE_REGISTRY_STREAM_CODEC is the VarInt id map it replaced",
	"network.syncher.EntityDataSerializers.BLOCK_STATE":                                  same + "Block.BLOCK_STATE_REGISTRY_STREAM_CODEC is the VarInt id map it replaced",
	"world.entity.player.ProfilePublicKey$Data.STREAM_CODEC":                             same + "an X.509 RSA key as a byte array, now with a maximum length",
	"network.protocol.common.ClientboundUpdateTagsPacket.STREAM_CODEC":                   refactor,
	"network.protocol.game.ClientboundChunksBiomesPacket.STREAM_CODEC":                   refactor,
	"network.protocol.game.ClientboundCustomChatCompletionsPacket.STREAM_CODEC":          refactor,
	"network.protocol.game.ClientboundDeleteChatPacket.STREAM_CODEC":                     refactor,
	"network.protocol.game.ClientboundLevelChunkWithLightPacket.STREAM_CODEC":            refactor + "; the chunk itself: package chunk",
	"network.protocol.game.ClientboundLightUpdatePacket.STREAM_CODEC":                    refactor,
	"network.protocol.game.ClientboundLevelChunkPacketData$BlockEntityInfo.STREAM_CODEC": same + "OPTIONAL_COMPOUND_TAG is writeNbt of a nullable tag",
	"network.protocol.game.ClientboundMoveVehiclePacket.STREAM_CODEC":                    same + "PositionAndRotation is the Vec3 and two floats written before",
	"network.protocol.game.ServerboundMoveVehiclePacket.STREAM_CODEC":                    same + "PositionAndRotation is the Vec3 and two floats written before",
	"network.protocol.game.ClientboundOpenBookPacket.STREAM_CODEC":                       same + "InteractionHand.STREAM_CODEC is the VarInt ordinal writeEnum wrote",
	"network.protocol.game.ServerboundUseItemPacket.STREAM_CODEC":                        same + "InteractionHand.STREAM_CODEC is the VarInt ordinal writeEnum wrote",
	"network.protocol.game.ServerboundUseItemOnPacket.STREAM_CODEC":                      same + "InteractionHand and BlockHitResult codecs write what writeEnum and writeBlockHitResult did",
	"network.protocol.game.ServerboundSetStructureBlockPacket.STREAM_CODEC":              same + "Rotation.STREAM_CODEC is the VarInt ordinal writeEnum wrote",
	"network.protocol.game.ClientboundPlayerChatPacket.STREAM_CODEC":                     refactor,
	"network.protocol.game.ClientboundPlayerInfoUpdatePacket$Action.INITIALIZE_CHAT":     refactor,
	"network.protocol.game.ClientboundRemoveEntitiesPacket.STREAM_CODEC":                 same + "ID_LIST_STREAM_CODEC is the VarInt list writeIntIdList wrote",
	"network.protocol.game.ClientboundSetPlayerTeamPacket.STREAM_CODEC":                  same + "PLAYER_LIST_STREAM_CODEC is the string list written before",
	"network.protocol.game.ServerboundChatPacket.STREAM_CODEC":                           refactor,
	"network.protocol.game.ServerboundChatCommandSignedPacket.STREAM_CODEC":              refactor,
	"network.protocol.game.ServerboundChatSessionUpdatePacket.STREAM_CODEC":              refactor,
	"server.level.ClientInformation.write(FriendlyByteBuf)":                              same + "enum codecs for the VarInt ordinals writeEnum wrote",
	"advancements.Advancement.STREAM_CODEC":                                              refactor,

	// Changed, and not needed by go-mcjava.
	"network.protocol.game.ClientboundUpdateAdvancementsPacket.STREAM_CODEC":  unhandled + "go-mcjava has no advancements writer; 26.3 moved a display's x and y from DisplayInfo into the packet's entries (PositionedAdvancement)",
	"advancements.DisplayInfo.STREAM_CODEC":                                   unhandled + "see update_advancements: 26.3 dropped x and y here",
	"network.protocol.game.ServerboundAcceptTeleportationPacket.STREAM_CODEC": unhandled + "26.3 appended the client's position and rotation; servers read the teleport id, which both forms start with",
	"network.protocol.common.ServerboundCustomPayloadPacket.STREAM_CODEC":     unhandled + "26.4 added the minecraft:mod_list payload type; custom payloads are read by channel, unknown ones skipped",
	"core.component.BlockTransformer$BlockTransformData.STREAM_CODEC":         unhandled + "data of the minecraft:block_transformer registry: items carry it by id, the entries travel in registry_data, which go-mcjava sends from each version's vanilla data",
	"world.item.crafting.TransmuteRecipe.STREAM_CODEC":                        unhandled + "recipe serializers are not sent to clients (they get recipe displays)",
	"world.item.crafting.MapExtendingRecipe.STREAM_CODEC":                     unhandled + "recipe serializers are not sent to clients (they get recipe displays)",
	"util.debug.DebugPathInfo.STREAM_CODEC":                                   unhandled + "debug subscription data, not sent",
	"world.level.pathfinder.PathType#enum":                                    unhandled + "debug path data only",
}

// Lookup returns how key is handled.
func Lookup(key string) (string, bool) {
	if h, ok := Handled[key]; ok {
		return h, true
	}
	for k, h := range Handled {
		if ok, _ := path.Match(k, key); ok {
			return h, true
		}
	}
	return "", false
}
