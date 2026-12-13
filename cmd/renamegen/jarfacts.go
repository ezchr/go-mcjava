package main

import (
	"regexp"
	"strings"
)

// dfRename is one rename that Mojang's DataFixers apply to saved worlds: From became To at
// data version Version.
type dfRename struct {
	Registry string // minecraft:item, minecraft:block...; "" when the fix class does not say
	Fix      string // the fix class's simple name
	Desc     string // the fix's description ("Rename explorer map items")
	Version  int    // data (world) version of the schema the fix belongs to
	From, To string
}

const fixesPkg = "net/minecraft/util/datafix/fixes/"

// fixRegistry is the registry a rename fix class renames entries of.
var fixRegistry = map[string]string{
	"ItemRenameFix":            "minecraft:item",
	"BlockRenameFix":           "minecraft:block",
	"BlockRenameFixWithJigsaw": "minecraft:block",
	"EntityRenameFix":          "minecraft:entity_type",
	"SimpleEntityRenameFix":    "minecraft:entity_type",
	"SimplestEntityRenameFix":  "minecraft:entity_type",
	"FluidRenameFix":           "minecraft:fluid",
	"AttributesRenameFix":      "minecraft:attribute",
	"PoiTypeRenameFix":         "minecraft:point_of_interest_type",
	"RenameEnchantmentsFix":    "minecraft:enchantment",
	"StatsRenameFix":           "minecraft:custom_stat",
	"BlockEntityRenameFix":     "minecraft:block_entity_type",
}

var namespaced = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)

// dataFixerRenames reads the renames written out in DataFixers.addFixers: each fix built from a
// description and namespaced (old, new) string pairs, as createRenamer(Map.of(...)) or as
// constructor arguments, under the data version of the schema it is added to. Renames kept in
// static tables of other classes (old versions' V1460-style lists) are not read; none of them is
// newer than 26.1.
func dataFixerRenames(j *jar) ([]dfRename, error) {
	c, err := j.class("net/minecraft/util/datafix/DataFixers")
	if err != nil {
		return nil, err
	}
	m := c.find("addFixers", "")
	if m == nil {
		return nil, errf("DataFixers.addFixers not found")
	}
	var (
		out      []dfRename
		ver      int
		ints     []int32
		strs     []string
		classes  []string
		renamer  bool
		flushFix = func() {
			defer func() { strs, classes, renamer = nil, nil, false }()
			fix, reg := "", ""
			isRename := renamer
			for _, cl := range classes {
				short := cl[strings.LastIndexByte(cl, '/')+1:]
				if strings.Contains(short, "Rename") {
					isRename = true
				}
				if r, ok := fixRegistry[short]; ok {
					fix, reg = short, r
				} else if fix == "" && strings.Contains(short, "Rename") {
					fix = short
				}
			}
			if !isRename {
				return
			}
			var names []string
			desc := ""
			for _, s := range strs {
				if namespaced.MatchString(s) {
					names = append(names, s)
				} else if desc == "" {
					desc = s
				}
			}
			for i := 0; i+1 < len(names); i += 2 {
				out = append(out, dfRename{Registry: reg, Fix: fix, Desc: desc, Version: ver, From: names[i], To: names[i+1]})
			}
		}
	)
	for _, in := range decode(m.code) {
		switch in.op {
		case 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, opBipush, opSipush:
			ints = append(ints, in.val)
		case opLdc, opLdcW:
			if s, n, isS, isI := c.constant(in.arg); isS {
				strs = append(strs, s)
			} else if isI {
				ints = append(ints, n)
			}
		case opNew:
			classes = append(classes, c.className(in.arg))
		case opInvokevirtual, opInvokespecial, opInvokestatic, opInvokeinterface:
			owner, name, desc := c.ref(in.arg)
			switch {
			case name == "addSchema":
				n := strings.Count(desc[:strings.IndexByte(desc, ')')], "I")
				if n > 0 && len(ints) >= n {
					ver = int(ints[len(ints)-n])
				}
				ints = nil
				strs, classes, renamer = nil, nil, false
			case name == "addFixer":
				flushFix()
			case name == "createRenamer" || name == "createRenamerNoNamespace":
				renamer = true
			case strings.HasPrefix(owner, fixesPkg):
				classes = append(classes, owner)
			}
		}
	}
	return out, nil
}

// soundSlots are SoundType's constructor arguments after volume and pitch, in order.
var soundSlots = []string{"break", "step", "place", "hit", "fall"}

