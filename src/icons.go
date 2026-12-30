package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Pictures of things as the game shows them in a bag: flat ones from all their layers with colours, others from
// their models, turned and lit as in the game. They are drawn once, when the library is made.

const (
	iconSide = 32
	iconFine = 2 // points inside of one point
	iconRow  = 64
)

type guiPlace struct {
	Rotation, Translation, Scale []float64
}

// iconModel is one thing ready to be drawn.
type iconModel struct {
	quads []quad
	gui   *guiPlace
	front bool // lit from the front, as flat things are
	tints []color.NRGBA
}

type iconMaker struct {
	m     *maker
	lib   *library
	pics  map[string]*image.NRGBA
	eggs  map[string][2]int32
	begin map[string][]byte // files of models, parents are read again and again
	page  *image.NRGBA
	n     int
	keep  func(page int, img *image.NRGBA) error
}

var blockPlace = &guiPlace{Rotation: []float64{30, 225, 0}, Scale: []float64{0.625, 0.625, 0.625}}

func (k *iconMaker) file(id string) []byte {
	if b, ok := k.begin[id]; ok {
		return b
	}
	s, n := spaced(id)
	b := k.m.file(s, "models/"+n+".json")
	if len(k.begin) > 20000 {
		clear(k.begin)
	}
	k.begin[id] = b
	return b
}

func (k *iconMaker) picture(id string) *image.NRGBA {
	if x, ok := k.pics[id]; ok {
		return x
	}
	space, name := spaced(id)
	var out *image.NRGBA
	if b := k.m.file(space, "textures/"+name+".png"); b != nil {
		if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && c.Width <= 2048 && c.Height <= 65536 {
			if x, _, err := image.Decode(bytes.NewReader(b)); err == nil {
				o := x.Bounds()
				w, h := o.Dx(), o.Dy()
				if h > w && h%w == 0 && !strings.HasPrefix(name, "entity/") { // steps of a moving picture
					h = w
				}
				out = image.NewNRGBA(image.Rect(0, 0, w, h))
				for y := range h {
					for a := range w {
						out.SetNRGBA(a, y, color.NRGBAModel.Convert(x.At(o.Min.X+a, o.Min.Y+y)).(color.NRGBA))
					}
				}
			}
		}
	}
	if len(k.pics) > 5000 {
		clear(k.pics)
	}
	k.pics[id] = out
	return out
}

type rawModel struct {
	Parent       string
	Loader       string
	Textures     map[string]any
	Elements     []json.RawMessage
	Display      map[string]json.RawMessage
	GuiLight     string `json:"gui_light"`
	Children     map[string]json.RawMessage
	Parts        map[string]json.RawMessage
	Base         json.RawMessage
	Perspectives map[string]json.RawMessage
	Fluid        string
}

// flatQuads are layers one over another, each in its own colour.
func flatQuads(layers []string) []quad {
	out := []quad{}
	for i, t := range layers {
		if t != "" {
			z := 8 + float64(i)*0.01
			out = append(out, quad{p: [4]vec3{{0, 16, z}, {0, 0, z}, {16, 0, z}, {16, 16, z}}, uv: [4][2]float64{{0, 0}, {0, 16}, {16, 16}, {16, 0}}, tex: t, cull: -1, tint: i})
		}
	}
	return out
}

func (k *iconMaker) byID(id string, over map[string]string, depth int) *iconModel {
	b := k.file(id)
	if b == nil || depth > 8 {
		return nil
	}
	return k.model(b, id, over, depth)
}

