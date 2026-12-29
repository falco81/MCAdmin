package main

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// Contests of players. Everything comes from the history of visits and deaths, nothing is counted
// twice when the web service restarts.

type contestScore struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"` // seconds of play, deaths or deaths per hour
}

type contestPast struct {
	Kind  string         `json:"kind"`
	End   time.Time      `json:"end"`
	First []contestScore `json:"first"`
}

type contestState struct {
	Kind  string        `json:"kind"`
	Start time.Time     `json:"start"`
	Past  []contestPast `json:"past"`
}

func (r *ruleBook) contestState() (c contestState) {
	r.g.srv.db.jsonOption("contest:"+r.g.id, &c)
	return c
}

// contestScores is the ranking for a time.
func (r *ruleBook) contestScores(ctx context.Context, kind string, from, to time.Time) ([]contestScore, error) {
	rows, err := r.g.srv.db.db.QueryContext(ctx, `SELECT v.player,MAX(v.name),CAST(SUM(GREATEST(0,TIMESTAMPDIFF(SECOND,GREATEST(v.started,?),LEAST(COALESCE(v.ended,v.seen),?)))) AS SIGNED),
		(SELECT COUNT(*) FROM chat c WHERE c.server=? AND c.kind='death' AND c.author=MAX(v.name) AND c.time>=? AND c.time<?)
		FROM visits v WHERE v.server=? AND v.started<? AND COALESCE(v.ended,v.seen)>? GROUP BY v.player`, from.UTC(), to.UTC(), r.g.id, from.UTC(), to.UTC(), r.g.id, to.UTC(), from.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contestScore{}
	for rows.Next() {
		var k, name string
		var played, deaths int64
		if err := rows.Scan(&k, &name, &played, &deaths); err != nil {
			return nil, err
		}
		switch {
		case kind == "played" && played > 0:
			out = append(out, contestScore{name, float64(played)})
		case kind == "deaths" && deaths > 0:
			out = append(out, contestScore{name, float64(deaths)})
		case kind == "careful" && played >= 3600: // who hardly played must not win
			out = append(out, contestScore{name, float64(deaths) * 3600 / float64(played)})
		}
	}
	slices.SortFunc(out, func(a, b contestScore) int {
		d := b.Value - a.Value
		if kind == "careful" {
			d = -d
		}
		if d > 0 {
			return 1
		} else if d < 0 {
			return -1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, rows.Err()
}

func contestValue(kind string, v float64) string {
	switch kind {
	case "played":
		return fmt.Sprintf("%d h %02d min", int(v)/3600, int(v)/60%60)
	case "deaths":
		return fmt.Sprintf("%.0f×", v)
	}
	return fmt.Sprintf("%.1f / h", v)
}

func contestLines(kind string, list []contestScore) (out []string) {
	for i, x := range list[:min(3, len(list))] {
		out = append(out, fmt.Sprintf("%d. %s (%s)", i+1, x.Name, contestValue(kind, x.Value)))
	}
	return out
}

// contestNow answers !contest.
func (r *ruleBook) contestNow(ctx context.Context, p *Player) {
	g, c := r.current(), r.contestState()
	rule := g.Rules[contestRule]
	list, err := r.contestScores(ctx, c.Kind, c.Start, time.Now())
	if err != nil {
		r.done(err)
		return
	}
	w := contestWords[contestKind(rule)]
	plan := rule.plan()
	lines := []string{g.say("The winner is "+w[0]+". Ends ", "Vyhrává, "+w[1]+". Konec ") + plan.next(time.Now()).Format("2. 1. 15:04")}
	if lines = append(lines, contestLines(c.Kind, list)...); len(lines) == 1 {
		lines = append(lines, g.say("Nobody has a result yet.", "Výsledky zatím nejsou."))
	}
	r.lines(ctx, p, strings.Join(lines, "\n"))
}

// contest ends a contest at its time and begins the next one.
func (r *ruleBook) contest(ctx context.Context, now time.Time) {
	rule := r.current().Rules[contestRule]
	if !rule.On || now.Sub(r.looked) < 20*time.Second {
		return
	}
	r.looked = now
	c, kind, p := r.contestState(), contestKind(rule), rule.plan()
	save := func() {
		if err := r.g.srv.db.setJSONOption("contest:"+r.g.id, c); err != nil {
			log.Printf("%s: contest: %v", r.g.id, err)
		}
	}
	end := p.last(now)
	if c.Kind != kind || c.Start.IsZero() || rule.Since.After(c.Start) { // new or changed
		c.Kind, c.Start = kind, now
		save()
		return
	}
	if !end.After(c.Start) {
		return
	}
	list, err := r.contestScores(ctx, kind, c.Start, end)
	if err != nil {
		log.Printf("%s: contest: %v", r.g.id, err)
		return
	}
	if len(list) > 0 && int64(len(list)) >= rule.Options["players"] {
		first := list[:min(3, len(list))]
		c.Past = append([]contestPast{{kind, end, first}}, c.Past[:min(len(c.Past), 19)]...)
		lines := append(contestLines(kind, list), "", "")
		r.audit("contest", "%s", strings.Join(contestLines(kind, list), ", "))
		r.g.auto.fire(event{kind: "contest_end", name: first[0].Name, more: []string{"{first}", lines[0], "{second}", lines[1], "{third}", lines[2]}})
	}
	c.Start = end
	save()
}

func (r *ruleBook) contestView(now time.Time) map[string]any {
	c, rule := r.contestState(), r.current().Rules[contestRule]
	out := map[string]any{"kind": c.Kind, "past": c.Past, "on": rule.On}
	if c.Past == nil {
		out["past"] = []contestPast{}
	}
	if rule.On && !c.Start.IsZero() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := r.contestScores(ctx, c.Kind, c.Start, now)
		r.done(err)
		if list == nil {
			list = []contestScore{}
		}
		p := rule.plan()
		out["now"], out["start"], out["end"] = list[:min(10, len(list))], c.Start, p.next(now)
	}
	return out
}
