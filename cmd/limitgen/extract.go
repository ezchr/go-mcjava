package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ezchr/go-mcjava/internal/classfile"
	"github.com/ezchr/go-mcjava/limits"
)

// An entry is a codec's tokens as walked: limits, and "ref" tokens for the codec fields it uses.
// A ref to a small codec (a leaf: one that only uses other leaves) is replaced by that codec's
// limits, so a packet's field of Identifier.STREAM_CODEC or ComponentSerialization.STREAM_CODEC
// carries its limit; a ref to a bigger one (an ItemStack codec) is dropped, that codec being an
// entry of its own.
type entry struct {
	kind    string
	toks    []limits.Token
	nonLeaf bool // it calls into another class's buffer methods or codec classes
}

// debugKeys are printed by -dump.
var debugKeys []string

type expanded struct {
	toks []limits.Token
	leaf bool
}

type extractor struct {
	jar      *classfile.Jar
	raw      map[string]*entry
	queue    []func()
	queued   map[string]bool
	resolved map[string][]limits.Token // API methods resolved from their bodies, by method and bound arguments
	consts   map[string]int64
	done     map[string]expanded
	busy     map[string]bool
}

func extract(path string) (*limits.Table, error) {
	j, err := classfile.OpenJar(path)
	if err != nil {
		return nil, err
	}
	defer j.Close()
	x := &extractor{jar: j, raw: map[string]*entry{}, queued: map[string]bool{}, resolved: map[string][]limits.Token{},
		consts: map[string]int64{}, done: map[string]expanded{}, busy: map[string]bool{}}
	names := j.Names("net/minecraft/")
	for _, n := range names {
		c := j.Load(n)
		if c == nil {
			continue
		}
		x.constants(c)
		if m := c.FindMethod("<clinit>", "()V"); m != nil {
			x.clinit(c, m)
		}
	}
	// Buffer readers and writers outside the packet codecs (chunk sections, palettes...): data
	// a packet carries pre-serialized.
	for _, n := range names {
		c := j.Load(n)
		if c == nil || strings.HasPrefix(n, "net/minecraft/network/protocol/") || isAnon(n) || apiClasses[n] {
			continue
		}
		for _, m := range c.Methods {
			if m.Code != nil && m.Access&0x1000 == 0 && mentionsBuf(params(m.Desc)) && (strings.HasPrefix(m.Name, "write") || strings.HasPrefix(m.Name, "read")) {
				x.enqueueMethod(n, m.Name, m.Desc)
			}
		}
	}
	for _, n := range pipeline {
		x.pipeline(n)
	}
	for len(x.queue) > 0 {
		q := x.queue[0]
		x.queue = x.queue[1:]
		q()
	}
	for _, k := range debugKeys {
		if e := x.raw[k]; e != nil {
			fmt.Printf("%s kind=%s nonLeaf=%v\n  raw: %v\n  expanded: %v leaf=%v\n", k, e.kind, e.nonLeaf, e.toks, x.expand(k).toks, x.expand(k).leaf)
		} else {
			fmt.Printf("%s: no entry\n", k)
		}
	}
	t := &limits.Table{Version: j.Version, Protocol: j.Protocol, Sigs: map[string]string{}, Consts: x.consts}
	for k := range x.raw {
		var s []string
		for _, tk := range x.expand(k).toks {
			if limited(tk) {
				s = append(s, tk.String())
			}
		}
		if len(s) > 0 {
			t.Sigs[k] = strings.Join(s, " ")
		}
	}
	return t, nil
}

// limited reports whether a token limits anything: a list(*) or a ByteArray(*) (the rest of the
// packet) does not, and leaving them out keeps a codec rewritten from readList to
// ByteBufCodecs.list() the same.
func limited(t limits.Token) bool {
	for _, a := range t.Args {
		if a != "*" {
			return true
		}
	}
	return false
}

