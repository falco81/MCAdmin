package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Optimization of a running game. The browser finds settings of blocks that cost a lot and proposes other values,
// the administrator confirms them. Here the world is copied, every value is written by the commands of the game,
// read again, and remembered so that it can be given back without any copy of the world.

const maxOptimized = 3000

type optTarget struct {
	Kind string       `json:"kind"` // block, file (a line of a configuration) or setting (server.properties)
	Dim  string       `json:"dim,omitempty"`
	X    int          `json:"x"`
	H    int          `json:"h"`
	Y    int          `json:"y"`
	ID   string       `json:"id"`  // of the block, the path of the file or the key
	Key  string       `json:"key"` // of the group in the plan
	Name string       `json:"name"`
	From string       `json:"from"` // values as people read them, for files and settings the real ones
	To   string       `json:"to"`
	Line int          `json:"line,omitempty"` // of a file, from 0
	Do   []dataChange `json:"do,omitempty"`
	Undo []dataChange `json:"undo,omitempty"`
	// What came out: done, kept (the block has it after a while), refused, changed (somebody has changed it since), back
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

type optPlan struct {
	Name    string          `json:"name"`
	Time    time.Time       `json:"time"`
	By      string          `json:"by"`
	State   string          `json:"state"` // copy, write, check, done, back, failed
	Copy    string          `json:"copy,omitempty"`
	Error   string          `json:"error,omitempty"`
	Before  json.RawMessage `json:"before,omitempty"` // numbers of the scans, only the browser understands them
	After   json.RawMessage `json:"after,omitempty"`
	Targets []*optTarget    `json:"targets"`
	Done    int             `json:"done"`
	Restart bool            `json:"restart"` // something works only after a restart
}

type optRun struct {
	mu   sync.Mutex
	plan *optPlan // that is being written or given back now
}

func (c *Config) planFile(id, name string) string {
	return filepath.Join(c.ticksDir(id), "plan-"+name+".json")
}

func (g *Game) savePlan(p *optPlan) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeFile(g.srv.cfg.planFile(g.id, p.Name), strings.NewReader(string(b)))
}

func (g *Game) plan(name string) (*optPlan, error) {
	if !planForm.MatchString(name) {
		return nil, codeError("bad_name")
	}
	b, err := os.ReadFile(g.srv.cfg.planFile(g.id, name))
	if err != nil {
		return nil, codeError("no_file")
	}
	p := &optPlan{}
	return p, json.Unmarshal(b, p)
}

var (
	planForm = regexp.MustCompile(`^\d{8}-\d{6}$`)
	ruleKey  = regexp.MustCompile(`^[a-z0-9_.-]+:[A-Za-z0-9_./|:#-]{1,200}$`)
)

/* ---- values that the administrator has decided for ever ---- */

func (s *server) rulesFile() string { return filepath.Join(s.cfg.GameDir, "optimize-rules.json") }

func (s *server) optRules() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if b, err := os.ReadFile(s.rulesFile()); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

/* ---- the running game ---- */

// dataMany reads data of more blocks at once.
func (b *bridge) dataMany(a *arguments) (any, error) {
	var list []struct {
		Dim     string
		X, H, Y int
		Path    string
	}
	if json.Unmarshal([]byte(a.text()), &list) != nil || len(list) > 60 {
		return nil, errValue
	}
	out := make([]string, len(list))
	for i, x := range list {
		v, err := b.dataText(&arguments{[]string{"block", x.Dim, strconv.Itoa(x.X), strconv.Itoa(x.H), strconv.Itoa(x.Y), "", x.Path}})
		var no *refusal
		if err != nil && !errors.As(err, &no) {
			return nil, err
		}
		if m, ok := v.(map[string]string); ok && err == nil {
			out[i] = m["text"]
		}
	}
	return out, nil
}

/* ---- writing ---- */

