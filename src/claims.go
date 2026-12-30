package main

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Claimed and permanently loaded chunks of the whole server. They are read from files of the mods FTB Chunks
// (with FTB Teams) and Open Parties and Claims, and from the list of forced chunks that the game keeps for every
// dimension. The files are read by the meaning of names in them and not by one exact form, because the
// form is different in versions of the mods.

type claimTeam struct {
	Key     string         `json:"key"`
	Name    string         `json:"name"`
	Colour  string         `json:"colour,omitempty"`
	Kind    string         `json:"kind"` // ftb, opac, game or mod
	Members []string       `json:"members,omitempty"`
	Claimed int            `json:"claimed"`
	Loaded  int            `json:"loaded"`
	Most    int            `json:"most,omitempty"` // how many it may claim
	MostOn  int            `json:"mostOn,omitempty"`
	Dims    map[string]int `json:"dims"`
	At      map[string]any `json:"at"` // some place in each dimension
}

type claimPlace struct {
	Dim  string
	X, Z int
}

type claimMark struct {
	team   int
	loaded bool
	own    bool // the mod that keeps claims loads it
}

type claimBook struct {
	teams []*claimTeam
	marks map[claimPlace]*claimMark
	names map[string]string // of players by their number
}

var (
	teamForm = regexp.MustCompile(`^[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}$`)
	hexForm  = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

func plainUUID(s string) string { return strings.ReplaceAll(strings.ToLower(s), "-", "") }

func isNumber(v any) bool {
	switch v.(type) {
	case int8, int16, int32, int64, float32, float64:
		return true
	}
	return false
}

// yes tells whether a mark is set. A time when something was switched on counts too.
func yes(v any) bool {
	if s, ok := v.(string); ok {
		return s == "true"
	}
	return isNumber(v) && asInt(v) > 0
}

// eachChunk finds places of chunks in data of a mod. Names of dimensions and marks of loading are valid for all
// that is inside.
func eachChunk(v any, dim string, loaded bool, deep int, use func(dim string, x, z int, loaded bool)) {
	if deep > 12 {
		return
	}
	switch x := v.(type) {
	case []any:
		for _, y := range x {
			eachChunk(y, dim, loaded, deep+1, use)
		}
	case map[string]any:
		for _, m := range []any{x, x["state"]} {
			if c, ok := m.(compound); ok {
				for _, k := range []string{"force_loaded", "forceloaded", "forceload", "forceLoaded", "forceloadable"} {
					if w, has := c[k]; has {
						loaded = yes(w)
						break
					}
				}
			}
		}
		if d := cmp.Or(asText(x["dimension"]), asText(x["dim"])); thingForm.MatchString(d) {
			dim = d
		}
		if isNumber(x["x"]) && isNumber(x["z"]) {
			if dim != "" {
				use(dim, int(asInt(x["x"])), int(asInt(x["z"])), loaded)
			}
			return
		}
		for _, k := range slices.Sorted(maps.Keys(x)) {
			switch x[k].(type) {
			case []any, compound:
				d := dim
				if strings.Contains(k, ":") && thingForm.MatchString(k) {
					d = k
				}
				eachChunk(x[k], d, loaded, deep+1, use)
			}
		}
	}
}

func (b *claimBook) team(t *claimTeam) int {
	if i := slices.IndexFunc(b.teams, func(x *claimTeam) bool { return x.Key == t.Key }); i >= 0 {
		return i
	}
	t.Dims, t.At = map[string]int{}, map[string]any{}
	b.teams = append(b.teams, t)
	return len(b.teams) - 1
}

func (b *claimBook) put(team int, p claimPlace, loaded bool) {
	if m := b.marks[p]; m != nil { // who claimed it stays, a loader only adds that it is loaded
		m.loaded = m.loaded || loaded
		return
	}
	b.marks[p] = &claimMark{team, loaded, loaded}
}

/* ---- FTB Chunks and FTB Teams ---- */

type ftbTeam struct {
	name, colour string
	members      []string
}

func readLooseSNBT(p string) compound {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	v, _, err := parseLooseSNBT(string(b))
	c, _ := v.(compound)
	if err != nil {
		return nil
	}
	return c
}

func (b *claimBook) ftbTeams(world string) map[string]ftbTeam {
	out := map[string]ftbTeam{}
	filepath.WalkDir(filepath.Join(world, "ftbteams"), func(p string, d os.DirEntry, err error) error {
		id := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if err != nil || d.IsDir() || !teamForm.MatchString(id) {
			return nil
		}
		c := readLooseSNBT(p)
		if c == nil {
			return nil
		}
		props, _ := c["properties"].(compound)
		t := ftbTeam{colour: asText(props["ftbteams:color"])}
		player := cmp.Or(asText(c["player_name"]), b.names[plainUUID(id)])
		t.name = cmp.Or(asText(props["ftbteams:display_name"]), player)
		if filepath.Base(filepath.Dir(p)) == "player" && player != "" {
			t.name = player
			if b.names[plainUUID(id)] == "" {
				b.names[plainUUID(id)] = player
			}
		}
		ranks, _ := c["ranks"].(compound)
		for id, rank := range ranks {
			if r := asText(rank); r == "owner" || r == "officer" || r == "member" {
				t.members = append(t.members, plainUUID(id))
			}
		}
		out[plainUUID(id)] = t
		return nil
	})
	return out
}

func (b *claimBook) ftbChunks(world string) {
	files, _ := filepath.Glob(filepath.Join(world, "ftbchunks", "*.json5")) // since Minecraft 26.1
	old, _ := filepath.Glob(filepath.Join(world, "ftbchunks", "*.snbt"))
	for _, f := range old {
		if !slices.Contains(files, strings.TrimSuffix(f, ".snbt")+".json5") {
			files = append(files, f)
		}
	}
	var teams map[string]ftbTeam
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		c := readLooseSNBT(f)
		if c == nil || !teamForm.MatchString(id) {
			continue
		}
		if teams == nil {
			teams = b.ftbTeams(world)
		}
		who := teams[plainUUID(id)]
		t := &claimTeam{Key: "ftb:" + plainUUID(id), Kind: "ftb", Name: cmp.Or(who.name, b.names[plainUUID(id)], id[:8]), Most: int(asInt(c["max_claim_chunks"]) + asInt(c["extra_claim_chunks"])), MostOn: int(asInt(c["max_force_load_chunks"]) + asInt(c["extra_force_load_chunks"]))}
		if hexForm.MatchString(who.colour) {
			t.Colour = who.colour
		}
		for _, m := range who.members {
			if n := b.names[m]; n != "" && n != t.Name {
				t.Members = append(t.Members, n)
			}
		}
		slices.Sort(t.Members)
		n := -1
		eachChunk(c["chunks"], "", false, 0, func(dim string, x, z int, loaded bool) {
			if n < 0 {
				n = b.team(t)
			}
			b.put(n, claimPlace{dim, x, z}, loaded)
		})
	}
}

