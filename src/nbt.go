package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Data of Minecraft: the binary form in files (NBT), the text form in answers of the game (SNBT) and
// region files with chunks.

type compound = map[string]any

var errNBT = errors.New("damaged NBT data")

type nbtReader struct {
	b    []byte
	skip func(name string) bool // names whose values are not needed
	deep int
}

func (r *nbtReader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		panic(errNBT)
	}
	p := r.b[:n]
	r.b = r.b[n:]
	return p
}

func (r *nbtReader) text() string { return string(r.take(int(binary.BigEndian.Uint16(r.take(2))))) }
func (r *nbtReader) length() int  { return int(int32(binary.BigEndian.Uint32(r.take(4)))) }

func (r *nbtReader) value(kind byte, keep bool) any {
	if r.deep++; r.deep > 512 {
		panic(errNBT)
	}
	defer func() { r.deep-- }()
	switch kind {
	case 1:
		return int8(r.take(1)[0])
	case 2:
		return int16(binary.BigEndian.Uint16(r.take(2)))
	case 3:
		return int32(binary.BigEndian.Uint32(r.take(4)))
	case 4:
		return int64(binary.BigEndian.Uint64(r.take(8)))
	case 5:
		return math.Float32frombits(binary.BigEndian.Uint32(r.take(4)))
	case 6:
		return math.Float64frombits(binary.BigEndian.Uint64(r.take(8)))
	case 7:
		p := r.take(r.length())
		if !keep {
			return nil
		}
		return p
	case 8:
		return r.text()
	case 9:
		k, n := r.take(1)[0], r.length()
		if n > 0 && k == 0 {
			panic(errNBT)
		}
		var out []any
		for range max(0, n) {
			if v := r.value(k, keep); keep {
				out = append(out, v)
			}
		}
		return out
	case 10:
		var out compound
		if keep {
			out = compound{}
		}
		for {
			k := r.take(1)[0]
			if k == 0 {
				return out
			}
			name := r.text()
			want := keep && (r.skip == nil || !r.skip(name))
			if v := r.value(k, want); want {
				out[name] = v
			}
		}
	case 11:
		n := r.length()
		p := r.take(n * 4)
		if !keep {
			return nil
		}
		out := make([]int32, n)
		for i := range out {
			out[i] = int32(binary.BigEndian.Uint32(p[i*4:]))
		}
		return out
	case 12:
		n := r.length()
		p := r.take(n * 8)
		if !keep {
			return nil
		}
		out := make([]uint64, n)
		for i := range out {
			out[i] = binary.BigEndian.Uint64(p[i*8:])
		}
		return out
	}
	panic(errNBT)
}

func parseNBT(b []byte, skip func(string) bool) (out compound, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, errNBT
		}
	}()
	r := &nbtReader{b: b, skip: skip}
	if r.take(1)[0] != 10 {
		return nil, errNBT
	}
	r.text()
	return r.value(10, true).(compound), nil
}

func readNBTFile(p string) (compound, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, errNBT
	}
	b, err := io.ReadAll(io.LimitReader(z, 256<<20))
	if err != nil {
		return nil, errNBT
	}
	return parseNBT(b, nil)
}

