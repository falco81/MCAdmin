package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Watching the rules of one server: names, the chat, players who do nothing, votes, contests, and
// restarts and new worlds at a planned time. What the rules are is in gamerules.go.

type said struct {
	at   time.Time
	text string
}

type warned struct {
	count int
	last  time.Time
}

// add counts another offence and tells whether it is one too many. Offences that came long after the
// previous one start from the beginning.
func (w *warned) add(now time.Time, allowed, forget int64) bool {
	if forget > 0 && now.Sub(w.last) >= time.Duration(forget)*time.Minute {
		w.count = 0
	}
	w.count, w.last = w.count+1, now
	return int64(w.count) > allowed
}

type record struct {
	lines    []said
	warnings map[string]*warned
	x, y     float64
	moved    time.Time
}

type vote struct {
	kind  string // kick, day, night, rain or sun
	rule  string
	name  string // of the player to be kicked
	by    string
	until time.Time
	yes   map[string]bool // addresses, so that one person has one voice
	no    map[string]bool
}

type ruleBook struct {
	g *Game

	mu     sync.Mutex
	set    *gameRules // never changed, only replaced
	people map[string]*record
	vote   *vote
	last   map[string]time.Time // of the last vote of an address
	told   map[string]bool      // announcements of a planned work
	giving map[string]bool
	looked time.Time
}

func (r *ruleBook) load(g *Game) error {
	r.g, r.people, r.last, r.told, r.giving = g, map[string]*record{}, map[string]time.Time{}, map[string]bool{}, map[string]bool{}
	text, err := g.srv.db.option("rules:" + g.id)
	if err != nil {
		return err
	}
	set, err := parseRules([]byte(text))
	if err != nil {
		log.Printf("%s: rules: %v", g.id, err)
		set = defaultRules()
	}
	r.set = set
	r.loadWarnings()
	return g.auto.load(g, false)
}

func (r *ruleBook) current() *gameRules { r.mu.Lock(); defer r.mu.Unlock(); return r.set }

func (r *ruleBook) of(name string) *record {
	k := playerKey(name)
	if r.people[k] == nil {
		r.people[k] = &record{warnings: map[string]*warned{}}
	}
	return r.people[k]
}

func (r *ruleBook) left(k string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.people[k]; p != nil {
		p.lines, p.moved = nil, time.Time{}
	}
}

func listed(names, name string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(names, func(c rune) bool { return c == '\n' || c == ',' }), func(n string) bool { return playerKey(n) == playerKey(name) })
}

// nobody tells a name that is not a name: Player, 123 or ---.
func nobody(name, words string) bool {
	return !strings.ContainsFunc(name, unicode.IsLetter) || rude(name, words) && len(tokens(name)) < 2
}

// nameOffence returns the rule that a name breaks with what the player is told.
func (g *gameRules) nameOffence(name string) (rule, why string) {
	if g.on("decent_names") && rude(name, g.Rules["decent_names"].Words) {
		return "decent_names", g.say("Please choose a decent name.", "Zvol si prosím slušné jméno.")
	}
	if g.on(teamNames) {
		if _, bad := decentName(name, g.Rules[teamNames].Words, nil); bad {
			return teamNames, g.say("Your name looks like the team of the server. Please choose another one.", "Tvoje jméno vypadá jako správce serveru. Zvol si prosím jiné.")
		}
	}
	if g.on("real_name") && nobody(name, g.Rules["real_name"].Words) {
		return "real_name", g.say("Please choose a name of your own.", "Zvol si prosím vlastní jméno.")
	}
	return "", ""
}

// joined checks a player who is new here.
func (r *ruleBook) joined(p *Player) {
	who := *p
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if b := r.g.srv.bannedNow(r.g.id, who.Name, who.IP); b != nil {
			r.g.mark(who.Name, "banned")
			r.done(r.g.kick(ctx, &who, banText(b)))
			return
		}
		if !r.enter(ctx, &who) {
			return
		}
		r.welcome(ctx, &who)
	}()
}

