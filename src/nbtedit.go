package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// The editor of raw data (NBT). Data of the running game go through its own commands, so the text that the
// browser gets is exactly what the game says. Files are translated to the same text and back without any loss.

const maxDataFile = 24 << 20

/* ---- the running game ---- */

var (
	pathWord  = `(?:[A-Za-z0-9_+\-:/]+|"(?:[^"\\\n\r]|\\.)*")(?:\[-?\d{1,9}\])*`
	dataPath  = regexp.MustCompile(`^` + pathWord + `(?:\.` + pathWord + `)*$`)
	dataSaved = regexp.MustCompile(`(?i)^(modified |removed |nothing changed)`)
)

type dataChange struct {
	Path  string  `json:"path"`
	Value *string `json:"value"` // nothing removes it
}

// dataTarget reads which block or entity is meant and returns it as commands write it.
func (b *bridge) dataTarget(a *arguments) (kind, dim, target string, x, z int, err error) {
	kind, dim = a.text(), a.dim()
	var y int
	x, y, z = a.int(), a.int(), a.int()
	id := a.text()
	switch {
	case kind == "block":
		return kind, dim, fmt.Sprintf("block %d %d %d", x, y, z), x, z, nil
	case kind == "entity" && uuidForm.MatchString(id):
		return kind, dim, "entity " + id, x, z, nil
	case kind == "player" && playerForm.MatchString(id):
		return kind, dim, "entity " + id, x, z, nil
	}
	return "", "", "", 0, 0, errValue
}

// reach lets a command work also where nobody is.
func (b *bridge) reach(kind, dim string, x, z int, work func() error) error {
	if kind == "block" {
		return b.loaded(dim, x, z, x, z, work)
	}
	return work()
}

func (b *bridge) dataText(a *arguments) (any, error) {
	kind, dim, target, x, z, err := b.dataTarget(a)
	if err != nil {
		return nil, err
	}
	at, text := a.text(), ""
	if at != "" && !dataPath.MatchString(at) {
		return nil, errValue
	}
	err = b.reach(kind, dim, x, z, func() error {
		s, err := b.work.run(strings.TrimSpace("execute in " + dim + " run data get " + target + " " + at))
		if err != nil {
			return err
		}
		i := entityData.FindStringIndex(s)
		if i == nil {
			return says(s)
		}
		text = s[i[1]:]
		return nil
	})
	return map[string]string{"text": text}, err
}

// dataChange writes only what has changed, so everything that the game counts meanwhile stays.
func (b *bridge) dataChange(a *arguments) (any, error) {
	kind, dim, target, x, z, err := b.dataTarget(a)
	if err != nil {
		return nil, err
	}
	if kind == "player" {
		return nil, &refusal{"nbt_player", ""}
	}
	var list []dataChange
	if json.Unmarshal([]byte(a.text()), &list) != nil || len(list) == 0 || len(list) > 2000 {
		return nil, errValue
	}
	for _, c := range list {
		if len(c.Path) > 1000 || !dataPath.MatchString(c.Path) {
			return nil, errValue
		}
		if c.Value != nil {
			if _, rest, err := parseSNBT(*c.Value); err != nil || strings.TrimSpace(rest) != "" {
				return nil, &refusal{"nbt_text", c.Path}
			}
		}
	}
	done := 0
	err = b.reach(kind, dim, x, z, func() error {
		for _, c := range list {
			command := "execute in " + dim + " run data remove " + target + " " + c.Path
			if c.Value != nil {
				command = "execute in " + dim + " run data modify " + target + " " + c.Path + " set value " + oneLine(*c.Value)
			}
			s, err := b.work.run(command)
			if err != nil {
				return err
			}
			if s != "" && !dataSaved.MatchString(s) {
				return &refusal{"nbt_refused", c.Path + ": " + shorten(strings.TrimSpace(s), 250)}
			}
			done++
		}
		return nil
	})
	return map[string]int{"done": done}, err
}

func dataArgs(q func(string) string) []any {
	return []any{q("kind"), q("dim"), q("x"), q("h"), q("y"), q("id")}
}