/* ---- Open Parties and Claims ---- */

func (b *claimBook) openClaims(world string) {
	files, _ := filepath.Glob(filepath.Join(world, "data", "openpartiesandclaims", "player-claims", "*.nbt"))
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".nbt")
		c, err := readNBTFile(f)
		if err != nil {
			continue
		}
		t := &claimTeam{Key: "opac:" + plainUUID(id), Kind: "opac", Name: cmp.Or(asText(c["username"]), b.names[plainUUID(id)], shorten(id, 9))}
		n := -1
		eachChunk(c, "", false, 0, func(dim string, x, z int, loaded bool) {
			if n < 0 {
				n = b.team(t)
			}
			b.put(n, claimPlace{dim, x, z}, loaded)
		})
	}
}

/* ---- chunks that the game keeps loaded ---- */

// placeOf reads the place of a chunk from one number.
func placeOf(n int64) (x, z int) { return int(int32(n)), int(int32(n >> 32)) }

// numbersOf reads a list of numbers. The game writes them as an array of its own kind.
func numbersOf(v any) (out []int64) {
	switch l := v.(type) {
	case []uint64:
		for _, n := range l {
			out = append(out, int64(n))
		}
	case []int32:
		for _, n := range l {
			out = append(out, int64(n))
		}
	case []any:
		for _, n := range l {
			out = append(out, asInt(n))
		}
	}
	return
}