// model reads a model with its parents. Nested models of loaders have the same form, only without a file.
func (k *iconMaker) model(b []byte, id string, over map[string]string, depth int) *iconModel {
	textures := map[string]string{}
	for n, v := range over {
		textures[n] = v
	}
	out := &iconModel{}
	var x rawModel
	flat, light := false, ""
	for i := 0; b != nil && i < 20; i++ {
		var y rawModel
		if json.Unmarshal(b, &y) != nil {
			break
		}
		for n, v := range y.Textures {
			t, _ := v.(string)
			if o, ok := v.(map[string]any); ok {
				t, _ = o["sprite"].(string)
			}
			if _, has := textures[n]; !has && t != "" {
				textures[n] = t
			}
		}
		if out.gui == nil && y.Display["gui"] != nil {
			out.gui = &guiPlace{}
			json.Unmarshal(y.Display["gui"], out.gui)
		}
		if light == "" {
			light = y.GuiLight
		}
		if x.Elements == nil && len(y.Elements) > 0 {
			x.Elements = y.Elements
		}
		if x.Loader == "" {
			x.Loader, x.Children, x.Parts, x.Base, x.Perspectives = y.Loader, y.Children, y.Parts, y.Base, y.Perspectives
		}
		if x.Fluid == "" {
			x.Fluid = y.Fluid
		}
		p := strings.TrimPrefix(y.Parent, "minecraft:")
		if p == "item/generated" || p == "builtin/generated" || strings.HasPrefix(p, "item/handheld") {
			flat = true
		}
		if y.Parent == "" {
			break
		}
		b = k.file(y.Parent)
	}
	out.front = light == "front" || flat
	inner := func(raw json.RawMessage) *iconModel {
		var name string
		if json.Unmarshal(raw, &name) == nil {
			return k.byID(name, textures, depth+1)
		}
		if raw == nil || depth > 8 {
			return nil
		}
		return k.model(raw, "", textures, depth+1)
	}
	switch path.Base(strings.ReplaceAll(x.Loader, ":", "/")) {
	case "separate_transforms":
		for _, raw := range []json.RawMessage{x.Perspectives["gui"], x.Base} {
			if y := inner(raw); y != nil && len(y.quads) > 0 {
				if y.gui == nil {
					y.gui = out.gui
				}
				return y
			}
		}
	case "composite":
		for _, group := range []map[string]json.RawMessage{x.Children, x.Parts} {
			for _, n := range sortedOf(group) {
				if y := inner(group[n]); y != nil {
					out.quads = append(out.quads, y.quads...)
					out.front = out.front || y.front
					if out.gui == nil {
						out.gui = y.gui
					}
				}
			}
		}
		if len(out.quads) > 0 {
			return out
		}
	case "fluid_container":
		base := firstTexture(textures, "base")
		if base == "" {
			base = "minecraft:item/bucket"
		}
		out.quads, out.front = flatQuads([]string{base}), true
		if t := k.fluid(x.Fluid); t != "" && strings.Contains(base, "bucket") {
			out.quads = append(out.quads, flatQuads([]string{t + "|bucket"})[0])
		}
		if c := firstTexture(textures, "cover"); c != "" && !strings.Contains(c, "mask") {
			out.quads = append(out.quads, flatQuads([]string{"", c})...)
		}
		for i := range out.quads {
			out.quads[i].tint = -1
		}
		return out
	}
	if len(x.Elements) > 0 {
		out.quads = elementQuads(x.Elements, textures)
		return out
	}
	layers := []string{}
	for i := range 8 {
		t := resolve(textures, "layer"+strconv.Itoa(i))
		if t == "" {
			break
		}
		layers = append(layers, t)
	}
	if len(layers) > 0 {
		out.quads, out.front = flatQuads(layers), true
		return out
	}
	if id != "" {
		out.quads = k.m.modelQuads(id, over, depth)
	}
	return out
}

// fluid finds the picture of a liquid of a mod by the usual names.
func (k *iconMaker) fluid(id string) string {
	space, name := spaced(id)
	for _, n := range []string{"block/%_still", "block/fluid/%_still", "fluid/%_still", "fluid/%", "block/fluid/%", "block/%", "block/fluids/%_still", "block/%/still", "fluid/%/still", "fluids/%_still"} {
		if t := space + ":" + strings.ReplaceAll(n, "%", strings.TrimPrefix(name, "flowing_")); id != "" && k.picture(t) != nil {
			return t
		}
	}
	return ""
}

/* ---- descriptions of things since 1.21.4 ---- */

type itemNode struct {
	Type     string
	Model    json.RawMessage
	Tints    []map[string]any
	Models   []json.RawMessage
	OnFalse  json.RawMessage `json:"on_false"`
	OnTrue   json.RawMessage `json:"on_true"`
	Fallback json.RawMessage
	Cases    []struct{ Model json.RawMessage }
	Entries  []struct{ Model json.RawMessage }
	Base     string
}

func (k *iconMaker) node(raw json.RawMessage, item string, depth int) *iconModel {
	var x itemNode
	if depth > 8 || raw == nil || json.Unmarshal(raw, &x) != nil {
		return nil
	}
	_, kind := spaced(x.Type)
	switch kind {
	case "model":
		var id string
		if json.Unmarshal(x.Model, &id) != nil {
			return nil
		}
		y := k.byID(id, nil, depth)
		if y != nil {
			for _, t := range x.Tints {
				y.tints = append(y.tints, namedTint(t))
			}
		}
		return y
	case "composite":
		var out *iconModel
		for _, m := range x.Models {
			if y := k.node(m, item, depth+1); y != nil && out == nil {
				out = y
			} else if y != nil {
				out.quads = append(out.quads, y.quads...)
			}
		}
		return out
	case "special":
		if y := k.special(item); y != nil {
			if b := k.byID(x.Base, nil, depth); b != nil && b.gui != nil {
				y.gui = b.gui
			}
			return y
		}
		return k.byID(x.Base, nil, depth)
	}
	for _, r := range []json.RawMessage{x.OnFalse, x.Fallback} {
		if y := k.node(r, item, depth+1); y != nil {
			return y
		}
	}
	for _, c := range append(x.Cases, x.Entries...) {
		if y := k.node(c.Model, item, depth+1); y != nil {
			return y
		}
	}
	return k.node(x.OnTrue, item, depth+1)
}

