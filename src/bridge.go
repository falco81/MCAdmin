package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The bridge stands beside a running game and controls it from outside: by commands through the remote
// console and by reading its log. It needs no mod, so it works with every modpack. Its language is the
// same as in the sister projects: a name of an order and its arguments, see order.

type bridge struct {
	r        *runner
	dir, mc  string
	addr     string
	password string
	conf     *gameConfig

	work, look, scene *rcon

	mu     sync.Mutex
	people map[string]*body
	next   int
	facts  worldFacts

	bossSeen map[string]int       // how many times in a row, only for the loop that looks
	figures  map[string]time.Time // administrators who walk in the browser
	wear     map[string][]string  // what they have on, see dressed
	folk     map[string]creature  // villagers by their UUID, see villagers
	folkAt   time.Time

	longOne sync.Mutex
	lines   chan string // of the log, while somebody waits for an answer in it
}

// body is a player as the bridge knows them.
type body struct {
	Player
	seen bool
	step int
}

type worldFacts struct {
	Seed, Difficulty string
	Rain, Thunder    bool
	Time, Days       int64
	Rate, MSPT       float64
	Max              int
	Spawn            [3]int
	NPCs, Items      int
	Bosses           []Boss
	Dims             []string
}

func (b *bridge) since(v string) bool { return compareGames(b.mc, v) >= 0 }

