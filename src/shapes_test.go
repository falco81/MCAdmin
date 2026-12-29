package main

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func testZip(t *testing.T, files map[string][]byte) *zip.Reader {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range sortedOf(files) {
		w, _ := z.Create(n)
		w.Write(files[n])
	}
	z.Close()
	r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func testPicture(w, h int) []byte {
	x := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for a := range w {
			x.SetNRGBA(a, y, color.NRGBA{uint8(a), uint8(y), 7, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, x)
	return b.Bytes()
}

func TestShapes(t *testing.T) {
	files := map[string][]byte{}
	for n, s := range map[string]string{
		"blockstates/stairs.json":   `{"variants":{"facing=east":{"model":"m:block/stairs"},"facing=north":[{"model":"m:block/stairs","y":270,"uvlock":true,"weight":2},{"model":"m:block/none"}]}}`,
		"blockstates/fence.json":    `{"multipart":[{"apply":{"model":"m:block/stairs"}},{"when":{"OR":[{"north":"true"},{"south":"true|false"}]},"apply":{"model":"m:block/child"}}]}`,
		"models/block/stairs.json":  `{"textures":{"side":"m:block/small","top":"#side"},"elements":[{"from":[0,0,0],"to":[16,8,16],"faces":{"up":{"texture":"#top"},"north":{"texture":"#side","cullface":"north","tintindex":0,"rotation":90}}}]}`,
		"models/block/child.json":   `{"parent":"m:block/stairs","textures":{"side":"m:block/large"},"elements":[{"from":[7,0,7],"to":[9,16,9],"rotation":{"origin":[8,8,8],"axis":"y","angle":45},"shade":false,"faces":{"south":{"uv":[0,0,2,16],"texture":"#side"}}}]}`,
		"blockstates/machine.json":  `{"variants":{"":{"model":"m:block/machine"}}}`,
		"models/block/machine.json": `{"loader":"neoforge:composite","textures":{"t":"m:block/small"},"children":{"a":{"parent":"m:block/stairs"},"b":{"loader":"neoforge:obj","model":"m:models/block/x.obj","flip_v":true}}}`,
		"models/block/x.obj":        "mtllib x.mtl\nv 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nvt 0 0\nvt 1 0\nvt 1 1\nvt 0 1\nusemtl one\nf 1/1 2/2 3/3 4/4\nf 1/1 2/2 3/3\n",
		"models/block/x.mtl":        "newmtl one\nmap_Kd #t\n",
	} {
		files["assets/m/"+n] = []byte(s)
	}
	files["assets/m/textures/block/small.png"], files["assets/m/textures/block/large.png"] = testPicture(16, 16), testPicture(64, 64)
	files["assets/minecraft/textures/entity/chest/normal.png"] = testPicture(64, 64)
	sh := &shapeShelf{m: &maker{jars: map[string][]jarSource{}, models: map[string]*model{}}, sizes: map[string]image.Image{}}
	sh.m.addJars([]jarSource{{name: "x", z: testZip(t, files)}})
	a := newShapes()
	s := a.block(sh, "m:stairs")
	if s == nil || len(s.V) != 2 || len(s.V[1][1].([]variantLook)) != 1 || s.V[1][1].([]variantLook)[0] != (variantLook{M: 0, Y: 270, L: true, W: 2}) {
		t.Fatalf("stairs: %+v", s)
	}
	if len(a.Models[0]) != 2 {
		t.Fatalf("faces: %v", a.Models[0])
	}
	for _, q := range a.Models[0] {
		if q[1] == 8 && q[4] == 8 { // the top
			if q[21] != -1 || q[22] != -1 {
				t.Errorf("top: %v", q)
			}
		} else if q[21] != 2 || q[22] != 0 || q[12] != 0 || q[13] != 16 { // turned by 90
			t.Errorf("north: %v", q)
		}
	}
	if s = a.block(sh, "m:fence"); len(s.M) != 2 || a.Tiles[1] != "m:block/large|0,0,16,64" {
		t.Errorf("fence: %+v %v", s, a.Tiles)
	}
	if s = a.block(sh, "m:machine"); s == nil || len(a.Models[len(a.Models)-1]) != 4 {
		t.Errorf("machine: %+v", a.Models[len(a.Models)-1])
	}
	if s = a.block(sh, "minecraft:chest"); s == nil || len(s.P) != 1 || s.Turn != "facing" || len(a.Models[len(a.Models)-1]) != 18 {
		t.Fatalf("chest: %+v", s)
	}
	if b := sh.tile("m:block/large|16,32,16,16"); b[0] != 16 || b[1] != 32 || b[4] != 17 {
		t.Errorf("tile: %v", b[:8])
	}
	if b := sh.tile("m:../../x"); b[3] != 0 {
		t.Error("a way out")
	}
	if a.block(sh, "m:nothing") != nil {
		t.Error("nothing has a shape")
	}
}
