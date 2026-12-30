package main

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Stand-ins for classes of the game: they have the same names and do nothing, the reader must do their work.
var javaStubs = map[string]string{
	"net/minecraft/client/model/geom/PartPose.java": `package net.minecraft.client.model.geom; public class PartPose { public static final PartPose ZERO = null;
		public static PartPose offset(float x, float y, float z) { return null; } public static PartPose rotation(float x, float y, float z) { return null; } public static PartPose offsetAndRotation(float x, float y, float z, float a, float b, float c) { return null; } }`,
	"net/minecraft/client/model/geom/ModelLayerLocation.java":       `package net.minecraft.client.model.geom; public class ModelLayerLocation {}`,
	"net/minecraft/client/model/geom/ModelLayers.java":              `package net.minecraft.client.model.geom; public class ModelLayers { public static final ModelLayerLocation COW = null, ZOMBIE = null; }`,
	"net/minecraft/client/model/geom/builders/CubeDeformation.java": `package net.minecraft.client.model.geom.builders; public class CubeDeformation { public static final CubeDeformation NONE = null; public CubeDeformation(float a) {} public CubeDeformation extend(float a) { return null; } }`,
	"net/minecraft/client/model/geom/builders/CubeListBuilder.java": `package net.minecraft.client.model.geom.builders; public class CubeListBuilder { public static CubeListBuilder create() { return null; } public CubeListBuilder texOffs(int u, int v) { return null; } public CubeListBuilder mirror() { return null; } public CubeListBuilder mirror(boolean b) { return null; }
		public CubeListBuilder addBox(float x, float y, float z, float w, float h, float d) { return null; } public CubeListBuilder addBox(float x, float y, float z, float w, float h, float d, CubeDeformation g) { return null; } public CubeListBuilder addBox(String n, float x, float y, float z, int w, int h, int d, int u, int v) { return null; } }`,
	"net/minecraft/client/model/geom/builders/PartDefinition.java":  `package net.minecraft.client.model.geom.builders; import net.minecraft.client.model.geom.PartPose; public class PartDefinition { public PartDefinition addOrReplaceChild(String n, CubeListBuilder c, PartPose p) { return null; } public PartDefinition getChild(String n) { return null; } }`,
	"net/minecraft/client/model/geom/builders/MeshDefinition.java":  `package net.minecraft.client.model.geom.builders; public class MeshDefinition { public PartDefinition getRoot() { return null; } }`,
	"net/minecraft/client/model/geom/builders/LayerDefinition.java": `package net.minecraft.client.model.geom.builders; public class LayerDefinition { public static LayerDefinition create(MeshDefinition m, int w, int h) { return null; } }`,
	"net/minecraft/client/model/CowModel.java": `package net.minecraft.client.model; import net.minecraft.client.model.geom.*; import net.minecraft.client.model.geom.builders.*;
		public class CowModel { public static MeshDefinition legs(int n, CubeDeformation g) { MeshDefinition m = new MeshDefinition(); PartDefinition r = m.getRoot();
		for (int i = 0; i < 4; i++) { float x = i % 2 == 0 ? -4.0F : 4.0F; r.addOrReplaceChild("leg" + i, CubeListBuilder.create().texOffs(0, 16).mirror(i > 1).addBox(-2.0F, 0.0F, -2.0F, 4.0F, n, 4.0F, g), PartPose.offset(x, 24 - n, (float) Math.cos(i * Math.PI) * 6)); } return m; }
		public static LayerDefinition createBodyLayer() { MeshDefinition m = legs(12, CubeDeformation.NONE); PartDefinition r = m.getRoot();
		r.addOrReplaceChild("head", CubeListBuilder.create().texOffs(0, 0).addBox(-4, -4, -6, 8, 8, 6).texOffs(22, 0).addBox("horn", -5, -5, -4, 1, 3, 1, 22, 1), PartPose.offset(0, 4, -8));
		r.addOrReplaceChild("body", CubeListBuilder.create().texOffs(18, 4).addBox(-6, -10, -7, 12, 18, 10, new CubeDeformation(0.25F).extend(0.25F)), PartPose.offsetAndRotation(0, 5, 2, (float) (Math.PI / 2), 0, 0)).addOrReplaceChild("tail", CubeListBuilder.create().addBox(0, 0, 0, 1, 1, 1), PartPose.ZERO);
		return LayerDefinition.create(m, 64, 32); } }`,
	"net/minecraft/client/model/geom/LayerDefinitions.java": `package net.minecraft.client.model.geom; import java.util.*; import net.minecraft.client.model.*; import net.minecraft.client.model.geom.builders.*;
		public class LayerDefinitions { public static Map<ModelLayerLocation, LayerDefinition> createRoots() { Map<ModelLayerLocation, LayerDefinition> b = new HashMap<>(); LayerDefinition c = CowModel.createBodyLayer(); b.put(ModelLayers.COW, c); for (String s : List.of("a", "b")) b.put(null, c); b.put(ModelLayers.ZOMBIE, LayerDefinition.create(CowModel.legs(6, CubeDeformation.NONE), 64, 64)); return b; } }`,
	"mod/Eggs.java": `package mod; import java.util.function.*; public class Eggs { static Object egg(Object kind, int a, int b) { return null; } static Object put(String n, Supplier<Object> s) { return null; }
		static final Object A = put("frost_wolf_spawn_egg", () -> egg(null, 0x123456, 0)), B = put("fire_cow", () -> egg("x", 0xffabcdef, 0x00ff00)), C = egg("third_spawn_egg", 70000, 200); static int other(int x) { switch (x) { case 1: return 5; case 900: return 7; default: return 100000; } } }`,
	"mod/FrostWolfModel.java": `package mod; import net.minecraft.client.model.*; import net.minecraft.client.model.geom.*; import net.minecraft.client.model.geom.builders.*;
		public class FrostWolfModel { private static final int LEG = 5 + "abc".length(); public static LayerDefinition createBodyLayer(CubeDeformation g) { MeshDefinition m = CowModel.legs(8, g); m.getRoot().getChild("leg0").addOrReplaceChild("claw", CubeListBuilder.create().texOffs(1, 2).addBox(0, 0, 0, 1, 1, 1, g), PartPose.offset(0, 8, 0)); switch (LEG) { case 1: return null; default: return LayerDefinition.create(m, 32, 32); } }
		public static LayerDefinition endless() { while (true) { Math.abs(1); } } }`,
}

