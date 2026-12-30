package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

// Models of creatures: those that programs of the game and of mods build (see classes.go) and those in files of
// GeckoLib. A creature gets a model and a picture by their names, mods do not say anywhere which belong together.

type figureBox struct {
	At   vec3                  `json:"a"`
	Size vec3                  `json:"s"`
	UV   [2]float64            `json:"t"`
	Grow *vec3                 `json:"g,omitempty"`
	Flip bool                  `json:"m,omitempty"`
	Face map[string][4]float64 `json:"f,omitempty"` // own places of sides in the picture
}

type figurePart struct {
	Name  string        `json:"n,omitempty"`
	At    vec3          `json:"p"`
	Turn  *vec3         `json:"r,omitempty"`
	Scale *vec3         `json:"s,omitempty"`
	Boxes []figureBox   `json:"b,omitempty"`
	Kids  []*figurePart `json:"k,omitempty"`
}

type figure struct {
	W     float64       `json:"w"`
	H     float64       `json:"h"`
	Scale float64       `json:"scale"`
	Pics  []string      `json:"pics"` // one over another
	Parts []*figurePart `json:"parts"`
	More  *figure       `json:"more,omitempty"`
}

func partOf(p *modelPart) *figurePart {
	x := &figurePart{Name: p.name, At: p.pose.at}
	if p.pose.turn != (vec3{}) {
		t := p.pose.turn
		x.Turn = &t
	}
	if p.pose.scale != (vec3{1, 1, 1}) && p.pose.scale != (vec3{}) {
		t := p.pose.scale
		x.Scale = &t
	}
	for _, b := range p.box {
		y := figureBox{At: b.at, Size: b.size, UV: [2]float64{b.u, b.v}, Flip: b.mirror}
		if b.grow != (vec3{}) {
			g := b.grow
			y.Grow = &g
		}
		x.Boxes = append(x.Boxes, y)
	}
	for _, k := range p.kids {
		x.Kids = append(x.Kids, partOf(k))
	}
	return x
}

func boxCount(p *modelPart) int {
	n := len(p.box)
	for _, k := range p.kids {
		n += boxCount(k)
	}
	return n
}

func figureOf(l *modelLayer) *figure {
	return &figure{W: float64(l.w), H: float64(l.h), Scale: l.scale, Parts: partOf(l.root).Kids, Pics: []string{}}
}

/* ---- GeckoLib ---- */