// getData gives the data of a block, an entity or a player, or tells the file of a player who is not here.
func (s *server) getData(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q := r.URL.Query()
	if q.Get("kind") == "player" {
		name := q.Get("id")
		here := false
		if st := g.now(); st != nil {
			here = slices.ContainsFunc(st.Players, func(p Player) bool { return p.Name == name })
		}
		if !here {
			p, err := g.playerFile(name)
			if err != nil {
				gameFail(w, err)
				return
			}
			reply(w, map[string]string{"file": p})
			return
		}
	}
	v, err := g.ask(r.Context(), append(append([]any{"nbt"}, dataArgs(q.Get)...), q.Get("path"))...)
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, v)
}

func (s *server) postData(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	var in struct {
		Kind, Dim, ID string
		X, H, Y       int
		Changes       []dataChange
	}
	if !readLarge(w, r, &in, 4<<20) {
		return
	}
	j, _ := json.Marshal(in.Changes)
	v, err := g.ask(r.Context(), "nbtset", in.Kind, in.Dim, in.X, in.H, in.Y, in.ID, string(j))
	if err != nil {
		gameFail(w, err)
		return
	}
	paths := []string{}
	for _, c := range in.Changes {
		paths = append(paths, c.Path)
	}
	s.log(a, "edit", "%s: NBT %s %s %d %d %d %s: %s", g.info().Name, in.Kind, in.Dim, in.X, in.H, in.Y, in.ID, shorten(strings.Join(paths, ", "), 200))
	reply(w, v)
}

// playerFile finds the saved data of a player, relative to the directory of the game.
func (g *Game) playerFile(name string) (string, error) {
	dir := g.srv.cfg.playDir(g.id)
	var list []struct{ Name, UUID string }
	if b, err := os.ReadFile(filepath.Join(dir, "usercache.json")); err == nil {
		json.Unmarshal(b, &list)
	}
	world, err := g.worldDir()
	if err != nil {
		return "", err
	}
	for _, x := range list {
		if strings.EqualFold(x.Name, name) && uuidForm.MatchString(strings.ToLower(x.UUID)) {
			for _, d := range []string{"playerdata", "players/data"} {
				p := filepath.Join(world, d, strings.ToLower(x.UUID)+".dat")
				if isFile(p) {
					if rel, err := filepath.Rel(dir, p); err == nil {
						return filepath.ToSlash(rel), nil
					}
				}
			}
		}
	}
	return "", &refusal{"nbt_no_player", ""}
}

// dataBusy tells whether the running game would overwrite a file with its own data.
func (g *Game) dataBusy(p string) string {
	world, err := g.worldDir()
	if err != nil || !g.online() || !strings.HasPrefix(p, filepath.Base(world)+"/") {
		return ""
	}
	if m := regexp.MustCompile(`/(?:playerdata|players/data)/([0-9a-f-]{36})\.dat`).FindStringSubmatch(p); m != nil {
		st := g.now()
		if st != nil && !slices.ContainsFunc(st.Players, func(p Player) bool { return p.UUID == m[1] }) {
			return "" // the game reads it again when the player comes
		}
		return "nbt_player_here"
	}
	return "stop_first"
}

/* ---- files ---- */

func isData(name string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSuffix(strings.TrimSuffix(name, "_old"), ".bak"))) {
	case ".dat", ".nbt", ".schem", ".schematic", ".snbt.dat":
		return true
	}
	return false
}

// unpackData opens gzip, zlib or nothing. How it was packed is needed to pack it again.
func unpackData(b []byte) ([]byte, string, error) {
	var in io.Reader
	pack := ""
	var err error
	switch {
	case len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b:
		pack = "gzip"
		in, err = gzip.NewReader(bytes.NewReader(b))
	case len(b) > 2 && b[0] == 0x78:
		pack = "zlib"
		in, err = zlib.NewReader(bytes.NewReader(b))
	default:
		return b, pack, nil
	}
	if err != nil {
		return nil, "", err
	}
	out, err := io.ReadAll(io.LimitReader(in, maxDataFile+1))
	if err == nil && len(out) > maxDataFile {
		err = &refusal{"file_large", ""}
	}
	return out, pack, err
}

func packData(b []byte, pack string) []byte {
	var out bytes.Buffer
	switch pack {
	case "gzip":
		z := gzip.NewWriter(&out)
		z.Write(b)
		z.Close()
	case "zlib":
		z := zlib.NewWriter(&out)
		z.Write(b)
		z.Close()
	default:
		return b
	}
	return out.Bytes()
}

