package main

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Settings of the game in server.properties.

// gameSetting describes one setting. Its texts are in the web interface.
type gameSetting struct {
	Key     string   `json:"key"`
	Group   string   `json:"group"`
	Type    string   `json:"type"` // int, bool, text, choice
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
	Default string   `json:"default"`
	Choices []string `json:"choices,omitempty"`
	Live    bool     `json:"live"` // changed in the running game too
}

var gameSettings = []gameSetting{
	{Key: "max-players", Group: "server", Type: "int", Min: 1, Max: 10000, Default: "20"},
	{Key: "motd", Group: "server", Type: "text", Max: 500, Default: "A Minecraft Server"},
	{Key: "white-list", Group: "server", Type: "bool", Default: "false", Live: true},
	{Key: "enforce-whitelist", Group: "server", Type: "bool", Default: "false"},
	{Key: "online-mode", Group: "server", Type: "bool", Default: "true"},
	{Key: "enforce-secure-profile", Group: "server", Type: "bool", Default: "true"},
	{Key: "prevent-proxy-connections", Group: "server", Type: "bool", Default: "false"},
	{Key: "hide-online-players", Group: "server", Type: "bool", Default: "false"},
	{Key: "enable-status", Group: "server", Type: "bool", Default: "true"},
	{Key: "accepts-transfers", Group: "server", Type: "bool", Default: "false"},
	{Key: "log-ips", Group: "server", Type: "bool", Default: "true"},
	{Key: "player-idle-timeout", Group: "server", Type: "int", Min: 0, Max: 10000, Default: "0"},
	{Key: "resource-pack", Group: "server", Type: "text", Max: 500, Default: ""},
	{Key: "resource-pack-sha1", Group: "server", Type: "text", Max: 40, Default: ""},
	{Key: "require-resource-pack", Group: "server", Type: "bool", Default: "false"},
	{Key: "gamemode", Group: "play", Type: "choice", Default: "survival", Choices: gameModes, Live: true},
	{Key: "force-gamemode", Group: "play", Type: "bool", Default: "false"},
	{Key: "difficulty", Group: "play", Type: "choice", Default: "easy", Choices: difficulties, Live: true},
	{Key: "hardcore", Group: "play", Type: "bool", Default: "false"},
	{Key: "pvp", Group: "play", Type: "bool", Default: "true"},
	{Key: "allow-flight", Group: "play", Type: "bool", Default: "false"},
	{Key: "allow-nether", Group: "play", Type: "bool", Default: "true"},
	{Key: "spawn-monsters", Group: "play", Type: "bool", Default: "true"},
	{Key: "spawn-animals", Group: "play", Type: "bool", Default: "true"},
	{Key: "spawn-npcs", Group: "play", Type: "bool", Default: "true"},
	{Key: "generate-structures", Group: "play", Type: "bool", Default: "true"},
	{Key: "spawn-protection", Group: "play", Type: "int", Min: 0, Max: 29999984, Default: "16"},
	{Key: "max-world-size", Group: "play", Type: "int", Min: 1, Max: 29999984, Default: "29999984"},
	{Key: "enable-command-block", Group: "play", Type: "bool", Default: "false"},
	{Key: "op-permission-level", Group: "play", Type: "int", Min: 0, Max: 4, Default: "4"},
	{Key: "function-permission-level", Group: "play", Type: "int", Min: 1, Max: 4, Default: "2"},
	{Key: "view-distance", Group: "speed", Type: "int", Min: 3, Max: 32, Default: "10"},
	{Key: "simulation-distance", Group: "speed", Type: "int", Min: 3, Max: 32, Default: "10"},
	{Key: "entity-broadcast-range-percentage", Group: "speed", Type: "int", Min: 10, Max: 1000, Default: "100"},
	{Key: "max-tick-time", Group: "speed", Type: "int", Min: -1, Max: 1000000000, Default: "60000"},
	{Key: "network-compression-threshold", Group: "speed", Type: "int", Min: -1, Max: 100000, Default: "256"},
	{Key: "sync-chunk-writes", Group: "speed", Type: "bool", Default: "true"},
	{Key: "use-native-transport", Group: "speed", Type: "bool", Default: "true"},
	{Key: "rate-limit", Group: "speed", Type: "int", Min: 0, Max: 100000, Default: "0"},
	{Key: "region-file-compression", Group: "speed", Type: "choice", Default: "deflate", Choices: []string{"deflate", "none"}},
}

// ownSettings belong to MCAdmin or to a world, they are not among the others.
var ownSettings = []string{"server-port", "server-ip", "level-name", "level-seed", "level-type", "generator-settings", "enable-rcon", "rcon.port", "rcon.password", "broadcast-rcon-to-ops"}

func findSetting(key string) *gameSetting {
	i := slices.IndexFunc(gameSettings, func(s gameSetting) bool { return s.Key == key })
	if i < 0 {
		return nil
	}
	return &gameSettings[i]
}

func (s *gameSetting) check(v string) bool {
	n, err := strconv.Atoi(v)
	switch s.Type {
	case "int":
		return err == nil && n >= s.Min && n <= s.Max && strconv.Itoa(n) == v
	case "bool":
		return v == "true" || v == "false"
	case "choice":
		return slices.Contains(s.Choices, v)
	}
	return utf8.RuneCountInString(v) <= s.Max && !strings.ContainsAny(v, "\r")
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	c, err := s.cfg.gameConfig(g.id)
	if err != nil && !os.IsNotExist(err) {
		oops(w, err)
		return
	}
	if c == nil {
		c = &gameConfig{}
	}
	values, others := map[string]string{}, []string{}
	for _, l := range c.lines {
		k := lineKey(l)
		if k == "" || slices.Contains(ownSettings, k) {
			continue
		}
		if findSetting(k) != nil {
			values[k] = c.get(k)
		} else {
			others = append(others, l)
		}
	}
	reply(w, map[string]any{"settings": gameSettings, "values": values, "others": others, "port": s.cfg.Port})
}

func (s *server) postSettings(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct{ Key, Value string }
	if !readJSON(w, r, &in) {
		return
	}
	x := findSetting(in.Key)
	if x == nil || in.Value != "" && !x.check(in.Value) {
		fail(w, http.StatusBadRequest, "bad_value")
		return
	}
	g.confMu.Lock()
	c, err := s.cfg.gameConfig(g.id)
	if os.IsNotExist(err) {
		c, err = &gameConfig{}, nil
	}
	if err == nil {
		c.set(x.Key, in.Value)
		err = s.cfg.saveGameConfig(g.id, c)
	}
	g.confMu.Unlock()
	if err != nil {
		oops(w, err)
		return
	}
	s.log(a, "setting", "%s: %s = %s", g.info().Name, x.Key, in.Value)
	live := x.Live && g.controlled()
	if live {
		if in.Value == "" {
			in.Value = x.Default
		}
		if err := g.applyLive(r.Context(), x.Key, in.Value); err != nil {
			gameFail(w, err)
			return
		}
	}
	s.hub.markState()
	reply(w, map[string]bool{"ok": true, "live": live, "restart": !live && g.online()})
}

func (g *Game) applyLive(ctx context.Context, key, value string) error {
	var err error
	switch key {
	case "difficulty":
		_, err = g.ask(ctx, "mode", slices.Index(difficulties, value))
	case "gamemode":
		err = g.console("defaultgamemode " + value)
	case "white-list":
		err = g.console("whitelist " + map[string]string{"true": "on"}[value] + map[string]string{"false": "off"}[value])
	}
	return err
}
