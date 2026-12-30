package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Player is somebody who is in the game now. The map is a plane, so Y is the coordinate Z of the game and H is the height.
type Player struct {
	ID      int     `json:"id"`
	UUID    string  `json:"uuid"`
	Name    string  `json:"name"`
	IP      string  `json:"ip"`
	Life    int     `json:"life"`
	LifeMax int     `json:"lifeMax"`
	Food    int     `json:"mana"`
	FoodMax int     `json:"manaMax"`
	Level   int     `json:"level"`
	Dead    bool    `json:"dead"`
	Mode    int     `json:"mode"` // 0 survival, 1 creative, 2 adventure, 3 spectator
	Dim     string  `json:"dim"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	H       float64 `json:"h"`
	Held    string  `json:"held"`
	Tag     string  `json:"tag"` // of the role, as the game shows it now
	Powers  string  `json:"powers"`
	Sure    bool    `json:"sure"` // Mojang has verified the name

	Since time.Time `json:"since"`
	Role  string    `json:"role,omitempty"`
}

// Boss is a boss that is alive now.
type Boss struct {
	Name    string  `json:"name"`
	Life    int     `json:"life"`
	LifeMax int     `json:"lifeMax"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	H       float64 `json:"h"`
}

const fullRate = 20 // ticks per second

// State is what the bridge of the game sends every second, see bridge.go.
type State struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Rate    float64  `json:"rate"`
	MSPT    float64  `json:"mspt"`
	Seed    string   `json:"seed"`
	Mode    int      `json:"mode"` // difficulty
	Hard    bool     `json:"hard"` // hardcore
	Day     bool     `json:"day"`
	Time    float64  `json:"time"` // ticks since the sunrise
	Days    int64    `json:"days"`
	Moon    int      `json:"moon"`
	Max     int      `json:"max"`
	SpawnX  int      `json:"spawnX"`
	SpawnY  int      `json:"spawnY"`
	SpawnH  int      `json:"spawnH"`
	Events  []string `json:"events"`
	Done    []string `json:"done"`
	Players []Player `json:"players"`
	Bosses  []Boss   `json:"bosses"`
	NPCs    int      `json:"npcs"`
	Items   int      `json:"items"`
}

// Game is one game server as the web service sees it.
type Game struct {
	srv    *server
	id     string
	end    context.CancelFunc
	confMu sync.Mutex // one change of server.properties at a time

	shownMu sync.Mutex
	shown   map[string]shown // longer texts by player

	mu       sync.RWMutex
	inst     *instance
	conn     net.Conn
	pid      int
	since    int64
	version  string
	bridge   bool
	behind   bool // the part beside the game is older than this program
	ready    bool
	progress string
	trouble  string
	fell     int64 // when the game ended by itself
	state    *State
	ticks    tickRun
	opt      optRun
	lines    []consoleLine
	last     int64 // number of the newest line that was processed
	waiting  map[int64]chan answer
	nextID   int64
	busy     string // work that must not be disturbed: start, stop, restart, load, new, snapshot

	empty time.Time         // since when nobody plays, only for watch
	here  map[string]*visit // by the key of the player, only for the loop of the connection
	rules ruleBook
	auto  messenger
	maps  worldMap
	lib   libraryState
	kinds kindShelf
	book  recipeState
	shelf shapeShelf

	accessMu sync.Mutex // lists of operators and the whitelist, see access.go
	mods     modShelf
}

type answer struct {
	data json.RawMessage
	err  error
}

var (
	errOffline  = errors.New("the game server is not running")
	errNoBridge = errors.New("the world cannot be controlled")
)

// refusal is an answer of the game with a code that the web interface translates.
type refusal struct{ code, detail string }

func (e *refusal) Error() string { return strings.TrimSpace(e.code + " " + e.detail) }