// enter applies the rules about who may be here. It returns false when the player has to go.
func (r *ruleBook) enter(ctx context.Context, p *Player) bool {
	g, role := r.current(), r.g.srv.baseOf(p.Name)
	known := role != "" && role != "watched"
	refuse := func(rule, reason, why string) bool {
		r.audit("rule_kick", "%s: %s", p.Name, rule)
		r.g.mark(p.Name, reason)
		r.done(r.g.kick(ctx, p, why))
		return false
	}
	if known {
		return true
	}
	if r.g.srv.tags.used(p.Name) {
		return refuse(teamNames, "name", g.say("Your name begins with a tag of the team of the server. Please choose another one.", "Tvoje jméno začíná štítkem správců serveru. Zvol si prosím jiné."))
	}
	if g.on("invited") && !listed(g.Rules["invited"].Words, p.Name) {
		return refuse("invited", "not_invited", g.say("This server is for invited players only.", "Tento server je jen pro pozvané hráče."))
	}
	if rule, why := g.nameOffence(p.Name); rule != "" {
		r.punish(ctx, p, rule, why, p.Name, "name")
		return false
	}
	st := r.g.now()
	if st == nil {
		return true
	}
	if g.on("per_address") {
		same := 0
		for _, x := range st.Players {
			if x.IP == p.IP {
				same++
			}
		}
		if int64(same) > g.num("per_address") {
			return refuse("per_address", "kicked", g.say("Too many players from your address.", "Z tvé adresy už hraje dost hráčů."))
		}
	}
	if g.on("name_changes") {
		names := int64(0)
		since := time.Now().UTC().Add(-time.Duration(g.opt("name_changes", "hours")) * time.Hour)
		r.g.srv.db.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT player) FROM visits WHERE server=? AND ip=? AND started>?`, r.g.id, p.IP, since).Scan(&names)
		if names > g.num("name_changes") {
			r.punish(ctx, p, "name_changes", g.say("Please do not change your name all the time.", "Neměň si prosím pořád jméno."), p.Name, "kicked")
			return false
		}
	}
	if g.on("reserved") && int64(len(st.Players)) > int64(st.Max)-g.num("reserved") && !r.regular(ctx, p.Name, g.opt("reserved", "hours")) {
		return refuse("reserved", "kicked", g.say("The last places are kept for regular players. Please try it later.", "Poslední místa jsou pro stálé hráče. Zkus to prosím později."))
	}
	return true
}

func (r *ruleBook) regular(ctx context.Context, name string, hours int64) bool {
	seconds := int64(0)
	r.g.srv.db.db.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(TIMESTAMPDIFF(SECOND,started,COALESCE(ended,seen))),0) AS SIGNED) FROM visits WHERE player=? AND server=?`, playerKey(name), r.g.id).Scan(&seconds)
	return seconds >= hours*3600
}

// welcome gives the things for the start, once to every player in every world.
func (r *ruleBook) welcome(ctx context.Context, p *Player) {
	g, st := r.current(), r.g.now()
	list, _ := gifts(g.Rules["welcome_items"].Words)
	if !g.on("welcome_items") || len(list) == 0 || st == nil {
		return
	}
	var given struct {
		World   string
		Players map[string]bool
	}
	option, k := "gifts:"+r.g.id, playerKey(p.Name)
	r.mu.Lock()
	r.g.srv.db.jsonOption(option, &given)
	if world := st.Name + "\n" + st.Seed; given.World != world {
		given.World, given.Players = world, nil
	}
	had := given.Players[k]
	if !had {
		if given.Players == nil {
			given.Players = map[string]bool{}
		}
		given.Players[k] = true
		r.done(r.g.srv.db.setJSONOption(option, given))
	}
	r.mu.Unlock()
	if had {
		return
	}
	time.Sleep(3 * time.Second) // until the world around the player is there
	for _, x := range list {
		if _, err := r.g.ask(ctx, "give", p.ID, p.Name, x.id, x.n, ""); err != nil {
			r.done(err)
			return
		}
	}
	r.audit("rule_gift", "%s", p.Name)
}

func (r *ruleBook) done(err error) {
	if err != nil {
		log.Printf("%s: rules: %v", r.g.id, err)
	}
}

// lines writes a text of more lines to one player.
func (r *ruleBook) lines(ctx context.Context, p *Player, text string) {
	colour := r.current().Colour
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if err := r.g.tell(ctx, p, colour, l); err != nil {
				return
			}
		}
	}
}

func shouting(text string) bool {
	letters, big := 0, 0
	for _, c := range text {
		if l := strings.ToLower(string(c)); l != strings.ToUpper(string(c)) {
			letters++
			if string(c) != l {
				big++
			}
		}
	}
	return letters >= 10 && big*10 >= letters*8
}