// dig follows names in nested compounds.
func dig(v any, path ...string) any {
	for _, k := range path {
		m, ok := v.(compound)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func asInt(v any) int64 {
	switch n := v.(type) {
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case float32:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

func asFloat(v any) float64 {
	switch n := v.(type) {
	case float32:
		return float64(n)
	case float64:
		return n
	}
	return float64(asInt(v))
}

func asText(v any) string { s, _ := v.(string); return s }

/* ---- the text form ---- */

type snbtReader struct {
	s     string
	deep  int
	loose bool // mods write files without commas between lines, and with notes
}

// parseSNBT reads a value from an answer of the game and returns what is left behind it.
func parseSNBT(s string) (v any, rest string, err error) {
	defer func() {
		if r := recover(); r != nil {
			v, rest, err = nil, "", errNBT
		}
	}()
	r := &snbtReader{s: s}
	v = r.value()
	return v, r.s, nil
}

// parseLooseSNBT reads a file as mods of FTB write it.
func parseLooseSNBT(s string) (v any, rest string, err error) {
	defer func() {
		if r := recover(); r != nil {
			v, rest, err = nil, "", errNBT
		}
	}()
	r := &snbtReader{s: strings.TrimPrefix(s, "\ufeff"), loose: true}
	v = r.value()
	return v, r.s, nil
}

func (r *snbtReader) space() {
	r.s = strings.TrimLeft(r.s, " \t\r\n")
	for r.loose && (strings.HasPrefix(r.s, "#") || strings.HasPrefix(r.s, "//")) {
		_, r.s, _ = strings.Cut(r.s, "\n")
		r.s = strings.TrimLeft(r.s, " \t\r\n")
	}
}
func (r *snbtReader) eat(c byte) bool {
	r.space()
	if r.s != "" && r.s[0] == c {
		r.s = r.s[1:]
		return true
	}
	return false
}

func (r *snbtReader) word() string {
	r.space()
	if r.s == "" {
		panic(errNBT)
	}
	if q := r.s[0]; q == '"' || q == '\'' {
		var b strings.Builder
		for i := 1; i < len(r.s); i++ {
			switch c := r.s[i]; {
			case c == '\\' && i+1 < len(r.s):
				i++
				if r.s[i] == 'n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(r.s[i])
				}
			case c == q:
				r.s = r.s[i+1:]
				return b.String()
			default:
				b.WriteByte(c)
			}
		}
		panic(errNBT)
	}
	i := strings.IndexAny(r.s, ",:{}[]; \t\r\n\"")
	if i < 0 {
		i = len(r.s)
	}
	if i == 0 {
		panic(errNBT)
	}
	w := r.s[:i]
	r.s = r.s[i:]
	return w
}

var snbtNumber = regexp.MustCompile(`^[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?[bBsSlLfFdD]?$`)

func (r *snbtReader) value() any {
	if r.deep++; r.deep > 512 {
		panic(errNBT)
	}
	defer func() { r.deep-- }()
	switch {
	case r.eat('{'):
		out := compound{}
		for !r.eat('}') {
			k := r.word()
			if !r.eat(':') {
				panic(errNBT)
			}
			out[k] = r.value()
			if !r.eat(',') && !r.loose {
				if !r.eat('}') {
					panic(errNBT)
				}
				break
			}
		}
		return out
	case r.eat('['):
		r.space()
		if len(r.s) > 1 && r.s[1] == ';' && strings.ContainsRune("BIL", rune(r.s[0])) {
			r.s = r.s[2:]
		}
		out := []any{}
		for !r.eat(']') {
			out = append(out, r.value())
			if !r.eat(',') && !r.loose {
				if !r.eat(']') {
					panic(errNBT)
				}
				break
			}
		}
		return out
	}
	r.space()
	quoted := r.s != "" && (r.s[0] == '"' || r.s[0] == '\'')
	w := r.word()
	if quoted {
		return w
	}
	switch w {
	case "true":
		return int8(1)
	case "false":
		return int8(0)
	}
	if !snbtNumber.MatchString(w) {
		return w
	}
	last := w[len(w)-1] | 0x20
	num := strings.TrimRight(w, "bBsSlLfFdD")
	if last == 'f' || last == 'd' || strings.ContainsAny(num, ".eE") {
		f, _ := strconv.ParseFloat(num, 64)
		return f
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil {
		return w
	}
	if r.loose {
		return n
	}
	switch last {
	case 'b':
		return int8(n)
	case 's':
		return int16(n)
	case 'l':
		return n
	}
	return int32(n)
}

// writeSNBT turns a value back into the text for a command.
func writeSNBT(v any) string {
	switch x := v.(type) {
	case nil:
		return "{}"
	case int8:
		return strconv.Itoa(int(x)) + "b"
	case int16:
		return strconv.Itoa(int(x)) + "s"
	case int32:
		return strconv.Itoa(int(x))
	case int64:
		return strconv.FormatInt(x, 10) + "L"
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32) + "f"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64) + "d"
	case string:
		return snbtQuote(x)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = writeSNBT(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case []int32:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = strconv.Itoa(int(e))
		}
		return "[I;" + strings.Join(parts, ",") + "]"
	case compound:
		parts := []string{}
		for k, e := range x {
			parts = append(parts, snbtQuote(k)+":"+writeSNBT(e))
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	return "{}"
}

func snbtQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}

// plainComponent takes the words out of a text of the game: a string, JSON or a compound.
func plainComponent(v any) string {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "{") || strings.HasPrefix(x, `"`) || strings.HasPrefix(x, "[") {
			if y, rest, err := parseSNBT(x); err == nil && strings.TrimSpace(rest) == "" {
				if z, ok := y.(string); ok {
					return z
				}
				return plainComponent(y)
			}
		}
		return x
	case []any:
		out := ""
		for _, e := range x {
			out += plainComponent(e)
		}
		return out
	case compound:
		out := asText(x["text"])
		if out == "" {
			out = asText(x["translate"])
		}
		if e, ok := x["extra"].([]any); ok {
			out += plainComponent(e)
		}
		return out
	}
	return ""
}

/* ---- region files ---- */

type regionPos struct{ X, Z int }

var regionName = regexp.MustCompile(`^r\.(-?\d{1,7})\.(-?\d{1,7})\.mca$`)

type regionFile struct {
	f    *os.File
	dir  string
	pos  regionPos
	head [8192]byte
}

func openRegion(dir string, p regionPos) (*regionFile, error) {
	f, err := os.Open(filepath.Join(dir, fmt.Sprintf("r.%d.%d.mca", p.X, p.Z)))
	if err != nil {
		return nil, err
	}
	r := &regionFile{f: f, dir: dir, pos: p}
	if _, err := io.ReadFull(f, r.head[:]); err != nil {
		f.Close()
		return nil, os.ErrNotExist // the game has just made it
	}
	return r, nil
}

func (r *regionFile) Close() { r.f.Close() }

func (r *regionFile) stamp(x, z int) uint32 {
	i := (z&31)*32 + x&31
	if binary.BigEndian.Uint32(r.head[i*4:]) == 0 {
		return 0
	}
	return max(1, binary.BigEndian.Uint32(r.head[4096+i*4:]))
}

// raw returns a chunk as it lies on the disk and the kind of its compression: 1 gzip, 2 zlib, 3 none, 4 LZ4.
func (r *regionFile) raw(x, z int) (byte, []byte, error) {
	at := binary.BigEndian.Uint32(r.head[((z&31)*32+x&31)*4:])
	if at == 0 {
		return 0, nil, nil
	}
	var h [5]byte
	if _, err := r.f.ReadAt(h[:], int64(at>>8)*4096); err != nil {
		return 0, nil, err
	}
	n, kind := int64(binary.BigEndian.Uint32(h[:]))-1, h[4]
	if kind&0x80 != 0 { // too large for the region, it has its own file
		b, err := os.ReadFile(filepath.Join(r.dir, fmt.Sprintf("c.%d.%d.mcc", r.pos.X*32+x&31, r.pos.Z*32+z&31)))
		return kind & 0x7f, b, err
	}
	if n < 0 || n > int64(at&255)*4096 {
		return 0, nil, errNBT
	}
	b := make([]byte, n)
	_, err := r.f.ReadAt(b, int64(at>>8)*4096+5)
	return kind, b, err
}

func inflateChunk(kind byte, b []byte) ([]byte, error) {
	var z io.Reader
	var err error
	switch kind {
	case 1:
		z, err = gzip.NewReader(bytes.NewReader(b))
	case 2:
		z, err = zlib.NewReader(bytes.NewReader(b))
	case 3:
		return b, nil
	default:
		return nil, fmt.Errorf("compression %d of chunks is not supported", kind)
	}
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(z, 256<<20))
}

