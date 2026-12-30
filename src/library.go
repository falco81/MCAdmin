package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The library of an instance: names, pictures and shapes of all blocks, items and creatures. They are read
// from the program of the game and from its mods, so things of mods look right too. The pictures belong to
// the game and to the mods. They stay on this server and only signed in administrators see them.

const (
	tileSide     = 16
	atlasSide    = 64 // tiles in a row of one page
	libraryBuild = "8"
)

type blockLook struct {
	N string  `json:"n"`           // name
	T [3]int  `json:"t"`           // pictures: top, side, bottom; -1 for none
	K int     `json:"k"`           // 0 whole block, 1 plant, 2 smaller block, 3 invisible, 4 liquid
	C string  `json:"c"`           // colour seen from above
	S string  `json:"s,omitempty"` // colour of the side
	B []int   `json:"b,omitempty"` // edges of a smaller block in sixteenths
	I string  `json:"i,omitempty"` // tint: grass, leaves or water
	A bool    `json:"a,omitempty"` // light passes through
	W bool    `json:"w,omitempty"` // it keeps things or a text
	O float64 `json:"-"`
}

type itemLook struct {
	ID string `json:"id"`
	N  string `json:"n"`
	T  int    `json:"t"`           // picture, -1 for none
	B  bool   `json:"b,omitempty"` // it is a block, drawn from its pictures
	P  int    `json:"p"`           // picture as in a bag, see icons.go, -1 for none
}

type library struct {
	Version  string                `json:"version"`
	Hash     string                `json:"hash"`
	Pages    int                   `json:"pages"`
	Blocks   map[string]*blockLook `json:"blocks"`
	Items    []itemLook            `json:"items"`
	Entities map[string]string     `json:"entities"`
	Folk     map[string]string     `json:"folk"` // professions of villagers by the name that the game shows
	Effects  map[string]string     `json:"effects"`
	Enchants map[string]string     `json:"enchants"`
	Traits   map[string]string     `json:"traits"` // attributes
	Biomes   map[string]string     `json:"biomes"`
	Vanilla  bool                  `json:"vanilla"` // pictures of the game itself are there

	colourOnce sync.Once
	colour     string
}

// colours changes only when maps would look different.
func (l *library) colours() string {
	l.colourOnce.Do(func() {
		h := sha256.New()
		for _, id := range slices.Sorted(keysOf(l.Blocks)) {
			b := l.Blocks[id]
			fmt.Fprintln(h, id, b.K, b.C, b.I, b.A, b.W)
		}
		l.colour = hex.EncodeToString(h.Sum(nil)[:10])
	})
	return l.colour
}

type libraryState struct {
	mu      sync.Mutex
	hash    string
	lib     *library
	checked time.Time
	job     *libraryJob
	part    atomic.Int32 // percent of the work that is done
}

/* ---- sources ---- */

func (s *server) assetsDir() string { return filepath.Join(s.cfg.GameDir, "assets") }

// clientJar has the pictures of the game itself, it comes from the servers of Mojang.
func (s *server) clientJar(mc string) string { return filepath.Join(s.assetsDir(), mc+".jar") }

// clientNames is the list of real names that Mojang publishes for versions whose program has hidden ones.
func (s *server) clientNames(mc string) string { return filepath.Join(s.assetsDir(), mc+".names") }

// haveNames downloads the list once. Without it only models of creatures of the game itself are missing.
func (s *server) haveNames(ctx context.Context, mc string) {
	if !isFile(s.clientJar(mc)) || isFile(s.clientNames(mc)) {
		return
	}
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	if isFile(s.clientNames(mc)) || time.Since(s.namesAt[mc]) < time.Hour {
		return
	}
	if s.namesAt == nil {
		s.namesAt = map[string]time.Time{}
	}
	s.namesAt[mc] = time.Now()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	v, err := s.mojangVersion(ctx, mc)
	if err == nil {
		if f := v.Downloads.Names; f.URL == "" { // newer versions do not hide anything
			err = os.WriteFile(s.clientNames(mc), nil, 0644)
		} else {
			err = s.download(ctx, f.URL, s.clientNames(mc), "sha1", f.SHA1, func(int64) {})
		}
	}
	if err != nil {
		log.Printf("names of Minecraft %s: %v", mc, err)
	}
}