func (x *extractor) expand(key string) expanded {
	if r, ok := x.done[key]; ok {
		return r
	}
	e := x.raw[key]
	if e == nil {
		// A codec field the walk has no segment for: it has no limits of its own.
		return expanded{leaf: true}
	}
	if x.busy[key] {
		return expanded{leaf: false}
	}
	x.busy[key] = true
	r := expanded{leaf: !e.nonLeaf}
	for _, t := range e.toks {
		if t.Kind != "ref" {
			r.toks = append(r.toks, t)
			continue
		}
		sub := x.expand(t.Args[0])
		if !sub.leaf || x.raw[t.Args[0]] != nil && x.raw[t.Args[0]].kind == "packet" {
			r.leaf = false
			continue
		}
		for _, s := range sub.toks {
			if s.Side == 0 {
				s.Side = t.Side
			}
			if s.Field == "" {
				s.Field = t.Field
			}
			r.toks = append(r.toks, s)
		}
	}
	delete(x.busy, key)
	x.done[key] = r
	return r
}

// constantName picks the static final numbers that are limits by their name.
var constantName = regexp.MustCompile(`MAX|LIMIT|LENGTH|SIZE|QUOTA|DEPTH`)

// constants records c's static final int and long constants named like a limit, in the
// network, NBT and connection code and in the other classes with a stream codec.
func (x *extractor) constants(c *classfile.Class) {
	codec := strings.HasPrefix(c.Name, "net/minecraft/network/") || strings.HasPrefix(c.Name, "net/minecraft/nbt/") ||
		strings.HasPrefix(c.Name, "net/minecraft/server/network/")
	for _, f := range c.Fields {
		if strings.Contains(f.Desc, "Lnet/minecraft/network/codec/StreamCodec;") {
			codec = true
		}
	}
	if !codec || strings.HasPrefix(c.Name, "net/minecraft/world/level/block/") {
		return
	}
	for _, f := range c.Fields {
		if f.Value == 0 || f.Access&0x0018 != 0x0018 || !constantName.MatchString(f.Name) || strings.Contains(f.Name, "CACHE") {
			continue
		}
		if v, _, ok := c.Number(f.Value); ok {
			x.consts[short(c.Name)+"."+f.Name] = v
		}
	}
}

// clinit splits a class initializer at each putstatic of the class's own fields; each segment
// is that field's codec.
func (x *extractor) clinit(c *classfile.Class, m *classfile.Method) {
	var toks []limits.Token
	w := &walker{x: x, top: top(c.Name), stack: map[string]bool{c.Name + ".<clinit>()V": true}, toks: &toks}
	ins := classfile.Decode(m.Code)
	for i, in := range ins {
		if in.Op == 0xb3 { // putstatic
			if owner, name, _ := c.Ref(in.Arg); owner == c.Name {
				e := &entry{kind: "codec", toks: toks, nonLeaf: w.nonLeaf}
				if name == "STREAM_CODEC" && x.isPacket(c.Name) {
					e.kind = "packet"
				}
				x.raw[short(c.Name)+"."+name] = e
			}
			toks = nil
			w.pending, w.nonLeaf = 0, false
			continue
		}
		w.insn(c, ins, i, 0, nil, 0)
	}
}

type walker struct {
	x       *extractor
	top     string
	stack   map[string]bool
	toks    *[]limits.Token
	pending int  // first token not yet named by a codec getter
	api     bool // resolving an API method: only follow other API methods
	nonLeaf bool
}

const maxDepth = 16

type insn = classfile.Insn

// arg is the value of the call's numeric parameter at index p of desc, when each argument is one
// instruction (a constant, a bound local, readableBytes(), or a sum of two of them):
// "255", "*" for no limit, "?" unknown.
func (w *walker) arg(c *classfile.Class, ins []insn, i int, desc string, p int, locals map[int]string) string {
	k := i - (len(paramTypes(desc)) - p)
	if k < 0 {
		return "?"
	}
	if ins[k].Op == 0x60 && k >= 2 { // iadd: x590PublicKeyCodec's byteArray(256 + maxKeySize)
		a, b := value(c, ins[k-2], locals), value(c, ins[k-1], locals)
		x, err1 := strconv.ParseInt(a, 10, 64)
		y, err2 := strconv.ParseInt(b, 10, 64)
		if err1 != nil || err2 != nil {
			return "?"
		}
		return strconv.FormatInt(x+y, 10)
	}
	return value(c, ins[k], locals)
}

