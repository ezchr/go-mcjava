package main

import (
	"regexp"
	"sort"
	"strings"
)

// javac inlines constants: the bytecode of a packet never says which constant it carries. The
// sets are found by rules instead, each resting on something the jar does say:
//
//	annotation    a type annotation on a packet field or parameter (@EntityEvent.Value byte) marks
//	              the constants of the annotation's outer class
//	packet        numeric constants declared in a protocol class (animate actions, ability flags,
//	              objective and team methods...), except size limits (MAX_..., ..._LIMIT)
//	object        a protocol class's constant objects built with one int (game event types)
//	enum id       the number an enum is sent as: the int field its stream codec's id accessor
//	              reads (Pose::id; or an accessor a network class calls by hand), else its ordinal
//	              when a packet sends it with readEnum/writeEnumSet or a codec maps Enum::ordinal
//	enum bit      an enum's bit indexes, sent as a mask of 1 << bit (Relative, PlayerModelPart)
//	entity flag   FLAG constants of entity classes (bits of byte entity data fields, player_input)
//	event         EVENT_/TRIGGER_ constants of world classes (block_event types; entity events
//	              declared outside EntityEvent)
//	container     container data ids (DATA_ of classes with a data count), menu slots, buttons and
//	              click constants
//
// A rule yields a spec: how to read the set from any jar. Every version's specs are read from
// every version's jar, so a set a rule finds in one version only (the @Value annotations are new
// in 26.3) is still compared with the others.
const (
	ruleAnnotation = "annotation"
	rulePacket     = "packet"
	ruleObject     = "object"
	ruleEnumID     = "enum id"
	ruleEnumOrd    = "enum ordinal"
	ruleEnumBit    = "enum bit"
	ruleFlag       = "entity flag"
	ruleEvent      = "event"
	ruleContainer  = "container"
)

const (
	protocolPkg = "net/minecraft/network/protocol/"
	byteBufs    = "net/minecraft/network/codec/ByteBufCodecs"
	friendlyBuf = "net/minecraft/network/FriendlyByteBuf"
	registryBuf = "net/minecraft/network/RegistryFriendlyByteBuf"
	enumCodec   = "net/minecraft/network/codec/EnumStreamCodec"
)

var (
	// size limits are not ids: MAX_PAYLOAD_SIZE, BUNDLE_SIZE_LIMIT, TWO_MEGABYTES
	limitName    = regexp.MustCompile(`^(MAX|MIN)_|LIMIT|MEGABYTES`)
	flagName     = regexp.MustCompile(`(^|_)FLAG(_|$)`)
	eventName    = regexp.MustCompile(`^(EVENT|TRIGGER)_`)
	notEventName = regexp.MustCompile(`DURATION|TICKS|INTERVAL|RANGE|DELAY`) // how long, not which
	menuName     = regexp.MustCompile(`^(BUTTON_|CONTAINER_CLICK_|QUICKCRAFT_|SLOT_CLICKED_)|^CONTAINER_ID$|SLOT`)
	notMenuName  = regexp.MustCompile(`SLOT_SIZE|SLOTS_PER_ROW|PLACEMENT|_X$|_Y$`) // screen layout
	dataName     = regexp.MustCompile(`^DATA_`)
)

// nameRules are the name patterns of the name-based specs.
var nameRules = map[string]struct {
	rule string
	ok   func(string) bool
}{
	"flag":  {ruleFlag, flagName.MatchString},
	"event": {ruleEvent, func(s string) bool { return eventName.MatchString(s) && !notEventName.MatchString(s) }},
	"data":  {ruleContainer, dataName.MatchString},
	"menu":  {ruleContainer, func(s string) bool { return menuName.MatchString(s) && !notMenuName.MatchString(s) }},
}

// A spec says how to read one rule's part of a set from a jar.
type spec struct {
	Key     string
	Rule    string
	Class   string // internal name of the class the constants are read from (the enum for enum rules)
	Desc    string // annotation: the constants' type descriptor
	Objects string // object: the class of the constant objects
	Field   string // enum bit: the bit field
	Names   string // name rules: the pattern (a key of nameRules)
	Packets map[string]bool
}