// javaText reads the text of Java: zero has two bytes and signs outside of the first plane are pairs.
func javaText(b []byte) string {
	if utf8.Valid(b) && !bytes.Contains(b, []byte{0xc0, 0x80}) {
		return string(b)
	}
	units := []uint16{}
	for i := 0; i < len(b); {
		switch c := b[i]; {
		case c < 0x80:
			units = append(units, uint16(c))
			i++
		case c&0xe0 == 0xc0 && i+1 < len(b):
			units = append(units, uint16(c&0x1f)<<6|uint16(b[i+1]&0x3f))
			i += 2
		case c&0xf0 == 0xe0 && i+2 < len(b):
			units = append(units, uint16(c&0x0f)<<12|uint16(b[i+1]&0x3f)<<6|uint16(b[i+2]&0x3f))
			i += 3
		default:
			panic(errNBT)
		}
	}
	return string(utf16.Decode(units))
}

func toJavaText(s string) []byte {
	out := []byte{}
	for _, u := range utf16.Encode([]rune(s)) {
		switch {
		case u != 0 && u < 0x80:
			out = append(out, byte(u))
		case u < 0x800:
			out = append(out, 0xc0|byte(u>>6), 0x80|byte(u&0x3f))
		default:
			out = append(out, 0xe0|byte(u>>12), 0x80|byte(u>>6&0x3f), 0x80|byte(u&0x3f))
		}
	}
	return out
}

// dataToText writes a file as text, everything in the order of the file.
func dataToText(b []byte) (text, name string, err error) {
	defer func() {
		if r := recover(); r != nil {
			text, name, err = "", "", errNBT
		}
	}()
	r := &nbtReader{b: b}
	if r.take(1)[0] != 10 {
		return "", "", errNBT
	}
	name = javaText([]byte(r.text()))
	var out strings.Builder
	r.write(&out, 10)
	return out.String(), name, nil
}

func quoteData(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s) + `"`
}

func realText(f float64, bits int) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	format := byte('f')
	if a := math.Abs(f); a != 0 && (a < 1e-6 || a >= 1e17) {
		format = 'e'
	}
	return strconv.FormatFloat(f, format, -1, bits)
}

func (r *nbtReader) write(out *strings.Builder, kind byte) {
	if r.deep++; r.deep > 512 || out.Len() > 4*maxDataFile {
		panic(errNBT)
	}
	defer func() { r.deep-- }()
	many := func(letter string, size int, f func([]byte) string) {
		n := r.length()
		p := r.take(n * size)
		out.WriteString("[" + letter + ";")
		for i := range n {
			if i > 0 {
				out.WriteByte(',')
			}
			out.WriteString(f(p[i*size:]))
		}
		out.WriteByte(']')
	}
	switch kind {
	case 1:
		out.WriteString(strconv.Itoa(int(int8(r.take(1)[0]))) + "b")
	case 2:
		out.WriteString(strconv.Itoa(int(int16(binary.BigEndian.Uint16(r.take(2))))) + "s")
	case 3:
		out.WriteString(strconv.Itoa(int(int32(binary.BigEndian.Uint32(r.take(4))))))
	case 4:
		out.WriteString(strconv.FormatInt(int64(binary.BigEndian.Uint64(r.take(8))), 10) + "L")
	case 5:
		out.WriteString(realText(float64(math.Float32frombits(binary.BigEndian.Uint32(r.take(4)))), 32) + "f")
	case 6:
		out.WriteString(realText(math.Float64frombits(binary.BigEndian.Uint64(r.take(8))), 64) + "d")
	case 7:
		many("B", 1, func(p []byte) string { return strconv.Itoa(int(int8(p[0]))) + "b" })
	case 8:
		out.WriteString(quoteData(javaText([]byte(r.text()))))
	case 9:
		k, n := r.take(1)[0], r.length()
		if n > 0 && k == 0 {
			panic(errNBT)
		}
		out.WriteByte('[')
		for i := range max(0, n) {
			if i > 0 {
				out.WriteByte(',')
			}
			r.write(out, k)
		}
		out.WriteByte(']')
	case 10:
		out.WriteByte('{')
		for first := true; ; first = false {
			k := r.take(1)[0]
			if k == 0 {
				break
			}
			if !first {
				out.WriteByte(',')
			}
			out.WriteString(quoteData(javaText([]byte(r.text()))) + ":")
			r.write(out, k)
		}
		out.WriteByte('}')
	case 11:
		many("I", 4, func(p []byte) string { return strconv.Itoa(int(int32(binary.BigEndian.Uint32(p)))) })
	case 12:
		many("L", 8, func(p []byte) string { return strconv.FormatInt(int64(binary.BigEndian.Uint64(p)), 10) + "L" })
	default:
		panic(errNBT)
	}
}