func plainColour(v int64) color.NRGBA {
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

var (
	white      = plainColour(0xffffff)
	grassTint  = plainColour(0x7cbd6b)
	potionTint = plainColour(0x385dc6)
)

func namedTint(t map[string]any) color.NRGBA {
	kind, _ := t["type"].(string)
	_, kind = spaced(kind)
	for _, n := range []string{"value", "default"} {
		if v, ok := t[n].(float64); ok {
			return plainColour(int64(v))
		}
		if l, ok := t[n].([]any); ok && len(l) >= 3 {
			c := [3]float64{}
			for i := range c {
				c[i], _ = l[i].(float64)
			}
			return color.NRGBA{uint8(c[0] * 255), uint8(c[1] * 255), uint8(c[2] * 255), 255}
		}
	}
	switch kind {
	case "grass":
		return grassTint
	case "potion":
		return potionTint
	}
	return white
}

/* ---- things that the game draws by its program ---- */

func cropQuad(tex string, wide, tall, x, y, w, h float64, at [4]float64, z float64, tint int) quad {
	u0, v0, u1, v1 := x*16/wide, y*16/tall, (x+w)*16/wide, (y+h)*16/tall
	return quad{p: [4]vec3{{at[0], at[3], z}, {at[0], at[1], z}, {at[2], at[1], z}, {at[2], at[3], z}}, uv: [4][2]float64{{u0, v0}, {u0, v1}, {u1, v1}, {u1, v0}}, tex: tex, cull: -1, tint: tint}
}

func (k *iconMaker) special(id string) *iconModel {
	space, name := spaced(id)
	tilted := &guiPlace{Rotation: []float64{30, 45, 0}, Scale: []float64{0.625, 0.625, 0.625}}
	out := &iconModel{gui: tilted}
	if parts, _ := programShape(space, name); parts != nil {
		switch {
		case strings.HasSuffix(name, "_bed"):
			for _, q := range parts["part=foot"] {
				for i := range q.p {
					q.p[i][2] -= 16
				}
				out.quads = append(out.quads, q)
			}
			out.quads = append(out.quads, parts["part=head"]...)
			out.gui = &guiPlace{Rotation: []float64{30, 160, 0}, Translation: []float64{2, 3, 0}, Scale: []float64{0.5325, 0.5325, 0.5325}}
		case parts[""] != nil:
			out.quads = parts[""]
			if _, ok := heads[name]; ok {
				out.gui = &guiPlace{Rotation: []float64{30, 45, 0}, Translation: []float64{0, 3, 0}, Scale: []float64{1, 1, 1}}
			}
		}
		if len(out.quads) > 0 && k.picture(out.quads[0].tex) != nil {
			return out
		}
		return nil
	}
	if space != "minecraft" {
		return nil
	}
	same := func(v vec3) vec3 { return v }
	switch {
	case name == "shield":
		t := "minecraft:entity/shield_base_nopattern"
		if k.picture(t) == nil {
			t = "minecraft:entity/shield/shield_base_nopattern"
		}
		return &iconModel{front: true, quads: []quad{cropQuad(t, 64, 64, 1, 1, 12, 22, [4]float64{3.7, 0, 12.3, 16}, 8, -1)}}
	case strings.HasSuffix(name, "_banner"):
		t := "minecraft:entity/banner_base"
		if k.picture(t) == nil {
			t = "minecraft:entity/banner/banner_base"
		}
		c := dyes[strings.TrimSuffix(name, "_banner")]
		return &iconModel{front: true, tints: []color.NRGBA{plainColour(c)}, quads: []quad{cropQuad(t, 64, 64, 46, 2, 2, 42, [4]float64{7.6, 0, 8.4, 15.6}, 7.9, -1), cropQuad(t, 64, 64, 1, 1, 20, 40, [4]float64{4.4, 1, 11.6, 15.4}, 8, 0), cropQuad(t, 64, 64, 2, 44, 20, 2, [4]float64{4.4, 15.2, 11.6, 16}, 8.1, -1)}}
	case name == "conduit":
		out.quads = skinBox("minecraft:entity/conduit/base", vec3{5, 5, 5}, vec3{6, 6, 6}, 0, 0, 32, 16, same)
		out.gui.Scale = []float64{1, 1, 1}
		return out
	case name == "decorated_pot":
		side := "minecraft:entity/decorated_pot/decorated_pot_side"
		for s := 2; s < 6; s++ {
			q := quad{p: boxCorners(vec3{1, 0, 1}, vec3{15, 16, 15}, s), cull: -1, tint: -1, tex: side, uv: cornersUV([4]float64{1, 0, 15, 16}, 0)}
			out.quads = append(out.quads, q)
		}
		base := "minecraft:entity/decorated_pot/decorated_pot_base"
		out.quads = append(out.quads, quad{p: boxCorners(vec3{1, 0, 1}, vec3{15, 16, 15}, 0), cull: -1, tint: -1, tex: base, uv: cornersUV([4]float64{0, 6.5, 7, 13.5}, 0)})
		return out
	}
	return nil
}

/* ---- colours ---- */

var dyes = map[string]int64{"white": 0xf9fffe, "orange": 0xf9801d, "magenta": 0xc74ebd, "light_blue": 0x3ab3da, "yellow": 0xfed83d, "lime": 0x80c71f, "pink": 0xf38baa, "gray": 0x474f52, "light_gray": 0x9d9d97, "cyan": 0x169c9c, "purple": 0x8932b8, "blue": 0x3c44aa, "brown": 0x835432, "green": 0x5e7c16, "red": 0xb02e26, "black": 0x1d1d21}

// dyeIn finds a colour in a name, light_blue before blue.
func dyeIn(name string) string {
	best := ""
	for d := range dyes {
		if len(d) > len(best) && strings.Contains("_"+strings.ReplaceAll(name, "/", "_")+"_", "_"+d+"_") {
			best = d
		}
	}
	return best
}

func (k *iconMaker) grey(tex string) bool {
	x := k.picture(tex)
	if x == nil {
		return false
	}
	for i := 0; i+3 < len(x.Pix); i += 4 {
		if x.Pix[i+3] > 40 && max(x.Pix[i], x.Pix[i+1], x.Pix[i+2])-min(x.Pix[i], x.Pix[i+1], x.Pix[i+2]) > 24 {
			return false
		}
	}
	return true
}

// tint is the colour that the program of the game gives to one layer. Files do not tell it before 1.21.4.
func (k *iconMaker) tint(item string, x *iconModel, q *quad) color.NRGBA {
	if q.tint < 0 {
		return white
	}
	if q.tint < len(x.tints) {
		return x.tints[q.tint]
	}
	space, name := spaced(item)
	_, tex := spaced(q.tex)
	if tex == "item/spawn_egg" || tex == "item/spawn_egg_overlay" {
		if e, ok := k.eggs[item]; ok {
			return plainColour(int64(e[min(q.tint, 1)]))
		}
		return white
	}
	if space == "minecraft" {
		switch {
		case q.tint == 0 && (strings.HasSuffix(name, "potion") || name == "tipped_arrow"):
			return potionTint
		case q.tint == 0 && strings.HasPrefix(name, "leather_"):
			return plainColour(0xa06540)
		case q.tint == 1 && name == "filled_map":
			return plainColour(0x46402e)
		case q.tint == 1 && name == "firework_star":
			return plainColour(0x8a8a8a)
		}
		switch name {
		case "birch_leaves":
			return plainColour(0x80a755)
		case "spruce_leaves":
			return plainColour(0x619961)
		case "lily_pad":
			return plainColour(0x208030)
		}
	}
	switch kind := tintOf(space, name); {
	case kind == "grass":
		return grassTint
	case kind == "leaves", kind == "leaves?" && k.grey(q.tex):
		return plainColour(0x48b518)
	case kind == "water":
		return plainColour(0x3f76e4)
	}
	if d := dyeIn(name); d != "" && dyeIn(path.Base(tex)) == "" && k.grey(q.tex) {
		return plainColour(dyes[d])
	}
	return white
}

/* ---- drawing ---- */

func (g *guiPlace) apply(v vec3, point bool) vec3 {
	if point {
		for i := range v {
			v[i] -= 8
			if len(g.Scale) == 3 {
				v[i] *= g.Scale[i]
			}
		}
	}
	if len(g.Rotation) == 3 {
		for i := 2; i >= 0; i-- {
			v = turnAxis(v, i, g.Rotation[i]*math.Pi/180)
		}
	}
	if point {
		for i := range v {
			if len(g.Translation) == 3 {
				v[i] += g.Translation[i]
			}
			v[i] += 8
		}
	}
	return v
}

// lamp is the light of the game: the upper side is full, the left one darker, the right one the darkest.
func lamp(n vec3) float64 {
	return min(1, max(0.4, n[0]*-0.141+n[1]*0.368+n[2]*1.359))
}

func (k *iconMaker) draw(item string, x *iconModel) *image.NRGBA {
	const side = iconSide * iconFine
	type layer struct {
		q    quad
		z    float64
		tone [3]float64
		pic  *image.NRGBA
		mask *image.NRGBA
	}
	list := []layer{}
	gui := x.gui
	if gui == nil {
		gui = &guiPlace{}
	}
	for _, q := range x.quads {
		name, special, _ := strings.Cut(q.tex, "|")
		l := layer{q: q, pic: k.picture(name)}
		if l.pic == nil {
			continue
		}
		if special == "bucket" {
			l.mask = k.bucketMask()
		}
		a, b := vec3{}, vec3{}
		for i := range 3 {
			a[i], b[i] = q.p[1][i]-q.p[0][i], q.p[2][i]-q.p[1][i]
		}
		n := vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
		light := 1.0
		if d := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2]); d > 0 && !x.front {
			for i := range n {
				n[i] /= d
			}
			n = gui.apply(n, false)
			if n[2] < 0 {
				n = vec3{-n[0], -n[1], -n[2]}
			}
			light = lamp(n)
		}
		c := k.tint(item, x, &q)
		l.tone = [3]float64{float64(c.R) / 255 * light, float64(c.G) / 255 * light, float64(c.B) / 255 * light}
		for i := range l.q.p {
			l.q.p[i] = gui.apply(q.p[i], true)
			l.z += l.q.p[i][2] / 4
		}
		list = append(list, l)
	}
	if len(list) == 0 {
		return nil
	}
	slices.SortStableFunc(list, func(a, b layer) int {
		if a.z < b.z {
			return -1
		} else if a.z > b.z {
			return 1
		}
		return 0
	})
	var sum [side * side][4]float64 // colours multiplied by how much is covered
	depth := [side * side]float64{}
	for i := range depth {
		depth[i] = math.Inf(-1)
	}
	seen := false
	for _, l := range list {
		w, h := l.pic.Rect.Dx(), l.pic.Rect.Dy()
		for _, t := range [2][3]int{{0, 1, 2}, {0, 2, 3}} {
			var px, py, pz [3]float64
			for i, n := range t {
				px[i], py[i], pz[i] = l.q.p[n][0]*side/16, side-l.q.p[n][1]*side/16, l.q.p[n][2]
			}
			area := (px[1]-px[0])*(py[2]-py[0]) - (px[2]-px[0])*(py[1]-py[0])
			if math.Abs(area) < 1e-6 || math.IsNaN(area) {
				continue
			}
			x0, x1 := max(0, int(min(px[0], px[1], px[2]))), min(side-1, int(max(px[0], px[1], px[2])))
			y0, y1 := max(0, int(min(py[0], py[1], py[2]))), min(side-1, int(max(py[0], py[1], py[2])))
			for y := y0; y <= y1; y++ {
				for a := x0; a <= x1; a++ {
					cx, cy := float64(a)+0.5, float64(y)+0.5
					b1 := ((cx-px[0])*(py[2]-py[0]) - (px[2]-px[0])*(cy-py[0])) / area
					b2 := ((px[1]-px[0])*(cy-py[0]) - (cx-px[0])*(py[1]-py[0])) / area
					b0 := 1 - b1 - b2
					// The second triangle leaves out the common edge, so nothing half transparent is drawn twice.
					if b0 < 0 || b1 < 0 || b2 < 0 || t[1] == 2 && b2 == 0 {
						continue
					}
					at := y*side + a
					z := b0*pz[0] + b1*pz[1] + b2*pz[2]
					if z < depth[at]-1e-4 {
						continue
					}
					u := b0*l.q.uv[t[0]][0] + b1*l.q.uv[t[1]][0] + b2*l.q.uv[t[2]][0]
					v := b0*l.q.uv[t[0]][1] + b1*l.q.uv[t[1]][1] + b2*l.q.uv[t[2]][1]
					c := l.pic.NRGBAAt(min(w-1, max(0, int(u*float64(w)/16))), min(h-1, max(0, int(v*float64(h)/16))))
					if l.mask != nil {
						m := l.mask.Rect
						if l.mask.NRGBAAt(min(m.Dx()-1, max(0, int(u*float64(m.Dx())/16))), min(m.Dy()-1, max(0, int(v*float64(m.Dy())/16)))).A == 0 {
							continue
						}
					}
					if c.A < 10 {
						continue
					}
					al := float64(c.A) / 255
					p := &sum[at]
					for i, s := range [3]uint8{c.R, c.G, c.B} {
						p[i] = float64(s)*l.tone[i]*al + p[i]*(1-al)
					}
					p[3] = al + p[3]*(1-al)
					if al > 0.9 {
						depth[at] = z
					}
					seen = true
				}
			}
		}
	}
	if !seen {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, iconSide, iconSide))
	for y := range iconSide {
		for a := range iconSide {
			var c [4]float64
			for i := range iconFine * iconFine {
				p := sum[(y*iconFine+i/iconFine)*side+a*iconFine+i%iconFine]
				for j := range c {
					c[j] += p[j]
				}
			}
			if c[3] > 0 {
				f := func(v float64) uint8 { return uint8(min(255, v/c[3]+0.5)) }
				out.SetNRGBA(a, y, color.NRGBA{f(c[0]), f(c[1]), f(c[2]), uint8(min(255, c[3]*255/(iconFine*iconFine)+0.5))})
			}
		}
	}
	return out
}