// value is the number one instruction pushes, as arg.
func value(c *classfile.Class, in insn, locals map[int]string) string {
	if v, _, ok := c.Const(in); ok {
		if classfile.Unbounded(v) {
			return "*"
		}
		return strconv.FormatInt(v, 10)
	}
	if in.Local >= 0 && ((in.Op >= 0x15 && in.Op <= 0x16) || (in.Op >= 0x1a && in.Op <= 0x21)) {
		if v, ok := locals[in.Local]; ok {
			return v
		}
	}
	if in.Op >= 0xb6 && in.Op <= 0xb9 {
		if _, name, _ := c.Ref(in.Arg); name == "readableBytes" {
			return "*"
		}
	}
	return "?"
}

func (w *walker) emit(t limits.Token, sd byte) {
	if t.Side == 0 {
		t.Side = sd
	}
	*w.toks = append(*w.toks, t)
}

// fieldNear names the tokens a call just emitted after the field it reads into (a putfield right
// after it) or writes from (a getfield of the class among its arguments).
func (w *walker) fieldNear(c *classfile.Class, ins []insn, i, from int, desc string) {
	if from >= len(*w.toks) {
		return
	}
	name := ""
	if i+1 < len(ins) && ins[i+1].Op == 0xb5 {
		_, name, _ = c.Ref(ins[i+1].Arg)
	} else {
		for k := i - 1; k >= 0 && k >= i-len(paramTypes(desc))-1; k-- {
			if ins[k].Op == 0xb4 {
				if owner, n, _ := c.Ref(ins[k].Arg); top(owner) == w.top {
					name = n
				}
				break
			}
		}
	}
	if name == "" {
		return
	}
	for k := from; k < len(*w.toks); k++ {
		if (*w.toks)[k].Field == "" {
			(*w.toks)[k].Field = name
		}
	}
	w.pending = len(*w.toks)
}

func (w *walker) insn(c *classfile.Class, ins []insn, i int, sd byte, locals map[int]string, depth int) {
	in := ins[i]
	switch in.Op {
	case 0xb2: // getstatic
		owner, name, desc := c.Ref(in.Arg)
		if w.api && apiClasses[top(owner)] {
			return // the API's own codecs: what it applies them to is the caller's
		}
		if strings.Contains(desc, "Lnet/minecraft/network/codec/") && strings.HasPrefix(owner, "net/minecraft/") {
			w.emit(limits.Token{Kind: "ref", Args: []string{short(owner) + "." + name}}, sd)
		}
	case 0xb6, 0xb7, 0xb8, 0xb9:
		owner, name, desc := c.Ref(in.Arg)
		if in.Op == 0xb7 && name == "<init>" && owner != c.Name && top(owner) == w.top && isAnon(owner) {
			return // the anonymous class is inlined at its `new`
		}
		from := len(*w.toks)
		w.call(c, ins, i, owner, name, desc, sd, locals, depth, true)
		if !w.api {
			w.fieldNear(c, ins, i, from, desc)
		}
	case 0xba: // invokedynamic
		b := c.Bootstrap[c.CP[in.Arg].A]
		_, bo, _, _, _ := c.Handle(b[0])
		if bo != "java/lang/invoke/LambdaMetafactory" || len(b) < 3 {
			return
		}
		kind, owner, name, desc, ok := c.Handle(b[2])
		if !ok {
			return
		}
		if !w.api && (kind == 5 || kind == 9) && strings.HasPrefix(desc, "()") && !strings.HasSuffix(desc, ")V") &&
			!strings.HasPrefix(name, "lambda$") && !apiClasses[owner] && strings.HasPrefix(owner, "net/minecraft/") && !notGetter[name] {
			// A codec's getter (StreamCodec.composite(codec, Packet::field, ...)): it names the
			// tokens of the codec before it.
			for k := w.pending; k < len(*w.toks); k++ {
				if (*w.toks)[k].Field == "" {
					(*w.toks)[k].Field = name
				}
			}
			w.pending = len(*w.toks)
			return
		}
		// The values a lambda captures are its first parameters: constants among them are bound.
		nat := c.CP[c.CP[in.Arg].B]
		sam, indyDesc := c.Utf(nat.A), c.Utf(nat.B)
		captured := map[int]string{}
		slot := 0
		for k, t := range paramTypes(indyDesc) {
			if numeric(t) {
				if v := w.arg(c, ins, i, indyDesc, k, locals); v != "?" {
					captured[slot] = v
				}
			}
			slot++
			if t == "J" || t == "D" {
				slot++
			}
		}
		// A lambda implementing StreamDecoder.decode or StreamEncoder.encode (or another reader's
		// read and writer's write: ClientboundPlayerInfoUpdatePacket$Action) is on that side.
		if sd == 0 && (sam == "decode" || sam == "read") && mentionsBuf(indyDesc+desc) {
			sd = 'r'
		} else if sd == 0 && (sam == "encode" || sam == "write") && mentionsBuf(indyDesc+desc) {
			sd = 'w'
		}
		w.call(c, ins, i, owner, name, desc, sd, captured, depth, false)
	case 0xbb: // new
		name := c.ClassName(in.Arg)
		if !strings.HasPrefix(name, "net/minecraft/") || !w.x.isCodecClass(name) {
			return
		}
		if w.api {
			// A factory's own codec class (ByteBufCodecs.holderSet's reads a tag name).
			if top(name) == w.top && isAnon(name) {
				w.inlineClass(name, sd, depth)
			}
			return
		}
		if top(name) == w.top && isAnon(name) {
			w.inlineClass(name, sd, depth)
			return
		}
		w.emit(limits.Token{Kind: "ref", Args: []string{w.x.enqueueClass(name)}}, sd)
	case 0xa1, 0xa2, 0xa3, 0xa4, 0x94: // if_icmplt/ge/gt/le, lcmp: a bound checked by hand
		if w.api || i == 0 || sd == 0 {
			return
		}
		if v := w.arg(c, ins, i, "(I)V", 0, locals); v != "?" && v != "*" {
			if n, _ := strconv.ParseInt(v, 10, 64); n >= 8 {
				w.emit(limits.Token{Kind: "max", Args: []string{v}}, sd)
			}
		}
	}
}