// textToData is the way back.
func textToData(text, name string) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
			if e, ok := r.(error); ok && e != errNBT {
				err = &refusal{"nbt_text", e.Error()}
			} else {
				err = &refusal{"nbt_text", ""}
			}
		}
	}()
	r := &dataWriter{snbtReader{s: text}}
	r.space()
	if !strings.HasPrefix(r.s, "{") {
		panic(errNBT)
	}
	_, body := r.any()
	if r.space(); r.s != "" {
		panic(errNBT)
	}
	word := toJavaText(name)
	out = binary.BigEndian.AppendUint16([]byte{10}, uint16(len(word)))
	return append(append(out, word...), body...), nil
}

type dataWriter struct{ snbtReader }

func (r *dataWriter) word() []byte {
	b := toJavaText(unescaped(&r.snbtReader))
	if len(b) > math.MaxUint16 {
		panic(errors.New("a text is longer than 65535 bytes"))
	}
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...)
}

// unescaped knows more escapes than the reader of answers.
func unescaped(r *snbtReader) string {
	r.space()
	if r.s == "" || r.s[0] != '"' && r.s[0] != '\'' {
		return r.word()
	}
	q := r.s[0]
	var b strings.Builder
	for i := 1; i < len(r.s); i++ {
		c := r.s[i]
		if c == q {
			r.s = r.s[i+1:]
			return b.String()
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		if i++; i >= len(r.s) {
			break
		}
		switch r.s[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'u':
			if i+4 < len(r.s) {
				if n, err := strconv.ParseUint(r.s[i+1:i+5], 16, 16); err == nil {
					b.WriteRune(rune(n))
					i += 4
					continue
				}
			}
			panic(errNBT)
		default:
			b.WriteByte(r.s[i])
		}
	}
	panic(errNBT)
}

func (r *dataWriter) any() (kind byte, out []byte) {
	if r.deep++; r.deep > 512 {
		panic(errNBT)
	}
	defer func() { r.deep-- }()
	switch {
	case r.eat('{'):
		seen := map[string]bool{}
		for !r.eat('}') {
			name := r.word()
			if seen[string(name)] {
				panic(fmt.Errorf("%q is there twice", name[2:]))
			}
			seen[string(name)] = true
			if !r.eat(':') {
				panic(errNBT)
			}
			k, v := r.any()
			out = append(append(append(out, k), name...), v...)
			if !r.eat(',') {
				if !r.eat('}') {
					panic(errNBT)
				}
				break
			}
		}
		return 10, append(out, 0)
	case r.eat('['):
		r.space()
		letter := byte(0)
		if len(r.s) > 1 && r.s[1] == ';' && strings.IndexByte("BIL", r.s[0]) >= 0 {
			letter = r.s[0]
			r.s = r.s[2:]
		}
		n, inner := 0, byte(0)
		for !r.eat(']') {
			k, v := r.any()
			if letter != 0 {
				if k != map[byte]byte{'B': 1, 'I': 3, 'L': 4}[letter] {
					panic(errors.New("a wrong number in an array"))
				}
			} else if n > 0 && k != inner {
				panic(errors.New("a list has values of different types"))
			}
			inner = k
			out = append(out, v...)
			n++
			if !r.eat(',') {
				if !r.eat(']') {
					panic(errNBT)
				}
				break
			}
		}
		size := binary.BigEndian.AppendUint32(nil, uint32(n))
		if letter != 0 {
			return map[byte]byte{'B': 7, 'I': 11, 'L': 12}[letter], append(size, out...)
		}
		return 9, append(append([]byte{inner}, size...), out...)
	}
	r.space()
	if r.s != "" && (r.s[0] == '"' || r.s[0] == '\'') {
		return 8, r.word()
	}
	w := r.snbtReader.word()
	switch strings.TrimRight(w, "fd") {
	case "NaN", "Infinity", "-Infinity":
		f, _ := strconv.ParseFloat(strings.TrimRight(w, "fd"), 64)
		if strings.HasSuffix(w, "f") {
			return 5, binary.BigEndian.AppendUint32(nil, math.Float32bits(float32(f)))
		}
		return 6, binary.BigEndian.AppendUint64(nil, math.Float64bits(f))
	}
	if w == "true" || w == "false" {
		return 1, []byte{map[string]byte{"true": 1}[w]}
	}
	if !snbtNumber.MatchString(w) {
		b := toJavaText(w)
		return 8, append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...)
	}
	last := w[len(w)-1] | 0x20
	num := strings.TrimRight(w, "bBsSlLfFdD")
	bad := func(err error) {
		if err != nil {
			panic(fmt.Errorf("%s is out of range", w))
		}
	}
	if last == 'f' {
		f, err := strconv.ParseFloat(num, 32)
		bad(err)
		return 5, binary.BigEndian.AppendUint32(nil, math.Float32bits(float32(f)))
	}
	if last == 'd' || strings.ContainsAny(num, ".eE") {
		f, err := strconv.ParseFloat(num, 64)
		bad(err)
		return 6, binary.BigEndian.AppendUint64(nil, math.Float64bits(f))
	}
	size, k := 32, byte(3)
	switch last {
	case 'b':
		size, k = 8, 1
	case 's':
		size, k = 16, 2
	case 'l':
		size, k = 64, 4
	}
	n, err := strconv.ParseInt(num, 10, size)
	bad(err)
	switch k {
	case 1:
		return k, []byte{byte(n)}
	case 2:
		return k, binary.BigEndian.AppendUint16(nil, uint16(n))
	case 3:
		return k, binary.BigEndian.AppendUint32(nil, uint32(n))
	}
	return k, binary.BigEndian.AppendUint64(nil, uint64(n))
}

