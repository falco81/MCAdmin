package main

import (
	"net"
	"strings"
	"testing"
)

func TestBosses(t *testing.T) {
	answers := map[string]string{}
	b := &bridge{mc: "1.21.1", people: map[string]*body{"CZFalco": {}}}
	ours, theirs := net.Pipe()
	defer ours.Close()
	b.look = &rcon{c: ours}
	go func() {
		game := &rcon{c: theirs}
		for {
			id, c, err := game.read()
			if err != nil {
				return
			}
			game.id = id
			text := "No entity was found"
			for k, v := range answers {
				if strings.Contains(c, k) {
					text = v
				}
			}
			if game.write(0, text) != nil {
				return
			}
		}
	}()
	see := func(want int, what string) {
		t.Helper()
		b.bosses()
		if n := len(b.facts.Bosses); n != want {
			t.Errorf("%s: %d bosses, want %d", what, n, want)
		}
	}
	see(0, "nothing")
	answers["wither"] = "Wither has the following entity data: 0.0f"
	see(0, "without life")
	see(0, "without life again")
	answers["wither"] = "CZFalco has the following entity data: 20.0f"
	see(0, "a player")
	see(0, "a player again")
	answers["wither"] = "Wither has the following entity data: \"minecraft:stone\""
	see(0, "a text")
	see(0, "a text again")
	answers["wither"] = "Wither has the following entity data: 300.0f"
	see(0, "for the first time")
	see(1, "for the second time")
	answers["wither"] = "Wither has the following entity data: 0.0f"
	see(1, "dying")
	delete(answers, "wither")
	see(0, "gone")
}
