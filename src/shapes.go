package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Real shapes of blocks for the walk. Models of the game and of mods are read when a browser meets a block, turned
// into plain rectangles, and their pictures are cut into tiles. Archives stay open for a while, there are hundreds.

type shapeShelf struct {
	mu    sync.Mutex
	hash  string
	m     *maker
	close func()
	timer *time.Timer
	sizes map[string]image.Image
}

// addJars sorts archives by spaces of names.
func (m *maker) addJars(jars []jarSource) {
	for _, j := range jars {
		spaces := map[string]bool{}
		for _, name := range j.names() {
			if x, ok := strings.CutPrefix(name, "assets/"); ok {
				if s, _, ok := strings.Cut(x, "/"); ok && !spaces[s] {
					spaces[s] = true
					m.jars[s] = append(m.jars[s], j)
				}
			}
		}
	}
}

func (g *Game) assetSources(ctx context.Context) ([]jarSource, func(), error) {
	jars, closeAll, err := g.openSources(ctx, "assets/")
	if err != nil {
		return nil, nil, err
	}
	if d := filepath.Join(g.srv.cfg.playDir(g.id), "kubejs"); err == nil {
		if fi, err := os.Stat(filepath.Join(d, "assets")); err == nil && fi.IsDir() {
			jars = append(jars, jarSource{name: "kubejs", dir: d})
		}
	}
	return jars, closeAll, nil
}

// withShelf calls f with open archives. They are closed after three minutes of silence.
func (g *Game) withShelf(ctx context.Context, f func(*shapeShelf)) error {
	sh := &g.shelf
	sh.mu.Lock()
	defer sh.mu.Unlock()
	hash := g.libraryHash()
	if sh.m == nil || sh.hash != hash {
		if sh.m != nil {
			sh.close()
			sh.m = nil
		}
		jars, closeAll, err := g.assetSources(ctx)
		if err != nil {
			return err
		}
		sh.m = &maker{jars: map[string][]jarSource{}, models: map[string]*model{}}
		sh.m.addJars(jars)
		sh.hash, sh.close, sh.sizes = hash, closeAll, map[string]image.Image{}
	}
	if sh.timer != nil {
		sh.timer.Stop()
	}
	sh.timer = time.AfterFunc(3*time.Minute, func() {
		sh.mu.Lock()
		defer sh.mu.Unlock()
		if sh.m != nil {
			sh.close()
			sh.m, sh.sizes = nil, nil
		}
	})
	f(sh)
	return nil
}

type vec3 [3]float64

// quad is one rectangle: corners in sixteenths, places in the picture, the side where a neighbour hides it.
type quad struct {
	p    [4]vec3
	uv   [4][2]float64
	tex  string
	cull int
	tint int
	flat bool // without the shade of its side
}

// Sides in the order of the interface: up, down, north, south, west, east. Corners go from the left upper one down.
var sideNames = map[string]int{"up": 0, "down": 1, "north": 2, "south": 3, "west": 4, "east": 5, "top": 0, "bottom": 1}
var sideCorners = [6][4][3]int{{{0, 1, 0}, {0, 1, 1}, {1, 1, 1}, {1, 1, 0}}, {{0, 0, 1}, {0, 0, 0}, {1, 0, 0}, {1, 0, 1}}, {{1, 1, 0}, {1, 0, 0}, {0, 0, 0}, {0, 1, 0}}, {{0, 1, 1}, {0, 0, 1}, {1, 0, 1}, {1, 1, 1}}, {{0, 1, 0}, {0, 0, 0}, {0, 0, 1}, {0, 1, 1}}, {{1, 1, 1}, {1, 0, 1}, {1, 0, 0}, {1, 1, 0}}}

func turnAxis(v vec3, axis int, angle float64) vec3 {
	s, c := math.Sincos(angle)
	a, b := (axis+1)%3, (axis+2)%3
	x, y := v[a], v[b]
	v[a], v[b] = x*c-y*s, x*s+y*c
	return v
}

func boxCorners(from, to vec3, side int) (p [4]vec3) {
	for i, c := range sideCorners[side] {
		for k := range 3 {
			p[i][k] = from[k]
			if c[k] == 1 {
				p[i][k] = to[k]
			}
		}
	}
	return
}

