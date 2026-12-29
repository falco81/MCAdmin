package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Messages to players: templates that all servers share, and messages that a server sends on its own
// when something happens. Texts have tags for colours: [c/FF0000:red].

const maxText = 600

var colourForm = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// msgTemplate is the look of a message: lines with tags, one of which has the place {text}. Without
// that place it is a whole message prepared for repeated use.
type msgTemplate struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Builtin string `json:"builtin,omitempty"` // the original it was made from
	Colour  string `json:"colour"`
	Text    string `json:"text"`
}

func (t *msgTemplate) valid() bool {
	return (t.Name != "" || t.Builtin != "") && len(t.Name) <= 80 && validText(t.Text) && colourForm.MatchString(t.Colour)
}

func validText(t string) bool {
	return strings.TrimSpace(t) != "" && len(t) <= 4000 && !slices.ContainsFunc(strings.Split(t, "\n"), func(l string) bool { return utf8.RuneCountInString(l) > maxText })
}

// builtinTemplates use only colours and items that every version of the game has.
func builtinTemplates() []msgTemplate {
	line := func(c string, n int) string { return "[c/" + c + ":" + strings.Repeat("=", n) + "]" }
	return []msgTemplate{
		{Builtin: "plain", Colour: "#ffffff", Text: "{text}"},
		{Builtin: "welcome", Colour: "#ffcc33", Text: "[c/FFCC33:❤] [c/FFCC33:★] [c/33E0A1:{server}] [c/FFCC33:★] [c/FFCC33:❤]\n{text}"},
		{Builtin: "news", Colour: "#ffffff", Text: line("FFCC33", 40) + "\n[c/FFCC33:✉] {text}\n" + line("FFCC33", 40)},
		{Builtin: "warning", Colour: "#ff8c1a", Text: line("FF4040", 40) + "\n[c/FFCC33:⚠] [c/FF4040:WARNING] [c/FFCC33:⚠]\n{text}\n" + line("FF4040", 40)},
		{Builtin: "trophy", Colour: "#ffcc33", Text: "[c/FFCC33:●] [c/FFCC33:●] [c/FFCC33:●] [c/FFCC33:***] [c/FFCC33:●] [c/FFCC33:●] [c/FFCC33:●]\n{text}"},
		{Builtin: "boss", Colour: "#b266ff", Text: "[c/FFCC33:☠] [c/B266FF:>>>] {text}"},
		{Builtin: "victory", Colour: "#66dd33", Text: "[c/FFCC33:⚔] [c/66DD33:***] {text}"},
		{Builtin: "tip", Colour: "#33ccff", Text: "[c/FFCC33:➤] {text}"},
		{Builtin: "night", Colour: "#5599ff", Text: "[c/FFCC33:☾] {text}"},
		{Builtin: "treasure", Colour: "#ffcc33", Text: "[c/FFCC33:◆] [c/FFCC33:●] {text}"},
		{Builtin: "party", Colour: "#ff66cc", Text: "[c/FF4040:~][c/FF8C1A:~][c/FFCC33:~][c/66DD33:~][c/33CCFF:~][c/B266FF:~] {text} [c/B266FF:~][c/33CCFF:~][c/66DD33:~][c/FFCC33:~][c/FF8C1A:~][c/FF4040:~]"},
		{Builtin: "christmas", Colour: "#ffffff", Text: "[c/FFCC33:❄] [c/66DD33:*][c/FF4040:*][c/66DD33:*] {text} [c/66DD33:*][c/FF4040:*][c/66DD33:*] [c/FFCC33:❄]"},
	}
}

// wrap puts a text into a template. A line of the template repeats for every line of the text.
func (t *msgTemplate) wrap(text string) string {
	if t == nil || !strings.Contains(t.Text, "{text}") {
		return text
	}
	out := []string{}
	for _, l := range strings.Split(t.Text, "\n") {
		if !strings.Contains(l, "{text}") {
			out = append(out, l)
			continue
		}
		for _, x := range strings.Split(text, "\n") {
			out = append(out, strings.ReplaceAll(l, "{text}", x))
		}
	}
	return strings.Join(out, "\n")
}

