package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Who leaves the page must not throw away the work on the library.
func TestLibraryGoesOn(t *testing.T) {
	s := &server{cfg: &Config{GameDir: t.TempDir()}, ctx: context.Background(), games: map[string]*Game{}}
	g := &Game{srv: s, id: "a", inst: &instance{MC: "1.21.1", Loader: "neoforge"}}
	d := filepath.Join(s.cfg.playDir("a"), "kubejs", "assets", "m")
	for f, v := range map[string]string{"blockstates/b.json": `{"variants":{"":{"model":"m:block/b"}}}`, "models/item/b.json": `{"parent":"m:block/b"}`, "lang/en_us.json": `{"block.m.b":"Brick"}`} {
		os.MkdirAll(filepath.Dir(filepath.Join(d, f)), 0755)
		os.WriteFile(filepath.Join(d, f), []byte(v), 0644)
	}
	gone, leave := context.WithCancel(context.Background())
	leave()
	g.getLib(gone)
	l, err := g.getLib(context.Background())
	if err != nil || l.Blocks["m:b"] == nil || l.Blocks["m:b"].N != "Brick" {
		t.Fatal(l, err)
	}
	if again, _ := g.getLib(context.Background()); again != l || l.colours() == "" {
		t.Error("made again")
	}
}