// usualUV is the part of a picture that a side shows when the model does not say anything.
func usualUV(from, to vec3, side int) [4]float64 {
	switch side {
	case 0:
		return [4]float64{from[0], from[2], to[0], to[2]}
	case 1:
		return [4]float64{from[0], 16 - to[2], to[0], 16 - from[2]}
	case 2:
		return [4]float64{16 - to[0], 16 - to[1], 16 - from[0], 16 - from[1]}
	case 3:
		return [4]float64{from[0], 16 - to[1], to[0], 16 - from[1]}
	case 4:
		return [4]float64{from[2], 16 - to[1], to[2], 16 - from[1]}
	}
	return [4]float64{16 - to[2], 16 - to[1], 16 - from[2], 16 - from[1]}
}

func cornersUV(b [4]float64, turn int) (uv [4][2]float64) {
	for i := range 4 {
		k := (i + turn/90 + 4) % 4
		uv[i] = [2]float64{b[2], b[3]}
		if k == 0 || k == 1 {
			uv[i][0] = b[0]
		}
		if k == 0 || k == 3 {
			uv[i][1] = b[1]
		}
	}
	return
}

type elementTurn struct {
	Origin  []float64
	Axis    string
	Angle   float64
	X, Y, Z float64
	Rescale bool
}

func (t *elementTurn) apply(v vec3) vec3 {
	o := vec3{8, 8, 8}
	if len(t.Origin) == 3 {
		o = vec3(t.Origin)
	}
	for i := range 3 {
		v[i] -= o[i]
	}
	angles := [3]float64{t.X, t.Y, t.Z}
	if i := strings.Index("xyz", t.Axis); t.Axis != "" && i >= 0 {
		angles[i] = t.Angle
	}
	for i, a := range angles {
		if a == 0 {
			continue
		}
		v = turnAxis(v, i, a*math.Pi/180)
		if c := math.Cos(a * math.Pi / 180); t.Rescale && math.Abs(c) > 0.1 {
			v[(i+1)%3] /= math.Abs(c)
			v[(i+2)%3] /= math.Abs(c)
		}
	}
	for i := range 3 {
		v[i] += o[i]
	}
	return v
}

func elementQuads(elements []json.RawMessage, textures map[string]string) []quad {
	out := []quad{}
	for _, raw := range elements {
		var e struct {
			From, To []float64
			Rotation *elementTurn
			Shade    *bool
			Faces    map[string]struct {
				UV        []float64
				Texture   string
				Cullface  string
				Rotation  int
				TintIndex *int
			}
		}
		if json.Unmarshal(raw, &e) != nil || len(e.From) != 3 || len(e.To) != 3 {
			continue
		}
		from, to := vec3(e.From), vec3(e.To)
		for name, f := range e.Faces {
			side, ok := sideNames[name]
			if !ok {
				continue
			}
			q := quad{p: boxCorners(from, to, side), cull: -1, tint: -1, flat: e.Shade != nil && !*e.Shade, tex: f.Texture}
			if strings.HasPrefix(q.tex, "#") {
				q.tex = resolve(textures, q.tex[1:])
			} else if v := resolve(textures, q.tex); v != "" {
				q.tex = v
			}
			if q.tex == "" {
				continue
			}
			if c, ok := sideNames[f.Cullface]; ok {
				q.cull = c
			}
			if f.TintIndex != nil {
				q.tint = *f.TintIndex
			}
			b := usualUV(from, to, side)
			if len(f.UV) == 4 {
				b = [4]float64(f.UV)
			}
			q.uv = cornersUV(b, f.Rotation)
			if e.Rotation != nil {
				for i := range q.p {
					q.p[i] = e.Rotation.apply(q.p[i])
				}
			}
			out = append(out, q)
		}
	}
	return out
}

const maxQuads = 4000