// bucketMask is where a bucket of water differs from an empty one.
func (k *iconMaker) bucketMask() *image.NRGBA {
	const id = "|bucket"
	if x, ok := k.pics[id]; ok {
		return x
	}
	a, b := k.picture("minecraft:item/bucket"), k.picture("minecraft:item/water_bucket")
	var out *image.NRGBA
	if a != nil && b != nil && a.Rect == b.Rect {
		out = image.NewNRGBA(a.Rect)
		for i := 0; i < len(a.Pix); i += 4 {
			if !bytes.Equal(a.Pix[i:i+4], b.Pix[i:i+4]) {
				out.Pix[i+3] = 255
			}
		}
	}
	k.pics[id] = out
	return out
}

/* ---- all things ---- */

// look finds what a thing is drawn from.
func (k *iconMaker) look(id string) *iconModel {
	space, name := spaced(id)
	good := func(x *iconModel) bool {
		return x != nil && slices.ContainsFunc(x.quads, func(q quad) bool { t, _, _ := strings.Cut(q.tex, "|"); return k.picture(t) != nil })
	}
	if b := k.m.file(space, "items/"+name+".json"); b != nil {
		var x struct{ Model json.RawMessage }
		if json.Unmarshal(b, &x) == nil {
			if y := k.node(x.Model, id, 0); good(y) {
				return y
			}
		}
	}
	x := k.byID(space+":item/"+name, nil, 0)
	if good(x) {
		return x
	}
	if y := k.special(id); good(y) {
		if x != nil && x.gui != nil && y.gui != nil {
			y.gui = x.gui
		}
		return y
	}
	if t := space + ":item/" + name; k.picture(t) != nil {
		return &iconModel{quads: flatQuads([]string{t}), front: true}
	}
	if b := k.m.file(space, "blockstates/"+name+".json"); b != nil {
		if y := k.byID(firstModel(b), nil, 0); good(y) {
			if y.gui == nil {
				y.gui = blockPlace
			}
			return y
		}
	}
	// Models that only a program of a mod understands have at least pictures.
	t, _, _ := k.m.shape(space + ":item/" + name)
	if b := k.m.file(space, "blockstates/"+name+".json"); b != nil {
		u, _, _ := k.m.shape(firstModel(b))
		for n, v := range u {
			if t[n] == "" {
				t[n] = v
			}
		}
	}
	keys := append([]string{"layer0", "all", "texture", "front", "side", "0", "base", "particle"}, sortedOf(t)...)
	for _, n := range keys {
		v := resolve(t, n)
		if v == "" || k.picture(v) == nil {
			continue
		}
		if _, base := spaced(v); strings.HasPrefix(base, "block/") || strings.HasPrefix(base, "blocks/") {
			y := &iconModel{gui: blockPlace}
			for s := range 6 {
				y.quads = append(y.quads, quad{p: boxCorners(vec3{}, vec3{16, 16, 16}, s), cull: -1, tint: -1, tex: v, uv: cornersUV([4]float64{0, 0, 16, 16}, 0)})
			}
			return y
		}
		return &iconModel{quads: flatQuads([]string{v}), front: true}
	}
	return nil
}

