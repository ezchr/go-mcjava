package main

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
)

// A minimal class file reader: the constant pool, the methods' code and the bootstrap methods.
// (cmd/layoutgen has its own; this one also keeps Integer constants, which ldc pushes.)

type cpEntry struct {
	tag  byte
	a, b uint16 // class: a=name; ref: a=class b=nameAndType; nat: a=name b=desc; mh: a=kind b=ref; indy: a=bsm b=nat; string: a=utf
	s    string // Utf8
	i    int32  // Integer
}

type method struct {
	name, desc string
	code       []byte
}

type class struct {
	name      string
	cp        []cpEntry
	methods   []*method
	bootstrap [][]uint16 // per bootstrap method: [ref, args...]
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
			e.s = string(r.b[r.off : r.off+l]) // modified UTF-8; identifiers are ASCII
			r.skip(l)
		case 3:
			e.i = int32(r.u4())
		case 4:
			r.skip(4)
		case 5, 6:
			r.skip(8)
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
	r.skip(2) // access
	c.name = c.className(r.u2())
	r.skip(2) // super
	r.skip(2 * int(r.u2()))
	for k := int(r.u2()); k > 0; k-- { // fields
		r.skip(6)
		skipAttrs(r)
	}
	for k := int(r.u2()); k > 0; k-- {
		r.skip(2)
		m := &method{name: c.utf(r.u2()), desc: c.utf(r.u2())}
		for a := int(r.u2()); a > 0; a-- {
			name := c.utf(r.u2())
			l := int(r.u4())
			if name == "Code" {
				cl := int(binary.BigEndian.Uint32(r.b[r.off+4:]))
				m.code = r.b[r.off+8 : r.off+8+cl]
			}
			r.skip(l)
		}
		c.methods = append(c.methods, m)
	}
	for a := int(r.u2()); a > 0; a-- {
		name := c.utf(r.u2())
		l := int(r.u4())
		if name == "BootstrapMethods" {
			s := &reader{b: r.b[r.off : r.off+l]}
			for k := int(s.u2()); k > 0; k-- {
				bm := []uint16{s.u2()}
				for j := int(s.u2()); j > 0; j-- {
					bm = append(bm, s.u2())
				}
				c.bootstrap = append(c.bootstrap, bm)
			}
		}
		r.skip(l)
	}
	return c, nil
}

func skipAttrs(r *reader) {
	for a := int(r.u2()); a > 0; a-- {
		r.skip(2)
		r.skip(int(r.u4()))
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

// constant is an ldc operand: a string (ok true, s set) or an int (isInt).
func (c *class) constant(i uint16) (s string, n int32, isString, isInt bool) {
	e := c.cp[i]
	switch e.tag {
	case 8:
		return c.utf(e.a), 0, true, false
	case 3:
		return "", e.i, false, true
	}
	return "", 0, false, false
}

// lambdaTarget is the method an invokedynamic's bootstrap hands over (a lambda body), if it is
// one of this class's methods.
func (c *class) lambdaTarget(indy uint16) *method {
	e := c.cp[indy]
	if int(e.a) >= len(c.bootstrap) {
		return nil
	}
	for _, arg := range c.bootstrap[e.a][1:] {
		h := c.cp[arg]
		if h.tag != 15 {
			continue
		}
		owner, name, desc := c.ref(h.b)
		if owner == c.name {
			if m := c.find(name, desc); m != nil {
				return m
			}
		}
	}
	return nil
}

func (c *class) find(name, desc string) *method {
	for _, m := range c.methods {
		if m.name == name && (desc == "" || m.desc == desc) {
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
}

const (
	opBipush          = 0x10
	opSipush          = 0x11
	opLdc             = 0x12
	opLdcW            = 0x13
	opGetstatic       = 0xb2
	opPutstatic       = 0xb3
	opInvokevirtual   = 0xb6
	opInvokespecial   = 0xb7
	opInvokestatic    = 0xb8
	opInvokeinterface = 0xb9
	opInvokedynamic   = 0xba
	opNew             = 0xbb
)

// decode walks code linearly, in the order javac laid it out.
func decode(code []byte) []insn {
	var out []insn
	for pc := 0; pc < len(code); {
		op := code[pc]
		in := insn{op: op}
		n := 1
		switch {
		case op == 0x10 || op == 0x12 || (op >= 0x15 && op <= 0x19) || (op >= 0x36 && op <= 0x3a) || op == 0xa9 || op == 0xbc:
			n = 2
			if op == 0x12 {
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
		out = append(out, in)
		pc += n
	}
	return out
}

// jar is an opened server jar.
type jar struct {
	files map[string]*zip.File
	z     *zip.ReadCloser
}

func openJar(path string) (*jar, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	j := &jar{files: map[string]*zip.File{}, z: z}
	for _, f := range z.File {
		j.files[f.Name] = f
	}
	return j, nil
}

func (j *jar) read(name string) ([]byte, error) {
	f := j.files[name]
	if f == nil {
		return nil, fmt.Errorf("%s: not in the jar", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func (j *jar) class(name string) (*class, error) {
	b, err := j.read(name + ".class")
	if err != nil {
		return nil, err
	}
	return parseClass(b)
}