// modelQuads reads one model with everything that it is made from.
func (m *maker) modelQuads(id string, over map[string]string, depth int) []quad {
	if depth > 6 {
		return nil
	}
	space, name := spaced(id)
	var x struct {
		Loader   string
		Model    json.RawMessage
		FlipV    bool `json:"flip_v"`
		Children map[string]json.RawMessage
		Parts    map[string]json.RawMessage
	}
	for at := id; at != "" && x.Loader == ""; { // the loader may be written in a parent
		s, n := spaced(at)
		b := m.file(s, "models/"+n+".json")
		if b == nil || json.Unmarshal(b, &x) != nil {
			break
		}
		y := m.model(at)
		if y == nil || y.Parent == at {
			break
		}
		at = y.Parent
	}
	textures, elements, _ := m.shape(space + ":" + name)
	for k, v := range over {
		textures[k] = v
	}
	kind := path.Base(strings.ReplaceAll(x.Loader, ":", "/"))
	if kind == "obj" {
		var file string
		if json.Unmarshal(x.Model, &file) == nil {
			if q := m.objQuads(file, textures, x.FlipV); len(q) > 0 {
				return q
			}
		}
	}
	out := elementQuads(elements, textures)
	for _, group := range []map[string]json.RawMessage{x.Children, x.Parts} {
		for _, k := range sortedOf(group) {
			out = append(out, m.innerQuads(group[k], textures, depth+1)...)
		}
	}
	return out[:min(len(out), maxQuads)]
}

// innerQuads reads a model that is written inside of another one.
func (m *maker) innerQuads(raw json.RawMessage, textures map[string]string, depth int) []quad {
	var id string
	if json.Unmarshal(raw, &id) == nil {
		return m.modelQuads(id, nil, depth)
	}
	var x struct {
		Parent, Loader string
		Textures       map[string]any
		Elements       []json.RawMessage
		Model          json.RawMessage
		FlipV          bool `json:"flip_v"`
	}
	if json.Unmarshal(raw, &x) != nil {
		return nil
	}
	own := map[string]string{}
	for k, v := range textures {
		own[k] = v
	}
	for k, v := range x.Textures {
		if s, ok := v.(string); ok {
			own[k] = s
		}
	}
	if strings.HasSuffix(x.Loader, ":obj") && json.Unmarshal(x.Model, &id) == nil {
		return m.objQuads(id, own, x.FlipV)
	}
	if len(x.Elements) > 0 {
		return elementQuads(x.Elements, own)
	}
	if x.Parent != "" {
		return m.modelQuads(x.Parent, own, depth)
	}
	if x.Model != nil {
		return m.innerQuads(x.Model, own, depth)
	}
	return nil
}

// objQuads reads the format of Wavefront that some mods use.
func (m *maker) objQuads(file string, textures map[string]string, flip bool) []quad {
	space, name := spaced(file)
	b := m.file(space, name)
	if b == nil {
		return nil
	}
	places, uvs, paint, now := []vec3{}, [][2]float64{}, map[string]string{}, ""
	num := func(l []string, i int) float64 {
		if i >= len(l) {
			return 0
		}
		v, _ := strconv.ParseFloat(l[i], 64)
		return v
	}
	readPaint := func(f string) {
		s, n := space, path.Join(path.Dir(name), f)
		if strings.Contains(f, ":") {
			s, n = spaced(f)
		}
		of := ""
		for _, line := range strings.Split(string(m.file(s, n)), "\n") {
			l := strings.Fields(line)
			if len(l) > 1 && l[0] == "newmtl" {
				of = l[1]
			} else if len(l) > 1 && l[0] == "map_Kd" {
				paint[of] = l[len(l)-1]
			}
		}
	}
	out := []quad{}
	for _, line := range strings.Split(string(b), "\n") {
		l := strings.Fields(line)
		if len(l) < 2 {
			continue
		}
		switch l[0] {
		case "mtllib":
			readPaint(l[1])
		case "usemtl":
			now = l[1]
		case "v":
			places = append(places, vec3{num(l, 1) * 16, num(l, 2) * 16, num(l, 3) * 16})
		case "vt":
			v := num(l, 2)
			if flip {
				v = 1 - v
			}
			uvs = append(uvs, [2]float64{num(l, 1) * 16, v * 16})
		case "f":
			tex := paint[now]
			if tex == "" {
				tex = "#" + now
			}
			if strings.HasPrefix(tex, "#") {
				tex = resolve(textures, tex[1:])
			}
			if tex == "" {
				tex = firstTexture(textures, "all", "texture", "particle")
			}
			ps, us := []vec3{}, [][2]float64{}
			for _, c := range l[1:] {
				n := strings.Split(c, "/")
				pick := func(k, size int) int {
					if k >= len(n) {
						return -1
					}
					i, _ := strconv.Atoi(n[k])
					if i < 0 {
						return size + i
					}
					return i - 1
				}
				i, t := pick(0, len(places)), pick(1, len(uvs))
				if i < 0 || i >= len(places) {
					return nil
				}
				ps = append(ps, places[i])
				if t >= 0 && t < len(uvs) {
					us = append(us, uvs[t])
				} else {
					us = append(us, [2]float64{8, 8})
				}
			}
			for i := 1; i+1 < len(ps) && tex != ""; i += 2 {
				k := min(i+2, len(ps)-1)
				out = append(out, quad{p: [4]vec3{ps[0], ps[i], ps[i+1], ps[k]}, uv: [4][2]float64{us[0], us[i], us[i+1], us[k]}, tex: tex, cull: -1, tint: -1})
			}
			if len(out) >= maxQuads {
				return out
			}
		}
	}
	return out
}

