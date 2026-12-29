package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Rules of one server. Some are only words, others are watched and carried out by the server, see
// rules.go. All that are switched on make up the text {rules} for messages to players.

const (
	maxOwnRules = 40
	maxRuleText = 200
	banRule     = "auto_ban"
	contestRule = "contest"
	restartRule = "restart"
	worldRule   = "new_world"
)

// ruleDef is a rule the server knows. The sentences are what players read, {n} is the number.
type ruleDef struct {
	Key     string   `json:"key"`
	Group   string   `json:"group"`
	Number  []int64  `json:"limits,omitempty"` // default, minimum, maximum
	Unit    string   `json:"unit,omitempty"`
	Words   string   `json:"takes,omitempty"`  // what the list holds: words, names or items
	Danger  bool     `json:"danger,omitempty"` // it replaces the world
	Warns   bool     `json:"warns,omitempty"`  // warnings come first
	Bans    bool     `json:"bans,omitempty"`   // it bans players
	Quiet   bool     `json:"quiet,omitempty"`  // players are not told about it in the rules
	Options []option `json:"optionDefs,omitempty"`
	start   string   // the list the administrator starts with
	say     func(r ruleState, lang string) string
	english string
	czech   string
}

// option is one more number of a rule.
type option struct {
	Key     string   `json:"key"`
	Kind    string   `json:"kind"` // number, choice, clock (minutes of the day) or weekday (0 is Sunday)
	Unit    string   `json:"unit,omitempty"`
	Limits  [3]int64 `json:"limits"` // default, minimum, maximum
	Choices []string `json:"choices,omitempty"`
}

func numberOption(key, unit string, standard, least, most int64) option {
	return option{Key: key, Kind: "number", Unit: unit, Limits: [3]int64{standard, least, most}}
}

func choice(key string, list ...string) option {
	return option{Key: key, Kind: "choice", Limits: [3]int64{0, 0, int64(len(list) - 1)}, Choices: list}
}

func planOptions(clock int64, more ...option) []option {
	return append([]option{choice("every", "day", "week", "month"), {Key: "day", Kind: "weekday", Limits: [3]int64{1, 0, 6}}, {Key: "clock", Kind: "clock", Limits: [3]int64{clock, 0, 24*60 - 1}}}, more...)
}

