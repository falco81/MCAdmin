package main

import (
	"net/http"
	"slices"
	"strings"
	"time"
)

// Warnings of players. They are counted on every server for every rule separately and are shown with
// the limits that the rules of the server have now, so a change of the rules is seen at once.

type savedWarning struct {
	Count int       `json:"count"`
	Last  time.Time `json:"last"`
}

// Warning is one count as the web shows it.
type Warning struct {
	Server  string     `json:"server"`
	Rule    string     `json:"rule"`
	Count   int        `json:"count"`
	Allowed int64      `json:"allowed"` // the next one disconnects when the count reaches it
	Last    time.Time  `json:"last"`
	Until   *time.Time `json:"until"` // when it is forgotten, nil for never
}

// Strike are disconnections by the rules that count towards a ban of the address.
type Strike struct {
	Server string    `json:"server"`
	IP     string    `json:"ip"`
	Count  int       `json:"count"`
	Of     int64     `json:"of"`
	Until  time.Time `json:"until"` // when the oldest one is forgotten
}

func (r *ruleBook) loadWarnings() {
	all := map[string]map[string]savedWarning{}
	r.g.srv.db.jsonOption("warnings:"+r.g.id, &all)
	for k, rules := range all {
		for rule, w := range rules {
			r.of(k).warnings[rule] = &warned{w.Count, w.Last}
		}
	}
}

// saveWarnings is called with the lock held. Counts that are forgotten already are left out.
func (r *ruleBook) saveWarnings() {
	all, now := map[string]map[string]savedWarning{}, time.Now()
	for k, p := range r.people {
		for rule, w := range p.warnings {
			if forget := r.set.Rules[rule].forgets(); forget > 0 && now.Sub(w.last) >= forget {
				continue
			}
			if all[k] == nil {
				all[k] = map[string]savedWarning{}
			}
			all[k][rule] = savedWarning{w.count, w.last}
		}
	}
	r.done(r.g.srv.db.setJSONOption("warnings:"+r.g.id, all))
}

// forgets is the time after which warnings no longer count, 0 for never.
func (s ruleState) forgets() time.Duration {
	return time.Duration(max(0, s.Forget)) * time.Minute
}

// allowed is how many warnings a rule gives before it disconnects.
func (g *gameRules) allowed(rule string) int64 {
	if v, ok := g.Rules[rule].Options["warnings"]; ok {
		return v
	}
	return g.num(rule)
}

// warningsOf are the counts of one player that are still valid, in the order of the rules.
func (r *ruleBook) warningsOf(k string, now time.Time) []Warning {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Warning{}
	p := r.people[k]
	if p == nil {
		return out
	}
	for _, d := range ruleDefs {
		w := p.warnings[d.Key]
		if w == nil || w.count == 0 || !r.set.on(d.Key) || r.set.allowed(d.Key) == 0 {
			continue
		}
		x := Warning{Server: r.g.id, Rule: d.Key, Count: w.count, Allowed: r.set.allowed(d.Key), Last: w.last}
		if forget := r.set.Rules[d.Key].forgets(); forget > 0 {
			until := w.last.Add(forget)
			if !now.Before(until) {
				continue
			}
			x.Until = &until
		}
		out = append(out, x)
	}
	return out
}

// strikesOf are disconnections counted towards a ban of one of the addresses.
func (r *ruleBook) strikesOf(ips []string, now time.Time) []Strike {
	out := []Strike{}
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.set.Rules[banRule]
	if !b.On {
		return out
	}
	all, within := map[string][]time.Time{}, time.Duration(b.Within)*24*time.Hour
	r.g.srv.db.jsonOption("strikes:"+r.g.id, &all)
	for _, ip := range ips {
		l := slices.DeleteFunc(all[ip], func(t time.Time) bool { return now.Sub(t) > within })
		if len(l) > 0 {
			out = append(out, Strike{r.g.id, ip, len(l), b.Number, slices.MinFunc(l, time.Time.Compare).Add(within)})
		}
	}
	return out
}

// unwarn forgets the warnings of a player, of one rule or all of them.
func (r *ruleBook) unwarn(k, rule string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.people[k]
	if p == nil {
		return
	}
	if rule == "" {
		clear(p.warnings)
	} else {
		delete(p.warnings, rule)
	}
	if rule == "" || rule == "flood" || rule == "repeat" {
		p.lines = nil // otherwise the next line would break the rule again
	}
	r.saveWarnings()
}

func (r *ruleBook) unstrike(ips []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := map[string][]time.Time{}
	r.g.srv.db.jsonOption("strikes:"+r.g.id, &all)
	for _, ip := range ips {
		delete(all, ip)
	}
	return r.g.srv.db.setJSONOption("strikes:"+r.g.id, all)
}

func (s *server) allWarnings(k string) []Warning {
	out, now := []Warning{}, time.Now()
	for _, g := range s.allGames() {
		out = append(out, g.rules.warningsOf(k, now)...)
	}
	return out
}

func (s *server) allStrikes(ips []string) []Strike {
	out, now := []Strike{}, time.Now()
	for _, g := range s.allGames() {
		out = append(out, g.rules.strikesOf(ips, now)...)
	}
	return out
}

// postWarnings resets what is counted: warnings of a player or disconnections of addresses.
func (s *server) postWarnings(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Key, Server, Rule string
		IPs               []string
	}
	if !readJSON(w, r, &in) {
		return
	}
	k, found := playerKey(in.Key), false
	for _, g := range s.allGames() {
		if in.Server != "" && in.Server != g.id {
			continue
		}
		found = true
		if len(in.IPs) == 0 || in.Rule != "" {
			g.rules.unwarn(k, in.Rule)
		}
		if len(in.IPs) > 0 {
			if err := g.rules.unstrike(in.IPs); err != nil {
				oops(w, err)
				return
			}
		}
	}
	if !found {
		fail(w, http.StatusNotFound, "no_server")
		return
	}
	s.log(a, "warnings_reset", "%s", strings.TrimSpace(k+" "+in.Server+" "+in.Rule+" "+strings.Join(in.IPs, " ")))
	reply(w, map[string]bool{"ok": true})
}