func unwantedInChunk(name string) bool {
	switch name {
	case "biomes", "Biomes", "BlockLight", "SkyLight", "structures", "Structures", "PostProcessing", "block_ticks", "fluid_ticks", "TileTicks", "LiquidTicks", "Entities", "attachments", "neoforge:attachments":
		return true
	}
	return false
}

func (r *regionFile) chunk(x, z int) (compound, error) {
	kind, b, err := r.raw(x, z)
	if err != nil || b == nil {
		return nil, err
	}
	if b, err = inflateChunk(kind, b); err != nil {
		return nil, err
	}
	c, err := parseNBT(b, unwantedInChunk)
	if err != nil {
		return nil, err
	}
	if l, ok := c["Level"].(compound); ok { // before 1.18
		l["DataVersion"] = c["DataVersion"]
		c = l
	}
	return c, nil
}

// section is 16 × 16 × 16 blocks with names and properties from its palette.
type section struct {
	y       int
	names   []string
	palette []any
	data    []uint64
	bits    int
	old     bool // values go over the edges of numbers, before 1.16
}

func sectionsOf(c compound) []section {
	list, _ := c["sections"].([]any)
	if list == nil {
		list, _ = c["Sections"].([]any)
	}
	out := []section{}
	for _, v := range list {
		m, _ := v.(compound)
		s := section{y: int(asInt(m["Y"])), old: asInt(c["DataVersion"]) < 2529}
		if b, ok := m["block_states"].(compound); ok {
			s.palette, _ = b["palette"].([]any)
			s.data, _ = b["data"].([]uint64)
		} else {
			s.palette, _ = m["Palette"].([]any)
			s.data, _ = m["BlockStates"].([]uint64)
		}
		if len(s.palette) == 0 {
			continue
		}
		for _, p := range s.palette {
			s.names = append(s.names, asText(dig(p, "Name")))
		}
		for s.bits = 4; 1<<s.bits < len(s.palette); s.bits++ {
		}
		out = append(out, s)
	}
	return out
}

