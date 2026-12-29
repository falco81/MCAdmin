package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Roles with powers in the game. A role gives rights in the chat, see roles.go, and powers such as
// invincibility. The program inside the game keeps the powers in effect as long as the player is
// there. When the server does not verify names, powers work only from confirmed addresses, unless the role
// says otherwise.

const (
	rolesOption  = "roles"         // []Role, the standard ones without a name
	powersOption = "player_powers" // player -> power -> on or off, stronger than the role
	maxRoles     = 40
)

// powerList are the powers known by the program inside the game, in the order of the web.
var powerList = []string{"god", "fly", "strong", "fight", "heal", "food", "speed", "jump", "sight", "build", "water", "fire", "luck", "hidden"}

// Role is what the players with it can do.
type Role struct {
	Key    string   `json:"key"`
	Name   string   `json:"name"`   // of own roles only
	Rights string   `json:"rights"` // "", trusted, moderator, serveradmin or watched
	Powers []string `json:"powers"`
	Any    bool     `json:"any"` // powers work from every address
}

type roleBook struct {
	mu   sync.RWMutex
	all  []Role
	own  map[string]map[string]bool // powers of single players
	sent map[string]time.Time
}

func standardRole(key string) bool { return key != "" && slices.Contains(playerRoles, key) }

func (s *server) loadRoles() {
	var saved []Role
	s.db.jsonOption(rolesOption, &saved)
	all := []Role{}
	for _, k := range []string{"serveradmin", "moderator", "trusted", "watched"} {
		x := Role{Key: k, Rights: k, Powers: []string{}}
		if i := slices.IndexFunc(saved, func(r Role) bool { return r.Key == k }); i >= 0 {
			x.Powers, x.Any = cleanPowers(saved[i].Powers), saved[i].Any
		}
		all = append(all, x)
	}
	for _, x := range saved {
		if x.Key != "" && !standardRole(x.Key) {
			x.Powers = cleanPowers(x.Powers)
			all = append(all, x)
		}
	}
	own := map[string]map[string]bool{}
	s.db.jsonOption(powersOption, &own)
	s.roles.mu.Lock()
	s.roles.all, s.roles.own, s.roles.sent = all, own, map[string]time.Time{}
	s.roles.mu.Unlock()
}

// cleanPowers keeps known powers in the usual order.
func cleanPowers(in []string) []string {
	out := []string{}
	for _, k := range powerList {
		if slices.Contains(in, k) {
			out = append(out, k)
		}
	}
	return out
}

func (s *server) roleList() []Role {
	s.roles.mu.RLock()
	defer s.roles.mu.RUnlock()
	return slices.Clone(s.roles.all)
}

func (s *server) role(key string) (Role, bool) {
	for _, r := range s.roleList() {
		if r.Key == key {
			return r, true
		}
	}
	return Role{Powers: []string{}}, false
}

// baseOf is the standard role whose rights a player has by the name.
func (s *server) baseOf(name string) string {
	r, _ := s.role(s.roleOf(name))
	return r.Rights
}

// confirmed tells whether the player is at an address confirmed by an administrator.
func (s *server) confirmed(p *Player) bool {
	if p.Sure {
		return true
	}
	return slices.Contains(s.staffAddresses(p.Name), bareIP(p.IP))
}

func (s *server) ownPowers(name string) map[string]bool {
	s.roles.mu.RLock()
	defer s.roles.mu.RUnlock()
	out := map[string]bool{}
	for k, v := range s.roles.own[playerKey(name)] {
		out[k] = v
	}
	return out
}

// mixPowers are those of the role changed by what is set for the player.
func mixPowers(role []string, own map[string]bool) []string {
	out := []string{}
	for _, k := range powerList {
		on, set := own[k]
		if !set {
			on = slices.Contains(role, k)
		}
		if on {
			out = append(out, k)
		}
	}
	return out
}

// powersOf are the powers a player who is here should have now.
func (s *server) powersOf(p *Player) []string {
	role, _ := s.role(s.roleOf(p.Name))
	if s.confirmed(p) || role.Any {
		return mixPowers(role.Powers, s.ownPowers(p.Name))
	}
	return []string{}
}

// powerPlayers compares the powers in effect with those the players should have, with every state.
func (g *Game) powerPlayers(st *State) {
	b := &g.srv.roles
	for i := range st.Players {
		p := st.Players[i]
		want := strings.Join(g.srv.powersOf(&p), " ")
		k, now := g.id+"\n"+p.Name, time.Now()
		b.mu.Lock()
		wait := now.Sub(b.sent[k]) < 5*time.Second
		if want == p.Powers { // effects fade, so they are renewed as long as the player should have them
			wait = want == "" || now.Sub(b.sent[k]) < 15*time.Second
		}
		if !wait {
			b.sent[k] = now
		}
		b.mu.Unlock()
		if wait {
			continue
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := g.ask(ctx, "powers", p.ID, p.Name, want); err != nil && err.Error() != "no_player" {
				log.Printf("%s: powers of %s: %v", g.id, p.Name, err)
			}
		}()
	}
}

