package main

import (
	"encoding/binary"
	"fmt"
	"math"
)

// The class file reader of cmd/layoutgen (constant pool, method code, bootstrap methods), plus
// what this generator needs on top: numeric constants, the fields' ConstantValue and the
// annotations (declaration and type annotations) on classes, fields, methods and parameters.

type cpEntry struct {
	tag  byte
	a, b uint16 // indexes (class: a=name; ref: a=class b=nameAndType; nat: a=name b=desc; mh: a=kind b=ref; indy: a=bsm b=nat)
	s    string // Utf8
	num  int64  // Integer, Long; Float and Double as their bits
}

type method struct {
	access     uint16
	name, desc string
	code       []byte
	annots     []annot
}

type field struct {
	access     uint16
	name, desc string
	constant   uint16 // ConstantValue index, 0 for none
	annots     []annot
}

// annot is one annotation: its type descriptor and, for a type annotation, where it sits
// (target 0x13 a field's type, 0x14 a method's return type, 0x16 a parameter's type with param
// its index); -1 for a declaration annotation.
type annot struct {
	desc   string
	target int
	param  int
}

type class struct {
	name, super string
	access      uint16
	interfaces  []string
	cp          []cpEntry
	methods     []*method
	fields      []field
	bootstrap   [][]uint16 // per bootstrap method: [ref, args...]
	annots      []annot
}

type reader struct {
	b   []byte
	off int
}

func (r *reader) u1() byte   { v := r.b[r.off]; r.off++; return v }
func (r *reader) u2() uint16 { v := binary.BigEndian.Uint16(r.b[r.off:]); r.off += 2; return v }
func (r *reader) u4() uint32 { v := binary.BigEndian.Uint32(r.b[r.off:]); r.off += 4; return v }
func (r *reader) skip(n int) { r.off += n }

func parseClass(b []byte) (c *class, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("bad class file: %v", e)
		}
	}()
	r := &reader{b: b}
	if r.u4() != 0xCAFEBABE {
		return nil, fmt.Errorf("not a class file")
	}
	r.skip(4)
	n := int(r.u2())
	c = &class{cp: make([]cpEntry, n)}
	for i := 1; i < n; i++ {
		t := r.u1()
		e := cpEntry{tag: t}
		switch t {
		case 1:
			l := int(r.u2())
			e.s = string(r.b[r.off : r.off+l]) // modified UTF-8; names are ASCII
			r.skip(l)
		case 3, 4:
			e.num = int64(int32(r.u4()))
		case 5, 6:
			e.num = int64(uint64(r.u4())<<32 | uint64(r.u4()))
			c.cp[i] = e
			i++
			continue
		case 7, 8, 16, 19, 20:
			e.a = r.u2()
		case 9, 10, 11, 12, 17, 18:
			e.a, e.b = r.u2(), r.u2()
		case 15:
			e.a = uint16(r.u1())
			e.b = r.u2()
		default:
			return nil, fmt.Errorf("constant tag %d", t)
		}
		c.cp[i] = e
	}
	c.access = r.u2()
	c.name = c.className(r.u2())
	if s := r.u2(); s != 0 {
		c.super = c.className(s)
	}
	for k := int(r.u2()); k > 0; k-- {
		c.interfaces = append(c.interfaces, c.className(r.u2()))
	}
	for k := int(r.u2()); k > 0; k-- {
		f := field{access: r.u2(), name: c.utf(r.u2()), desc: c.utf(r.u2())}
		for a := int(r.u2()); a > 0; a-- {
			name := c.utf(r.u2())
			l := int(r.u4())
			switch name {
			case "ConstantValue":
				f.constant = binary.BigEndian.Uint16(r.b[r.off:])
			default:
				f.annots = c.annotations(name, r.b[r.off:r.off+l], f.annots)
			}
			r.skip(l)
		}
		c.fields = append(c.fields, f)
	}
	for k := int(r.u2()); k > 0; k-- {
		m := &method{access: r.u2(), name: c.utf(r.u2()), desc: c.utf(r.u2())}
		for a := int(r.u2()); a > 0; a-- {
			name := c.utf(r.u2())
			l := int(r.u4())
			if name == "Code" {
				cl := int(binary.BigEndian.Uint32(r.b[r.off+4:]))
				m.code = r.b[r.off+8 : r.off+8+cl]
			} else {
				m.annots = c.annotations(name, r.b[r.off:r.off+l], m.annots)
			}
			r.skip(l)
		}
		c.methods = append(c.methods, m)
	}
	for a := int(r.u2()); a > 0; a-- {
		name := c.utf(r.u2())
		l := int(r.u4())
		switch name {
		case "BootstrapMethods":
			s := &reader{b: r.b[r.off : r.off+l]}
			for k := int(s.u2()); k > 0; k-- {
				bm := []uint16{s.u2()}
				for j := int(s.u2()); j > 0; j-- {
					bm = append(bm, s.u2())
				}
				c.bootstrap = append(c.bootstrap, bm)
			}
		default:
			c.annots = c.annotations(name, r.b[r.off:r.off+l], c.annots)
		}
		r.skip(l)
	}
	return c, nil
}