func (k *iconMaker) icon(id string) *image.NRGBA {
	if x := k.look(id); x != nil {
		return k.draw(id, x)
	}
	return nil
}

// put places a picture on the page and returns its number.
func (k *iconMaker) put(img *image.NRGBA) (int, error) {
	at := k.n % (iconRow * iconRow)
	if at == 0 && k.n > 0 {
		if err := k.keep(k.n/(iconRow*iconRow)-1, k.page); err != nil {
			return -1, err
		}
		clear(k.page.Pix)
	}
	x0, y0 := at%iconRow*iconSide, at/iconRow*iconSide
	for y := range iconSide {
		copy(k.page.Pix[k.page.PixOffset(x0, y0+y):], img.Pix[y*img.Stride:(y+1)*img.Stride])
	}
	k.n++
	return k.n - 1, nil
}

// makeIcons draws pictures of all things of the library.
func (g *Game) makeIcons(ctx context.Context, m *maker, jars []jarSource, l *library, dir string) error {
	k := &iconMaker{page: image.NewNRGBA(image.Rect(0, 0, iconRow*iconSide, iconRow*iconSide))}
	k.eggs = g.eggColours(jars, l, filepath.Join(dir, "creatures"))
	k.keep = func(page int, img *image.NRGBA) error {
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil {
			return err
		}
		return writePicture(filepath.Join(dir, "i"+strconv.Itoa(page)+".png"), &b)
	}
	hands := make([]*iconMaker, helpers()) // everyone has own notes, only archives are common
	for i := range hands {
		hands[i] = &iconMaker{m: &maker{jars: m.jars, models: map[string]*model{}, lang: m.lang}, lib: l, eggs: k.eggs, pics: map[string]*image.NRGBA{}, begin: map[string][]byte{}}
	}
	const batch = 2048
	for from := 0; from < len(l.Items); from += batch {
		imgs := make([]*image.NRGBA, min(batch, len(l.Items)-from))
		err := inParallel(ctx, len(imgs), func(t, i int) { imgs[i] = hands[t].icon(l.Items[from+i].ID) })
		if err != nil {
			return err
		}
		for i, img := range imgs {
			if img == nil {
				continue
			}
			n, err := k.put(img)
			if err != nil {
				return err
			}
			l.Items[from+i].P = n
		}
		g.lib.part.Store(int32(50 + 45*(from+len(imgs))/len(l.Items)))
	}
	if k.n > 0 {
		return k.keep((k.n-1)/(iconRow*iconRow), k.page)
	}
	return nil
}

