package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Roles of players. A server without online-mode does not verify names, so the rights of moderators and server
// administrators work only from addresses that an administrator confirmed on the web.

const (
	staffOption   = "staff_addresses"
	maxStaffPlace = 10
)

var playerRoles = []string{"", "trusted", "watched", "moderator", "serveradmin"}

var (
	moderatorCommands = []string{"!kick NAME REASON", "!ban NAME MINUTES", "!warn NAME TEXT", "!say TEXT"}
	adminCommands     = []string{"!console COMMAND", "!save", "!day", "!night", "!rain", "!sun", "!tp NAME", "!bring NAME", "!heal NAME", "!give NAME COUNT ITEM", "!boss NAME", "!butcher"}
)

func isStaff(role string) bool { return role == "moderator" || role == "serveradmin" }

func (s *server) staffAddresses(name string) []string {
	s.knownMu.RLock()
	defer s.knownMu.RUnlock()
	return s.places[playerKey(name)]
}

// setStaffAddresses saves the confirmed addresses of one player, none forgets them.
func (s *server) setStaffAddresses(name string, ips []string) error {
	all := map[string][]string{}
	s.db.jsonOption(staffOption, &all)
	k := playerKey(name)
	if delete(all, k); len(ips) > 0 {
		all[k] = ips
	}
	return s.db.setJSONOption(staffOption, all)
}

// rights is the standard role whose rights a player who is here has. Moderators and server
// administrators have them only at a confirmed address, elsewhere they are ordinary players.
func (s *server) rights(p *Player) string {
	base := s.baseOf(p.Name)
	if isStaff(base) && !s.confirmed(p) {
		return ""
	}
	return base
}

// worn is the role whose tag the player has in the game.
func (s *server) worn(p *Player) string {
	if isStaff(s.baseOf(p.Name)) && !s.confirmed(p) {
		return ""
	}
	return s.roleOf(p.Name)
}

// bossNames are for the command !boss.
var bossNames = [][2]string{{"ender dragon", "minecraft:ender_dragon"}, {"wither", "minecraft:wither"}, {"warden", "minecraft:warden"}, {"elder guardian", "minecraft:elder_guardian"}, {"ravager", "minecraft:ravager"}}

// cutName splits "NAME rest", where the name may contain spaces.
func cutName(st *State, text string) (*Player, string) {
	var found *Player
	for i := range st.Players {
		n := st.Players[i].Name
		if len(text) >= len(n) && strings.EqualFold(text[:len(n)], n) && (len(text) == len(n) || text[len(n)] == ' ') && (found == nil || len(n) > len(found.Name)) {
			found = &st.Players[i]
		}
	}
	if found != nil {
		return found, strings.TrimSpace(text[len(found.Name):])
	}
	first, rest, _ := strings.Cut(text, " ")
	return findPlayer(st, first), strings.TrimSpace(rest)
}