func sameData(a, b string) bool {
	x, _, err := parseSNBT(a)
	y, _, err2 := parseSNBT(b)
	return err == nil && err2 == nil && writeSorted(x) == writeSorted(y)
}

// writeSorted writes data always in the same order, whole numbers without their size.
func writeSorted(v any) string {
	switch x := v.(type) {
	case compound:
		l := []string{}
		for k, e := range x {
			l = append(l, snbtQuote(k)+":"+writeSorted(e))
		}
		slices.Sort(l)
		return "{" + strings.Join(l, ",") + "}"
	case []any:
		l := []string{}
		for _, e := range x {
			l = append(l, writeSorted(e))
		}
		return "[" + strings.Join(l, ",") + "]"
	case int8, int16, int32, int64:
		return strconv.FormatInt(asInt(x), 10)
	}
	return writeSNBT(v)
}

// valueAt reads one value of a block. Nothing comes when it is not there.
func (g *Game) valueAt(ctx context.Context, t *optTarget, path string) (string, error) {
	b, err := g.ask(ctx, "nbt", "block", t.Dim, t.X, t.H, t.Y, "", path)
	var no *refusal
	if errors.As(err, &no) && no.code == "game_says" {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var v struct{ Text string }
	return v.Text, json.Unmarshal(b, &v)
}

// write puts the new or the old values into one target.
func (g *Game) writeTarget(ctx context.Context, t *optTarget, list []dataChange, from, to string) error {
	switch t.Kind {
	case "block":
		j, _ := json.Marshal(list)
		_, err := g.ask(ctx, "nbtset", "block", t.Dim, t.X, t.H, t.Y, "", string(j))
		return err
	case "file":
		root, err := os.OpenRoot(g.srv.cfg.playDir(g.id))
		if err != nil {
			return err
		}
		defer root.Close()
		p, ok := cleanPath(t.ID)
		if !ok {
			return codeError("bad_name")
		}
		b, err := root.ReadFile(p)
		if err != nil {
			return codeError("no_file")
		}
		lines := strings.Split(string(b), "\n")
		at := t.Line
		if at < 0 || at >= len(lines) || strings.TrimRight(lines[at], "\r") != from {
			if at = slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, "\r") == from }); at < 0 {
				return codeError("file_changed")
			}
		}
		lines[at] = to + lines[at][len(strings.TrimRight(lines[at], "\r")):]
		return root.WriteFile(p, []byte(strings.Join(lines, "\n")), 0644)
	case "setting":
		x := findSetting(t.ID)
		if x == nil || to != "" && !x.check(to) {
			return codeError("bad_value")
		}
		g.confMu.Lock()
		defer g.confMu.Unlock()
		c, err := g.srv.cfg.gameConfig(g.id)
		if err != nil {
			return err
		}
		c.set(x.Key, to)
		return g.srv.cfg.saveGameConfig(g.id, c)
	}
	return codeError("bad_value")
}

func (t *optTarget) refuse(state string, err error) bool {
	var no *refusal
	var c codeError
	switch {
	case errors.As(err, &no):
		t.State, t.Why = state, strings.TrimSpace(no.code+" "+no.detail)
	case errors.As(err, &c):
		t.State, t.Why = state, string(c)
	default:
		return false
	}
	return true
}

func (g *Game) step(p *optPlan, f func()) {
	g.opt.mu.Lock()
	f()
	g.opt.mu.Unlock()
}

