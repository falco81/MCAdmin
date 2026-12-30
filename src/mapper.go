package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The map, chunks for the live view and places of things. Everything is read from the files of the world,
// so the running game is not asked. Chunks go to the browser as they lie on the disk and it unpacks and
// draws them itself, so watching costs the server next to nothing.

const mapTile = 512 // blocks in one region

type worldMap struct {
	mu    sync.Mutex
	tiles map[string]*regionScan
	slots chan struct{}

	saved    time.Time // when the watched world was written the last time
	audited  time.Time
	claiming sync.Mutex
}

// box is a chest or a sign found in the files.
type box struct {
	Dim   string  `json:"dim"`
	X     int     `json:"x"`
	H     int     `json:"h"`
	Y     int     `json:"y"`
	ID    string  `json:"id"`
	Name  string  `json:"name,omitempty"`
	Text  string  `json:"text,omitempty"`
	Items []stuff `json:"items,omitempty"`
}

// regionScan is what was found in one region at the time of its file.
type regionScan struct {
	mu   sync.Mutex
	at   time.Time
	hash string // of the library the colours come from
}

func (m *worldMap) forget() {
	m.mu.Lock()
	m.tiles = nil
	m.mu.Unlock()
}

/* ---- dimensions ---- */

// dimensionDirs finds all dimensions of a world that have some regions.
func dimensionDirs(world string) map[string]string {
	out := map[string]string{}
	add := func(id, dir string) {
		if es, err := os.ReadDir(filepath.Join(dir, "region")); err == nil && len(es) > 0 {
			out[id] = dir
		}
	}
	add("minecraft:overworld", world)
	add("minecraft:the_nether", filepath.Join(world, "DIM-1"))
	add("minecraft:the_end", filepath.Join(world, "DIM1"))
	base := filepath.Join(world, "dimensions")
	spaces, _ := os.ReadDir(base)
	for _, s := range spaces {
		root := filepath.Join(base, s.Name())
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if d.Name() == "region" {
				if rel, err := filepath.Rel(root, filepath.Dir(p)); err == nil {
					add(s.Name()+":"+filepath.ToSlash(rel), filepath.Dir(p))
				}
				return filepath.SkipDir
			}
			if slices.Contains([]string{"entities", "poi", "data"}, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		})
	}
	return out
}

func (g *Game) dimension(id string) (string, error) {
	w, err := g.worldDir()
	if err != nil {
		return "", err
	}
	if id == "" {
		id = "minecraft:overworld"
	}
	d := dimensionDirs(w)[id]
	if d == "" {
		return "", &refusal{"no_map", ""}
	}
	return filepath.Join(d, "region"), nil
}

/* ---- the map ---- */

