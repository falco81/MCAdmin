package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Where the time of the game goes. The game measures itself with its own profiler and writes an archive with
// a tree of times and lists of everything in the world. The archive goes to the browser as it is, all counting
// and drawing happens there.

const (
	tickSeconds = 10 // the profiler of the game measures this long, always
	keptTicks   = 10
)

type tickRun struct {
	mu      sync.Mutex
	running bool
	began   time.Time
	seconds int // of the whole measurement
	problem string
	detail  string
	last    string
}

// tickNotes is what the archive of the game does not say.
type tickNotes struct {
	Name    string          `json:"name"`
	Time    time.Time       `json:"time"`
	Version string          `json:"version"`
	MC      string          `json:"mc"`
	Loader  string          `json:"loader"`
	Memory  int             `json:"memory"`
	Args    string          `json:"args"`
	View    int             `json:"view"`
	Sim     int             `json:"sim"`
	Players int             `json:"players"`
	Dims    map[string]int  `json:"dims"`    // players in dimensions
	Seconds int             `json:"seconds"` // how long single things were measured, 0 for not at all
	Exact   json.RawMessage `json:"exact"`   // the slowest single things, measured by Forge or NeoForge
	MSPT    float64         `json:"mspt"`
	Rate    float64         `json:"rate"`
}

func (c *Config) ticksDir(id string) string { return filepath.Join(c.serverDir(id), "ticks") }

/* ---- the running game ---- */

var trackedLine = regexp.MustCompile(`([a-z0-9_.-]+:[a-z0-9_./-]+) - ([a-z0-9_.-]+:[a-z0-9_./-]+) \[(-?\d+), (-?\d+), (-?\d+)\]: ([\d.,]+)\s?(μs|µs|ms)`)

type trackedThing struct {
	Kind string  `json:"kind"` // box or npc
	ID   string  `json:"id"`
	Dim  string  `json:"dim"`
	X    int     `json:"x"`
	H    int     `json:"h"`
	Y    int     `json:"y"`
	US   float64 `json:"us"`
}

func trackedIn(kind, s string) []trackedThing {
	out := []trackedThing{}
	for _, m := range trackedLine.FindAllStringSubmatch(s, -1) {
		x := trackedThing{Kind: kind, ID: m[1], Dim: m[2]}
		x.X, _ = strconv.Atoi(m[3])
		x.H, _ = strconv.Atoi(m[4])
		x.Y, _ = strconv.Atoi(m[5])
		x.US, _ = strconv.ParseFloat(strings.ReplaceAll(m[6], ",", "."), 64)
		if m[7] == "ms" {
			x.US *= 1000
		}
		out = append(out, x)
	}
	return out
}

func (b *bridge) tracker() string {
	for _, d := range []struct{ dir, command string }{{"neoforged/neoforge", "neoforge"}, {"neoforged/forge", "forge"}, {"minecraftforge/forge", "forge"}} {
		if l, _ := filepath.Glob(filepath.Join(b.dir, "libraries/net", d.dir, "*")); len(l) > 0 {
			return d.command
		}
	}
	return ""
}

// measure starts the profiler. Its answer says how the results come.
func (b *bridge) measure() (any, error) {
	command, how := "perf start", "perf"
	if !b.since("1.17") {
		command, how = "debug start", "debug"
	}
	if !b.since("1.14.4") {
		return nil, &refusal{"ticks_old", ""}
	}
	s, err := b.work.run(command)
	if err != nil {
		return nil, err
	}
	if !regexp.MustCompile(`(?i)started`).MatchString(s) {
		return nil, says(s)
	}
	if t := b.tracker(); t != "" {
		for _, k := range []string{"entity", "blockentity"} {
			b.work.run(t + " track start " + k + " " + strconv.Itoa(tickSeconds))
		}
	}
	return how, nil
}

func (b *bridge) measured(how string) (any, error) {
	if how == "debug" {
		for _, c := range []string{"debug stop", "debug report"} {
			if _, err := b.work.run(c); err != nil {
				return nil, err
			}
		}
	}
	out := []trackedThing{}
	if t := b.tracker(); t != "" {
		for command, kind := range map[string]string{"entity": "npc", "blockentity": "box"} {
			s, err := b.work.run(t + " track " + command)
			if err != nil {
				return nil, err
			}
			out = append(out, trackedIn(kind, s)...)
		}
	}
	return out, nil
}

