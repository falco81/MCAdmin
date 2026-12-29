package main

import (
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestSavedRules(t *testing.T) {
	c := compound{"Data": compound{"GameRules": compound{"keepInventory": "true", "randomTickSpeed": "3", "someModRule": "false", "bad": "x; y"}}}
	if got := savedRules(c); !maps.Equal(got, map[string]string{"keepInventory": "true", "randomTickSpeed": "3", "someModRule": "false"}) {
		t.Error(got)
	}
}

func TestRulesFor(t *testing.T) {
	old := map[string]string{"keepInventory": "true", "disableRaids": "true", "disableElytraMovementCheck": "false", "doFireTick": "false", "allowFireTicksAwayFromPlayer": "true", "someModRule": "false"}
	if got := rulesFor(old, "1.21.1", "1.20.1"); !maps.Equal(got, old) {
		t.Error(got)
	}
	now := map[string]string{"keep_inventory": "true", "raids": "false", "elytra_movement_check": "true", "someModRule": "false"}
	if got := rulesFor(old, "1.21.1", "1.21.11"); !maps.Equal(got, now) {
		t.Error(got)
	}
	back := map[string]string{"keepInventory": "true", "disableRaids": "true", "disableElytraMovementCheck": "false", "someModRule": "false"}
	if got := rulesFor(now, "1.21.11", "1.21.1"); !maps.Equal(got, back) {
		t.Error(got)
	}
}

// Both languages of the program must know the same pairs of names.
func TestRulePairs(t *testing.T) {
	b, err := os.ReadFile("web/static/world.js")
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]string{}
	for _, m := range regexp.MustCompile(`([a-zA-Z]+)/([a-z_]+|-)[ ']`).FindAllStringSubmatch(string(b), -1) {
		pairs[m[1]] = m[2]
	}
	n := 0
	for _, k := range oldGameRules {
		got := rulesFor(map[string]string{k: "true"}, "1.21.1", "1.21.11")
		for to := range got {
			if n++; pairs[k] != "-" && pairs[k] != to {
				t.Errorf("%s: %s, in the browser %q", k, to, pairs[k])
			}
		}
	}
	if n != len(newGameRules)-1 || strings.Contains(strings.Join(newGameRules, " "), "allowFire") {
		t.Errorf("%d of %d rules", n, len(newGameRules))
	}
}