func (s *server) getMap(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	world, err := g.worldDir()
	if err != nil {
		oops(w, err)
		return
	}
	dims := dimensionDirs(world)
	list := slices.SortedFunc(keysOf(dims), func(a, b string) int {
		rank := func(d string) int {
			if i := slices.Index([]string{"minecraft:overworld", "minecraft:the_nether", "minecraft:the_end"}, d); i >= 0 {
				return i
			}
			return 9
		}
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	dim := r.URL.Query().Get("dim")
	if dims[dim] == "" {
		dim = "minecraft:overworld"
	}
	regions := [][3]int64{}
	x0, y0, x1, y1 := 0, 0, 0, 0
	first := true
	for p, t := range regionsIn(filepath.Join(dims[dim], "region")) {
		if dims[dim] == "" {
			break
		}
		regions = append(regions, [3]int64{int64(p.X), int64(p.Z), t.UnixMilli()})
		if first {
			x0, y0, x1, y1, first = p.X, p.Z, p.X, p.Z, false
		}
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Z), max(x1, p.X), max(y1, p.Z)
	}
	reply(w, map[string]any{"ready": len(regions) > 0, "dims": append([]string{}, list...), "dim": dim, "tile": mapTile, "x": x0 * mapTile, "y": y0 * mapTile, "w": (x1 - x0 + 1) * mapTile, "h": (y1 - y0 + 1) * mapTile, "regions": regions})
}

func (g *Game) mapDir(dim string) string {
	return filepath.Join(g.srv.cfg.serverDir(g.id), "map", strings.NewReplacer(":", "_", "/", "_").Replace(dim))
}

// scanned makes sure that the picture and the list of things of a region are as new as its file.
func (g *Game) scanned(ctx context.Context, dim, dir string, p regionPos) (string, error) {
	file := filepath.Join(dir, fmt.Sprintf("r.%d.%d.mca", p.X, p.Z))
	at := modTime(file)
	if at.IsZero() {
		return "", os.ErrNotExist
	}
	lib, err := g.getLib(ctx)
	if err != nil {
		return "", err
	}
	m := &g.maps
	k := dim + strconv.Itoa(p.X) + "," + strconv.Itoa(p.Z)
	m.mu.Lock()
	if m.tiles == nil {
		m.tiles = map[string]*regionScan{}
	}
	if m.slots == nil {
		m.slots = make(chan struct{}, 2)
	}
	t := m.tiles[k]
	if t == nil {
		t = &regionScan{}
		m.tiles[k] = t
	}
	m.mu.Unlock()
	stem := filepath.Join(g.mapDir(dim), fmt.Sprintf("%d.%d", p.X, p.Z))
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.at.IsZero() { // from the time before a restart
		var old struct {
			At   time.Time
			Hash string
		}
		if b, err := os.ReadFile(stem + ".json"); err == nil && json.Unmarshal(b, &old) == nil {
			t.at, t.hash = old.At, old.Hash
		}
	}
	if t.at.Equal(at) && (t.hash == lib.colours() || t.hash == lib.Hash) && isFile(stem+".png") {
		return stem, nil
	}
	select {
	case m.slots <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-m.slots }()
	pic, boxes, err := scanRegion(ctx, dir, p, dim, lib)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(stem), 0755); err != nil {
		return "", err
	}
	var b bytes.Buffer
	(&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, pic)
	if err := writePicture(stem+".png", &b); err != nil {
		return "", err
	}
	j, _ := json.Marshal(map[string]any{"At": at, "Hash": lib.colours(), "Boxes": boxes})
	if err := writePicture(stem+".json", bytes.NewReader(j)); err != nil {
		return "", err
	}
	t.at, t.hash = at, lib.colours()
	return stem, nil
}

