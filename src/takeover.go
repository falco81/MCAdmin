package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Copying of settings from one server to others, so that nobody has to click through the same thing for
// every world. What belongs to one world only is never copied: the port, the world with its name and seed,
// and the rule that makes a new world.

var copyParts = []string{"rules", "messages", "game", "gamerules", "copies"}

func (s *server) postCopy(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		From      string
		To, Parts []string
	}
	if !readJSON(w, r, &in) {
		return
	}
	from := s.game(in.From)
	bad := from == nil || len(in.To) == 0 || len(in.To) > 100 || len(in.Parts) == 0 || slices.Contains(in.To, in.From) || slices.ContainsFunc(in.Parts, func(p string) bool { return !slices.Contains(copyParts, p) })
	to := []*Game{}
	if !bad {
		for _, id := range in.To {
			g := s.game(id)
			if bad = bad || g == nil; !bad && !slices.Contains(to, g) {
				to = append(to, g)
			}
		}
	}
	if bad {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	var worldRules map[string]string
	if slices.Contains(in.Parts, "gamerules") {
		var err error
		if worldRules, err = from.worldRules(r.Context()); err != nil {
			gameFail(w, err)
			return
		}
	}
	restart, later := []string{}, []string{}
	for _, g := range to {
		again, err := s.takeOver(r, from, g, in.Parts)
		if err == nil && len(worldRules) > 0 {
			var waits bool
			if waits, err = g.takeWorldRules(r.Context(), rulesFor(worldRules, from.info().MC, g.info().MC)); waits {
				later = append(later, g.id)
			}
		}
		if err != nil {
			oops(w, err)
			return
		}
		if again {
			restart = append(restart, g.id)
		}
		s.log(a, "copy_settings", "%s → %s: %s", from.info().Name, g.info().Name, strings.Join(in.Parts, ", "))
	}
	s.hub.markState()
	reply(w, map[string]any{"ok": true, "restart": restart, "later": later})
}

// takeOver copies the chosen parts and tells whether the game has to be restarted for them.
func (s *server) takeOver(r *http.Request, from, g *Game, parts []string) (bool, error) {
	if slices.Contains(parts, "rules") {
		if err := g.rules.takeOver(from.rules.current()); err != nil {
			return false, err
		}
	}
	if slices.Contains(parts, "messages") {
		from.auto.mu.Lock()
		list := make([]*msgRule, 0, len(from.auto.rules))
		for _, x := range from.auto.rules {
			n := *x
			n.Texts, n.Days = slices.Clone(x.Texts), slices.Clone(x.Days)
			list = append(list, &n)
		}
		from.auto.mu.Unlock()
		if err := s.db.setJSONOption("messages:"+g.id, list); err != nil {
			return false, err
		}
		g.auto.mu.Lock()
		g.auto.rules = list
		for _, x := range list {
			g.auto.sent[x.ID] = time.Now()
		}
		g.auto.mu.Unlock()
	}
	if slices.Contains(parts, "copies") {
		n := from.info()
		if err := g.change(func(x *instance) { x.Every, x.Keep = n.Every, n.Keep }); err != nil {
			return false, err
		}
	}
	source, err := s.cfg.gameConfig(from.id)
	if err != nil {
		return false, err
	}
	changed := map[string]string{}
	g.confMu.Lock()
	c, err := s.cfg.gameConfig(g.id)
	if err == nil {
		for _, x := range gameSettings {
			if v := source.get(x.Key); slices.Contains(parts, "game") && v != c.get(x.Key) {
				c.set(x.Key, v)
				changed[x.Key] = v
			}
		}
		if len(changed) > 0 {
			err = s.cfg.saveGameConfig(g.id, c)
		}
	}
	g.confMu.Unlock()
	if err != nil {
		return false, err
	}
	again := false
	for _, k := range slices.Sorted(maps.Keys(changed)) {
		x, v := findSetting(k), changed[k]
		if v == "" {
			v = x.Default
		}
		if !g.online() {
			continue
		}
		if !x.Live || !g.controlled() || g.applyLive(r.Context(), k, v) != nil {
			again = true
		}
	}
	return again, nil
}