/* ---- eggs of creatures ---- */

var eggWord = regexp.MustCompile(`^[a-z0-9_]{3,60}$`)

// codeSize tells how long an instruction of Java is.
func codeSize(code []byte, at int) int {
	switch op := code[at]; {
	case op == 170 || op == 171:
		p := at + 4 - at%4
		if p+12 > len(code) {
			return len(code)
		}
		r := &byteReader{b: code, at: p + 4}
		a := r.u4()
		if op == 171 {
			return p + 8 + a*8 - at
		}
		return p + 12 + (r.u4()-a+1)*4 - at
	case op == 196:
		if at+1 < len(code) && code[at+1] == 132 {
			return 6
		}
		return 4
	case op == 197:
		return 4
	case op == 185 || op == 186 || op == 200 || op == 201:
		return 5
	case op == 17 || op == 19 || op == 20 || op == 132 || op >= 153 && op <= 168 || op >= 178 && op <= 184 || op == 187 || op == 189 || op == 192 || op == 193 || op == 198 || op == 199:
		return 3
	case op == 16 || op == 18 || op >= 21 && op <= 25 || op >= 54 && op <= 58 || op == 169 || op == 188:
		return 2
	}
	return 1
}

// eggsIn looks for two colours one after another behind the name of an egg, as they are written in programs.
func eggsIn(c *javaClass, out map[string][2]int32) {
	defer func() { recover() }() // a class that is not understood has no eggs
	var pair func(code []byte, depth int, found func(string, *[2]int32))
	pair = func(code []byte, depth int, found func(string, *[2]int32)) {
		var last *int32
		short := func(at int) int { return int(code[at+1])<<8 | int(code[at+2]) }
		for at := 0; at < len(code); {
			var v *int32
			size := codeSize(code, at)
			if size < 1 || at+size > len(code) {
				return
			}
			switch op := code[at]; {
			case op >= 2 && op <= 8:
				n := int32(op) - 3
				v = &n
			case op == 16:
				n := int32(int8(code[at+1]))
				v = &n
			case op == 17:
				n := int32(int16(short(at)))
				v = &n
			case op == 18 || op == 19:
				i := int(code[at+1])
				if op == 19 {
					i = short(at)
				}
				if n, ok := c.pool[i].(int32); ok {
					v = &n
				} else if p, ok := c.pool[i].(poolIndex); ok && p.kind == 8 {
					found(c.utf(int(p.a)), nil)
				}
			case op == 186 && depth == 0:
				p, _ := c.pool[short(at)].(poolIndex)
				if int(p.a) < len(c.bsm) {
					for _, i := range c.bsm[p.a].args {
						if h, ok := c.pool[i].(poolHandle); ok {
							if r := c.ref(int(h.ref)); r.class == c.name {
								if m := c.method(r.name, r.desc); m != nil && m.code != nil {
									pair(m.code, 1, func(s string, p *[2]int32) {
										if p != nil {
											found("", p)
										}
									})
								}
							}
						}
					}
				}
			}
			if v != nil && last != nil && (*v > 255 || *last > 255) {
				found("", &[2]int32{*last & 0xffffff, *v & 0xffffff})
				v = nil
			}
			last = v
			at += size
		}
	}
	for _, m := range c.methods {
		name := ""
		if m.code != nil {
			pair(m.code, 0, func(s string, p *[2]int32) {
				if p == nil {
					if eggWord.MatchString(s) {
						name = s
					}
				} else if name != "" {
					if s := strings.TrimSuffix(name, "_spawn_egg"); out[s] == [2]int32{} {
						out[s] = *p
					}
					name = ""
				}
			})
		}
	}
}