// carry writes a plan. The journal is on the disk before the first change.
func (g *Game) carry(p *optPlan, keep bool) {
	ctx, cancel := context.WithTimeout(g.srv.ctx, time.Hour)
	defer cancel()
	err := func() error {
		if err := g.savePlan(p); err != nil {
			return err
		}
		if keep {
			free, err := g.hold("snapshot")
			if err != nil {
				return err
			}
			err = g.keepCopy(ctx, "-optimize")
			free()
			if err != nil {
				return err
			}
			g.step(p, func() { p.Copy = "optimize" })
		}
		g.step(p, func() { p.State = "write" })
		if err := g.savePlan(p); err != nil {
			return err
		}
		for i, t := range p.Targets {
			err := g.writeTarget(ctx, t, t.Do, t.From, t.To)
			g.step(p, func() {
				t.State = "done"
				p.Done++
			})
			if err != nil {
				ok := false
				g.step(p, func() { ok = t.refuse("refused", err) })
				if !ok {
					return err
				}
			}
			if i%25 == 24 {
				g.savePlan(p)
			}
		}
		// A block may give the value back or limit it. Then it is not what was wanted and people must know.
		g.step(p, func() { p.State, p.Done = "check", 0 })
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		for _, t := range p.Targets {
			state, why := "kept", ""
			if t.Kind == "block" && t.State == "done" {
				for _, c := range t.Do {
					if c.Value == nil {
						continue
					}
					now, err := g.valueAt(ctx, t, c.Path)
					if err != nil {
						return err
					}
					if !sameData(now, *c.Value) {
						state, why = "limited", shorten(now, 100)
					}
				}
			}
			g.step(p, func() {
				if t.State == "done" {
					t.State, t.Why = state, why
				}
				p.Done++
			})
		}
		return nil
	}()
	g.finish(p, "done", err)
}

// giveBack returns everything that still is as the plan has left it.
func (g *Game) giveBack(p *optPlan) {
	ctx, cancel := context.WithTimeout(g.srv.ctx, time.Hour)
	defer cancel()
	err := func() error {
		for _, t := range slices.Backward(p.Targets) {
			if !slices.Contains([]string{"done", "kept", "limited"}, t.State) {
				g.step(p, func() { p.Done++ })
				continue
			}
			state := "back"
			if t.Kind == "block" && t.State != "limited" {
				for _, c := range t.Do {
					if c.Value == nil {
						continue
					}
					now, err := g.valueAt(ctx, t, c.Path)
					if err != nil {
						return err
					}
					if !sameData(now, *c.Value) {
						state = "changed" // it belongs to somebody else now
					}
				}
			}
			var err error
			if state == "back" {
				err = g.writeTarget(ctx, t, t.Undo, t.To, t.From)
			}
			ok := true
			g.step(p, func() {
				t.State = state
				p.Done++
				if err != nil {
					ok = t.refuse("changed", err)
				}
			})
			if !ok {
				return err
			}
		}
		return nil
	}()
	g.finish(p, "back", err)
}

func (g *Game) finish(p *optPlan, state string, err error) {
	g.opt.mu.Lock()
	p.State, p.Error = state, ""
	if err != nil {
		p.State = "failed"
		p.Error = "no_answer"
		var no *refusal
		var c codeError
		if errors.As(err, &no) {
			p.Error = no.code
		} else if errors.As(err, &c) {
			p.Error = string(c)
		} else {
			log.Printf("%s: optimization: %v", g.id, err)
		}
	}
	g.opt.plan = nil
	g.opt.mu.Unlock()
	if err := g.savePlan(p); err != nil {
		log.Printf("%s: optimization: %v", g.id, err)
	}
}

/* ---- the web ---- */

// configLine is a number in a configuration of a mod that may say how often something works.
type configLine struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Text  string `json:"text"`
	Key   string `json:"key"`
	Value string `json:"value"`
	About string `json:"about"` // the comment above it
	Min   string `json:"min"`
	Max   string `json:"max"`
}