// notGetter are method references a codec maps values with (STRING_UTF8.map(Identifier::parse,
// Identifier::toString)) rather than a record's getters.
var notGetter = map[string]bool{"toString": true, "hashCode": true, "ordinal": true, "getSerializedName": true, "name": true}

// pre is what a method reference's target is entered with: the constants it captured (passed as
// locals when args is false).
func pre(args bool, locals map[int]string) map[int]string {
	if args {
		return nil
	}
	return locals
}

// call handles a call, or a method reference (args false: its arguments are not on the stack,
// and locals are the constants it captured).
func (w *walker) call(c *classfile.Class, ins []insn, i int, owner, name, desc string, sd byte, locals map[int]string, depth int, args bool) {
	if owner == bufRegistry {
		// FriendlyByteBuf's methods called on a RegistryFriendlyByteBuf
		if rc := w.x.jar.Load(bufRegistry); rc == nil || rc.FindMethod(name, desc) == nil {
			owner = bufFriendly
		}
	}
	if p, ok := prims[owner+"."+name]; ok {
		pt := paramTypes(desc)
		var idx []int
		for k := len(pt) - 1; k >= 0 && len(idx) < p.nargs; k-- {
			if numeric(pt[k]) {
				idx = append([]int{k}, idx...)
			}
		}
		if len(idx) == p.nargs {
			t := limits.Token{Kind: p.kind}
			for _, k := range idx {
				v := "?"
				if args {
					v = w.arg(c, ins, i, desc, k, locals)
				}
				t.Args = append(t.Args, v)
			}
			if strings.HasPrefix(name, "write") {
				t.Side = 'w'
			} else if strings.HasPrefix(name, "read") {
				t.Side = 'r'
			}
			w.emit(t, sd)
			return
		}
	}
	if apiClasses[owner] {
		var bound map[int]string
		if args {
			bound = w.bind(c, ins, i, owner, name, desc, locals)
		}
		for _, t := range w.x.resolve(owner, name, desc, bound) {
			w.emit(t, sd)
		}
		return
	}
	if w.api {
		if top(owner) == w.top && strings.HasPrefix(name, "lambda$") {
			w.inline(owner, name, desc, sd, pre(args, locals), depth)
		}
		return
	}
	switch {
	case isBuf(owner):
	case strings.HasPrefix(owner, "net/minecraft/network/codec/") && (strings.HasPrefix(name, "lambda$") || isAnon(owner)):
		if top(owner) == w.top {
			w.inline(owner, name, desc, side(sd, name, desc), pre(args, locals), depth)
		}
	case strings.HasPrefix(owner, "net/minecraft/network/codec/"):
	case strings.HasPrefix(owner, "net/minecraft/") && top(owner) == w.top:
		lambda := strings.HasPrefix(name, "lambda$")
		if (lambda || mentionsBuf(desc) || mentionsCodec(desc)) && (name != "<init>" || mentionsBuf(desc)) {
			bound := pre(args, locals)
			if args {
				bound = w.bind(c, ins, i, owner, name, desc, locals)
			}
			w.inline(owner, name, desc, side(sd, name, desc), bound, depth)
		}
	case strings.HasPrefix(owner, "net/minecraft/") && mentionsBuf(params(desc)):
		if !decoder(name, desc) || sd != 'w' {
			w.emit(limits.Token{Kind: "ref", Args: []string{w.x.enqueueMethod(owner, name, desc)}}, side(sd, name, desc))
		}
	case strings.HasPrefix(owner, "net/minecraft/") && args && !mentionsBuf(desc) &&
		(strings.HasSuffix(desc, ")Lnet/minecraft/network/codec/StreamCodec;") || strings.HasSuffix(desc, ")Lnet/minecraft/network/codec/StreamCodec$CodecOperation;")):
		// A codec factory of another class (ResourceKey.streamCodec, Filterable.streamCodec...):
		// walked in place, with the constants it is passed.
		sub := &walker{x: w.x, top: top(owner), stack: w.stack, toks: w.toks, pending: len(*w.toks)}
		sub.inline(owner, name, desc, sd, w.bind(c, ins, i, owner, name, desc, locals), depth)
		if sub.nonLeaf {
			w.nonLeaf = true
		}
	}
}