var msgEvents = []string{"join", "first_join", "leave", "players_online", "death", "chat_word", "interval", "clock", "calendar", "day", "night", "boss_spawn", "boss_defeated", "event_start", "event_end", "new_world", "contest_end", "before_stop"}

// personal events may be told only to the player they are about.
var personal = []string{"join", "first_join", "death", "chat_word"}

// msgRule sends a message when something happens. More texts take turns.
type msgRule struct {
	ID       string   `json:"id"`
	On       bool     `json:"on"`
	Event    string   `json:"event"`
	Private  bool     `json:"private"` // only to the player it is about
	Show     string   `json:"show"`    // how, see show.go
	Seconds  int      `json:"seconds"` // how long beside the game
	Colour   string   `json:"colour"`
	Template string   `json:"template"`
	Texts    []string `json:"texts"`   // empty until it is switched on for the first time
	Minutes  int      `json:"minutes"` // for interval
	Clock    string   `json:"clock"`   // HH:MM for clock and calendar
	Days     []int    `json:"days"`    // for clock, 0 is Sunday, none means every day
	Date     string   `json:"date"`    // MM-DD for calendar
	Number   int      `json:"number"`  // for players_online
	Words    string   `json:"words"`   // for chat_word
	Players  int      `json:"players"` // at least so many must be here
	Delay    int      `json:"delay"`   // seconds before it is sent
	Pause    int      `json:"pause"`   // seconds before it may be sent again
}

var dateForm = regexp.MustCompile(`^(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$`)

func (r *msgRule) valid() bool {
	if r.On && len(r.Texts) == 0 || len(r.Texts) > 30 || slices.ContainsFunc(r.Texts, func(t string) bool { return !validText(t) }) {
		return false
	}
	if len(r.Days) > 7 || slices.ContainsFunc(r.Days, func(d int) bool { return d < 0 || d > 6 }) || len(r.Template) > 40 || r.Private && !slices.Contains(personal, r.Event) {
		return false
	}
	return slices.Contains(msgEvents, r.Event) && slices.Contains(showForms, r.Show) && r.Seconds >= 0 && r.Seconds <= 600 && colourForm.MatchString(r.Colour) && r.Players >= 0 && r.Pause >= 0 && r.Pause <= 86400 && r.Delay >= 0 && r.Delay <= 3600 &&
		(r.Event != "interval" || r.Minutes >= 1 && r.Minutes <= 10080) && (r.Event != "clock" && r.Event != "calendar" || clockForm.MatchString(r.Clock)) && (r.Event != "calendar" || dateForm.MatchString(r.Date)) &&
		(r.Event != "players_online" || r.Number >= 1 && r.Number <= 255) && (r.Event != "chat_word" || strings.TrimSpace(r.Words) != "")
}

// messagesReady is the set of prepared messages a server has. A higher number adds the new ones.
const messagesReady = "1"