var (
	numberLine  = regexp.MustCompile(`^\s*"?([A-Za-z0-9_. -]{2,80}?)"?\s*[=:]\s*(-?\d+)\s*,?\s*(#.*)?$`)
	tableLine   = regexp.MustCompile(`^\s*\[+([^\]]+)\]+\s*$`)
	speedyKey   = regexp.MustCompile(`(?i)interval|delay|cooldown|period|frequency|tick|speed|rate`)
	rangeLine   = regexp.MustCompile(`(?i)range:?\s*(?:(-?\d+)\s*~\s*(-?\d+)|>\s*=?\s*(-?\d+)|<\s*=?\s*(-?\d+))`)
	configFiles = regexp.MustCompile(`(?i)\.(toml|json5?|cfg|properties|conf)$`)
)

// configLines looks for such numbers in files of one mod.
func (g *Game) configLines(mod string) []configLine {
	out := []configLine{}
	play := g.srv.cfg.playDir(g.id)
	dirs := []string{"config", "defaultconfigs"}
	if w, err := g.worldDir(); err == nil {
		dirs = append(dirs, path.Join(filepath.Base(w), "serverconfig"))
	}
	plain := func(s string) string {
		return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(s))
	}
	mod = plain(mod)
	if len(mod) < 2 {
		return out
	}
	for _, d := range dirs {
		filepath.WalkDir(filepath.Join(play, d), func(p string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() || len(out) > 400 || !configFiles.MatchString(p) {
				return nil
			}
			rel, _ := filepath.Rel(play, p)
			if !strings.Contains(plain(filepath.ToSlash(rel)), mod) {
				return nil
			}
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			b, err := io.ReadAll(io.LimitReader(f, 1<<20))
			f.Close()
			if err != nil {
				return nil
			}
			about, table := []string{}, ""
			for i, l := range strings.Split(string(b), "\n") {
				l = strings.TrimRight(l, "\r")
				if t := strings.TrimSpace(l); strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//") {
					about = append(about, strings.TrimSpace(strings.TrimLeft(t, "#/ ")))
					continue
				}
				if m := tableLine.FindStringSubmatch(l); m != nil {
					table = m[1]
				}
				if m := numberLine.FindStringSubmatch(l); m != nil && speedyKey.MatchString(table+"."+m[1]) {
					x := configLine{File: filepath.ToSlash(rel), Line: i, Text: l, Key: strings.Trim(table+"."+m[1], "."), Value: m[2]}
					all := strings.Join(append(about, m[3]), "\n")
					if r := rangeLine.FindStringSubmatch(all); r != nil {
						x.Min, x.Max = r[1]+r[3], r[2]+r[4]
					}
					x.About = shorten(strings.Join(slices.DeleteFunc(about, func(s string) bool { return rangeLine.MatchString(s) }), " "), 400)
					out = append(out, x)
				}
				about = nil
			}
			return nil
		})
	}
	return out
}

func (s *server) getOptimize(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	if mod := r.URL.Query().Get("mod"); mod != "" {
		reply(w, g.configLines(mod))
		return
	}
	if name := r.URL.Query().Get("plan"); name != "" {
		g.opt.mu.Lock()
		defer g.opt.mu.Unlock()
		if p := g.opt.plan; p != nil && p.Name == name {
			reply(w, p)
			return
		}
		p, err := g.plan(name)
		if err != nil {
			gameFail(w, err)
			return
		}
		reply(w, p)
		return
	}
	type head struct {
		*optPlan
		Targets int            `json:"targets"`
		Groups  map[string]int `json:"groups"`
	}
	list := []head{}
	l, _ := filepath.Glob(filepath.Join(s.cfg.ticksDir(g.id), "plan-*.json"))
	slices.Sort(l)
	slices.Reverse(l)
	for _, f := range l[:min(30, len(l))] {
		if p, err := g.plan(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "plan-"), ".json")); err == nil {
			h := head{optPlan: p, Targets: len(p.Targets), Groups: map[string]int{}}
			for _, t := range p.Targets {
				h.Groups[t.State]++
			}
			list = append(list, h)
		}
	}
	out := map[string]any{"rules": s.optRules(), "plans": list}
	g.opt.mu.Lock()
	if p := g.opt.plan; p != nil {
		out["now"] = map[string]any{"name": p.Name, "state": p.State, "done": p.Done, "whole": len(p.Targets)}
	}
	g.opt.mu.Unlock()
	reply(w, out)
}