func (s *spec) id() string { return s.Key + "|" + s.Rule + "|" + s.Names }

// A set is one version's constants of a key: the union of its specs.
type set struct {
	Key     string
	Rule    string           // the rules that read it in this version
	Type    string           // byte, short, int, long or mixed (enum numbers: int)
	Packets []string         // the packets with a field of the set's class, or the packet it is (nested in)
	Prefix  string           // prefix of the Go constants
	Values  map[string]int64 // Java name -> value
	Order   []string         // Java names in declaration order
	class   string
}

func isNumeric(desc string) bool { return desc == "B" || desc == "S" || desc == "I" || desc == "J" }

var javaType = map[string]string{"B": "byte", "S": "short", "I": "int", "J": "long"}

func isPacketClass(name string) bool {
	if !strings.HasPrefix(name, protocolPkg) {
		return false
	}
	s := name[strings.LastIndexByte(name, '/')+1:]
	return strings.HasPrefix(s, "Clientbound") || strings.HasPrefix(s, "Serverbound") || strings.HasPrefix(s, "ClientIntention")
}

// packetOf returns the top-level packet class of a packet or of a class nested in one.
func packetOf(name string) (string, bool) {
	t := top(name)
	if isPacketClass(t) {
		return t, true
	}
	return "", false
}

// constant is a static final numeric field with a ConstantValue.
type constant struct {
	name, desc string
	value      int64
}

// constants returns c's static final numeric constants in declaration order.
func constants(c *class) []constant {
	var out []constant
	for _, f := range c.fields {
		if f.access&0x18 != 0x18 || f.constant == 0 || !isNumeric(f.desc) {
			continue
		}
		if v, ok := c.number(f.constant); ok {
			out = append(out, constant{f.name, f.desc, v})
		}
	}
	return out
}

// scan finds what the enum rules need in this jar: the int fields each enum is sent by (its
// stream codecs' id accessors, and accessors network classes call by hand) and the enums sent by
// ordinal.
func (x *extractor) scan() {
	x.idFields = map[string]map[string]bool{}
	x.ownField = map[string]string{}
	x.byOrdinal = map[string]bool{}
	isEnum := func(n string) bool { c := x.classes[n]; return c != nil && c.super == "java/lang/Enum" }
	note := func(enum, f string, own bool) {
		if x.idFields[enum] == nil {
			x.idFields[enum] = map[string]bool{}
		}
		x.idFields[enum][f] = true
		if own {
			x.ownField[enum] = f
		}
	}
	for _, n := range x.names {
		c := x.classes[n]
		network := strings.HasPrefix(n, "net/minecraft/network/")
		for _, m := range c.methods {
			if m.code == nil {
				continue
			}
			ins := decode(m.code)
			lastToInt := -1 // the last invokedynamic making a ToIntFunction
			for i, in := range ins {
				switch in.op {
				case 0xba:
					if _, desc := c.nat(c.cp[in.arg].b); strings.HasSuffix(desc, ")Ljava/util/function/ToIntFunction;") {
						lastToInt = i
					}
				case 0xb8:
					// ByteBufCodecs.idMapper / enumCodec / sparseEnumCodec: its id accessor is the
					// ToIntFunction made last before the call
					if o, name, _ := c.ref(in.arg); (o == byteBufs || o == enumCodec) && (name == "idMapper" || strings.Contains(strings.ToLower(name), "enumcodec")) && lastToInt >= 0 {
						switch enum, f := x.accessor(c, ins[lastToInt]); f {
						case "":
						case ordinal:
							x.byOrdinal[enum] = true
						default:
							note(enum, f, n == enum) // the enum's own STREAM_CODEC: its id
						}
						lastToInt = -1
					}
				case 0xb6:
					o, name, desc := c.ref(in.arg)
					// an id written by hand: a network class calling an enum's int accessor
					if network && desc == "()I" && isEnum(o) {
						if f := x.intFieldRead(o, name, desc, o); f != "" {
							note(o, f, false)
						}
					}
				case 0x12, 0x13:
					// ldc E.class; ...; buf.readEnum(Class) / readEnumSet / writeEnumSet: by ordinal
					if c.cp[in.arg].tag != 7 {
						continue
					}
					for j := i + 1; j < len(ins) && j <= i+3; j++ {
						if ins[j].op != 0xb6 {
							continue
						}
						o, name, _ := c.ref(ins[j].arg)
						if (o == friendlyBuf || o == registryBuf) && (name == "readEnum" || name == "readEnumSet" || name == "writeEnumSet") {
							x.byOrdinal[c.className(in.arg)] = true
						}
					}
				}
			}
		}
	}
}