// staff carries out the commands of moderators and server administrators. It returns false for
// everything else.
func (r *ruleBook) staff(ctx context.Context, p *Player, word, rest string, answer func(string)) bool {
	named := func(list []string) bool {
		return slices.ContainsFunc(list, func(c string) bool { return strings.Fields(c)[0] == word })
	}
	mine, theirs := named(moderatorCommands), named(adminCommands)
	role := r.g.srv.baseOf(p.Name)
	if !mine && !theirs || !isStaff(role) || theirs && role != "serveradmin" {
		return false
	}
	g, st, s := r.current(), r.g.now(), r.g.srv
	if !isStaff(s.rights(p)) {
		answer(g.say("Your role does not work from this address yet. Confirm it on the web, page Players.", "Tvoje role z této adresy zatím neplatí. Potvrď ji na webu na stránce Hráči."))
		return true
	}
	done := func(err error) bool {
		if err != nil {
			answer(g.say("It did not work: ", "Nepovedlo se: ") + err.Error())
		} else {
			answer(g.say("Done.", "Hotovo."))
			s.db.addAudit("game:"+p.Name, "staff", r.g.info().Name+": "+strings.TrimSpace(word+" "+rest))
		}
		return true
	}
	ask := func(args ...any) bool { _, err := r.g.ask(ctx, args...); return done(err) }
	usage := func() bool {
		for _, c := range append(slices.Clone(moderatorCommands), adminCommands...) {
			if strings.Fields(c)[0] == word {
				answer(g.say("Write: ", "Napiš: ") + c)
			}
		}
		return true
	}
	who, more := cutName(st, rest)
	needs := slices.Contains([]string{"!kick", "!ban", "!warn", "!tp", "!bring", "!heal", "!give"}, word)
	if word == "!heal" && rest == "" || word == "!give" && strings.HasPrefix(strings.ToLower(rest), "me ") {
		who, more = p, strings.TrimSpace(rest[min(3, len(rest)):])
	}
	if needs && who == nil {
		answer(g.say("There is no such player.", "Takový hráč tu není."))
		return usage()
	}
	if (word == "!kick" || word == "!ban") && (isStaff(s.rights(who)) && role != "serveradmin" || who.Name == p.Name) {
		answer(g.say("This player is left alone.", "Na tohoto hráče to nejde."))
		return true
	}
	switch word {
	case "!kick":
		if more == "" {
			more = g.say("You were disconnected by a moderator.", "Moderátor tě odpojil.")
		}
		r.g.mark(who.Name, "kicked")
		return done(r.g.kick(ctx, who, more))
	case "!ban":
		b := &Ban{Server: r.g.id, Kind: "ip", Value: who.IP, Name: who.Name, Reason: g.say("a decision of a moderator", "rozhodnutí moderátora"), By: p.Name}
		minutes, err := strconv.Atoi(strings.TrimSpace(more))
		if err != nil || minutes < 1 || minutes > 525600 {
			if more != "" {
				return usage()
			}
			minutes = 1440
		}
		until := time.Now().UTC().Add(time.Duration(minutes) * time.Minute)
		b.Until = &until
		r.g.mark(who.Name, "banned")
		return done(s.ban(ctx, b))
	case "!warn":
		if more == "" {
			return usage()
		}
		return done(r.g.tell(ctx, who, "#ff5555", more))
	case "!say":
		if rest == "" {
			return usage()
		}
		return done(r.g.say(ctx, g.Colour, rest))
	case "!console":
		if verb := strings.ToLower(strings.Fields(rest + " ?")[0]); rest == "" || verb == "stop" || verb == "/stop" {
			return usage()
		}
		return done(r.g.console(rest))
	case "!save":
		return done(r.g.saveWorld(ctx))
	case "!day", "!night":
		return ask("time", word == "!day", map[bool]int{true: 1000, false: 0}[word == "!day"])
	case "!rain", "!sun":
		return ask("event", "rain", word == "!rain")
	case "!tp":
		return ask("to", p.ID, p.Name, who.ID, who.Name)
	case "!bring":
		return ask("to", who.ID, who.Name, p.ID, p.Name)
	case "!heal":
		return ask("heal", who.ID, who.Name, max(1, min(1000, who.LifeMax)))
	case "!butcher":
		return ask("butcher")
	case "!boss":
		for _, b := range bossNames {
			if rest != "" && strings.Contains(b[0], strings.ToLower(rest)) {
				return ask("boss", p.ID, p.Name, b[1])
			}
		}
		return usage()
	case "!give":
		count := 1
		if first, last, ok := strings.Cut(more, " "); ok {
			if n, err := strconv.Atoi(first); err == nil && n > 0 && n <= 9999 {
				count, more = n, strings.TrimSpace(last)
			}
		}
		item, name, err := r.findItem(ctx, more)
		if err != nil {
			return done(err)
		} else if item == "" {
			answer(g.say("There is no such item.", "Takový předmět neexistuje."))
			return true
		}
		if _, err := r.g.ask(ctx, "give", who.ID, who.Name, item, count, ""); err != nil {
			return done(err)
		}
		answer(fmt.Sprintf("%s: %d× %s", who.Name, count, name))
		s.db.addAudit("game:"+p.Name, "staff", fmt.Sprintf("%s: !give %s %d %s", r.g.info().Name, who.Name, count, name))
		return true
	}
	return false
}

// findItem looks for a thing by its ID, by its whole name, or by the shortest name that contains the text.
func (r *ruleBook) findItem(ctx context.Context, text string) (id, name string, err error) {
	if text == "" {
		return "", "", nil
	}
	l, err := r.g.getLib(ctx)
	if err != nil {
		return "", "", err
	}
	want := strings.ToLower(text)
	for _, x := range l.Items {
		n := strings.ToLower(x.N)
		if x.ID == want || x.ID == "minecraft:"+want || n == want {
			return x.ID, x.N, nil
		}
		if strings.Contains(n, want) && (id == "" || len(x.N) < len(name)) {
			id, name = x.ID, x.N
		}
	}
	if id == "" && thingForm.MatchString(want) { // without pictures of the game its things have no names here
		return want, want, nil
	}
	if id == "" && !l.Vanilla && thingForm.MatchString("minecraft:"+want) {
		return "minecraft:" + want, want, nil
	}
	return id, name, nil
}