func (s *server) postOptimize(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, Name, Key string
		Value             json.RawMessage
		Blocks            json.RawMessage
		Targets           []*optTarget
		Before, After     json.RawMessage
		Copy              bool
	}
	if !readLarge(w, r, &in, 16<<20) {
		return
	}
	switch in.Action {
	case "read":
		v, err := g.ask(r.Context(), "nbtmany", string(in.Blocks))
		if err != nil {
			gameFail(w, err)
			return
		}
		reply(w, v)
	case "rule":
		if !ruleKey.MatchString(in.Key) || len(in.Value) > 200 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		s.making.Lock()
		defer s.making.Unlock()
		rules := s.optRules()
		if len(in.Value) == 0 || string(in.Value) == "null" {
			delete(rules, in.Key)
		} else {
			rules[in.Key] = in.Value
		}
		b, _ := json.MarshalIndent(rules, "", "  ")
		if err := writeFile(s.rulesFile(), strings.NewReader(string(b))); err != nil {
			oops(w, err)
			return
		}
		s.log(a, "setting", "optimize: %s = %s", in.Key, string(in.Value))
		reply(w, map[string]bool{"ok": true})
	case "apply":
		if len(in.Targets) == 0 || len(in.Targets) > maxOptimized || len(in.Before) > 200000 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		p := &optPlan{Name: time.Now().Format("20060102-150405"), Time: time.Now().UTC(), By: a.Name, State: "copy", Before: in.Before, Targets: in.Targets}
		for _, t := range in.Targets {
			t.State, t.Why = "", ""
			p.Restart = p.Restart || t.Kind != "block"
			bad := t.Kind == "block" && len(t.Do) == 0 || t.Kind == "file" && (strings.ContainsAny(t.To, "\r\n") || !configFiles.MatchString(t.ID)) || !slices.Contains([]string{"block", "file", "setting"}, t.Kind)
			if bad {
				fail(w, http.StatusBadRequest, "bad_value")
				return
			}
		}
		if !g.controlled() {
			gameFail(w, errNoBridge)
			return
		}
		g.opt.mu.Lock()
		if g.opt.plan != nil {
			g.opt.mu.Unlock()
			fail(w, http.StatusConflict, "busy")
			return
		}
		g.opt.plan = p
		g.opt.mu.Unlock()
		if err := os.MkdirAll(s.cfg.ticksDir(g.id), 0755); err != nil {
			oops(w, err)
			return
		}
		s.log(a, "optimize", "%s: %d", g.info().Name, len(p.Targets))
		go g.carry(p, in.Copy)
		reply(w, map[string]string{"name": p.Name})
	case "back", "after":
		g.opt.mu.Lock()
		defer g.opt.mu.Unlock()
		if g.opt.plan != nil {
			fail(w, http.StatusConflict, "busy")
			return
		}
		p, err := g.plan(in.Name)
		if err != nil {
			gameFail(w, err)
			return
		}
		if in.Action == "after" {
			if len(in.After) > 200000 {
				fail(w, http.StatusBadRequest, "bad_value")
				return
			}
			p.After = in.After
			if err := g.savePlan(p); err != nil {
				oops(w, err)
				return
			}
			reply(w, map[string]bool{"ok": true})
			return
		}
		if !g.controlled() {
			gameFail(w, errNoBridge)
			return
		}
		p.State, p.Done = "undo", 0
		g.opt.plan = p
		s.log(a, "optimize_back", "%s: %s", g.info().Name, fmt.Sprint(len(p.Targets)))
		go g.giveBack(p)
		reply(w, map[string]bool{"ok": true})
	default:
		fail(w, http.StatusBadRequest, "bad_request")
	}
}