type jarSource struct {
	name string
	z    *zip.Reader
	dir  string // instead of an archive
}

func (j jarSource) read(name string) []byte {
	if j.z == nil {
		b, _ := os.ReadFile(filepath.Join(j.dir, filepath.FromSlash(name)))
		return b
	}
	f, err := j.z.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 32<<20))
	return b
}

func (j jarSource) names() []string {
	out := []string{}
	if j.z == nil {
		filepath.WalkDir(j.dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if rel, err := filepath.Rel(j.dir, p); err == nil {
					out = append(out, filepath.ToSlash(rel))
				}
			}
			return nil
		})
		return out
	}
	for _, f := range j.z.File {
		out = append(out, f.Name)
	}
	return out
}

// libraryHash changes with the version of the game, the set of mods and the build of this program.
func (g *Game) libraryHash() string {
	n := g.info()
	h := sha256.New()
	fmt.Fprintln(h, libraryBuild, n.MC, modTime(g.srv.clientJar(n.MC)).Unix(), modTime(g.srv.clientNames(n.MC)).Unix())
	es, _ := os.ReadDir(filepath.Join(g.srv.cfg.playDir(g.id), "mods"))
	for _, e := range es {
		if fi, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".jar") {
			fmt.Fprintln(h, e.Name(), fi.Size())
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:10])
}

func (g *Game) libraryDir(hash string) string {
	return filepath.Join(g.srv.assetsDir(), "library", hash)
}

// libraryJob is one reading or making of the library. Everybody who needs it waits for the same one.
type libraryJob struct {
	done chan struct{}
	lib  *library
	err  error
}

// getLib returns the library and makes it when something has changed. The work goes on in the background even when
// the one who asked has left, otherwise every change of a page would begin it again.
func (g *Game) getLib(ctx context.Context) (*library, error) {
	st := &g.lib
	st.mu.Lock()
	if st.lib != nil && time.Since(st.checked) < 15*time.Second {
		defer st.mu.Unlock()
		return st.lib, nil
	}
	j := st.job
	if j == nil {
		j = &libraryJob{done: make(chan struct{})}
		st.job = j
		st.part.Store(0)
		go func(old *library, hash string) {
			defer close(j.done)
			defer func() {
				if x := recover(); x != nil {
					log.Printf("%s: library: %v\n%s", g.id, x, debug.Stack())
					j.lib, j.err = nil, errors.New("the library cannot be made")
				}
				st.mu.Lock()
				defer st.mu.Unlock()
				st.job, st.checked = nil, time.Now()
				if j.err == nil {
					st.lib, st.hash = j.lib, j.lib.Hash
				}
			}()
			j.lib, j.err = g.loadLib(g.srv.ctx, old, hash)
		}(st.lib, st.hash)
	}
	st.mu.Unlock()
	select {
	case <-j.done:
		return j.lib, j.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *Game) loadLib(ctx context.Context, old *library, was string) (*library, error) {
	if old == nil {
		g.srv.haveNames(ctx, g.info().MC)
	}
	hash := g.libraryHash()
	if old != nil && was == hash {
		return old, nil
	}
	dir := g.libraryDir(hash)
	if f, err := os.Open(filepath.Join(dir, "library.json.gz")); err == nil {
		defer f.Close()
		if z, err := gzip.NewReader(f); err == nil {
			l := &library{}
			if json.NewDecoder(z).Decode(l) == nil {
				return l, nil
			}
		}
	}
	return g.makeLibrary(ctx, hash, dir)
}

// helpers is how many threads may prepare pictures. The game runs on the same machine, half of it stays free.
func helpers() int { return min(4, max(1, runtime.NumCPU()/2)) }

// inParallel calls f for 0 to n-1 from a few threads. Every thread has its own number.
func inParallel(ctx context.Context, n int, f func(thread, i int)) error {
	var next atomic.Int64
	var wait sync.WaitGroup
	for t := range helpers() {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				func() {
					defer func() { recover() }() // strange data of one mod must not take everything else
					f(t, i)
				}()
			}
		}()
	}
	wait.Wait()
	return ctx.Err()
}