var ruleDefs = []ruleDef{
	{Key: "fair", Group: "words", english: "Be polite and play fair.", czech: "Chovej se slušně a hraj férově."},
	{Key: "no_grief", Group: "words", english: "Do not break or change the buildings of others.", czech: "Neboř a nepředělávej stavby ostatních."},
	{Key: "chests", Group: "words", english: "Take from the chests of others only what they allow.", czech: "Z cizích truhel ber jen to, co ti jejich majitel dovolí."},
	{Key: "loot", Group: "words", english: "Share the loot of bosses and structures with everybody who was there.", czech: "O kořist z bossů a staveb se rozděl se všemi, kdo u toho byli."},
	{Key: "ask_boss", Group: "words", english: "Ask the others before you call a boss or start an event.", czech: "Než zavoláš bosse nebo spustíš událost, zeptej se ostatních."},
	{Key: "ask_hard", Group: "words", english: "Do not kill the Ender Dragon until everybody can come along.", czech: "Nezabíjej ender draka, dokud s tebou nemůžou jít všichni."},
	{Key: "no_spread", Group: "words", english: "Switch off machines that slow the server down, and do not force chunks to stay loaded without need.", czech: "Vypínej stroje, které zpomalují server, a nedrž zbytečně načtené chunky."},
	{Key: "no_liquid", Group: "words", english: "Do not flood the world with water or lava.", czech: "Nezaplavuj svět vodou ani lávou."},
	{Key: "no_traps", Group: "words", english: "No traps, TNT or lava where others walk.", czech: "Žádné pasti, TNT ani láva tam, kde chodí ostatní."},
	{Key: "spawn_free", Group: "words", english: "Leave the place where everybody appears free and open.", czech: "Místo, kde se všichni objevují, nech volné a průchozí."},
	{Key: "tidy", Group: "words", english: "Plant new trees and fill the holes you leave on the surface.", czech: "Sázej nové stromy a na povrchu po sobě zasyp díry."},
	{Key: "no_pvp", Group: "words", english: "Fight other players only when they agree.", czech: "S ostatními hráči bojuj, jen když souhlasí."},
	{Key: "no_cheats", Group: "words", english: "No cheated items, x-ray or other unfair changes of the game.", czech: "Žádné nacheatované předměty, x-ray ani jiné nečestné úpravy hry."},
	{Key: "newcomers", Group: "words", english: "Help new players to get started.", czech: "Pomáhej nováčkům do začátku."},

	{Key: "invited", Group: "players", Words: "names", english: "This server is for invited players only.", czech: "Tento server je jen pro pozvané hráče."},
	{Key: "real_name", Group: "players", Words: "words", start: "player, steve, alex, name, noname, guest, test, tester, asdf*, qwer*, aaa, xxx, abc, hrac, jmeno, pokus",
		english: "Choose a name of your own. The server disconnects who is called just Player or uses only digits and signs.", czech: "Zvol si vlastní jméno. Kdo se jmenuje jen Player nebo má jen číslice a znaky, toho server odpojí."},
	{Key: "decent_names", Group: "players", Words: "words", start: commonRudeWords, english: "No rude words in names. The server disconnects such players.", czech: "Ve jménu žádná sprostá slova. Takové hráče server odpojí."},
	{Key: teamNames, Group: "players", Words: "words", start: commonTeamWords, english: "Do not pretend to be an administrator of the server. The server disconnects such names.", czech: "Nevydávej se za správce serveru. Taková jména server odpojí."},
	{Key: "name_changes", Group: "players", Number: []int64{4, 1, 50}, Unit: "count", Options: []option{numberOption("hours", "hours", 24, 1, 720)},
		english: "Do not come under a new name all the time. More than {n} names in {hours} mean a disconnection.", czech: "Nechoď pořád pod novým jménem. Víc než {n} jmen za {hours} znamená odpojení."},
	{Key: "per_address", Group: "players", Number: []int64{2, 1, 50}, Unit: "count", english: "Players from one address at the same time: {n} at most.", czech: "Hráčů z jedné adresy najednou: nejvýš {n}."},
	{Key: "reserved", Group: "players", Number: []int64{1, 1, 50}, Unit: "count", Options: []option{numberOption("hours", "hours", 10, 1, 1000)},
		english: "Places kept for regular players: {n}. Regular is who has played here for {hours}.", czech: "Míst vyhrazených pro stálé hráče: {n}. Stálý hráč je ten, kdo tu odehrál {hours}."},
	{Key: "idle", Group: "players", Number: []int64{30, 2, 1440}, Unit: "minutes", Options: []option{choice("when", "full", "always")}, say: idleSentence},
	{Key: "welcome_items", Group: "players", Words: "items", start: "minecraft:bread=16, minecraft:torch=32, minecraft:oak_log=16", english: "Everybody gets a few things for the start in this world.", czech: "Každý dostane v tomto světě pár věcí do začátku."},

	{Key: "bad_words", Group: "chat", Warns: true, Number: []int64{2, 0, 10}, Unit: "warnings", Words: "words", start: commonRudeWords, english: "No rude words in the chat. The server disconnects who does not stop.", czech: "V chatu žádná sprostá slova. Kdo nepřestane, toho server odpojí."},
	{Key: "flood", Group: "chat", Warns: true, Number: []int64{6, 3, 50}, Unit: "messages", Options: []option{numberOption("seconds", "seconds", 10, 3, 600), numberOption("warnings", "count", 1, 0, 10)},
		english: "Do not flood the chat. The server disconnects who does not stop.", czech: "Nezahlcuj chat. Kdo nepřestane, toho server odpojí."},
	{Key: "repeat", Group: "chat", Warns: true, Number: []int64{3, 2, 50}, Unit: "messages", Options: []option{numberOption("seconds", "seconds", 60, 5, 3600), numberOption("warnings", "count", 1, 0, 10)},
		english: "Do not write the same thing again and again.", czech: "Nepiš pořád dokola to samé."},
	{Key: "caps", Group: "chat", Warns: true, Number: []int64{3, 0, 10}, Unit: "warnings", english: "Do not shout: no long messages in capital letters.", czech: "Nekřič: žádné dlouhé zprávy velkými písmeny."},
	{Key: "links", Group: "chat", Warns: true, Number: []int64{1, 0, 10}, Unit: "warnings", Words: "names", english: "No advertising: do not write links or addresses of other servers.", czech: "Žádné reklamy: nepiš odkazy ani adresy jiných serverů."},
	{Key: banRule, Group: "chat", Bans: true, Number: []int64{3, 1, 20}, Unit: "count", english: "Who gets disconnected for {for} {n}× within {within} is banned {ban}.", czech: "Koho server odpojí za {for} {n}× za {within}, dostane ban {ban}."},

	{Key: "vote_kick", Group: "votes", Number: []int64{60, 51, 100}, Unit: "percent",
		Options: []option{numberOption("voters", "count", 3, 2, 50), numberOption("time", "seconds", 60, 20, 300), numberOption("away", "minutes", 15, 1, 10080), numberOption("wait", "minutes", 10, 0, 1440)},
		english: "Players can vote somebody out: !votekick NAME, then !yes or !no. It takes {n} of the players and at least {voters} voices.", czech: "Hráči můžou někoho vyhodit hlasováním: !votekick JMÉNO, pak !ano nebo !ne. Je potřeba {n} hráčů a nejméně hlasů: {voters}."},
	{Key: "vote_time", Group: "votes", Number: []int64{60, 10, 100}, Unit: "percent", Options: []option{numberOption("voters", "count", 1, 1, 50), numberOption("time", "seconds", 45, 20, 300), numberOption("wait", "minutes", 5, 0, 120)},
		english: "Players can vote for the time: !voteday or !votenight, then !yes or !no. It takes {n} of the players.", czech: "Hráči můžou hlasovat o čase: !voteday nebo !votenight, pak !ano nebo !ne. Je potřeba {n} hráčů."},
	{Key: "vote_rain", Group: "votes", Number: []int64{60, 10, 100}, Unit: "percent", Options: []option{numberOption("voters", "count", 1, 1, 50), numberOption("time", "seconds", 45, 20, 300), numberOption("wait", "minutes", 5, 0, 120)},
		english: "Players can vote for the weather: !voterain or !votesun, then !yes or !no. It takes {n} of the players.", czech: "Hráči můžou hlasovat o počasí: !voterain nebo !votesun, pak !ano nebo !ne. Je potřeba {n} hráčů."},

	{Key: contestRule, Group: "events", Options: append([]option{choice("what", "played", "deaths", "careful")}, planOptions(20*60, numberOption("players", "count", 2, 1, 50))...), say: contestSentence},
	{Key: restartRule, Group: "events", Options: planOptions(5*60, numberOption("notice", "minutes", 30, 1, 120), choice("wait", "at_once", "when_empty"), choice("with", "same_world", "next_world")), say: restartSentence},
	{Key: worldRule, Group: "events", Danger: true, Options: planOptions(5*60, numberOption("notice", "minutes", 30, 1, 120), choice("wait", "at_once", "when_empty"), choice("old", "old_copy", "old_save")), say: worldSentence},
}