func (b *bridge) run() {
	if !b.since("1.13") {
		b.r.fromGame("trouble\t" + folds.Replace("Minecraft "+b.mc+" is older than 1.13: the console, chat, players and files work, the world cannot be watched or edited."))
	}
	turn := &sync.Mutex{}
	b.work = &rcon{addr: b.addr, password: b.password, turn: turn, long: b.long}
	b.look = &rcon{addr: b.addr, password: b.password, turn: turn}
	b.scene = &rcon{addr: b.addr, password: b.password, turn: turn}
	b.mu.Lock()
	b.people = map[string]*body{}
	if b.next == 0 {
		b.next = 1
	}
	b.facts.Rate = fullRate
	b.mu.Unlock()
	for i, bad := 0, 0; ; i++ {
		if err := b.glance(i); err != nil {
			if bad++; bad > 30 { // the game has ended or does not answer
				b.r.fromGame("trouble\t" + folds.Replace("The game does not answer: "+err.Error()))
				bad = 0
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
		} else {
			bad = 0
			b.tell()
			b.tidyFigures()
		}
		time.Sleep(700 * time.Millisecond)
	}
}

/* ---- reading the world ---- */

var (
	listAnswer = regexp.MustCompile(`(?s)(\d+)\D+?(\d+)[^:]*:\s*(.*)$`)
	lastNumber = regexp.MustCompile(`(-?[\d,]*\.?\d+)\D*$`)
	countWord  = regexp.MustCompile(`count: (\d+)`)
	msptWord   = regexp.MustCompile(`(?i)(?:average time per tick:|mean tick time:)\s*([\d.]+)\s*ms`)
	loginLine  = regexp.MustCompile(`^(\w{1,32})\[/(.+):(\d+)\] logged in with entity id`)
	playerForm = regexp.MustCompile(`^\w{1,32}$`)
	thingForm  = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)
	stateForm  = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+(\[[a-z0-9_=,.-]*\])?$`)
	uuidForm   = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	entityData = regexp.MustCompile(`has the following (?:entity|block) data: `)
)

func numberIn(s string) (int64, bool) {
	m := lastNumber.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
	return int64(f), err == nil
}

// data asks for a value of an entity or a block.
func (b *bridge) data(c *rcon, what string) (any, error) {
	s, err := c.run("data get " + what)
	if err != nil {
		return nil, err
	}
	at := entityData.FindStringIndex(s)
	if at == nil {
		return nil, says(s)
	}
	v, _, err := parseSNBT(s[at[1]:])
	return v, err
}

var consoleAnswer = regexp.MustCompile(`^(Modified|Replaced|Gave|Changed|Success|Nothing changed|Merged|Summoned|Applied|Set )`)

// long writes a command into the console of the game and looks for the answer in the log.
func (b *bridge) long(command string) (string, error) {
	b.longOne.Lock()
	defer b.longOne.Unlock()
	lines := make(chan string, 200)
	b.mu.Lock()
	b.lines = lines
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.lines = nil; b.mu.Unlock() }()
	if _, err := io.WriteString(b.r.in, oneLine(command)+"\n"); err != nil {
		return "", err
	}
	for end := time.After(2 * time.Second); ; {
		select {
		case m := <-lines:
			if failedAnswer.MatchString(m) || consoleAnswer.MatchString(m) {
				return m, nil
			}
		case <-end:
			return "", nil // some commands answer nothing
		}
	}
}

// heard reads lines of the log.
func (b *bridge) heard(m string) {
	b.mu.Lock()
	if b.lines != nil {
		select {
		case b.lines <- m:
		default:
		}
	}
	b.mu.Unlock()
	if p := loginLine.FindStringSubmatch(m); p != nil {
		b.mu.Lock()
		if b.people == nil {
			b.people = map[string]*body{}
		}
		b.body(p[1]).IP = strings.Trim(p[2], "[]")
		b.mu.Unlock()
	}
}

func (b *bridge) body(name string) *body {
	p := b.people[name]
	if p == nil {
		b.next++
		p = &body{Player: Player{ID: b.next, Name: name, Life: 20, LifeMax: 20, Food: 20, FoodMax: 20, Dim: "minecraft:overworld"}}
		b.people[name] = p
	}
	return p
}

// playersIn reads the answer of the command list. An answer with more names than players is not a list.
func playersIn(s string) (here map[string]bool, most int, ok bool) {
	m := listAnswer.FindStringSubmatch(s)
	if m == nil {
		return nil, 0, false
	}
	here = map[string]bool{}
	for _, n := range strings.Split(m[3], ",") {
		if f := strings.Fields(n); len(f) > 0 && playerForm.MatchString(f[len(f)-1]) { // a prefix of a rank may stand in front of the name
			here[f[len(f)-1]] = true
		}
	}
	count, _ := strconv.Atoi(m[1])
	most, _ = strconv.Atoi(m[2])
	return here, most, len(here) <= count
}

func (b *bridge) glance(i int) error {
	s, err := b.look.run("list")
	if err != nil {
		return err
	}
	if here, most, ok := playersIn(s); ok {
		b.mu.Lock()
		b.facts.Max = most
		maps.DeleteFunc(b.people, func(n string, _ *body) bool { return !here[n] })
		for n := range here {
			b.body(n)
		}
		b.mu.Unlock()
	}
	if !b.since("1.13") {
		return nil
	}
	b.mu.Lock()
	names := slices.Sorted(maps.Keys(b.people))
	b.mu.Unlock()
	for _, n := range names {
		if err := b.watch(n); err != nil {
			return err
		}
	}
	switch i % 6 {
	case 0:
		if s, err := b.look.run(b.timeQuery(false)); err == nil {
			if n, ok := numberIn(s); ok {
				b.set(func(f *worldFacts) { f.Time = (n%24000 + 24000) % 24000 })
			}
		}
	case 1:
		if s, err := b.look.run(b.timeQuery(true)); err == nil {
			if n, ok := numberIn(s); ok {
				b.set(func(f *worldFacts) { f.Days = n })
			}
		}
		if s, err := b.look.run("difficulty"); err == nil {
			for _, d := range difficulties {
				if strings.Contains(strings.ToLower(s), d) {
					b.set(func(f *worldFacts) { f.Difficulty = d })
				}
			}
		}
	case 2:
		b.weather()
	case 3:
		b.speed()
	case 4:
		b.bosses()
	case 5:
		if i%30 != 5 {
			break
		}
		n, _ := b.count("@e[type=!player,type=!item]")
		m, _ := b.count("@e[type=item]")
		b.set(func(f *worldFacts) { f.NPCs, f.Items = n, m })
	}
	if i == 0 {
		if s, err := b.look.run("seed"); err == nil {
			if n, ok := numberIn(strings.Trim(s, " []")); ok {
				b.set(func(f *worldFacts) { f.Seed = strconv.FormatInt(n, 10) })
			}
		}
	}
	if i%40 == 0 {
		b.level()
	}
	return nil
}

// timeQuery asks for the time of the day or for the number of days. Since 26.1 the game has clocks and timelines.
func (b *bridge) timeQuery(days bool) string {
	q := "time query daytime"
	if days {
		q = "time query day"
	}
	if b.since("26.1") {
		q = "time query minecraft:day"
		if days {
			q += " repetitions"
		}
	}
	return q
}

func (b *bridge) set(f func(*worldFacts)) { b.mu.Lock(); f(&b.facts); b.mu.Unlock() }

// level reads what only the file of the world knows.
func (b *bridge) level() {
	c, err := readNBTFile(filepath.Join(b.dir, levelName(b.conf), "level.dat"))
	if err != nil {
		return
	}
	h := levelHead(c)
	b.set(func(f *worldFacts) {
		f.Spawn = [3]int{h.SpawnX, h.SpawnY, h.SpawnZ}
		if f.Seed == "" {
			f.Seed = h.Seed
		}
		if !b.since("1.20.5") {
			f.Rain, f.Thunder = h.Rain, h.Thunder
		}
	})
}

func (b *bridge) weather() {
	if !b.since("1.20.5") {
		return // it is known from the saved world only
	}
	test := func(k string) (bool, bool) {
		s, err := b.look.run(`execute if predicate {condition:"minecraft:weather_check",` + k + `:true}`)
		return err == nil && strings.Contains(s, "passed"), err == nil && (strings.Contains(s, "passed") || strings.Contains(s, "failed"))
	}
	if rain, ok := test("raining"); ok {
		thunder, _ := test("thundering")
		b.set(func(f *worldFacts) { f.Rain, f.Thunder = rain, thunder && rain })
	}
}

func (b *bridge) speed() {
	for _, c := range []struct{ since, command string }{{"1.20.3", "tick query"}, {"1.13", "neoforge tps"}, {"1.13", "forge tps"}} {
		if !b.since(c.since) {
			continue
		}
		s, err := b.look.run(c.command)
		if err != nil {
			return
		}
		if l := msptWord.FindAllStringSubmatch(s, -1); len(l) > 0 { // the last line of Forge is the whole server
			if ms, err := strconv.ParseFloat(l[len(l)-1][1], 64); err == nil {
				b.set(func(f *worldFacts) { f.MSPT, f.Rate = ms, math.Min(fullRate, 1000/math.Max(ms, 1)) })
				return
			}
		}
	}
}

var bossKinds = [][2]string{{"minecraft:ender_dragon", "Ender Dragon"}, {"minecraft:wither", "Wither"}, {"minecraft:warden", "Warden"}, {"minecraft:elder_guardian", "Elder Guardian"}}
var bossLife = map[string]int{"minecraft:ender_dragon": 200, "minecraft:wither": 300, "minecraft:warden": 500, "minecraft:elder_guardian": 80}

// bridgeBuild is raised with every change of the part that runs beside the game. It changes with a restart of the
// game only, so administrators are told when an old one still runs.
const bridgeBuild = "6"

// bossLook reads the life of a boss. An answer about a player is not taken: a boss never has such a name.
func (b *bridge) bossLook(kind string) (life float64, ok bool) {
	s, err := b.look.run("data get entity @e[type=" + kind + ",limit=1] Health")
	at := entityData.FindStringIndex(s)
	if err != nil || at == nil {
		return 0, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for name := range b.people {
		if strings.Contains(s[:at[0]], name) {
			return 0, false
		}
	}
	v, _, err := parseSNBT(s[at[1]:])
	return asFloat(v), err == nil && isNumber(v)
}

func (b *bridge) bosses() {
	out := []Boss{}
	seen := map[string]int{}
	defer func() { b.bossSeen = seen }()
	for _, k := range bossKinds {
		if k[0] == "minecraft:warden" && !b.since("1.19") {
			continue
		}
		at := "entity @e[type=" + k[0] + ",limit=1] "
		life, ok := b.bossLook(k[0])
		if !ok || life <= 0 && b.bossSeen[k[0]] == 0 {
			continue
		}
		// It must be there two times in a row: a part of the world that is loaded for a moment is no news.
		if seen[k[0]] = b.bossSeen[k[0]] + 1; seen[k[0]] < 2 {
			continue
		}
		x := Boss{Name: k[1], Life: int(math.Ceil(life)), LifeMax: bossLife[k[0]]}
		x.LifeMax = max(x.LifeMax, x.Life)
		if p, err := b.data(b.look, at+"Pos"); err == nil {
			if l, ok := p.([]any); ok && len(l) == 3 {
				x.X, x.H, x.Y = asFloat(l[0]), asFloat(l[1]), asFloat(l[2])
			}
		}
		out = append(out, x)
	}
	b.set(func(f *worldFacts) { f.Bosses = out })
}

func (b *bridge) count(who string) (int, error) {
	s, err := b.look.run("execute if entity " + who)
	if m := countWord.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n, nil
	}
	return 0, err
}

// watch asks for the place of a player always and for one of the other things in turn.
func (b *bridge) watch(name string) error {
	v, err := b.data(b.look, "entity "+name+" Pos")
	if err != nil {
		var no *refusal
		if errors.As(err, &no) {
			return nil // gone meanwhile
		}
		return err
	}
	b.mu.Lock()
	p := b.people[name]
	step := 0
	if p != nil {
		if l, ok := v.([]any); ok && len(l) == 3 {
			p.X, p.H, p.Y = asFloat(l[0]), asFloat(l[1]), asFloat(l[2])
		}
		step, p.step = p.step, p.step+1
	}
	b.mu.Unlock()
	if p == nil {
		return nil
	}
	b.mu.Lock()
	still := step == 1 && !slices.Contains(strings.Fields(p.Powers), "fly")
	b.mu.Unlock()
	if still { // the player may have lost the power while away
		b.flight(name, false)
	}
	parts := []string{"Health", "Dimension", "SelectedItem.id", "foodLevel", "Health", "playerGameType", "XpLevel", "UUID"}
	todo := []string{parts[step%len(parts)]}
	if step == 0 { // everything at once for somebody who has just come
		todo = parts
	}
	for _, k := range todo {
		v, err := b.data(b.look, "entity "+name+" "+k)
		b.mu.Lock()
		switch k {
		case "Health":
			if err == nil {
				p.Life = int(math.Ceil(asFloat(v)))
				p.LifeMax, p.Dead = max(20, p.LifeMax, p.Life), p.Life <= 0
			}
		case "Dimension":
			if s := asText(v); s != "" {
				p.Dim = s
			}
		case "SelectedItem.id":
			p.Held = asText(v) // no answer means an empty hand
		case "foodLevel":
			if err == nil {
				p.Food = int(asInt(v))
			}
		case "playerGameType":
			if err == nil {
				p.Mode = int(asInt(v))
			}
		case "XpLevel":
			if err == nil {
				p.Level = int(asInt(v))
			}
		case "UUID":
			if l, ok := v.([]any); ok {
				p.UUID = uuidOf(l)
			}
		}
		b.mu.Unlock()
		if err != nil {
			var no *refusal
			if !errors.As(err, &no) {
				return err
			}
		}
	}
	return nil
}

func uuidOf(l []any) string {
	if len(l) != 4 {
		return ""
	}
	h := ""
	for _, v := range l {
		h += fmt.Sprintf("%08x", uint32(asInt(v)))
	}
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

var difficulties = []string{"peaceful", "easy", "normal", "hard"}

// tell sends the state to the web service.
func (b *bridge) tell() {
	b.mu.Lock()
	f := b.facts
	st := &State{Name: levelName(b.conf), Version: b.mc, Rate: f.Rate, MSPT: f.MSPT, Seed: f.Seed, Mode: max(0, slices.Index(difficulties, f.Difficulty)), Hard: b.conf.get("hardcore") == "true",
		Time: float64(f.Time), Day: f.Time < 12542 || f.Time > 23460, Days: f.Days, Moon: int(f.Days%8+8) % 8, Max: f.Max, SpawnX: f.Spawn[0], SpawnH: f.Spawn[1], SpawnY: f.Spawn[2],
		NPCs: f.NPCs, Items: f.Items, Bosses: f.Bosses, Events: []string{}, Done: []string{}, Players: []Player{}}
	if f.Thunder {
		st.Events = append(st.Events, "thunder")
	} else if f.Rain {
		st.Events = append(st.Events, "rain")
	}
	if st.Bosses == nil {
		st.Bosses = []Boss{}
	}
	for _, n := range slices.Sorted(maps.Keys(b.people)) {
		st.Players = append(st.Players, b.people[n].Player)
	}
	b.mu.Unlock()
	j, _ := json.Marshal(st)
	b.r.fromGame("state\t" + string(j))
}

/* ---- orders ---- */

// says turns an answer that means a failure into an error.
func says(s string) error { return &refusal{"game_says", shorten(strings.TrimSpace(s), 300)} }

var failedAnswer = regexp.MustCompile(`(?i)<--\[HERE\]|^(unknown|incorrect|invalid|expected|no (entity|player|target)|can't|cannot|could not|unable|that position|the position|failed|there is no)|not loaded|is not a valid|doesn't exist`)

// do runs commands and stops at the first one that the game refuses.
func (b *bridge) do(commands ...string) (string, error) {
	out := ""
	for _, c := range commands {
		s, err := b.work.run(c)
		if err != nil {
			return "", err
		}
		if failedAnswer.MatchString(s) {
			return "", says(s)
		}
		out = s
	}
	return out, nil
}

type arguments struct{ list []string }

func (a *arguments) text() string {
	if len(a.list) == 0 {
		return ""
	}
	s := a.list[0]
	a.list = a.list[1:]
	return s
}
func (a *arguments) int() int { n, _ := strconv.Atoi(a.text()); return n }
func (a *arguments) on() bool { return a.text() == "1" }

var errValue = &refusal{"bad_value", ""}

// who takes the number and the name of a player who must be here.
func (b *bridge) who(a *arguments) (*body, error) {
	id, name := a.int(), a.text()
	b.mu.Lock()
	defer b.mu.Unlock()
	if p := b.people[name]; p != nil && (id == 0 || p.ID == id) {
		return p, nil
	}
	return nil, &refusal{"no_player", ""}
}

func (a *arguments) thing() (string, error) {
	s := a.text()
	if !thingForm.MatchString(s) {
		return "", errValue
	}
	return s, nil
}

func (a *arguments) dim() string {
	if d := a.text(); thingForm.MatchString(d) {
		return d
	}
	return "minecraft:overworld"
}

func (b *bridge) order(line string) {
	id, rest, _ := strings.Cut(line, "\t")
	a := &arguments{}
	for _, x := range strings.Split(rest, "\t") {
		a.list = append(a.list, unfold(x))
	}
	v, err := any(nil), error(errNoBridge)
	if b.work != nil {
		v, err = b.obey(a.text(), a)
	}
	if err != nil {
		code, detail := "game_silent", err.Error()
		var no *refusal
		if errors.As(err, &no) {
			code, detail = no.code, no.detail
		}
		b.r.fromGame("no\t" + id + "\t" + code + "\t" + folds.Replace(detail))
		return
	}
	j, _ := json.Marshal(v)
	b.r.fromGame("ok\t" + id + "\t" + string(j))
}

func (b *bridge) obey(what string, a *arguments) (any, error) {
	one := func(commands ...string) (any, error) { _, err := b.do(commands...); return nil, err }
	switch what {
	case "ping":
		return true, nil
	case "say":
		c := colourOf(a)
		return one("tellraw @a " + b.component(a.text(), c))
	case "save":
		_, err := b.do(map[bool]string{true: "save-all flush", false: "save-all"}[b.since("1.13")])
		return nil, err
	case "claims", "claimsall", "claimsextra", "claimsload", "keep":
		return b.editClaims(what, a)
	case "quicksave":
		return one("save-all")
	case "freeze": // no writes to the files of the world while they are copied
		return one("save-off", "save-all flush")
	case "thaw":
		return one("save-on")
	case "time": // day or night and how many ticks into it, the days go on
		day, n := a.on(), a.int()
		want := int64(n)
		if !day {
			want += 13000
		}
		s, err := b.do(b.timeQuery(false))
		if err != nil {
			return nil, err
		}
		now, _ := numberIn(s)
		b.set(func(f *worldFacts) { f.Time = want % 24000 })
		return one(fmt.Sprintf("time add %d", ((want-now)%24000+24000)%24000))
	case "moon":
		n := int64(a.int() & 7)
		s, err := b.do(b.timeQuery(true))
		if err != nil {
			return nil, err
		}
		d, _ := numberIn(s)
		return one(fmt.Sprintf("time add %d", ((n-d)%8+8)%8*24000))
	case "event":
		k, on := a.text(), a.on()
		w := map[string]string{"rain": "rain", "thunder": "thunder"}[k]
		if w == "" {
			return nil, errValue
		}
		if !on {
			w = "clear"
		}
		b.set(func(f *worldFacts) { f.Rain, f.Thunder = w != "clear", w == "thunder" })
		return one("weather " + w)
	case "mode":
		n := a.int()
		if n < 0 || n > 3 {
			return nil, errValue
		}
		_, err := b.do("difficulty " + difficulties[n])
		var no *refusal
		if errors.As(err, &no) && strings.Contains(no.detail, "did not change") {
			err = nil
		}
		return nil, err
	case "gamemode":
		p, err := b.who(a)
		if err != nil {
			return nil, err
		}
		n := a.int()
		if n < 0 || n > 3 {
			return nil, errValue
		}
		return one("gamemode " + gameModes[n] + " " + p.Name)
	case "spawn":
		x, z, y := a.int(), a.int(), a.int()
		b.set(func(f *worldFacts) { f.Spawn = [3]int{x, y, z} })
		return one(fmt.Sprintf("setworldspawn %d %d %d", x, y, z))
	case "butcher":
		n := 0
		for _, k := range hostile {
			s, err := b.work.run("kill @e[type=" + k + "]")
			if err != nil {
				return nil, err
			}
			if strings.HasPrefix(s, "Killed ") {
				c := 1
				if f := strings.Fields(s); len(f) == 3 && f[2] == "entities" {
					c, _ = strconv.Atoi(f[1])
				}
				n += c
			}
		}
		return n, nil
	case "sweep":
		s, err := b.work.run("kill @e[type=item]")
		if err != nil {
			return nil, err
		}
		n, _ := strconv.Atoi(strings.Fields(s + " 0 0")[1])
		if n == 0 && strings.HasPrefix(s, "Killed ") {
			n = 1
		}
		return n, nil
	case "props":
		return b.gameRules()
	case "prop":
		k, v := a.text(), strings.ToLower(a.text())
		if !ruleForm.MatchString(k) || !ruleValue.MatchString(v) {
			return nil, errValue
		}
		return one("gamerule " + k + " " + v)
	case "residents":
		return b.residents()
	case "scene":
		return b.look3D(a)
	case "noneof":
		id, l := a.text(), strings.Split(a.text(), ",")
		if !uuidForm.MatchString(id) || len(l) > 60 || slices.ContainsFunc(l, func(k string) bool { return !kindForm.MatchString(k) }) {
			return nil, errValue
		}
		return b.noneOf(id, l)
	case "edit":
		return b.edit(a)
	case "clone":
		return b.clone(a)
	case "chest":
		return b.chest(a)
	case "chestset":
		return b.chestSet(a)
	case "nbt":
		return b.dataText(a)
	case "nbtset":
		return b.dataChange(a)
	case "nbtmany":
		return b.dataMany(a)
	case "measure":
		return b.measure()
	case "measured":
		return b.measured(a.text())
	case "killnear":
		return b.killNear(a)
	case "sign":
		return b.sign(a)
	case "signtext":
		return b.signText(a)
	case "itemat":
		d := a.dim()
		x, y, z := a.int(), a.int(), a.int()
		id, err := a.thing()
		if err != nil {
			return nil, err
		}
		n := min(max(1, a.int()), 99)
		count := fmt.Sprintf("Count:%db", n)
		if b.since("1.20.5") {
			count = fmt.Sprintf("count:%d", n)
		}
		return one(fmt.Sprintf(`execute in %s run summon item %d.5 %d.2 %d.5 {Item:{id:"%s",%s}}`, d, x, y, z, id, count))
	case "npcat":
		d := a.dim()
		x, y, z := a.int(), a.int(), a.int()
		id, err := a.thing()
		if err != nil {
			return nil, err
		}
		return nil, b.times(a.int(), fmt.Sprintf("execute in %s run summon %s %d.5 %d %d.5", d, id, x, y, z))
	case "avatar":
		return nil, b.avatar(a)
	case "avatarwear":
		name, l := a.text(), strings.Split(a.text(), ",")
		if len(l) != len(figureParts) {
			return nil, errValue
		}
		for i := range l {
			if l[i] = strings.TrimSpace(l[i]); l[i] != "" && !thingForm.MatchString(l[i]) {
				return nil, errValue
			}
		}
		b.mu.Lock()
		if b.wear == nil {
			b.wear = map[string][]string{}
		}
		was := b.wear[name]
		b.wear[name] = l
		_, here := b.figures[name]
		b.mu.Unlock()
		if here {
			b.dress(name, was)
		}
		return nil, nil
	case "avatargone":
		name := a.text()
		b.mu.Lock()
		delete(b.figures, name)
		b.mu.Unlock()
		_, err := b.work.run("kill " + figureID(name))
		return nil, err
	case "dig": // like a player: with the sound, and the block falls out as a thing
		d := a.dim()
		x, y, z := a.int(), a.int(), a.int()
		return nil, b.loaded(d, x, z, x, z, func() error {
			_, err := b.do(fmt.Sprintf("execute in %s run setblock %d %d %d air destroy", d, x, y, z))
			return err
		})
	case "hurt":
		id, n := a.text(), a.int()
		if !uuidForm.MatchString(id) {
			return nil, errValue
		}
		if b.since("1.19.4") {
			return one(fmt.Sprintf("damage %s %d minecraft:player_attack", id, n))
		}
		return one("effect give " + id + " minecraft:instant_damage 1 1")
	case "npcname", "npcmove", "npcgone":
		id := a.text()
		if !uuidForm.MatchString(id) {
			return nil, errValue
		}
		switch what {
		case "npcname":
			name := snbtQuote(a.text())
			if !b.since("1.21.5") {
				name = snbtQuote(name)
			}
			return one("data merge entity " + id + " {CustomName:" + name + "}")
		case "npcmove":
			d := a.dim()
			return one(fmt.Sprintf("execute in %s run tp %s %d.5 %d %d.5", d, id, a.int(), a.int(), a.int()))
		}
		return one("kill " + id)
	}
	return b.toPlayer(what, a)
}

func (b *bridge) times(n int, command string) error {
	for range min(max(1, n), 50) {
		if _, err := b.do(command); err != nil {
			return err
		}
	}
	return nil
}

// toPlayer carries out orders about one player.
func (b *bridge) toPlayer(what string, a *arguments) (any, error) {
	p, err := b.who(a)
	if err != nil {
		return nil, err
	}
	one := func(commands ...string) (any, error) { _, err := b.do(commands...); return nil, err }
	n := p.Name
	switch what {
	case "tell":
		c := colourOf(a)
		return one("tellraw " + n + " " + b.component(a.text(), c))
	case "window":
		return b.window(n, a.text())
	case "side":
		return b.beside(n, a.text(), a.int())
	case "powers":
		return nil, b.givePowers(p, a.text())
	case "tag":
		inName, inChat := a.text(), a.text()
		b.mu.Lock()
		if p.Tag = ""; inName != "" || inChat != "" {
			p.Tag = inName + "\n" + inChat
		}
		b.mu.Unlock()
		if inChat != "" { // a team has one prefix for the chat, the list and the name over the head
			inName = inChat
		}
		return nil, b.tag(n, inName)
	case "kick":
		return one("kick " + n + " " + oneLine(a.text()))
	case "kill":
		return one("kill " + n)
	case "heal":
		return one("effect give "+n+" minecraft:instant_health 1 "+strconv.Itoa(min(28, max(0, int(math.Log2(float64(max(1, a.int()))/4)+1)))), "effect give "+n+" minecraft:saturation 5 10")
	case "buff":
		id, err := a.thing()
		if err != nil {
			return nil, err
		}
		seconds, level := a.int(), a.int()
		return one(fmt.Sprintf("effect give %s %s %d %d", n, id, min(max(1, seconds), 1000000), min(max(0, level), 255)))
	case "give":
		id, err := a.thing()
		if err != nil {
			return nil, err
		}
		count, more := a.int(), oneLine(a.text())
		if more != "" && !strings.HasPrefix(more, "[") && !strings.HasPrefix(more, "{") {
			return nil, errValue
		}
		return one(fmt.Sprintf("give %s %s%s %d", n, id, more, min(max(1, count), 6400)))
	case "level":
		return one(fmt.Sprintf("experience set %s %d levels", n, min(max(0, a.int()), 100000)))
	case "teleport":
		x, z, y, d := a.int(), a.int(), a.text(), a.dim()
		if y != "" {
			h, err := strconv.Atoi(y)
			if err != nil {
				return nil, errValue
			}
			return one(fmt.Sprintf("execute in %s run tp %s %d.5 %d %d.5", d, n, x, h, z))
		}
		under := ""
		if strings.Contains(d, "nether") && b.since("1.16") {
			under = "under 120 "
		}
		return one(fmt.Sprintf("execute in %s run spreadplayers %d %d 0 1 %sfalse %s", d, x, z, under, n))
	case "to":
		other, err := b.who(a)
		if err != nil {
			return nil, err
		}
		return one("tp " + n + " " + other.Name)
	case "boss", "npc":
		id, err := a.thing()
		if err != nil {
			return nil, err
		}
		count := 1
		if what == "npc" {
			count = a.int()
		}
		return nil, b.times(count, "execute at "+n+" run summon "+id+" ~2 ~1 ~2")
	case "inventory":
		return b.inventory(n)
	case "inventoryset":
		slot, id, count, more := a.int(), a.text(), a.int(), oneLine(a.text())
		where := playerSlot(slot)
		if where == "" {
			return nil, errValue
		}
		return b.put("entity "+n, where, id, count, more)
	}
	return nil, &refusal{"unknown_order", what}
}

var gameModes = []string{"survival", "creative", "adventure", "spectator"}

// hostile are monsters of the game itself. Those of mods stay, nobody can tell what they are good for.
var hostile = strings.Fields(`zombie skeleton creeper spider cave_spider enderman witch slime phantom drowned husk stray blaze ghast magma_cube wither_skeleton zombified_piglin
	piglin_brute hoglin zoglin silverfish endermite vindicator evoker pillager ravager vex guardian shulker zombie_villager bogged breeze creaking`)

func oneLine(s string) string { return strings.NewReplacer("\n", " ", "\r", " ").Replace(s) }

/* ---- texts ---- */

func colourOf(a *arguments) string {
	r, g, b := a.int(), a.int(), a.int()
	return fmt.Sprintf("#%02X%02X%02X", r&255, g&255, b&255)
}

type part struct {
	Text  string `json:"text"`
	Color string `json:"color,omitempty"`
}

// parts turns a line with [c/RRGGBB:words] into pieces of one colour. Pictures of items are left out.
func (b *bridge) parts(line, colour string) []part {
	out := []part{{}}
	for _, c := range cells(line) {
		if c.picture != "" {
			continue
		}
		own := colour
		if c.colour != "" {
			own = "#" + c.colour
		}
		if !b.since("1.16") {
			own = nearestColour(own)
		}
		if l := &out[len(out)-1]; l.Color == own && l.Text != "" {
			l.Text += string(c.r)
		} else {
			out = append(out, part{string(c.r), own})
		}
	}
	return out
}

func (b *bridge) component(line, colour string) string {
	j, _ := json.Marshal(b.parts(line, colour))
	return string(j)
}

var namedColours = map[string][3]int{"black": {0, 0, 0}, "dark_blue": {0, 0, 170}, "dark_green": {0, 170, 0}, "dark_aqua": {0, 170, 170}, "dark_red": {170, 0, 0}, "dark_purple": {170, 0, 170},
	"gold": {255, 170, 0}, "gray": {170, 170, 170}, "dark_gray": {85, 85, 85}, "blue": {85, 85, 255}, "green": {85, 255, 85}, "aqua": {85, 255, 255}, "red": {255, 85, 85}, "light_purple": {255, 85, 255},
	"yellow": {255, 255, 85}, "white": {255, 255, 255}}

func nearestColour(hex string) string {
	r, g, b := rgb(hex)
	best, name := 1<<30, "white"
	for _, k := range slices.Sorted(maps.Keys(namedColours)) {
		c := namedColours[k]
		if d := (c[0]-r)*(c[0]-r) + (c[1]-g)*(c[1]-g) + (c[2]-b)*(c[2]-b); d < best {
			best, name = d, k
		}
	}
	return name
}

// window opens a dialog that stays until the player closes it. Before 1.21.6 the text goes to the chat under a title.
func (b *bridge) window(name, text string) (any, error) {
	pages := strings.Split(text, "\f")
	if b.since("1.21.6") {
		body := []any{}
		for _, l := range strings.Split(strings.Join(pages, "\n"), "\n") {
			body = append(body, map[string]any{"type": "minecraft:plain_message", "contents": b.parts(l, "#FFFFFF"), "width": 380})
		}
		j, _ := json.Marshal(map[string]any{"type": "minecraft:notice", "title": levelName(b.conf), "body": body})
		_, err := b.do("dialog show " + name + " " + string(j))
		return nil, err
	}
	first := strings.SplitN(pages[0], "\n", 2)[0]
	if _, err := b.do("title "+name+" times 10 100 20", "title "+name+" subtitle "+b.component(first, "#FFFFFF"), "title "+name+` title ""`); err != nil {
		return nil, err
	}
	for _, l := range strings.Split(strings.Join(pages, "\n"), "\n") {
		if _, err := b.do("tellraw " + name + " " + b.component(l, "#FFFFFF")); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// beside shows a short text in the middle of the screen for some seconds, longer ones continue in the chat.
func (b *bridge) beside(name, text string, seconds int) (any, error) {
	l := strings.SplitN(text, "\n", 3)
	for len(l) < 2 {
		l = append(l, "")
	}
	_, err := b.do(fmt.Sprintf("title %s times 10 %d 20", name, min(max(2, seconds), 600)*20), "title "+name+" subtitle "+b.component(l[1], "#FFFFFF"), "title "+name+" title "+b.component(l[0], "#FFFFFF"))
	if err == nil && len(l) > 2 {
		for _, x := range strings.Split(l[2], "\n") {
			if _, err = b.do("tellraw " + name + " " + b.component(x, "#FFFFFF")); err != nil {
				break
			}
		}
	}
	return nil, err
}

// tag puts the player into a team whose prefix is the tag, so it is in the chat, over the head and in the list.
func (b *bridge) tag(name, text string) error {
	if text == "" {
		_, err := b.work.run("team leave " + name)
		return err
	}
	team := "mca_" + strings.Trim(notInID.ReplaceAllString(plainLetters(strings.ToLower(stripTags(text))), "_"), "_")
	team = team[:min(len(team), 16)]
	b.work.run("team add " + team)
	_, err := b.do("team modify "+team+" prefix "+b.component(text+" ", "#FFFFFF"), "team join "+team+" "+name)
	return err
}

func stripTags(s string) string {
	out := ""
	for _, c := range cells(s) {
		if c.picture == "" {
			out += string(c.r)
		}
	}
	return out
}

/* ---- powers ---- */

// powerEffects are effects that a power keeps on the player, with their strength.
var powerEffects = map[string][][2]string{
	"god":   {{"resistance", "4"}, {"fire_resistance", "0"}, {"regeneration", "4"}, {"saturation", "0"}, {"water_breathing", "0"}},
	"fight": {{"strength", "3"}}, "strong": {{"strength", "120"}}, "speed": {{"speed", "2"}}, "jump": {{"jump_boost", "2"}, {"slow_falling", "0"}},
	"sight": {{"night_vision", "0"}}, "build": {{"haste", "4"}}, "water": {{"water_breathing", "0"}, {"dolphins_grace", "0"}, {"conduit_power", "0"}},
	"heal": {{"regeneration", "2"}}, "food": {{"saturation", "0"}}, "fire": {{"fire_resistance", "0"}}, "luck": {{"luck", "2"}}, "hidden": {{"invisibility", "0"}},
}

// givePowers renews effects of the powers. They fade soon after nobody renews them, so nothing stays by mistake.
func (b *bridge) givePowers(p *body, want string) error {
	list := strings.Fields(want)
	had := strings.Fields(p.Powers)
	b.mu.Lock()
	p.Powers = want
	b.mu.Unlock()
	for _, k := range had {
		if slices.Contains(list, k) {
			continue
		}
		if k == "fly" {
			b.flight(p.Name, false)
		}
		for _, e := range powerEffects[k] {
			b.work.run("effect clear " + p.Name + " minecraft:" + e[0])
		}
	}
	for _, k := range list {
		if k == "fly" && !slices.Contains(had, k) {
			b.flight(p.Name, true)
		}
	}
	b.renew(p)
	return nil
}

// flight lets a player fly in any game mode. NeoForge has an attribute for it. The game itself allows flying only
// together with another game mode, which must stay as it is, so nothing happens elsewhere.
func (b *bridge) flight(name string, on bool) {
	if b.since("1.21") {
		b.work.run("attribute " + name + " neoforge:creative_flight base set " + map[bool]string{true: "1", false: "0"}[on])
	}
}

func (b *bridge) renew(p *body) {
	b.mu.Lock()
	name, list := p.Name, strings.Fields(p.Powers)
	b.mu.Unlock()
	for _, k := range list {
		for _, e := range powerEffects[k] {
			b.work.run("effect give " + name + " minecraft:" + e[0] + " 30 " + e[1] + " true")
		}
	}
}

/* ---- rules of the game ---- */

var (
	ruleForm  = regexp.MustCompile(`^[a-zA-Z0-9_.:]{2,80}$`)
	ruleValue = regexp.MustCompile(`^(true|false|-?\d{1,9})$`)
	// oldGameRules had these names before 1.21.11, the new ones are in words with underscores.
	oldGameRules = strings.Fields(`keepInventory mobGriefing doMobSpawning doDaylightCycle doWeatherCycle doFireTick doTileDrops doMobLoot doEntityDrops naturalRegeneration
		showDeathMessages announceAdvancements playersSleepingPercentage randomTickSpeed spawnRadius maxEntityCramming fallDamage fireDamage drowningDamage freezeDamage
		doInsomnia doImmediateRespawn doPatrolSpawning doTraderSpawning doWardenSpawning disableRaids forgiveDeadPlayers universalAnger doLimitedCrafting reducedDebugInfo
		spectatorsGenerateChunks commandBlockOutput sendCommandFeedback logAdminCommands disableElytraMovementCheck snowAccumulationHeight waterSourceConversion
		lavaSourceConversion blockExplosionDropDecay mobExplosionDropDecay tntExplosionDropDecay doVinesSpread projectilesCanBreakBlocks pvp allowFireTicksAwayFromPlayer
		enderPearlsVanishOnDeath minecartMaxSpeed tntExplodes locatorBar spawnMonsters allowEnteringNetherUsingPortals commandBlocksEnabled spawnerBlocksEnabled`)
	newGameRules = strings.Fields(`keep_inventory mob_griefing spawn_mobs advance_time advance_weather fire_spread_radius_around_player block_drops mob_drops entity_drops
		natural_health_regeneration show_death_messages show_advancement_messages players_sleeping_percentage random_tick_speed respawn_radius max_entity_cramming fall_damage
		fire_damage drowning_damage freeze_damage spawn_phantoms immediate_respawn spawn_patrols spawn_wandering_traders spawn_wardens raids forgive_dead_players universal_anger
		limited_crafting reduced_debug_info spectators_generate_chunks command_block_output send_command_feedback log_admin_commands elytra_movement_check
		max_snow_accumulation_height water_source_conversion lava_source_conversion block_explosion_drop_decay mob_explosion_drop_decay tnt_explosion_drop_decay spread_vines
		projectiles_can_break_blocks pvp ender_pearls_vanish_on_death max_minecart_speed tnt_explodes locator_bar spawn_monsters allow_entering_nether_using_portals
		command_blocks_work spawner_blocks_work`)
	ruleAnswer = regexp.MustCompile(`(?i)gamerule .* is (?:currently|now) set to:? ?(\S+)`)
)

func (b *bridge) gameRules() (any, error) {
	type rule struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	names := oldGameRules
	if b.since("1.21.11") {
		names = newGameRules
	}
	out := []rule{}
	for _, k := range names {
		s, err := b.work.run("gamerule " + k)
		if err != nil {
			return nil, err
		}
		if m := ruleAnswer.FindStringSubmatch(s); m != nil {
			out = append(out, rule{k, strings.Trim(m[1], ".")})
		}
	}
	return out, nil
}

/* ---- creatures ---- */

type creature struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	H    float64 `json:"h"`
	Y    float64 `json:"y"`
	Life int     `json:"life,omitempty"`
	Way  float64 `json:"way"`            // degrees as the game counts them
	Job  string  `json:"job,omitempty"`  // of a villager
	Land string  `json:"land,omitempty"` // where a villager is from
}

var entityWord = regexp.MustCompile(`(.+?) has the following entity data: (\[[^\]]*\]|\{[^{}]*\}|-?[\d.]+[a-zA-Z]?)`)

// near asks all entities of a selector for a value. The answers come one behind another.
func (b *bridge) near(c *rcon, dim, who, what string) ([][2]string, error) {
	s, err := c.run("execute in " + dim + " as " + who + " run data get entity @s " + what)
	if err != nil {
		return nil, err
	}
	out := [][2]string{}
	for _, m := range entityWord.FindAllStringSubmatch(s, -1) {
		out = append(out, [2]string{strings.TrimSpace(m[1]), m[2]})
	}
	return out, nil
}

func (b *bridge) creatures(c *rcon, dim, who, kind string) ([]creature, error) {
	at, err := b.near(c, dim, who, "Pos")
	if err != nil || len(at) == 0 {
		return []creature{}, err
	}
	ids, err := b.near(c, dim, who, "UUID")
	if err != nil {
		return nil, err
	}
	ways, err := b.near(c, dim, who, "Rotation[0]")
	if err != nil {
		return nil, err
	}
	out := []creature{}
	for i, p := range at {
		v, _, err := parseSNBT(p[1])
		l, ok := v.([]any)
		if err != nil || !ok || len(l) != 3 {
			continue
		}
		x := creature{Name: p[0], Kind: kind, X: asFloat(l[0]), H: asFloat(l[1]), Y: asFloat(l[2])}
		if len(ids) == len(at) && ids[i][0] == p[0] { // something moved in or out between the two questions
			if u, _, err := parseSNBT(ids[i][1]); err == nil {
				n, _ := u.([]any)
				x.ID = uuidOf(n)
			}
		}
		if len(ways) == len(at) && ways[i][0] == p[0] {
			if v, _, err := parseSNBT(ways[i][1]); err == nil && isNumber(v) {
				x.Way = math.Round(asFloat(v))
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func (b *bridge) look3D(a *arguments) (any, error) {
	dim := a.dim()
	x0, z0, x1, z1 := a.int(), a.int(), a.int(), a.int()
	if x1-x0 > 1200 || z1-z0 > 1200 || x1 < x0 || z1 < z0 {
		return nil, errValue
	}
	box := fmt.Sprintf("x=%d,y=-512,z=%d,dx=%d,dy=1536,dz=%d", x0, z0, x1-x0, z1-z0)
	npcs, err := b.creatures(b.scene, dim, "@e["+box+",type=!player,type=!item,type=!experience_orb,tag=!mcadmin_figure,limit=120,sort=nearest]", "")
	if err != nil {
		return nil, err
	}
	if err := b.villagers(dim, box, npcs); err != nil {
		return nil, err
	}
	items, err := b.creatures(b.scene, dim, "@e["+box+",type=item,limit=60,sort=nearest]", "item")
	if err != nil {
		return nil, err
	}
	return map[string]any{"npcs": npcs, "items": items}, nil
}

// villagers adds what the game does not say in the name: a villager is called by the profession there. Professions
// change rarely, so they are not asked for every time.
func (b *bridge) villagers(dim, box string, l []creature) error {
	b.mu.Lock()
	if b.folk == nil || len(b.folk) > 5000 {
		b.folk = map[string]creature{}
	}
	ask := time.Since(b.folkAt) > 5*time.Second
	for i := range l {
		if _, known := b.folk[l[i].ID]; !known && time.Since(b.folkAt) > time.Second {
			ask = true
		}
	}
	ask = ask && len(l) > 0 && b.since("1.14")
	if ask {
		b.folkAt = time.Now()
	}
	b.mu.Unlock()
	if ask {
		for _, k := range []string{"villager", "zombie_villager"} {
			who := "@e[" + box + ",type=" + k + ",limit=120,sort=nearest]"
			data, err := b.near(b.scene, dim, who, "VillagerData")
			if err != nil {
				return err
			}
			if len(data) == 0 {
				continue
			}
			ids, err := b.near(b.scene, dim, who, "UUID")
			if err != nil {
				return err
			}
			if len(ids) != len(data) {
				continue
			}
			b.mu.Lock()
			for i := range data {
				u, _, err := parseSNBT(ids[i][1])
				v, _, err2 := parseSNBT(data[i][1])
				n, _ := u.([]any)
				c, ok := v.(compound)
				if err == nil && err2 == nil && ok && ids[i][0] == data[i][0] {
					b.folk[uuidOf(n)] = creature{Kind: "minecraft:" + k, Job: asText(c["profession"]), Land: asText(c["type"])}
				}
			}
			b.mu.Unlock()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range l {
		x, known := b.folk[l[i].ID]
		if !known && ask && l[i].ID != "" {
			b.folk[l[i].ID] = creature{} // somebody else
		}
		l[i].Kind, l[i].Job, l[i].Land = x.Kind, x.Job, x.Land
	}
	return nil
}

// noneOf tells whether a creature is of none of the given kinds: "yes", "no", "gone", or "kinds" when the game does not
// know some of them.
func (b *bridge) noneOf(id string, kinds []string) (string, error) {
	s, err := b.scene.run("execute as " + id + " if entity @s[type=!" + strings.Join(kinds, ",type=!") + "]")
	switch {
	case err != nil:
		return "", err
	case strings.Contains(s, "Test passed"):
		return "yes", nil
	case strings.Contains(s, "Test failed"):
		return "no", nil
	case strings.Contains(s, "<--[HERE]"):
		return "kinds", nil
	}
	return "gone", nil
}

func (b *bridge) residents() (any, error) {
	out := []creature{}
	for _, k := range []string{"villager", "wandering_trader", "iron_golem", "snow_golem", "cat", "wolf", "parrot", "horse", "donkey", "allay", "camel"} {
		if k == "allay" && !b.since("1.19") || k == "camel" && !b.since("1.20") {
			continue
		}
		who := "@e[type=" + k + ",limit=80]"
		l, err := b.creatures(b.work, "minecraft:overworld", who, "minecraft:"+k)
		if err != nil {
			return nil, err
		}
		if life, err := b.near(b.work, "minecraft:overworld", who, "Health"); err == nil && len(life) == len(l) {
			for i := range l {
				if v, _, err := parseSNBT(life[i][1]); err == nil {
					l[i].Life = int(math.Ceil(asFloat(v)))
				}
			}
		}
		out = append(out, l...)
	}
	return out, nil
}

/* ---- figures of administrators ---- */

// figureID is the same UUID for the same administrator, so the figure is found without asking.
func figureID(name string) string {
	h := sha256.Sum256([]byte("mcadmin figure " + name))
	h[6], h[8] = h[6]&0x0f|0x40, h[8]&0x3f|0x80
	x := hex.EncodeToString(h[:16])
	return x[:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:]
}

// avatar shows an administrator who walks in the browser as a figure with a name. Where no chunk is loaded nobody
// could see it and nothing happens.
func (b *bridge) avatar(a *arguments) error {
	name, d := a.text(), a.dim()
	x, y, z, turn := a.int(), a.int(), a.int(), a.int()
	id := figureID(name)
	place := func(n int) string { return strconv.FormatFloat(float64(n)/100, 'f', 2, 64) }
	b.mu.Lock()
	if b.figures == nil {
		b.figures = map[string]time.Time{}
	}
	_, known := b.figures[name]
	b.figures[name] = time.Now()
	b.mu.Unlock()
	s, err := b.scene.run(fmt.Sprintf("execute in %s run tp %s %s %s %s %d 0", d, id, place(x), place(y), place(z), turn))
	if err != nil || strings.HasPrefix(s, "Teleported") {
		return err
	}
	if known { // it stays in an unloaded chunk or in another dimension
		b.scene.run("kill " + id)
	}
	word := snbtQuote("[MCAdmin] " + name)
	if !b.since("1.21.5") {
		j, _ := json.Marshal(map[string]string{"text": "[MCAdmin] " + name, "color": "aqua"})
		word = snbtQuote(string(j))
	}
	raw, _ := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	n := [4]int32{}
	for i := range n {
		n[i] = int32(binary.BigEndian.Uint32(raw[i*4:]))
	}
	s, err = b.scene.run(fmt.Sprintf("execute in %s run summon armor_stand %s %s %s {UUID:[I;%d,%d,%d,%d],Tags:[\"mcadmin_figure\"],NoGravity:1b,Invulnerable:1b,ShowArms:1b,NoBasePlate:1b,DisabledSlots:4144959,CustomNameVisible:1b,CustomName:%s}",
		d, place(x), place(y), place(z), n[0], n[1], n[2], n[3], word))
	if err != nil || !strings.HasPrefix(s, "Summoned") || !b.since("1.17") {
		return err
	}
	b.dress(name, nil)
	return nil
}

var (
	figureParts  = []string{"armor.head", "armor.chest", "armor.legs", "armor.feet", "weapon.mainhand", "weapon.offhand"}
	usualClothes = []string{"minecraft:player_head", "minecraft:leather_chestplate", "minecraft:leather_leggings", "minecraft:leather_boots", "minecraft:air", "minecraft:air"}
)

// dressed says what a figure has on. Without armour it wears leather, a bare stand would not look like somebody.
func dressed(l []string) []string {
	out := slices.Clone(usualClothes)
	for i, id := range l {
		if id != "" && i < len(out) {
			out[i] = id
		}
	}
	return out
}

// dress puts clothes on a figure. was is what it has on already, nil for a new figure.
func (b *bridge) dress(name string, was []string) {
	if !b.since("1.17") {
		return
	}
	b.mu.Lock()
	now := dressed(b.wear[name])
	b.mu.Unlock()
	for i, id := range now {
		if was == nil || dressed(was)[i] != id {
			b.scene.run("item replace entity " + figureID(name) + " " + figureParts[i] + " with " + id)
		}
	}
}

// tidyFigures removes figures of those who have closed the browser.
func (b *bridge) tidyFigures() {
	b.mu.Lock()
	gone := []string{}
	for n, t := range b.figures {
		if time.Since(t) > 20*time.Second {
			gone = append(gone, n)
			delete(b.figures, n)
		}
	}
	b.mu.Unlock()
	for _, n := range gone {
		b.scene.run("kill " + figureID(n))
	}
}
