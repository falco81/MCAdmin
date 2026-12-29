package main

import (
	"archive/zip"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Worlds of one instance: the current one is a directory of the game, copies and named saves are archives.

var (
	worldName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._()'-]{0,99}\.zip$`)
	levelForm = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._()'-]{0,60}$`)
)

const (
	autoFolder = "copies" // below worlds/, copies made on their own
	saveFolder = "saves"  // below worlds/, states saved under a name, nothing deletes them
	maxWorld   = 32 << 30
)

type worldHead struct {
	Version string `json:"version"`
	Name    string `json:"name"`
	Seed    string `json:"seed"`
	Mode    int    `json:"mode"` // difficulty
	Hard    bool   `json:"hard"`
	Days    int64  `json:"days"`

	SpawnX, SpawnY, SpawnZ int  `json:"-"`
	Rain, Thunder          bool `json:"-"`
}

func levelHead(c compound) *worldHead {
	d := dig(c, "Data")
	h := &worldHead{Version: asText(dig(d, "Version", "Name")), Name: asText(dig(d, "LevelName")), Mode: int(asInt(dig(d, "Difficulty"))), Hard: asInt(dig(d, "hardcore")) != 0,
		Days: asInt(dig(d, "DayTime")) / 24000, Rain: asInt(dig(d, "raining")) != 0, Thunder: asInt(dig(d, "thundering")) != 0,
		SpawnX: int(asInt(dig(d, "SpawnX"))), SpawnY: int(asInt(dig(d, "SpawnY"))), SpawnZ: int(asInt(dig(d, "SpawnZ")))}
	if m, ok := dig(d, "difficulty_settings").(compound); ok {
		h.Mode, h.Hard = max(0, slices.Index(difficulties, asText(m["difficulty"]))), asInt(m["hardcore"]) != 0
	}
	if p, ok := dig(d, "spawn", "pos").([]int32); ok && len(p) == 3 { // since 1.21.9
		h.SpawnX, h.SpawnY, h.SpawnZ = int(p[0]), int(p[1]), int(p[2])
	}
	for _, v := range []any{dig(d, "WorldGenSettings", "seed"), dig(d, "RandomSeed")} {
		if v != nil {
			h.Seed = strconv.FormatInt(asInt(v), 10)
			break
		}
	}
	return h
}

func levelName(c *gameConfig) string {
	n := strings.TrimSpace(c.get("level-name"))
	if n == "" || !filepath.IsLocal(n) || strings.ContainsAny(n, `/\`) {
		return "world"
	}
	return n
}

// worldFileName names the current world for backups.
func worldFileName(c *gameConfig) string { return levelName(c) }

func (g *Game) worldDir() (string, error) {
	c, err := g.srv.cfg.gameConfig(g.id)
	if os.IsNotExist(err) {
		c, err = &gameConfig{}, nil
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(g.srv.cfg.playDir(g.id), levelName(c)), nil
}

func (g *Game) worldPath(name, folder string) (string, bool) {
	if !worldName.MatchString(name) || strings.Contains(name, "..") || folder == "" {
		return "", false
	}
	return filepath.Join(g.srv.cfg.worldsDir(g.id), folder, name), true
}

func worldFolder(auto, saved bool) string {
	switch {
	case auto:
		return autoFolder
	case saved:
		return saveFolder
	}
	return ""
}

// saveWorld makes the running game write everything to the disk.
func (g *Game) saveWorld(ctx context.Context) error {
	if !g.isReady() {
		return nil
	}
	_, err := g.ask(ctx, "save")
	if errors.Is(err, errNoBridge) {
		if err = g.console("save-all"); err == nil {
			time.Sleep(5 * time.Second)
		}
	}
	return err
}

// still keeps the game from writing into the world until the returned function is called.
func (g *Game) still(ctx context.Context) (func(), error) {
	if !g.isReady() {
		return func() {}, nil
	}
	if _, err := g.ask(ctx, "freeze"); errors.Is(err, errNoBridge) {
		if err := g.console("save-off"); err != nil {
			return nil, err
		}
		g.console("save-all")
		time.Sleep(5 * time.Second)
		return func() { g.console("save-on") }, nil
	} else if err != nil {
		g.console("save-on")
		return nil, err
	}
	return func() {
		if _, err := g.ask(context.WithoutCancel(ctx), "thaw"); err != nil {
			g.console("save-on")
		}
	}, nil
}

// packDir writes a directory into an archive. Region files are compressed already, so the lightest level is enough.
func packDir(ctx context.Context, dir, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(to), ".mcadmin-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	z := zip.NewWriter(f)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || !d.Type().IsRegular() || d.Name() == "session.lock" {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		in, err := os.Open(p)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		defer in.Close()
		h := &zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Deflate, Modified: fi.ModTime()}
		out, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return err
	})
	if e := z.Close(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	os.Chmod(f.Name(), 0600)
	return os.Rename(f.Name(), to)
}

// unpackZip takes files below root out of an archive. want may rename or refuse them.
func unpackZip(ctx context.Context, z *zip.Reader, root, to string, limit int64, want func(string) (string, bool)) error {
	left := limit
	for _, f := range z.File {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name, ok := strings.CutPrefix(strings.ReplaceAll(f.Name, `\`, "/"), root)
		if !ok || name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if want != nil {
			if name, ok = want(name); !ok {
				continue
			}
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) || f.Mode()&os.ModeSymlink != 0 || !f.Mode().IsRegular() {
			return updateFail("pack_archive", fmt.Errorf("%q", f.Name))
		}
		if left -= int64(f.UncompressedSize64); left < 0 {
			return updateFail("pack_archive", errors.New("too large"))
		}
		p := filepath.Join(to, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return updateFail("pack_archive", err)
		}
		mode := os.FileMode(0644)
		if f.Mode()&0100 != 0 {
			mode = 0755
		}
		out, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err == nil {
			_, err = io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
			if e := out.Close(); err == nil {
				err = e
			}
		}
		in.Close()
		if err != nil {
			return updateFail("pack_archive", err)
		}
		os.Chtimes(p, f.Modified, f.Modified)
	}
	return nil
}

// worldRoot finds the folder with the world in an archive, its name ends with a slash or is empty.
func worldRoot(z *zip.Reader) (string, bool) {
	best, ok := "", false
	for _, f := range z.File {
		n := strings.ReplaceAll(f.Name, `\`, "/")
		if path.Base(n) == "level.dat" && (!ok || len(n) < len(best)+9) {
			best, ok = strings.TrimSuffix(n, "level.dat"), true
		}
	}
	return best, ok
}

// headIn reads the world in an archive and checks that the archive is complete.
func headIn(p string) (*worldHead, error) {
	bad := &refusal{"bad_world", ""}
	z, err := zip.OpenReader(p)
	if err != nil {
		return nil, bad
	}
	defer z.Close()
	root, ok := worldRoot(&z.Reader)
	if !ok {
		return nil, bad
	}
	tmp, err := os.MkdirTemp("", "mcadmin-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	if err := unpackZip(context.Background(), &z.Reader, root, tmp, 256<<20, func(n string) (string, bool) { return n, n == "level.dat" }); err != nil {
		return nil, bad
	}
	c, err := readNBTFile(filepath.Join(tmp, "level.dat"))
	if err != nil {
		return nil, bad
	}
	return levelHead(c), nil
}

// copyWorld packs the current world into an archive.
func (g *Game) copyWorld(ctx context.Context, to string) error {
	dir, err := g.worldDir()
	if err != nil {
		return err
	}
	thaw, err := g.still(ctx)
	if err != nil {
		return err
	}
	defer thaw()
	if !isFile(filepath.Join(dir, "level.dat")) {
		return &refusal{"no_world", ""}
	}
	return packDir(ctx, dir, to)
}

// keepCopy puts the current world among the copies before something replaces it.
func (g *Game) keepCopy(ctx context.Context, why string) error {
	dir, err := g.worldDir()
	if err != nil {
		return err
	}
	if !isFile(filepath.Join(dir, "level.dat")) {
		return nil
	}
	stem := filepath.Base(dir)
	if !levelForm.MatchString(stem) {
		stem = "world"
	}
	return g.copyWorld(ctx, filepath.Join(g.srv.cfg.worldsDir(g.id), autoFolder, stem+"-"+time.Now().Format("20060102-150405")+why+".zip"))
}

// snapshots makes copies of the world at regular times.
func (g *Game) snapshots(ctx context.Context, now time.Time) {
	n := g.info()
	if n.Every <= 0 || now.Sub(n.Snapshot) < time.Duration(n.Every)*time.Hour || !g.isReady() {
		return
	}
	free, err := g.hold("snapshot")
	if err != nil {
		return
	}
	defer free()
	if err := g.change(func(n *instance) { n.Snapshot = now.UTC() }); err != nil {
		log.Printf("%s: %v", g.id, err)
		return
	}
	if err := g.keepCopy(ctx, ""); err != nil {
		log.Printf("%s: the copy of the world was not made: %v", g.id, err)
		return
	}
	g.thinCopies(n.Keep)
}

var copyName = regexp.MustCompile(`-\d{8}-\d{6}(-new|-load|-delete|-upgrade)?\.zip$`)

func (g *Game) thinCopies(keep int) {
	d := filepath.Join(g.srv.cfg.worldsDir(g.id), autoFolder)
	es, _ := os.ReadDir(d)
	names := []string{}
	for _, e := range es {
		if copyName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	slices.SortFunc(names, func(a, b string) int { return modTime(filepath.Join(d, b)).Compare(modTime(filepath.Join(d, a))) })
	for _, n := range names[min(len(names), max(1, keep)):] {
		os.Remove(filepath.Join(d, n))
	}
}

/* ---- new worlds ---- */

// newWorld says how the game should make a world.
type newWorld struct {
	Name     string            `json:"name"`
	Type     string            `json:"type"`     // minecraft:normal and others, also those of mods
	Mode     int               `json:"mode"`     // difficulty: 0 peaceful to 3 hard
	GameMode int               `json:"gamemode"` // 0 survival, 1 creative, 2 adventure
	Hard     bool              `json:"hard"`     // one life only
	Bare     bool              `json:"bare"`     // without villages and other structures
	Seed     string            `json:"seed"`     // empty for random
	Start    map[string]string `json:"start"`    // rules of the game set right after the first start
}

const maxWorlds = 40

var worldTypes = []string{"minecraft:normal", "minecraft:flat", "minecraft:large_biomes", "minecraft:amplified", "minecraft:single_biome_surface"}

func (n *newWorld) valid() error {
	if n.Type == "" {
		n.Type = worldTypes[0]
	}
	if !thingForm.MatchString(n.Type) || n.Mode < 0 || n.Mode > 3 || n.GameMode < 0 || n.GameMode > 2 || utf8.RuneCountInString(n.Seed) > 100 || cleanText(n.Seed) != n.Seed ||
		n.Name != "" && !levelForm.MatchString(n.Name) || strings.Contains(n.Name, "..") || len(n.Start) > 80 {
		return &refusal{"bad_value", ""}
	}
	for k, v := range n.Start {
		if !ruleForm.MatchString(k) || !ruleValue.MatchString(v) {
			return &refusal{"bad_value", ""}
		}
	}
	return nil
}

// write puts the wish into the configuration of the game.
func (n *newWorld) write(c *gameConfig) {
	name := n.Name
	if name == "" {
		name = "world"
	}
	c.set("level-name", name)
	c.set("level-type", n.Type)
	c.set("level-seed", n.Seed)
	c.set("difficulty", difficulties[n.Mode])
	c.set("gamemode", gameModes[n.GameMode])
	c.set("hardcore", strconv.FormatBool(n.Hard))
	c.set("generate-structures", strconv.FormatBool(!n.Bare))
}

func (n newWorld) label() string {
	parts := []string{}
	if n.Type != "" && n.Type != worldTypes[0] {
		parts = append(parts, strings.ReplaceAll(strings.TrimPrefix(n.Type, "minecraft:"), "_", " "))
	}
	if n.Hard {
		parts = append(parts, "hardcore")
	}
	if n.Seed != "" {
		parts = append(parts, "seed "+n.Seed)
	}
	return strings.Join(parts, ", ")
}

// replaceWorld begins a new world. The old one stays among the copies.
func (g *Game) replaceWorld(ctx context.Context, n newWorld, by string) error {
	if err := n.valid(); err != nil {
		return err
	}
	free, err := g.hold("new")
	if err != nil {
		return err
	}
	defer free()
	cfg, ran := g.srv.cfg, g.online()
	if err := g.keepCopy(ctx, "-new"); err != nil {
		return err
	}
	if ran {
		if err := g.stop(ctx); err != nil {
			return err
		}
	}
	old, err := g.worldDir()
	if err != nil {
		return err
	}
	g.confMu.Lock()
	c, err := cfg.gameConfig(g.id)
	if err == nil {
		if n.Name == "" {
			n.Name = levelName(c)
		}
		n.write(c)
		err = cfg.saveGameConfig(g.id, c)
	}
	g.confMu.Unlock()
	if err != nil {
		return err
	}
	// The safe copy exists now. The game makes a world only when its directory is not there.
	for _, d := range []string{old, filepath.Join(cfg.playDir(g.id), n.Name)} {
		if isFile(filepath.Join(d, "level.dat")) {
			if err := os.RemoveAll(d); err != nil {
				return err
			}
		}
	}
	g.maps.forget()
	g.srv.db.setJSONOption("wish:"+g.id, n)
	g.srv.db.setJSONOption("start:"+g.id, n.Start)
	g.thinCopies(max(g.info().Keep, 5))
	log.Printf("%s: a new world begins (%s) %s", g.id, by, n.label())
	g.auto.mu.Lock()
	g.auto.fresh = true
	g.auto.mu.Unlock()
	if ran || by == "plan" {
		return g.start(ctx)
	}
	return nil
}

// nextWorld is the place in the list of the world that the plan makes next.
func (g *Game) nextWorld(set *gameRules) int {
	turn := 0
	g.srv.db.jsonOption("turn:"+g.id, &turn)
	return followingWorld(set, turn)
}

func followingWorld(set *gameRules, i int) int {
	if len(set.Worlds) == 0 {
		return 0
	}
	if set.Order == "random" {
		return int(time.Now().UnixNano()/1000) % len(set.Worlds)
	}
	return (i%len(set.Worlds) + len(set.Worlds)) % len(set.Worlds)
}

func (g *Game) beginWorld(ctx context.Context, set *gameRules, i int, by string) error {
	if i < 0 || i >= len(set.Worlds) {
		return &refusal{"bad_value", ""}
	}
	if err := g.replaceWorld(ctx, set.Worlds[i], by); err != nil {
		return err
	}
	return g.srv.db.setJSONOption("turn:"+g.id, i+1)
}

// wake sets the rules of the game that a new world begins with.
func (g *Game) wake() {
	ctx, cancel := context.WithTimeout(g.srv.ctx, 5*time.Minute)
	defer cancel()
	start := map[string]string{}
	g.srv.db.jsonOption("start:"+g.id, &start)
	if len(start) == 0 {
		return
	}
	for g.now() == nil && ctx.Err() == nil && !g.info().Plain { // the world can be controlled a moment after it is ready
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	for k, v := range start {
		_, err := g.ask(ctx, "prop", k, v)
		if errors.Is(err, errNoBridge) { // only the console works in this instance
			err = g.console("gamerule " + k + " " + v)
		}
		if errors.Is(err, errOffline) {
			return // the rest waits for the next start
		}
		if err != nil {
			log.Printf("%s: %s: %v", g.id, k, err) // a rule that this version does not have
		}
	}
	g.srv.db.setJSONOption("start:"+g.id, nil)
}

// saveNamed keeps the world among the named saves, where nothing deletes it.
func (g *Game) saveNamed(ctx context.Context, at time.Time) error {
	dir, err := g.worldDir()
	if err != nil || !isFile(filepath.Join(dir, "level.dat")) {
		return err
	}
	stem := "world"
	if levelForm.MatchString(filepath.Base(dir)) {
		stem = filepath.Base(dir)
	}
	stem += " " + at.Format("2006-01-02")
	to, _ := g.worldPath(stem+".zip", saveFolder)
	if isFile(to) {
		to, _ = g.worldPath(stem+" "+at.Format("1504")+".zip", saveFolder)
	}
	return g.copyWorld(ctx, to)
}

/* ---- the web interface ---- */

type worldInfo struct {
	File    string     `json:"file"`
	Auto    bool       `json:"auto"`
	Saved   bool       `json:"saved"`
	Current bool       `json:"current"`
	Size    int64      `json:"size"`
	Time    time.Time  `json:"time"`
	Head    *worldHead `json:"head"` // nil for a damaged file, only of the current world
}

func treeSize(dir string) (n int64) {
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func (s *server) getWorlds(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	out := []worldInfo{}
	dir, err := g.worldDir()
	if err != nil {
		oops(w, err)
		return
	}
	if c, err := readNBTFile(filepath.Join(dir, "level.dat")); err == nil {
		out = append(out, worldInfo{filepath.Base(dir), false, false, true, treeSize(dir), modTime(filepath.Join(dir, "level.dat")).UTC(), levelHead(c)})
	}
	for _, folder := range []string{saveFolder, autoFolder} {
		es, err := os.ReadDir(filepath.Join(s.cfg.worldsDir(g.id), folder))
		if err != nil && !os.IsNotExist(err) {
			oops(w, err)
			return
		}
		for _, e := range es {
			if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && worldName.MatchString(e.Name()) {
				out = append(out, worldInfo{e.Name(), folder == autoFolder, folder == saveFolder, false, fi.Size(), fi.ModTime().UTC(), nil})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b worldInfo) int {
		if a.Current != b.Current {
			return map[bool]int{true: -1, false: 1}[a.Current]
		}
		return b.Time.Compare(a.Time)
	})
	n := g.info()
	reply(w, map[string]any{"worlds": out, "every": n.Every, "keep": n.Keep, "next": g.nextWish(), "types": worldTypes})
}

// nextWish is a new world like the present one, a start for the form.
func (g *Game) nextWish() newWorld {
	next := newWorld{Type: worldTypes[0], Mode: 2}
	g.srv.db.jsonOption("wish:"+g.id, &next)
	if c, err := g.srv.cfg.gameConfig(g.id); err == nil {
		next.Name = levelName(c)
		if v := c.get("level-type"); thingForm.MatchString(v) {
			next.Type = v
		}
		if i := slices.Index(difficulties, c.get("difficulty")); i >= 0 {
			next.Mode = i
		}
		next.GameMode, next.Hard, next.Bare = max(0, slices.Index(gameModes, c.get("gamemode"))), c.get("hardcore") == "true", c.get("generate-structures") == "false"
	}
	if next.valid() != nil {
		next = newWorld{Name: "world", Type: worldTypes[0], Mode: 2}
	}
	return next
}

func (s *server) postWorlds(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, File, Name string
		Auto, Saved        bool
		Every, Keep        int
		New                newWorld
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	name := g.info().Name
	p, ok := g.worldPath(in.File, worldFolder(in.Auto, in.Saved))
	if !ok && slices.Contains([]string{"load", "delete", "rename"}, in.Action) {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	var err error
	switch in.Action {
	case "save":
		err = g.saveWorld(ctx)
	case "copy", "rename": // the current world, or an archive that is there already
		if in.Name == "" {
			in.Name = "world " + time.Now().Format("2006-01-02 150405")
		}
		to, ok := g.worldPath(strings.TrimSuffix(in.Name, ".zip")+".zip", saveFolder)
		if !ok {
			fail(w, http.StatusBadRequest, "bad_name")
			return
		}
		if isFile(to) {
			fail(w, http.StatusConflict, "world_exists")
			return
		}
		if in.Action == "rename" {
			if !isFile(p) {
				fail(w, http.StatusNotFound, "no_world")
				return
			}
			if err = os.MkdirAll(filepath.Dir(to), 0755); err == nil {
				err = os.Rename(p, to)
			}
			s.log(a, "world_rename", "%s: %s → %s", name, in.File, filepath.Base(to))
			break
		}
		s.log(a, "world_copy", "%s: %s", name, filepath.Base(to))
		err = g.copyWorld(ctx, to)
	case "load":
		if _, e := headIn(p); e != nil {
			fail(w, http.StatusConflict, "bad_world")
			return
		}
		s.log(a, "world_load", "%s: %s", name, in.File)
		err = g.loadWorld(ctx, p)
	case "new":
		if err = in.New.valid(); err == nil {
			s.log(a, "world_new", "%s: %s %s", name, in.New.Name, in.New.Seed)
			err = g.replaceWorld(ctx, in.New, a.Name)
		}
	case "delete":
		if e := os.Remove(p); e != nil {
			fail(w, http.StatusNotFound, "no_world")
			return
		}
		s.log(a, "world_delete", "%s: %s", name, in.File)
	case "plan":
		if in.Every < 0 || in.Every > 720 || in.Keep < 1 || in.Keep > 500 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		err = g.change(func(n *instance) { n.Every, n.Keep, n.Snapshot = in.Every, in.Keep, time.Now().UTC() })
		s.log(a, "world_plan", "%s: %d h, %d", name, in.Every, in.Keep)
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// loadWorld puts an archive in the place of the current world. The archive stays as it is.
func (g *Game) loadWorld(ctx context.Context, p string) error {
	free, err := g.hold("load")
	if err != nil {
		return err
	}
	defer free()
	z, err := zip.OpenReader(p)
	if err != nil {
		return &refusal{"bad_world", ""}
	}
	defer z.Close()
	root, ok := worldRoot(&z.Reader)
	if !ok {
		return &refusal{"bad_world", ""}
	}
	tmp, err := os.MkdirTemp(g.srv.cfg.serverDir(g.id), ".world-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := unpackZip(ctx, &z.Reader, root, tmp, 4*maxWorld, nil); err != nil {
		return err
	}
	ran := g.online()
	if err := g.keepCopy(ctx, "-load"); err != nil {
		return err
	}
	if ran {
		if err := g.stop(ctx); err != nil {
			return err
		}
	}
	to, err := g.worldDir()
	if err != nil {
		return err
	}
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	os.Chmod(tmp, 0755)
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	g.maps.forget()
	g.thinCopies(max(g.info().Keep, 5))
	if ran {
		return g.start(ctx)
	}
	return nil
}

func (s *server) downloadWorld(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	q := r.URL.Query()
	p, ok := g.worldPath(q.Get("file"), worldFolder(q.Get("auto") == "1", q.Get("saved") == "1"))
	if !ok {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		fail(w, http.StatusNotFound, "no_world")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		oops(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="world.zip"; filename*=UTF-8''`+urlEscape(q.Get("file")))
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

func (s *server) uploadWorld(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	name := r.URL.Query().Get("file")
	p, ok := g.worldPath(name, saveFolder)
	if !ok {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	if isFile(p) {
		fail(w, http.StatusConflict, "world_exists")
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		oops(w, err)
		return
	}
	tmp := p + ".upload"
	defer os.Remove(tmp)
	if err := writeFile(tmp, http.MaxBytesReader(w, r.Body, maxWorld)); err != nil {
		oops(w, err)
		return
	}
	if _, err := headIn(tmp); err != nil {
		fail(w, http.StatusBadRequest, "bad_world")
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		oops(w, err)
		return
	}
	s.log(a, "world_upload", "%s: %s", g.info().Name, name)
	reply(w, map[string]bool{"ok": true})
}