// commonRudeWords is what the administrator starts with. Accents do not matter. Endings are left open
// only where no decent word begins the same way, such as the German Kurve or the name Kundera.
const commonRudeWords = "kurva, kurvo, kurvy, kurvu, zkurv*, vykurv*, pica, pico, pici, picus*, curak*, kokot*, zmrd*, mrdk*, mrdat, " +
	"debil*, idiot*, kreten*, hajzl*, buzerant*, buzna, buzny, kunda, kundo, kundy, jebat*, zjeb*, vyjeb*, srack*, chcipni*, negr, negri, cigos*, " +
	"fuck*, motherfuck*, fck, shit*, bullshit*, bitch*, cunt*, asshole*, bastard*, dickhead*, whore*, slut*, faggot*, nigger*, nigga*, retard, retards, retarded, wanker*, twat*, stfu, kys, " +
	"kurw*, chuj*, pierdol*, spierdal*, jebac*, arschloch*, hurensohn*, scheiss*, fotze*"

func ruleDefOf(key string) *ruleDef {
	for i := range ruleDefs {
		if ruleDefs[i].Key == key {
			return &ruleDefs[i]
		}
	}
	return nil
}

type ruleState struct {
	On      bool             `json:"on"`
	Number  int64            `json:"number"`
	Words   string           `json:"words"`
	Text    string           `json:"text"` // instead of the standard sentence
	Options map[string]int64 `json:"options,omitempty"`
	Forget  int64            `json:"forget,omitempty"` // minutes after which warnings no longer count, -1 for never
	Within  int64            `json:"within,omitempty"` // days in which disconnections count together
	Length  int64            `json:"length,omitempty"` // days of a ban, -1 for good
	Counts  []string         `json:"counts,omitempty"` // rules whose disconnections lead to a ban
	Since   time.Time        `json:"since"`            // when the plan was made, so that it does not start with a missed one
}

