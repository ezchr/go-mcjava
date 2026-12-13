package version

import (
	"strings"

	v776 "github.com/ezchr/go-mcjava/v776"
	v777 "github.com/ezchr/go-mcjava/v777"
	v778 "github.com/ezchr/go-mcjava/v778"
)

// Entity data (set_entity_data) fields move between versions: 26.4 gave Zombie
// DATA_FROSTBITE_CONVERSION_ID at 19, which moved every ZombieVillager field up by one. A server
// looks the index of each field up for the client instead of writing a bare number.

type entityDataField struct {
	index byte
	ser   string
}

type entityDataTable struct {
	classes map[string]map[string]entityDataField
	sers    map[string]int32
	canon   map[string]string          // a class key or alias ("textdisplay") -> its class key
	types   map[string]map[string]bool // entity type -> the class keys of its chain
	chains  map[string][]string
}

var entityDataTables = map[int32]*entityDataTable{}

func addEntityData[F ~struct {
	Index      byte
	Serializer string
}](protocol int32, sers []string, classes map[string]map[string]F, types map[string][]string) {
	t := &entityDataTable{classes: map[string]map[string]entityDataField{}, sers: map[string]int32{},
		canon: map[string]string{}, types: map[string]map[string]bool{}, chains: types}
	for typ, chain := range types {
		m := map[string]bool{}
		for _, c := range chain {
			m[c] = true
		}
		t.types[typ] = m
	}
	for i, s := range sers {
		t.sers[s] = int32(i)
	}
	for class, fields := range classes {
		m := map[string]entityDataField{}
		for name, f := range fields {
			g := struct {
				Index      byte
				Serializer string
			}(f)
			m[name] = entityDataField{g.Index, g.Serializer}
		}
		t.classes[class] = m
		t.canon[class] = class
		if i := strings.IndexByte(class, '$'); i >= 0 { // display$textdisplay: textdisplay too
			t.classes[class[i+1:]] = m
			t.canon[class[i+1:]] = class
		}
	}
	entityDataTables[protocol] = t
}

func init() {
	addEntityData(778, v778.EntityDataSerializers, v778.EntityData, v778.EntityTypeClasses)
	addEntityData(777, v777.EntityDataSerializers, v777.EntityData, v777.EntityTypeClasses)
	addEntityData(776, v776.EntityDataSerializers, v776.EntityData, v776.EntityTypeClasses)
}

// entityDataClass is the table key of a class name: its simple name in lower case without
// underscores ("ZombieVillager", "zombie_villager" and "zombievillager" are the same class).
func entityDataClass(class string) string {
	return strings.ReplaceAll(strings.ToLower(class), "_", "")
}

// EntityDataField returns the index and the serializer id, in this version, of the synched data
// field of the given entity class (the class that declares it, by its simple name, e.g.
// "ZombieVillager" or "zombie_villager"; "Entity" for the shared flags) and field name (the
// constant's name in the class, e.g. "DATA_VILLAGER_DATA"). ok is false when this version's class
// has no such field.
func (v *Version) EntityDataField(class, field string) (index byte, serializer int32, ok bool) {
	t := entityDataTables[v.Protocol]
	if t == nil {
		return 0, -1, false
	}
	f, ok := t.classes[entityDataClass(class)][field]
	if !ok {
		return 0, -1, false
	}
	ser, ok := t.sers[f.ser]
	if !ok {
		return 0, -1, false
	}
	return f.index, ser, true
}

// EntityDataIndex is the index of a synched data field in this version (see EntityDataField), -1
// when the version has none.
func (v *Version) EntityDataIndex(class, field string) int32 {
	i, _, ok := v.EntityDataField(class, field)
	if !ok {
		return -1
	}
	return int32(i)
}

// EntityDataSerializer is the id of an entity data serializer (its EntityDataSerializers field
// name, e.g. "VILLAGER_DATA") in this version, -1 when the version has none.
func (v *Version) EntityDataSerializer(name string) int32 {
	t := entityDataTables[v.Protocol]
	if t == nil {
		return -1
	}
	if id, ok := t.sers[name]; ok {
		return id
	}
	return -1
}

// entityTypeKey is the table key of an entity type: "minecraft:slime" or "slime".
func entityTypeKey(typ string) string {
	if !strings.Contains(typ, ":") {
		return "minecraft:" + typ
	}
	return typ
}

// EntityTypeClasses returns the classes of an entity type in this version ("minecraft:slime" or
// "slime"): its own class, then its superclasses up to Entity, as lower case simple names (an
// inner class as "display$textdisplay"). nil: the version has no such type.
func (v *Version) EntityTypeClasses(entityType string) []string {
	t := entityDataTables[v.Protocol]
	if t == nil {
		return nil
	}
	return t.chains[entityTypeKey(entityType)]
}

// EntityTypeHasClass reports whether the entity type is, in this version, an instance of class
// (any spelling EntityDataField takes).
func (v *Version) EntityTypeHasClass(entityType, class string) bool {
	t := entityDataTables[v.Protocol]
	if t == nil {
		return false
	}
	c := entityDataClass(class)
	if k, ok := t.canon[c]; ok {
		c = k
	}
	return t.types[entityTypeKey(entityType)][c]
}

// EntityDataFieldFor is EntityDataField for an entity of the given type: ok is false also when
// the field's class is not one of the type's classes in this version. Data of a class the entity
// is not (a boolean at an index where the type has an int) makes the client drop the connection
// ("Invalid entity data item type").
func (v *Version) EntityDataFieldFor(entityType, class, field string) (index byte, serializer int32, ok bool) {
	if !v.EntityTypeHasClass(entityType, class) {
		return 0, -1, false
	}
	return v.EntityDataField(class, field)
}
