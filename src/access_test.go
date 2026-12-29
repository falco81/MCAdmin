package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestOfflineID(t *testing.T) {
	if v := offlineID("Notch"); v != "b50ad385-829d-3141-a216-7e7d7539ba7f" {
		t.Error(v)
	}
}

func TestAccessOfStopped(t *testing.T) {
	c := &Config{GameDir: t.TempDir()}
	g := &Game{id: "a", srv: &server{cfg: c}}
	dir := c.playDir("a")
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("online-mode=false\nop-permission-level=3\n"), 0644)
	os.WriteFile(filepath.Join(dir, "usercache.json"), []byte(`[{"name":"Alice","uuid":"00000000-0000-3000-8000-00000000000a"}]`), 0644)
	set := func(kind, name string, on bool, level int) {
		t.Helper()
		if err := g.setAccess(context.Background(), kind, name, on, level); err != nil {
			t.Fatal(err)
		}
	}
	set("op", "alice", true, 0)
	set("op", "Bob", true, 2)
	set("op", "ALICE", true, 1)
	set("white", "Bob", true, 0)
	set("white", "Bob", true, 0)
	v := g.access()
	if len(v.Ops) != 2 || v.Ops[0].Name != "Alice" || v.Ops[0].UUID != "00000000-0000-3000-8000-00000000000a" || v.Ops[0].Level != 1 || v.Ops[1].Level != 2 || v.Ops[1].UUID != offlineID("Bob") || len(v.White) != 1 || v.Level != 3 || v.Checked {
		t.Errorf("%+v", v)
	}
	set("op", "bob", false, 0)
	set("white", "bob", false, 0)
	set("white", "nobody", false, 0)
	if v := g.access(); len(v.Ops) != 1 || len(v.White) != 0 {
		t.Errorf("%+v", v)
	}
	for name, ok := range map[string]bool{"Alice_1": true, ".Bedrock": true, "@a": false, "a b": false, "a\nstop": false, "": false, `a"`: false} {
		if accessName.MatchString(name) != ok {
			t.Errorf("name %q", name)
		}
	}
}