var linkForm = regexp.MustCompile(`(?i)https?://|www\.|\b[a-z0-9-]{2,}\.(com|net|org|cz|sk|eu|gg|io|ru|pl|de|info|xyz|me|tv|top|online)\b|\b\d{1,3}(\.\d{1,3}){3}\b`)

// judge returns the rule that a line of the chat breaks, empty for none.
func (r *ruleBook) judge(name, text string, now time.Time) string {
	g, p := r.set, r.of(name)
	p.lines = append(p.lines, said{now, playerKey(text)})
	p.lines = slices.DeleteFunc(p.lines, func(s said) bool { return now.Sub(s.at) > time.Hour })
	count := func(rule string, same bool) bool {
		n := int64(0)
		for _, s := range p.lines {
			if now.Sub(s.at) <= time.Duration(g.opt(rule, "seconds"))*time.Second && (!same || s.text == playerKey(text)) {
				n++
			}
		}
		return g.on(rule) && n > g.num(rule)
	}
	switch {
	case g.on("bad_words") && rude(text, g.Rules["bad_words"].Words):
		return "bad_words"
	case g.on("links") && linkForm.MatchString(text) && !slices.ContainsFunc(strings.Split(g.Rules["links"].Words, "\n"), func(w string) bool {
		return w != "" && strings.Contains(strings.ToLower(text), strings.ToLower(w))
	}):
		return "links"
	case count("flood", false):
		return "flood"
	case count("repeat", true):
		return "repeat"
	case g.on("caps") && shouting(text):
		return "caps"
	}
	return ""
}

func (g *gameRules) offenceText(rule string) string {
	switch rule {
	case "bad_words":
		return g.say("Please watch your language.", "Mluv prosím slušně.")
	case "links":
		return g.say("Please do not write links or addresses.", "Nepiš prosím odkazy ani adresy.")
	case "flood":
		return g.say("Please do not write so fast.", "Nepiš prosím tak rychle.")
	case "repeat":
		return g.say("Please do not repeat yourself.", "Neopakuj se prosím.")
	}
	return g.say("Please do not shout.", "Nekřič prosím.")
}

// chat watches what players write and carries out their commands.
func (r *ruleBook) chat(p *Player, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	now := time.Now()
	r.mu.Lock()
	r.of(p.Name).moved = now
	r.mu.Unlock()
	if strings.HasPrefix(text, "!") && r.command(ctx, p, text) {
		return
	}
	r.g.auto.chat(p, text)
	if role := r.g.srv.rights(p); role != "" && role != "watched" {
		return
	}
	r.mu.Lock()
	g := r.set
	rule := r.judge(p.Name, text, now)
	if rule == "" {
		r.mu.Unlock()
		return
	}
	allowed := g.allowed(rule)
	q := r.of(p.Name)
	if q.warnings[rule] == nil {
		q.warnings[rule] = &warned{}
	}
	w := q.warnings[rule]
	over := w.add(now, allowed, g.Rules[rule].Forget)
	n := w.count
	if over {
		delete(q.warnings, rule)
	}
	if over || allowed > 0 {
		r.saveWarnings()
	}
	r.mu.Unlock()
	why := g.offenceText(rule)
	if over {
		r.punish(ctx, p, rule, why, text, "kicked")
		return
	}
	r.audit("rule_warned", "%s: %s (%s)", p.Name, rule, text)
	r.g.activity("warned", p.Name, fmt.Sprintf("%s %d/%d", rule, n, allowed))
	r.done(r.g.tell(ctx, p, "#ff5555", why+" "+g.say(fmt.Sprintf("Warning %d of %d.", n, allowed), fmt.Sprintf("Upozornění %d z %d.", n, allowed))))
}