func (s *server) getMapTile(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	x, e1 := strconv.Atoi(r.PathValue("x"))
	y, e2 := strconv.Atoi(r.PathValue("y"))
	dim := r.URL.Query().Get("dim")
	dir, err := g.dimension(dim)
	if err != nil || e1 != nil || e2 != nil {
		fail(w, http.StatusNotFound, "no_map")
		return
	}
	stem, err := g.scanned(r.Context(), dim, dir, regionPos{x, y})
	if err != nil {
		if r.Context().Err() == nil && !os.IsNotExist(err) {
			log.Printf("%s: map: %v", g.id, err)
		}
		fail(w, http.StatusNotFound, "no_map")
		return
	}
	b, err := os.ReadFile(stem + ".png")
	if err != nil {
		fail(w, http.StatusNotFound, "no_map")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(b)
}

func parseHex(s string) color.NRGBA {
	r, g, b := rgb(s)
	return color.NRGBA{uint8(r), uint8(g), uint8(b), 255}
}

func shadeOf(c color.NRGBA, k float64) color.NRGBA {
	f := func(v uint8) uint8 { return uint8(max(0, min(255, float64(v)*k))) }
	return color.NRGBA{f(c.R), f(c.G), f(c.B), 255}
}

// scanRegion draws a region from above and collects its chests and signs.
func scanRegion(ctx context.Context, dir string, p regionPos, dim string, lib *library) (*image.NRGBA, []box, error) {
	r, err := openRegion(dir, p)
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()
	pic := image.NewNRGBA(image.Rect(0, 0, mapTile, mapTile))
	heights := make([]int, mapTile*mapTile)
	for i := range heights {
		heights[i] = -1 << 20
	}
	colours := map[string]color.NRGBA{}
	colour := func(name string) color.NRGBA {
		c, ok := colours[name]
		if !ok {
			if b := lib.Blocks[name]; b != nil {
				c = parseHex(b.C)
			} else {
				_, n := spaced(name)
				c = parseHex(guessColour(n))
			}
			colours[name] = c
		}
		return c
	}
	hidden := map[string]bool{}
	see := func(name string) bool { // is there anything to be seen
		h, ok := hidden[name]
		if !ok {
			b := lib.Blocks[name]
			_, n := spaced(name)
			h = name == "" || slices.Contains(invisible, n) || b != nil && b.K == 3
			hidden[name] = h
		}
		return !h
	}
	boxes := []box{}
	for cz := range 32 {
		for cx := range 32 {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			c, err := r.chunk(cx, cz)
			if err != nil || c == nil {
				continue // a chunk that is being written now is drawn the next time
			}
			boxes = append(boxes, boxesOf(c, dim)...)
			list := sectionsOf(c)
			slices.SortFunc(list, func(a, b section) int { return b.y - a.y })
			for z := range 16 {
				for x := range 16 {
					roof := strings.Contains(dim, "nether")
					var liquid string
					top := 0
					for i := range list {
						s := &list[i]
						if roof && s.y > 7 || len(s.names) == 1 && !see(s.names[0]) {
							if len(s.names) == 1 && s.y <= 7 {
								roof = false
							}
							continue
						}
						done := false
						for y := 15; y >= 0; y-- {
							n := s.names[s.index(x, y, z)]
							if !see(n) {
								roof = false
								continue
							}
							if roof {
								continue // through the ceiling to the first cave
							}
							h := s.y*16 + y
							if b := lib.Blocks[n]; n == "minecraft:water" || b != nil && b.K == 4 && n != "minecraft:lava" {
								if liquid == "" {
									liquid, top = n, h
								}
								continue
							}
							px, pz := cx*16+x, cz*16+z
							v := colour(n)
							if liquid != "" {
								deep := min(1, 0.55+float64(top-h)/24)
								w := colour(liquid)
								mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-deep) + float64(b)*deep) }
								v = color.NRGBA{mix(v.R, w.R), mix(v.G, w.G), mix(v.B, w.B), 255}
								h = top
							}
							pic.SetNRGBA(px, pz, v)
							heights[pz*mapTile+px] = h
							done = true
							break
						}
						if done {
							break
						}
					}
				}
			}
		}
	}
	for z := mapTile - 1; z >= 0; z-- { // light comes from the north-west
		for x := mapTile - 1; x >= 0; x-- {
			h := heights[z*mapTile+x]
			if h == -1<<20 {
				continue
			}
			k := 1.0
			up, left := h, h
			if z > 0 && heights[(z-1)*mapTile+x] != -1<<20 {
				up = heights[(z-1)*mapTile+x]
			}
			if x > 0 && heights[z*mapTile+x-1] != -1<<20 {
				left = heights[z*mapTile+x-1]
			}
			if d := 2*h - up - left; d > 0 {
				k = 1.1 + 0.02*float64(min(d, 5))
			} else if d < 0 {
				k = 0.88 - 0.02*float64(min(-d, 8))
			}
			if k != 1 {
				pic.SetNRGBA(x, z, shadeOf(pic.NRGBAAt(x, z), k))
			}
		}
	}
	return pic, boxes, nil
}