// killNear removes creatures or things of one kind in a small area, never players.
func (b *bridge) killNear(a *arguments) (any, error) {
	dim := a.dim()
	id, err := a.thing()
	if err != nil {
		return nil, err
	}
	x, z, w := a.int(), a.int(), min(256, max(1, a.int()))
	keep := a.int()
	if id == "minecraft:player" {
		return nil, errValue
	}
	who := "type=" + id + ",x=" + strconv.Itoa(x) + ",y=-2048,z=" + strconv.Itoa(z) + ",dx=" + strconv.Itoa(w-1) + ",dy=4096,dz=" + strconv.Itoa(w-1) + ",tag=!mcadmin_figure"
	n := 0
	err = b.loaded(dim, x, z, x+w-1, z+w-1, func() error {
		have, err := b.count("@e[" + who + "]")
		if err != nil || have <= keep {
			return err
		}
		n = have - keep
		_, err = b.do("execute in " + dim + " run kill @e[" + who + ",sort=random,limit=" + strconv.Itoa(n) + "]")
		return err
	})
	return n, err
}

/* ---- the web service ---- */

// newestIn finds an archive that appeared after a moment and is written to the end.
func newestIn(ctx context.Context, since time.Time, patterns ...string) (string, error) {
	size, last := int64(-1), ""
	for {
		found, at := "", since.Add(-2*time.Second)
		for _, p := range patterns {
			l, _ := filepath.Glob(p)
			for _, f := range l {
				if t := modTime(f); t.After(at) {
					found, at = f, t
				}
			}
		}
		if fi, err := os.Stat(found); found != "" && err == nil {
			if fi.Size() > 0 && fi.Size() == size && found == last {
				if z, err := zip.OpenReader(found); err == nil {
					z.Close()
					return found, nil
				} else if strings.HasSuffix(found, ".txt") {
					return found, nil
				}
			}
			size, last = fi.Size(), found
		}
		select {
		case <-ctx.Done():
			return "", &refusal{"ticks_none", ""}
		case <-time.After(700 * time.Millisecond):
		}
	}
}

// measureThings lets the program inside of the game measure every single block and creature. False means that it
// is not there: the instance was started without it.
func (g *Game) measureThings(ctx context.Context, name string, seconds int, sample bool) (bool, error) {
	dir := g.srv.cfg.ticksDir(g.id)
	ask, result := filepath.Join(dir, "ask"), filepath.Join(dir, name+".meter")
	if g.info().Unmeter || !isFile(g.srv.cfg.Meter) {
		return false, nil
	}
	if err := os.WriteFile(ask+".new", []byte(name+" "+strconv.Itoa(seconds)+" "+cond(sample, "1", "0")), 0644); err != nil {
		return false, err
	}
	if err := os.Rename(ask+".new", ask); err != nil {
		return false, err
	}
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		if isFile(result) {
			return true, nil
		}
		if i == 12 && isFile(ask) { // nobody has taken the question
			os.Remove(ask)
			return false, nil
		}
		if i > (seconds+120)*3 {
			return false, nil
		}
	}
}

func (g *Game) measureTicks(seconds int, sample bool) {
	t := &g.ticks
	err := func() error {
		ctx, cancel := context.WithTimeout(g.srv.ctx, 10*time.Minute)
		defer cancel()
		play, name := g.srv.cfg.playDir(g.id), time.Now().Format("20060102-150405")
		single, err := g.measureThings(ctx, name, seconds, sample)
		if err != nil {
			return err
		}
		began := time.Now()
		b, err := g.ask(ctx, "measure")
		if err != nil {
			return err
		}
		var how string
		json.Unmarshal(b, &how)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After((tickSeconds + 1) * time.Second):
		}
		exact, err := g.ask(ctx, "measured", how)
		if err != nil {
			return err
		}
		dir := g.srv.cfg.ticksDir(g.id)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		to := filepath.Join(dir, name+".zip")
		if how == "perf" {
			from, err := newestIn(ctx, began, filepath.Join(play, "debug/profiling/*.zip"))
			if err != nil {
				return err
			}
			if err := os.Rename(from, to); err != nil {
				return err
			}
		} else {
			times, err := newestIn(ctx, began, filepath.Join(play, "debug/profile-results-*.txt"))
			if err != nil {
				return err
			}
			report, err := newestIn(ctx, began, filepath.Join(play, "debug/debug-report-*.zip"))
			if err != nil {
				return err
			}
			if err := joinReport(to, times, report); err != nil {
				return err
			}
			os.Remove(times)
			os.Remove(report)
		}
		if !single {
			seconds = 0
		}
		n := g.info()
		notes := tickNotes{Name: name, Time: began.UTC(), Version: n.label(), MC: n.MC, Loader: n.Loader, Seconds: seconds, Memory: n.Memory, Args: n.Args, Exact: exact, Dims: map[string]int{}}
		if c, err := g.srv.cfg.gameConfig(g.id); err == nil {
			notes.View, _ = strconv.Atoi(c.get("view-distance"))
			notes.Sim, _ = strconv.Atoi(c.get("simulation-distance"))
		}
		if st := g.now(); st != nil {
			notes.Players, notes.MSPT, notes.Rate = len(st.Players), st.MSPT, st.Rate
			for _, p := range st.Players {
				notes.Dims[p.Dim]++
			}
		}
		j, _ := json.Marshal(notes)
		if err := os.WriteFile(filepath.Join(dir, name+".json"), j, 0644); err != nil {
			return err
		}
		if l := g.tickRuns(); len(l) > keptTicks {
			for _, x := range l[keptTicks:] {
				os.Remove(filepath.Join(dir, x.Name+".zip"))
				os.Remove(filepath.Join(dir, x.Name+".json"))
				os.Remove(filepath.Join(dir, x.Name+".meter"))
			}
		}
		t.mu.Lock()
		t.last = name
		t.mu.Unlock()
		return nil
	}()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.running = false
	if err != nil {
		t.problem, t.detail = "ticks_none", ""
		var no *refusal
		if errors.As(err, &no) {
			t.problem, t.detail = no.code, no.detail
		} else {
			log.Printf("%s: measuring of ticks: %v", g.id, err)
		}
	}
}

