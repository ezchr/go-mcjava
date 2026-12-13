// Package classfile is a minimal Java class file reader for the generators that read Mojang's
// server jar (cmd/limitgen; cmd/layoutgen has its own copy of the same reader): the constant pool
// with its numbers, the fields with their constant values, the methods' code and the bootstrap
// methods. No Java is needed.
package classfile

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Constant pool tags.
const (
	TagUtf8        = 1
	TagInteger     = 3
	TagFloat       = 4
	TagLong        = 5
	TagDouble      = 6
	TagClass       = 7
	TagString      = 8
	TagFieldref    = 9
	TagMethodref   = 10
	TagIMethodref  = 11
	TagNameAndType = 12
	TagMethodType  = 16
	TagHandle      = 15
	TagIndy        = 18
)

// Const is one constant pool entry.
type Const struct {
	Tag  byte
	A, B uint16 // indexes (class: A=name; ref: A=class B=nameAndType; nat: A=name B=desc; handle: A=kind B=ref; indy: A=bsm B=nat)
	S    string // Utf8
	N    int64  // Integer and Long values (Float and Double: their bits)
}

// Method is a method and its bytecode (nil when abstract or native).
type Method struct {
	Access     uint16
	Name, Desc string
	Code       []byte
}

// Field is a field and, for a static final constant, the pool index of its ConstantValue (0 if none).
type Field struct {
	Access     uint16
	Name, Desc string
	Value      uint16
}

// Class is a parsed class file.
type Class struct {
	Name, Super string
	Access      uint16
	Interfaces  []string
	CP          []Const
	Methods     []*Method
	Fields      []Field
	Bootstrap   [][]uint16 // per bootstrap method: [ref, args...]
}

type reader struct {
	b   []byte
	off int
}

func (r *reader) u1() byte   { v := r.b[r.off]; r.off++; return v }
func (r *reader) u2() uint16 { v := binary.BigEndian.Uint16(r.b[r.off:]); r.off += 2; return v }
func (r *reader) u4() uint32 { v := binary.BigEndian.Uint32(r.b[r.off:]); r.off += 4; return v }
func (r *reader) skip(n int) { r.off += n }

// Parse reads a class file.
func Parse(b []byte) (c *Class, err error) {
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
	c = &Class{CP: make([]Const, n)}
	for i := 1; i < n; i++ {
		t := r.u1()
		e := Const{Tag: t}
		switch t {
		case TagUtf8:
			l := int(r.u2())
			e.S = string(r.b[r.off : r.off+l]) // modified UTF-8; names are ASCII
			r.skip(l)
		case TagInteger, TagFloat:
			e.N = int64(int32(r.u4()))
		case TagLong, TagDouble:
			e.N = int64(uint64(r.u4())<<32 | uint64(r.u4()))
			c.CP[i] = e
			i++ // 8-byte constants take two slots
			continue
		case TagClass, TagString, TagMethodType, 19, 20:
			e.A = r.u2()
		case TagFieldref, TagMethodref, TagIMethodref, TagNameAndType, 17, TagIndy:
			e.A, e.B = r.u2(), r.u2()
		case TagHandle:
			e.A = uint16(r.u1())
			e.B = r.u2()
		default:
			return nil, fmt.Errorf("constant tag %d", t)
		}
		c.CP[i] = e
	}
	c.Access = r.u2()
	c.Name = c.ClassName(r.u2())
	if s := r.u2(); s != 0 {
		c.Super = c.ClassName(s)
	}
	for k := int(r.u2()); k > 0; k-- {
		c.Interfaces = append(c.Interfaces, c.ClassName(r.u2()))
	}
	for k := int(r.u2()); k > 0; k-- {
		f := Field{Access: r.u2(), Name: c.Utf(r.u2()), Desc: c.Utf(r.u2())}
		for a := int(r.u2()); a > 0; a-- {
			name := c.Utf(r.u2())
			l := int(r.u4())
			if name == "ConstantValue" && l == 2 {
				f.Value = binary.BigEndian.Uint16(r.b[r.off:])
			}
			r.skip(l)
		}
		c.Fields = append(c.Fields, f)
	}
	for k := int(r.u2()); k > 0; k-- {
		m := &Method{Access: r.u2(), Name: c.Utf(r.u2()), Desc: c.Utf(r.u2())}
		for a := int(r.u2()); a > 0; a-- {
			name := c.Utf(r.u2())
			l := int(r.u4())
			if name == "Code" {
				cl := int(binary.BigEndian.Uint32(r.b[r.off+4:]))
				m.Code = r.b[r.off+8 : r.off+8+cl]
			}
			r.skip(l)
		}
		c.Methods = append(c.Methods, m)
	}
	for a := int(r.u2()); a > 0; a-- {
		name := c.Utf(r.u2())
		l := int(r.u4())
		if name == "BootstrapMethods" {
			s := &reader{b: r.b[r.off : r.off+l]}
			for k := int(s.u2()); k > 0; k-- {
				bm := []uint16{s.u2()}
				for j := int(s.u2()); j > 0; j-- {
					bm = append(bm, s.u2())
				}
				c.Bootstrap = append(c.Bootstrap, bm)
			}
		}
		r.skip(l)
	}
	return c, nil
}