// annotations appends the annotations of attribute name (body b) to to; other attributes leave
// it as it is.
func (c *class) annotations(name string, b []byte, to []annot) []annot {
	r := &reader{b: b}
	switch name {
	case "RuntimeVisibleAnnotations", "RuntimeInvisibleAnnotations":
		for k := int(r.u2()); k > 0; k-- {
			to = append(to, annot{desc: c.annotation(r), target: -1})
		}
	case "RuntimeVisibleParameterAnnotations", "RuntimeInvisibleParameterAnnotations":
		np := int(r.u1())
		for p := 0; p < np; p++ {
			for k := int(r.u2()); k > 0; k-- {
				to = append(to, annot{desc: c.annotation(r), target: 0x16, param: p})
			}
		}
	case "RuntimeVisibleTypeAnnotations", "RuntimeInvisibleTypeAnnotations":
		for k := int(r.u2()); k > 0; k-- {
			t := int(r.u1())
			a := annot{target: t}
			switch {
			case t == 0x00 || t == 0x01 || t == 0x16:
				a.param = int(r.u1())
			case t == 0x10 || t == 0x17 || t == 0x42 || (t >= 0x43 && t <= 0x46):
				r.skip(2)
			case t == 0x11 || t == 0x12:
				r.skip(2)
			case t == 0x40 || t == 0x41:
				r.skip(6 * int(r.u2()))
			case t >= 0x47 && t <= 0x4b:
				r.skip(3)
			}
			r.skip(2 * int(r.u1())) // type_path
			a.desc = c.annotation(r)
			to = append(to, a)
		}
	}
	return to
}

// annotation reads one annotation structure and returns its type descriptor.
func (c *class) annotation(r *reader) string {
	desc := c.utf(r.u2())
	for k := int(r.u2()); k > 0; k-- {
		r.skip(2)
		c.elementValue(r)
	}
	return desc
}

func (c *class) elementValue(r *reader) {
	switch r.u1() {
	case 'e':
		r.skip(4)
	case '@':
		c.annotation(r)
	case '[':
		for k := int(r.u2()); k > 0; k-- {
			c.elementValue(r)
		}
	default: // a constant or a class
		r.skip(2)
	}
}

func (c *class) utf(i uint16) string       { return c.cp[i].s }
func (c *class) className(i uint16) string { return c.utf(c.cp[i].a) }

// ref returns the owner, name and descriptor of a field, method or interface method ref.
func (c *class) ref(i uint16) (owner, name, desc string) {
	e := c.cp[i]
	nat := c.cp[e.b]
	return c.className(e.a), c.utf(nat.a), c.utf(nat.b)
}

// handle returns the target of a method handle constant.
func (c *class) handle(i uint16) (owner, name, desc string, ok bool) {
	e := c.cp[i]
	if e.tag != 15 {
		return "", "", "", false
	}
	o, n, d := c.ref(e.b)
	return o, n, d, true
}