/* ---- blocks that the game draws by its program ---- */

// skinBox makes a box whose sides lie in the picture unfolded, corner after corner as the game does it. `move` brings
// it from the space of the model into sixteenths of the block.
func skinBox(tex string, at, size vec3, u, v, wide, tall float64, move func(vec3) vec3) []quad {
	w, h, d := size[0], size[1], size[2]
	x0, y0, z0, x1, y1, z1 := at[0], at[1], at[2], at[0]+w, at[1]+h, at[2]+d
	c := [8]vec3{{x1, y0, z0}, {x1, y1, z0}, {x0, y1, z0}, {x0, y0, z1}, {x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1}, {x0, y0, z0}}
	out := []quad{}
	for _, f := range []struct {
		n          [4]int
		a, b, e, g float64
	}{
		{[4]int{4, 3, 7, 0}, u + d, v, u + d + w, v + d}, {[4]int{1, 2, 6, 5}, u + d + w, v + d, u + d + 2*w, v},
		{[4]int{7, 3, 6, 2}, u, v + d, u + d, v + d + h}, {[4]int{0, 7, 2, 1}, u + d, v + d, u + d + w, v + d + h},
		{[4]int{4, 0, 1, 5}, u + d + w, v + d, u + 2*d + w, v + d + h}, {[4]int{3, 4, 5, 6}, u + 2*d + w, v + d, u + 2*d + 2*w, v + d + h},
	} {
		k, t := 16/wide, 16/tall
		q := quad{tex: tex, cull: -1, tint: -1, uv: [4][2]float64{{f.e * k, f.b * t}, {f.a * k, f.b * t}, {f.a * k, f.g * t}, {f.e * k, f.g * t}}}
		for i, n := range f.n {
			q.p[i] = move(c[n])
		}
		out = append(out, q)
	}
	return out
}

var heads = map[string][2]string{"skeleton_skull": {"skeleton/skeleton", "32"}, "wither_skeleton_skull": {"skeleton/wither_skeleton", "32"}, "zombie_head": {"zombie/zombie", "64"}, "creeper_head": {"creeper/creeper", "32"}, "piglin_head": {"piglin/piglin", "64"}, "player_head": {"player/wide/steve", "64"}}

