package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

/* ---- what models are built from ---- */

type (
	modelBox struct {
		at, size vec3
		u, v     float64
		grow     vec3
		mirror   bool
	}
	modelPose struct{ at, turn, scale vec3 }
	modelPart struct {
		name string
		pose modelPose
		box  []modelBox
		kids []*modelPart
	}
	modelLayer struct {
		root  *modelPart
		w, h  int
		scale float64
	}
	cubeList struct {
		u, v   float64
		mirror bool
		box    []modelBox
	}
	javaOther struct{ class string } // anything that does not matter
	javaArray struct{ v []any }
	layerName string
	scaling   float64
)

func (p *modelPart) child(name string) *modelPart {
	for _, k := range p.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (p *modelPart) put(k *modelPart) {
	if i := slices.IndexFunc(p.kids, func(x *modelPart) bool { return x.name == k.name }); i >= 0 {
		k.kids = append(k.kids, p.kids[i].kids...) // the game keeps what was hanging on the replaced part
		p.kids[i] = k
		return
	}
	p.kids = append(p.kids, k)
}

const geom = "net/minecraft/client/model/geom/"

/* ---- the machine ---- */

type javaRun struct {
	find   func(class string) *javaClass
	names  *javaNames
	steps  int
	depth  int
	layers map[string]*modelLayer // models that the game puts into its list
}

var (
	errSteps = errors.New("too long")
	errCode  = errors.New("an unknown instruction")
)

func javaNumber(v any) float64 {
	switch x := v.(type) {
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

func whole(v any) int32 {
	switch x := v.(type) {
	case int32:
		return x
	case int64:
		return int32(x)
	case float64:
		return int32(x)
	}
	return 0
}

// emptyValue is what a method that is not followed answers.
func emptyValue(t string) any {
	switch t[0] {
	case 'I', 'Z', 'B', 'S', 'C':
		return int32(0)
	case 'F', 'D':
		return 0.0
	case 'J':
		return int64(0)
	case 'L':
		return &javaOther{t[1 : len(t)-1]}
	}
	return &javaOther{t}
}

func wideValue(v any, t string) bool { return t == "J" || t == "D" }

func (c *javaClass) method(name, desc string) *javaMethod {
	for _, m := range c.methods {
		if m.name == name && m.desc == desc {
			return m
		}
	}
	return nil
}

// method finds what a reference means. A mod speaks of the game by real names, the game itself may have hidden ones,
// and mods for old versions of Forge have numbers instead of names.
func (x *javaRun) method(c *javaClass, r javaRef) *javaMethod {
	if m := c.method(r.name, r.desc); m != nil {
		return m
	}
	var same []*javaMethod
	desc := x.names.desc(r.desc)
	for _, m := range c.methods {
		if m.static && x.names.desc(m.desc) == desc {
			if x.names.member(c.name, m.name, m.desc, false) == r.name {
				return m
			}
			same = append(same, m)
		}
	}
	if strings.HasPrefix(r.name, "m_") && len(same) == 1 {
		return same[0]
	}
	return nil
}

func (x *javaRun) begin(c *javaClass) {
	if c.begun {
		return
	}
	c.begun = true
	if m := c.method("<clinit>", "()V"); m != nil && m.code != nil {
		x.call(c, m, nil)
	}
}

type frame struct {
	stack []any
	local []any
}

func (f *frame) push(v any) { f.stack = append(f.stack, v) }
func (f *frame) pop() any {
	if len(f.stack) == 0 {
		return nil
	}
	v := f.stack[len(f.stack)-1]
	f.stack = f.stack[:len(f.stack)-1]
	return v
}
func (f *frame) put(i int, v any) {
	for len(f.local) <= i {
		f.local = append(f.local, nil)
	}
	f.local[i] = v
}
func (f *frame) get(i int) any {
	if i < len(f.local) {
		return f.local[i]
	}
	return nil
}

func (x *javaRun) call(c *javaClass, m *javaMethod, args []any) (result any, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("%s.%s: %v", c.name, m.name, e)
		}
	}()
	if x.depth > 24 {
		return nil, errSteps
	}
	x.depth++
	defer func() { x.depth-- }()
	f := &frame{}
	types, _ := splitDesc(m.desc)
	i := 0
	if !m.static {
		types = append([]string{"L;"}, types...)
	}
	for k, t := range types {
		if k < len(args) {
			f.put(i, args[k])
		}
		i++
		if t == "J" || t == "D" {
			i++
		}
	}
	code := m.code
	s2 := func(at int) int { return int(int16(uint16(code[at])<<8 | uint16(code[at+1]))) }
	u2 := func(at int) int { return int(code[at])<<8 | int(code[at+1]) }
	for at := 0; at < len(code); {
		if x.steps--; x.steps < 0 {
			return nil, errSteps
		}
		op := code[at]
		next := at + 1
		jump := func(yes bool) {
			next = at + 3
			if yes {
				next = at + s2(at+1)
			}
		}
		switch {
		case op == 0:
		case op == 1:
			f.push(nil)
		case op >= 2 && op <= 8:
			f.push(int32(op) - 3)
		case op == 9 || op == 10:
			f.push(int64(op - 9))
		case op >= 11 && op <= 13:
			f.push(float64(op - 11))
		case op == 14 || op == 15:
			f.push(float64(op - 14))
		case op == 16:
			f.push(int32(int8(code[at+1])))
			next = at + 2
		case op == 17:
			f.push(int32(s2(at + 1)))
			next = at + 3
		case op == 18 || op == 19 || op == 20:
			n := int(code[at+1])
			next = at + 2
			if op != 18 {
				n, next = u2(at+1), at+3
			}
			switch v := c.pool[n].(type) {
			case poolIndex:
				if v.kind == 8 {
					f.push(c.utf(int(v.a)))
				} else {
					f.push(&javaOther{c.utf(int(v.a))})
				}
			case int32, float64, int64:
				f.push(v)
			default:
				f.push(&javaOther{})
			}
		case op >= 21 && op <= 25:
			f.push(f.get(int(code[at+1])))
			next = at + 2
		case op >= 26 && op <= 45:
			f.push(f.get(int(op-26) & 3))
		case op >= 46 && op <= 53:
			n, a := whole(f.pop()), f.pop()
			if l, ok := a.(*javaArray); ok && n >= 0 && int(n) < len(l.v) {
				f.push(l.v[n])
			} else {
				f.push(map[bool]any{true: &javaOther{}, false: int32(0)}[op == 50])
			}
		case op >= 54 && op <= 58:
			f.put(int(code[at+1]), f.pop())
			next = at + 2
		case op >= 59 && op <= 78:
			f.put(int(op-59)&3, f.pop())
		case op >= 79 && op <= 86:
			v, n, a := f.pop(), whole(f.pop()), f.pop()
			if l, ok := a.(*javaArray); ok && n >= 0 && int(n) < len(l.v) {
				l.v[n] = v
			}
		case op == 87:
			f.pop()
		case op == 88:
			if _, wide := isWide(f.pop()); !wide {
				f.pop()
			}
		case op == 89:
			v := f.pop()
			f.push(v)
			f.push(v)
		case op == 90:
			a, b := f.pop(), f.pop()
			f.stack = append(f.stack, a, b, a)
		case op == 91:
			a, b := f.pop(), f.pop()
			if _, wide := isWide(b); wide {
				f.stack = append(f.stack, a, b, a)
			} else {
				d := f.pop()
				f.stack = append(f.stack, a, d, b, a)
			}
		case op == 92:
			a := f.pop()
			if _, wide := isWide(a); wide {
				f.stack = append(f.stack, a, a)
			} else {
				b := f.pop()
				f.stack = append(f.stack, b, a, b, a)
			}
		case op == 95:
			a, b := f.pop(), f.pop()
			f.stack = append(f.stack, a, b)
		case op >= 96 && op <= 115:
			b, a := f.pop(), f.pop()
			f.push(reckon(int(op-96)/4, int(op-96)%4, a, b))
		case op >= 116 && op <= 119:
			switch v := f.pop().(type) {
			case int32:
				f.push(-v)
			case int64:
				f.push(-v)
			default:
				f.push(-javaNumber(v))
			}
		case op >= 120 && op <= 131:
			b, a := f.pop(), f.pop()
			n, k := whole(a), whole(b)
			f.push([]int32{n << (k & 31), n << (k & 31), n >> (k & 31), n >> (k & 31), int32(uint32(n) >> (k & 31)), 0, n & k, n & k, n | k, n | k, n ^ k, n ^ k}[op-120])
		case op == 132:
			f.put(int(code[at+1]), whole(f.get(int(code[at+1])))+int32(int8(code[at+2])))
			next = at + 3
		case op >= 133 && op <= 147:
			v := f.pop()
			switch op {
			case 133, 140, 143:
				f.push(int64(javaNumber(v)))
			case 134, 135, 137, 138, 141, 144:
				f.push(javaNumber(v))
			case 145:
				f.push(int32(int8(whole(v))))
			default:
				f.push(whole(v))
			}
		case op == 148 || op >= 149 && op <= 152:
			b, a := javaNumber(f.pop()), javaNumber(f.pop())
			f.push(int32(b2f(a > b) - b2f(a < b)))
		case op >= 153 && op <= 158:
			v := whole(f.pop())
			jump([]bool{v == 0, v != 0, v < 0, v >= 0, v > 0, v <= 0}[op-153])
		case op >= 159 && op <= 164:
			b, a := whole(f.pop()), whole(f.pop())
			jump([]bool{a == b, a != b, a < b, a >= b, a > b, a <= b}[op-159])
		case op == 165 || op == 166:
			b, a := f.pop(), f.pop()
			jump((a == b) == (op == 165))
		case op == 167:
			jump(true)
		case op == 170 || op == 171:
			v := whole(f.pop())
			k := at + 4 - at%4
			four := func(i int) int { return int(int32(uint32(u2(i))<<16 | uint32(u2(i+2)))) }
			next = at + four(k)
			if op == 170 {
				if lo, hi := four(k+4), four(k+8); int(v) >= lo && int(v) <= hi {
					next = at + four(k+12+4*(int(v)-lo))
				}
			} else {
				for i := range four(k + 4) {
					if four(k+8+8*i) == int(v) {
						next = at + four(k+12+8*i)
					}
				}
			}
		case op >= 172 && op <= 176:
			return f.pop(), nil
		case op == 177:
			return nil, nil
		case op >= 178 && op <= 181:
			r := c.ref(u2(at + 1))
			next = at + 3
			switch op {
			case 178:
				f.push(x.staticField(r))
			case 179:
				if r.class == c.name {
					c.static[r.name] = f.pop()
				} else {
					f.pop()
				}
			case 180:
				f.pop()
				f.push(emptyValue(r.desc))
			case 181:
				f.pop()
				f.pop()
			}
		case op >= 182 && op <= 186:
			next = at + 3
			if op >= 185 {
				next = at + 5
			}
			r := c.ref(u2(at + 1))
			types, ret := splitDesc(r.desc)
			args := make([]any, len(types))
			for i := len(types) - 1; i >= 0; i-- {
				args[i] = f.pop()
			}
			var v any
			if op == 186 {
				v = x.dynamic(c, u2(at+1), r, args)
			} else {
				var self any
				if op != 184 {
					self = f.pop()
				}
				if v, err = x.invoke(r, op, self, args, types, ret); err != nil {
					return nil, err
				}
				if op == 183 && r.name == "<init>" { // a new thing: its reference is on the stack twice
					for i := range f.stack {
						if f.stack[i] == self {
							f.stack[i] = v
						}
					}
					break
				}
			}
			if ret != "V" {
				f.push(v)
			}
		case op == 187:
			f.push(&javaOther{x.names.class(c.className(u2(at + 1)))})
			next = at + 3
		case op == 188 || op == 189:
			n := min(max(0, whole(f.pop())), 4096)
			l := &javaArray{make([]any, n)}
			next = at + 2
			if op == 188 {
				for i := range l.v {
					l.v[i] = map[bool]any{true: 0.0, false: int32(0)}[code[at+1] == 6 || code[at+1] == 7]
				}
			} else {
				next = at + 3
			}
			f.push(l)
		case op == 190:
			l, _ := f.pop().(*javaArray)
			if l == nil {
				l = &javaArray{}
			}
			f.push(int32(len(l.v)))
		case op == 191:
			return nil, errCode
		case op == 192:
			next = at + 3
		case op == 193:
			f.pop()
			f.push(int32(0))
			next = at + 3
		case op == 194 || op == 195:
			f.pop()
		case op == 196:
			n := u2(at + 2)
			next = at + 4
			switch k := code[at+1]; {
			case k == 132:
				f.put(n, whole(f.get(n))+int32(s2(at+4)))
				next = at + 6
			case k >= 54:
				f.put(n, f.pop())
			default:
				f.push(f.get(n))
			}
		case op == 198 || op == 199:
			v := f.pop()
			jump((v == nil) == (op == 198))
		case op == 200:
			next = at + int(int32(uint32(u2(at+1))<<16|uint32(u2(at+3))))
		default:
			return nil, errCode
		}
		at = next
	}
	return nil, errCode
}

// isWide tells whether a value takes two places. Floats and doubles look the same here, only longs are certain.
func isWide(v any) (any, bool) { _, ok := v.(int64); return v, ok }

func reckon(what, kind int, a, b any) any {
	if kind == 0 {
		x, y := whole(a), whole(b)
		switch what {
		case 0:
			return x + y
		case 1:
			return x - y
		case 2:
			return x * y
		}
		if y == 0 {
			return int32(0)
		}
		if what == 3 {
			return x / y
		}
		return x % y
	}
	x, y := javaNumber(a), javaNumber(b)
	v := 0.0
	switch what {
	case 0:
		v = x + y
	case 1:
		v = x - y
	case 2:
		v = x * y
	case 3:
		if y != 0 {
			v = x / y
		}
	case 4:
		if y != 0 {
			v = math.Mod(x, y)
		}
	}
	if kind == 1 {
		return int64(v)
	}
	return v
}

func (x *javaRun) staticField(r javaRef) any {
	class, name := x.names.class(r.class), x.names.member(r.class, r.name, r.desc, true)
	t := x.names.desc(r.desc)
	switch t {
	case "L" + geom + "builders/CubeDeformation;":
		if class == geom+"builders/CubeDeformation" {
			return vec3{}
		}
	case "L" + geom + "PartPose;":
		if class == geom+"PartPose" {
			return modelPose{scale: vec3{1, 1, 1}}
		}
	case "L" + geom + "ModelLayerLocation;":
		return layerName(strings.ToLower(name))
	}
	if c := x.find(r.class); c != nil {
		x.begin(c)
		if v, ok := c.static[r.name]; ok {
			return v
		}
	}
	return emptyValue(r.desc)
}

// dynamic does the joining of texts, everything else is not followed.
func (x *javaRun) dynamic(c *javaClass, n int, r javaRef, args []any) any {
	p, _ := c.pool[n].(poolIndex)
	if r.name == "makeConcatWithConstants" && int(p.a) < len(c.bsm) && len(c.bsm[p.a].args) > 0 {
		q, _ := c.pool[c.bsm[p.a].args[0]].(poolIndex)
		var b strings.Builder
		i, k := 0, 1
		for _, ch := range c.utf(int(q.a)) {
			switch ch {
			case 1:
				if i < len(args) {
					if o, ok := args[i].(*javaOther); ok {
						b.WriteString(o.class)
					} else {
						fmt.Fprint(&b, args[i])
					}
				}
				i++
			case 2:
				if k < len(c.bsm[p.a].args) {
					fmt.Fprint(&b, c.pool[c.bsm[p.a].args[k]])
				}
				k++
			default:
				b.WriteRune(ch)
			}
		}
		return b.String()
	}
	_, ret := splitDesc(r.desc)
	return emptyValue(ret)
}

func vectorOf(args []any) vec3 {
	if len(args) == 1 {
		return vec3{javaNumber(args[0]), javaNumber(args[0]), javaNumber(args[0])}
	}
	return vec3{javaNumber(args[0]), javaNumber(args[1]), javaNumber(args[2])}
}

func (x *javaRun) invoke(r javaRef, op byte, self any, args []any, types []string, ret string) (any, error) {
	class, name, desc := x.names.class(r.class), x.names.member(r.class, r.name, r.desc, false), x.names.desc(r.desc)
	plain := strings.Trim(desc[1:strings.Index(desc, ")")], "F") == "" // only numbers with a point
	if r.name == "<init>" {
		switch class {
		case geom + "builders/CubeDeformation":
			return vectorOf(args), nil
		case geom + "builders/MeshDefinition":
			return &modelPart{pose: modelPose{scale: vec3{1, 1, 1}}}, nil
		}
		return &javaOther{class}, nil
	}
	switch class {
	case "java/lang/Math", "net/minecraft/util/Mth":
		return mathOf(name, args, ret), nil
	case "java/lang/String", "java/lang/Integer":
		if name == "valueOf" && len(args) == 1 {
			if class == "java/lang/String" {
				return fmt.Sprint(args[0]), nil
			}
			return args[0], nil
		}
	case geom + "builders/CubeListBuilder":
		if op == 184 {
			return &cubeList{}, nil
		}
		l, ok := self.(*cubeList)
		if !ok {
			return emptyValue(ret), nil
		}
		switch {
		case !strings.HasSuffix(desc, "CubeListBuilder;"):
			return emptyValue(ret), nil
		case strings.HasPrefix(desc, "(II)"):
			l.u, l.v = javaNumber(args[0]), javaNumber(args[1])
		case strings.HasPrefix(desc, "()"):
			l.mirror = true
		case strings.HasPrefix(desc, "(Z)"):
			l.mirror = whole(args[0]) != 0
		default:
			b := modelBox{u: l.u, v: l.v, mirror: l.mirror}
			n := []float64{}
			for i, a := range args {
				switch v := a.(type) {
				case vec3:
					b.grow = v
				case int32, float64, int64:
					if types[i] == "Z" {
						b.mirror = whole(v) != 0
					} else {
						n = append(n, javaNumber(v))
					}
				}
			}
			if len(n) < 6 {
				return l, nil
			}
			b.at, b.size = vec3(n[:3]), vec3(n[3:6])
			if len(n) >= 8 && strings.HasPrefix(desc, "(Ljava/lang/String;") { // the place in the picture is written with the box
				b.u, b.v = n[len(n)-2], n[len(n)-1]
			}
			l.box = append(l.box, b)
		}
		return l, nil
	case geom + "builders/CubeDeformation":
		if v, ok := self.(vec3); ok && len(args) > 0 {
			g := vectorOf(args)
			return vec3{v[0] + g[0], v[1] + g[1], v[2] + g[2]}, nil
		}
	case geom + "PartPose":
		p := modelPose{scale: vec3{1, 1, 1}}
		if v, ok := self.(modelPose); ok {
			switch {
			case name == "translated":
				g := vectorOf(args)
				for i := range 3 {
					v.at[i] += g[i]
				}
			case name == "withScale" || name == "scaled":
				v.scale = vectorOf(args)
			}
			return v, nil
		}
		if op == 184 && plain && len(args) == 6 {
			p.at, p.turn = vectorOf(args[:3]), vectorOf(args[3:])
		} else if op == 184 && plain && len(args) == 3 {
			if name == "rotation" || name == "m_171430_" {
				p.turn = vectorOf(args)
			} else {
				p.at = vectorOf(args)
			}
		}
		return p, nil
	case geom + "builders/MeshDefinition":
		if _, ok := self.(*modelPart); ok {
			return self, nil
		}
	case geom + "builders/PartDefinition":
		p, ok := self.(*modelPart)
		if !ok {
			return emptyValue(ret), nil
		}
		child, _ := first(args).(string)
		switch {
		case strings.HasPrefix(desc, "(Ljava/lang/String;L"+geom+"builders/CubeListBuilder;"):
			k := &modelPart{name: child, pose: modelPose{scale: vec3{1, 1, 1}}}
			if l, ok := args[1].(*cubeList); ok {
				k.box = slices.Clone(l.box)
			}
			if v, ok := args[2].(modelPose); ok {
				k.pose = v
			}
			p.put(k)
			return k, nil
		case strings.HasPrefix(desc, "(Ljava/lang/String;L"+geom+"builders/PartDefinition;"):
			if k, ok := args[1].(*modelPart); ok {
				k.name = child
				p.put(k)
				return k, nil
			}
		case strings.HasPrefix(desc, "(Ljava/lang/String;)"):
			if k := p.child(child); k != nil {
				if name == "clearChild" {
					k.box = nil
				} else if name == "clearRecursively" {
					k.box, k.kids = nil, nil
				}
				return k, nil
			}
			k := &modelPart{name: child, pose: modelPose{scale: vec3{1, 1, 1}}}
			p.kids = append(p.kids, k)
			return k, nil
		}
		return p, nil
	case geom + "builders/LayerDefinition":
		if op == 184 && len(args) >= 3 {
			if p, ok := args[0].(*modelPart); ok {
				return &modelLayer{p, int(whole(args[1])), int(whole(args[2])), 1}, nil
			}
		}
		if l, ok := self.(*modelLayer); ok {
			if k, ok := first(args).(scaling); ok {
				n := *l
				n.scale *= float64(k)
				return &n, nil
			}
			return l, nil
		}
	case geom + "builders/MeshTransformer":
		if op == 184 && len(args) == 1 {
			return scaling(javaNumber(args[0])), nil
		}
	}
	if x.layers != nil && len(args) == 2 {
		if n, ok := args[0].(layerName); ok {
			if l, ok := args[1].(*modelLayer); ok {
				x.layers[string(n)] = l
			}
		}
	}
	if op == 184 {
		for c := x.find(r.class); c != nil; c = x.find(c.super) {
			if m := x.method(c, r); m != nil && m.code != nil {
				x.begin(c)
				v, err := x.call(c, m, args)
				if errors.Is(err, errSteps) && x.steps < 0 {
					return nil, err
				}
				if err == nil {
					return v, nil
				}
				break
			}
		}
	}
	if ret == "V" {
		return nil, nil
	}
	return emptyValue(ret), nil
}

func first(l []any) any {
	if len(l) == 0 {
		return nil
	}
	return l[0]
}

func mathOf(name string, args []any, ret string) any {
	a, b := javaNumber(first(args)), 0.0
	if len(args) > 1 {
		b = javaNumber(args[1])
	}
	v := 0.0
	switch name {
	case "toRadians":
		v = a * math.Pi / 180
	case "toDegrees":
		v = a * 180 / math.Pi
	case "sin":
		v = math.Sin(a)
	case "cos":
		v = math.Cos(a)
	case "sqrt":
		v = math.Sqrt(max(0, a))
	case "abs":
		v = math.Abs(a)
	case "floor":
		v = math.Floor(a)
	case "ceil":
		v = math.Ceil(a)
	case "round":
		v = math.Floor(a + 0.5)
	case "max":
		v = max(a, b)
	case "min":
		v = min(a, b)
	case "pow":
		v = math.Pow(a, b)
	case "atan2":
		v = math.Atan2(a, b)
	}
	switch ret {
	case "I":
		return int32(v)
	case "J":
		return int64(v)
	}
	return v
}