// punish disconnects a player and bans the address when it happens too often.
func (r *ruleBook) punish(ctx context.Context, p *Player, rule, why, detail, reason string) {
	g, now := r.current(), time.Now().UTC()
	if b := g.Rules[banRule]; b.On && slices.Contains(b.Counts, rule) && p.IP != "" {
		option := "strikes:" + r.g.id
		strikes := map[string][]time.Time{}
		r.mu.Lock()
		r.g.srv.db.jsonOption(option, &strikes)
		for k, l := range strikes {
			if l = slices.DeleteFunc(l, func(t time.Time) bool { return now.Sub(t) > time.Duration(b.Within)*24*time.Hour }); len(l) == 0 {
				delete(strikes, k)
			} else {
				strikes[k] = l
			}
		}
		strikes[p.IP] = append(strikes[p.IP], now)
		ban := int64(len(strikes[p.IP])) >= b.Number
		if ban {
			delete(strikes, p.IP)
		}
		r.done(r.g.srv.db.setJSONOption(option, strikes))
		r.mu.Unlock()
		if ban {
			r.audit("rule_ban", "%s: %s (%s)", p.Name, rule, detail)
			r.g.mark(p.Name, "banned")
			x := &Ban{Server: r.g.id, Kind: "ip", Value: p.IP, Name: p.Name, Reason: why, By: "rules"}
			if b.Length > 0 {
				until := now.Add(time.Duration(b.Length) * 24 * time.Hour)
				x.Until = &until
			}
			r.done(r.g.srv.ban(ctx, x))
			return
		}
	}
	r.audit("rule_kick", "%s: %s (%s)", p.Name, rule, detail)
	r.g.mark(p.Name, reason)
	r.done(r.g.kick(ctx, p, why))
}

// watchIdle disconnects players who do nothing.
func (r *ruleBook) watchIdle(ctx context.Context, now time.Time) {
	st, g := r.g.now(), r.current()
	if st == nil {
		return
	}
	out := []Player{}
	r.mu.Lock()
	for _, p := range st.Players {
		q := r.of(p.Name)
		if q.moved.IsZero() || math.Abs(q.x-p.X)+math.Abs(q.y-p.Y) > 1 {
			q.x, q.y, q.moved = p.X, p.Y, now
			continue
		}
		role := r.g.srv.rights(&p)
		if g.on("idle") && (role == "" || role == "watched") && now.Sub(q.moved) >= time.Duration(g.num("idle"))*time.Minute && (g.opt("idle", "when") == 1 || len(st.Players) >= st.Max) {
			q.moved = now
			out = append(out, p)
		}
	}
	r.mu.Unlock()
	for i, p := range out {
		if i > 0 && g.opt("idle", "when") == 0 {
			break // one place is enough
		}
		r.audit("rule_kick", "%s: idle", p.Name)
		r.g.mark(p.Name, "idle")
		r.done(r.g.kick(ctx, &p, g.say("You did not move for a long time.", "Dlouho ses nepohnul.")))
	}
}

func (r *ruleBook) audit(action, format string, v ...any) {
	if err := r.g.srv.db.addAudit("rules", action, r.g.info().Name+": "+fmt.Sprintf(format, v...)); err != nil {
		log.Printf("audit: %v", err)
	}
}

/* ---- commands in the chat ---- */

func gameClock(st *State) string {
	m := int(st.Time)*60/1000 + 6*60 // the day begins at six
	return fmt.Sprintf("%02d:%02d", m/60%24, m%60)
}

// Czech names of commands.
var commandNames = map[string]string{"!pomoc": "!help", "!pravidla": "!rules", "!hraci": "!players", "!online": "!players", "!cas": "!time", "!verze": "!version", "!soutez": "!contest", "!zprava": "!message", "!ano": "!yes", "!ne": "!no"}