func (s *server) loadGames() error {
	list, err := s.cfg.instances()
	if err != nil {
		return err
	}
	for _, n := range list {
		if err := s.addGame(n); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) addGame(n *instance) error {
	ctx, end := context.WithCancel(s.ctx)
	g := &Game{srv: s, id: n.ID, inst: n, end: end, waiting: map[int64]chan answer{}, here: map[string]*visit{}}
	if err := g.rules.load(g); err != nil {
		end()
		return err
	}
	s.gamesMu.Lock()
	s.games[n.ID] = g
	s.gamesMu.Unlock()
	go g.run(ctx)
	if !s.quiet {
		go g.watch(ctx)
	}
	return nil
}

func (s *server) game(id string) *Game {
	s.gamesMu.RLock()
	defer s.gamesMu.RUnlock()
	return s.games[id]
}

// allGames returns the servers in the order in which they were made.
func (s *server) allGames() []*Game {
	s.gamesMu.RLock()
	out := []*Game{}
	for _, g := range s.games {
		out = append(out, g)
	}
	s.gamesMu.RUnlock()
	slices.SortFunc(out, func(a, b *Game) int {
		if c := a.info().Created.Compare(b.info().Created); c != 0 {
			return c
		}
		return strings.Compare(a.id, b.id)
	})
	return out
}

func (g *Game) info() instance { g.mu.RLock(); defer g.mu.RUnlock(); return *g.inst }

func (g *Game) change(f func(n *instance)) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := *g.inst
	f(&n)
	if err := g.srv.cfg.saveInstance(&n); err != nil {
		return err
	}
	g.inst = &n
	return nil
}

/* ---- the connection ---- */

func (g *Game) run(ctx context.Context) {
	for ctx.Err() == nil {
		c, err := dialServer(g.srv.cfg, g.id)
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
			continue
		}
		stop := context.AfterFunc(ctx, func() { c.Close() })
		go g.getLib(ctx) // pictures and models are ready before somebody looks
		g.listen(c)
		stop()
		c.Close()
		g.mu.Lock()
		if g.busy == "" && ctx.Err() == nil && !g.srv.quiet { // nobody has asked for the end
			g.fell = time.Now().Unix()
		}
		g.conn, g.ready, g.progress, g.state, g.pid = nil, false, "", nil, 0
		for id, w := range g.waiting {
			w <- answer{err: errOffline}
			delete(g.waiting, id)
		}
		g.mu.Unlock()
		if ctx.Err() == nil && !g.srv.quiet { // when only the web service ends, the players stay
			g.everybodyLeft()
		}
		g.srv.hub.markState()
	}
}

func (g *Game) listen(c net.Conn) {
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 256<<10), 64<<20)
	live := false
	for sc.Scan() {
		var m struct {
			T, Text, Error, Detail, Version, Progress, Trouble, Build string
			PID                                                       int
			Started, ID                                               int64
			Ready, Bridge, Old                                        bool
			Line                                                      consoleLine
			State                                                     json.RawMessage
			Data                                                      json.RawMessage
		}
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue
		}
		switch m.T {
		case "hello":
			g.mu.Lock()
			if g.since != m.Started {
				g.lines, g.last = nil, 0
			}
			g.fell = 0
			g.conn, g.pid, g.since, g.version, g.bridge, g.ready, g.progress, g.trouble = c, m.PID, m.Started, m.Version, m.Bridge, m.Ready, m.Progress, m.Trouble
			g.behind = m.Bridge && m.Build != bridgeBuild
			g.mu.Unlock()
			if m.Ready { // it was ready before this service connected
				go g.wake()
			}
		case "live":
			live = true
		case "line":
			g.mu.Lock()
			fresh := m.Line.N > g.last
			if fresh {
				g.last = m.Line.N
				if g.lines = append(g.lines, m.Line); len(g.lines) > keepLines {
					g.lines = append([]consoleLine(nil), g.lines[len(g.lines)-keepLines:]...)
				}
			}
			g.mu.Unlock()
			if fresh {
				if live {
					g.srv.hub.broadcast("console", map[string]any{"server": g.id, "line": m.Line})
				}
				if !g.srv.quiet && (live || time.Since(time.UnixMilli(m.Line.Time)) < time.Minute) { // written during a restart of the web service
					g.consoleLine(m.Line.Text)
				}
			}
			continue
		case "progress":
			g.mu.Lock()
			g.progress = m.Text
			g.mu.Unlock()
		case "ready":
			g.mu.Lock()
			g.ready, g.progress = true, ""
			g.mu.Unlock()
			go g.wake()
		case "trouble":
			g.mu.Lock()
			g.trouble = m.Text
			g.mu.Unlock()
			log.Printf("%s: %s", g.id, m.Text)
		case "state":
			st := &State{}
			if json.Unmarshal(m.State, st) != nil {
				continue
			}
			st.Players = slices.DeleteFunc(st.Players, notPlayer)
			sure := g.verified()
			for i := range st.Players {
				st.Players[i].IP, st.Players[i].Sure = bareIP(st.Players[i].IP), sure
			}
			g.mu.Lock()
			before := g.state
			g.state, g.ready, g.progress = st, true, ""
			g.mu.Unlock()
			if !g.srv.quiet {
				g.seen(before, st)
				g.tagPlayers(st)
				g.powerPlayers(st)
			}
		case "answer":
			g.mu.Lock()
			w := g.waiting[m.ID]
			delete(g.waiting, m.ID)
			g.mu.Unlock()
			if w != nil {
				a := answer{data: m.Data}
				if m.Error != "" {
					a.err = &refusal{m.Error, m.Detail}
				}
				w <- a
			}
			continue
		}
		g.srv.hub.markState()
	}
}