// builtinMessages have no texts, the web interface offers them in the language of the administrator.
func builtinMessages() []*msgRule {
	make := func(event, template, colour string, more func(*msgRule)) *msgRule {
		r := &msgRule{ID: newID(), Event: event, Template: "b-" + template, Colour: colour, Texts: []string{}, Days: []int{}, Minutes: 30, Clock: "20:00", Date: "12-24", Number: 5}
		if more != nil {
			more(r)
		}
		return r
	}
	alone := func(r *msgRule) { r.Private, r.Delay, r.Show = true, 3, "window" }
	return []*msgRule{
		make("first_join", "welcome", "#ffcc33", alone),
		make("join", "welcome", "#ffcc33", alone),
		make("leave", "plain", "#c8c8c8", nil),
		make("players_online", "party", "#ff66cc", func(r *msgRule) { r.Pause = 3600 }),
		make("death", "plain", "#ff4040", func(r *msgRule) { r.Pause = 60 }),
		make("chat_word", "tip", "#33ccff", func(r *msgRule) { r.Words, r.Private = "help, pomoc, rules, pravidla", true }),
		make("interval", "tip", "#33ccff", func(r *msgRule) { r.Players, r.Minutes = 1, 60 }),
		make("clock", "news", "#ffffff", func(r *msgRule) { r.Players = 1 }),
		make("calendar", "christmas", "#ffffff", func(r *msgRule) { r.Clock = "18:00" }),
		make("day", "treasure", "#ffcc33", func(r *msgRule) { r.Players = 1 }),
		make("night", "night", "#5599ff", func(r *msgRule) { r.Players = 1 }),
		make("boss_spawn", "boss", "#b266ff", nil),
		make("boss_defeated", "victory", "#66dd33", nil),
		make("event_start", "warning", "#ff8c1a", nil),
		make("event_end", "victory", "#66dd33", nil),
		make("new_world", "news", "#ffffff", func(r *msgRule) { r.Players = 1 }),
		make("contest_end", "trophy", "#ffcc33", nil),
		make("before_stop", "warning", "#ff8c1a", nil),
	}
}

// seedTemplates adds the original templates, at the first start or when an administrator wants the missing ones back.
func (s *store) seedTemplates(again bool) error {
	if ready, err := s.option("templates_ready"); err != nil || ready != "" && !again {
		return err
	}
	for i, t := range builtinTemplates() {
		t.ID = "b-" + t.Builtin
		b, _ := json.Marshal(t)
		if _, err := s.db.Exec(`INSERT IGNORE INTO message_templates (id,created,data) VALUES (?,?,?)`, t.ID, time.Date(2000, 1, 1, 0, 0, i, 0, time.UTC), string(b)); err != nil {
			return err
		}
	}
	return s.setOption("templates_ready", "1")
}

type event struct {
	kind   string
	player *Player
	name   string // of a player who has left, of a boss or of an event of the game
	rule   *msgRule
	more   []string // other values, {name} and what it means
}

type messenger struct {
	g *Game

	mu    sync.Mutex
	rules []*msgRule
	sent  map[string]time.Time
	turn  map[string]int
	fresh bool // a new world waits for its first player
}

// load reads the messages of a server. The first time it adds the prepared ones, all switched off.
// show is a setting of version 1.0.0: the rules are told to everybody who comes.
func (m *messenger) load(g *Game, show bool) error {
	m.g, m.sent, m.turn = g, map[string]time.Time{}, map[string]int{}
	g.srv.db.jsonOption("messages:"+g.id, &m.rules)
	ready, err := g.srv.db.option("messages_ready:" + g.id)
	if err != nil {
		return err
	}
	if ready == "" {
		for _, r := range builtinMessages() {
			if show && r.Event == "join" {
				r.On, r.Template, r.Texts = true, "b-plain", []string{"{rules}"}
			} else if slices.ContainsFunc(m.rules, func(x *msgRule) bool { return x.Event == r.Event }) {
				continue
			}
			m.rules = append(m.rules, r)
		}
		if err := g.srv.db.setJSONOption("messages:"+g.id, m.rules); err != nil {
			return err
		}
		if err := g.srv.db.setOption("messages_ready:"+g.id, messagesReady); err != nil {
			return err
		}
	}
	for _, r := range m.rules {
		m.sent[r.ID] = time.Now()
	}
	return nil
}

func (m *messenger) fill(text string, e event) string {
	n, name := m.g.info(), e.name
	if e.player != nil {
		name = e.player.Name
	}
	v := []string{"{player}", name, "{boss}", e.name, "{event}", e.name, "{server}", n.Name, "{real_time}", time.Now().Format("15:04")}
	if st := m.g.now(); st != nil {
		v = append(v, "{online}", strconv.Itoa(len(st.Players)), "{max}", strconv.Itoa(st.Max), "{world}", st.Name, "{time}", gameClock(st))
	}
	if strings.Contains(text, "{rules}") {
		v = append(v, "{rules}", m.g.rules.current().text())
	}
	return strings.NewReplacer(append(e.more, v...)...).Replace(text)
}