type ownRule struct {
	On   bool   `json:"on"`
	Text string `json:"text"`
}

type gameRules struct {
	Format   int                  `json:"format"`
	Lang     string               `json:"lang"` // en, cs or both
	Colour   string               `json:"colour"`
	Commands bool                 `json:"commands"` // !help and the others
	Rules    map[string]ruleState `json:"rules"`
	Own      []ownRule            `json:"own"`
	Worlds   []newWorld           `json:"worlds"` // the worlds made by the rule new_world, one after another
	Order    string               `json:"order"`  // turn or random
}

func defaultRules() *gameRules {
	g := &gameRules{Format: 2, Lang: "en", Colour: "#ffcc33", Commands: true}
	g.complete()
	return g
}

// complete fills in what an older version did not know.
func (g *gameRules) complete() {
	all := map[string]ruleState{}
	for _, d := range ruleDefs {
		r, ok := g.Rules[d.Key]
		if !ok {
			r.Words = d.start
			if d.Number != nil {
				r.Number = d.Number[0]
			}
		}
		more := map[string]int64{}
		for _, o := range d.Options {
			if v, ok := r.Options[o.Key]; ok {
				more[o.Key] = min(max(v, o.Limits[1]), o.Limits[2])
			} else {
				more[o.Key] = o.Limits[0]
			}
		}
		if r.Options = more; d.Warns && r.Forget == 0 {
			r.Forget = 60
		}
		if d.Bans {
			if r.Counts == nil {
				r.Counts = []string{"bad_words", "flood"}
			}
			if r.Within == 0 {
				r.Within = 30
			}
			if r.Length == 0 {
				r.Length = 30
			}
		}
		all[d.Key] = r
	}
	if g.Rules = all; g.Own == nil {
		g.Own = []ownRule{}
	}
	if len(g.Worlds) == 0 {
		g.Worlds = []newWorld{{Type: worldTypes[0], Mode: 2}}
	}
	if g.Order != "random" {
		g.Order = "turn"
	}
}

// parseRules reads saved rules and fills in what an older version did not know.
func parseRules(b []byte) (*gameRules, error) {
	g := defaultRules()
	if len(b) == 0 {
		return g, nil
	}
	g.Worlds = nil
	if err := json.Unmarshal(b, g); err != nil {
		return nil, err
	}
	g.complete()
	return g, nil
}

func (g *gameRules) on(key string) bool           { return g.Rules[key].On }
func (g *gameRules) opt(key, option string) int64 { return g.Rules[key].Options[option] }
func (g *gameRules) num(key string) int64         { return g.Rules[key].Number }

// clone makes a copy that may be changed while others read the original.
func (g *gameRules) clone() *gameRules {
	n := *g
	n.Rules = map[string]ruleState{}
	for k, r := range g.Rules {
		n.Rules[k] = r
	}
	n.Own, n.Worlds = slices.Clone(g.Own), slices.Clone(g.Worlds)
	return &n
}

// codeError is an error the web interface translates.
type codeError string

