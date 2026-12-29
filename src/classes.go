package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"strings"
)

// Models of creatures are not in files with data, the program of the game and programs of mods build them. This is
// a small reader of compiled Java with just enough of a machine to follow such a building: it calls static methods
// that return a model and does itself what classes of models would do. Nothing else of the program ever runs.

type javaMethod struct {
	name, desc string
	static     bool
	code       []byte
}

type javaClass struct {
	name    string
	super   string
	pool    []any // int32, float64 and strings directly, others as javaRef or uint16 pairs
	methods []*javaMethod
	bsm     []bootstrap
	begun   bool // its static part was called
	static  map[string]any
}

type bootstrap struct {
	ref  uint16
	args []uint16
}

type (
	poolUTF    string
	poolIndex  struct{ kind, a, b uint16 } // class, string, name with type, references
	javaRef    struct{ class, name, desc string }
	poolHandle struct {
		kind byte
		ref  uint16
	}
)

var errClass = errors.New("not a readable class")

type byteReader struct {
	b  []byte
	at int
}

func (r *byteReader) u1() int {
	r.at++
	return int(r.b[r.at-1])
}
func (r *byteReader) u2() int {
	r.at += 2
	return int(binary.BigEndian.Uint16(r.b[r.at-2:]))
}
func (r *byteReader) u4() int {
	r.at += 4
	return int(int32(binary.BigEndian.Uint32(r.b[r.at-4:])))
}
func (r *byteReader) take(n int) []byte {
	r.at += n
	return r.b[r.at-n : r.at]
}

func readClass(b []byte) (c *javaClass, err error) {
	defer func() { // a damaged file ends the reading only
		if recover() != nil {
			c, err = nil, errClass
		}
	}()
	r := &byteReader{b: b}
	if uint32(r.u4()) != 0xcafebabe {
		return nil, errClass
	}
	r.u4()
	n := r.u2()
	c = &javaClass{pool: make([]any, n), static: map[string]any{}}
	for i := 1; i < n; i++ {
		switch k := r.u1(); k {
		case 1:
			c.pool[i] = poolUTF(r.take(r.u2()))
		case 3:
			c.pool[i] = int32(r.u4())
		case 4:
			c.pool[i] = float64(math.Float32frombits(uint32(r.u4())))
		case 5:
			c.pool[i] = int64(binary.BigEndian.Uint64(r.take(8)))
			i++
		case 6:
			c.pool[i] = math.Float64frombits(binary.BigEndian.Uint64(r.take(8)))
			i++
		case 7, 8, 16, 19, 20:
			c.pool[i] = poolIndex{uint16(k), uint16(r.u2()), 0}
		case 9, 10, 11, 12, 17, 18:
			c.pool[i] = poolIndex{uint16(k), uint16(r.u2()), uint16(r.u2())}
		case 15:
			c.pool[i] = poolHandle{byte(r.u1()), uint16(r.u2())}
		default:
			return nil, errClass
		}
	}
	r.u2()
	c.name = c.className(r.u2())
	c.super = c.className(r.u2())
	r.take(r.u2() * 2)
	attributes := func(f func(name string, b []byte)) {
		for range r.u2() {
			name := c.utf(r.u2())
			f(name, r.take(r.u4()))
		}
	}
	for range r.u2() { // fields
		r.take(6)
		attributes(func(string, []byte) {})
	}
	for range r.u2() {
		m := &javaMethod{static: r.u2()&8 != 0, name: c.utf(r.u2()), desc: c.utf(r.u2())}
		attributes(func(name string, b []byte) {
			if name == "Code" {
				x := &byteReader{b: b, at: 4}
				m.code = x.take(x.u4())
			}
		})
		c.methods = append(c.methods, m)
	}
	attributes(func(name string, b []byte) {
		if name != "BootstrapMethods" {
			return
		}
		x := &byteReader{b: b}
		for range x.u2() {
			q := bootstrap{ref: uint16(x.u2())}
			for range x.u2() {
				q.args = append(q.args, uint16(x.u2()))
			}
			c.bsm = append(c.bsm, q)
		}
	})
	return c, nil
}

