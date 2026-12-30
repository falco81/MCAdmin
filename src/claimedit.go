package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Editing of claimed and loaded chunks. Claims belong to the mod FTB Chunks and are changed only by its own commands
// for administrators, chunks are kept loaded by the command forceload of the game.

const maxClaimEdit = 256

var (
	claimWord   = regexp.MustCompile(`^[^\s"'@]{1,80}$`)
	notWord     = regexp.MustCompile(`\W`)
	claimNumber = regexp.MustCompile(`(\d+)\s*$`)
	countOf     = regexp.MustCompile(`:\s*(\d+)`)
)

// teamWords are names under which commands of the mod may know a team, the surest one first.
func teamWords(t *claimTeam) []string {
	id := strings.TrimPrefix(t.Key, "ftb:")
	out := []string{}
	add := func(s string) {
		if claimWord.MatchString(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(id) >= 8 {
		add(notWord.ReplaceAllString(t.Name, "") + "#" + id[:8])
		add(notWord.ReplaceAllString(t.Name, "_") + "#" + id[:8])
	}
	add(t.Name)
	for _, m := range t.Members {
		add(m)
	}
	return out
}

/* ---- beside the game ---- */

type claimResult struct {
	Done    int      `json:"done"`
	Refused [][2]int `json:"refused,omitempty"`
}

// claimCount reads how many chunks a command of the mod has changed, -1 when the answer does not tell it.
func claimCount(s string) int {
	m := countOf.FindStringSubmatch(s)
	if m == nil {
		m = claimNumber.FindStringSubmatch(strings.TrimSpace(s))
	}
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func (b *bridge) editClaims(what string, a *arguments) (any, error) {
	switch what {
	case "claims": // claim_as or unclaim_as, the dimension, names of the team, chunks
		verb, dim := a.text(), a.dim()
		var names []string
		var chunks [][2]int
		if json.Unmarshal([]byte(a.text()), &names) != nil || json.Unmarshal([]byte(a.text()), &chunks) != nil || verb != "claim_as" && verb != "unclaim_as" || len(chunks) > maxClaimEdit {
			return nil, errValue
		}
		names = slices.DeleteFunc(names, func(s string) bool { return !claimWord.MatchString(s) })
		out, known := claimResult{}, ""
		for _, c := range chunks {
			try, done := names, false
			if known != "" {
				try = []string{known}
			}
			var last error
			understood := false
			for _, n := range try {
				s, err := b.do(fmt.Sprintf("ftbchunks admin %s %s 0 %d %d %s", verb, n, c[0]*16+8, c[1]*16+8, dim))
				if _, ok := err.(*refusal); err != nil && !ok {
					return nil, err // the connection, not an answer
				} else if err != nil {
					last = err
					continue
				}
				understood = true
				if claimCount(s) != 0 {
					known, done = n, true
					break
				}
				if verb == "claim_as" { // the team exists and may not claim it, another name would be another team
					break
				}
			}
			if !understood && last != nil {
				return nil, last
			}
			if done {
				out.Done++
			} else {
				out.Refused = append(out.Refused, c)
			}
		}
		return out, nil
	case "claimsall": // unclaim_all or unload_all of a team
		verb := a.text()
		var names []string
		if json.Unmarshal([]byte(a.text()), &names) != nil || verb != "unclaim_all" && verb != "unload_all" {
			return nil, errValue
		}
		var last error = errValue
		for _, n := range names {
			if !claimWord.MatchString(n) {
				continue
			}
			s, err := b.do("ftbchunks " + verb + " " + n)
			if err != nil {
				last = err
			} else if last = nil; claimCount(s) != 0 {
				break
			}
		}
		return nil, last
	case "claimsload": // the mod loads or leaves chunks of a player who is in the game
		n, dim, verb := a.text(), a.dim(), map[bool]string{true: "load", false: "unload"}[a.on()]
		var chunks [][2]int
		if !accessName.MatchString(n) || json.Unmarshal([]byte(a.text()), &chunks) != nil || len(chunks) > maxClaimEdit {
			return nil, errValue
		}
		out := claimResult{}
		for _, c := range chunks {
			s, err := b.do(fmt.Sprintf("execute as %s in %s positioned %d 64 %d run ftbchunks %s 0", n, dim, c[0]*16+8, c[1]*16+8, verb))
			if err != nil {
				return nil, err
			}
			if claimCount(s) != 0 {
				out.Done++
			} else {
				out.Refused = append(out.Refused, c)
			}
		}
		return out, nil
	case "claimsextra": // chunks over the usual limit
		n := a.text()
		if !accessName.MatchString(n) {
			return nil, errValue
		}
		for _, kind := range []string{"claim", "force_load"} {
			if _, err := b.do(fmt.Sprintf("ftbchunks admin extra_%s_chunks %s set %d", kind, n, max(0, a.int()))); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	// keep: the dimension, on or off and two corners in chunks
	dim, on := a.dim(), a.on()
	x0, z0, x1, z1 := a.int(), a.int(), a.int(), a.int()
	s, err := b.work.run(fmt.Sprintf("execute in %s run forceload %s %d %d %d %d", dim, map[bool]string{true: "add", false: "remove"}[on], x0*16, z0*16, x1*16, z1*16))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.TrimSpace(s), "No chunks") { // all of them are so already
		return nil, nil
	}
	if failedAnswer.MatchString(s) || strings.HasPrefix(s, "Too many") {
		return nil, says(s)
	}
	return nil, nil
}

/* ---- the web ---- */

func (s *server) postClaims(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, Dim, Who, Team string
		Box                    [4]int
		Claim, Load            int
	}
	if !readJSON(w, r, &in) {
		return
	}
	world, err := g.worldDir()
	if err != nil {
		oops(w, err)
		return
	}
	bad := func(code string) { fail(w, http.StatusBadRequest, code) }
	x0, z0, x1, z1 := min(in.Box[0], in.Box[2]), min(in.Box[1], in.Box[3]), max(in.Box[0], in.Box[2]), max(in.Box[1], in.Box[3])
	if x0 < -1875000 || z0 < -1875000 || x1 > 1875000 || z1 > 1875000 {
		bad("bad_value")
		return
	}
	if (x1-x0+1)*(z1-z0+1) > maxClaimEdit {
		bad("claims_many")
		return
	}
	g.maps.claiming.Lock()
	defer g.maps.claiming.Unlock()
	b := readClaims(s.cfg.playDir(g.id), world)
	if dimensionDirs(world)[in.Dim] == "" && (in.Action == "claim" || in.Action == "release" || in.Action == "load" || in.Action == "unload") {
		bad("bad_value")
		return
	}
	team := -1
	if in.Team != "" {
		team = slices.IndexFunc(b.teams, func(t *claimTeam) bool { return t.Key == in.Team && t.Kind == "ftb" })
		if team < 0 {
			bad("claims_team")
			return
		}
	} else if in.Who != "" {
		if !accessName.MatchString(in.Who) {
			bad("bad_value")
			return
		}
		team = slices.IndexFunc(b.teams, func(t *claimTeam) bool {
			return t.Kind == "ftb" && (strings.EqualFold(t.Name, in.Who) || slices.ContainsFunc(t.Members, func(m string) bool { return strings.EqualFold(m, in.Who) }))
		})
	}
	words := []string{in.Who}
	if team >= 0 {
		words = teamWords(b.teams[team])
	}
	list := func(v any) string { t, _ := json.Marshal(v); return string(t) }
	claims := func(verb string, words []string, l [][2]int) (out claimResult, err error) {
		if len(l) == 0 {
			return
		}
		v, err := g.ask(r.Context(), "claims", verb, in.Dim, list(words), list(l))
		if err == nil {
			err = json.Unmarshal(v, &out)
		}
		return
	}
	keep := func(on bool) error {
		_, err := g.ask(r.Context(), "keep", in.Dim, on, x0, z0, x1, z1)
		return err
	}
	// chunks of the box by their teams, -1 are free ones
	mine := func(pick func(m *claimMark) bool) map[int][][2]int {
		out := map[int][][2]int{}
		for z := z0; z <= z1; z++ {
			for x := x0; x <= x1; x++ {
				n, m := -1, b.marks[claimPlace{in.Dim, x, z}]
				if m != nil && b.teams[m.team].Kind != "game" && b.teams[m.team].Kind != "mod" {
					n = m.team
				}
				if n < 0 || pick(m) {
					out[n] = append(out[n], [2]int{x, z})
				}
			}
		}
		return out
	}
	res := claimResult{}
	// assign gives all chunks of the box to the chosen team or player
	assign := func() error {
		all := mine(func(*claimMark) bool { return true })
		for n, l := range all {
			if n == team && n >= 0 { // it is theirs already
				continue
			}
			if n >= 0 {
				if b.teams[n].Kind != "ftb" {
					return &refusal{"claims_other", ""}
				}
				if _, err = claims("unclaim_as", teamWords(b.teams[n]), l); err != nil {
					break
				}
			}
			var part claimResult
			part, err = claims("claim_as", words, l)
			if n >= 0 { // what the new owner may not have goes back
				back := part.Refused
				if err != nil {
					back = l
				}
				claims("claim_as", teamWords(b.teams[n]), back)
			}
			if err != nil {
				break
			}
			res.Done += part.Done
			res.Refused = append(res.Refused, part.Refused...)
		}
		return err
	}
	// member is somebody of the team who is in the game now
	member := func(words []string) string {
		if st := g.now(); st != nil {
			for i := range st.Players {
				if slices.ContainsFunc(words, func(w string) bool { return strings.EqualFold(w, st.Players[i].Name) }) {
					return st.Players[i].Name
				}
			}
		}
		return ""
	}
	byMod := func(words []string, on bool, l [][2]int) (part claimResult, ok bool) {
		n := member(words)
		if n == "" || len(l) == 0 {
			return
		}
		v, err := g.ask(r.Context(), "claimsload", n, in.Dim, on, list(l))
		return part, err == nil && json.Unmarshal(v, &part) == nil
	}
	switch in.Action {
	case "claim":
		if in.Who == "" && in.Team == "" {
			bad("bad_value")
			return
		}
		err = assign()
	case "release":
		for n, l := range mine(func(*claimMark) bool { return true }) {
			if n < 0 {
				continue
			}
			if b.teams[n].Kind != "ftb" {
				bad("claims_other")
				return
			}
			var part claimResult
			if part, err = claims("unclaim_as", teamWords(b.teams[n]), l); err != nil {
				break
			}
			res.Done += part.Done
			res.Refused = append(res.Refused, part.Refused...)
		}
		// What was loaded for the owner stops with them. Chunks that nobody owns stay as they are.
		on, free := [][2]int{}, false
		for z := z0; z <= z1; z++ {
			for x := x0; x <= x1; x++ {
				if m := b.marks[claimPlace{in.Dim, x, z}]; m != nil && m.loaded {
					if b.teams[m.team].Kind == "ftb" {
						on = append(on, [2]int{x, z})
					} else {
						free = true
					}
				}
			}
		}
		if err != nil || len(on) == 0 {
			break
		}
		if !free {
			err = keep(false)
			break
		}
		for _, c := range on {
			if _, err = g.ask(r.Context(), "keep", in.Dim, false, c[0], c[1], c[0], c[1]); err != nil {
				break
			}
		}
	case "load":
		if in.Who != "" || in.Team != "" {
			if err = assign(); err != nil {
				break
			}
		}
		// The game keeps them loaded always. The mod is told too, so that players see it on their map; it can be done
		// only for somebody who is in the game.
		if err = keep(true); err != nil {
			break
		}
		if in.Who != "" || in.Team != "" {
			l := [][2]int{}
			for z := z0; z <= z1; z++ {
				for x := x0; x <= x1; x++ {
					if !slices.Contains(res.Refused, [2]int{x, z}) {
						l = append(l, [2]int{x, z})
					}
				}
			}
			byMod(words, true, l)
		} else {
			for n, l := range mine(func(m *claimMark) bool { return !m.own }) {
				if n >= 0 && b.teams[n].Kind == "ftb" {
					byMod(teamWords(b.teams[n]), true, l)
				}
			}
		}
		res.Done = (x1 - x0 + 1) * (z1 - z0 + 1)
	case "unload":
		if err = keep(false); err != nil {
			break
		}
		res.Done = (x1 - x0 + 1) * (z1 - z0 + 1)
		for n, l := range mine(func(m *claimMark) bool { return m.own }) {
			if n < 0 || b.teams[n].Kind != "ftb" {
				continue
			}
			names := teamWords(b.teams[n])
			if part, ok := byMod(names, false, l); ok {
				if l = part.Refused; len(l) == 0 {
					continue
				}
			}
			// Nobody of them is in the game: claiming anew switches loading off too.
			if _, err = claims("unclaim_as", names, l); err != nil {
				break
			}
			var part claimResult
			if part, err = claims("claim_as", names, l); err != nil {
				break
			}
			res.Refused = append(res.Refused, part.Refused...)
		}
	case "releaseall", "unloadall":
		if in.Team == "" {
			bad("bad_value")
			return
		}
		_, err = g.ask(r.Context(), "claimsall", map[string]string{"releaseall": "unclaim_all", "unloadall": "unload_all"}[in.Action], list(words))
	case "extra":
		_, err = g.ask(r.Context(), "claimsextra", in.Who, min(max(0, in.Claim), 100000), min(max(0, in.Load), 100000))
	default:
		bad("bad_request")
		return
	}
	// Mods and the game write chunks down only when the world is saved.
	if _, e := g.ask(r.Context(), "quicksave"); e == nil {
		time.Sleep(700 * time.Millisecond)
	}
	if err != nil {
		gameFail(w, err)
		return
	}
	who := in.Who
	if team >= 0 {
		who = b.teams[team].Name
	}
	s.log(a, "claims", "%s: %s %s %s %d %d – %d %d", g.info().Name, in.Action, who, in.Dim, x0, z0, x1, z1)
	reply(w, map[string]any{"done": res.Done, "refused": len(res.Refused)})
}

// claimNames are players whom a chunk may be given.
func (b *claimBook) claimNames(g *Game) []string {
	out := []string{}
	for _, n := range b.names {
		out = append(out, n)
	}
	if st := g.now(); st != nil {
		for i := range st.Players {
			out = append(out, st.Players[i].Name)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	out = slices.Compact(out)
	return slices.DeleteFunc(out, func(n string) bool { return !accessName.MatchString(n) })
}

func hasFTBChunks(world string) bool {
	_, err := os.Stat(filepath.Join(world, "ftbchunks"))
	return err == nil
}