/* ---- making it ---- */

type model struct {
	Parent   string            `json:"parent"`
	Textures map[string]any    `json:"textures"`
	Elements []json.RawMessage `json:"elements"`
	Loader   string            `json:"loader"`
}

type maker struct {
	jars   map[string][]jarSource // by the space of names
	models map[string]*model
	tiles  map[string]int
	means  []color.NRGBA
	holes  []bool
	pages  []*image.NRGBA
	lang   map[string]string
}

func spaced(id string) (space, name string) {
	space, name, ok := strings.Cut(id, ":")
	if !ok {
		return "minecraft", id
	}
	return space, name
}

func (m *maker) file(space, name string) []byte {
	l := m.jars[space]
	for i := len(l) - 1; i >= 0; i-- {
		if b := l[i].read("assets/" + space + "/" + name); b != nil {
			return b
		}
	}
	return nil
}

func (m *maker) model(id string) *model {
	space, name := spaced(id)
	k := space + ":" + name
	if x, ok := m.models[k]; ok {
		return x
	}
	var x *model
	if b := m.file(space, "models/"+name+".json"); b != nil {
		y := &model{}
		if json.Unmarshal(b, y) == nil {
			x = y
		}
	}
	m.models[k] = x
	return x
}

// shape follows parents of a model: its pictures, its elements and names of all parents.
func (m *maker) shape(id string) (textures map[string]string, elements []json.RawMessage, chain []string) {
	textures = map[string]string{}
	for i := 0; id != "" && i < 20; i++ {
		_, name := spaced(id)
		chain = append(chain, name)
		x := m.model(id)
		if x == nil {
			break
		}
		for k, v := range x.Textures {
			t, _ := v.(string)
			if o, ok := v.(map[string]any); ok { // since 26.1
				t, _ = o["sprite"].(string)
			}
			if _, has := textures[k]; !has && t != "" {
				textures[k] = t
			}
		}
		if elements == nil && len(x.Elements) > 0 {
			elements = x.Elements
		}
		id = x.Parent
	}
	return
}

func resolve(t map[string]string, k string) string {
	v := t[k]
	for i := 0; strings.HasPrefix(v, "#") && i < 10; i++ {
		v = t[v[1:]]
	}
	if strings.HasPrefix(v, "#") {
		return ""
	}
	return v
}

func firstTexture(t map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := resolve(t, k); v != "" {
			return v
		}
	}
	return ""
}