// joinReport makes one archive of the two files that older versions write.
func joinReport(to, times, report string) error {
	z, err := zip.OpenReader(report)
	if err != nil {
		return err
	}
	defer z.Close()
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	defer f.Close()
	w := zip.NewWriter(f)
	for _, x := range z.File {
		if strings.HasSuffix(x.Name, ".csv") {
			if err := w.Copy(x); err != nil {
				return err
			}
		}
	}
	b, err := os.ReadFile(times)
	if err != nil {
		return err
	}
	p, err := w.Create("profiling.txt")
	if err != nil {
		return err
	}
	if _, err := io.WriteString(p, string(b)); err != nil {
		return err
	}
	return w.Close()
}

// tickRuns lists the kept measurements, the newest first.
func (g *Game) tickRuns() []tickNotes {
	out := []tickNotes{}
	l, _ := filepath.Glob(filepath.Join(g.srv.cfg.ticksDir(g.id), "*.json"))
	slices.Sort(l)
	slices.Reverse(l)
	for _, p := range l {
		var n tickNotes
		if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &n) == nil && isFile(strings.TrimSuffix(p, ".json")+".zip") {
			n.Name = strings.TrimSuffix(filepath.Base(p), ".json")
			out = append(out, n)
		}
	}
	return out
}

func (s *server) getTicks(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	if name := r.URL.Query().Get("file"); name != "" {
		if !regexp.MustCompile(`^\d{8}-\d{6}$`).MatchString(name) {
			fail(w, http.StatusBadRequest, "bad_name")
			return
		}
		if r.URL.Query().Get("things") == "1" {
			b, err := os.ReadFile(filepath.Join(s.cfg.ticksDir(g.id), name+".meter"))
			if err != nil {
				fail(w, http.StatusNotFound, "no_file")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Cache-Control", "private, max-age=86400")
			w.Write(b)
			return
		}
		f, err := os.Open(filepath.Join(s.cfg.ticksDir(g.id), name+".zip"))
		if err != nil {
			fail(w, http.StatusNotFound, "no_file")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="ticks-`+name+`.zip"`)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, "", modTime(f.Name()), f)
		return
	}
	t := &g.ticks
	t.mu.Lock()
	out := map[string]any{"running": t.running, "last": t.last, "error": t.problem, "detail": t.detail, "seconds": t.seconds}
	if t.running {
		out["since"] = time.Since(t.began).Seconds()
	}
	t.mu.Unlock()
	out["runs"] = g.tickRuns()
	reply(w, out)
}

func (s *server) postTicks(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, Dim, ID   string
		X, Y, Width, Keep int
		Seconds           int
		Sample            bool
	}
	if !readLarge(w, r, &in, 10000) {
		return
	}
	switch in.Action {
	case "start":
		if !g.controlled() {
			gameFail(w, errNoBridge)
			return
		}
		t := &g.ticks
		t.mu.Lock()
		if t.running {
			t.mu.Unlock()
			fail(w, http.StatusConflict, "busy")
			return
		}
		in.Seconds = min(max(in.Seconds, 5), 120)
		t.running, t.began, t.problem, t.detail = true, time.Now(), "", ""
		t.seconds = in.Seconds + tickSeconds + 8
		t.mu.Unlock()
		go g.measureTicks(in.Seconds, in.Sample)
		reply(w, map[string]bool{"ok": true})
	case "thin":
		v, err := g.ask(r.Context(), "killnear", in.Dim, in.ID, in.X, in.Y, in.Width, max(0, in.Keep))
		if err != nil {
			gameFail(w, err)
			return
		}
		s.log(a, "edit", "%s: %s %s %d %d", g.info().Name, in.ID, in.Dim, in.X, in.Y)
		reply(w, map[string]any{"ok": true, "result": v})
	default:
		fail(w, http.StatusBadRequest, "bad_request")
	}
}