func compiled(t *testing.T) map[string][]byte {
	t.Helper()
	javac, err := exec.LookPath("javac")
	if err != nil {
		t.Skip("no compiler of Java here")
	}
	dir := t.TempDir()
	args := []string{"-d", filepath.Join(dir, "out"), "--release", "17"}
	for n, s := range javaStubs {
		f := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(f), 0755)
		os.WriteFile(f, []byte(s), 0644)
		args = append(args, f)
	}
	if out, err := exec.Command(javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	files := map[string][]byte{}
	for n := range javaStubs {
		n = strings.TrimSuffix(n, ".java") + ".class"
		if files[n], err = os.ReadFile(filepath.Join(dir, "out", n)); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func TestModelsFromPrograms(t *testing.T) {
	files := compiled(t)
	names := &javaNames{real: map[string]string{}, hidden: map[string]string{}, members: map[string]string{}}
	s := &classShelf{names: names, jars: []jarSource{{name: "minecraft", z: testZip(t, files)}}, kept: map[string]*javaClass{}}
	x := &javaRun{find: s.find, names: names, steps: 100000, layers: map[string]*modelLayer{}}
	c := s.find(geom + "LayerDefinitions")
	if c == nil {
		t.Fatal("no class")
	}
	for _, m := range c.methods {
		if m.name == "createRoots" {
			if _, err := x.call(c, m, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	cow := x.layers["cow"]
	if cow == nil || cow.w != 64 || cow.h != 32 || x.layers["zombie"] == nil || x.layers["zombie"].h != 64 {
		t.Fatalf("layers: %+v", x.layers)
	}
	f := figureOf(cow)
	if len(f.Parts) != 6 || f.Parts[1].Name != "leg1" || f.Parts[1].At != (vec3{4, 12, -6}) || f.Parts[0].Boxes[0].Flip || !f.Parts[2].Boxes[0].Flip || f.Parts[0].Boxes[0].Size != (vec3{4, 12, 4}) || f.Parts[0].Boxes[0].UV != [2]float64{0, 16} {
		t.Errorf("legs: %+v %+v", f.Parts[1], f.Parts[0].Boxes)
	}
	if h := f.Parts[4]; h.Name != "head" || len(h.Boxes) != 2 || h.Boxes[1].UV != [2]float64{22, 1} || h.Boxes[1].Size != (vec3{1, 3, 1}) {
		t.Errorf("head: %+v", h)
	}
	if b := f.Parts[5]; math.Abs(b.Turn[0]-math.Pi/2) > 1e-6 || b.Boxes[0].Grow[1] != 0.5 || len(b.Kids) != 1 {
		t.Errorf("body: %+v", b)
	}
	wolf := s.models(s.find("mod/FrostWolfModel"), layerType)
	if len(wolf) != 1 || wolf[0].layer.w != 32 || boxCount(wolf[0].layer.root) != 5 || strings.Join(wolf[0].words, " ") != "frost wolf" {
		t.Fatalf("wolf: %+v", wolf)
	}
	pics := map[string][]string{"m": {"entity/frost_wolf_eyes", "entity/wolf/frost_wolf", "entity/other", "entity/fire_cow"}, "minecraft": {"entity/cow/cow"}}
	if f := pickFigure("m", "frost_wolf", x.layers, wolf, nil, pics); f == nil || f.W != 32 || f.Pics[0] != "m:entity/wolf/frost_wolf" {
		t.Errorf("wolf: %+v", f)
	}
	if f := pickFigure("m", "fire_cow", x.layers, wolf, nil, pics); f == nil || f.W != 64 || f.Pics[0] != "m:entity/fire_cow" {
		t.Errorf("cow of a mod: %+v", f)
	}
	if f := pickFigure("m", "strange_thing", x.layers, wolf, nil, pics); f != nil {
		t.Errorf("a strange thing: %+v", f)
	}
	if f := pickFigure("minecraft", "cow", x.layers, nil, nil, pics); f == nil || f.Pics[0] != "minecraft:entity/cow/cow" {
		t.Errorf("cow: %+v", f)
	}
}

func TestHiddenNames(t *testing.T) {
	file := filepath.Join(t.TempDir(), "names")
	os.WriteFile(file, []byte("# list\nnet.minecraft.client.model.geom.builders.CubeListBuilder -> abc:\n    int xTexOffs -> a\n    10:12:net.minecraft.client.model.geom.builders.CubeListBuilder texOffs(int,int) -> a\n    13:13:net.minecraft.client.model.geom.builders.CubeListBuilder create() -> a\n    1:1:void x(float[],net.minecraft.client.Minecraft) -> b\nnet.minecraft.client.Minecraft -> xyz:\n    1:1:void run() -> a\n"), 0644)
	n := readNames(file)
	if n.class("abc") != geom+"builders/CubeListBuilder" || n.member("abc", "a", "(II)Labc;", false) != "texOffs" || n.member("abc", "a", "()Labc;", false) != "create" || n.member("abc", "a", "I", true) != "xTexOffs" || n.member("abc", "b", "([FLxyz;)V", false) != "x" || n.member("xyz", "a", "()V", false) != "a" {
		t.Errorf("names: %+v", n)
	}
	if d := n.desc("(ILabc;)Lxyz;"); d != "(IL"+geom+"builders/CubeListBuilder;)Lnet/minecraft/client/Minecraft;" {
		t.Error(d)
	}
}

func TestGeckoModels(t *testing.T) {
	f := geoFigure([]byte(`{"minecraft:geometry":[{"description":{"texture_width":64,"texture_height":32},"bones":[{"name":"root","pivot":[0,0,0]},{"name":"head","parent":"root","pivot":[0,20,-2],"rotation":[90,0,0],"cubes":[{"origin":[-4,20,-6],"size":[8,8,8],"uv":[3,4],"inflate":0.5},{"origin":[0,20,0],"size":[1,2,3],"pivot":[0,21,0],"rotation":[0,45,0],"uv":{"north":{"uv":[1,2],"uv_size":[3,-4]}}}]}]}]}`))
	if f == nil || len(f.Parts) != 1 || f.Parts[0].At != (vec3{0, 24, 0}) {
		t.Fatalf("%+v", f)
	}
	h := f.Parts[0].Kids[0]
	if h.At != (vec3{0, -20, -2}) || math.Abs(h.Turn[0]-math.Pi/2) > 1e-9 || h.Boxes[0].At != (vec3{-4, -8, -4}) || h.Boxes[0].Grow[0] != 0.5 {
		t.Errorf("head: %+v %+v", h, h.Boxes)
	}
	if k := h.Kids[0]; k.At != (vec3{0, -1, 2}) || k.Boxes[0].At != (vec3{0, -1, 0}) || k.Boxes[0].Face["north"] != [4]float64{1, 2, 3, -4} {
		t.Errorf("turned: %+v", k)
	}
}

func TestAlike(t *testing.T) {
	for _, x := range []struct {
		a, b string
		n    int
	}{{"frost_wolf", "FrostWolfModel", 100}, {"frost_wolf", "frostwolf", 100}, {"frost_wolf", "Wolf", 47}, {"a", "b", 0}, {"model", "x", 0}} {
		if n := alike(wordsOf(x.a), wordsOf(x.b)); n != x.n {
			t.Errorf("%s %s: %d", x.a, x.b, n)
		}
	}
}