// Utf is the string of a Utf8 constant.
func (c *Class) Utf(i uint16) string { return c.CP[i].S }

// ClassName is the internal name of a Class constant.
func (c *Class) ClassName(i uint16) string { return c.Utf(c.CP[i].A) }

// Ref returns the owner, name and descriptor of a field, method or interface method ref.
func (c *Class) Ref(i uint16) (owner, name, desc string) {
	e := c.CP[i]
	nat := c.CP[e.B]
	return c.ClassName(e.A), c.Utf(nat.A), c.Utf(nat.B)
}

// Handle returns the reference kind and target of a method handle constant.
func (c *Class) Handle(i uint16) (kind byte, owner, name, desc string, ok bool) {
	e := c.CP[i]
	if e.Tag != TagHandle {
		return 0, "", "", "", false
	}
	o, n, d := c.Ref(e.B)
	return byte(e.A), o, n, d, true
}

// Number returns an Integer or Long constant (ok false for any other constant).
func (c *Class) Number(i uint16) (v int64, long, ok bool) {
	if int(i) >= len(c.CP) {
		return 0, false, false
	}
	switch e := c.CP[i]; e.Tag {
	case TagInteger:
		return e.N, false, true
	case TagLong:
		return e.N, true, true
	}
	return 0, false, false
}

// FindMethod returns the method with this name and descriptor, or nil.
func (c *Class) FindMethod(name, desc string) *Method {
	for _, m := range c.Methods {
		if m.Name == name && m.Desc == desc {
			return m
		}
	}
	return nil
}

// Insn is one decoded instruction.
type Insn struct {
	Op    byte
	Arg   uint16 // constant pool index (ldc, field and method instructions, new...)
	Val   int32  // iconst, bipush, sipush
	Local int    // the local variable of a load or store, -1 for other instructions
}

// Decode walks code linearly. Branch targets are ignored: the instructions come in the order
// javac laid them out, which follows the source order of the reads and writes.
func Decode(code []byte) []Insn {
	var out []Insn
	for pc := 0; pc < len(code); {
		op := code[pc]
		in := Insn{Op: op, Local: -1}
		n := 1
		switch {
		case op == 0x10 || op == 0x12 || (op >= 0x15 && op <= 0x19) || (op >= 0x36 && op <= 0x3a) || op == 0xa9 || op == 0xbc:
			n = 2
			if op == 0x12 {
				in.Arg = uint16(code[pc+1])
			}
			if op == 0x10 {
				in.Val = int32(int8(code[pc+1]))
			}
			if (op >= 0x15 && op <= 0x19) || (op >= 0x36 && op <= 0x3a) {
				in.Local = int(code[pc+1])
			}
		case op == 0x11 || op == 0x13 || op == 0x14 || op == 0x84 || (op >= 0x99 && op <= 0xa8) ||
			(op >= 0xb2 && op <= 0xb8) || op == 0xbb || op == 0xbd || op == 0xc0 || op == 0xc1 || op == 0xc6 || op == 0xc7:
			n = 3
			in.Arg = binary.BigEndian.Uint16(code[pc+1:])
			if op == 0x11 {
				in.Val = int32(int16(in.Arg))
			}
		case op == 0xb9 || op == 0xba || op == 0xc8 || op == 0xc9:
			n = 5
			in.Arg = binary.BigEndian.Uint16(code[pc+1:])
		case op == 0xc5:
			n = 4
		case op == 0xc4: // wide
			n = 4
			if code[pc+1] == 0x84 {
				n = 6
			} else {
				in.Op = code[pc+1]
				in.Local = int(binary.BigEndian.Uint16(code[pc+2:]))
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
		switch {
		case op >= 0x02 && op <= 0x08: // iconst_m1..iconst_5
			in.Val = int32(op) - 3
		case op == 0x09 || op == 0x0a: // lconst_0, lconst_1
			in.Val = int32(op) - 9
		case op >= 0x1a && op <= 0x2d: // iload_0..aload_3
			in.Local = int(op-0x1a) % 4
		case op >= 0x3b && op <= 0x4e: // istore_0..astore_3
			in.Local = int(op-0x3b) % 4
		}
		out = append(out, in)
		pc += n
	}
	return out
}

// Const reports the number an instruction pushes, if it pushes an int or long constant.
func (c *Class) Const(in Insn) (v int64, long, ok bool) {
	switch {
	case in.Op >= 0x02 && in.Op <= 0x08, in.Op == 0x10, in.Op == 0x11:
		return int64(in.Val), false, true
	case in.Op == 0x09 || in.Op == 0x0a:
		return int64(in.Val), true, true
	case in.Op == 0x12 || in.Op == 0x13 || in.Op == 0x14:
		return c.Number(in.Arg)
	}
	return 0, false, false
}

// Unbounded reports whether v is Integer.MAX_VALUE or Long.MAX_VALUE, which Minecraft passes as
// "no limit".
func Unbounded(v int64) bool { return v == math.MaxInt32 || v == math.MaxInt64 }