func (b *claimBook) forced(dim, dir string) {
	c, err := readNBTFile(filepath.Join(dir, "data", "chunks.dat"))
	if err != nil {
		return
	}
	data, _ := c["data"].(compound)
	put := func(mod string, x, z int) {
		t := &claimTeam{Key: "game", Kind: "game", Name: "Minecraft"}
		if mod != "" {
			t = &claimTeam{Key: "mod:" + mod, Kind: "mod", Name: mod}
		}
		if m := b.marks[claimPlace{dim, x, z}]; m != nil {
			m.loaded = true
			return
		}
		b.put(b.team(t), claimPlace{dim, x, z}, true)
	}
	for _, n := range numbersOf(data["Forced"]) {
		x, z := placeOf(n)
		put("", x, z)
	}
	if l, ok := data["tickets"].([]any); ok { // since 1.21.5
		for _, v := range l {
			m, _ := v.(compound)
			_, kind := spaced(asText(m["type"]))
			if p := numbersOf(m["chunk_pos"]); len(p) == 2 && !slices.Contains([]string{"player_loading", "player_simulation", "portal", "ender_pearl", "dragon", "start", "player_spawn", "unknown"}, kind) {
				mod, _ := spaced(asText(m["type"]))
				if mod == "minecraft" {
					mod = ""
				}
				put(mod, int(p[0]), int(p[1]))
			}
		}
	}
	// Loaders of mods: a list with the name of the mod and with chunks inside, the names of lists differ.
	var walk func(v any, mod string, deep int)
	walk = func(v any, mod string, deep int) {
		if deep > 8 {
			return
		}
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				walk(y, mod, deep+1)
			}
		case compound:
			for _, k := range []string{"Mod", "Controller", "controller", "mod", "Owner"} {
				if s := asText(x[k]); s != "" {
					mod, _, _ = strings.Cut(s, ":")
					break
				}
			}
			for _, k := range []string{"Chunk", "chunk"} {
				if n, ok := x[k].(int64); ok && mod != "" {
					cx, cz := placeOf(n)
					put(mod, cx, cz)
				}
			}
			for _, k := range slices.Sorted(maps.Keys(x)) {
				if k != "Forced" && k != "tickets" {
					walk(x[k], mod, deep+1)
				}
			}
		}
	}
	walk(data, "", 0)
}

/* ---- together ---- */

func readClaims(play, world string) *claimBook {
	b := &claimBook{marks: map[claimPlace]*claimMark{}, names: map[string]string{}}
	var l []struct{ Name, UUID string }
	if t, err := os.ReadFile(filepath.Join(play, "usercache.json")); err == nil && json.Unmarshal(t, &l) == nil {
		for _, x := range l {
			b.names[plainUUID(x.UUID)] = x.Name
		}
	}
	b.ftbChunks(world)
	b.openClaims(world)
	dims := dimensionDirs(world)
	for _, dim := range slices.Sorted(maps.Keys(dims)) {
		b.forced(dim, dims[dim])
	}
	for p, m := range b.marks {
		t := b.teams[m.team]
		if t.Kind == "ftb" || t.Kind == "opac" {
			t.Claimed++
		}
		if m.loaded {
			t.Loaded++
		}
		t.Dims[p.Dim]++
	}
	return b
}

func (s *server) getClaims(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	world, err := g.worldDir()
	if err != nil {
		oops(w, err)
		return
	}
	g.freshen()
	b := readClaims(s.cfg.playDir(g.id), world)
	places := slices.SortedFunc(maps.Keys(b.marks), func(a, b claimPlace) int {
		return cmp.Or(strings.Compare(a.Dim, b.Dim), a.X-b.X, a.Z-b.Z)
	})
	dims := map[string][][4]int{}
	for _, p := range places {
		m := b.marks[p]
		on := 0
		if m.loaded {
			on = 1
		}
		dims[p.Dim] = append(dims[p.Dim], [4]int{p.X, p.Z, m.team, on})
		if t := b.teams[m.team]; t.At[p.Dim] == nil {
			t.At[p.Dim] = [2]int{p.X*16 + 8, p.Z*16 + 8}
		}
	}
	around := 0
	if c, err := s.cfg.gameConfig(g.id); err == nil {
		view, _ := strconv.Atoi(cmp.Or(c.get("view-distance"), "10"))
		around, _ = strconv.Atoi(cmp.Or(c.get("simulation-distance"), "10"))
		around = min(view, around)
	}
	reply(w, map[string]any{"teams": append([]*claimTeam{}, b.teams...), "dims": dims, "around": around, "names": b.claimNames(g), "ftb": hasFTBChunks(world), "most": maxClaimEdit})
}