// geoFigure turns a model of Bedrock into the same form. There heights go up and all places are of the whole model.
func geoFigure(b []byte) *figure {
	type cube struct {
		Origin, Size    []float64
		Pivot, Rotation []float64
		Inflate         float64
		Mirror          *bool
		UV              json.RawMessage
	}
	var x struct {
		Geometry []struct {
			Description struct {
				W float64 `json:"texture_width"`
				H float64 `json:"texture_height"`
			}
			Bones []struct {
				Name, Parent    string
				Pivot, Rotation []float64
				Mirror          bool
				Cubes           []cube
			}
		} `json:"minecraft:geometry"`
	}
	if json.Unmarshal(b, &x) != nil || len(x.Geometry) == 0 {
		return nil
	}
	three := func(l []float64) (v vec3) { copy(v[:], l); return }
	place := func(l []float64) vec3 { v := three(l); return vec3{v[0], 24 - v[1], v[2]} }
	turn := func(l []float64) *vec3 {
		v := three(l)
		if v == (vec3{}) {
			return nil
		}
		for i := range v {
			v[i] *= math.Pi / 180
		}
		return &v
	}
	minus := func(a, b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
	g := x.Geometry[0]
	f := &figure{W: g.Description.W, H: g.Description.H, Scale: 1, Pics: []string{}}
	if f.W <= 0 || f.H <= 0 {
		return nil
	}
	parts, pivots := map[string]*figurePart{}, map[string]vec3{}
	for _, o := range g.Bones {
		pivots[o.Name] = place(o.Pivot)
		p := &figurePart{Name: o.Name, Turn: turn(o.Rotation)}
		for _, c := range o.Cubes {
			if len(c.Origin) != 3 || len(c.Size) != 3 {
				continue
			}
			from := place(c.Origin)
			from[1] -= c.Size[1]
			b := figureBox{Size: three(c.Size), Flip: o.Mirror}
			if c.Mirror != nil {
				b.Flip = *c.Mirror
			}
			if c.Inflate != 0 {
				b.Grow = &vec3{c.Inflate, c.Inflate, c.Inflate}
			}
			var sides map[string]struct {
				UV   []float64
				Size []float64 `json:"uv_size"`
			}
			var uv []float64
			if json.Unmarshal(c.UV, &uv) == nil && len(uv) >= 2 {
				b.UV = [2]float64{uv[0], uv[1]}
			} else if json.Unmarshal(c.UV, &sides) == nil {
				b.Face = map[string][4]float64{}
				for k, s := range sides {
					if len(s.UV) == 2 && len(s.Size) == 2 {
						b.Face[k] = [4]float64{s.UV[0], s.UV[1], s.Size[0], s.Size[1]}
					}
				}
			}
			if t := turn(c.Rotation); t != nil { // a turned box hangs on its own point
				at := place(c.Pivot)
				b.At = minus(from, at)
				p.Kids = append(p.Kids, &figurePart{At: minus(at, pivots[o.Name]), Turn: t, Boxes: []figureBox{b}})
				continue
			}
			b.At = minus(from, pivots[o.Name])
			p.Boxes = append(p.Boxes, b)
		}
		parts[o.Name] = p
	}
	for _, o := range g.Bones {
		p := parts[o.Name]
		if q := parts[o.Parent]; o.Parent != "" && q != nil && q != p {
			p.At = minus(pivots[o.Name], pivots[o.Parent])
			q.Kids = append(q.Kids, p)
		} else {
			p.At = pivots[o.Name]
			f.Parts = append(f.Parts, p)
		}
	}
	if len(f.Parts) == 0 { // bones that hang on each other
		return nil
	}
	return f
}

/* ---- names ---- */

var idleWords = strings.Fields("model entity geo layer renderer render body default texture textures mob base")

func wordsOf(s string) []string {
	var b strings.Builder
	low := false
	for _, r := range s {
		if unicode.IsUpper(r) && low {
			b.WriteByte(' ')
		}
		low = unicode.IsLower(r) || unicode.IsDigit(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteByte(' ')
		}
	}
	return slices.DeleteFunc(strings.Fields(b.String()), func(w string) bool { return slices.Contains(idleWords, w) })
}

// alike tells how much two names have in common, from 0 to 100.
func alike(a, b []string) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if strings.Join(a, "") == strings.Join(b, "") {
		return 100
	}
	n := 0
	for _, w := range a {
		if slices.Contains(b, w) {
			n++
		}
	}
	return n * 95 / (len(a) + len(b) - n)
}

type usualCreature struct {
	layer string
	pics  string // the first that exists
	scale float64
	more  string // another layer and its pictures
	over  string // pictures drawn over
}