func (s *server) forgetSent() {
	s.roles.mu.Lock()
	clear(s.roles.sent)
	s.roles.mu.Unlock()
}

// setPlayerPowers saves what is set for one player, nothing forgets it.
func (s *server) setPlayerPowers(name string, own map[string]bool) error {
	all := map[string]map[string]bool{}
	s.db.jsonOption(powersOption, &all)
	k := playerKey(name)
	if delete(all, k); len(own) > 0 {
		all[k] = own
	}
	if err := s.db.setJSONOption(powersOption, all); err != nil {
		return err
	}
	s.loadRoles()
	return nil
}

func (s *server) saveRoles(all []Role) error {
	if err := s.db.setJSONOption(rolesOption, all); err != nil {
		return err
	}
	s.loadRoles()
	return nil
}

// confirmLast confirms the last address of players with a role that got powers, so that nobody has to
// do it one by one. Players with an address confirmed already are left as they are.
func (s *server) confirmLast(role string) (int, error) {
	rows, err := s.db.db.Query(`SELECT p.player,v.ip FROM players p JOIN visits v ON v.id=(SELECT MAX(x.id) FROM visits x WHERE x.player=p.player) WHERE p.role=?`, role)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	all, n := map[string][]string{}, 0
	s.db.jsonOption(staffOption, &all)
	for rows.Next() {
		var k, ip string
		if err := rows.Scan(&k, &ip); err != nil {
			return 0, err
		}
		if ip = bareIP(ip); len(all[k]) == 0 && ip != "" {
			all[k] = []string{ip}
			n++
		}
	}
	if err := rows.Err(); err != nil || n == 0 {
		return 0, err
	}
	return n, s.db.setJSONOption(staffOption, all)
}

func (s *server) postRole(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Action string
		Role   Role
	}
	if !readJSON(w, r, &in) {
		return
	}
	bad := func(code string) { fail(w, http.StatusBadRequest, code) }
	all, x := s.roleList(), in.Role
	at := slices.IndexFunc(all, func(r Role) bool { return r.Key == x.Key })
	x.Name = strings.TrimSpace(x.Name)
	switch in.Action {
	case "save":
		if len(cleanPowers(x.Powers)) != len(x.Powers) {
			bad("bad_value")
			return
		}
		if x.Key != "" && at < 0 {
			fail(w, http.StatusNotFound, "no_role")
			return
		}
		before := []string{}
		if at >= 0 {
			before = all[at].Powers
		}
		if standardRole(x.Key) {
			x.Name, x.Rights = "", x.Key
			if x.Key == "watched" && len(x.Powers) > 0 {
				bad("bad_value")
				return
			}
		} else {
			if x.Name == "" || len([]rune(x.Name)) > 30 || cleanText(x.Name) != x.Name || strings.ContainsAny(x.Name, "\n\t") {
				bad("role_name")
				return
			}
			if !slices.Contains([]string{"", "trusted", "moderator", "serveradmin"}, x.Rights) {
				bad("bad_value")
				return
			}
			if slices.ContainsFunc(all, func(r Role) bool { return r.Key != x.Key && strings.EqualFold(r.Name, x.Name) }) {
				bad("role_exists")
				return
			}
		}
		if x.Key == "" {
			if len(all) >= maxRoles {
				bad("too_many")
				return
			}
			b := make([]byte, 5)
			rand.Read(b)
			x.Key = "own-" + hex.EncodeToString(b)
			all = append(all, x)
		} else {
			all[at] = x
		}
		if err := s.saveRoles(all); err != nil {
			oops(w, err)
			return
		}
		confirmed := 0
		if len(before) == 0 && len(x.Powers) > 0 && !x.Any && !isStaff(x.Rights) {
			n, err := s.confirmLast(x.Key)
			if err == nil {
				err = s.loadPlayers()
			}
			if err != nil {
				oops(w, err)
				return
			}
			confirmed = n
		}
		s.tags.forget()
		s.log(a, "role_save", "%s: %s", x.label(), strings.Join(append([]string{x.Rights}, x.Powers...), " "))
		reply(w, map[string]any{"ok": true, "key": x.Key, "confirmed": confirmed})
	case "delete":
		if at < 0 || standardRole(x.Key) {
			bad("no_role")
			return
		}
		name := all[at].label()
		if _, err := s.db.db.Exec(`UPDATE players SET role='' WHERE role=?`, x.Key); err != nil {
			oops(w, err)
			return
		}
		err := s.saveRoles(slices.Delete(all, at, at+1))
		if err == nil {
			err = s.loadPlayers()
		}
		if err == nil {
			err = s.tags.drop(s, x.Key)
		}
		if err != nil {
			oops(w, err)
			return
		}
		s.log(a, "role_delete", "%s", name)
		reply(w, map[string]bool{"ok": true})
	default:
		bad("bad_request")
	}
}

func (r Role) label() string {
	if r.Name != "" {
		return r.Name
	}
	return r.Key
}

func validPowers(in map[string]bool) error {
	for k := range in {
		if !slices.Contains(powerList, k) {
			return fmt.Errorf("bad_value")
		}
	}
	return nil
}