// command carries out a command and tells whether it was one.
func (r *ruleBook) command(ctx context.Context, p *Player, text string) bool {
	g, st := r.current(), r.g.now()
	if st == nil {
		return false
	}
	word, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	word, rest = strings.ToLower(word), strings.TrimSpace(rest)
	if w := commandNames[plainLetters(word)]; w != "" {
		word = w
	}
	answer := func(t string) { r.done(r.g.tell(ctx, p, g.Colour, t)) }
	if r.staff(ctx, p, word, rest, answer) {
		return true
	}
	if !g.Commands {
		return false
	}
	switch word {
	case "!help":
		list := []string{"!rules", "!message", "!players", "!time", "!version"}
		for _, x := range [][2]string{{"vote_kick", "!votekick NAME"}, {"vote_time", "!voteday, !votenight"}, {"vote_rain", "!voterain, !votesun"}, {contestRule, "!contest"}} {
			if g.on(x[0]) {
				list = append(list, x[1])
			}
		}
		text := strings.Join(list, ", ")
		if g.say("en", "cs") == "cs" {
			text = strings.NewReplacer("!rules", "!pravidla", "!message", "!zprava", "!players", "!hraci", "!time", "!cas", "!version", "!verze", "!contest", "!soutez", "NAME", "JMÉNO").Replace(text)
		}
		answer(g.say("Commands: ", "Příkazy: ") + text)
		switch r.g.srv.rights(p) {
		case "serveradmin":
			answer(g.say("For you: ", "Pro tebe: ") + strings.Join(append(slices.Clone(moderatorCommands), adminCommands...), ", "))
		case "moderator":
			answer(g.say("For you: ", "Pro tebe: ") + strings.Join(moderatorCommands, ", "))
		}
	case "!rules":
		if t := g.text(); t != "" {
			if r.g.show(*p, "window", g.Colour, t, 0) != nil {
				r.lines(ctx, p, t)
			}
		} else {
			answer(g.say("There are no rules here.", "Žádná pravidla tu nejsou."))
		}
	case "!message":
		if !r.g.again(*p) {
			answer(g.say("There is no longer message for you.", "Žádná delší zpráva pro tebe není."))
		}
	case "!players":
		names := []string{}
		for _, x := range st.Players {
			names = append(names, x.Name)
		}
		answer(fmt.Sprintf("%d / %d: %s", len(names), st.Max, strings.Join(names, ", ")))
	case "!time":
		answer(g.say("In the game ", "Ve hře ") + gameClock(st) + g.say(", at the server ", ", na serveru ") + time.Now().Format("15:04 MST"))
	case "!version":
		n := r.g.info()
		if n.Pack != nil {
			answer(strings.TrimSpace(n.Pack.Name + " " + n.Pack.Version))
		}
		answer("Minecraft " + n.label() + ", MCAdmin " + version)
	case "!contest":
		if g.on(contestRule) {
			r.contestNow(ctx, p)
		}
	case "!votekick":
		if !g.on("vote_kick") {
			return true
		}
		who := findPlayer(st, rest)
		if who == nil {
			answer(g.say("There is no such player. Write !votekick NAME", "Takový hráč tu není. Napiš !votekick JMÉNO"))
			return true
		}
		if role := r.g.srv.rights(who); role == "moderator" || role == "serveradmin" {
			answer(g.say("This player cannot be voted out.", "Tohoto hráče vyhodit nejde."))
			return true
		}
		r.startVote(ctx, p, &vote{kind: "kick", rule: "vote_kick", name: who.Name}, "disconnect "+who.Name, "odpojit hráče "+who.Name)
	case "!voteday":
		r.startVote(ctx, p, &vote{kind: "day", rule: "vote_time"}, "skip to the day", "přeskočit na den")
	case "!votenight":
		r.startVote(ctx, p, &vote{kind: "night", rule: "vote_time"}, "skip to the night", "přeskočit na noc")
	case "!voterain":
		r.startVote(ctx, p, &vote{kind: "rain", rule: "vote_rain"}, "have rain", "déšť")
	case "!votesun":
		r.startVote(ctx, p, &vote{kind: "sun", rule: "vote_rain"}, "end the rain", "konec deště")
	case "!yes", "!no":
		r.castVote(ctx, p, word == "!yes")
	default:
		return false
	}
	return true
}

// findPlayer accepts a name or an unambiguous beginning of one.
func findPlayer(st *State, name string) *Player {
	var found *Player
	k := playerKey(name)
	if k == "" {
		return nil
	}
	for i := range st.Players {
		q := playerKey(st.Players[i].Name)
		if q == k {
			return &st.Players[i]
		}
		if strings.HasPrefix(q, k) {
			if found != nil {
				return nil
			}
			found = &st.Players[i]
		}
	}
	return found
}

/* ---- votes ---- */

func (r *ruleBook) startVote(ctx context.Context, p *Player, v *vote, en, cs string) {
	now, g, st := time.Now(), r.current(), r.g.now()
	if !g.on(v.rule) || st == nil {
		return
	}
	refuse := ""
	r.mu.Lock()
	k := v.rule + " " + p.IP
	switch wait := time.Duration(g.opt(v.rule, "wait")) * time.Minute; {
	case r.vote != nil:
		refuse = g.say("Another vote is running.", "Už se hlasuje o něčem jiném.")
	case now.Sub(r.last[k]) < wait:
		refuse = g.say("Please wait a while before the next vote.", "S dalším hlasováním prosím chvíli počkej.")
	case int64(voices(st, v)) < g.opt(v.rule, "voters"):
		refuse = g.say("There are not enough players for this vote.", "Na tohle hlasování je tu málo hráčů.")
	default:
		v.by, v.until, v.yes, v.no = p.Name, now.Add(time.Duration(g.opt(v.rule, "time"))*time.Second), map[string]bool{p.IP: true}, map[string]bool{}
		r.vote, r.last[k] = v, now
	}
	r.mu.Unlock()
	if refuse != "" {
		r.done(r.g.tell(ctx, p, g.Colour, refuse))
		return
	}
	n := g.opt(v.rule, "time")
	if g.Lang != "cs" {
		r.done(r.g.say(ctx, g.Colour, fmt.Sprintf("%s wants to %s. Write !yes or !no within %d seconds.", p.Name, en, n)))
	}
	if g.Lang != "en" {
		r.done(r.g.say(ctx, g.Colour, fmt.Sprintf("%s navrhuje: %s. Do %d s napiš !ano nebo !ne.", p.Name, cs, n)))
	}
	r.decide(ctx, now)
}