// number returns the value of an Integer, Long, Float or Double constant as an int64 (floats
// only when they hold a whole number).
func (c *class) number(i uint16) (int64, bool) {
	e := c.cp[i]
	switch e.tag {
	case 3, 5:
		return e.num, true
	case 4:
		f := float64(math.Float32frombits(uint32(e.num)))
		return int64(f), f == math.Trunc(f)
	case 6:
		f := math.Float64frombits(uint64(e.num))
		return int64(f), f == math.Trunc(f)
	}
	return 0, false
}

func (c *class) findMethod(name, desc string) *method {
	for _, m := range c.methods {
		if m.name == name && m.desc == desc {
			return m
		}
	}
	return nil
}

// insn is one decoded instruction: its opcode and constant pool / local operand.
type insn struct {
	op  byte
	arg uint16
	val int32 // iconst, bipush, sipush
	pc  int
}

// decode walks code linearly. Branch targets are ignored: the instructions come in the order
// javac laid them out.
func decode(code []byte) []insn {
	var out []insn
	for pc := 0; pc < len(code); {
		op := code[pc]
		in := insn{op: op, pc: pc}
		n := 1
		switch {
		case op == 0x10 || op == 0x12 || (op >= 0x15 && op <= 0x19) || (op >= 0x36 && op <= 0x3a) || op == 0xa9 || op == 0xbc:
			n = 2
			if op == 0x12 || (op >= 0x15 && op <= 0x19) || (op >= 0x36 && op <= 0x3a) {
				in.arg = uint16(code[pc+1])
			}
			if op == 0x10 {
				in.val = int32(int8(code[pc+1]))
			}
		case op == 0x11 || op == 0x13 || op == 0x14 || op == 0x84 || (op >= 0x99 && op <= 0xa8) ||
			(op >= 0xb2 && op <= 0xb8) || op == 0xbb || op == 0xbd || op == 0xc0 || op == 0xc1 || op == 0xc6 || op == 0xc7:
			n = 3
			in.arg = binary.BigEndian.Uint16(code[pc+1:])
			if op == 0x11 {
				in.val = int32(int16(in.arg))
			}
			if op == 0x84 {
				in.arg = uint16(code[pc+1])
			}
		case op == 0xb9 || op == 0xba || op == 0xc8 || op == 0xc9:
			n = 5
			in.arg = binary.BigEndian.Uint16(code[pc+1:])
		case op == 0xc5:
			n = 4
		case op == 0xc4:
			n = 4
			if code[pc+1] == 0x84 {
				n = 6
			}
		case op == 0xaa:
			p := (pc + 4) &^ 3
			lo := int32(binary.BigEndian.Uint32(code[p+4:]))
			hi := int32(binary.BigEndian.Uint32(code[p+8:]))
			n = p + 12 + 4*int(hi-lo+1) - pc
		case op == 0xab:
			p := (pc + 4) &^ 3
			np := int(binary.BigEndian.Uint32(code[p+4:]))
			n = p + 8 + 8*np - pc
		}
		if op >= 0x02 && op <= 0x08 {
			in.val = int32(op) - 3
		}
		if op >= 0x1a && op <= 0x2d { // iload_n .. aload_n
			in.arg = uint16((op - 0x1a) % 4)
		}
		if op >= 0x3b && op <= 0x4e { // istore_n .. astore_n
			in.arg = uint16((op - 0x3b) % 4)
		}
		out = append(out, in)
		pc += n
	}
	return out
}

// intConst returns the value pushed by an iconst, bipush, sipush or ldc of an Integer.
func (c *class) intConst(in insn) (int64, bool) {
	switch {
	case in.op >= 0x02 && in.op <= 0x08, in.op == 0x10, in.op == 0x11:
		return int64(in.val), true
	case in.op == 0x12 || in.op == 0x13:
		if e := c.cp[in.arg]; e.tag == 3 {
			return e.num, true
		}
	case in.op == 0x14:
		if e := c.cp[in.arg]; e.tag == 5 {
			return e.num, true
		}
	case in.op == 0x09 || in.op == 0x0a: // lconst_0, lconst_1
		return int64(in.op - 0x09), true
	}
	return 0, false
}