func (e codeError) Error() string { return string(e) }

var itemEntry = regexp.MustCompile(`^([a-z0-9_.-]+:[a-z0-9_./-]+)=(\d{1,4})$`)

type gift struct {
	id string
	n  int
}

// gifts reads a list like minecraft:bread=16, minecraft:torch=32: things and how many.
func gifts(list string) (out []gift, ok bool) {
	for _, x := range strings.FieldsFunc(list, func(c rune) bool { return c == ',' || c == ' ' }) {
		m := itemEntry.FindStringSubmatch(x)
		if m == nil {
			return nil, false
		}
		n, _ := strconv.Atoi(m[2])
		if n < 1 {
			return nil, false
		}
		out = append(out, gift{m[1], n})
	}
	return out, len(out) <= 20
}

// checked cleans one rule that came from the browser.
func (d *ruleDef) checked(r ruleState) (ruleState, error) {
	out := ruleState{On: r.On, Since: r.Since, Options: map[string]int64{}}
	if d.Number != nil {
		if out.Number = r.Number; r.Number < d.Number[1] || r.Number > d.Number[2] {
			return r, codeError("rule_number")
		}
	}
	for _, o := range d.Options {
		v, ok := r.Options[o.Key]
		if !ok {
			v = o.Limits[0]
		}
		if v < o.Limits[1] || v > o.Limits[2] {
			return r, codeError("rule_number")
		}
		out.Options[o.Key] = v
	}
	if d.Bans {
		if out.Within, out.Length = r.Within, r.Length; r.Within < 1 || r.Within > 365 || r.Length < -1 || r.Length == 0 || r.Length > 3650 {
			return r, codeError("rule_number")
		}
		out.Counts = []string{}
		for _, o := range offences {
			if slices.Contains(r.Counts, o.key) {
				out.Counts = append(out.Counts, o.key)
			}
		}
		if len(out.Counts) == 0 {
			return r, codeError("rules_counts")
		}
	}
	if d.Warns {
		if out.Forget = r.Forget; r.Forget < -1 || r.Forget == 0 || r.Forget > 30*24*60 {
			return r, codeError("rule_number")
		}
	}
	if out.Text = cleanText(r.Text); utf8.RuneCountInString(out.Text) > maxRuleText {
		return r, codeError("bad_text")
	}
	switch d.Words {
	case "words":
		if out.Words = cleanText(strings.ReplaceAll(r.Words, "\n", ", ")); strings.Trim(out.Words, " ,*") == "" {
			out.Words = d.start
		}
	case "names":
		names := []string{}
		for _, n := range strings.FieldsFunc(r.Words, func(c rune) bool { return c == '\n' || c == ',' }) {
			if n = cleanText(n); n != "" {
				names = append(names, n)
			}
		}
		out.Words = strings.Join(names, "\n")
	case "items":
		list, ok := gifts(r.Words)
		if !ok {
			return r, codeError("rule_items")
		}
		parts := []string{}
		for _, x := range list {
			parts = append(parts, fmt.Sprintf("%s=%d", x.id, x.n))
		}
		out.Words = strings.Join(parts, ", ")
	}
	if len(out.Words) > 20000 {
		return r, codeError("bad_text")
	}
	return out, nil
}

/* ---- plans ---- */

// plan is when a rule of the group events happens.
func (r *ruleState) plan() plan {
	return plan{on: r.On, every: r.Options["every"], day: int(r.Options["day"]), clock: int(r.Options["clock"]), since: r.Since}
}

type plan struct {
	on    bool
	every int64 // 0 day, 1 week, 2 first day of a month
	day   int
	clock int
	since time.Time
}

func (p *plan) fits(t time.Time) bool {
	return p.every == 0 || p.every == 1 && int(t.Weekday()) == p.day || p.every == 2 && t.Day() == 1
}

// last is the latest planned moment that is not after now, next the first one after it.
func (p *plan) last(now time.Time) time.Time {
	for back := 0; ; back++ {
		if t := time.Date(now.Year(), now.Month(), now.Day()-back, p.clock/60, p.clock%60, 0, 0, now.Location()); !t.After(now) && p.fits(t) {
			return t
		}
	}
}

