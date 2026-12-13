package decodecheck

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/chunk"
	"github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/play"
	"github.com/ezchr/go-mcjava/recipe"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

var versions = []*version.Version{version.V776, version.V777, version.Newest}

// fixture is one clientbound packet body as go-mcjava's writers produce it for a version.
type fixture struct {
	phase, packet, label string
	body                 []byte
}

// TestWriteFixtures builds the writers' fixtures for every supported protocol. With
// DECODECHECK_OUT set it writes them there as <protocol>.txt for DecodeCheck (run.sh does this);
// without it, it only checks that every writer produced something.
func TestWriteFixtures(t *testing.T) {
	out := os.Getenv("DECODECHECK_OUT")
	for _, v := range versions {
		fs := fixtures(t, v)
		var sb strings.Builder
		fmt.Fprintf(&sb, "# go-mcjava writer fixtures for %s (protocol %d): phase packet hex label\nprotocol %d\n", v.Name, v.Protocol, v.Protocol)
		for _, f := range fs {
			if len(f.body) == 0 && f.packet != "minecraft:chunk_batch_start" {
				t.Errorf("%d %s: empty body", v.Protocol, f.label)
			}
			fmt.Fprintf(&sb, "%s %s %s %s\n", f.phase, f.packet, hex.EncodeToString(f.body), f.label)
		}
		if out != "" {
			if err := os.WriteFile(filepath.Join(out, fmt.Sprintf("%d.txt", v.Protocol)), []byte(sb.String()), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func fixtures(t *testing.T, v *version.Version) []fixture {
	var fs []fixture
	add := func(packet, label string, f func(w *wire.Writer)) {
		var w wire.Writer
		f(&w)
		fs = append(fs, fixture{"play", "minecraft:" + packet, label, w.B})
	}
	newest := v.Protocol >= play.Since26_4
	spawn := &play.SpawnInfo{
		DimensionType: v778.RegistryID("minecraft:dimension_type", "minecraft:overworld"),
		Dimension:     "minecraft:overworld", HashedSeed: 1234, GameMode: 1, PreviousGameMode: -1,
		Flat: true, DeathDimension: "minecraft:the_nether", DeathX: 1, DeathY: 64, DeathZ: -3,
		PortalCooldown: 0, SeaLevel: 63,
	}

	// Spawn info: login and respawn (play.WriteSpawnInfo).
	add("login", "login", func(w *wire.Writer) {
		w.Int32(1)
		w.Bool(false)
		w.VarInt(1)
		w.String("minecraft:overworld")
		w.VarInt(10)
		w.VarInt(8)
		w.VarInt(8)
		w.Bool(false)
		w.Bool(true)
		w.Bool(false)
		play.WriteSpawnInfo(w, v, spawn)
		w.Bool(false)
		w.Bool(false)
	})
	add("respawn", "respawn", func(w *wire.Writer) {
		play.WriteSpawnInfo(w, v, spawn)
		w.Byte(3) // keep attributes and entity data
	})

	// Entity movement (play.EntityPositionSync, SteppedPath, MoveEntity*).
	add("entity_position_sync", "position sync linear", func(w *wire.Writer) {
		play.EntityPositionSync(w, v, 7, 1.5, 64, -2.25, 90, 10, 45, true)
	})
	if v.Protocol >= 777 {
		add("entity_position_sync", "position sync stepped", func(w *wire.Writer) {
			w.VarInt(7)
			play.SteppedPath(w, v, []play.PathStep{{Ticks: 2, X: 1, Y: 2, Z: 3}, {Ticks: 3, X: 4, Y: 5, Z: 6}}, true)
			w.Float32(90)
			w.Float32(10)
			if play.SyncHasHeadYaw(v) {
				w.Float32(45)
			}
			w.Bool(true)
		})
	}
	m := &play.Move{ID: 5, DX: 1, DY: -1, DZ: 2, Yaw: 0x40, Pitch: 0x80, OnGround: true}
	st := &play.Move{ID: 5, DX: 1, DY: -1, DZ: 2, Ticks: 3, StartImmediately: true}
	add("move_entity_pos", "move pos", func(w *wire.Writer) { play.MoveEntityPos(w, v, m) })
	add("move_entity_pos", "move pos stepped", func(w *wire.Writer) { play.MoveEntityPos(w, v, st) })
	add("move_entity_pos_rot", "move pos rot", func(w *wire.Writer) { play.MoveEntityPosRot(w, v, m) })
	add("move_entity_rot", "move rot", func(w *wire.Writer) { play.MoveEntityRot(w, v, m) })

	// Particles, signs, animations.
	flame := func() []byte { var w wire.Writer; play.WriteParticle(&w, v, "minecraft:flame", nil); return w.B }()
	add("level_particles", "particles flame", func(w *wire.Writer) {
		play.LevelParticles(w, v, &play.Particles{OverrideLimiter: true, X: 1, Y: 2, Z: 3, DX: 0.5, MaxSpeed: 1, Count: 2, Options: flame})
	})
	add("level_particles", "particles bubble_column_up", func(w *wire.Writer) {
		var o wire.Writer
		play.WriteParticle(&o, v, "minecraft:bubble_column_up", nil)
		play.LevelParticles(w, v, &play.Particles{X: 1, Y: 2, Z: 3, Count: 1, Options: o.B})
	})
	add("open_sign_editor", "sign editor", func(w *wire.Writer) { play.OpenSignEditor(w, v, 1, 64, 2, false) })
	add("animate", "animate critical hit", func(w *wire.Writer) { play.Animate(w, v, 7, play.AnimateCriticalHit) })
	{
		var w wire.Writer
		id := play.Swing(&w, v, 7, true)
		name := "minecraft:swing_animation"
		if id == v778.ClientboundPlayAnimate {
			name = "minecraft:animate"
		}
		fs = append(fs, fixture{"play", name, "swing", w.B})
	}

	// Explosions (play.Explode, AddEntityMotion).
	sound := func(name string) []byte {
		var w wire.Writer
		w.VarInt(v.BuiltinID("minecraft:sound_event", name) + 1)
		return w.B
	}
	explosion := func() []byte { var w wire.Writer; play.WriteParticle(&w, v, "minecraft:explosion", nil); return w.B }()
	add("explode", "explode full", func(w *wire.Writer) {
		play.Explode(w, v, &play.Explosion{X: 1, Y: 2, Z: 3, Radius: 4, BlockCount: 5, Knockback: &[3]float64{0.1, 0.2, 0.3},
			Particle: explosion, Sound: sound("minecraft:entity.generic.explode"), BlockParticles: []byte{0}})
	})
	add("explode", "explode bare", func(w *wire.Writer) {
		play.Explode(w, v, &play.Explosion{X: 1, Y: 2, Z: 3, Radius: 4, BlockParticles: []byte{0}})
	})
	if newest {
		add("add_entity_motion", "add_entity_motion", func(w *wire.Writer) { play.AddEntityMotion(w, v, 7, 0.5, 0.25, 0) })
	}
	add("transfer", "transfer", func(w *wire.Writer) {
		play.Transfer(w, v, "example.org", 25565, map[string]string{"k": "v"})
	})

	// The commands tree (play.WriteArgument, WriteParser, WriteAskServer).
	type arg struct {
		name, parser string
		props        []byte
	}
	args := []arg{
		{"i", "brigadier:integer", []byte{0}},
		{"s", "brigadier:string", []byte{2}},
		{"t", "minecraft:time", []byte{0, 0, 0, 20}},
		{"v2", "minecraft:vec2", nil},
		{"v3", "minecraft:vec3", nil},
		{"e", "minecraft:entity", []byte{3}},
		{"rk", "minecraft:resource_key", append([]byte{byte(len("minecraft:item"))}, "minecraft:item"...)},
		{"lt", "minecraft:loot_table", nil},
	}
	add("commands", "commands tree", func(w *wire.Writer) {
		// root, literal "x", then one argument node per parser plus two WriteArgument nodes
		n := 2 + len(args) + 2
		w.VarInt(int32(n))
		w.Byte(0) // root
		w.VarInt(1)
		w.VarInt(1)
		w.Byte(1 | 4) // literal, executable
		w.VarInt(int32(n - 2))
		for i := 2; i < n; i++ {
			w.VarInt(int32(i))
		}
		w.String("x")
		for i, a := range args {
			flags := byte(2 | 4)
			if i == 0 {
				flags |= 0x10 // custom suggestions
			}
			w.Byte(flags)
			w.VarInt(0)
			w.String(a.name)
			play.WriteParser(w, v, a.parser, a.props)
			if i == 0 {
				play.WriteAskServer(w, v)
			}
		}
		w.Byte(2 | 4)
		w.VarInt(0)
		w.String("g")
		play.WriteArgument(w, v, play.ArgGreedy, 0)
		w.Byte(2 | 4)
		w.VarInt(0)
		w.String("p")
		play.WriteArgument(w, v, play.ArgEntity, 1)
		w.VarInt(0) // root index
	})

	// Item stacks with the components whose layouts differ (item.Stack.EncodeFor).
	var p *item.Proto
	if !newest {
		p = item.For(v)
	}
	stack := func(name string, set func(s *item.Stack)) {
		id, ok := item.ByName(name)
		if !ok {
			t.Fatalf("no item %s", name)
		}
		var s item.Stack
		s.Count, s.ID = 1, id
		set(&s)
		add("set_cursor_item", "stack "+name, func(w *wire.Writer) { s.EncodeFor(w, p) })
	}
	stack("minecraft:apple", func(s *item.Stack) {
		s.SetConsumable(&item.Consumable{Seconds: 1.6, Animation: 1, Sound: &item.Sound{Name: "minecraft:entity.generic.eat"}, Particles: true})
	})
	stack("minecraft:bread", func(s *item.Stack) {
		s.SetConsumable(&item.Consumable{Seconds: 1.6, Animation: 1, Particles: true})
	})
	stack("minecraft:diamond_helmet", func(s *item.Stack) {
		s.Equippable = &item.Equippable{Slot: item.EquipSlotHead, EquipSound: "minecraft:item.armor.equip_diamond", Model: "minecraft:diamond",
			Dispensable: true, Swappable: true, DamageOnHurt: true}
		s.Add(item.CompEquippable)
	})
	stack("minecraft:stick", func(s *item.Stack) {
		s.TooltipDisplay = item.TooltipDisplay{NoSplitLines: true, Hidden: []int32{item.CompEnchantments}}
		s.Add(item.CompTooltipDisplay)
		s.CustomName = item.Text{Text: "named"}
		s.Add(item.CompCustomName)
	})
	stack("minecraft:decorated_pot", func(s *item.Stack) {
		brick, _ := item.ByName("minecraft:brick")
		sherd, _ := item.ByName("minecraft:angler_pottery_sherd")
		s.SetPotDecorations(&[4]item.Stack{{Count: 1, ID: brick}, {Count: 1, ID: sherd}, {}, {Count: 1, ID: brick}})
	})

	// A chunk with mixed biomes (chunk.Encoder: per-block biomes in 26.4, cells before).
	add("level_chunk_with_light", "chunk mixed biomes", func(w *wire.Writer) {
		enc := chunk.NewEncoder(v.Protocol, v.BlockStates, v.Biomes)
		c := &chunk.Column{X: 1, Z: -1, Sections: make([]chunk.Section, 24)}
		for i := range c.Sections {
			c.Sections[i].Fill(0, 0)
		}
		s := &c.Sections[4]
		s.Fill(1, 1)
		s.BlockCount = chunk.SectionBlocks
		for i := range s.Biomes {
			s.Biomes[i] = uint32(i % 3)
		}
		c.SkyLight = make([]chunk.Light, 26)
		c.BlockLight = make([]chunk.Light, 26)
		if err := enc.Encode(w, c); err != nil {
			t.Fatal(err)
		}
	})

	// The recipe book (recipe.WriteBookAdd).
	add("recipe_book_add", "recipe book", func(w *wire.Writer) {
		plank, _ := item.ByName("minecraft:oak_planks")
		stick, _ := item.ByName("minecraft:stick")
		table, _ := item.ByName("minecraft:crafting_table")
		d := recipe.Shaped(1, 2, []recipe.Slot{recipe.Item(plank), recipe.Tag("minecraft:planks")}, recipe.Item(stick), recipe.Item(table))
		recipe.WriteBookAdd(w, []recipe.Entry{{ID: 1, Display: d, Category: recipe.CraftingMisc, Flags: recipe.FlagNotification}}, true, p)
	})
	return fs
}