func (r *ruleBook) castVote(ctx context.Context, p *Player, yes bool) {
	r.mu.Lock()
	if v := r.vote; v != nil && !strings.EqualFold(v.name, p.Name) {
		delete(v.yes, p.IP)
		delete(v.no, p.IP)
		if yes {
			v.yes[p.IP] = true
		} else {
			v.no[p.IP] = true
		}
	}
	r.mu.Unlock()
	r.decide(ctx, time.Now())
}

// voices counts the addresses that may vote. The one it is about has no voice.
func voices(st *State, v *vote) int {
	all := map[string]bool{}
	for _, p := range st.Players {
		if !strings.EqualFold(p.Name, v.name) {
			all[p.IP] = true
		}
	}
	return len(all)
}

// result decides a vote: 1 passed, -1 failed, 0 goes on.
func (v *vote) result(st *State, percent, least int64, now time.Time) int {
	here, yes, no := voices(st, v), 0, 0
	seen := map[string]bool{}
	for _, p := range st.Players {
		if seen[p.IP] || strings.EqualFold(p.Name, v.name) {
			continue
		}
		seen[p.IP] = true
		if v.yes[p.IP] {
			yes++
		} else if v.no[p.IP] {
			no++
		}
	}
	need := max(int(least), int(math.Ceil(float64(here)*float64(percent)/100)))
	switch {
	case yes >= need:
		return 1
	case here-no < need || now.After(v.until):
		return -1
	}
	return 0
}

func (r *ruleBook) decide(ctx context.Context, now time.Time) {
	st, g := r.g.now(), r.current()
	r.mu.Lock()
	v, res := r.vote, 0
	if v != nil {
		if st == nil {
			res = -1
		} else {
			res = v.result(st, g.num(v.rule), g.opt(v.rule, "voters"), now)
		}
		if res != 0 {
			r.vote = nil
		}
	}
	r.mu.Unlock()
	if res == 0 || st == nil {
		return
	}
	if res < 0 {
		r.done(r.g.say(ctx, g.Colour, g.say("The vote did not pass.", "Hlasování neprošlo.")))
		return
	}
	r.done(r.g.say(ctx, g.Colour, g.say("The vote passed.", "Hlasování prošlo.")))
	r.audit("vote", "%s %s (%s)", v.kind, v.name, v.by)
	switch v.kind {
	case "day", "night":
		_, err := r.g.ask(ctx, "time", v.kind == "day", map[bool]int{true: 1000, false: 0}[v.kind == "day"])
		r.done(err)
	case "rain", "sun":
		_, err := r.g.ask(ctx, "event", "rain", v.kind == "rain")
		r.done(err)
	case "kick":
		ip := ""
		if p := findPlayer(st, v.name); p != nil {
			ip = p.IP
		}
		until := now.UTC().Add(time.Duration(g.opt(v.rule, "away")) * time.Minute)
		r.g.mark(v.name, "vote")
		b := &Ban{Server: r.g.id, Kind: "ip", Value: ip, Name: v.name, Reason: g.say("a vote of the players", "hlasování hráčů"), By: "vote", Until: &until}
		if ip == "" || slices.ContainsFunc(st.Players, func(p Player) bool { return p.IP == ip && !strings.EqualFold(p.Name, v.name) }) {
			b.Kind, b.Value = "name", v.name // gone already, or somebody else plays from the same address
		}
		r.done(r.g.srv.ban(ctx, b))
	}
}

/* ---- planned work ---- */

// notices are the minutes before a planned work at which players are told.
func notices(first int64) []int {
	return append([]int{int(first)}, slices.DeleteFunc([]int{60, 30, 10, 5, 1}, func(m int) bool { return int64(m) >= first })...)
}

