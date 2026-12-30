package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func plainPicture(w, h int, c color.NRGBA, part image.Rectangle) []byte {
	x := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := part.Min.Y; y < part.Max.Y; y++ {
		for a := part.Min.X; a < part.Max.X; a++ {
			x.SetNRGBA(a, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, x)
	return b.Bytes()
}

func TestIcons(t *testing.T) {
	files := map[string][]byte{}
	for n, s := range map[string]string{
		"minecraft/models/block/block.json":             `{"display":{"gui":{"rotation":[30,225,0],"scale":[0.625,0.625,0.625]}}}`,
		"minecraft/models/block/cube_all.json":          `{"parent":"block/block","elements":[{"from":[0,0,0],"to":[16,16,16],"faces":{"up":{"texture":"#all"},"down":{"texture":"#all"},"north":{"texture":"#n"},"south":{"texture":"#all"},"east":{"texture":"#e"},"west":{"texture":"#all"}}}]}`,
		"minecraft/models/item/generated.json":          `{"parent":"builtin/generated","gui_light":"front"}`,
		"minecraft/models/item/lingering_potion.json":   `{"parent":"minecraft:item/generated","textures":{"layer0":"minecraft:item/half","layer1":"minecraft:item/other"}}`,
		"minecraft/models/item/template_spawn_egg.json": `{"parent":"item/generated","textures":{"layer0":"item/spawn_egg","layer1":"item/spawn_egg_overlay"}}`,
		"m/models/item/wolf_spawn_egg.json":             `{"parent":"minecraft:item/template_spawn_egg"}`,
		"m/models/item/machine.json":                    `{"parent":"m:block/machine"}`,
		"m/models/block/machine.json":                   `{"parent":"minecraft:block/cube_all","textures":{"all":"m:block/white","n":"m:block/red","e":"m:block/blue"}}`,
		"m/models/item/black_paint_ball.json":           `{"parent":"item/generated","textures":{"layer0":"m:item/ball"}}`,
		"m/models/item/two.json":                        `{"loader":"neoforge:separate_transforms","base":{"parent":"m:item/nothing"},"perspectives":{"gui":{"parent":"m:item/black_paint_ball"}}}`,
		"m/models/item/oil_bucket.json":                 `{"loader":"neoforge:fluid_container","fluid":"m:oil","textures":{"base":"minecraft:item/bucket"}}`,
		"m/models/item/odd.json":                        `{"loader":"m:own","textures":{"weird":"m:item/ball"}}`,
		"m/items/new.json":                              `{"model":{"type":"minecraft:condition","on_true":{"type":"minecraft:empty"},"on_false":{"type":"minecraft:model","model":"m:item/black_paint_ball","tints":[{"type":"minecraft:constant","value":-16711936}]}}}`,
	} {
		files["assets/"+n] = []byte(s)
	}
	whole, half := image.Rect(0, 0, 16, 16), image.Rect(0, 8, 16, 16)
	w := color.NRGBA{255, 255, 255, 255}
	for n, b := range map[string][]byte{
		"minecraft/textures/item/half": plainPicture(16, 16, w, half), "minecraft/textures/item/other": plainPicture(16, 16, color.NRGBA{200, 100, 50, 255}, image.Rect(0, 0, 16, 4)),
		"minecraft/textures/item/spawn_egg": plainPicture(16, 16, w, whole), "minecraft/textures/item/spawn_egg_overlay": plainPicture(16, 16, w, half),
		"minecraft/textures/item/bucket": plainPicture(16, 16, w, half), "minecraft/textures/item/water_bucket": plainPicture(16, 16, w, whole),
		"m/textures/block/white": plainPicture(16, 16, w, whole), "m/textures/block/red": plainPicture(16, 16, color.NRGBA{255, 0, 0, 255}, whole), "m/textures/block/blue": plainPicture(16, 16, color.NRGBA{0, 0, 255, 255}, whole),
		"m/textures/item/ball": plainPicture(16, 16, w, whole), "m/textures/block/oil_still": plainPicture(16, 64, color.NRGBA{20, 10, 5, 255}, image.Rect(0, 0, 16, 64)),
	} {
		files["assets/"+n+".png"] = b
	}
	m := &maker{jars: map[string][]jarSource{}, models: map[string]*model{}}
	m.addJars([]jarSource{{name: "x", z: testZip(t, files)}})
	k := &iconMaker{m: m, pics: map[string]*image.NRGBA{}, begin: map[string][]byte{}, eggs: map[string][2]int32{"m:wolf_spawn_egg": {0x102030, 0x405060}}}
	at := func(id string, x, y int, want color.NRGBA) {
		t.Helper()
		l := k.look(id)
		if l == nil {
			t.Errorf("%s: no look", id)
			return
		}
		img := k.draw(id, l)
		if img == nil {
			t.Errorf("%s: no picture", id)
			return
		}
		if c := img.NRGBAAt(x, y); c != want {
			t.Errorf("%s %d %d: %v, not %v", id, x, y, c, want)
		}
		if d := os.Getenv("ICON_DIR"); d != "" {
			f, _ := os.Create(filepath.Join(d, id[2:]+".png"))
			png.Encode(f, img)
			f.Close()
		}
	}
	at("minecraft:lingering_potion", 5, 25, potionTint)
	at("minecraft:lingering_potion", 5, 2, color.NRGBA{200, 100, 50, 255})
	at("minecraft:lingering_potion", 5, 12, color.NRGBA{})
	at("m:wolf_spawn_egg", 5, 5, color.NRGBA{0x10, 0x20, 0x30, 255})
	at("m:wolf_spawn_egg", 5, 25, color.NRGBA{0x40, 0x50, 0x60, 255})
	at("m:black_paint_ball", 5, 5, plainColour(dyes["black"]))
	at("m:two", 5, 5, w)
	at("m:new", 5, 5, color.NRGBA{0, 255, 0, 255})
	at("m:oil_bucket", 5, 5, color.NRGBA{20, 10, 5, 255})
	at("m:oil_bucket", 5, 25, w)
	at("m:odd", 5, 5, w)
	at("m:machine", 0, 0, color.NRGBA{})
	at("m:machine", 16, 8, w)
	x := k.draw("m:machine", k.look("m:machine"))
	if l, r := x.NRGBAAt(8, 18), x.NRGBAAt(24, 18); l.B < 150 || l.R != 0 || r.R < 120 || r.B != 0 || l.B <= r.R {
		t.Errorf("sides: %v %v", l, r)
	}
	if k.look("m:nothing") != nil {
		t.Error("something from nothing")
	}
}

func TestDyes(t *testing.T) {
	for n, want := range map[string]string{"light_blue_cable": "light_blue", "blue_cable": "blue", "cable_red": "red", "blackstone": "", "part/cable/red": "red"} {
		if d := dyeIn(n); d != want {
			t.Errorf("%s: %s", n, d)
		}
	}
}

func TestEggColours(t *testing.T) {
	files := compiled(t)
	c, err := readClass(files["mod/Eggs.class"])
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][2]int32{}
	eggsIn(c, out)
	if out["frost_wolf"] != [2]int32{0x123456, 0} || out["fire_cow"] != [2]int32{0xabcdef, 0x00ff00} || out["third"] != [2]int32{70000, 200} || len(out) != 3 {
		t.Errorf("%x", out)
	}
}

func BenchmarkIcon(b *testing.B) {
	tex := &iconMaker{pics: map[string]*image.NRGBA{"m:a": image.NewNRGBA(image.Rect(0, 0, 16, 16))}, m: &maker{jars: map[string][]jarSource{}}}
	for i := range tex.pics["m:a"].Pix {
		tex.pics["m:a"].Pix[i] = 255
	}
	x := &iconModel{gui: blockPlace}
	for s := range 6 {
		x.quads = append(x.quads, quad{p: boxCorners(vec3{}, vec3{16, 16, 16}, s), tint: -1, tex: "m:a", uv: cornersUV([4]float64{0, 0, 16, 16}, 0)})
	}
	for range b.N {
		tex.draw("m:x", x)
	}
}