// ordinal is accessor's field for Enum::ordinal.
const ordinal = "<ordinal>"

// accessor returns the enum and int field a ToIntFunction lambda reads: a method reference to
// the enum's accessor (Pose::id) or a lambda (s -> s.id), or Enum::ordinal (field ordinal).
func (x *extractor) accessor(c *class, indy insn) (enum, field string) {
	bsm := c.bootstrap[c.cp[indy.arg].a]
	if bo, _, _, _ := c.handle(bsm[0]); bo != "java/lang/invoke/LambdaMetafactory" || len(bsm) < 3 {
		return "", ""
	}
	owner, name, desc, ok := c.handle(bsm[2])
	if !ok {
		return "", ""
	}
	switch {
	case owner == "java/lang/Enum" && name == "ordinal" && len(bsm) > 3 && c.cp[bsm[3]].tag == 16:
		// Enum::ordinal (26.3's ByteBufCodecs.idMapper(BY_ID, Enum::ordinal)): the enum is the
		// lambda's instantiated type (E)I
		t := c.utf(c.cp[bsm[3]].a)
		if strings.HasPrefix(t, "(L") && strings.HasSuffix(t, ";)I") {
			if ec := x.classes[t[2:len(t)-3]]; ec != nil && ec.super == "java/lang/Enum" {
				return ec.name, ordinal
			}
		}
		return "", ""
	case desc == "()I":
		enum = owner
	case strings.HasPrefix(desc, "(L") && strings.HasSuffix(desc, ";)I") && len(paramDescs(desc)) == 1:
		enum = desc[2 : len(desc)-3]
	default:
		return "", ""
	}
	if ec := x.classes[enum]; ec == nil || ec.super != "java/lang/Enum" {
		return "", ""
	}
	return enum, x.intFieldRead(owner, name, desc, enum)
}

// idField is the field an enum's own id is: its own stream codec's, else a field named id, else
// the only one it is sent by; "" for none (it may be sent by ordinal).
func (x *extractor) idField(enum string) string {
	if f := x.ownField[enum]; f != "" {
		return f
	}
	fs := x.idFields[enum]
	if fs["id"] {
		return "id"
	}
	if len(fs) == 1 {
		for f := range fs {
			return f
		}
	}
	return ""
}

// enumKey is the set key of an enum numbering: E#id for its id (or ordinal), E#field for another
// int field it is also sent by (Direction#data2d).
func enumKey(enum, field string) string {
	if field == "" {
		return short(enum) + "#id"
	}
	return short(enum) + "#" + field
}

