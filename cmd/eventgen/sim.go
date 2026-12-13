package main

import "strings"

// Bytecode helpers: a small operand stack simulation to read constructor arguments, and the
// tracing of an enum's id field back to the constants its initializer passes.

// argument is one constructor argument found by simulate: a constant int, a local variable (a
// parameter of the calling constructor), or another expression of the parameter's type.
type argument struct {
	desc    string
	isConst bool
	value   int64
	local   int // the local slot of a lone load, -1 for anything else
}

// ctorArgs calls f for each `putstatic` of an object built right before it (new T; dup; args;
// invokespecial T.<init>) in a class initializer, with the constructor's arguments.
func ctorArgs(c *class, m *method, f func(owner, field, typ, desc string, args []argument)) {
	simulate(c, m, nil, f)
}

// simulate follows a method's operand stack: onInit sees every constructor call (this() and
// super() calls with self true), onPut every putstatic of the object a constructor call just
// built. Code it cannot follow (branches, unusual stack operations) ends the walk.
func simulate(c *class, m *method, onInit func(owner, desc string, args []argument, self bool), onPut func(owner, field, typ, desc string, args []argument)) {
	if m.code == nil {
		return
	}
	ins := decode(m.code)
	var stack []int // per value on the stack: the index of its first instruction
	push := func(i int) { stack = append(stack, i) }
	pop := func(n int) int {
		if n > len(stack) {
			panic("stack underflow")
		}
		first := -1
		if n > 0 {
			first = stack[len(stack)-n]
		}
		stack = stack[:len(stack)-n]
		return first
	}
	type built struct {
		typ, desc string
		args      []argument
	}
	var last *built
	defer func() { recover() }()
	for i, in := range ins {
		op := in.op
		cur := last
		last = nil
		switch {
		case op == 0x00: // nop
		case op == 0x01 || (op >= 0x02 && op <= 0x14) || (op >= 0x15 && op <= 0x2d):
			push(i)
		case op >= 0x2e && op <= 0x35: // array loads
			s := pop(2)
			push(s)
		case op >= 0x36 && op <= 0x4e:
			pop(1)
		case op >= 0x4f && op <= 0x56:
			pop(3)
		case op == 0x57:
			pop(1)
		case op == 0x59: // dup
			push(stack[len(stack)-1])
		case op >= 0x60 && op <= 0x73, op >= 0x78 && op <= 0x83, op >= 0x94 && op <= 0x98:
			s := pop(2)
			push(s)
		case op >= 0x74 && op <= 0x77, op >= 0x85 && op <= 0x93, op == 0x84, op == 0xbc, op == 0xbd, op == 0xbe, op == 0xc0, op == 0xc1:
			// unary, conversions, iinc, newarray, anewarray, arraylength, checkcast, instanceof
		case op == 0xb2: // getstatic
			push(i)
		case op == 0xb3: // putstatic
			pop(1)
			if cur != nil && onPut != nil {
				owner, name, _ := c.ref(in.arg)
				onPut(owner, name, cur.typ, cur.desc, cur.args)
			}
		case op == 0xb4: // getfield
		case op == 0xb5:
			pop(2)
		case op >= 0xb6 && op <= 0xb9:
			owner, name, desc := c.ref(in.arg)
			ps := paramDescs(desc)
			n := len(ps)
			var args []argument
			if op == 0xb7 && name == "<init>" {
				starts := append([]int(nil), stack[len(stack)-n:]...)
				for k := range ps {
					end := i
					if k+1 < n {
						end = starts[k+1]
					}
					a := argument{desc: ps[k], local: -1}
					if end-starts[k] == 1 {
						ld := ins[starts[k]]
						if v, ok := c.intConst(ld); ok {
							a.isConst, a.value = true, v
						} else if (ld.op >= 0x15 && ld.op <= 0x19) || (ld.op >= 0x1a && ld.op <= 0x2d) {
							a.local = int(ld.arg)
						}
					}
					args = append(args, a)
				}
			}
			s := pop(n)
			if op != 0xb8 {
				s = pop(1)
			}
			if op == 0xb7 && name == "<init>" {
				self := s >= 0 && ins[s].op == 0x2a // aload_0: this() or super()
				if onInit != nil {
					onInit(owner, desc, args, self)
				}
				if !self {
					last = &built{typ: owner, desc: desc, args: args}
				}
				continue
			}
			if !strings.HasSuffix(desc, ")V") {
				if s < 0 {
					s = i
				}
				push(s)
			}
		case op == 0xba: // invokedynamic
			_, desc := c.nat(c.cp[in.arg].b)
			s := pop(len(paramDescs(desc)))
			if s < 0 {
				s = i
			}
			push(s)
		case op == 0xbb: // new
			push(i)
		default:
			return
		}
	}
}

// nat returns a NameAndType's name and descriptor.
func (c *class) nat(i uint16) (name, desc string) {
	e := c.cp[i]
	return c.utf(e.a), c.utf(e.b)
}

