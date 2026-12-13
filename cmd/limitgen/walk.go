package main

import (
	"strings"
)

const (
	bufFriendly = "net/minecraft/network/FriendlyByteBuf"
	bufRegistry = "net/minecraft/network/RegistryFriendlyByteBuf"
	bufNetty    = "io/netty/buffer/ByteBuf"
	byteBufCdc  = "net/minecraft/network/codec/ByteBufCodecs"
	utf8String  = "net/minecraft/network/Utf8String"
	nbtAccount  = "net/minecraft/nbt/NbtAccounter"
)

// apiClasses hold the limit-taking primitives. A call into one of them that is not a primitive
// (readUtf(), FriendlyByteBuf.readNbt(), ByteBufCodecs.list(), NbtAccounter.defaultQuota()...) is
// resolved by reading its body: the limit it passes on is its default.
var apiClasses = map[string]bool{bufFriendly: true, bufRegistry: true, byteBufCdc: true, utf8String: true, nbtAccount: true}

// prim is a method that takes a limit: its token kind and how many numeric arguments (the last
// ones of its descriptor) are the limit.
type prim struct {
	kind  string
	nargs int
}

var prims = map[string]prim{
	byteBufCdc + ".stringUtf8":                     {"Utf", 1},
	byteBufCdc + ".byteArray":                      {"ByteArray", 1},
	byteBufCdc + ".fixedSizeByteArray":             {"FixedByteArray", 1},
	byteBufCdc + ".fixedBitSet":                    {"FixedBitSet", 1},
	byteBufCdc + ".collection":                     {"list", 1},
	byteBufCdc + ".list":                           {"list", 1},
	byteBufCdc + ".map":                            {"map", 1},
	byteBufCdc + ".fixedSizeCollection":            {"fixedList", 1},
	byteBufCdc + ".fixedSizeList":                  {"fixedList", 1},
	byteBufCdc + ".readCount":                      {"count", 1},
	byteBufCdc + ".writeCount":                     {"count", 1},
	byteBufCdc + ".lengthPrefixed":                 {"lengthPrefixed", 1},
	byteBufCdc + ".registryFriendlyLengthPrefixed": {"lengthPrefixed", 1},
	byteBufCdc + ".lenientJson":                    {"Json", 1},
	bufFriendly + ".limitValue":                    {"list", 1}, // 26.2's readCollection(limitValue(ArrayList::new, 20), ...)
	bufFriendly + ".readUtf":                       {"Utf", 1},
	bufFriendly + ".writeUtf":                      {"Utf", 1},
	bufFriendly + ".readByteArray":                 {"ByteArray", 1},
	bufFriendly + ".readFixedSizeByteArray":        {"FixedByteArray", 1},
	bufFriendly + ".readVarIntArray":               {"VarIntArray", 1},
	bufFriendly + ".readFixedBitSet":               {"FixedBitSet", 1},
	bufFriendly + ".writeFixedBitSet":              {"FixedBitSet", 1},
	utf8String + ".read":                           {"Utf", 1},
	utf8String + ".write":                          {"Utf", 1},
	nbtAccount + ".<init>":                         {"Nbt", 2},
}

func isBuf(owner string) bool {
	return owner == bufFriendly || owner == bufRegistry || owner == bufNetty
}

func mentionsBuf(desc string) bool {
	return strings.Contains(desc, "L"+bufFriendly+";") || strings.Contains(desc, "L"+bufRegistry+";") || strings.Contains(desc, "L"+bufNetty+";")
}

func mentionsCodec(desc string) bool { return strings.Contains(desc, "Lnet/minecraft/network/codec/") }

func params(desc string) string { return desc[1:strings.IndexByte(desc, ')')] }

// paramTypes splits a descriptor's parameters: "I", "J", "Ljava/lang/String;", "[B"...
func paramTypes(desc string) []string {
	p := params(desc)
	var out []string
	for i := 0; i < len(p); {
		j := i
		for p[j] == '[' {
			j++
		}
		if p[j] == 'L' {
			j += strings.IndexByte(p[j:], ';')
		}
		out = append(out, p[i:j+1])
		i = j + 1
	}
	return out
}

func numeric(t string) bool { return t == "I" || t == "J" || t == "S" || t == "B" }

func top(name string) string {
	if i := strings.IndexByte(name, '$'); i >= 0 {
		return name[:i]
	}
	return name
}

func isAnon(name string) bool {
	i := strings.LastIndexByte(name, '$')
	if i < 0 || i == len(name)-1 {
		return false
	}
	for _, r := range name[i+1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func short(name string) string {
	return strings.ReplaceAll(strings.TrimPrefix(name, "net/minecraft/"), "/", ".")
}

// shortDesc keeps a descriptor's parameter types as simple class names: (FriendlyByteBuf,Vec3),
// the same keys as cmd/layoutgen's.
func shortDesc(desc string) string {
	var out []string
	for _, t := range paramTypes(desc) {
		arr := ""
		for strings.HasPrefix(t, "[") {
			arr += "[]"
			t = t[1:]
		}
		if strings.HasPrefix(t, "L") {
			t = t[1 : len(t)-1]
			if k := strings.LastIndexByte(t, '/'); k >= 0 {
				t = t[k+1:]
			}
		}
		out = append(out, t+arr)
	}
	return "(" + strings.Join(out, ",") + ")"
}

// decoder reports whether a method reads rather than writes (cmd/layoutgen's rule): constructors,
// read/decode methods, and lambdas that take only a buffer and return a value.
func decoder(name, desc string) bool {
	if strings.HasPrefix(name, "write") || strings.HasPrefix(name, "encode") {
		return false
	}
	if name == "<init>" || strings.HasPrefix(name, "read") || strings.HasPrefix(name, "decode") || strings.HasPrefix(name, "deserialize") || strings.HasPrefix(name, "fromNetwork") {
		return true
	}
	p := params(desc)
	return !strings.HasSuffix(desc, ")V") && mentionsBuf("("+p+")") && strings.Count(p, ";") == 1 && strings.HasPrefix(p, "L") && strings.HasSuffix(p, ";")
}

// side is the side of the codec a method belongs to once it is entered from side cur.
func side(cur byte, name, desc string) byte {
	switch {
	case cur != 0:
		return cur
	case !mentionsBuf(desc) && name != "encode" && name != "decode":
		return 0
	case decoder(name, desc):
		return 'r'
	}
	return 'w'
}
