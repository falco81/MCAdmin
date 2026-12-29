package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Tags of roles. The game shows them in two ways: a text in front of the name above the head, on the map
// and in the list of players, and a coloured one with a picture of an item in the chat. The program
// inside the game puts them there and takes them off again, the rest of the application only sees the
// name without a tag.

const tagsOption = "role_tags"

// Tag is how one role looks.
type Tag struct {
	Text   string `json:"text"`
	Colour string `json:"colour"`
	Item   string `json:"item"` // a sign in front of it in the chat
	Name   bool   `json:"name"` // in front of the name
	Chat   bool   `json:"chat"` // in the chat
}

type tags struct {
	mu   sync.RWMutex
	all  map[string]Tag
	sent map[string]time.Time // what a game has been asked for, by its server and player
}

func standardTags() map[string]Tag {
	return map[string]Tag{
		"serveradmin": {"[Admin]", "#FFC83C", "★", true, true},
		"moderator":   {"[Mod]", "#5AC8FA", "◆", true, true},
		"trusted":     {"[VIP]", "#7CE38B", "✦", true, true},
	}
}

func (t *Tag) valid() string {
	t.Text = strings.TrimSpace(t.Text)
	switch {
	case len([]rune(t.Text)) > 14 || cleanText(t.Text) != t.Text || strings.ContainsAny(t.Text, "\\\n\t"):
		return "role_tag"
	case t.Text != "" && (unicode.IsLetter([]rune(t.Text)[0]) || unicode.IsDigit([]rune(t.Text)[0])):
		return "role_tag" // no part of an ordinary name is taken for a tag
	case !colourForm.MatchString(t.Colour) || len([]rune(t.Item)) > 2 || cleanText(t.Item) != t.Item || strings.ContainsAny(t.Item, "[]\\"):
		return "bad_value"
	}
	return ""
}

// inName and inChat are what the game gets.
func (t Tag) inName() string {
	if !t.Name {
		return ""
	}
	return t.Text
}

func (t Tag) inChat() string {
	if !t.Chat {
		return ""
	}
	var out []string
	if t.Item != "" {
		out = append(out, "[c/"+strings.TrimPrefix(t.Colour, "#")+":"+t.Item+"]")
	}
	if t.Text != "" {
		out = append(out, "[c/"+strings.TrimPrefix(t.Colour, "#")+":"+strings.ReplaceAll(t.Text, "]", "\\]")+"]")
	}
	return strings.Join(out, " ")
}

func (t *tags) list() map[string]Tag {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := map[string]Tag{}
	for k, v := range t.all {
		out[k] = v
	}
	return out
}

// used tells whether a name begins with one of the tags.
func (t *tags) used(name string) bool {
	for _, x := range t.list() {
		if x.Text != "" && len(name) >= len(x.Text) && strings.EqualFold(name[:len(x.Text)], x.Text) {
			return true
		}
	}
	return false
}

func (s *server) loadTags() {
	s.tags.all, s.tags.sent = standardTags(), map[string]time.Time{}
	saved := map[string]Tag{}
	s.db.jsonOption(tagsOption, &saved)
	for role, v := range saved {
		if _, ok := s.role(role); ok && role != "watched" && v.valid() == "" {
			s.tags.all[role] = v
		}
	}
}

// ownTag is what an own role begins with, no text and no picture yet.
var ownTag = Tag{Colour: "#C8A2FF", Name: true, Chat: true}

func (t *tags) forget() {
	t.mu.Lock()
	clear(t.sent)
	t.mu.Unlock()
}

// drop forgets the tag of a role that is gone.
func (t *tags) drop(s *server, role string) error {
	t.mu.Lock()
	delete(t.all, role)
	clear(t.sent)
	t.mu.Unlock()
	return s.db.setJSONOption(tagsOption, t.list())
}

// tagPlayers compares what players wear with their roles, with every state of the game. A role with
// rights counts only at a confirmed address, so nobody gets the tag by the name alone.
func (g *Game) tagPlayers(st *State) {
	t, all := &g.srv.tags, g.srv.tags.list()
	for i := range st.Players {
		p := st.Players[i]
		want := ""
		x, ok := all[g.srv.worn(&p)]
		if ok && (x.inName() != "" || x.inChat() != "") {
			want = x.inName() + "\n" + x.inChat()
		}
		if want == p.Tag {
			continue
		}
		k, now := g.id+"\n"+p.Name, time.Now()
		t.mu.Lock()
		wait := now.Sub(t.sent[k]) < 5*time.Second // the answer is on its way or it does not work
		if !wait {
			t.sent[k] = now
		}
		t.mu.Unlock()
		if wait {
			continue
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if want == "" {
				x = Tag{}
			}
			if _, err := g.ask(ctx, "tag", p.ID, p.Name, x.inName(), x.inChat()); err != nil && err.Error() != "no_player" {
				log.Printf("%s: tag of %s: %v", g.id, p.Name, err)
			}
		}()
	}
}

func (s *server) getTags(w http.ResponseWriter, r *http.Request, _ *Admin) {
	rows, err := s.db.db.QueryContext(r.Context(), `SELECT role,name FROM players WHERE role<>'' ORDER BY name`)
	if err != nil {
		oops(w, err)
		return
	}
	defer rows.Close()
	who := map[string][]string{}
	for rows.Next() {
		var role, name string
		if err := rows.Scan(&role, &name); err != nil {
			oops(w, err)
			return
		}
		who[role] = append(who[role], name)
	}
	tags, standard := s.tags.list(), standardTags()
	for _, x := range s.roleList() {
		if _, ok := tags[x.Key]; !ok && x.Key != "watched" {
			tags[x.Key] = ownTag
		}
		if !standardRole(x.Key) {
			standard[x.Key] = ownTag
		}
	}
	reply(w, map[string]any{"tags": tags, "standard": standard, "who": who, "roles": s.roleList(), "powers": powerList})
}

func (s *server) postTag(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Role string
		Tag  Tag
	}
	if !readJSON(w, r, &in) {
		return
	}
	if _, ok := s.role(in.Role); !ok || in.Role == "watched" {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if e := in.Tag.valid(); e != "" {
		fail(w, http.StatusBadRequest, e)
		return
	}
	s.tags.mu.Lock()
	s.tags.all[in.Role] = in.Tag
	clear(s.tags.sent)
	s.tags.mu.Unlock()
	if err := s.db.setJSONOption(tagsOption, s.tags.list()); err != nil {
		oops(w, err)
		return
	}
	s.log(a, "role_tag", "%s: %s", in.Role, in.Tag.Text)
	reply(w, map[string]bool{"ok": true})
}