// bind maps the callee's numeric parameter slots to the constants passed at the call.
func (w *walker) bind(c *classfile.Class, ins []insn, i int, owner, name, desc string, locals map[int]string) map[int]string {
	callee := w.x.jar.Load(owner)
	if callee == nil {
		return nil
	}
	m := callee.FindMethod(name, desc)
	if m == nil {
		return nil
	}
	slot := 1
	if m.Access&0x0008 != 0 {
		slot = 0
	}
	out := map[int]string{}
	for k, t := range paramTypes(desc) {
		if numeric(t) {
			if v := w.arg(c, ins, i, desc, k, locals); v != "?" {
				out[slot] = v
			}
		}
		slot++
		if t == "J" || t == "D" {
			slot++
		}
	}
	return out
}

// resolve returns the limits an API method without a limit argument applies (readUtf() reads
// readUtf(32767)), by walking its body through other API methods.
func (x *extractor) resolve(owner, name, desc string, bound map[int]string) []limits.Token {
	var bk []string
	for k, v := range bound {
		bk = append(bk, fmt.Sprintf("%d=%s", k, v))
	}
	sort.Strings(bk)
	key := owner + "." + name + desc + strings.Join(bk, ",")
	if t, ok := x.resolved[key]; ok {
		return t
	}
	x.resolved[key] = nil // recursion guard
	var toks []limits.Token
	w := &walker{x: x, top: top(owner), stack: map[string]bool{}, toks: &toks, api: true}
	w.inline(owner, name, desc, 0, bound, 10)
	x.resolved[key] = toks
	return toks
}

func (w *walker) inline(owner, name, desc string, sd byte, locals map[int]string, depth int) {
	c := w.x.jar.Load(owner)
	if c == nil {
		return
	}
	m := c.FindMethod(name, desc)
	key := owner + "." + name + desc
	if m == nil || m.Code == nil || w.stack[key] || depth > maxDepth {
		return
	}
	w.stack[key] = true
	ins := classfile.Decode(m.Code)
	for i := range ins {
		w.insn(c, ins, i, sd, locals, depth+1)
	}
	delete(w.stack, key)
}