// fire sends all messages that belong to an event.
func (m *messenger) fire(e event) {
	st := m.g.now()
	if st == nil {
		return
	}
	now := time.Now()
	type ready struct {
		r    msgRule
		text string
	}
	list := []ready{}
	m.mu.Lock()
	for _, r := range m.rules {
		if !r.On || r.Event != e.kind || e.rule != nil && e.rule != r || len(st.Players) < r.Players || r.Pause > 0 && now.Sub(m.sent[r.ID]) < time.Duration(r.Pause)*time.Second {
			continue
		}
		if len(r.Texts) == 0 || r.Private && e.player == nil {
			continue
		}
		m.sent[r.ID] = now
		list = append(list, ready{*r, r.Texts[m.turn[r.ID]%len(r.Texts)]})
		m.turn[r.ID]++
	}
	m.mu.Unlock()
	if len(list) == 0 {
		return
	}
	send := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour) // delays may add up
		defer cancel()
		for _, x := range list {
			if x.r.Delay > 0 && e.kind != "before_stop" {
				select {
				case <-time.After(time.Duration(x.r.Delay) * time.Second):
				case <-m.g.srv.ctx.Done():
					return
				}
			}
			if err := m.send(ctx, x.r.Colour, m.fill(m.g.srv.db.template(x.r.Template).wrap(x.text), e), map[bool]*Player{true: e.player}[x.r.Private], x.r.Show, x.r.Seconds, "auto", x.r.Event); err != nil {
				log.Printf("%s: messages: %v", m.g.id, err)
			}
		}
	}
	if e.kind == "before_stop" {
		send()
		return
	}
	go func() {
		if e.kind == "join" || e.kind == "first_join" {
			time.Sleep(time.Second)
		}
		send()
	}()
}

// send writes a text of more lines to everybody or to one player.
func (m *messenger) send(ctx context.Context, colour, text string, to *Player, how string, seconds int, kind, author string) error {
	st := m.g.now()
	if how != "" && st != nil {
		list := st.Players
		if to != nil {
			list = []Player{*to}
		}
		missed := []Player{}
		for _, p := range list {
			if err := m.g.show(p, how, colour, text, seconds); err != nil {
				missed = append(missed, p) // dead or no place around, the chat always works
			}
		}
		for _, p := range missed {
			if err := m.chatLines(ctx, colour, text, &p); err != nil && to != nil {
				return err
			}
		}
	} else if err := m.chatLines(ctx, colour, text, to); err != nil {
		return err
	}
	if to != nil {
		author += " → " + to.Name
	}
	m.g.activity(kind, author, text)
	return nil
}