func (g *Game) write(kind, text string) error {
	g.mu.RLock()
	c := g.conn
	g.mu.RUnlock()
	if c == nil {
		return errOffline
	}
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := c.Write(pack(map[string]string{"kind": kind, "text": text}))
	return err
}

// console types a command into the console of the game.
func (g *Game) console(text string) error { return g.write("console", text) }

// ask sends a command to the program inside the game and waits for its answer.
func (g *Game) ask(ctx context.Context, args ...any) (json.RawMessage, error) {
	g.mu.Lock()
	if g.conn == nil {
		g.mu.Unlock()
		return nil, errOffline
	}
	if !g.bridge || g.state == nil {
		g.mu.Unlock()
		return nil, errNoBridge
	}
	g.nextID++
	id, w := g.nextID, make(chan answer, 1)
	g.waiting[id] = w
	g.mu.Unlock()
	defer func() { g.mu.Lock(); delete(g.waiting, id); g.mu.Unlock() }()
	line := strconv.FormatInt(id, 10)
	for _, a := range args {
		if on, ok := a.(bool); ok {
			a = map[bool]string{true: "1", false: "0"}[on]
		}
		line += "\t" + folds.Replace(strings.ToValidUTF8(fmt.Sprint(a), ""))
	}
	if err := g.write("game", line); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	select {
	case a := <-w:
		return a.data, a.err
	case <-ctx.Done():
		return nil, &refusal{"no_answer", ""}
	}
}

func (g *Game) controlled() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.conn != nil && g.bridge && g.state != nil
}

func (g *Game) online() bool { g.mu.RLock(); defer g.mu.RUnlock(); return g.conn != nil }

func (g *Game) isReady() bool { g.mu.RLock(); defer g.mu.RUnlock(); return g.conn != nil && g.ready }

// now returns the last state, nil when it is not known. It must not be changed.
func (g *Game) now() *State { g.mu.RLock(); defer g.mu.RUnlock(); return g.state }

func (g *Game) player(id int, name string) *Player {
	if st := g.now(); st != nil {
		for i := range st.Players {
			if p := &st.Players[i]; p.ID == id && (name == "" || p.Name == name) {
				return p
			}
		}
	}
	return nil
}

// verified tells whether Mojang checks names of players on this server.
func (g *Game) verified() bool {
	c, err := g.srv.cfg.gameConfig(g.id)
	return err == nil && c.get("online-mode") != "false"
}

// say writes to everybody.
func (g *Game) say(ctx context.Context, colour, text string) error {
	r, gr, b := rgb(colour)
	_, err := g.ask(ctx, "say", r, gr, b, text)
	if errors.Is(err, errNoBridge) {
		return g.console("say " + text)
	}
	return err
}

