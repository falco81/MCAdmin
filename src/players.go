package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Players: who is here, the history of visits and of the chat, roles, notes and bans.
//
// A player is known by the name and the address. Names are protected only when the server verifies them, otherwise anybody
// can choose any name that is free at the moment. This is why roles with rights work only from
// confirmed addresses, see roles.go.

func playerKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// known is what is remembered about a player across all servers.
type known struct{ Role, Note string }

func (s *server) loadPlayers() error {
	rows, err := s.db.db.Query(`SELECT player,role,note FROM players WHERE role<>'' OR note<>''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	all := map[string]known{}
	for rows.Next() {
		var k string
		var v known
		if err := rows.Scan(&k, &v.Role, &v.Note); err != nil {
			return err
		}
		all[k] = v
	}
	places := map[string][]string{}
	s.db.jsonOption(staffOption, &places)
	s.knownMu.Lock()
	s.known, s.places = all, places
	s.knownMu.Unlock()
	return rows.Err()
}

func (s *server) roleOf(name string) string {
	s.knownMu.RLock()
	defer s.knownMu.RUnlock()
	return s.known[playerKey(name)].Role
}

type visit struct {
	id    int64
	name  string
	since time.Time
	saved time.Time
	dead  bool
}

var onlyDigits = regexp.MustCompile(`^[0-9]+$`)

// notPlayer recognizes numbers that versions before 1.0.6 took for names of players. An instance that has
// not been restarted since still sends them.
func notPlayer(p Player) bool { return p.UUID == "" && p.IP == "" && onlyDigits.MatchString(p.Name) }

// dropNumbers removes such players from the history. Nobody who has an address, wrote something or was given
// anything by an administrator is touched.
func (s *server) dropNumbers() error {
	const which = ` REGEXP '^[0-9]+$' AND NOT EXISTS (SELECT 1 FROM visits v WHERE v.player=p.player AND v.ip<>'') AND NOT EXISTS (SELECT 1 FROM chat c WHERE c.player=p.player AND c.kind NOT IN ('join','leave')) AND p.role='' AND p.note=''`
	rows, err := s.db.db.Query(`SELECT p.player FROM players p WHERE p.player` + which)
	if err != nil {
		return err
	}
	var all []string
	for rows.Next() {
		var k string
		if err = rows.Scan(&k); err != nil {
			break
		}
		all = append(all, k)
	}
	rows.Close()
	for _, k := range all {
		for _, q := range []string{`DELETE FROM chat WHERE player=?`, `DELETE FROM visits WHERE player=?`, `DELETE FROM players WHERE player=?`} {
			if err == nil {
				_, err = s.db.db.Exec(q, k)
			}
		}
	}
	if len(all) > 0 {
		log.Printf("history: removed %d players that were only numbers from answers of the game", len(all))
	}
	return err
}

// closeVisits ends the visits that were open when the web service stopped. Those of players who are
// still here go on, see seen.
func (s *server) closeVisits() error {
	_, err := s.db.db.Exec(`UPDATE visits SET ended=seen, reason='service' WHERE ended IS NULL`)
	return err
}

/* ---- what happens in the game ---- */

// seen compares two states. before is nil right after the connection.
func (g *Game) seen(before, st *State) {
	now := time.Now().UTC()
	present := map[string]bool{}
	for i := range st.Players {
		p := &st.Players[i]
		k := playerKey(p.Name)
		present[k] = true
		v := g.here[k]
		if v == nil {
			v = g.openVisit(p, now, before == nil)
			g.here[k] = v
			if before != nil {
				g.activity("join", p.Name, "")
				g.rules.joined(p)
				g.auto.joined(p, g.srv.db.visitCount(k) <= 1)
			} else {
				g.rules.joined(p)
			}
		}
		v.dead = p.Dead
		if now.Sub(v.saved) > time.Minute {
			v.saved = now
			g.srv.db.db.Exec(`UPDATE visits SET seen=? WHERE id=?`, now, v.id)
		}
		p.Since, p.Role = v.since, g.srv.roleOf(p.Name)
	}
	for k, v := range g.here {
		if !present[k] {
			g.closeVisit(k, v, now, "left")
			g.activity("leave", v.name, "")
			g.auto.fire(event{kind: "leave", name: v.name})
		}
	}
	if before != nil {
		g.auto.changes(before, st)
	}
}

func (g *Game) openVisit(p *Player, now time.Time, first bool) *visit {
	db, k := g.srv.db.db, playerKey(p.Name)
	if _, err := db.Exec(`INSERT INTO players (player,name,first,seen) VALUES (?,?,?,?) ON DUPLICATE KEY UPDATE name=VALUES(name),seen=VALUES(seen)`, k, p.Name, now, now); err != nil {
		log.Printf("history: %v", err)
	}
	v := &visit{name: p.Name, since: now, saved: now, dead: p.Dead}
	if first {
		// The web service was away for a moment, the visit goes on.
		err := db.QueryRow(`SELECT id,started FROM visits WHERE player=? AND server=? AND ip=? AND reason='service' AND ended>? ORDER BY id DESC LIMIT 1`, k, g.id, p.IP, now.Add(-10*time.Minute)).Scan(&v.id, &v.since)
		if err == nil {
			db.Exec(`UPDATE visits SET ended=NULL,reason='',seen=? WHERE id=?`, now, v.id)
			return v
		}
	}
	r, err := db.Exec(`INSERT INTO visits (server,player,name,ip,started,seen,reason) VALUES (?,?,?,?,?,?,'')`, g.id, k, p.Name, p.IP, now, now)
	if err != nil {
		log.Printf("history: %v", err)
		return v
	}
	v.id, _ = r.LastInsertId()
	return v
}

func (g *Game) closeVisit(k string, v *visit, now time.Time, reason string) {
	delete(g.here, k)
	if _, err := g.srv.db.db.Exec(`UPDATE visits SET seen=?,ended=?,reason=IF(reason='',?,reason) WHERE id=?`, now, now, reason, v.id); err != nil {
		log.Printf("history: %v", err)
	}
	g.srv.db.db.Exec(`UPDATE players SET seen=? WHERE player=?`, now, k)
	g.rules.left(k)
}

func (g *Game) everybodyLeft() {
	for k, v := range g.here {
		g.closeVisit(k, v, time.Now().UTC(), "stopped")
	}
}

func (s *store) visitCount(k string) (n int) {
	s.db.QueryRow(`SELECT COUNT(*) FROM visits WHERE player=?`, k).Scan(&n)
	return n
}

// mark writes why the current visit of a player will end.
func (g *Game) mark(name, reason string) {
	g.srv.db.db.Exec(`UPDATE visits SET reason=? WHERE server=? AND player=? AND ended IS NULL`, reason, g.id, playerKey(name))
}

/* ---- chat ---- */

var deathWords = regexp.MustCompile(`^(?:was |died|drowned|blew up|hit the ground|fell |went |walked |burned|tried to swim|suffocated|starved|froze|experienced|withered|discovered|left the confines|didn't want|got |has been )`)

// died notices messages about deaths. Somebody can die and live again between two states.
func (g *Game) died(l string) {
	st := g.now()
	if st == nil {
		return
	}
	for i := range st.Players {
		p := &st.Players[i]
		rest, ok := strings.CutPrefix(l, p.Name+" ")
		if !ok || !deathWords.MatchString(rest) || strings.Contains(rest, "advancement") {
			continue
		}
		g.activity("death", p.Name, rest)
		q := *p
		g.auto.fire(event{kind: "death", player: &q})
		return
	}
}

// consoleLine looks for the chat in the output of the game: <name> text
func (g *Game) consoleLine(l string) {
	l = strings.TrimPrefix(message(l), "[Not Secure] ")
	g.died(l)
	if !strings.HasPrefix(l, "<") {
		return
	}
	name, text := "", ""
	if st := g.now(); st != nil { // a name may contain > itself
		for i := range st.Players {
			if rest, ok := strings.CutPrefix(l, "<"+st.Players[i].Name+">"); ok && len(st.Players[i].Name) > len(name) {
				name, text = st.Players[i].Name, rest
			}
		}
	}
	if name == "" {
		n, t, ok := strings.Cut(l[1:], ">")
		if !ok || g.controlled() {
			return
		}
		name, text = n, t
	}
	if text = cleanText(text); text == "" || name == "Server" {
		return
	}
	var visit int64
	g.srv.db.db.QueryRow(`SELECT id FROM visits WHERE server=? AND player=? AND ended IS NULL ORDER BY id DESC LIMIT 1`, g.id, playerKey(name)).Scan(&visit)
	m := &ChatMessage{Server: g.id, Kind: "chat", Author: name, Text: text, visit: visit}
	if strings.HasPrefix(text, "!") {
		m.Kind = "command"
	}
	g.record(m)
	var p *Player
	if st := g.now(); st != nil {
		for i := range st.Players {
			if st.Players[i].Name == name {
				p = &st.Players[i]
			}
		}
	}
	if p != nil {
		go g.rules.chat(p, text)
	}
}

func (g *Game) record(m *ChatMessage) {
	m.Server = g.id
	if err := g.srv.db.addChat(m); err != nil {
		log.Printf("chat history: %v", err)
	}
	g.srv.hub.broadcast("chat", m)
}

// activity writes an event into the chat history.
func (g *Game) activity(kind, who, text string) {
	g.record(&ChatMessage{Kind: kind, Author: who, Text: text})
}

func (s *server) getChat(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	v, err := s.db.chat(g.id, before, 200)
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, v)
}

func (s *server) postChat(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Text, Name, Colour string
		ID                 int
		Private            bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Text = cleanText(in.Text)
	if in.Text == "" || len(in.Text) > 800 {
		fail(w, http.StatusBadRequest, "bad_text")
		return
	}
	m := &ChatMessage{Kind: "admin", Author: a.Name, Text: in.Text}
	var err error
	if in.Private {
		p := g.player(in.ID, in.Name)
		if p == nil {
			fail(w, http.StatusConflict, "no_player")
			return
		}
		m.Kind, m.Author = "private", a.Name+" → "+p.Name
		err = g.tell(r.Context(), p, in.Colour, "<"+a.Name+"> "+in.Text)
	} else {
		err = g.say(r.Context(), in.Colour, "<"+a.Name+"> "+in.Text)
	}
	if err != nil {
		gameFail(w, err)
		return
	}
	g.record(m)
	reply(w, map[string]bool{"ok": true})
}

/* ---- bans ---- */

// Ban keeps a name or an address away from one server or from all of them.
type Ban struct {
	ID     int64      `json:"id"`
	Server string     `json:"server"` // empty for all
	Kind   string     `json:"kind"`   // name or ip
	Value  string     `json:"value"`
	Name   string     `json:"name"` // of the player that was banned by the address
	Reason string     `json:"reason"`
	By     string     `json:"by"`
	Made   time.Time  `json:"made"`
	Until  *time.Time `json:"until"`
}

func (s *store) bans() ([]Ban, error) {
	rows, err := s.db.Query(`SELECT id,server,kind,value,name,reason,admin,made,until FROM bans ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Ban{}
	for rows.Next() {
		var b Ban
		if err := rows.Scan(&b.ID, &b.Server, &b.Kind, &b.Value, &b.Name, &b.Reason, &b.By, &b.Made, &b.Until); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ban adds a ban and carries it out at once.
func (s *server) ban(ctx context.Context, b *Ban) error {
	b.Made = time.Now().UTC()
	if b.Kind == "name" {
		b.Value = playerKey(b.Value)
	}
	if _, err := s.db.db.Exec(`DELETE FROM bans WHERE server=? AND kind=? AND value=?`, b.Server, b.Kind, b.Value); err != nil {
		return err
	}
	if _, err := s.db.db.Exec(`INSERT INTO bans (server,kind,value,name,reason,admin,made,until) VALUES (?,?,?,?,?,?,?,?)`,
		b.Server, b.Kind, b.Value, b.Name, b.Reason, b.By, b.Made, b.Until); err != nil {
		return err
	}
	s.applyBans(ctx)
	return nil
}

func banText(b *Ban) string {
	t := "You are banned"
	if b.Until != nil {
		t += " until " + b.Until.Local().Format("2006-01-02 15:04 MST")
	}
	if b.Reason != "" {
		t += ": " + b.Reason
	}
	return t
}

// banEntry is a line of banned-ips.json or banned-players.json, the files of the game.
type banEntry struct {
	IP      string `json:"ip,omitempty"`
	UUID    string `json:"uuid,omitempty"`
	Name    string `json:"name,omitempty"`
	Created string `json:"created"`
	Source  string `json:"source"`
	Expires string `json:"expires"`
	Reason  string `json:"reason"`
}

const banTimeForm = "2006-01-02 15:04:05 -0700"

func (g *Game) banFile(kind string) string {
	return filepath.Join(g.srv.cfg.playDir(g.id), "banned-"+kind+".json")
}

func readBans(p string) []banEntry {
	out := []banEntry{}
	if b, err := os.ReadFile(p); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

// applyBans gives banned addresses to the games and disconnects everybody who must not be here. A running game
// keeps its lists in memory, so it gets commands; the file of a stopped one is written.
func (s *server) applyBans(ctx context.Context) {
	s.banMu.Lock()
	defer s.banMu.Unlock()
	s.db.db.Exec(`DELETE FROM bans WHERE until IS NOT NULL AND until<?`, time.Now().UTC())
	all, err := s.db.bans()
	if err != nil {
		log.Printf("bans: %v", err)
		return
	}
	s.bans = all
	for _, g := range s.allGames() {
		want := map[string]Ban{}
		for _, b := range all {
			if b.Kind == "ip" && (b.Server == "" || b.Server == g.id) {
				want[b.Value] = b
			}
		}
		have := readBans(g.banFile("ips"))
		running := g.isReady()
		list, changed := []banEntry{}, false
		for _, e := range have {
			if _, ok := want[e.IP]; ok {
				list = append(list, e)
				continue
			}
			changed = true
			if running {
				g.console("pardon-ip " + e.IP)
			}
		}
		for ip, b := range want {
			if slices.ContainsFunc(have, func(e banEntry) bool { return e.IP == ip }) {
				continue
			}
			changed = true
			if running {
				g.console("ban-ip " + ip + " " + oneLine(banText(&b)))
			}
			list = append(list, banEntry{IP: ip, Created: b.Made.Local().Format(banTimeForm), Source: "MCAdmin", Expires: "forever", Reason: banText(&b)})
		}
		if changed && !g.online() {
			if j, err := json.MarshalIndent(list, "", "  "); err == nil {
				if err := writeFile(g.banFile("ips"), strings.NewReader(string(j)+"\n")); err != nil && !os.IsNotExist(err) {
					log.Printf("bans: %v", err)
				}
			}
		}
		if running { // names from the console of the game that nobody wants any more
			for _, e := range readBans(g.banFile("players")) {
				if playerForm.MatchString(e.Name) && !slices.ContainsFunc(all, func(b Ban) bool {
					return b.Kind == "name" && b.Value == playerKey(e.Name) && (b.Server == "" || b.Server == g.id)
				}) {
					g.console("pardon " + e.Name)
				}
			}
		}
		if st := g.now(); st != nil {
			for i := range st.Players {
				p := &st.Players[i]
				if b := banned(all, g.id, p.Name, p.IP); b != nil {
					g.mark(p.Name, "banned")
					if err := g.kick(ctx, p, banText(b)); err != nil {
						log.Printf("bans: %v", err)
					}
				}
			}
		}
	}
}

func banned(all []Ban, server, name, ip string) *Ban {
	for i := range all {
		b := &all[i]
		if (b.Server == "" || b.Server == server) && (b.Until == nil || b.Until.After(time.Now())) &&
			(b.Kind == "name" && b.Value == playerKey(name) || b.Kind == "ip" && b.Value == bareIP(ip)) {
			return b
		}
	}
	return nil
}

func (s *server) bannedNow(server, name, ip string) *Ban {
	s.banMu.Lock()
	defer s.banMu.Unlock()
	return banned(s.bans, server, name, ip)
}

// bareIP removes the port and the prefix of an IPv4 address inside IPv6.
func bareIP(s string) string {
	if p, err := netip.ParseAddrPort(s); err == nil {
		return p.Addr().Unmap().String()
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().String()
	}
	return s
}

// importBans takes over bans that were made with the console of the game.
func (s *server) importBans() {
	s.banMu.Lock() // for the whole work, or a ban that has just ended would come back from the file
	defer s.banMu.Unlock()
	for _, g := range s.allGames() {
		add := func(kind, value, name string, e banEntry) {
			if e.Source == "MCAdmin" || e.Source == "Rcon" || slices.ContainsFunc(s.bans, func(b Ban) bool { return b.Kind == kind && b.Value == value && (b.Server == "" || b.Server == g.id) }) {
				return
			}
			var until *time.Time
			if t, err := time.Parse(banTimeForm, e.Expires); err == nil {
				if t.Before(time.Now()) {
					return
				}
				t = t.UTC()
				until = &t
			}
			s.db.db.Exec(`INSERT INTO bans (server,kind,value,name,reason,admin,made,until) VALUES (?,?,?,?,?,'console',?,?)`, g.id, kind, value, name, shorten(e.Reason, 190), time.Now().UTC(), until)
			s.bans = append(s.bans, Ban{Server: g.id, Kind: kind, Value: value, Name: name})
		}
		for _, e := range readBans(g.banFile("ips")) {
			if v := bareIP(e.IP); v != "" && !strings.HasPrefix(e.Reason, "MCAdmin: ") {
				add("ip", v, "", e)
			}
		}
		for _, e := range readBans(g.banFile("players")) {
			if e.Name != "" {
				add("name", playerKey(e.Name), e.Name, e)
			}
		}
	}
}

func (s *server) watchBans(ctx context.Context) {
	if all, err := s.db.bans(); err == nil {
		s.banMu.Lock()
		s.bans = all
		s.banMu.Unlock()
	}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		s.importBans()
		s.applyBans(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *server) getBans(w http.ResponseWriter, r *http.Request, _ *Admin) {
	s.importBans()
	v, err := s.db.bans()
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, v)
}

func (s *server) postBans(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Action, Server, Kind, Value, Name, Reason string
		ID                                        int64
		Minutes                                   int
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Action {
	case "add":
		in.Value, in.Reason, in.Name = cleanText(in.Value), cleanText(in.Reason), cleanText(in.Name)
		if in.Server != "" && s.game(in.Server) == nil || in.Value == "" || len(in.Value) > 100 || len(in.Reason) > 200 || len(in.Name) > 100 || in.Minutes < 0 || in.Minutes > 10*366*24*60 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		if in.Kind == "ip" {
			ip, err := netip.ParseAddr(in.Value)
			if err != nil || ip.Zone() != "" {
				fail(w, http.StatusBadRequest, "ban_address")
				return
			}
			in.Value = ip.Unmap().String()
		} else if in.Kind != "name" {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		b := &Ban{Server: in.Server, Kind: in.Kind, Value: in.Value, Name: in.Name, Reason: in.Reason, By: a.Name}
		if in.Minutes > 0 {
			t := time.Now().UTC().Add(time.Duration(in.Minutes) * time.Minute)
			b.Until = &t
		}
		s.log(a, "ban", "%s %s %s %s", in.Kind, in.Value, in.Name, in.Reason)
		if err := s.ban(context.WithoutCancel(r.Context()), b); err != nil {
			oops(w, err)
			return
		}
	case "remove":
		s.importBans()
		var kind, value string
		s.db.db.QueryRow(`SELECT kind,value FROM bans WHERE id=?`, in.ID).Scan(&kind, &value)
		s.banMu.Lock()
		_, err := s.db.db.Exec(`DELETE FROM bans WHERE id=?`, in.ID)
		s.banMu.Unlock()
		if err != nil {
			oops(w, err)
			return
		}
		s.applyBans(r.Context())
		s.log(a, "unban", "%s %s", kind, value)
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	reply(w, map[string]bool{"ok": true})
}

/* ---- the history ---- */

type historyPlayer struct {
	Key    string    `json:"key"`
	Name   string    `json:"name"`
	Role   string    `json:"role"`
	Note   string    `json:"note"`
	First  time.Time `json:"first"`
	Seen   time.Time `json:"seen"`
	Visits int       `json:"visits"`
	Played int64     `json:"played"` // seconds
	Lines  int       `json:"lines"`
	Here   []string  `json:"here"` // servers where the player is now
	Warned []Warning `json:"warnings"`
}

func like(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
}

const playerSelect = `SELECT p.player,p.name,p.role,p.note,p.first,p.seen,COUNT(v.id),COALESCE(SUM(TIMESTAMPDIFF(SECOND,v.started,COALESCE(v.ended,v.seen))),0),
	(SELECT COUNT(*) FROM chat c WHERE c.player=p.player AND c.kind IN ('chat','command')) FROM players p LEFT JOIN visits v ON v.player=p.player `

func (s *server) queryPlayers(rows *sql.Rows, err error) ([]historyPlayer, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []historyPlayer{}
	for rows.Next() {
		p := historyPlayer{Here: []string{}}
		if err := rows.Scan(&p.Key, &p.Name, &p.Role, &p.Note, &p.First, &p.Seen, &p.Visits, &p.Played, &p.Lines); err != nil {
			return nil, err
		}
		for _, g := range s.allGames() {
			if st := g.now(); st != nil && slices.ContainsFunc(st.Players, func(x Player) bool { return playerKey(x.Name) == p.Key }) {
				p.Here = append(p.Here, g.id)
			}
		}
		p.Warned = s.allWarnings(p.Key)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *server) getPlayers(w http.ResponseWriter, r *http.Request, _ *Admin) {
	q := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	if t := cleanText(q.Get("find")); t != "" {
		where = append(where, `(p.name LIKE ? OR p.note LIKE ? OR EXISTS (SELECT 1 FROM visits x WHERE x.player=p.player AND x.ip LIKE ?))`)
		args = append(args, like(t), like(t), like(t))
	}
	if id := q.Get("server"); id != "" {
		where = append(where, `EXISTS (SELECT 1 FROM visits x WHERE x.player=p.player AND x.server=?)`)
		args = append(args, id)
	}
	if q.Get("role") != "" {
		where = append(where, `p.role=?`)
		args = append(args, q.Get("role"))
	}
	order := map[string]string{"played": "8 DESC", "visits": "7 DESC", "name": "p.name", "first": "p.first DESC", "lines": "9 DESC"}[q.Get("sort")]
	if order == "" {
		order = "p.seen DESC"
	}
	v, err := s.queryPlayers(s.db.db.Query(playerSelect+`WHERE `+strings.Join(where, " AND ")+` GROUP BY p.player ORDER BY `+order+` LIMIT 500`, args...))
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, v)
}

type historyVisit struct {
	ID      int64      `json:"id"`
	Server  string     `json:"server"`
	Name    string     `json:"name"`
	IP      string     `json:"ip"`
	Started time.Time  `json:"started"`
	Ended   *time.Time `json:"ended"`
	Reason  string     `json:"reason"`
	Lines   int        `json:"lines"`
}

func (s *server) getPlayer(w http.ResponseWriter, r *http.Request, _ *Admin) {
	k := playerKey(r.URL.Query().Get("key"))
	ps, err := s.queryPlayers(s.db.db.Query(playerSelect+`WHERE p.player=? GROUP BY p.player`, k))
	if err != nil {
		oops(w, err)
		return
	}
	if len(ps) == 0 {
		fail(w, http.StatusNotFound, "no_player")
		return
	}
	rows, err := s.db.db.Query(`SELECT v.id,v.server,v.name,v.ip,v.started,v.ended,v.reason,(SELECT COUNT(*) FROM chat c WHERE c.visit=v.id) FROM visits v WHERE v.player=? ORDER BY v.id DESC LIMIT 300`, k)
	if err != nil {
		oops(w, err)
		return
	}
	defer rows.Close()
	visits, ips := []historyVisit{}, []string{}
	for rows.Next() {
		var v historyVisit
		if err := rows.Scan(&v.ID, &v.Server, &v.Name, &v.IP, &v.Started, &v.Ended, &v.Reason, &v.Lines); err != nil {
			oops(w, err)
			return
		}
		v.IP = bareIP(v.IP)
		if !slices.Contains(ips, v.IP) && v.IP != "" {
			ips = append(ips, v.IP)
		}
		visits = append(visits, v)
	}
	// Other names from the same addresses may be the same person.
	also := []string{}
	if len(ips) > 0 {
		few := ips[:min(len(ips), 20)]
		args := []any{k}
		for _, ip := range few {
			args = append(args, ip)
		}
		if rows, err := s.db.db.Query(`SELECT DISTINCT p.name FROM visits v JOIN players p ON p.player=v.player WHERE v.player<>? AND v.ip IN (?`+strings.Repeat(",?", len(few)-1)+`) LIMIT 50`, args...); err == nil {
			for rows.Next() {
				var n string
				rows.Scan(&n)
				also = append(also, n)
			}
			rows.Close()
		}
	}
	chat, err := s.db.chatOf(k, 300)
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, map[string]any{"player": ps[0], "visits": visits, "ips": ips, "also": also, "chat": chat, "places": append([]string{}, s.staffAddresses(k)...), "own": s.ownPowers(k), "strikes": s.allStrikes(ips)})
}

// getSearch looks for a text in everything that was written.
func (s *server) getSearch(w http.ResponseWriter, r *http.Request, _ *Admin) {
	q := r.URL.Query()
	t := cleanText(q.Get("text"))
	if t == "" {
		reply(w, []ChatMessage{})
		return
	}
	v, err := s.db.searchChat(q.Get("server"), t, 300)
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, v)
}

// getStorage says how much is stored and for how long.
func (s *server) getStorage(w http.ResponseWriter, _ *http.Request, _ *Admin) {
	var players, visits, lines int64
	if err := s.db.db.QueryRow(`SELECT (SELECT COUNT(*) FROM players),(SELECT COUNT(*) FROM visits),(SELECT COUNT(*) FROM chat)`).Scan(&players, &visits, &lines); err != nil {
		oops(w, err)
		return
	}
	reply(w, map[string]any{"days": s.db.historyDays(), "players": players, "visits": visits, "lines": lines})
}

// getRecord gives the whole history of one player as a text file.
func (s *server) getRecord(w http.ResponseWriter, r *http.Request, a *Admin) {
	k := playerKey(r.URL.Query().Get("key"))
	rows, err := s.db.db.Query(`SELECT started,'visit',server,ip,COALESCE(ended,seen),reason FROM visits WHERE player=?
		UNION ALL SELECT time,kind,server,text,time,'' FROM chat WHERE player=? ORDER BY 1`, k, k)
	if err != nil {
		oops(w, err)
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="player.txt"; filename*=UTF-8''`+urlEscape(k)+".txt")
	fmt.Fprintf(w, "%s\n\n", k)
	for rows.Next() {
		var at, end time.Time
		var kind, server, text, reason string
		if rows.Scan(&at, &kind, &server, &text, &end, &reason) != nil {
			return
		}
		f := "2006-01-02 15:04:05"
		if kind == "visit" {
			fmt.Fprintf(w, "%s  [%s] visit from %s until %s %s\n", at.Local().Format(f), server, bareIP(text), end.Local().Format(f), reason)
		} else {
			fmt.Fprintf(w, "%s  [%s] %s: %s\n", at.Local().Format(f), server, kind, text)
		}
	}
	s.log(a, "player_record", "%s", k)
}

func (s *server) postPlayers(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Action, Key, Role, Note string
		Days                    int
		Places                  []string
		Powers                  map[string]bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	k := playerKey(cleanText(in.Key))
	if in.Action != "days" && (k == "" || len(k) > 100) {
		fail(w, http.StatusBadRequest, "bad_value")
		return
	}
	var err error
	now := time.Now().UTC()
	switch in.Action {
	case "role":
		_, there := s.role(in.Role)
		if in.Role != "" && !there || len(in.Places) > maxStaffPlace || slices.ContainsFunc(in.Places, func(p string) bool { return net.ParseIP(p) == nil }) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		_, err = s.db.db.Exec(`INSERT INTO players (player,name,first,seen,role) VALUES (?,?,?,?,?) ON DUPLICATE KEY UPDATE role=VALUES(role)`, k, cleanText(in.Key), now, now, in.Role)
		if err == nil {
			err = s.setStaffAddresses(k, in.Places)
		}
		s.log(a, "player_role", "%s: %s", k, strings.TrimSpace(in.Role+" "+strings.Join(in.Places, " ")))
		s.forgetSent()
	case "powers":
		if validPowers(in.Powers) != nil || len(in.Places) > maxStaffPlace || slices.ContainsFunc(in.Places, func(p string) bool { return net.ParseIP(p) == nil }) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		_, err = s.db.db.Exec(`INSERT IGNORE INTO players (player,name,first,seen) VALUES (?,?,?,?)`, k, cleanText(in.Key), now, now)
		if err == nil {
			err = s.setStaffAddresses(k, in.Places)
		}
		if err == nil {
			err = s.setPlayerPowers(k, in.Powers)
		}
		on, off := []string{}, []string{}
		for _, x := range powerList {
			if v, set := in.Powers[x]; set && v {
				on = append(on, x)
			} else if set {
				off = append(off, "-"+x)
			}
		}
		s.log(a, "player_powers", "%s: %s", k, strings.Join(append(on, off...), " "))
	case "note":
		if len(in.Note) > 4000 {
			fail(w, http.StatusBadRequest, "bad_text")
			return
		}
		_, err = s.db.db.Exec(`UPDATE players SET note=? WHERE player=?`, strings.TrimSpace(in.Note), k)
		s.log(a, "player_note", "%s", k)
	case "forget":
		for _, q := range []string{`DELETE FROM chat WHERE player=?`, `DELETE FROM visits WHERE player=? AND ended IS NOT NULL`, `DELETE FROM players WHERE player=? AND NOT EXISTS (SELECT 1 FROM visits v WHERE v.player=players.player)`} {
			if err == nil {
				_, err = s.db.db.Exec(q, k)
			}
		}
		// The name may belong to somebody else next time.
		if err == nil {
			err = s.setPlayerPowers(k, nil)
		}
		for _, g := range s.allGames() {
			g.rules.unwarn(k, "")
		}
		s.log(a, "player_forget", "%s", k)
	case "days":
		if in.Days < 0 || in.Days > 3650 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		err = s.db.setOption("history_days", strconv.Itoa(in.Days))
		s.log(a, "history_days", "%d", in.Days)
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err == nil {
		err = s.loadPlayers()
	}
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// historyDays says how long the history is kept, 0 for ever.
func (s *store) historyDays() int {
	v, err := s.option("history_days")
	if n, e := strconv.Atoi(v); err == nil && e == nil {
		return n
	}
	return 365
}