func (p *plan) next(now time.Time) time.Time {
	for on := 0; ; on++ {
		if t := time.Date(now.Year(), now.Month(), now.Day()+on, p.clock/60, p.clock%60, 0, 0, now.Location()); t.After(now) && p.fits(t) {
			return t
		}
	}
}

func (r *ruleState) samePlan(o ruleState) bool {
	return r.On == o.On && r.Options["every"] == o.Options["every"] && r.Options["day"] == o.Options["day"] && r.Options["clock"] == o.Options["clock"]
}

/* ---- texts for players ---- */

// czechForm picks one of three forms: 1 den, 2 dny, 5 dní.
func czechForm(n int64, one, few, many string) string {
	switch {
	case n == 1:
		return one
	case n >= 2 && n <= 4:
		return few
	}
	return many
}

func amount(n int64, unit, lang string) string {
	if unit == "percent" {
		return fmt.Sprintf("%d %%", n)
	}
	t := strconv.FormatInt(n, 10)
	forms := map[string][3]string{"days": {"den", "dny", "dní"}, "hours": {"hodinu", "hodiny", "hodin"}, "minutes": {"minutu", "minuty", "minut"}, "seconds": {"sekundu", "sekundy", "sekund"}}
	f, ok := forms[unit]
	if !ok {
		return t
	}
	if lang == "en" {
		if n == 1 {
			unit = strings.TrimSuffix(unit, "s")
		}
		return t + " " + unit
	}
	return t + " " + czechForm(n, f[0], f[1], f[2])
}

func banLength(days int64, lang string) string {
	switch {
	case days < 0 && lang == "cs":
		return "navždy"
	case days < 0:
		return "for good"
	case lang == "cs":
		return "na " + amount(days, "days", lang)
	}
	return "for " + amount(days, "days", lang)
}

// planWords says when something is planned: every Monday at 20:00.
func planWords(r ruleState, lang string) string {
	p := r.plan()
	clock := fmt.Sprintf("%02d:%02d", p.clock/60, p.clock%60)
	if lang == "cs" {
		days := []string{"každou neděli", "každé pondělí", "každé úterý", "každou středu", "každý čtvrtek", "každý pátek", "každou sobotu"}
		return []string{"každý den", days[p.day%7], "každého prvního v měsíci"}[p.every%3] + " v " + clock
	}
	return []string{"every day", "every " + time.Weekday(p.day%7).String(), "on the first day of every month"}[p.every%3] + " at " + clock
}

func restartSentence(r ruleState, lang string) string {
	if r.Options["with"] == 1 {
		if lang == "cs" {
			return "Server se restartuje " + planWords(r, lang) + " s novým světem."
		}
		return "The server restarts " + planWords(r, lang) + " with a new world."
	}
	if lang == "cs" {
		return "Server se restartuje " + planWords(r, lang) + ". Svět se uloží."
	}
	return "The server restarts " + planWords(r, lang) + ". The world is saved."
}

func worldSentence(r ruleState, lang string) string {
	if lang == "cs" {
		return "Nový svět začíná " + planWords(r, lang) + "."
	}
	return "A new world begins " + planWords(r, lang) + "."
}

var contestWords = map[string][2]string{
	"played":  {"who plays the longest", "kdo odehraje nejvíc času"},
	"deaths":  {"who dies the most", "kdo nejvíckrát zemře"},
	"careful": {"who dies the least per hour of play", "kdo na hodinu hraní nejméně umírá"},
}

func contestKind(r ruleState) string {
	return []string{"played", "deaths", "careful"}[min(max(r.Options["what"], 0), 2)]
}

func contestSentence(r ruleState, lang string) string {
	w := contestWords[contestKind(r)]
	if lang == "cs" {
		return "Soutěž: vyhrává, " + w[1] + ". Vyhodnotí se " + planWords(r, lang) + ", pořadí ukáže !contest."
	}
	return "Contest: the winner is " + w[0] + ". It ends " + planWords(r, lang) + ", see !contest."
}

