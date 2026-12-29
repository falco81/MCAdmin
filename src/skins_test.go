package main

import (
	"encoding/base64"
	"testing"
)

func TestSkins(t *testing.T) {
	code := func(u string) string {
		return base64.StdEncoding.EncodeToString([]byte(`{"textures":{"SKIN":{"url":"` + u + `","metadata":{"model":"slim"}}}}`))
	}
	for in, want := range map[string]string{
		code("http://textures.minecraft.net/texture/abc"): "https://textures.minecraft.net/texture/abc",
		code("http://127.0.0.1/texture/abc"):              "",
		code("http://textures.minecraft.net/other"):       "",
		"?": "",
	} {
		if got := skinAddress(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	for in, want := range map[string]string{
		"assets/minecraft/textures/models/armor/iron_layer_1.png":                  "minecraft+iron+1",
		"assets/allthemodium/textures/models/armor/unobtainium_layer_2.png":        "allthemodium+unobtainium+2",
		"assets/minecraft/textures/entity/equipment/humanoid/diamond.png":          "minecraft+diamond+1",
		"assets/minecraft/textures/entity/equipment/humanoid_leggings/diamond.png": "minecraft+diamond+2",
		"assets/minecraft/textures/models/armor/leather_layer_1_overlay.png":       "",
		"assets/minecraft/textures/entity/equipment/horse_body/diamond.png":        "",
	} {
		if got := clothesName(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
