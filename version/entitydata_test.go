package version

import "testing"

func TestEntityDataFields(t *testing.T) {
	cases := []struct {
		v            *Version
		class, field string
		index        int32
		ser          int32
	}{
		// 26.4 added Zombie.DATA_FROSTBITE_CONVERSION_ID at 19: the zombie villager fields move up.
		{Newest, "zombie_villager", "DATA_CONVERTING_ID", 20, 8},
		{Newest, "ZombieVillager", "DATA_VILLAGER_DATA", 21, 18},
		{Newest, "zombievillager", "DATA_VILLAGER_DATA_FINALIZED", 22, 8},
		{V777, "zombie_villager", "DATA_VILLAGER_DATA", 20, 18},
		{V776, "zombie_villager", "DATA_VILLAGER_DATA", 20, 18},
		{Newest, "zombie", "DATA_FROSTBITE_CONVERSION_ID", 19, 8},
		{V777, "zombie", "DATA_FROSTBITE_CONVERSION_ID", -1, -1},
		{Newest, "Entity", "DATA_SHARED_FLAGS_ID", 0, 0},
		{V776, "Entity", "DATA_POSE", 6, 20},
		{Newest, "text_display", "DATA_TEXT_ID", 23, 5},
		{Newest, "Display", "DATA_SCALE_ID", 12, 39},
		{Newest, "villager", "DATA_VILLAGER_DATA", 19, 18},
		{V777, "cushion", "DATA_COLOR", 8, 43},
		{V776, "cushion", "DATA_COLOR", -1, -1},
	}
	for _, c := range cases {
		i, s, ok := c.v.EntityDataField(c.class, c.field)
		if c.index < 0 {
			if ok {
				t.Errorf("%s %s.%s: %d %d, want none", c.v.Name, c.class, c.field, i, s)
			}
			continue
		}
		if !ok || int32(i) != c.index || s != c.ser {
			t.Errorf("%s %s.%s: %d %d %v, want %d %d", c.v.Name, c.class, c.field, i, s, ok, c.index, c.ser)
		}
	}
	if Newest.EntityDataSerializer("DYE_COLOR") != 43 || V776.EntityDataSerializer("DYE_COLOR") != -1 || V776.EntityDataSerializer("HUMANOID_ARM") != 42 {
		t.Error("serializer ids")
	}
}

func TestEntityTypeClasses(t *testing.T) {
	for _, v := range All {
		if c := v.EntityTypeClasses("minecraft:zombie_villager"); len(c) < 3 || c[0] != "zombievillager" || c[1] != "zombie" || c[len(c)-1] != "entity" {
			t.Errorf("%s zombie_villager: %v", v.Name, c)
		}
		if _, _, ok := v.EntityDataFieldFor("minecraft:zombie_villager", "Zombie", "DATA_BABY_ID"); !ok {
			t.Errorf("%s: a zombie villager is a zombie", v.Name)
		}
		if _, _, ok := v.EntityDataFieldFor("pig", "Zombie", "DATA_BABY_ID"); ok {
			t.Errorf("%s: a pig is no zombie", v.Name)
		}
		if i, _, ok := v.EntityDataFieldFor("minecraft:text_display", "TextDisplay", "DATA_TEXT_ID"); !ok || i != 23 {
			t.Errorf("%s: text display text %d %v", v.Name, i, ok)
		}
		if _, _, ok := v.EntityDataFieldFor("minecraft:item_display", "TextDisplay", "DATA_TEXT_ID"); ok {
			t.Errorf("%s: an item display has no text", v.Name)
		}
		if !v.EntityTypeHasClass("minecraft:player", "Avatar") || v.EntityTypeHasClass("minecraft:player", "Mob") {
			t.Errorf("%s: player classes %v", v.Name, v.EntityTypeClasses("player"))
		}
	}
	if V776.EntityTypeClasses("minecraft:cushion") != nil || Newest.EntityTypeClasses("minecraft:cushion") == nil {
		t.Error("cushion: 26.3 on")
	}
}