func boxesOf(c compound, dim string) []box {
	list, _ := c["block_entities"].([]any)
	if list == nil {
		list, _ = c["TileEntities"].([]any)
	}
	out := []box{}
	for _, v := range list {
		m, _ := v.(compound)
		b := box{Dim: dim, X: int(asInt(m["x"])), H: int(asInt(m["y"])), Y: int(asInt(m["z"])), ID: asText(m["id"]), Name: plainComponent(m["CustomName"])}
		if strings.Contains(b.ID, "sign") {
			if b.Text = signTexts(m); b.Text != "" {
				out = append(out, b)
			}
			continue
		}
		b.Items = stuffList(findItems(m, 0))
		for i := range b.Items {
			b.Items[i].More = "" // long and not needed in lists
		}
		if len(b.Items) > 0 {
			out = append(out, b)
		}
	}
	return out
}

// findItems looks for a list of things in a block of the game or of a mod.
func findItems(v any, deep int) any {
	m, ok := v.(compound)
	if !ok || deep > 3 {
		return nil
	}
	for _, k := range []string{"Items", "items", "Inventory", "inventory", "inv", "ItemHandler", "itemHandler"} {
		if l, ok := m[k].([]any); ok && len(l) > 0 && asText(dig(l[0], "id")) != "" {
			return l
		}
		if x := findItems(m[k], deep+1); x != nil {
			return x
		}
	}
	return nil
}

/* ---- places of things ---- */

func readBoxes(stem string) []box {
	var x struct{ Boxes []box }
	if b, err := os.ReadFile(stem + ".json"); err == nil {
		json.Unmarshal(b, &x)
	}
	return x.Boxes
}

// eachBox goes through all things of the world, or of one dimension.
func (g *Game) eachBox(ctx context.Context, dim string, use func(b box) bool) error {
	world, err := g.worldDir()
	if err != nil {
		return err
	}
	dims := dimensionDirs(world)
	for _, d := range slices.Sorted(keysOf(dims)) {
		if dim != "" && d != dim {
			continue
		}
		dir := filepath.Join(dims[d], "region")
		for p := range regionsIn(dir) {
			stem, err := g.scanned(ctx, d, dir, p)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				continue
			}
			for _, b := range readBoxes(stem) {
				if !use(b) {
					return nil
				}
			}
		}
	}
	return nil
}

func (s *server) getChests(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q := r.URL.Query()
	find := strings.ToLower(strings.TrimSpace(cleanText(q.Get("find"))))
	id, exact := strings.CutPrefix(find, "#")
	var names map[string]string
	if find != "" && !exact {
		names = map[string]string{}
		if l, err := g.getLib(r.Context()); err == nil {
			for _, i := range l.Items {
				names[i.ID] = strings.ToLower(i.N)
			}
		}
	}
	out := []box{}
	err := g.eachBox(r.Context(), q.Get("dim"), func(b box) bool {
		if b.Text != "" {
			return true
		}
		hit := find == "" || !exact && strings.Contains(strings.ToLower(b.Name), find) || slices.ContainsFunc(b.Items, func(x stuff) bool {
			return exact && x.ID == id || !exact && (strings.Contains(x.ID, find) || strings.Contains(names[x.ID], find) || strings.Contains(strings.ToLower(x.Name), find))
		})
		if hit {
			out = append(out, b)
		}
		return len(out) < 3000
	})
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, out)
}