// getDataFile answers with a file of data as text.
func (s *server) getDataFile(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	p, ok := cleanPath(r.URL.Query().Get("path"))
	if !ok {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	root := s.root(w, g)
	if root == nil {
		return
	}
	defer root.Close()
	fi, err := root.Stat(p)
	if err != nil || fi.IsDir() {
		fail(w, http.StatusNotFound, "no_file")
		return
	}
	if fi.Size() > maxDataFile {
		fail(w, http.StatusConflict, "file_large")
		return
	}
	b, err := root.ReadFile(p)
	if err != nil {
		oops(w, err)
		return
	}
	plain, _, err := unpackData(b)
	text := ""
	if err == nil {
		text, _, err = dataToText(plain)
	}
	if err != nil {
		var no *refusal
		if errors.As(err, &no) {
			gameFail(w, err)
			return
		}
		fail(w, http.StatusConflict, "nbt_file")
		return
	}
	reply(w, map[string]string{"path": p, "text": text, "time": fileMark(fi), "busy": g.dataBusy(p)})
}

func (s *server) postDataFile(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	var in struct{ Path, Text, Time string }
	if !readLarge(w, r, &in, 4*maxDataFile) {
		return
	}
	p, ok := cleanPath(in.Path)
	if !ok || p == "." {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	if why := g.dataBusy(p); why != "" {
		fail(w, http.StatusConflict, why)
		return
	}
	root := s.root(w, g)
	if root == nil {
		return
	}
	defer root.Close()
	fi, err := root.Stat(p)
	if err != nil {
		fail(w, http.StatusNotFound, "no_file")
		return
	}
	if fileMark(fi) != in.Time {
		fail(w, http.StatusConflict, "file_changed")
		return
	}
	was, err := root.ReadFile(p)
	if err != nil {
		oops(w, err)
		return
	}
	plain, pack, err := unpackData(was)
	name := ""
	if err == nil {
		_, name, err = dataToText(plain)
	}
	if err != nil {
		fail(w, http.StatusConflict, "nbt_file")
		return
	}
	b, err := textToData(in.Text, name)
	if err != nil {
		gameFail(w, err)
		return
	}
	next := path.Join(path.Dir(p), ".mcadmin-"+path.Base(p))
	if err = root.WriteFile(p+".bak", was, 0644); err == nil { // one step back is always possible
		if err = root.WriteFile(next, packData(b, pack), 0644); err == nil {
			err = root.Rename(next, p)
		}
	}
	if err != nil {
		oops(w, err)
		return
	}
	s.log(a, "file_write", "%s: %s", g.info().Name, p)
	fi, _ = root.Stat(p)
	reply(w, map[string]any{"ok": true, "time": fileMark(fi)})
}