// programShape is the shape of chests, beds, signs and heads. It faces south, the interface turns it by the state.
func programShape(space, name string) (parts map[string][]quad, turn string) {
	tex := func(n string) string { return space + ":entity/" + n }
	same := func(v vec3) vec3 { return v }
	chest := func(file string, x, w, lock, thick float64) []quad {
		t := tex("chest/" + file)
		return slices.Concat(skinBox(t, vec3{x, 0, 1}, vec3{w, 10, 14}, 0, 19, 64, 64, same), skinBox(t, vec3{x, 9, 1}, vec3{w, 5, 14}, 0, 0, 64, 64, same), skinBox(t, vec3{lock, 7, 15}, vec3{thick, 4, 1}, 0, 0, 64, 64, same))
	}
	sign := func(wood string, down, back float64, stick bool) []quad {
		t, k := tex("signs/"+wood), 2.0/3
		move := func(v vec3) vec3 { return vec3{8 + v[0]*k, 8 - v[1]*k - down, 8 - v[2]*k - back} }
		l := skinBox(t, vec3{-12, -14, -1}, vec3{24, 12, 2}, 0, 0, 64, 32, move)
		if stick {
			l = append(l, skinBox(t, vec3{-1, -2, -1}, vec3{2, 14, 2}, 0, 14, 64, 32, move)...)
		}
		return l
	}
	switch {
	case space == "minecraft" && (name == "chest" || name == "trapped_chest" || name == "ender_chest" || strings.HasSuffix(name, "copper_chest")):
		kind := map[string]string{"chest": "normal", "trapped_chest": "trapped", "ender_chest": "ender"}[name]
		if kind == "" {
			kind = "copper"
			for _, w := range []string{"exposed", "weathered", "oxidized"} {
				if strings.Contains(name, w) {
					kind = "copper_" + w
				}
			}
		}
		parts = map[string][]quad{"": chest(kind, 1, 14, 7, 2)}
		if name != "ender_chest" {
			parts["type=left"], parts["type=right"] = chest(kind+"_left", 0, 15, 0, 1), chest(kind+"_right", 1, 15, 15, 1)
		}
		return parts, "facing"
	case space == "minecraft" && strings.HasSuffix(name, "_bed"):
		t := tex("bed/" + strings.TrimSuffix(name, "_bed"))
		half := func(v, end float64) []quad {
			lie := func(v vec3) vec3 { return vec3{16 - v[0], 9 - v[2], 16 - v[1]} }
			return slices.Concat(skinBox(t, vec3{}, vec3{16, 16, 6}, 0, v, 64, 64, lie), skinBox(t, vec3{0, 0, end}, vec3{3, 3, 3}, 50, 0, 64, 64, same), skinBox(t, vec3{13, 0, end}, vec3{3, 3, 3}, 50, 6, 64, 64, same))
		}
		return map[string][]quad{"part=head": half(0, 13), "part=foot": half(22, 0)}, "facing"
	case space == "minecraft" && strings.HasSuffix(name, "shulker_box"):
		t := tex("shulker/shulker")
		if c, ok := strings.CutSuffix(name, "_shulker_box"); ok {
			t += "_" + c
		}
		move := func(v vec3) vec3 { return vec3{v[0] + 8, 24 - v[1], 8 - v[2]} }
		return map[string][]quad{"": append(skinBox(t, vec3{-8, 8, -8}, vec3{16, 12, 16}, 0, 0, 64, 64, move), skinBox(t, vec3{-8, 16, -8}, vec3{16, 8, 16}, 0, 28, 64, 64, move)...)}, "up"
	case strings.HasSuffix(name, "_wall_sign") && !strings.HasSuffix(name, "hanging_sign"):
		return map[string][]quad{"": sign(strings.TrimSuffix(name, "_wall_sign"), 5, 7, false)}, "facing"
	case strings.HasSuffix(name, "_sign") && !strings.HasSuffix(name, "hanging_sign"):
		return map[string][]quad{"": sign(strings.TrimSuffix(name, "_sign"), 0, 0, true)}, "rotation"
	case space == "minecraft":
		wall := strings.Contains(name, "_wall_")
		if h, ok := heads[strings.Replace(name, "_wall_", "_", 1)]; ok {
			tall, _ := strconv.ParseFloat(h[1], 64)
			move, turn := func(v vec3) vec3 { return vec3{8 - v[0], -v[1], 8 + v[2]} }, "rotation"
			if wall {
				move, turn = func(v vec3) vec3 { return vec3{8 + v[0], 4 - v[1], 4 - v[2]} }, "facing"
			}
			return map[string][]quad{"": skinBox(tex(h[0]), vec3{-4, -8, -4}, vec3{8, 8, 8}, 0, 0, 64, tall, move)}, turn
		}
	}
	return nil, ""
}

func sortedOf[V any](m map[string]V) []string { return slices.Sorted(keysOf(m)) }

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

/* ---- pictures ---- */

func (sh *shapeShelf) picture(id string) image.Image {
	if x, ok := sh.sizes[id]; ok {
		return x
	}
	space, name := spaced(id)
	var x image.Image
	if b := sh.m.file(space, "textures/"+name+".png"); b != nil {
		if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && c.Width <= 2048 && c.Height <= 65536 {
			x, _, _ = image.Decode(bytes.NewReader(b))
		}
	}
	if len(sh.sizes) > 4000 {
		clear(sh.sizes)
	}
	sh.sizes[id] = x
	return x
}