// getFind lists everything with one thing: chests in the files and players who are here.
func (s *server) getFind(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q := r.URL.Query()
	id, text := q.Get("id"), strings.ToLower(cleanText(q.Get("text")))
	if id == "" && text == "" {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	names := map[string]string{}
	if l, err := g.getLib(r.Context()); err == nil && id == "" {
		for _, i := range l.Items {
			names[i.ID] = strings.ToLower(i.N)
		}
	}
	count := func(l []stuff) (n int) {
		for _, x := range l {
			if id != "" && x.ID == id || id == "" && (strings.Contains(x.ID, text) || strings.Contains(names[x.ID], text)) {
				n += x.N
			}
		}
		return
	}
	type hit struct {
		Dim  string `json:"dim"`
		X    int    `json:"x"`
		H    int    `json:"h"`
		Y    int    `json:"y"`
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	chests := []hit{}
	err := g.eachBox(r.Context(), "", func(b box) bool {
		n := count(b.Items)
		if n > 0 || id == "" && (strings.Contains(strings.ToLower(b.Name), text) || strings.Contains(strings.ToLower(b.Text), text)) {
			name := b.Name
			if name == "" {
				if name = shorten(strings.ReplaceAll(b.Text, "\n", " "), 40); name == "" {
					_, name = spaced(b.ID)
					name = strings.ReplaceAll(name, "_", " ")
				}
			}
			chests = append(chests, hit{b.Dim, b.X, b.H, b.Y, name, n})
		}
		return len(chests) < 2000
	})
	if err != nil {
		gameFail(w, err)
		return
	}
	slices.SortFunc(chests, func(a, b hit) int { return b.N - a.N })
	people := []map[string]any{}
	if st := g.now(); st != nil {
		for _, p := range st.Players {
			b, err := g.ask(r.Context(), "inventory", p.ID, p.Name)
			var inv struct{ Items, Ender []stuff }
			if err == nil && json.Unmarshal(b, &inv) == nil {
				if n := count(append(inv.Items, inv.Ender...)); n > 0 {
					people = append(people, map[string]any{"id": p.ID, "name": p.Name, "n": n})
				}
			}
		}
	}
	reply(w, map[string]any{"chests": chests, "players": people})
}

/* ---- chunks for the live view ---- */

const maxChunks = 400

// postChunks sends chunks that have changed since the times the browser knows: for each one its place, time, size and
// kind of compression, then the bytes from the disk.
func (s *server) postChunks(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	var in struct {
		Dim    string
		Chunks [][3]int64
		Save   bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Chunks) > maxChunks {
		fail(w, http.StatusBadRequest, "bad_value")
		return
	}
	if in.Save {
		g.freshen()
	}
	dir, err := g.dimension(in.Dim)
	if err != nil {
		gameFail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	open := map[regionPos]*regionFile{}
	defer func() {
		for _, f := range open {
			if f != nil {
				f.Close()
			}
		}
	}()
	sent := 0
	for _, c := range in.Chunks {
		x, z := int(c[0]), int(c[1])
		p := regionPos{x >> 5, z >> 5}
		f, ok := open[p]
		if !ok {
			f, _ = openRegion(dir, p)
			open[p] = f
		}
		var h [17]byte
		binary.LittleEndian.PutUint32(h[0:], uint32(int32(x)))
		binary.LittleEndian.PutUint32(h[4:], uint32(int32(z)))
		var b []byte
		if f != nil {
			at := f.stamp(x, z)
			if int64(at) == c[2] && at != 0 {
				continue
			}
			if at != 0 {
				kind, raw, err := f.raw(x, z)
				if err != nil {
					continue // it is being written, the browser asks again
				}
				if kind == 4 {
					kind, raw = 0, nil
				}
				h[16], b = kind, raw
			}
			binary.LittleEndian.PutUint32(h[8:], at)
		}
		if sent += len(b); sent > 48<<20 {
			break // the rest goes with the next question
		}
		binary.LittleEndian.PutUint32(h[12:], uint32(len(b)))
		if _, err := w.Write(h[:]); err != nil {
			return
		}
		if _, err := w.Write(b); err != nil {
			return
		}
	}
}

// freshen lets the running game write its changes while somebody watches, not more often than every 20 seconds.
func (g *Game) freshen() {
	g.maps.mu.Lock()
	due := time.Since(g.maps.saved) > 20*time.Second && g.controlled()
	if due {
		g.maps.saved = time.Now()
	}
	g.maps.mu.Unlock()
	if due {
		go func() {
			ctx, cancel := context.WithTimeout(g.srv.ctx, time.Minute)
			defer cancel()
			g.ask(ctx, "quicksave")
		}()
	}
}

/* ---- the editor ---- */

func (s *server) postEdit(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, Dim, ID, Text, More, Name string
		X, H, Y, Slot, N                  int
		S                                 []string
		C                                 [][4]int
		Box                               []int
	}
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil || json.Unmarshal(b, &in) != nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if len(in.Text) > 4000 || len(in.More) > 30000 {
		fail(w, http.StatusBadRequest, "bad_text")
		return
	}
	var args []any
	switch in.Action {
	case "blocks":
		if len(in.C) == 0 || len(in.C) > maxCells {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		j, _ := json.Marshal(map[string]any{"s": in.S, "c": in.C})
		args = []any{"edit", in.Dim, string(j)}
	case "clone":
		if len(in.Box) != 9 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		args = []any{"clone", in.Dim}
		for _, n := range in.Box {
			args = append(args, n)
		}
	case "chestset":
		args = []any{in.Action, in.Dim, in.X, in.H, in.Y, in.Slot, in.ID, in.N, in.More}
	case "signtext":
		args = []any{in.Action, in.Dim, in.X, in.H, in.Y, in.Text}
	case "itemat", "npcat":
		args = []any{in.Action, in.Dim, in.X, in.H, in.Y, in.ID, max(1, in.N)}
	case "npcname":
		args = []any{in.Action, in.ID, cleanText(in.Text)}
	case "npcmove":
		args = []any{in.Action, in.ID, in.Dim, in.X, in.H, in.Y}
	case "npcgone":
		args = []any{in.Action, in.ID}
	case "hurt":
		args = []any{in.Action, in.ID, min(max(1, in.N), 1000)}
	case "dig":
		args = []any{in.Action, in.Dim, in.X, in.H, in.Y}
	case "avatar": // the figure of the administrator who walks in the browser, places come in hundredths
		args = []any{in.Action, a.Name, in.Dim, in.X, in.H, in.Y, in.N}
	case "avatarwear": // what the figure has on and holds: head, chest, legs, feet, hand, the other hand
		if len(in.S) != 6 || slices.ContainsFunc(in.S, func(x string) bool { return x != "" && !thingForm.MatchString(x) }) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		args = []any{in.Action, a.Name, strings.Join(in.S, " , ")}
	case "avatargone":
		args = []any{in.Action, a.Name}
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	v, err := g.ask(r.Context(), args...)
	if err != nil {
		gameFail(w, err)
		return
	}
	if strings.HasPrefix(in.Action, "avatar") || in.Action == "hurt" {
		reply(w, map[string]bool{"ok": true})
		return
	}
	if in.Action == "blocks" || in.Action == "clone" || in.Action == "dig" {
		g.maps.mu.Lock()
		quiet := time.Since(g.maps.audited) < 5*time.Minute
		if !quiet {
			g.maps.audited = time.Now()
		}
		g.maps.mu.Unlock()
		if !quiet { // one record for a while of building
			s.log(a, "edit", "%s: %s", g.info().Name, in.Dim)
		}
	} else {
		s.log(a, "edit", "%s: %s", g.info().Name, shorten(strings.TrimSpace(fmt.Sprintln(args...)), 300))
	}
	reply(w, map[string]any{"ok": true, "result": v})
}

func (s *server) getScene(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q := r.URL.Query()
	b, err := g.ask(r.Context(), "scene", q.Get("dim"), q.Get("x0"), q.Get("y0"), q.Get("x1"), q.Get("y1"))
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, g.withKinds(b))
}

func (s *server) getThing(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q := r.URL.Query()
	what := "chest"
	if strings.HasSuffix(r.URL.Path, "/sign") {
		what = "sign"
	}
	b, err := g.ask(r.Context(), what, q.Get("dim"), q.Get("x"), q.Get("h"), q.Get("y"))
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, b)
}