// planned announces and carries out restarts and new worlds.
func (r *ruleBook) planned(ctx context.Context, now time.Time) {
	g := r.current()
	r.decide(ctx, now)
	r.watchIdle(ctx, now)
	r.contest(ctx, now)
	for _, w := range []struct{ key, option, en, cs string }{{restartRule, "restart", "The server restarts", "Server se restartuje"}, {worldRule, "reset", "A new world begins", "Nový svět začne"}} {
		rule := g.Rules[w.key]
		p := rule.plan()
		if !p.on {
			continue
		}
		next := p.next(now)
		anew, patient, limit := w.key == worldRule || rule.Options["with"] == 1, rule.Options["wait"] == 1, 10*time.Minute
		if patient { // the time is only the earliest one, so nothing is said ahead
			limit = 12 * time.Hour
		}
		if w.key == restartRule && anew {
			w.en, w.cs = "The server restarts with a new world", "Server se restartuje s novým světem"
		}
		if r.g.isReady() && !patient {
			left := int(math.Ceil(next.Sub(now).Minutes()))
			more := "."
			if anew {
				if l := g.Worlds[r.g.nextWorld(g)].label(); l != "" {
					more = ": " + l
				}
			}
			for _, m := range notices(rule.Options["notice"]) {
				k := w.key + strconv.Itoa(m) + next.String()
				if left == m && !r.told[k] {
					r.told[k] = true
					r.done(r.g.say(ctx, g.Colour, g.say(w.en+" in "+amount(int64(m), "minutes", "en")+more, w.cs+" za "+amount(int64(m), "minutes", "cs")+more)))
				}
			}
		}
		name := "planned:" + w.option + ":" + r.g.id
		at := p.last(now)
		if !at.After(p.since) || now.Sub(at) > limit {
			continue
		}
		var last time.Time
		r.g.srv.db.jsonOption(name, &last)
		if !last.Before(at) {
			continue
		}
		if r.g.srv.updates.status(version).running() || r.g.srv.backups.status().Running {
			continue // it is tried again in the next minutes
		}
		if st := r.g.now(); patient && st != nil && len(st.Players) > 0 {
			continue
		}
		if err := r.g.srv.db.setJSONOption(name, at); err != nil {
			log.Printf("%s: %v", r.g.id, err)
			continue
		}
		r.audit("planned_"+w.option, "%s", at.Format("15:04"))
		var err error
		if anew {
			if rule.Options["old"] == 1 {
				err = r.g.saveNamed(ctx, at)
			}
			if err != nil {
				r.audit("planned_failed", "%s: %v", w.key, err)
				continue
			}
			err = r.g.beginWorld(ctx, g, r.g.nextWorld(g), "plan")
		} else if r.g.online() {
			var free func()
			if free, err = r.g.hold("restart"); err == nil {
				if err = r.g.stop(ctx); err == nil {
					err = r.g.start(ctx)
				}
				free()
			}
		}
		if err != nil {
			r.audit("planned_failed", "%s: %v", w.key, err)
		}
		r.told = map[string]bool{}
	}
}

/* ---- the web interface ---- */

type ruleView struct {
	ruleDef
	ruleState
	Useful   bool              `json:"useful"`
	Standard map[string]string `json:"standard"`
	Sentence map[string]string `json:"sentence"`
}

func (s *server) getRules(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	set, now := g.rules.current(), time.Now()
	list := []ruleView{}
	next := map[string]time.Time{}
	for _, d := range ruleDefs {
		x := set.Rules[d.Key]
		show := x
		if d.Bans && len(set.counted()) > 0 {
			show.Counts = set.counted()
		}
		plain := show
		plain.Text = ""
		v := ruleView{d, x, set.useful(d.Key), map[string]string{}, map[string]string{}}
		for _, l := range []string{"en", "cs"} {
			v.Standard[l], v.Sentence[l] = d.sentence(plain, l), d.sentence(show, l)
		}
		list = append(list, v)
		if d.group("events") && x.On {
			p := x.plan()
			next[d.Key] = p.next(now)
		}
	}
	rows, err := auditRows(s.db.db.Query(`SELECT id,time,admin,action,detail FROM audit WHERE admin='rules' AND LEFT(detail,CHAR_LENGTH(?))=? ORDER BY id DESC LIMIT 30`, g.info().Name+": ", g.info().Name+": "))
	if err != nil {
		oops(w, err)
		return
	}
	for i := range rows {
		rows[i].Detail = strings.TrimPrefix(rows[i].Detail, g.info().Name+": ")
	}
	zone, _ := now.Zone()
	reply(w, map[string]any{"rules": list, "own": set.Own, "lang": set.Lang, "colour": set.Colour, "commands": set.Commands, "worlds": set.Worlds, "order": set.Order, "nextWorld": g.nextWorld(set), "types": worldTypes, "text": set.text(), "uses": g.auto.uses(),
		"next": next, "log": rows, "contest": g.rules.contestView(now), "now": now.Format("15:04"), "zone": zone})
}

