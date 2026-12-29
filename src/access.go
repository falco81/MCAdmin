package main

import (
	"cmp"
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Lists of the game itself: operators and the whitelist. The running game keeps them in memory, so it is told
// by its own commands. Files are changed only while it stands.

type accessEntry struct {
	UUID   string `json:"uuid"`
	Name   string `json:"name"`
	Level  int    `json:"level,omitempty"`
	Bypass *bool  `json:"bypassesPlayerLimit,omitempty"`
}

type accessLists struct {
	Ops     []accessEntry `json:"ops"`
	White   []accessEntry `json:"white"`
	On      bool          `json:"on"`      // the whitelist is used
	Enforce bool          `json:"enforce"` // who is not on it is disconnected
	Level   int           `json:"level"`   // of new operators
	Ready   bool          `json:"ready"`
	Online  bool          `json:"online"`
	Checked bool          `json:"verified"` // Mojang checks names
}

// Spaces, quotes and selectors like @a would change the meaning of a command.
var accessName = regexp.MustCompile(`^[^\s"'\\@\x00-\x1f\x7f][^\s"'\\\x00-\x1f\x7f]{0,31}$`)

func (g *Game) accessFile(kind string) string {
	return filepath.Join(g.srv.cfg.playDir(g.id), map[string]string{"op": "ops.json", "white": "whitelist.json"}[kind])
}

func readAccess(file string) ([]accessEntry, error) {
	list := []accessEntry{}
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) || err == nil && strings.TrimSpace(string(b)) == "" {
		return list, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if list == nil {
		list = []accessEntry{}
	}
	return list, err
}

func onList(list []accessEntry, name string) int {
	return slices.IndexFunc(list, func(e accessEntry) bool { return strings.EqualFold(e.Name, name) })
}

func (g *Game) opLevel() int {
	if c, err := g.srv.cfg.gameConfig(g.id); err == nil {
		if n, err := strconv.Atoi(c.get("op-permission-level")); err == nil && n >= 1 && n <= 4 {
			return n
		}
	}
	return 4
}

func (g *Game) access() accessLists {
	v := accessLists{Level: g.opLevel(), Ready: g.isReady(), Online: g.online(), Checked: g.verified()}
	var err error
	if v.Ops, err = readAccess(g.accessFile("op")); err != nil {
		log.Printf("%s: operators: %v", g.id, err)
	}
	if v.White, err = readAccess(g.accessFile("white")); err != nil {
		log.Printf("%s: whitelist: %v", g.id, err)
	}
	for _, l := range [][]accessEntry{v.Ops, v.White} {
		slices.SortFunc(l, func(a, b accessEntry) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	}
	if c, err := g.srv.cfg.gameConfig(g.id); err == nil {
		v.On, v.Enforce = c.get("white-list") == "true", c.get("enforce-whitelist") == "true"
	}
	return v
}

func (s *server) getAccess(w http.ResponseWriter, r *http.Request, _ *Admin) {
	v := map[string]accessLists{}
	for _, g := range s.allGames() {
		v[g.id] = g.access()
	}
	reply(w, v)
}

func withDashes(id string) string {
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
}

// offlineID is how a server that does not verify names counts the number of a player.
func offlineID(name string) string {
	b := md5.Sum([]byte("OfflinePlayer:" + name))
	b[6], b[8] = b[6]&0x0f|0x30, b[8]&0x3f|0x80
	const digits = "0123456789abcdef"
	t := make([]byte, 0, 32)
	for _, x := range b {
		t = append(t, digits[x>>4], digits[x&15])
	}
	return withDashes(string(t))
}

// whoIs finds the number of a player: who has been here is known, others are asked for at Mojang.
func (g *Game) whoIs(ctx context.Context, name string) (accessEntry, error) {
	var list []accessEntry
	if b, err := os.ReadFile(filepath.Join(g.srv.cfg.playDir(g.id), "usercache.json")); err == nil {
		json.Unmarshal(b, &list)
	}
	if i := onList(list, name); i >= 0 && uuidForm.MatchString(strings.ToLower(list[i].UUID)) {
		return accessEntry{UUID: strings.ToLower(list[i].UUID), Name: list[i].Name}, nil
	}
	if !g.verified() {
		return accessEntry{UUID: offlineID(name), Name: name}, nil
	}
	var v struct{ ID, Name string }
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := g.srv.fetchJSON(ctx, http.MethodGet, "https://api.mojang.com/users/profiles/minecraft/"+url.PathEscape(name), nil, &v); err != nil || len(v.ID) != 32 || v.Name == "" {
		log.Printf("%s: player %s: %v", g.id, name, err)
		if u := (*updateError)(nil); errors.As(err, &u) && u.code == "source_unreachable" && !strings.Contains(u.detail, "404") {
			return accessEntry{}, err
		}
		return accessEntry{}, &refusal{"access_unknown", name}
	}
	return accessEntry{UUID: withDashes(strings.ToLower(v.ID)), Name: v.Name}, nil
}

// setAccess puts a player on a list or takes them off.
func (g *Game) setAccess(ctx context.Context, kind, name string, on bool, level int) error {
	g.accessMu.Lock()
	defer g.accessMu.Unlock()
	file := g.accessFile(kind)
	list, err := readAccess(file)
	if err != nil {
		return err
	}
	i := onList(list, name)
	if i >= 0 {
		name = list[i].Name
	}
	if g.online() {
		if !g.isReady() {
			return &refusal{"access_starting", ""}
		}
		if level != 0 && level != g.opLevel() { // the game has no command for it
			return &refusal{"access_level_running", ""}
		}
		if on == (i >= 0) {
			return nil
		}
		command := map[string]string{"op true": "op ", "op false": "deop ", "white true": "whitelist add ", "white false": "whitelist remove "}[kind+" "+strconv.FormatBool(on)]
		if err := g.console(command + name); err != nil {
			return err
		}
		for range 40 { // the game writes the file, a new name is looked up first
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
			if list, err := readAccess(file); err == nil && on == (onList(list, name) >= 0) {
				return nil
			}
		}
		return &refusal{"access_unknown", name}
	}
	switch {
	case !on && i < 0:
		return nil
	case !on:
		list = slices.Delete(list, i, i+1)
	case i < 0:
		e, err := g.whoIs(ctx, name)
		if err != nil {
			return err
		}
		if kind == "op" {
			e.Level, e.Bypass = cmp.Or(level, g.opLevel()), new(bool)
		}
		list = append(list, e)
	case level != 0:
		list[i].Level = level
	default:
		return nil
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(file, strings.NewReader(string(b)+"\n"))
}

func (s *server) postAccess(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Server, Kind, Name string
		On                 bool
		Level              int
	}
	if !readJSON(w, r, &in) {
		return
	}
	g := s.game(in.Server)
	if g == nil || in.Kind != "op" && in.Kind != "white" || in.Level < 0 || in.Level > 4 || in.Kind == "white" && in.Level != 0 {
		fail(w, http.StatusBadRequest, "bad_value")
		return
	}
	if in.Name = strings.TrimSpace(in.Name); !accessName.MatchString(in.Name) {
		fail(w, http.StatusBadRequest, "access_name")
		return
	}
	if err := g.setAccess(r.Context(), in.Kind, in.Name, in.On, in.Level); err != nil {
		gameFail(w, err)
		return
	}
	s.log(a, "access", "%s: %s %s %s", g.info().Name, map[string]string{"op": "operator", "white": "whitelist"}[in.Kind], map[bool]string{true: "+", false: "-"}[in.On], in.Name)
	reply(w, g.access())
}