// eggColours are written only in programs. An egg without them gets colours of its creature.
func (g *Game) eggColours(jars []jarSource, l *library, creatures string) map[string][2]int32 {
	eggs := map[string][]string{}
	for _, i := range l.Items {
		if s, n := spaced(i.ID); strings.HasSuffix(n, "_spawn_egg") {
			eggs[s] = append(eggs[s], n)
		}
	}
	out := map[string][2]int32{}
	names := readNames(g.srv.clientNames(g.info().MC))
	var mu sync.Mutex
	inParallel(context.Background(), len(jars), func(_, i int) {
		j := jars[i]
		if j.z == nil {
			return
		}
		spaces, classes := []string{}, []string{}
		for _, n := range j.names() {
			if s, ok := strings.CutPrefix(n, "assets/"); ok {
				if s, _, _ = strings.Cut(s, "/"); eggs[s] != nil && !slices.Contains(spaces, s) {
					spaces = append(spaces, s)
				}
			} else if strings.HasSuffix(n, ".class") && j.name != "minecraft" {
				classes = append(classes, n)
			}
		}
		if len(spaces) == 0 {
			return
		}
		if j.name == "minecraft" {
			classes = []string{"net/minecraft/world/item/Items.class"}
			if h := names.hidden["net/minecraft/world/item/Items"]; h != "" {
				classes = []string{h + ".class"}
			}
		}
		found := map[string][2]int32{}
		for _, n := range classes {
			b := j.read(n)
			if !bytes.Contains(b, []byte("pawnEgg")) && !bytes.Contains(b, []byte("spawn_egg")) {
				continue
			}
			if c, err := readClass(b); err == nil {
				eggsIn(c, found)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		for _, s := range spaces {
			for _, n := range eggs[s] {
				if v, ok := found[strings.TrimSuffix(n, "_spawn_egg")]; ok {
					out[s+":"+n] = v
				}
			}
		}
	})
	for s, l := range eggs {
		for _, n := range l {
			if _, ok := out[s+":"+n]; !ok {
				if v, ok := creatureColours(creatures, s+"+"+strings.TrimSuffix(n, "_spawn_egg")); ok {
					out[s+":"+n] = v
				}
			}
		}
	}
	return out
}

// creatureColours are the usual colour of a creature and one that stands out from it.
func creatureColours(dir, name string) (out [2]int32, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, name+".json"))
	var f figure
	if err != nil || json.Unmarshal(b, &f) != nil || len(f.Pics) == 0 {
		return out, false
	}
	b, err = os.ReadFile(filepath.Join(dir, f.Pics[0]))
	if err != nil {
		return out, false
	}
	x, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return out, false
	}
	counts, o := map[[3]uint8]int{}, x.Bounds()
	for y := o.Min.Y; y < o.Max.Y; y++ {
		for a := o.Min.X; a < o.Max.X; a++ {
			if c := color.NRGBAModel.Convert(x.At(a, y)).(color.NRGBA); c.A > 128 {
				counts[[3]uint8{c.R >> 5, c.G >> 5, c.B >> 5}]++
			}
		}
	}
	pick := func(score func(c [3]uint8, n int) int) (best [3]uint8) {
		most := 0
		for c, n := range counts {
			if s := score(c, n); s > most || s == most && s > 0 && bytes.Compare(c[:], best[:]) < 0 {
				best, most = c, s
			}
		}
		return
	}
	main := pick(func(_ [3]uint8, n int) int { return n })
	other := pick(func(c [3]uint8, n int) int {
		d := 0
		for i := range c {
			d += (int(c[i]) - int(main[i])) * (int(c[i]) - int(main[i]))
		}
		return n * d
	})
	for i, c := range [][3]uint8{main, other} {
		out[i] = int32(c[0])<<21 | int32(c[1])<<13 | int32(c[2])<<5 | 0x101010
	}
	return out, len(counts) > 0
}