func (s *server) postRules(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, Key, Lang, Colour, Event string
		Rule                             ruleState
		Own                              []ownRule
		Worlds                           []newWorld
		Number                           int
		On                               bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	b := &g.rules
	if in.Action == "begin" { // one of the planned worlds, now
		set := b.current()
		if in.Number < 0 || in.Number >= len(set.Worlds) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		s.log(a, "world_new", "%s: %s", g.info().Name, set.Worlds[in.Number].label())
		if err := g.beginWorld(context.WithoutCancel(r.Context()), set, in.Number, a.Name); err != nil {
			gameFail(w, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
		return
	}
	b.mu.Lock()
	set := b.set.clone()
	turn := -1
	err := func() error {
		switch in.Action {
		case "rule":
			d := ruleDefOf(in.Key)
			if d == nil {
				return codeError("bad_value")
			}
			n, err := d.checked(in.Rule)
			if err != nil {
				return err
			}
			if old := set.Rules[d.Key]; d.group("events") {
				if n.Since = old.Since; !n.samePlan(old) {
					n.Since = time.Now()
				}
			}
			set.Rules[d.Key] = n
		case "own":
			if len(in.Own) > maxOwnRules {
				return codeError("bad_value")
			}
			for i := range in.Own {
				if in.Own[i].Text = cleanText(in.Own[i].Text); in.Own[i].Text == "" || utf8.RuneCountInString(in.Own[i].Text) > maxRuleText {
					return codeError("bad_text")
				}
			}
			if set.Own = in.Own; set.Own == nil {
				set.Own = []ownRule{}
			}
		case "lang":
			if !slices.Contains([]string{"en", "cs", "both"}, in.Lang) {
				return codeError("bad_value")
			}
			set.Lang = in.Lang
		case "colour":
			if !colourForm.MatchString(in.Colour) {
				return codeError("bad_value")
			}
			set.Colour = in.Colour
		case "commands":
			set.Commands = in.On
		case "worlds":
			if len(in.Worlds) < 1 || len(in.Worlds) > maxWorlds {
				return codeError("bad_value")
			}
			for _, x := range in.Worlds {
				if err := x.valid(); err != nil {
					return err
				}
			}
			old := set.Worlds[g.nextWorld(set)]
			set.Worlds = in.Worlds
			turn = max(0, slices.IndexFunc(in.Worlds, func(x newWorld) bool { return reflect.DeepEqual(x, old) }))
		case "order":
			if in.Key != "turn" && in.Key != "random" {
				return codeError("bad_value")
			}
			set.Order = in.Key
		case "turn":
			if in.Number < 0 || in.Number >= len(set.Worlds) {
				return codeError("bad_value")
			}
			return s.db.setJSONOption("turn:"+g.id, in.Number)
		case "use":
			return nil
		default:
			return codeError("bad_request")
		}
		if err := s.db.setJSONOption("rules:"+g.id, set); err != nil {
			return err
		}
		b.set = set
		if turn >= 0 {
			return s.db.setJSONOption("turn:"+g.id, turn)
		}
		return nil
	}()
	b.mu.Unlock()
	if err == nil && in.Action == "use" {
		err = g.auto.use(in.Event, in.On, set.Lang)
	}
	if err != nil {
		gameFail(w, err)
		return
	}
	s.log(a, "rules", "%s: %s", g.info().Name, strings.TrimSpace(in.Action+" "+in.Key))
	if in.Action == "rule" && in.Rule.On && slices.Contains([]string{"invited", "real_name", "decent_names", teamNames}, in.Key) {
		if st := g.now(); st != nil {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				for i := range st.Players {
					b.enter(ctx, &st.Players[i])
				}
			}()
		}
	}
	reply(w, map[string]bool{"ok": true})
}