func (g *Game) tell(ctx context.Context, p *Player, colour, text string) error {
	r, gr, b := rgb(colour)
	_, err := g.ask(ctx, "tell", p.ID, p.Name, r, gr, b, text)
	return err
}

func (g *Game) kick(ctx context.Context, p *Player, why string) error {
	if why == "" {
		why = "You were disconnected by the administrator."
	}
	_, err := g.ask(ctx, "kick", p.ID, p.Name, why)
	return err
}

func rgb(c string) (int, int, int) {
	n, err := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32)
	if err != nil || len(strings.TrimPrefix(c, "#")) != 6 {
		return 255, 240, 20
	}
	return int(n >> 16), int(n >> 8 & 255), int(n & 255)
}

/* ---- what the web interface sees ---- */

type gameView struct {
	instance
	Port     int    `json:"port"`
	World    string `json:"world"`
	EULA     bool   `json:"eula"`
	Waits    bool   `json:"waits"` // mods have changed since the start
	JavaWant int    `json:"javaWant"`
	Status   string `json:"status"` // stopped, starting, running
	Busy     string `json:"busy,omitempty"`
	Progress string `json:"progress,omitempty"`
	Trouble  string `json:"trouble,omitempty"`
	Bridge   bool   `json:"bridge"`
	Behind   bool   `json:"behind,omitempty"` // a restart of the game brings the new part beside it
	Since    int64  `json:"since"`
	Fell     int64  `json:"fell,omitempty"`   // the game ended by itself, mostly after a mistake of some mod
	Report   string `json:"report,omitempty"` // a crash report from that time
	Runs     string `json:"runs,omitempty"`   // version that is running, it may differ after an upgrade
	State    *State `json:"state"`
}

func (g *Game) view() gameView {
	conf, err := g.srv.cfg.gameConfig(g.id)
	if err != nil {
		conf = &gameConfig{}
	}
	eula, waits := g.eula(), g.waits()
	g.mu.RLock()
	defer g.mu.RUnlock()
	v := gameView{instance: *g.inst, Port: g.srv.cfg.Port, World: worldFileName(conf), EULA: eula, Waits: waits, JavaWant: g.inst.javaMajor(), Status: "stopped",
		Busy: g.busy, Progress: g.progress, Trouble: g.trouble, Bridge: g.bridge, Behind: g.behind, State: g.state}
	if g.conn != nil {
		v.Status, v.Since, v.Runs = "starting", g.since, g.version
		if g.ready {
			v.Status = "running"
		}
	}
	if v.Status == "stopped" && g.fell > 0 {
		v.Fell, v.Report = g.fell, g.crashReport(g.fell)
	}
	return v
}

// crashReport finds the newest report that the game wrote around a time.
func (g *Game) crashReport(at int64) string {
	l, _ := filepath.Glob(filepath.Join(g.srv.cfg.playDir(g.id), "crash-reports", "*.txt"))
	best, last := "", time.Unix(at-600, 0)
	for _, p := range l {
		if t := modTime(p); t.After(last) {
			best, last = "crash-reports/"+filepath.Base(p), t
		}
	}
	return best
}

// overview is pushed to every browser.
func (s *server) overview() any {
	out := []gameView{}
	for _, g := range s.allGames() {
		out = append(out, g.view())
	}
	return out
}

/* ---- starting and stopping ---- */

// hold makes sure that only one work changes the server at a time.
func (g *Game) hold(what string) (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy != "" {
		return nil, &refusal{"server_busy", ""}
	}
	g.busy = what
	g.srv.hub.markState()
	return func() {
		g.mu.Lock()
		g.busy = ""
		g.mu.Unlock()
		g.srv.hub.markState()
	}, nil
}

func (g *Game) eula() bool {
	b, _ := os.ReadFile(filepath.Join(g.srv.cfg.playDir(g.id), "eula.txt"))
	return strings.Contains(string(b), "eula=true")
}

// runningNow returns the instance that runs, there is one at most.
func (s *server) runningNow(except string) *Game {
	for _, g := range s.allGames() {
		if g.id != except && g.online() {
			return g
		}
	}
	return nil
}

var startMu sync.Mutex

