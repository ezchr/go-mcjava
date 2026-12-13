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