func (c *javaClass) utf(i int) string { s, _ := c.pool[i].(poolUTF); return string(s) }
func (c *javaClass) className(i int) string {
	p, _ := c.pool[i].(poolIndex)
	return c.utf(int(p.a))
}
func (c *javaClass) ref(i int) javaRef {
	p, _ := c.pool[i].(poolIndex)
	t, _ := c.pool[p.b].(poolIndex)
	x := javaRef{name: c.utf(int(t.a)), desc: c.utf(int(t.b))}
	if p.kind != 18 && p.kind != 17 {
		x.class = c.className(int(p.a))
	}
	return x
}

/* ---- names ---- */

// javaNames translates names of older versions of the game, Mojang publishes a list for each of them.
type javaNames struct {
	real    map[string]string // class -> its real name
	hidden  map[string]string
	members map[string]string // class.name+description -> real name
}

func slashed(s string) string { return strings.ReplaceAll(s, ".", "/") }

// readNames keeps only classes with models, the whole list is large.
func readNames(file string) *javaNames {
	n := &javaNames{real: map[string]string{}, hidden: map[string]string{}, members: map[string]string{}}
	type line struct{ class, text string }
	kept, now := []line{}, ""
	f, err := os.Open(file)
	if err != nil {
		return n
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		t := sc.Text()
		if strings.HasPrefix(t, "#") {
			continue
		}
		if !strings.HasPrefix(t, " ") {
			a, b, ok := strings.Cut(strings.TrimSuffix(t, ":"), " -> ")
			if !ok {
				continue
			}
			a, b = slashed(a), slashed(b)
			n.real[b], n.hidden[a] = a, b
			now = ""
			if strings.HasPrefix(a, "net/minecraft/client/model/") {
				now = b
			}
		} else if now != "" {
			kept = append(kept, line{now, strings.TrimSpace(t)})
		}
	}
	kind := func(t string) string {
		dims := 0
		for strings.HasSuffix(t, "[]") {
			t, dims = t[:len(t)-2], dims+1
		}
		p := map[string]string{"void": "V", "int": "I", "float": "F", "boolean": "Z", "double": "D", "long": "J", "byte": "B", "char": "C", "short": "S"}[t]
		if p == "" {
			t = slashed(t)
			if h := n.hidden[t]; h != "" {
				t = h
			}
			p = "L" + t + ";"
		}
		return strings.Repeat("[", dims) + p
	}
	for _, l := range kept {
		left, short, ok := strings.Cut(l.text, " -> ")
		if !ok {
			continue
		}
		if i := strings.LastIndex(left, ":"); i >= 0 {
			left = left[i+1:]
		}
		ret, rest, _ := strings.Cut(left, " ")
		name, args, method := strings.Cut(rest, "(")
		if !method {
			n.members[l.class+"."+short+" "+kind(ret)] = name
			continue
		}
		d := "("
		if args = strings.TrimSuffix(args, ")"); args != "" {
			for _, a := range strings.Split(args, ",") {
				d += kind(a)
			}
		}
		n.members[l.class+"."+short+d+")"+kind(ret)] = name
	}
	return n
}

func (n *javaNames) class(s string) string {
	if n != nil {
		if r := n.real[s]; r != "" {
			return r
		}
	}
	return s
}
func (n *javaNames) member(class, name, desc string, field bool) string {
	if n != nil {
		if field {
			desc = " " + desc
		}
		if r := n.members[class+"."+name+desc]; r != "" {
			return r
		}
	}
	return name
}
func (n *javaNames) desc(s string) string {
	if n == nil || len(n.real) == 0 || !strings.Contains(s, "L") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteByte(s[i])
		if s[i] == 'L' {
			k := strings.IndexByte(s[i:], ';')
			if k < 0 {
				break
			}
			b.WriteString(n.class(s[i+1 : i+k]))
			b.WriteByte(';')
			i += k
		}
	}
	return b.String()
}

// arguments splits a description of a method into types of its arguments and the type of its answer.
func splitDesc(d string) (args []string, ret string) {
	i := 1
	for i < len(d) && d[i] != ')' {
		k := i
		for d[i] == '[' {
			i++
		}
		if d[i] == 'L' {
			i += strings.IndexByte(d[i:], ';')
		}
		i++
		args = append(args, d[k:i])
	}
	return args, d[i+1:]
}