// Creatures of the game whose model or picture has another name than the creature.
var usualCreatures = map[string]usualCreature{
	"cow": {pics: "cow/cow cow/temperate_cow"}, "mooshroom": {layer: "mooshroom cow", pics: "cow/red_mooshroom cow/mooshroom_red"}, "pig": {pics: "pig/pig pig/temperate_pig"}, "chicken": {pics: "chicken chicken/temperate_chicken chicken/chicken"},
	"sheep": {pics: "sheep/sheep", more: "sheep_fur sheep_wool sheep/sheep_fur sheep/sheep_wool"},
	"horse": {pics: "horse/horse_brown", scale: 1.1}, "donkey": {pics: "horse/donkey"}, "mule": {pics: "horse/mule"}, "skeleton_horse": {layer: "skeleton_horse horse", pics: "horse/horse_skeleton"}, "zombie_horse": {layer: "zombie_horse horse", pics: "horse/horse_zombie"},
	"cat": {pics: "cat/tabby cat/cat_tabby", scale: 0.8}, "ocelot": {pics: "cat/ocelot"}, "parrot": {pics: "parrot/parrot_red_blue"}, "rabbit": {pics: "rabbit/brown rabbit/rabbit_brown", scale: 0.6}, "llama": {pics: "llama/creamy llama/llama_creamy"}, "trader_llama": {layer: "trader_llama llama", pics: "llama/creamy llama/llama_creamy"},
	"fox": {pics: "fox/fox"}, "axolotl": {pics: "axolotl/axolotl_lucy"}, "panda": {pics: "panda/panda"}, "polar_bear": {pics: "bear/polarbear", scale: 1.2}, "wolf": {pics: "wolf/wolf"}, "frog": {pics: "frog/temperate_frog frog/frog_temperate"}, "turtle": {pics: "turtle/big_sea_turtle turtle/turtle"},
	"villager": {pics: "villager/villager", scale: 0.9375, over: "villager/type/plains"}, "wandering_trader": {pics: "wandering_trader wandering_trader/wandering_trader", scale: 0.9375},
	"zombie_villager": {pics: "zombie_villager/zombie_villager", over: "zombie_villager/type/plains"}, "husk": {pics: "zombie/husk", scale: 1.0625}, "drowned": {pics: "zombie/drowned", more: "drowned_outer drowned_outer_layer zombie/drowned_outer_layer"}, "giant": {layer: "giant zombie", pics: "zombie/zombie", scale: 6}, "zombie": {pics: "zombie/zombie"},
	"skeleton": {pics: "skeleton/skeleton"}, "stray": {pics: "skeleton/stray", more: "stray_outer_layer skeleton/stray_overlay"}, "wither_skeleton": {pics: "skeleton/wither_skeleton", scale: 1.2}, "bogged": {pics: "skeleton/bogged", more: "bogged_outer_layer skeleton/bogged_overlay"}, "parched": {pics: "skeleton/parched"},
	"cave_spider": {layer: "cave_spider spider", pics: "spider/cave_spider", scale: 0.7}, "spider": {pics: "spider/spider"}, "ghast": {pics: "ghast/ghast", scale: 4.5}, "slime": {pics: "slime/slime", scale: 1.6, more: "slime_outer slime/slime"}, "magma_cube": {pics: "slime/magmacube", scale: 1.6},
	"piglin": {pics: "piglin/piglin"}, "piglin_brute": {layer: "piglin_brute piglin", pics: "piglin/piglin_brute"}, "zombified_piglin": {layer: "zombified_piglin piglin", pics: "piglin/zombified_piglin"}, "hoglin": {pics: "hoglin/hoglin"}, "zoglin": {layer: "zoglin hoglin", pics: "hoglin/zoglin"},
	"pillager": {pics: "illager/pillager", scale: 0.9375}, "vindicator": {pics: "illager/vindicator", scale: 0.9375}, "evoker": {pics: "illager/evoker", scale: 0.9375}, "illusioner": {pics: "illager/illusioner", scale: 0.9375}, "vex": {pics: "illager/vex"}, "ravager": {pics: "illager/ravager"}, "witch": {pics: "witch", scale: 0.9375},
	"guardian": {pics: "guardian"}, "elder_guardian": {layer: "elder_guardian guardian", pics: "guardian_elder", scale: 2.35}, "cod": {pics: "fish/cod"}, "salmon": {pics: "fish/salmon"}, "pufferfish": {layer: "pufferfish_big", pics: "fish/pufferfish"}, "tropical_fish": {layer: "tropical_fish_small", pics: "fish/tropical_a"},
	"wither": {pics: "wither/wither", scale: 2}, "ender_dragon": {pics: "enderdragon/dragon"}, "armor_stand": {pics: "armorstand/wood armorstand/armorstand"}, "strider": {pics: "strider/strider"}, "copper_golem": {pics: "copper_golem/copper_golem"}, "happy_ghast": {pics: "ghast/happy_ghast", scale: 4},
	"iron_golem": {pics: "iron_golem/iron_golem"}, "minecart": {pics: "minecart minecart/minecart"}, "chest_minecart": {layer: "chest_minecart minecart", pics: "minecart minecart/minecart"}, "hopper_minecart": {layer: "hopper_minecart minecart", pics: "minecart minecart/minecart"}, "furnace_minecart": {layer: "furnace_minecart minecart", pics: "minecart minecart/minecart"}, "tnt_minecart": {layer: "tnt_minecart minecart", pics: "minecart minecart/minecart"},
}

/* ---- making them ---- */

type namedModel struct {
	words []string
	path  []string
	layer *modelLayer
	geo   *figure
}