func idleSentence(r ruleState, lang string) string {
	full := r.Options["when"] == 0
	switch {
	case lang == "cs" && full:
		return "Kdo se na plném serveru nehýbe déle než {n}, uvolní místo ostatním."
	case lang == "cs":
		return "Kdo se nehýbe déle než {n}, toho server odpojí."
	case full:
		return "When the server is full, who does not move for {n} makes room for others."
	}
	return "Who does not move for {n} is disconnected."
}

func (d *ruleDef) standard(r ruleState, lang string) string {
	s := d.english
	if lang == "cs" {
		s = d.czech
	}
	if d.say != nil {
		s = d.say(r, lang)
	}
	return s
}

func (d *ruleDef) sentence(r ruleState, lang string) string {
	s := r.Text
	if s == "" {
		s = d.standard(r, lang)
	}
	for _, o := range d.Options {
		if o.Kind == "number" {
			s = strings.ReplaceAll(s, "{"+o.Key+"}", amount(r.Options[o.Key], o.Unit, lang))
		}
	}
	if d.group("events") {
		s = strings.ReplaceAll(s, "{when}", planWords(r, lang))
	}
	return strings.NewReplacer("{n}", amount(r.Number, d.Unit, lang), "{within}", amount(r.Within, "days", lang), "{ban}", banLength(r.Length, lang), "{for}", offenceNames(r.Counts, lang)).Replace(s)
}

func (d *ruleDef) group(name string) bool { return d.Group == name }

// offences are the rules that disconnect players and can lead to a ban.
var offences = []struct{ key, english, czech string }{
	{"bad_words", "rude words", "sprostá slova"},
	{"flood", "flooding the chat", "zahlcování chatu"},
	{"repeat", "repeating messages", "opakování zpráv"},
	{"caps", "shouting", "křičení"},
	{"links", "advertising", "reklamy"},
	{"real_name", "a name like Player", "jméno jako Player"},
	{"decent_names", "rude names", "sprostá jména"},
	{teamNames, "names like the server team", "jména podobná správcům"},
	{"name_changes", "changing the name too often", "časté změny jména"},
}

// counted lists the offences that lead to a ban now.
func (g *gameRules) counted() []string {
	return slices.DeleteFunc(slices.Clone(g.Rules[banRule].Counts), func(k string) bool { return !g.on(k) })
}

func offenceNames(keys []string, lang string) string {
	names, or := []string{}, " or "
	if lang == "cs" {
		or = " nebo "
	}
	for _, o := range offences {
		if !slices.Contains(keys, o.key) {
			continue
		} else if lang == "cs" {
			names = append(names, o.czech)
		} else {
			names = append(names, o.english)
		}
	}
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + or + names[n-1]
	}
	return strings.Join(names, "")
}

// useful tells rules that only mean something together with another one.
func (g *gameRules) useful(key string) bool {
	switch key {
	case banRule:
		return len(g.counted()) > 0
	case "welcome_items":
		return strings.TrimSpace(g.Rules[key].Words) != ""
	}
	return true
}

func (g *gameRules) lines(lang string) []string {
	out := []string{}
	add := func(s string) {
		if s != "" {
			out = append(out, fmt.Sprintf("%d. %s", len(out)+1, s))
		}
	}
	for _, words := range []bool{true, false} {
		for i := range ruleDefs {
			d := &ruleDefs[i]
			if r := g.Rules[d.Key]; r.On && !d.Quiet && d.group("words") == words && g.useful(d.Key) {
				if d.Bans {
					r.Counts = g.counted()
				}
				add(d.sentence(r, lang))
			}
		}
		if words {
			for _, o := range g.Own {
				if o.On {
					add(o.Text)
				}
			}
		}
	}
	return out
}

// text is the value {rules}.
func (g *gameRules) text() string {
	if g.Lang != "both" {
		return strings.Join(g.lines(g.Lang), "\n")
	}
	return strings.Join(append(g.lines("cs"), g.lines("en")...), "\n")
}

// say picks the language for players.
func (g *gameRules) say(en, cs string) string {
	switch g.Lang {
	case "cs":
		return cs
	case "both":
		return cs + " / " + en
	}
	return en
}
