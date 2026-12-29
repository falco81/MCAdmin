package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bookOf(t *testing.T, files map[string]string, things ...string) *recipeBook {
	t.Helper()
	d := t.TempDir()
	for name, text := range files {
		p := filepath.Join(d, name)
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	known := map[string]bool{}
	for _, x := range things {
		known[x] = true
	}
	b, err := makeBook(context.Background(), []jarSource{{name: "x", dir: d}}, known, "neoforge")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRecipes(t *testing.T) {
	b := bookOf(t, map[string]string{
		"META-INF/neoforge.mods.toml": "[[mods]]\nmodId=\"press\"\n[[dependencies.press]]\nmodId=\"missing\"\n",
		// both ways of the game: before 1.21 and since then, before 1.21.2 and since then
		"data/minecraft/recipes/chest.json":         `{"type":"minecraft:crafting_shaped","pattern":["###","# #","###"],"key":{"#":{"tag":"minecraft:planks"}},"result":{"item":"minecraft:chest"}}`,
		"data/minecraft/recipe/stick.json":          `{"type":"minecraft:crafting_shaped","pattern":["#","#"],"key":{"#":"#minecraft:planks"},"result":{"id":"minecraft:stick","count":4}}`,
		"data/minecraft/recipe/iron.json":           `{"type":"minecraft:smelting","ingredient":[{"item":"minecraft:raw_iron"},{"item":"minecraft:iron_ore"}],"result":{"id":"minecraft:iron_ingot"},"cookingtime":200,"experience":0.7}`,
		"data/minecraft/recipe/slab.json":           `{"type":"minecraft:stonecutting","ingredient":{"item":"minecraft:stone"},"result":"minecraft:stone_slab","count":2}`,
		"data/minecraft/recipe/smith.json":          `{"type":"minecraft:smithing_transform","addition":"minecraft:iron_ingot","base":"minecraft:chest","template":"minecraft:stick","result":{"id":"minecraft:stone"}}`,
		"data/minecraft/tags/item/planks.json":      `{"values":["minecraft:oak_planks","#minecraft:more"]}`,
		"data/minecraft/tags/items/more.json":       `{"values":[{"id":"minecraft:birch_planks","required":false},"#minecraft:planks","other:gone"]}`,
		"data/press/recipe/plate.json":              `{"type":"press:pressing","ingredients":[{"tag":"c:ingots/iron"},{"type":"neoforge:single","fluid":"minecraft:water","amount":250}],"results":[{"id":"press:plate"},{"id":"minecraft:stick","chance":0.25}],"processing_time":80}`,
		"data/press/recipe/crush.json":              `{"type":"press:crushing","input":{"count":3,"item":"minecraft:stone"},"output":{"count":2,"id":"press:plate"},"neoforge:conditions":[{"type":"neoforge:mod_loaded","modid":"press"}]}`,
		"data/press/recipe/absent.json":             `{"type":"press:crushing","input":{"item":"minecraft:stone"},"output":{"id":"press:plate"},"neoforge:conditions":[{"type":"neoforge:mod_loaded","modid":"missing"}]}`,
		"data/press/recipe/no_result.json":          `{"type":"press:special"}`,
		"data/press/recipe/bad.json":                `{`,
		"data/c/tags/item/ingots/iron.json":         `{"values":["minecraft:iron_ingot"]}`,
		"data/press/advancement/recipes/plate.json": `{"type":"press:pressing"}`,
	}, "minecraft:chest", "minecraft:stick", "minecraft:raw_iron", "minecraft:iron_ore", "minecraft:iron_ingot", "minecraft:stone", "minecraft:stone_slab", "minecraft:oak_planks", "minecraft:birch_planks", "press:plate")
	names := func(id string, use bool) string {
		out := []string{}
		for _, i := range b.find(id, use) {
			out = append(out, b.List[i].ID)
		}
		return strings.Join(out, " ")
	}
	for _, x := range []struct {
		id   string
		use  bool
		want string
	}{
		{"minecraft:chest", false, "minecraft:chest"},
		{"minecraft:birch_planks", true, "minecraft:chest minecraft:stick"},
		{"minecraft:iron_ingot", false, "minecraft:iron"},
		{"minecraft:iron_ingot", true, "minecraft:smith press:plate"},
		{"minecraft:raw_iron", true, "minecraft:iron"},
		{"press:plate", false, "press:crush press:plate"},
		{"minecraft:stick", false, "minecraft:stick press:plate"},
		{"~minecraft:water", true, "press:plate"},
		{"minecraft:stone", true, "minecraft:slab press:crush"},
	} {
		if got := names(x.id, x.use); got != x.want {
			t.Errorf("%s use=%v: %q, want %q", x.id, x.use, got, x.want)
		}
	}
	get := func(id string) recipe {
		for _, r := range b.List {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("no %s", id)
		return recipe{}
	}
	if r := get("minecraft:chest"); r.Wide != 3 || len(r.In) != 9 || len(r.In[4].Any) != 0 || len(r.Out) != 1 {
		t.Errorf("chest %+v", r)
	}
	if r := get("minecraft:stick"); r.Wide != 1 || r.Out[0].N != 4 {
		t.Errorf("stick %+v", r)
	}
	if r := get("minecraft:iron"); len(r.In) != 1 || len(r.In[0].Any) != 2 || r.Time != 200 || r.XP != 0.7 {
		t.Errorf("iron %+v", r)
	}
	if r := get("minecraft:slab"); r.Out[0].N != 2 {
		t.Errorf("slab %+v", r)
	}
	if r := get("minecraft:smith"); len(r.In) != 3 || r.In[0].Any[0] != "minecraft:stick" || r.In[2].Any[0] != "minecraft:iron_ingot" {
		t.Errorf("smith %+v", r)
	}
	if r := get("press:plate"); len(r.In) != 2 || r.In[1].N != 250 || len(r.Out) != 2 || r.Out[1].Chance != 0.25 || r.Time != 80 {
		t.Errorf("plate %+v", r)
	}
	if r := get("press:crush"); r.In[0].N != 3 || r.Out[0].N != 2 {
		t.Errorf("crush %+v", r)
	}
	told := b.told(get("minecraft:stick").In, "minecraft:birch_planks")
	if l := told[0]["a"].([]string); len(l) != 2 || l[0] != "minecraft:birch_planks" || told[0]["tag"] != "minecraft:planks" {
		t.Errorf("told %v", told)
	}
}

func TestDressed(t *testing.T) {
	if got := strings.Join(dressed([]string{"", "minecraft:iron_chestplate", "", "", "minecraft:torch", ""}), " "); got != "minecraft:player_head minecraft:iron_chestplate minecraft:leather_leggings minecraft:leather_boots minecraft:torch minecraft:air" {
		t.Error(got)
	}
}