/* ---- rules of the world (gamerules) ---- */

// worldRules reads them from the running game, and from the saved world when the game does not run. The saved
// world knows also rules of mods.
func (g *Game) worldRules(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	if dir, err := g.worldDir(); err == nil {
		if c, err := readNBTFile(filepath.Join(dir, "level.dat")); err == nil {
			out = savedRules(c)
		}
	}
	if g.controlled() {
		now, err := g.rulesNow(ctx)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, now)
	}
	if len(out) == 0 {
		return nil, &refusal{"rules_unknown", g.info().Name}
	}
	return out, nil
}

func savedRules(c compound) map[string]string {
	out := map[string]string{}
	m, _ := dig(c, "Data", "GameRules").(compound)
	for k, v := range m {
		if s := asText(v); ruleForm.MatchString(k) && ruleValue.MatchString(s) {
			out[k] = s
		}
	}
	return out
}

func (g *Game) rulesNow(ctx context.Context) (map[string]string, error) {
	b, err := g.ask(ctx, "props")
	if err != nil {
		return nil, err
	}
	var list []struct{ Key, Value string }
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, x := range list {
		out[x.Key] = x.Value
	}
	return out, nil
}

const newRulesSince = "1.21.11"

// rulesFor translates names of rules between versions of the game. Some have the opposite meaning since then,
// and the spreading of fire is told in another way, so it is left out.
func rulesFor(rules map[string]string, from, to string) map[string]string {
	was, will := compareGames(from, newRulesSince) >= 0, compareGames(to, newRulesSince) >= 0
	if was == will {
		return rules
	}
	names, known := map[string]string{}, map[string]bool{"allowFireTicksAwayFromPlayer": true}
	old := slices.DeleteFunc(slices.Clone(oldGameRules), func(k string) bool { return known[k] })
	for i, k := range old {
		a, b := k, newGameRules[i]
		if was {
			a, b = b, a
		}
		known[a] = true
		if k != "doFireTick" {
			names[a] = b
		}
	}
	out := map[string]string{}
	for k, v := range rules {
		n := names[k]
		switch {
		case n == "" && known[k]:
			continue
		case n == "": // a rule of a mod
			n = k
		case slices.Contains([]string{"raids", "disableRaids", "elytra_movement_check", "disableElytraMovementCheck"}, k):
			v = strconv.FormatBool(v != "true")
		}
		out[n] = v
	}
	return out
}

// takeWorldRules sets the rules at once in a running game. Otherwise they wait for its next start, see wake.
func (g *Game) takeWorldRules(ctx context.Context, rules map[string]string) (later bool, err error) {
	if g.controlled() {
		now, err := g.rulesNow(ctx)
		if err == nil {
			for _, k := range slices.Sorted(maps.Keys(rules)) {
				if now[k] == rules[k] {
					continue
				}
				if _, err = g.ask(ctx, "prop", k, rules[k]); err != nil {
					if errors.Is(err, errOffline) || errors.Is(err, errNoBridge) {
						break
					}
					log.Printf("%s: %s: %v", g.id, k, err) // a rule that this version or its mods do not have
					err = nil
				}
			}
		}
		if err == nil {
			return false, nil
		}
		if !errors.Is(err, errOffline) && !errors.Is(err, errNoBridge) {
			return false, err
		}
	}
	start := map[string]string{}
	g.srv.db.jsonOption("start:"+g.id, &start)
	if start == nil {
		start = map[string]string{}
	}
	maps.Copy(start, rules)
	if err := g.srv.db.setJSONOption("start:"+g.id, start); err != nil {
		return false, err
	}
	if g.isReady() { // it has started just now
		go g.wake()
	}
	return true, nil
}

func (b *ruleBook) takeOver(from *gameRules) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	set := from.clone()
	set.Rules[worldRule], set.Worlds, set.Order = b.set.Rules[worldRule], b.set.Worlds, b.set.Order
	if err := b.g.srv.db.setJSONOption("rules:"+b.g.id, set); err != nil {
		return err
	}
	b.set = set
	return nil
}