// paramDescs splits a method descriptor's parameters.
func paramDescs(desc string) []string {
	p := desc[1:strings.IndexByte(desc, ')')]
	var out []string
	for i := 0; i < len(p); {
		j := i
		for p[j] == '[' {
			j++
		}
		if p[j] == 'L' {
			j = j + strings.IndexByte(p[j:], ';')
		}
		out = append(out, p[i:j+1])
		i = j + 1
	}
	return out
}

// intFieldRead returns the int field of enum that a method reads and returns, if its body is
// just that (aload_0; getfield; ireturn).
func (x *extractor) intFieldRead(owner, name, desc, enum string) string {
	c := x.classes[owner]
	if c == nil {
		return ""
	}
	m := c.findMethod(name, desc)
	if m == nil || m.code == nil {
		return ""
	}
	ins := decode(m.code)
	if len(ins) != 3 || ins[0].op != 0x2a || ins[1].op != 0xb4 || ins[2].op != 0xac {
		return ""
	}
	o, f, d := c.ref(ins[1].arg)
	if o != enum || d != "I" {
		return ""
	}
	return f
}

// fieldSource is where a constructor gets the value it stores in a field: one of its parameters,
// or a constant.
type fieldSource struct {
	param   int // -1: the constant
	isConst bool
	value   int64
}

// fieldFrom follows a constructor of class k (and the this() and super() calls it makes) to the
// source of the int field f of enum. Enum constants with bodies are subclasses whose constructor
// passes its parameters to the enum's.
func (x *extractor) fieldFrom(k, desc, enum, f string, depth int) (fieldSource, bool) {
	c := x.classes[k]
	if c == nil || depth > 4 {
		return fieldSource{}, false
	}
	m := c.findMethod("<init>", desc)
	if m == nil || m.code == nil {
		return fieldSource{}, false
	}
	ps := paramDescs(desc)
	slots := map[int]int{} // local slot -> parameter index
	s := 1
	for i, p := range ps {
		slots[s] = i
		s++
		if p == "J" || p == "D" {
			s++
		}
	}
	ins := decode(m.code)
	for i := 2; i < len(ins); i++ {
		if ins[i].op != 0xb5 {
			continue
		}
		o, n, _ := c.ref(ins[i].arg)
		if o != enum || n != f || ins[i-2].op != 0x2a {
			continue
		}
		ld := ins[i-1]
		if v, ok := c.intConst(ld); ok {
			return fieldSource{param: -1, isConst: true, value: v}, true
		}
		if p, ok := slots[int(ld.arg)]; ok && (ld.op == 0x15 || (ld.op >= 0x1a && ld.op <= 0x1d)) {
			return fieldSource{param: p}, true
		}
		return fieldSource{}, false
	}
	var out fieldSource
	found := false
	simulate(c, m, func(owner, d string, args []argument, self bool) {
		if found || !self || (owner != k && owner != c.super) {
			return
		}
		src, ok := x.fieldFrom(owner, d, enum, f, depth+1)
		if !ok {
			return
		}
		found = true
		if src.isConst {
			out = src
			return
		}
		a := args[src.param]
		switch p, ok := slots[a.local]; {
		case a.isConst:
			out = fieldSource{param: -1, isConst: true, value: a.value}
		case a.local >= 0 && ok:
			out = fieldSource{param: p}
		default:
			found = false
		}
	}, nil)
	return out, found
}

// enumFieldValues returns each enum constant's value of the int field f, in declaration order;
// nil unless every constant's value is a constant its initializer passes.
func (x *extractor) enumFieldValues(ec *class, f string) (map[string]int64, []string) {
	vals := map[string]int64{}
	var order []string
	clinit := ec.findMethod("<clinit>", "()V")
	if clinit == nil {
		return nil, nil
	}
	ctorArgs(ec, clinit, func(owner, field, typ, desc string, args []argument) {
		if owner != ec.name || (typ != ec.name && (x.classes[typ] == nil || x.classes[typ].super != ec.name)) {
			return
		}
		src, ok := x.fieldFrom(typ, desc, ec.name, f, 0)
		switch {
		case !ok:
			return
		case src.isConst:
			vals[field] = src.value
		case src.param < len(args) && args[src.param].isConst:
			vals[field] = args[src.param].value
		default:
			return
		}
		order = append(order, field)
	})
	for _, fl := range ec.fields {
		if fl.access&0x4000 != 0 {
			if _, ok := vals[fl.name]; !ok {
				return nil, nil
			}
		}
	}
	return vals, order
}

// enumOrdinals returns an enum's constants by ordinal (their declaration order).
func enumOrdinals(ec *class) (map[string]int64, []string) {
	vals := map[string]int64{}
	var order []string
	for _, f := range ec.fields {
		if f.access&0x4000 != 0 {
			vals[f.name] = int64(len(order))
			order = append(order, f.name)
		}
	}
	return vals, order
}