// inlineClass inlines the encode and decode methods of an anonymous StreamCodec class.
func (w *walker) inlineClass(name string, sd byte, depth int) {
	c := w.x.jar.Load(name)
	if c == nil || w.stack[name] {
		return
	}
	w.stack[name] = true
	for _, m := range c.Methods {
		if (m.Name == "encode" || m.Name == "decode") && m.Access&0x1040 == 0 { // not bridge or synthetic
			w.inline(name, m.Name, m.Desc, side(sd, m.Name, m.Desc), nil, depth)
		}
	}
	delete(w.stack, name)
}

// isPacket reports whether a class implements Packet (ClientboundLevelChunkPacketData does not:
// it is a part of one).
func (x *extractor) isPacket(name string) bool {
	for i := 0; i < 8 && name != ""; i++ {
		c := x.jar.Load(name)
		if c == nil {
			return false
		}
		for _, in := range c.Interfaces {
			if in == "net/minecraft/network/protocol/Packet" || in == "net/minecraft/network/protocol/BundlePacket" {
				return true
			}
		}
		name = c.Super
	}
	return false
}

func (x *extractor) isCodecClass(name string) bool {
	for i := 0; i < 8 && name != ""; i++ {
		c := x.jar.Load(name)
		if c == nil {
			return false
		}
		for _, in := range c.Interfaces {
			if strings.HasPrefix(in, "net/minecraft/network/codec/Stream") {
				return true
			}
		}
		name = c.Super
	}
	return false
}

func (x *extractor) enqueueMethod(owner, name, desc string) string {
	key := short(owner) + "." + name + shortDesc(desc)
	if x.queued[key] {
		return key
	}
	x.queued[key] = true
	x.queue = append(x.queue, func() {
		var toks []limits.Token
		w := &walker{x: x, top: top(owner), stack: map[string]bool{}, toks: &toks}
		w.inline(owner, name, desc, side(0, name, desc), nil, 0)
		x.raw[key] = &entry{kind: "method", toks: toks}
	})
	return key
}

func (x *extractor) enqueueClass(name string) string {
	key := short(name)
	if x.queued[key] {
		return key
	}
	x.queued[key] = true
	x.queue = append(x.queue, func() {
		var toks []limits.Token
		w := &walker{x: x, top: top(name), stack: map[string]bool{}, toks: &toks}
		w.inlineClass(name, 0, 0)
		x.raw[key] = &entry{kind: "class", toks: toks}
	})
	return key
}

// pipeline are the connection's frame and compression classes: their bounds are checked by hand
// (the frame length's bytes, the largest packet inflated...), so every method is walked for them.
var pipeline = []string{
	"net/minecraft/network/Varint21FrameDecoder",
	"net/minecraft/network/Varint21LengthFieldPrepender",
	"net/minecraft/network/CompressionDecoder",
	"net/minecraft/network/CompressionEncoder",
	"net/minecraft/network/PacketDecoder",
	"net/minecraft/network/PacketEncoder",
}

func (x *extractor) pipeline(name string) {
	c := x.jar.Load(name)
	if c == nil {
		return
	}
	var toks []limits.Token
	ms := append([]*classfile.Method(nil), c.Methods...)
	sort.Slice(ms, func(i, j int) bool { return ms[i].Name+ms[i].Desc < ms[j].Name+ms[j].Desc })
	for _, m := range ms {
		if m.Code == nil || strings.HasPrefix(m.Name, "lambda$") || m.Access&0x1040 != 0 {
			continue
		}
		sd := byte('w')
		if strings.Contains(name, "Decoder") {
			sd = 'r'
		}
		w := &walker{x: x, top: top(name), stack: map[string]bool{}, toks: &toks}
		from := len(toks)
		w.inline(name, m.Name, m.Desc, sd, nil, 0)
		for k := from; k < len(toks); k++ {
			toks[k].Field = m.Name
		}
	}
	x.raw[short(name)] = &entry{kind: "pipeline", toks: toks, nonLeaf: true}
}