func (s *section) index(x, y, z int) int {
	if len(s.data) == 0 {
		return 0
	}
	i, mask := y<<8|z<<4|x, uint64(1)<<s.bits-1
	n := 0
	if s.old {
		at := i * s.bits
		w, o := at>>6, at&63
		if w >= len(s.data) {
			return 0
		}
		v := s.data[w] >> o
		if o+s.bits > 64 && w+1 < len(s.data) {
			v |= s.data[w+1] << (64 - o)
		}
		n = int(v & mask)
	} else {
		per := 64 / s.bits
		if i/per >= len(s.data) {
			return 0
		}
		n = int(s.data[i/per] >> (i % per * s.bits) & mask)
	}
	if n >= len(s.names) {
		return 0
	}
	return n
}

func stateText(p any) string {
	name := asText(dig(p, "Name"))
	props, _ := dig(p, "Properties").(compound)
	if len(props) == 0 {
		return name
	}
	parts := []string{}
	for k, v := range props {
		parts = append(parts, k+"="+asText(v))
	}
	return name + "[" + strings.Join(parts, ",") + "]"
}

// regionsIn lists region files with their times.
func regionsIn(dir string) map[regionPos]time.Time {
	out := map[regionPos]time.Time{}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if m := regionName.FindStringSubmatch(e.Name()); m != nil {
			if fi, err := e.Info(); err == nil && fi.Size() >= 8192 {
				x, _ := strconv.Atoi(m[1])
				z, _ := strconv.Atoi(m[2])
				out[regionPos{x, z}] = fi.ModTime()
			}
		}
	}
	return out
}

func floorDiv(a, b int) int {
	if a < 0 {
		return -((-a + b - 1) / b)
	}
	return a / b
}

func shorten(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}