// blockSounds reads which sounds each block plays in a version from its jar: SoundEvents' ids,
// SoundType's (break, step, place, hit, fall) events and the SoundType each block of Blocks is
// built with. Versions that moved sounds into data (26.4's block_sound_set) give nothing, which
// is fine: only the older versions' are needed. The result maps a block id ("ice") to its
// events by slot ("break" -> "minecraft:block.glass.break").
func blockSounds(j *jar) (map[string]map[string]string, error) {
	events := map[string]string{} // SoundEvents field -> id
	if c, err := j.class("net/minecraft/sounds/SoundEvents"); err == nil {
		if m := c.find("<clinit>", "()V"); m != nil {
			last := ""
			for _, in := range decode(m.code) {
				switch in.op {
				case opLdc, opLdcW:
					if s, _, ok, _ := c.constant(in.arg); ok {
						last = s
					}
				case opPutstatic:
					owner, name, _ := c.ref(in.arg)
					if owner == c.name && last != "" {
						if !strings.Contains(last, ":") {
							last = "minecraft:" + last
						}
						events[name] = last
					}
					last = ""
				}
			}
		}
	}
	types := map[string][]string{} // SoundType field -> events by slot
	if c, err := j.class("net/minecraft/world/level/block/SoundType"); err == nil {
		if m := c.find("<clinit>", "()V"); m != nil {
			var cur []string
			for _, in := range decode(m.code) {
				switch in.op {
				case opNew:
					cur = nil
				case opGetstatic:
					owner, name, _ := c.ref(in.arg)
					if owner == "net/minecraft/sounds/SoundEvents" {
						cur = append(cur, events[name])
					}
				case opPutstatic:
					owner, name, _ := c.ref(in.arg)
					if owner == c.name && len(cur) == len(soundSlots) {
						types[name] = cur
					}
					cur = nil
				}
			}
		}
	}
	out := map[string]map[string]string{}
	if len(types) == 0 {
		return out, nil
	}
	c, err := j.class("net/minecraft/world/level/block/Blocks")
	if err != nil {
		return out, nil
	}
	const soundType = "net/minecraft/world/level/block/SoundType"
	byField := map[string]string{} // Blocks field -> SoundType field
	// soundOf is the one SoundType a helper method or lambda body uses, if it uses exactly one.
	soundOf := func(m *method) string {
		if m == nil || m.code == nil {
			return ""
		}
		found := ""
		for _, in := range decode(m.code) {
			if in.op == opGetstatic {
				if owner, name, _ := c.ref(in.arg); owner == soundType {
					if found != "" && found != name {
						return ""
					}
					found = name
				}
			}
		}
		return found
	}
	if m := c.find("<clinit>", "()V"); m != nil {
		direct, helper, lastBlock := "", "", ""
		for _, in := range decode(m.code) {
			switch in.op {
			case opGetstatic:
				owner, name, desc := c.ref(in.arg)
				if owner == soundType {
					direct = name
				} else if owner == c.name && desc == "Lnet/minecraft/world/level/block/Block;" {
					lastBlock = name
				}
			case opInvokestatic, opInvokevirtual:
				owner, name, desc := c.ref(in.arg)
				switch {
				case name == "ofFullCopy" || name == "ofLegacyCopy":
					if s := byField[lastBlock]; s != "" {
						helper = s
					}
				case owner == c.name:
					if s := soundOf(c.find(name, desc)); s != "" {
						helper = s
					}
				}
			case opInvokedynamic:
				if s := soundOf(c.lambdaTarget(in.arg)); s != "" {
					helper = s
				}
			case opPutstatic:
				owner, name, desc := c.ref(in.arg)
				s := direct
				if s == "" {
					s = helper
				}
				switch {
				case owner != c.name || s == "":
				case desc == "Lnet/minecraft/world/level/block/Block;":
					byField[name] = s
				case desc == "Lnet/minecraft/world/level/block/ColorCollection;":
					// One block per dye colour: BED is white_bed, orange_bed...
					for _, col := range colours {
						byField[strings.ToUpper(col)+"_"+name] = s
					}
				}
				direct, helper = "", ""
			}
		}
	}
	for field, t := range byField {
		ev := types[t]
		if ev == nil {
			continue
		}
		m := map[string]string{}
		for i, slot := range soundSlots {
			if ev[i] != "" {
				m[slot] = ev[i]
			}
		}
		out[strings.ToLower(field)] = m
	}
	return out, nil
}