func (m *messenger) chatLines(ctx context.Context, colour, text string, to *Player) error {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimRight(l, " \r"); l == "" {
			continue
		}
		var err error
		if to != nil {
			err = m.g.tell(ctx, to, colour, l)
		} else {
			err = m.g.say(ctx, colour, l)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *messenger) joined(p *Player, first bool) {
	q := *p
	if st := m.g.now(); st != nil {
		m.online(len(st.Players))
	}
	m.mu.Lock()
	fresh := m.fresh
	m.fresh = false
	m.mu.Unlock()
	if fresh {
		m.fire(event{kind: "new_world", player: &q})
	}
	if first {
		m.fire(event{kind: "first_join", player: &q})
	}
	m.fire(event{kind: "join", player: &q})
}

// online tells that the number of players was reached by somebody who has just come.
func (m *messenger) online(n int) {
	m.mu.Lock()
	due := []*msgRule{}
	for _, r := range m.rules {
		if r.On && r.Event == "players_online" && r.Number == n {
			due = append(due, r)
		}
	}
	m.mu.Unlock()
	for _, r := range due {
		m.fire(event{kind: "players_online", rule: r, more: []string{"{value}", strconv.Itoa(n)}})
	}
}

func (m *messenger) chat(p *Player, text string) {
	m.mu.Lock()
	list := []*msgRule{}
	for _, r := range m.rules {
		if r.On && r.Event == "chat_word" && rude(text, r.Words) {
			list = append(list, r)
		}
	}
	m.mu.Unlock()
	for _, r := range list {
		m.fire(event{kind: "chat_word", player: p, rule: r})
	}
}

// changes compares two states of the world.
func (m *messenger) changes(a, b *State) {
	if a.Day != b.Day {
		m.fire(event{kind: map[bool]string{true: "day", false: "night"}[b.Day]})
	}
	for _, x := range b.Bosses {
		if !slices.ContainsFunc(a.Bosses, func(y Boss) bool { return x.Name == y.Name }) {
			m.g.activity("boss", x.Name, "spawn")
			m.fire(event{kind: "boss_spawn", name: x.Name})
		}
	}
	for _, x := range a.Bosses {
		// A boss that flew away is not defeated: it had much life left a second before.
		if x.Life*5 < x.LifeMax && !slices.ContainsFunc(b.Bosses, func(y Boss) bool { return x.Name == y.Name }) {
			m.g.activity("boss", x.Name, "defeated")
			m.fire(event{kind: "boss_defeated", name: x.Name})
		}
	}
	names := func(s *State) []string {
		out := slices.Clone(s.Events)
		return out
	}
	was, is := names(a), names(b)
	for _, x := range is {
		if !slices.Contains(was, x) {
			m.g.activity("event", x, "start")
			m.fire(event{kind: "event_start", name: eventNames[x]})
		}
	}
	for _, x := range was {
		if !slices.Contains(is, x) {
			m.g.activity("event", x, "end")
			m.fire(event{kind: "event_end", name: eventNames[x]})
		}
	}
}

var eventNames = map[string]string{"rain": "Rain", "thunder": "Thunderstorm"}

func (m *messenger) beforeStop(ctx context.Context) {
	st := m.g.now()
	if st == nil || len(st.Players) == 0 {
		return
	}
	m.mu.Lock()
	any := slices.ContainsFunc(m.rules, func(r *msgRule) bool { return r.On && r.Event == "before_stop" })
	m.mu.Unlock()
	if any {
		m.fire(event{kind: "before_stop"})
		select {
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
		}
	}
}

// timed sends messages that belong to a time.
func (m *messenger) timed(now time.Time) {
	m.mu.Lock()
	due := []*msgRule{}
	for _, r := range m.rules {
		if r.On && r.Event == "interval" && now.Sub(m.sent[r.ID]) >= time.Duration(r.Minutes)*time.Minute ||
			r.On && r.Event == "clock" && now.Format("15:04") == r.Clock && (len(r.Days) == 0 || slices.Contains(r.Days, int(now.Weekday()))) && now.Sub(m.sent[r.ID]) > 2*time.Minute ||
			r.On && r.Event == "calendar" && now.Format("01-02 15:04") == r.Date+" "+r.Clock && now.Sub(m.sent[r.ID]) > 2*time.Minute {
			due = append(due, r)
		}
	}
	m.mu.Unlock()
	for _, r := range due {
		m.fire(event{kind: r.Event, rule: r})
	}
}

// watch does what belongs to one server and to a time.
func (g *Game) watch(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			g.auto.timed(now)
			g.rules.planned(ctx, now)
			g.snapshots(ctx, now)
		}
	}
}

/* ---- the web interface ---- */

func newID() string { b := make([]byte, 6); rand.Read(b); return hex.EncodeToString(b) }

func (s *store) template(id string) *msgTemplate {
	var data string
	t := &msgTemplate{}
	if id == "" || s.db.QueryRow(`SELECT data FROM message_templates WHERE id=?`, id).Scan(&data) != nil || json.Unmarshal([]byte(data), t) != nil {
		return nil
	}
	return t
}