// discover runs every rule over the jar and returns the specs it finds.
func (x *extractor) discover() []*spec {
	var out []*spec
	add := func(s *spec) { out = append(out, s) }
	x.annotationRule(add)
	for _, n := range x.names {
		c := x.classes[n]
		cs := constants(c)
		if strings.HasPrefix(n, protocolPkg) {
			for _, k := range cs {
				if !limitName.MatchString(k.name) {
					add(&spec{Key: short(n), Rule: rulePacket, Class: n, Packets: x.sentIn(n)})
					break
				}
			}
			x.objectRule(c, add)
		}
		if c.super == "java/lang/Enum" {
			id := x.idField(n)
			if id != "" || x.byOrdinal[n] {
				add(&spec{Key: enumKey(n, ""), Rule: ruleEnumID, Class: n, Packets: x.sentIn(n)})
			}
			for f := range x.idFields[n] {
				if f != id && f != "bit" {
					add(&spec{Key: enumKey(n, f), Rule: ruleEnumID, Class: n, Field: f, Packets: x.sentIn(n)})
				}
			}
			for _, f := range c.fields {
				if f.name == "bit" && f.desc == "I" && f.access&0x8 == 0 {
					add(&spec{Key: enumKey(n, "bit"), Rule: ruleEnumBit, Class: n, Field: "bit", Packets: x.sentIn(n)})
				}
			}
		}
		if len(cs) == 0 || !strings.HasPrefix(n, "net/minecraft/world/") {
			continue
		}
		names := func(rule string) bool {
			for _, k := range cs {
				if nameRules[rule].ok(k.name) {
					return true
				}
			}
			return false
		}
		if strings.HasPrefix(n, "net/minecraft/world/entity/") && names("flag") {
			add(&spec{Key: short(n), Rule: ruleFlag, Class: n, Names: "flag", Packets: x.sentIn(n)})
		}
		if names("event") {
			add(&spec{Key: short(n), Rule: ruleEvent, Class: n, Names: "event"})
		}
		for _, k := range cs {
			if k.name == "NUM_DATA_VALUES" || k.name == "NUM_DATA" || k.name == "DATA_COUNT" {
				add(&spec{Key: short(n), Rule: ruleContainer, Class: n, Names: "data"})
				break
			}
		}
		if (strings.HasPrefix(n, "net/minecraft/world/inventory/") && strings.HasSuffix(n, "Menu")) || n == "net/minecraft/world/entity/player/Inventory" {
			if names("menu") {
				add(&spec{Key: short(n), Rule: ruleContainer, Class: n, Names: "menu"})
			}
		}
	}
	return out
}

// annotationRule: a type annotation (EntityEvent$Value, LevelEvent$Value...) on a field, a
// parameter or a return type of a protocol class marks the constants of the annotation's outer
// class (of the annotated type) as the values of that field.
func (x *extractor) annotationRule(add func(*spec)) {
	type use struct{ packets, descs map[string]bool }
	uses := map[string]*use{}
	note := func(a annot, owner, desc string) {
		if !strings.HasPrefix(owner, protocolPkg) {
			return
		}
		u := uses[a.desc]
		if u == nil {
			u = &use{map[string]bool{}, map[string]bool{}}
			uses[a.desc] = u
		}
		if p, ok := packetOf(owner); ok {
			u.packets[short(p)] = true
		}
		if isNumeric(desc) {
			u.descs[desc] = true
		}
	}
	for _, n := range x.names {
		c := x.classes[n]
		for _, f := range c.fields {
			for _, a := range f.annots {
				note(a, n, f.desc)
			}
		}
		for _, m := range c.methods {
			ps := paramDescs(m.desc)
			for _, a := range m.annots {
				switch {
				case a.target == 0x16 && a.param < len(ps):
					note(a, n, ps[a.param])
				case a.target == 0x14:
					note(a, n, m.desc[strings.IndexByte(m.desc, ')')+1:])
				}
			}
		}
	}
	for d, u := range uses {
		ann := strings.TrimSuffix(strings.TrimPrefix(d, "L"), ";")
		ac := x.classes[ann]
		if ac == nil || ac.access&0x2000 == 0 || !strings.Contains(ann, "$") || len(u.descs) != 1 {
			continue
		}
		outer := ann[:strings.LastIndexByte(ann, '$')]
		if x.classes[outer] == nil {
			continue
		}
		for desc := range u.descs {
			add(&spec{Key: short(outer), Rule: ruleAnnotation, Class: outer, Desc: desc, Packets: u.packets})
		}
	}
}

// objectRule: static final fields of a protocol class holding objects built with one int
// (ClientboundGameEventPacket.CHANGE_GAME_MODE = new Type(3)).
func (x *extractor) objectRule(c *class, add func(*spec)) {
	m := c.findMethod("<clinit>", "()V")
	if m == nil || c.super == "java/lang/Enum" {
		return
	}
	seen := map[string]bool{}
	ctorArgs(c, m, func(owner, field, typ, desc string, args []argument) {
		if owner != c.name || !strings.HasPrefix(typ, protocolPkg) || seen[typ] || len(args) != 1 || !args[0].isConst {
			return
		}
		seen[typ] = true
		add(&spec{Key: short(typ), Rule: ruleObject, Class: c.name, Objects: typ, Packets: x.sentIn(c.name)})
	})
}