func (g *Game) start(ctx context.Context) error {
	startMu.Lock()
	defer startMu.Unlock()
	n := g.info()
	if _, err := g.srv.cfg.javaFor(&n); err != nil {
		return &refusal{"no_java", strconv.Itoa(n.javaMajor())}
	}
	if !g.eula() {
		return &refusal{"eula_needed", ""}
	}
	if !g.online() {
		if o := g.srv.runningNow(g.id); o != nil {
			return &refusal{"other_runs", o.info().Name}
		}
		l, err := net.Listen("tcp", ":"+strconv.Itoa(g.srv.cfg.Port))
		if err != nil {
			return &refusal{"port_used", strconv.Itoa(g.srv.cfg.Port)}
		}
		l.Close()
	}
	return g.srv.service(ctx, "start", g)
}

func (s *server) service(ctx context.Context, verb string, g *Game) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if err := s.cfg.unit(ctx, verb, g.id); err != nil {
		return &refusal{"service_failed", err.Error()}
	}
	for i := 0; verb == "stop" && g.online() && i < 50; i++ { // the connection ends a moment later
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (g *Game) stop(ctx context.Context) error {
	g.auto.beforeStop(ctx)
	return g.srv.service(ctx, "stop", g)
}

func (s *server) postService(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action string
		Switch bool // stop the other instance first
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !slices.Contains([]string{"start", "stop", "restart"}, in.Action) {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	free, err := g.hold(in.Action)
	if err != nil {
		gameFail(w, err)
		return
	}
	defer free()
	s.log(a, "service", "%s: %s", g.info().Name, in.Action)
	if in.Action == "stop" || in.Action == "restart" {
		err = g.stop(r.Context())
	}
	if o := s.runningNow(g.id); err == nil && in.Action == "start" && in.Switch && o != nil {
		var done func()
		if done, err = o.hold("stop"); err == nil {
			s.log(a, "service", "%s: stop", o.info().Name)
			err = o.stop(r.Context())
			done()
		}
	}
	if err == nil && in.Action != "stop" {
		err = g.start(r.Context())
	}
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// gameFail answers with the reason of the game.
func gameFail(w http.ResponseWriter, err error) {
	var r *refusal
	var u *updateError
	var c codeError
	switch {
	case errors.As(err, &c):
		fail(w, http.StatusBadRequest, string(c))
	case errors.As(err, &r):
		failDetail(w, http.StatusConflict, r.code, r.detail)
	case errors.As(err, &u):
		failDetail(w, http.StatusConflict, u.code, u.detail)
	case errors.Is(err, errNoBridge):
		fail(w, http.StatusConflict, "no_bridge")
	default:
		oops(w, err)
	}
}

/* ---- the console and the log ---- */

func (s *server) getConsole(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	g.mu.RLock()
	lines := slices.Clone(g.lines)
	g.mu.RUnlock()
	if lines == nil {
		lines = []consoleLine{}
	}
	reply(w, lines)
}

func (s *server) postConsole(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct{ Command string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Command = strings.TrimPrefix(strings.TrimSpace(cleanText(in.Command)), "/")
	word, _, _ := strings.Cut(strings.ToLower(in.Command), " ")
	if in.Command == "" || len(in.Command) > 4000 {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if strings.TrimPrefix(word, "/") == "stop" || strings.TrimPrefix(word, "/") == "restart" {
		fail(w, http.StatusBadRequest, "console_exit") // systemd would see a crash
		return
	}
	s.log(a, "console", "%s: %s", g.info().Name, secretCommand.ReplaceAllString(in.Command, "$1 …"))
	if err := g.console(in.Command); err != nil {
		gameFail(w, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

func (s *server) getLog(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	if s.cfg.Direct {
		b, _ := os.ReadFile(s.cfg.RunDir + "/" + g.id + ".log")
		reply(w, map[string]string{"text": string(b)})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "journalctl", "-u", serverUnit(g.id), "-n", "500", "--no-pager", "-o", "short-iso").Output()
	if err != nil {
		oops(w, fmt.Errorf("journalctl: %w", err))
		return
	}
	reply(w, map[string]string{"text": string(b)})
}