func (m *maker) tile(id string) int {
	if id == "" {
		return -1
	}
	space, name := spaced(id)
	k := space + ":" + name
	if n, ok := m.tiles[k]; ok {
		return n
	}
	m.tiles[k] = -1
	b := m.file(space, "textures/"+name+".png")
	if b == nil {
		return -1
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width > 2048 || c.Height > 65536 {
		return -1
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return -1
	}
	n := len(m.means)
	page, at := n/(atlasSide*atlasSide), n%(atlasSide*atlasSide)
	for page >= len(m.pages) {
		m.pages = append(m.pages, image.NewNRGBA(image.Rect(0, 0, atlasSide*tileSide, atlasSide*tileSide)))
	}
	x0, y0 := at%atlasSide*tileSide, at/atlasSide*tileSide
	size := min(c.Width, c.Height) // moving pictures have their steps one below another
	small := image.NewNRGBA(image.Rect(0, 0, tileSide, tileSide))
	r, g, bl, a := 0.0, 0.0, 0.0, 0.0
	for y := range tileSide {
		for x := range tileSide {
			p := color.NRGBAModel.Convert(img.At(img.Bounds().Min.X+x*size/tileSide, img.Bounds().Min.Y+y*size/tileSide)).(color.NRGBA)
			small.SetNRGBA(x, y, p)
			w := float64(p.A) / 255
			r, g, bl, a = r+float64(p.R)*w, g+float64(p.G)*w, bl+float64(p.B)*w, a+w
		}
	}
	draw.Draw(m.pages[page], image.Rect(x0, y0, x0+tileSide, y0+tileSide), small, image.Point{}, draw.Src)
	mean := color.NRGBA{128, 128, 128, 0}
	if a > 0 {
		mean = color.NRGBA{uint8(r / a), uint8(g / a), uint8(bl / a), uint8(a * 255 / (tileSide * tileSide))}
	}
	m.means = append(m.means, mean)
	m.tiles[k] = n
	return n
}

// firstModel picks the usual look of a block from its states.
func firstModel(b []byte) string {
	var s struct {
		Variants  map[string]json.RawMessage
		Multipart []struct{ Apply json.RawMessage }
	}
	if json.Unmarshal(b, &s) != nil {
		return ""
	}
	pick := func(v json.RawMessage) string {
		var one struct{ Model string }
		if json.Unmarshal(v, &one) == nil && one.Model != "" {
			return one.Model
		}
		var more []struct{ Model string }
		if json.Unmarshal(v, &more) == nil && len(more) > 0 {
			return more[0].Model
		}
		return ""
	}
	keys := []string{}
	for k := range s.Variants {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int { // the plain state first
		w := func(k string) int {
			n := 0
			for _, x := range []string{"powered=true", "lit=true", "open=true", "snowy=true", "half=upper", "type=top", "type=double", "waterlogged=true"} {
				if strings.Contains(k, x) {
					n++
				}
			}
			return n
		}
		if d := w(a) - w(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	for _, k := range keys {
		if m := pick(s.Variants[k]); m != "" {
			return m
		}
	}
	for _, p := range s.Multipart {
		if m := pick(p.Apply); m != "" {
			return m
		}
	}
	return ""
}

var invisible = []string{"air", "cave_air", "void_air", "barrier", "light", "structure_void", "moving_piston"}

func hexColour(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func mixTint(c color.NRGBA, tint string) color.NRGBA {
	t := map[string][3]int{"grass": {124, 189, 107}, "leaves": {89, 174, 48}, "water": {63, 118, 228}}[tint]
	if t == [3]int{} {
		return c
	}
	return color.NRGBA{uint8(int(c.R) * t[0] / 255), uint8(int(c.G) * t[1] / 255), uint8(int(c.B) * t[2] / 255), c.A}
}

func tintOf(space, name string) string {
	if space != "minecraft" {
		if strings.HasSuffix(name, "_leaves") {
			return "leaves?"
		}
		return ""
	}
	switch name {
	case "grass_block", "short_grass", "grass", "tall_grass", "fern", "large_fern", "potted_fern", "sugar_cane", "bush":
		return "grass"
	case "oak_leaves", "jungle_leaves", "acacia_leaves", "dark_oak_leaves", "birch_leaves", "spruce_leaves", "mangrove_leaves", "vine", "lily_pad", "leaf_litter":
		return "leaves"
	case "water", "bubble_column", "water_cauldron":
		return "water"
	}
	return ""
}

func (m *maker) blockLook(space, name string, states []byte) *blockLook {
	x := &blockLook{N: m.lang["block."+space+"."+strings.ReplaceAll(name, "/", ".")], T: [3]int{-1, -1, -1}, C: guessColour(name)}
	if x.N == "" {
		x.N = strings.ReplaceAll(name, "_", " ")
	}
	if space == "minecraft" && slices.Contains(invisible, name) {
		x.K = 3
		return x
	}
	x.I = tintOf(space, name)
	for _, w := range []string{"chest", "barrel", "shulker_box", "hopper", "dispenser", "dropper", "furnace", "smoker", "_sign", "crate", "drawer", "vault", "cabinet", "backpack"} {
		x.W = x.W || strings.Contains(name, w)
	}
	if name == "water" || name == "lava" || space == "minecraft" && name == "bubble_column" {
		x.K, x.A = 4, true
		kind := name
		if name == "bubble_column" {
			kind = "water"
		}
		n := m.tile("minecraft:block/" + kind + "_still")
		x.T = [3]int{n, n, n}
		x.C = map[string]string{"water": "#3f76e4", "lava": "#d45a12"}[kind]
		x.S = x.C
		return x
	}
	t, elements, chain := m.shape(firstModel(states))
	top := firstTexture(t, "up", "top", "end", "all", "texture", "side", "cross", "crop", "plant", "wool", "pane", "0", "1", "particle", "front")
	side := firstTexture(t, "side", "north", "front", "all", "texture", "cross", "crop", "plant", "wool", "pane", "0", "1", "particle")
	bottom := firstTexture(t, "down", "bottom", "end", "all", "texture", "side", "0", "particle")
	if top == "" { // the names of mods may be anything
		for _, k := range slices.Sorted(keysOf(t)) {
			if v := resolve(t, k); v != "" {
				top, side, bottom = v, v, v
				break
			}
		}
	}
	if side == "" {
		side = top
	}
	if bottom == "" {
		bottom = side
	}
	x.T = [3]int{m.tile(top), m.tile(side), m.tile(bottom)}
	for i := range x.T {
		if x.T[i] < 0 {
			x.T[i] = max(x.T[0], x.T[1])
		}
	}
	whole := false
	for _, c := range chain {
		c = path.Base(c)
		whole = whole || strings.HasPrefix(c, "cube") || c == "leaves" || strings.HasPrefix(c, "orientable")
		if c == "cross" || c == "tinted_cross" || c == "crop" || strings.HasPrefix(c, "flowerbed") || c == "coral_fan" {
			x.K = 1
		}
	}
	if x.K == 0 && !whole && len(elements) > 0 {
		lo, hi := [3]float64{16, 16, 16}, [3]float64{}
		for _, e := range elements {
			var b struct{ From, To []float64 }
			if json.Unmarshal(e, &b) != nil || len(b.From) != 3 || len(b.To) != 3 {
				continue
			}
			for i := range 3 {
				lo[i], hi[i] = min(lo[i], b.From[i], b.To[i]), max(hi[i], b.From[i], b.To[i])
			}
		}
		for i := range 3 {
			lo[i], hi[i] = max(0, lo[i]), min(16, hi[i])
		}
		if hi[0] > lo[0] && hi[2] > lo[2] && (lo != [3]float64{} || hi != [3]float64{16, 16, 16}) {
			x.K = 2
			x.B = []int{int(lo[0]), int(lo[1]), int(lo[2]), int(hi[0] + 0.99), max(int(lo[1])+1, int(hi[1]+0.99)), int(hi[2] + 0.99)}
		}
	}
	if x.T[0] >= 0 {
		c := m.means[x.T[0]]
		if x.I == "leaves?" { // many leaves of mods are grey and get their colour in the game
			x.I = ""
			if hi, lo := max(c.R, c.G, c.B), min(c.R, c.G, c.B); hi-lo < 16 {
				x.I = "leaves"
			}
		}
		x.A = c.A < 250 || x.K > 0
		x.C = hexColour(mixTint(c, x.I))
		if x.T[1] >= 0 {
			tint := x.I
			if name == "grass_block" {
				tint = ""
			}
			x.S = hexColour(mixTint(m.means[x.T[1]], tint))
		}
	} else if x.I == "leaves?" {
		x.I = ""
	}
	return x
}

func keysOf[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// guessColour makes a map possible before the pictures of the game are there.
func guessColour(name string) string {
	for _, x := range [][2]string{{"grass", "#6aa84f"}, {"leaves", "#4a8a35"}, {"water", "#3f76e4"}, {"lava", "#d45a12"}, {"red_sand", "#b8622c"}, {"sand", "#dbd3a0"}, {"deepslate", "#505053"}, {"snow", "#f4fbfb"}, {"ice", "#91b7fd"},
		{"dirt", "#866043"}, {"path", "#947a41"}, {"log", "#6d5533"}, {"wood", "#6d5533"}, {"planks", "#a28250"}, {"netherrack", "#6f3635"}, {"end_stone", "#dbde9e"}, {"gravel", "#837f7e"}, {"clay", "#a0a6b3"}, {"terracotta", "#985e43"},
		{"brick", "#96604f"}, {"glass", "#afd5da"}, {"wool", "#e9ecec"}, {"iron", "#d8d8d8"}, {"gold", "#f6d03d"}, {"diamond", "#62ede4"}, {"emerald", "#2acb57"}, {"obsidian", "#0f0a18"}, {"podzol", "#5b3f18"}, {"mycelium", "#6f6265"},
		{"moss", "#596d2d"}, {"mud", "#3c393c"}, {"flower", "#c64f4f"}, {"stone", "#7d7d7d"}, {"concrete", "#80868a"}, {"copper", "#c06c50"}, {"basalt", "#505156"}, {"ore", "#8a8a80"}} {
		if strings.Contains(name, x[0]) {
			return x[1]
		}
	}
	h := sha256.Sum256([]byte(name))
	return fmt.Sprintf("#%02x%02x%02x", 90+h[0]%100, 90+h[1]%100, 90+h[2]%100)
}

var assetPath = regexp.MustCompile(`^assets/([a-z0-9_.-]+)/(blockstates|models/item|items|lang)/(.+)\.json$`)

const maxLibrary = 60000

func (g *Game) makeLibrary(ctx context.Context, hash, dir string) (*library, error) {
	began := time.Now()
	n := g.info()
	m := &maker{jars: map[string][]jarSource{}, models: map[string]*model{}, tiles: map[string]int{}, lang: map[string]string{}}
	l := &library{Version: n.Version, Hash: hash, Blocks: map[string]*blockLook{}, Items: []itemLook{}, Entities: map[string]string{}, Folk: map[string]string{}, Effects: map[string]string{}, Enchants: map[string]string{}, Traits: map[string]string{}, Biomes: map[string]string{}}
	l.Vanilla = isFile(g.srv.clientJar(n.MC))
	jars, closeAll, err := g.openSources(ctx, "assets/")
	if err != nil {
		return nil, err
	}
	defer closeAll()
	play := g.srv.cfg.playDir(g.id)
	for _, d := range []string{"kubejs"} {
		if fi, err := os.Stat(filepath.Join(play, d, "assets")); err == nil && fi.IsDir() {
			jars = append(jars, jarSource{name: d, dir: filepath.Join(play, d)})
		}
	}
	states, items := map[string][]byte{}, map[string]bool{}
	for _, j := range jars {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		spaces := map[string]bool{}
		for _, name := range j.names() {
			if x, ok := strings.CutPrefix(name, "assets/"); ok {
				if s, _, ok := strings.Cut(x, "/"); ok && !spaces[s] {
					spaces[s] = true
					m.jars[s] = append(m.jars[s], j)
				}
			}
			p := assetPath.FindStringSubmatch(name)
			if p == nil {
				continue
			}
			switch p[2] {
			case "lang":
				if p[3] != "en_us" {
					continue
				}
				words := map[string]any{}
				if json.Unmarshal(j.read(name), &words) == nil {
					for k, v := range words {
						if t, ok := v.(string); ok {
							m.lang[k] = t
						}
					}
				}
			case "blockstates":
				states[p[1]+":"+p[3]] = j.read(name)
			default:
				items[p[1]+":"+p[3]] = true
			}
		}
	}
	g.lib.part.Store(10)
	for _, id := range slices.Sorted(keysOf(states)) {
		if len(l.Blocks) >= maxLibrary || ctx.Err() != nil {
			break
		}
		space, name := spaced(id)
		l.Blocks[id] = m.blockLook(space, name, states[id])
	}
	for id := range l.Blocks {
		if l.Blocks[id].K != 3 {
			items[id] = items[id] && true
		}
	}
	for _, id := range slices.Sorted(keysOf(items)) {
		if len(l.Items) >= maxLibrary {
			break
		}
		space, name := spaced(id)
		key := space + "." + strings.ReplaceAll(name, "/", ".")
		title := m.lang["item."+key]
		if title == "" {
			title = m.lang["block."+key]
		}
		if title == "" || !items[id] { // models of parts and states are not things
			continue
		}
		x := itemLook{ID: id, N: title, T: -1, P: -1}
		t, _, chain := m.shape(space + ":item/" + name)
		if v := firstTexture(t, "layer0"); v != "" && !strings.HasPrefix(path.Base(slices.Concat(chain, []string{""})[0]), "template_") {
			x.T = m.tile(v)
		} else if v := m.file(space, "textures/item/"+name+".png"); v != nil {
			x.T = m.tile(space + ":item/" + name)
		}
		if x.T < 0 {
			if b := l.Blocks[id]; b != nil {
				x.B = true
			} else if v := firstTexture(t, "all", "texture", "0", "particle", "side"); v != "" {
				x.T = m.tile(v)
			}
		}
		l.Items = append(l.Items, x)
	}
	for k, v := range m.lang {
		if x, ok := strings.CutPrefix(k, "attribute.name."); ok { // the space is written only by mods
			if space, name, _ := strings.Cut(x, "."); space != "minecraft" && len(m.jars[space]) > 0 {
				l.Traits[space+":"+name] = v
			} else {
				l.Traits["minecraft:"+strings.TrimPrefix(x, "minecraft.")] = v
			}
			continue
		}
		if x, ok := strings.CutPrefix(k, "entity.minecraft.villager."); ok { // "none" is somebody without work
			l.Folk[v] = x
			continue
		}
		p := strings.SplitN(k, ".", 3)
		if len(p) != 3 || strings.Contains(p[2], ".") {
			continue
		}
		switch p[0] {
		case "entity":
			l.Entities[p[1]+":"+p[2]] = v
		case "effect":
			l.Effects[p[1]+":"+p[2]] = v
		case "enchantment":
			l.Enchants[p[1]+":"+p[2]] = v
		case "biome":
			l.Biomes[p[1]+":"+p[2]] = v
		}
	}
	l.Pages = len(m.pages)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	g.lib.part.Store(20)
	if err := keepClothes(jars, dir); err != nil {
		return nil, err
	}
	if err := g.makeCreatures(ctx, m, jars, l, dir); err != nil {
		return nil, err
	}
	if err := g.makeIcons(ctx, m, jars, l, dir); err != nil {
		return nil, err
	}
	g.lib.part.Store(95)
	for i, p := range m.pages {
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, p); err != nil {
			return nil, err
		}
		if err := writePicture(filepath.Join(dir, strconv.Itoa(i)+".png"), &b); err != nil {
			return nil, err
		}
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	json.NewEncoder(z).Encode(l)
	z.Close()
	syscall.Sync() // everything is on the disk before the list says that it is complete
	if err := writeFile(filepath.Join(dir, "library.json.gz"), &b); err != nil {
		return nil, err
	}
	g.srv.thinLibraries(hash)
	log.Printf("%s: library of %d blocks and %d items from %d archives in %s", g.id, len(l.Blocks), len(l.Items), len(jars), time.Since(began).Round(time.Millisecond))
	return l, nil
}

// thinLibraries removes libraries of old sets of mods.
func (s *server) thinLibraries(fresh string) {
	keep := map[string]bool{fresh: true}
	for _, g := range s.allGames() {
		keep[g.libraryHash()] = true
	}
	es, _ := os.ReadDir(filepath.Join(s.assetsDir(), "library"))
	for _, e := range es {
		if !keep[e.Name()] {
			os.RemoveAll(filepath.Join(s.assetsDir(), "library", e.Name()))
		}
	}
}

/* ---- the web interface ---- */

func (s *server) getLibrary(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	if r.URL.Query().Get("state") == "1" {
		g.lib.mu.Lock()
		making := g.lib.job != nil
		g.lib.mu.Unlock()
		reply(w, map[string]any{"making": making, "part": g.lib.part.Load()})
		return
	}
	l, err := g.getLib(r.Context())
	if err != nil {
		gameFail(w, err)
		return
	}
	if r.URL.Query().Get("hash") == l.Hash {
		reply(w, map[string]string{"same": l.Hash})
		return
	}
	w.Header().Set("ETag", `"`+l.Hash+`"`)
	w.Header().Set("Cache-Control", "private, no-cache") // kept by the browser, but asked for every time
	if strings.Contains(r.Header.Get("If-None-Match"), l.Hash) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	b, err := os.ReadFile(filepath.Join(g.libraryDir(l.Hash), "library.json.gz"))
	if err != nil {
		oops(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Encoding", "gzip")
	w.Write(b)
}

var hashForm = regexp.MustCompile(`^[0-9a-f]{20}$`)

func (s *server) getAtlas(w http.ResponseWriter, r *http.Request, _ *Admin) {
	hash, page := r.PathValue("hash"), r.PathValue("page")
	if n, err := strconv.Atoi(strings.TrimPrefix(page, "i")); err != nil || n < 0 || len(page) > 6 || !hashForm.MatchString(hash) {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	b, err := os.ReadFile(filepath.Join(s.assetsDir(), "library", hash, page+".png"))
	if err != nil {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(b)
}

/* ---- pictures of the game itself ---- */

type pictureJob struct {
	Running bool     `json:"running"`
	Version string   `json:"version,omitempty"`
	Done    int64    `json:"done"` // bytes of this version
	Whole   int64    `json:"whole"`
	Error   string   `json:"error,omitempty"`
	Detail  string   `json:"detail,omitempty"`
	Have    []string `json:"have"`
	Need    []string `json:"need"`
}

func (s *server) pictureStatus() pictureJob {
	s.pictureMu.Lock()
	j := s.pictureJob
	s.pictureMu.Unlock()
	j.Have, j.Need = []string{}, []string{}
	for _, g := range s.allGames() {
		mc := g.info().MC
		if list := map[bool]*[]string{true: &j.Have, false: &j.Need}[isFile(s.clientJar(mc))]; mc != "" && !slices.Contains(*list, mc) {
			*list = append(*list, mc)
		}
	}
	return j
}

// fetchPictures downloads programs of the game for players, only because of their pictures and names.
func (s *server) fetchPictures() error {
	s.pictureMu.Lock()
	defer s.pictureMu.Unlock()
	if s.pictureJob.Running {
		return updateFail("pics_busy", nil)
	}
	s.pictureJob = pictureJob{Running: true}
	go func() {
		var failed error
		for _, mc := range s.pictureStatus().Need {
			s.pictureMu.Lock()
			s.pictureJob = pictureJob{Running: true, Version: mc}
			s.pictureMu.Unlock()
			s.hub.broadcast("updates", nil)
			if err := s.fetchClient(s.ctx, mc); err != nil {
				log.Printf("pictures of Minecraft %s: %v", mc, err)
				failed = err
			}
		}
		f := &found{Time: time.Now().UTC()}
		s.pictureMu.Lock()
		s.pictureJob = pictureJob{}
		if failed != nil {
			s.pictureJob.Error, s.pictureJob.Detail = codeOf(failed)
			f.Error, f.Detail = s.pictureJob.Error, s.pictureJob.Detail
		}
		s.pictureMu.Unlock()
		s.db.setJSONOption("check_found_pictures", f)
		s.hub.broadcast("updates", nil)
	}()
	return nil
}

func (s *server) fetchClient(ctx context.Context, mc string) error {
	v, err := s.mojangVersion(ctx, mc)
	if err != nil {
		return err
	}
	if v.Downloads.Client.URL == "" {
		return updateFail("game_list", errors.New(mc))
	}
	if err := os.MkdirAll(s.assetsDir(), 0755); err != nil {
		return err
	}
	step := func(f func(j *pictureJob)) {
		s.pictureMu.Lock()
		f(&s.pictureJob)
		s.pictureMu.Unlock()
	}
	step(func(j *pictureJob) { j.Whole = v.Downloads.Client.Size })
	if err := s.download(ctx, v.Downloads.Client.URL, s.clientJar(mc), "sha1", v.Downloads.Client.SHA1, func(k int64) { step(func(j *pictureJob) { j.Done += k }) }); err != nil {
		return err
	}
	s.haveNames(ctx, mc)
	return nil
}