// fit chooses the tile for a rectangle. Larger pictures are cut, otherwise their details would be lost.
func (sh *shapeShelf) fit(q *quad) string {
	id := q.tex
	if !strings.Contains(id, ":") {
		id = "minecraft:" + id
	}
	x := sh.picture(id)
	if x == nil {
		return ""
	}
	w, h := x.Bounds().Dx(), x.Bounds().Dy()
	if h > w && h%w == 0 && !strings.Contains(id, ":entity/") { // steps of a moving picture
		h = w
	}
	lo, hi := [2]float64{1e9, 1e9}, [2]float64{-1e9, -1e9}
	size := [2]float64{float64(w) / 16, float64(h) / 16}
	for _, c := range q.uv {
		for i := range 2 {
			lo[i], hi[i] = min(lo[i], c[i]*size[i]), max(hi[i], c[i]*size[i])
		}
	}
	if w <= 16 && h <= 16 {
		return id
	}
	for i, side := range []int{w, h} {
		lo[i], hi[i] = math.Floor(lo[i]+0.01), math.Ceil(hi[i]-0.01)
		lo[i] = min(max(0, lo[i]), float64(side-1))
		hi[i] = min(max(lo[i]+1, hi[i]), float64(side))
	}
	a, b := max(16, hi[0]-lo[0]), max(16, hi[1]-lo[1]) // small cuts keep their size
	for i := range q.uv {
		q.uv[i] = [2]float64{(q.uv[i][0]*size[0] - lo[0]) * 16 / a, (q.uv[i][1]*size[1] - lo[1]) * 16 / b}
	}
	return id + "|" + strconv.Itoa(int(lo[0])) + "," + strconv.Itoa(int(lo[1])) + "," + strconv.Itoa(int(a)) + "," + strconv.Itoa(int(b))
}

var tileForm = regexp.MustCompile(`^([a-z0-9_.-]+:[a-zA-Z0-9_./-]+)(?:\|(\d{1,5}),(\d{1,5}),(\d{1,5}),(\d{1,5}))?$`)

// tile cuts a piece of a picture and makes it 16 × 16.
func (sh *shapeShelf) tile(name string) []byte {
	out := make([]byte, 16*16*4)
	p := tileForm.FindStringSubmatch(name)
	if p == nil || strings.Contains(p[1], "..") {
		return out
	}
	x := sh.picture(p[1])
	if x == nil {
		return out
	}
	o := x.Bounds()
	side := min(o.Dx(), o.Dy())
	x0, y0, w, h := 0, 0, side, side
	if p[2] != "" {
		x0, _ = strconv.Atoi(p[2])
		y0, _ = strconv.Atoi(p[3])
		w, _ = strconv.Atoi(p[4])
		h, _ = strconv.Atoi(p[5])
	}
	for y := range 16 {
		for a := range 16 {
			at := image.Pt(o.Min.X+x0+a*w/16, o.Min.Y+y0+y*h/16)
			if !at.In(o) {
				continue
			}
			c := color.NRGBAModel.Convert(x.At(at.X, at.Y)).(color.NRGBA)
			copy(out[(y*16+a)*4:], []byte{c.R, c.G, c.B, c.A})
		}
	}
	return out
}

/* ---- answers ---- */

type shapeAnswer struct {
	Tiles  []string               `json:"tiles"`
	Models [][][]float64          `json:"models"`
	Blocks map[string]*blockShape `json:"blocks"`
	tiles  map[string]int
	models map[string]int
}

type variantLook struct {
	M int  `json:"m"`
	X int  `json:"x,omitempty"`
	Y int  `json:"y,omitempty"`
	L bool `json:"l,omitempty"` // the picture does not turn with the block
	W int  `json:"w,omitempty"`
}

type blockShape struct {
	V    [][2]any `json:"v,omitempty"` // a text with properties and looks
	M    [][2]any `json:"m,omitempty"` // conditions and looks, all that hold are drawn
	P    [][2]any `json:"p,omitempty"` // drawn by the program of the game
	Turn string   `json:"turn,omitempty"`
}