// uses tells which messages contain the rules.
func (m *messenger) uses() []map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []map[string]any{}
	for _, e := range []string{"first_join", "join", "interval"} {
		on := slices.ContainsFunc(m.rules, func(r *msgRule) bool {
			return r.Event == e && r.On && slices.ContainsFunc(r.Texts, func(t string) bool { return strings.Contains(t, "{rules}") })
		})
		out = append(out, map[string]any{"event": e, "on": on})
	}
	return out
}

// useTexts come before the rules in a message that had no text of its own.
var useTexts = map[string][2]string{"first_join": {"Welcome, {player}! These are our rules:", "Vítej, {player}! Tohle jsou naše pravidla:"}, "join": {"Hello {player}, remember our rules:", "Ahoj {player}, připomínáme pravidla:"},
	"interval": {"Rules of this server:", "Pravidla tohoto serveru:"}}

// use puts the rules into a message or takes them out.
func (m *messenger) use(e string, on bool, lang string) error {
	words, ok := useTexts[e]
	if !ok {
		return codeError("bad_value")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list := slices.Clone(m.rules)
	at := slices.IndexFunc(list, func(r *msgRule) bool {
		return r.Event == e && slices.ContainsFunc(r.Texts, func(t string) bool { return strings.Contains(t, "{rules}") })
	})
	if at < 0 {
		at = slices.IndexFunc(list, func(r *msgRule) bool { return r.Event == e })
	}
	if at < 0 {
		for _, r := range builtinMessages() {
			if r.Event == e {
				list, at = append(list, r), len(list)
			}
		}
	}
	r := *list[at]
	r.Texts = slices.Clone(r.Texts)
	if on {
		first := words[0]
		if lang == "cs" {
			first = words[1]
		}
		if len(r.Texts) == 0 {
			r.Texts = []string{first}
		}
		for i := range r.Texts {
			if !strings.Contains(r.Texts[i], "{rules}") {
				r.Texts[i] += "\n{rules}"
			}
		}
		r.On = true
	} else {
		texts := []string{}
		for _, t := range r.Texts {
			if t = strings.TrimSpace(strings.ReplaceAll(t, "{rules}", "")); t != "" {
				texts = append(texts, t)
			}
		}
		if r.Texts = texts; len(texts) == 0 || len(texts) == 1 && (texts[0] == words[0] || texts[0] == words[1]) {
			r.On, r.Texts = false, []string{}
		}
	}
	list[at] = &r
	if err := m.g.srv.db.setJSONOption("messages:"+m.g.id, list); err != nil {
		return err
	}
	m.rules, m.sent[r.ID] = list, time.Now()
	return nil
}

func (s *store) templates() ([]msgTemplate, error) {
	rows, err := s.db.Query(`SELECT data FROM message_templates ORDER BY created,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []msgTemplate{}
	for rows.Next() {
		var data string
		var t msgTemplate
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(data), &t) == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (s *server) getMessages(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	t, err := s.db.templates()
	if err != nil {
		oops(w, err)
		return
	}
	g.auto.mu.Lock()
	rules := slices.Clone(g.auto.rules)
	g.auto.mu.Unlock()
	if rules == nil {
		rules = []*msgRule{}
	}
	reply(w, map[string]any{"templates": t, "rules": rules, "events": msgEvents})
}

func (s *server) postMessages(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, ID, Colour, Text, Name, Look, Show string
		Player, Seconds                            int
		Template                                   *msgTemplate
		Rule                                       *msgRule
	}
	if !readJSON(w, r, &in) {
		return
	}
	// Messages have more lines, so they are cleaned line by line.
	clean := func(t string) string {
		ls := strings.Split(strings.TrimSpace(t), "\n")
		for i := range ls {
			ls[i] = cleanText(ls[i])
		}
		return strings.Join(ls, "\n")
	}
	saveRules := func(list []*msgRule) error {
		if err := s.db.setJSONOption("messages:"+g.id, list); err != nil {
			return err
		}
		g.auto.mu.Lock()
		g.auto.rules = list
		g.auto.mu.Unlock()
		s.log(a, "messages", "%s", g.info().Name)
		return nil
	}
	g.auto.mu.Lock()
	rules := slices.Clone(g.auto.rules)
	g.auto.mu.Unlock()
	at := slices.IndexFunc(rules, func(r *msgRule) bool { return r.ID == in.ID })
	var err error
	switch in.Action {
	case "send":
		in.Text = clean(in.Text)
		if !validText(in.Text) || !colourForm.MatchString(in.Colour) || !slices.Contains(showForms, in.Show) || in.Seconds < 0 || in.Seconds > 600 {
			fail(w, http.StatusBadRequest, "bad_text")
			return
		}
		var to *Player
		if in.Name != "" {
			if to = g.player(in.Player, in.Name); to == nil {
				fail(w, http.StatusConflict, "no_player")
				return
			}
		}
		kind := "admin"
		if to != nil {
			kind = "private"
		}
		if err := g.auto.send(r.Context(), in.Colour, g.auto.fill(s.db.template(in.Look).wrap(in.Text), event{player: to}), to, in.Show, in.Seconds, kind, a.Name); err != nil {
			gameFail(w, err)
			return
		}
	case "template":
		t := in.Template
		if t == nil || len(t.ID) > 12 {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		t.Name, t.Text, t.Builtin = cleanText(t.Name), clean(t.Text), ""
		if old := s.db.template(t.ID); old != nil {
			t.Builtin = old.Builtin
		}
		if !t.valid() {
			fail(w, http.StatusBadRequest, "bad_text")
			return
		}
		if t.ID == "" {
			t.ID = newID()
		}
		b, _ := json.Marshal(t)
		_, err = s.db.db.Exec(`INSERT INTO message_templates (id,created,data) VALUES (?,?,?) ON DUPLICATE KEY UPDATE data=VALUES(data)`, t.ID, time.Now().UTC(), string(b))
	case "templates_back":
		err = s.db.seedTemplates(true)
	case "template_original":
		for _, t := range builtinTemplates() {
			if "b-"+t.Builtin == in.ID {
				t.ID = in.ID
				b, _ := json.Marshal(t)
				_, err = s.db.db.Exec(`UPDATE message_templates SET data=? WHERE id=?`, string(b), t.ID)
			}
		}
	case "template_delete":
		_, err = s.db.db.Exec(`DELETE FROM message_templates WHERE id=?`, in.ID)
	case "rule":
		n := in.Rule
		if n == nil {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		for i := range n.Texts {
			n.Texts[i] = clean(n.Texts[i])
		}
		if n.Words = cleanText(n.Words); !n.valid() {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		at = slices.IndexFunc(rules, func(r *msgRule) bool { return r.ID == n.ID && n.ID != "" })
		if at < 0 {
			if n.ID = newID(); len(rules) >= 200 {
				fail(w, http.StatusBadRequest, "bad_value")
				return
			}
			rules = append(rules, n)
		} else {
			rules[at] = n
		}
		g.auto.mu.Lock()
		g.auto.sent[n.ID] = time.Now()
		g.auto.mu.Unlock()
		err = saveRules(rules)
	case "rule_switch", "rule_delete", "rule_try":
		if at < 0 {
			fail(w, http.StatusNotFound, "bad_request")
			return
		}
		switch in.Action {
		case "rule_switch":
			n := *rules[at]
			n.On = !n.On
			rules[at] = &n
			err = saveRules(rules)
		case "rule_delete":
			err = saveRules(slices.Delete(rules, at, at+1))
		default: // only to look at it
			n := rules[at]
			for _, t := range n.Texts {
				if err := g.auto.send(r.Context(), n.Colour, g.auto.fill(s.db.template(n.Template).wrap(t), event{name: "…", more: []string{"{value}", strconv.Itoa(n.Number), "{first}", "1. …", "{second}", "2. …", "{third}", "3. …"}}), nil, n.Show, n.Seconds, "auto", n.Event); err != nil {
					gameFail(w, err)
					return
				}
			}
		}
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}