func (n *namedModel) figure() *figure {
	if n.geo != nil {
		c := *n.geo
		return &c
	}
	return figureOf(n.layer)
}

var (
	modelClass = regexp.MustCompile(`(?i)(model|render|layer)[^/]*\.class$`)
	modelInDir = regexp.MustCompile(`(?i)/models?/[^$]+\.class$`)
	entityPic  = regexp.MustCompile(`^assets/([a-z0-9_.-]+)/textures/((?:entity|entities|mob|mobs|models/entity)/[a-z0-9_./-]+)\.png$`)
	folkPic    = regexp.MustCompile(`^entity/(?:zombie_)?villager/(?:type|profession)/[a-z0-9_.-]+$`)
	geoFile    = regexp.MustCompile(`^assets/([a-z0-9_.-]+)/(?:geo|geckolib/models|models/geo|bedrock)/(.+?)(?:\.geo)?\.json$`)
	sidePic    = regexp.MustCompile(`(?i)(eyes?|glow\w*|layer|overlay|saddle|armou?r|emissive|collar|_e|baby|angry|outer|inner|mask|charge\w*|tame|sleep\w*|marking\w*|_n|_s)$`)
)

const layerType = "L" + geom + "builders/LayerDefinition;"

type classShelf struct {
	jars  []jarSource
	names *javaNames
	kept  map[string]*javaClass
}

func (s *classShelf) find(name string) *javaClass {
	c, ok := s.kept[name]
	if !ok {
		c = s.read(name)
		s.kept[name] = c
	}
	return c
}

func (s *classShelf) read(name string) *javaClass {
	if name == "" || strings.HasPrefix(name, "java/") {
		return nil
	}
	try := []string{name}
	if h := s.names.hidden[name]; h != "" {
		try = append(try, h)
	}
	for _, n := range try {
		for _, j := range s.jars {
			if j.z == nil {
				continue
			}
			if b := j.read(n + ".class"); b != nil {
				if c, err := readClass(b); err == nil {
					return c
				}
			}
		}
	}
	return nil
}

// models follows all methods of a class that build a model without needing anything special.
func (s *classShelf) models(c *javaClass, wanted string) (out []*namedModel) {
	for _, m := range c.methods {
		if !m.static || m.code == nil || !strings.HasSuffix(m.desc, ")"+wanted) {
			continue
		}
		types, _ := splitDesc(m.desc)
		if len(types) > 3 {
			continue
		}
		args := make([]any, len(types))
		for i, t := range types {
			args[i] = emptyValue(t)
			if s.names.desc(t) == "L"+geom+"builders/CubeDeformation;" {
				args[i] = vec3{}
			}
		}
		x := &javaRun{find: s.find, names: s.names, steps: 300000}
		v, err := x.call(c, m, args)
		l, ok := v.(*modelLayer)
		if err != nil || !ok || l.w <= 0 || l.h <= 0 || boxCount(l.root) == 0 {
			continue
		}
		words := wordsOf(path.Base(strings.ReplaceAll(c.name, "$", "/")))
		if name := wordsOf(strings.TrimPrefix(m.name, "create")); len(name) > 0 && !strings.Contains(strings.ToLower(m.name), "body") && !strings.HasPrefix(m.name, "m_") && !strings.HasPrefix(m.name, "lambda") {
			words = append(words, name...)
		}
		out = append(out, &namedModel{words: words, layer: l})
	}
	return out
}

