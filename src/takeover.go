package main

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Copying of settings from one server to others, so that nobody has to click through the same thing for
// every world. What belongs to one world only is never copied: the port, the world with its name and seed,
// and the rule that makes a new world.

var copyParts = []string{"rules", "messages", "game", "copies"}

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
	restart := []string{}
	for _, g := range to {
		again, err := s.takeOver(r, from, g, in.Parts)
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
	reply(w, map[string]any{"ok": true, "restart": restart})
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