func (a *shapeAnswer) add(sh *shapeShelf, l []quad) int {
	out := [][]float64{}
	round := func(v float64) float64 { return math.Round(v*1000) / 1000 }
	for _, q := range l {
		name := sh.fit(&q)
		if name == "" {
			continue
		}
		n, ok := a.tiles[name]
		if !ok {
			n = len(a.Tiles)
			a.tiles[name] = n
			a.Tiles = append(a.Tiles, name)
		}
		r := make([]float64, 0, 24)
		for i := range 4 {
			r = append(r, round(q.p[i][0]), round(q.p[i][1]), round(q.p[i][2]))
		}
		for i := range 4 {
			r = append(r, round(q.uv[i][0]), round(q.uv[i][1]))
		}
		out = append(out, append(r, float64(n), float64(q.cull), float64(q.tint), b2f(q.flat)))
	}
	if len(out) == 0 {
		return -1
	}
	a.Models = append(a.Models, out)
	return len(a.Models) - 1
}

func (a *shapeAnswer) looks(sh *shapeShelf, raw json.RawMessage) []variantLook {
	type one struct {
		Model        string
		X, Y, Weight int
		UVLock       bool
	}
	var l []one
	if json.Unmarshal(raw, &l) != nil {
		var x one
		if json.Unmarshal(raw, &x) != nil {
			return nil
		}
		l = []one{x}
	}
	out := []variantLook{}
	for _, x := range l[:min(len(l), 16)] {
		if x.Model == "" {
			continue
		}
		n, ok := a.models[x.Model]
		if !ok {
			n = a.add(sh, sh.m.modelQuads(x.Model, nil, 0))
			a.models[x.Model] = n
		}
		if n >= 0 {
			out = append(out, variantLook{M: n, X: x.X, Y: x.Y, L: x.UVLock, W: x.Weight})
		}
	}
	return out
}

func (a *shapeAnswer) block(sh *shapeShelf, id string) *blockShape {
	space, name := spaced(id)
	if parts, turn := programShape(space, name); parts != nil {
		x := &blockShape{Turn: turn}
		for _, k := range sortedOf(parts) {
			if n := a.add(sh, parts[k]); n >= 0 {
				x.P = append(x.P, [2]any{k, n})
			}
		}
		if len(x.P) > 0 {
			return x
		}
	}
	b := sh.m.file(space, "blockstates/"+name+".json")
	var s struct {
		Variants  map[string]json.RawMessage
		Multipart []struct{ When, Apply json.RawMessage }
	}
	if b == nil || json.Unmarshal(b, &s) != nil {
		return nil
	}
	x := &blockShape{}
	for _, k := range sortedOf(s.Variants) {
		if l := a.looks(sh, s.Variants[k]); len(l) > 0 {
			x.V = append(x.V, [2]any{k, l})
		}
	}
	for _, p := range s.Multipart {
		if l := a.looks(sh, p.Apply); len(l) > 0 {
			if p.When == nil {
				p.When = json.RawMessage("null")
			}
			x.M = append(x.M, [2]any{p.When, l})
		}
	}
	if x.V == nil && x.M == nil {
		return nil
	}
	return x
}

func newShapes() *shapeAnswer {
	return &shapeAnswer{Tiles: []string{}, Models: [][][]float64{}, Blocks: map[string]*blockShape{}, tiles: map[string]int{}, models: map[string]int{}}
}

var blockForm = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)

func (s *server) postShapes(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	var in struct{ Blocks, Tiles []string }
	if !readLarge(w, r, &in, 1<<20) {
		return
	}
	if len(in.Blocks) > 300 || len(in.Tiles) > 1024 {
		fail(w, http.StatusBadRequest, "bad_value")
		return
	}
	a, pictures := newShapes(), []byte{}
	err := g.withShelf(r.Context(), func(sh *shapeShelf) {
		for _, id := range in.Blocks {
			if r.Context().Err() == nil && blockForm.MatchString(id) && !strings.Contains(id, "..") {
				a.Blocks[id] = a.block(sh, id)
			}
		}
		for _, n := range in.Tiles {
			pictures = append(pictures, sh.tile(n)...)
		}
	})
	if err != nil {
		gameFail(w, err)
		return
	}
	if len(in.Tiles) > 0 {
		reply(w, map[string]string{"tiles": base64.StdEncoding.EncodeToString(pictures)})
		return
	}
	reply(w, a)
}