// makeCreatures finds models and pictures of all creatures and writes them beside the library.
func (g *Game) makeCreatures(ctx context.Context, m *maker, jars []jarSource, l *library, dir string) error {
	began := time.Now()
	to := filepath.Join(dir, "creatures")
	if err := os.MkdirAll(to, 0755); err != nil {
		return err
	}
	names := readNames(g.srv.clientNames(g.info().MC))
	pics, geos := map[string][]string{}, map[string][]*namedModel{}
	built := map[string][]*namedModel{} // by the space of names
	shelf := &classShelf{names: names, jars: jars, kept: map[string]*javaClass{}}
	usual := &javaRun{find: shelf.find, names: names, steps: 5000000, layers: map[string]*modelLayer{}}
	if c := shelf.find(geom + "LayerDefinitions"); c != nil {
		for _, q := range c.methods {
			if q.static && q.code != nil && names.member(c.name, q.name, q.desc, false) == "createRoots" {
				if _, err := usual.call(c, q, nil); err != nil && len(usual.layers) == 0 { // the end of it is a check that is not followed
					log.Printf("%s: models of the game: %v", g.id, err)
				}
			}
		}
	}
	type found struct {
		mine   []*namedModel
		spaces map[string]bool
		pics   [][2]string
		geos   map[string][]*namedModel
	}
	all := make([]found, len(jars))
	var ready atomic.Int32
	shelves := make([]*classShelf, helpers()) // classes remember values of their fields, so threads do not share them
	for i := range shelves {
		shelves[i] = &classShelf{names: names, jars: jars, kept: map[string]*javaClass{}}
	}
	err := inParallel(ctx, len(jars), func(t, n int) {
		j, x := jars[n], found{spaces: map[string]bool{}, geos: map[string][]*namedModel{}}
		defer func() {
			all[n] = x
			g.lib.part.Store(20 + ready.Add(1)*30/int32(len(jars)))
		}()
		for _, name := range j.names() {
			if p := entityPic.FindStringSubmatch(name); p != nil {
				x.pics = append(x.pics, [2]string{p[1], p[2]})
			} else if p := geoFile.FindStringSubmatch(name); p != nil {
				if f := geoFigure(j.read(name)); f != nil {
					x.geos[p[1]] = append(x.geos[p[1]], &namedModel{words: wordsOf(path.Base(p[2])), path: wordsOf(p[2]), geo: f})
				}
			}
			if v, ok := strings.CutPrefix(name, "assets/"); ok {
				if s, _, ok := strings.Cut(v, "/"); ok {
					x.spaces[s] = true
				}
			}
			if j.name == "minecraft" || j.z == nil || !modelClass.MatchString(name) && !modelInDir.MatchString(name) || strings.HasPrefix(name, "META-INF") {
				continue
			}
			b := j.read(name)
			if !bytes.Contains(b, []byte("LayerDefinition")) || len(x.mine) > 3000 {
				continue
			}
			if c, err := readClass(b); err == nil {
				x.mine = append(x.mine, shelves[t].models(c, layerType)...)
			}
		}
	})
	if err != nil {
		return err
	}
	for _, x := range all { // in the order of archives, so that the result is always the same
		for _, p := range x.pics {
			pics[p[0]] = append(pics[p[0]], p[1])
		}
		for s, l := range x.geos {
			geos[s] = append(geos[s], l...)
		}
		for s := range x.spaces {
			built[s] = append(built[s], x.mine...)
		}
	}
	for space, l := range pics { // clothes of villagers, mods add their own professions
		for _, p := range l {
			if !folkPic.MatchString(p) {
				continue
			}
			if b := m.file(space, "textures/"+p+".png"); b != nil {
				if err := writePicture(filepath.Join(to, pictureFile(space+":"+p)), bytes.NewReader(b)); err != nil {
					return err
				}
			}
		}
	}
	made, missing := 0, []string{}
	for id := range l.Entities {
		space, name := spaced(id)
		f := pickFigure(space, name, usual.layers, built[space], geos[space], pics)
		if f == nil {
			missing = append(missing, id)
			continue
		}
		if err := g.keepFigure(m, f, to, strings.ReplaceAll(id, ":", "+")); err != nil {
			return err
		}
		made++
	}
	log.Printf("%s: models of %d creatures from %d, %d of them of the game, in %s", g.id, made, len(l.Entities), len(usual.layers), time.Since(began).Round(time.Millisecond))
	slices.Sort(missing)
	log.Printf("%s: no model for %s", g.id, strings.Join(missing, " "))
	return ctx.Err()
}

func pickLayer(layers map[string]*modelLayer, names string) *modelLayer {
	for _, n := range strings.Fields(names) {
		if x := layers[n]; x != nil && boxCount(x.root) > 0 {
			return x
		}
	}
	return nil
}

func pickPicture(have []string, names string) string {
	for _, n := range strings.Fields(names) {
		if slices.Contains(have, "entity/"+n) {
			return "entity/" + n
		}
	}
	return ""
}