// objects returns the constant objects of type typ that class c builds with one int.
func objects(c *class, typ string) (vals map[string]int64, order []string) {
	vals = map[string]int64{}
	m := c.findMethod("<clinit>", "()V")
	if m == nil {
		return nil, nil
	}
	ctorArgs(c, m, func(owner, field, t, desc string, args []argument) {
		if owner == c.name && t == typ && len(args) == 1 && args[0].isConst {
			vals[field] = args[0].value
			order = append(order, field)
		}
	})
	return vals, order
}

// sentIn returns the packets a class is sent in directly: itself or the packet it is nested in,
// and the packets (or their nested classes) with a field of its type. Classes it reaches a packet
// through (CommonPlayerSpawnInfo for GameType in login) are not followed: package events checks
// the numbers written in these packets, and the further a set is, the more of a packet's other
// numbers would look like its constants.
func (x *extractor) sentIn(name string) map[string]bool {
	got := map[string]bool{}
	if p, ok := packetOf(name); ok {
		got[short(p)] = true
	}
	for _, h := range x.holders["L"+name+";"] {
		if p, ok := packetOf(h); ok {
			got[short(p)] = true
		}
	}
	return got
}

// read reads the sets of specs (merged by key) from this jar.
func (x *extractor) read(specs map[string][]*spec) []*set {
	var out []*set
	for key, l := range specs {
		s := &set{Key: key, Values: map[string]int64{}}
		var rules []string
		packets := map[string]bool{}
		addVal := func(name string, v int64, typ, rule string) {
			if _, dup := s.Values[name]; !dup {
				s.Order = append(s.Order, name)
				s.Values[name] = v
			}
			switch s.Type {
			case "", typ:
				s.Type = typ
			default:
				s.Type = "mixed"
			}
			found := false
			for _, r := range rules {
				found = found || r == rule
			}
			if !found {
				rules = append(rules, rule)
			}
		}
		for _, sp := range l {
			c := x.classes[sp.Class]
			if c == nil {
				continue
			}
			s.class = sp.Class
			for p := range sp.Packets {
				packets[p] = true
			}
			switch sp.Rule {
			case ruleAnnotation:
				for _, k := range constants(c) {
					if k.desc == sp.Desc {
						addVal(k.name, k.value, javaType[k.desc], sp.Rule)
					}
				}
			case rulePacket:
				for _, k := range constants(c) {
					if !limitName.MatchString(k.name) {
						addVal(k.name, k.value, javaType[k.desc], sp.Rule)
					}
				}
			case ruleObject:
				vals, order := objects(c, sp.Objects)
				for _, n := range order {
					addVal(n, vals[n], "int", sp.Rule)
				}
			case ruleEnumID:
				rule := ruleEnumID
				var vals map[string]int64
				var order []string
				f := x.idField(sp.Class)
				if sp.Field != "" { // another numbering than the id
					f = ""
					if x.idFields[sp.Class][sp.Field] {
						f = sp.Field
					}
				}
				switch {
				case f != "":
					if vals, order = x.enumFieldValues(c, f); vals == nil {
						x.warn("%s: the id field %s is not set from constants (left out)", key, f)
					}
				case x.byOrdinal[sp.Class] && sp.Field == "":
					vals, order = enumOrdinals(c)
					rule = ruleEnumOrd
				default:
					x.warn("%s: not sent by id or ordinal in this version", key)
				}
				for _, n := range order {
					addVal(n, vals[n], "int", rule)
				}
			case ruleEnumBit:
				vals, order := x.enumFieldValues(c, sp.Field)
				for _, n := range order {
					addVal(n, vals[n], "int", sp.Rule)
				}
			default:
				ok := nameRules[sp.Names].ok
				for _, k := range constants(c) {
					if ok(k.name) {
						addVal(k.name, k.value, javaType[k.desc], sp.Rule)
					}
				}
			}
		}
		if len(s.Values) == 0 {
			continue
		}
		s.Rule = strings.Join(rules, ", ")
		for p := range packets {
			s.Packets = append(s.Packets, p)
		}
		sort.Strings(s.Packets)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
