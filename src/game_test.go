package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataBothWays(t *testing.T) {
	in := `{"a":1b,"b":-2s,"c":3,"d":-9223372036854775808L,"e":0.1f,"f":0.30000000000000004d,"g":"say \"hi\"\n\\ žluť 😀","h":[{"x":[1.5d]},{}],"i":[],"j":[B;1b,-1b],"k":[I;5,-6],"l":[L;7L],"m":{},"with space:":1}`
	b, err := textToData(in, "root")
	if err != nil {
		t.Fatal(err)
	}
	out, name, err := dataToText(b)
	if err != nil || name != "root" || out != in {
		t.Fatalf("%v %q\n%s\n%s", err, name, in, out)
	}
	for _, pack := range []string{"", "gzip", "zlib"} {
		plain, how, err := unpackData(packData(b, pack))
		if err != nil || how != pack || string(plain) != string(b) {
			t.Error(pack, how, err)
		}
	}
	for _, bad := range []string{"", "[1]", "{a:1", "{a:1}}", "{a:1,a:2}", "{a:300b}", "{a:[1,2b]}", "{a:[I;1b]}", `{a:"x}`} {
		if _, err := textToData(bad, ""); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestDataPaths(t *testing.T) {
	for _, ok := range []string{"a", "Items[0].count", `Items[0].components."minecraft:custom_name"`, "a[-1][2].b", `"with \" sign"`, "neoforge:data.x"} {
		if !dataPath.MatchString(ok) {
			t.Error("refused", ok)
		}
	}
	for _, bad := range []string{"", "a b", "a set value 1", "a\nstop", `"a`, "a..b", "a{x:1}", "a[@e]", "a."} {
		if dataPath.MatchString(bad) {
			t.Error("accepted", bad)
		}
	}
}

func TestSameData(t *testing.T) {
	if !sameData(`{a:1b,b:[1,2]}`, `{"b":[1,2],"a":1}`) || sameData("20", "21") || sameData("", "1") || !sameData(`"x"`, `'x'`) {
		t.Error("comparing of data")
	}
}

func TestGameVersions(t *testing.T) {
	for _, l := range [][2]string{{"1.9", "1.10"}, {"20w14a", "1.17"}, {"1.15.2", "20w06a"}, {"1.21.4", "25w14craftmine"}, {"1.21.11", "26.1"}, {"26.3", "26.4-snapshot-3"}, {"1.21.10", "25w45a"}} {
		if compareGames(l[0], l[1]) >= 0 {
			t.Error(l)
		}
	}
	for v, want := range map[string]string{"20.2.3-beta": "1.20.2", "21.0.10": "1.21", "21.1.200": "1.21.1", "26.4.0.33-beta": "26.4", "26.4.1.7-beta": "26.4.1"} {
		if got := gameOfNeo(v); got != want || !strings.HasPrefix(v, neoPrefix(want)) {
			t.Error(v, got, neoPrefix(want))
		}
	}
	for v, want := range map[string]bool{"1.21.1": true, "26.4-snapshot-3": true, "1.14 Pre-Release 2": true, "../x": false, "": false, "1.2/3": false} {
		if goodGame(v, "vanilla") != want {
			t.Error(v)
		}
	}
	if goodGame("26.4-pre-1", "neoforge") {
		t.Error("a preview with mods")
	}
	if usualJava("1.16.5") != 8 || usualJava("1.18.2") != 17 || usualJava("1.21.1") != 21 || usualJava("26.4-pre-1") != 25 {
		t.Error("versions of Java")
	}
}

func TestTracked(t *testing.T) {
	l := trackedIn("box", "minecraft:furnace - minecraft:overworld [5, 71, -6]: 1.80msminecraft:hopper - minecraft:the_nether [21, 71, 3]: 152,40μs")
	if len(l) != 2 || l[0].ID != "minecraft:furnace" || l[0].US != 1800 || l[0].Y != -6 || l[1].ID != "minecraft:hopper" || l[1].US != 152.4 {
		t.Error(l)
	}
}

func TestConfigLines(t *testing.T) {
	c := &Config{GameDir: t.TempDir()}
	g := &Game{id: "a", srv: &server{cfg: c}}
	p := filepath.Join(c.playDir("a"), "config")
	os.MkdirAll(p, 0755)
	os.WriteFile(filepath.Join(p, "pipez-server.toml"), []byte("[item_pipe.speed]\n\t#A value of 1 means every tick\n\t#Range: > 1\n\tno_upgrade = 20\r\n\n[other]\n#Range: 1 ~ 64\namount = 4\n"), 0644)
	os.WriteFile(filepath.Join(p, "else.toml"), []byte("interval = 5\n"), 0644)
	l := g.configLines("pipez")
	if len(l) != 1 || l[0].Key != "item_pipe.speed.no_upgrade" || l[0].Min != "1" || l[0].Max != "" || l[0].Value != "20" || l[0].About != "A value of 1 means every tick" {
		t.Fatalf("%+v", l)
	}
	x := &optTarget{Kind: "file", ID: "config/pipez-server.toml", Line: l[0].Line}
	if err := g.writeTarget(t.Context(), x, nil, l[0].Text, "\tno_upgrade = 40"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(p, "pipez-server.toml"))
	if !strings.Contains(string(b), "\tno_upgrade = 40\r\n") {
		t.Errorf("%q", b)
	}
	if err := g.writeTarget(t.Context(), x, nil, l[0].Text, "\tno_upgrade = 60"); err == nil {
		t.Error("a changed line was overwritten")
	}
}

func TestRanges(t *testing.T) {
	for _, x := range []struct {
		mc, r string
		ok    bool
	}{{"1.21.1", "[1.21.1,1.22)", true}, {"1.20.1", "[1.21,)", false}, {"1.21.1", "[1.21,1.21.1]", true}, {"1.20.1", ">=1.20 <1.21", true}, {"1.21.1", "~1.20", false}} {
		if ok, known := inRange(x.mc, x.r); known && ok != x.ok {
			t.Error(x, ok)
		}
	}
}