// guessPicture chooses the picture whose name says the most about the creature.
func guessPicture(have []string, words []string) string {
	best, most := "", 45
	for _, p := range have {
		base, dir := path.Base(p), path.Base(path.Dir(p))
		n := alike(words, wordsOf(base))
		if d := alike(words, wordsOf(dir)); d == 100 {
			n = max(n, 80)
		} else {
			n = max(n, alike(words, wordsOf(dir+"_"+base))-5)
		}
		if sidePic.MatchString(base) && n < 100 {
			n -= 40
		}
		if n > most || n == most && best != "" && (len(p) < len(best) || len(p) == len(best) && p < best) {
			best, most = p, n
		}
	}
	return best
}

func pickFigure(space, name string, layers map[string]*modelLayer, built, geos []*namedModel, pics map[string][]string) *figure {
	words := wordsOf(name)
	if space == "minecraft" {
		u := usualCreatures[name]
		if u.layer == "" {
			u.layer = name
		}
		l := pickLayer(layers, u.layer)
		if l == nil {
			return nil
		}
		f := figureOf(l)
		if u.scale > 0 && l.scale == 1 {
			f.Scale = u.scale
		}
		p := pickPicture(pics[space], u.pics)
		if p == "" {
			p = guessPicture(pics[space], words)
		}
		if p == "" {
			return nil
		}
		f.Pics = append(f.Pics, space+":"+p)
		if p := pickPicture(pics[space], u.over); p != "" {
			f.Pics = append(f.Pics, space+":"+p)
		}
		if p := pickPicture(pics[space], u.more); p != "" {
			if l := pickLayer(layers, u.more); l != nil {
				f.More = figureOf(l)
				f.More.Scale, f.More.Pics = f.Scale, []string{space + ":" + p}
			}
		}
		return f
	}
	p := guessPicture(pics[space], words)
	if p == "" {
		return nil
	}
	var best *namedModel
	most := 49
	for _, l := range [][]*namedModel{geos, built} {
		for _, x := range l {
			if n := max(alike(words, x.words), alike(words, x.path)); n > most {
				best, most = x, n
			}
		}
	}
	var f *figure
	if best != nil {
		f = best.figure()
	} else { // many creatures of mods are those of the game with another picture
		for i := len(words) - 1; i >= 0 && f == nil; i-- {
			if l := pickLayer(layers, words[i]); l != nil {
				f = figureOf(l)
			}
		}
	}
	if f != nil {
		f.Pics = []string{space + ":" + p}
	}
	return f
}

func pictureFile(id string) string {
	return strings.NewReplacer(":", "+", "/", "~").Replace(id) + ".png"
}

func (g *Game) keepFigure(m *maker, f *figure, dir, name string) error {
	keep := func(f *figure) error {
		for i, id := range f.Pics {
			space, p := spaced(id)
			b := m.file(space, "textures/"+p+".png")
			c, _, err := image.DecodeConfig(bytes.NewReader(b))
			if err != nil || c.Width > 4096 || c.Height > 4096 {
				b = nil
			}
			f.Pics[i] = pictureFile(id)
			if file := filepath.Join(dir, f.Pics[i]); b != nil && !isFile(file) {
				if err := writePicture(file, bytes.NewReader(b)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := keep(f); err != nil {
		return err
	}
	if f.More != nil {
		if err := keep(f.More); err != nil {
			return err
		}
	}
	b, err := json.Marshal(f)
	if err != nil {
		return nil // a model with a number that is not a number
	}
	return writePicture(filepath.Join(dir, name+".json"), bytes.NewReader(b))
}

var creatureFile = regexp.MustCompile(`^[a-z0-9_.-]+\+[a-z0-9_.~-]+\.(json|png)$`)

func (s *server) getCreature(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	name := r.PathValue("name")
	l, err := g.getLib(r.Context())
	if err != nil || !creatureFile.MatchString(name) {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	f, err := os.Open(filepath.Join(g.libraryDir(l.Hash), "creatures", name))
	if err != nil {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", map[bool]string{true: "application/json; charset=utf-8", false: "image/png"}[strings.HasSuffix(name, ".json")])
	w.Header().Set("Cache-Control", "private, max-age=3600")
	io.Copy(w, f)
}
