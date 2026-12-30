package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type server struct {
	cfg   *Config
	db    *store
	hub   *Hub
	limit *throttle
	ctx   context.Context
	quiet bool   // a command that only works with the servers and does not watch them
	quit  func() // ends the service, systemd starts it again

	gamesMu sync.RWMutex
	games   map[string]*Game
	making  sync.Mutex // one server is made or removed at a time

	tags    tags
	roles   roleBook
	knownMu sync.RWMutex
	known   map[string]known
	places  map[string][]string // confirmed addresses of players with rights, see roles.go
	banMu   sync.Mutex
	bans    []Ban

	javaMu     sync.Mutex
	pictureMu  sync.Mutex
	namesMu    sync.Mutex
	namesAt    map[string]time.Time // when lists of names were asked for
	pictureJob pictureJob
	index      gameIndex
	ftb        ftbShelf
	jobs       jobs
	sync       modSync

	updates updates
	status  status
	backups backups
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// fail sends an error code that the web interface translates.
func fail(w http.ResponseWriter, status int, code string) { failDetail(w, status, code, "") }

func failDetail(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code, "detail": detail})
}

func oops(w http.ResponseWriter, err error) {
	if errors.Is(err, errOffline) {
		fail(w, http.StatusServiceUnavailable, "offline")
		return
	}
	log.Printf("request failed: %v", err)
	failDetail(w, http.StatusInternalServerError, "internal", err.Error())
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool { return readLarge(w, r, v, 1<<18) }

func readLarge(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

type gameHandler func(w http.ResponseWriter, r *http.Request, a *Admin, g *Game)

// on finds the game server of a request.
func (s *server) on(h gameHandler) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request, a *Admin) {
		g := s.game(r.PathValue("server"))
		if g == nil {
			fail(w, http.StatusNotFound, "no_server")
			return
		}
		h(w, r, a, g)
	})
}

func (s *server) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /api/login", s.login)
	m.HandleFunc("POST /api/logout", s.logout)
	m.HandleFunc("GET /api/me", s.auth(s.me))
	m.HandleFunc("GET /ws/events", s.auth(s.events))

	m.HandleFunc("GET /api/servers", s.auth(s.getServers))
	m.HandleFunc("POST /api/servers", s.auth(s.postServers))
	const at = "/api/server/{server}/"
	m.HandleFunc("POST "+at+"service", s.on(s.postService))
	m.HandleFunc("GET "+at+"console", s.on(s.getConsole))
	m.HandleFunc("POST "+at+"console", s.on(s.postConsole))
	m.HandleFunc("GET "+at+"log", s.on(s.getLog))
	m.HandleFunc("GET "+at+"chat", s.on(s.getChat))
	m.HandleFunc("POST "+at+"chat", s.on(s.postChat))
	m.HandleFunc("POST "+at+"action", s.on(s.postAction))
	m.HandleFunc("GET "+at+"world/{what}", s.on(s.getWorld))
	m.HandleFunc("GET "+at+"world/library", s.on(s.getLibrary))
	m.HandleFunc("GET "+at+"world/skin", s.on(s.getSkin))
	m.HandleFunc("GET "+at+"world/clothes/{name}", s.on(s.getClothes))
	m.HandleFunc("POST "+at+"world/shapes", s.on(s.postShapes))
	m.HandleFunc("GET "+at+"world/creature/{name}", s.on(s.getCreature))
	m.HandleFunc("GET "+at+"world/claims", s.on(s.getClaims))
	m.HandleFunc("POST "+at+"world/claims", s.on(s.postClaims))
	m.HandleFunc("GET "+at+"world/recipes", s.on(s.getRecipes))
	m.HandleFunc("GET "+at+"world/tagged", s.on(s.getTagged))
	m.HandleFunc("GET "+at+"bag", s.on(s.getBag))
	m.HandleFunc("POST "+at+"bag", s.on(s.postBag))
	m.HandleFunc("GET "+at+"world/chests", s.on(s.getChests))
	m.HandleFunc("GET "+at+"world/find", s.on(s.getFind))
	m.HandleFunc("GET "+at+"world/scene", s.on(s.getScene))
	m.HandleFunc("GET "+at+"world/chest", s.on(s.getThing))
	m.HandleFunc("GET "+at+"world/sign", s.on(s.getThing))
	m.HandleFunc("GET "+at+"nbt", s.on(s.getData))
	m.HandleFunc("POST "+at+"nbt", s.on(s.postData))
	m.HandleFunc("GET "+at+"nbt/file", s.on(s.getDataFile))
	m.HandleFunc("POST "+at+"nbt/file", s.on(s.postDataFile))
	m.HandleFunc("GET "+at+"optimize", s.on(s.getOptimize))
	m.HandleFunc("POST "+at+"optimize", s.on(s.postOptimize))
	m.HandleFunc("GET "+at+"ticks", s.on(s.getTicks))
	m.HandleFunc("POST "+at+"ticks", s.on(s.postTicks))
	m.HandleFunc("POST "+at+"world/chunks", s.on(s.postChunks))
	m.HandleFunc("POST "+at+"world/edit", s.on(s.postEdit))
	m.HandleFunc("GET "+at+"settings", s.on(s.getSettings))
	m.HandleFunc("POST "+at+"settings", s.on(s.postSettings))
	m.HandleFunc("GET "+at+"worlds", s.on(s.getWorlds))
	m.HandleFunc("POST "+at+"worlds", s.on(s.postWorlds))
	m.HandleFunc("GET "+at+"worlds/file", s.on(s.downloadWorld))
	m.HandleFunc("PUT "+at+"worlds/file", s.on(s.uploadWorld))
	m.HandleFunc("GET "+at+"map", s.on(s.getMap))
	m.HandleFunc("GET "+at+"map/{x}/{y}", s.on(s.getMapTile))
	m.HandleFunc("GET "+at+"rules", s.on(s.getRules))
	m.HandleFunc("POST "+at+"rules", s.on(s.postRules))
	m.HandleFunc("GET "+at+"messages", s.on(s.getMessages))
	m.HandleFunc("POST "+at+"messages", s.on(s.postMessages))

	m.HandleFunc("GET "+at+"mods", s.on(s.getMods))
	m.HandleFunc("POST "+at+"mods", s.on(s.postMods))
	m.HandleFunc("PUT "+at+"mods/file", s.on(s.uploadMod))
	m.HandleFunc("GET "+at+"mods/logo", s.on(s.getModLogo))
	m.HandleFunc("GET "+at+"mods/catalogue", s.on(s.getModCatalogue))
	m.HandleFunc("GET "+at+"files", s.on(s.getFiles))
	m.HandleFunc("POST "+at+"files", s.on(s.postFiles))
	m.HandleFunc("PUT "+at+"files", s.on(s.uploadFile))
	m.HandleFunc("GET "+at+"files/zip", s.on(s.downloadFolder))
	m.HandleFunc("GET /api/atlas/{hash}/{page}", s.auth(s.getAtlas))

	m.HandleFunc("GET /api/packs", s.auth(s.getPacks))
	m.HandleFunc("PUT /api/packs", s.auth(s.uploadPack))
	m.HandleFunc("GET /api/projects/releases", s.auth(s.getReleases))
	m.HandleFunc("GET /api/projects/text", s.auth(s.getDescription))
	m.HandleFunc("GET /api/projects/icon/{source}/{id}", s.auth(s.getIcon))
	m.HandleFunc("GET /api/choices", s.auth(s.getChoices))
	m.HandleFunc("GET /api/jobs", s.auth(s.getJobs))
	m.HandleFunc("POST /api/jobs", s.auth(s.postJobs))
	m.HandleFunc("POST /api/sync", s.auth(s.postSync))
	m.HandleFunc("POST /api/copy", s.auth(s.postCopy))
	m.HandleFunc("GET /api/players", s.auth(s.getPlayers))
	m.HandleFunc("GET /api/players/access", s.auth(s.getAccess))
	m.HandleFunc("POST /api/players/access", s.auth(s.postAccess))
	m.HandleFunc("GET /api/players/one", s.auth(s.getPlayer))
	m.HandleFunc("GET /api/players/search", s.auth(s.getSearch))
	m.HandleFunc("GET /api/players/record", s.auth(s.getRecord))
	m.HandleFunc("GET /api/players/storage", s.auth(s.getStorage))
	m.HandleFunc("POST /api/players", s.auth(s.postPlayers))
	m.HandleFunc("GET /api/players/tags", s.auth(s.getTags))
	m.HandleFunc("POST /api/players/tags", s.auth(s.postTag))
	m.HandleFunc("POST /api/players/roles", s.auth(s.postRole))
	m.HandleFunc("POST /api/players/warnings", s.auth(s.postWarnings))
	m.HandleFunc("GET /api/bans", s.auth(s.getBans))
	m.HandleFunc("POST /api/bans", s.auth(s.postBans))
	m.HandleFunc("GET /api/status", s.auth(s.getStatus))
	m.HandleFunc("GET /api/status/history", s.auth(s.getStatusHistory))
	m.HandleFunc("GET /api/status/export", s.auth(s.getStatusExport))
	m.HandleFunc("GET /api/audit", s.auth(s.getAudit))
	m.HandleFunc("GET /api/admins", s.auth(s.getAdmins))
	m.HandleFunc("POST /api/admins", s.auth(s.postAdmin))
	m.HandleFunc("POST /api/profile", s.auth(s.postProfile))
	m.HandleFunc("GET /api/update", s.auth(s.getUpdate))
	m.HandleFunc("POST /api/update", s.auth(s.postUpdate))
	m.HandleFunc("GET /api/backups", s.auth(s.getBackups))
	m.HandleFunc("POST /api/backups", s.auth(s.postBackups))
	m.HandleFunc("POST /api/backups/upload", s.auth(s.uploadBackup))
	m.HandleFunc("GET /api/backups/file", s.auth(s.downloadBackup))

	files := http.FileServer(http.Dir(s.cfg.WebDir))
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		m.ServeHTTP(w, r)
	})
}

// controlsOption keeps the keys and the mouse of an administrator, the same in every browser.
func controlsOption(id int64) string { return "controls:" + strconv.FormatInt(id, 10) }

func (s *server) me(w http.ResponseWriter, r *http.Request, a *Admin) {
	controls, err := s.db.option(controlsOption(a.ID))
	if err != nil {
		oops(w, err)
		return
	}
	if controls == "" {
		controls = "{}"
	}
	reply(w, map[string]any{"name": a.Name, "lang": a.Lang, "version": version, "controls": json.RawMessage(controls)})
}

func (s *server) log(a *Admin, action, format string, v ...any) {
	if err := s.db.addAudit(a.Name, action, fmt.Sprintf(format, v...)); err != nil {
		log.Printf("audit: %v", err)
	}
}

func (s *server) getAudit(w http.ResponseWriter, r *http.Request, _ *Admin) {
	v, err := s.db.audit(500)
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, v)
}

/* ---- servers ---- */

func (s *server) getServers(w http.ResponseWriter, r *http.Request, _ *Admin) {
	memory, _ := memoryWhole()
	reply(w, map[string]any{"servers": s.overview(), "port": s.cfg.Port, "types": worldTypes, "jobs": s.jobList(), "memory": memory})
}

func memoryWhole() (int64, bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(b))
	if len(f) < 2 || f[0] != "MemTotal:" {
		return 0, false
	}
	n, err := strconv.ParseInt(f[1], 10, 64)
	return n / 1024, err == nil
}

// working tells whether something runs that a restart of this service would break.
func (s *server) working() bool {
	return slices.ContainsFunc(s.jobList(), func(j job) bool { return j.Step != "done" && j.Step != "failed" })
}

func (s *server) postServers(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Action, ID, Name, Args, LoaderV, Release, MC string
		Java, Memory                                 int
		Auto, Plain, Files, Unmeter                  bool
		New                                          wishedServer
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	in.Name = cleanText(in.Name)
	var g *Game
	if in.Action != "create" {
		if g = s.game(in.ID); g == nil {
			fail(w, http.StatusNotFound, "no_server")
			return
		}
	}
	switch in.Action {
	case "create": // also a copy of another instance and one from a catalogue
		if in.New.Name = cleanText(in.New.Name); !goodServerName(in.New.Name) {
			fail(w, http.StatusBadRequest, "bad_name")
			return
		}
		in.New.PackName = shorten(cleanText(in.New.PackName), 150)
		if in.New.From == "" && in.New.Source == "" && in.New.MC == "" {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		if err := in.New.check(); err != nil {
			gameFail(w, err)
			return
		}
		reply(w, map[string]string{"job": s.makeInstance(a, in.New).ID})
		return
	case "change":
		if !goodServerName(in.Name) {
			fail(w, http.StatusBadRequest, "bad_name")
			return
		}
		if in.Memory < 512 || in.Memory > 1<<20 || in.Java != 0 && (in.Java < 8 || in.Java > 99) || len(in.Args) > 2000 || cleanText(in.Args) != in.Args {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		if err := g.change(func(n *instance) {
			n.Name, n.Auto, n.Plain, n.Memory, n.Java, n.Args, n.Unmeter = in.Name, in.Auto, in.Plain, in.Memory, in.Java, in.Args, in.Unmeter
		}); err != nil {
			oops(w, err)
			return
		}
		if in.Auto { // all instances share the port, so only one can start after a boot
			for _, o := range s.allGames() {
				if o != g && o.info().Auto {
					o.change(func(n *instance) { n.Auto = false })
				}
			}
		}
		n := g.info()
		s.log(a, "server_change", "%s", in.Name)
		if _, err := s.cfg.javaFor(&n); err != nil {
			s.startJob("java", in.Name, "", a.Name, func(ctx context.Context, j *job) error {
				s.step(j, func() { j.Step, j.Text = "java", "Java "+strconv.Itoa(n.javaMajor()) })
				return s.installJava(ctx, n.javaMajor(), false, func(k int64) { s.step(j, func() { j.Done += k }) })
			})
		}
	case "eula":
		if err := os.WriteFile(filepath.Join(s.cfg.playDir(g.id), "eula.txt"), []byte("# Accepted by "+a.Name+" in MCAdmin, https://aka.ms/MinecraftEULA\neula=true\n"), 0644); err != nil {
			oops(w, err)
			return
		}
		s.log(a, "server_eula", "%s", g.info().Name)
	case "upgrade":
		n := g.info()
		if in.MC != "" {
			if n.Loader != "vanilla" || n.Pack != nil || !goodGame(in.MC, "vanilla") {
				fail(w, http.StatusBadRequest, "bad_value")
				return
			}
		} else if in.Release != "" && (n.Pack == nil || n.Pack.Source == "file" || !wordID.MatchString(in.Release)) || in.Release == "" && !loaderVersionForm.MatchString(in.LoaderV) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		reply(w, map[string]string{"job": s.upgradePack(a, g, in.Release, in.LoaderV, in.MC).ID})
		return
	case "back":
		if err := g.goBack(ctx); err != nil {
			gameFail(w, err)
			return
		}
		s.log(a, "server_back", "%s", g.info().Name)
	case "delete":
		n := g.info()
		if in.Name != n.Name { // the name is typed again, a wrong click is not enough
			fail(w, http.StatusBadRequest, "name_differs")
			return
		}
		s.making.Lock()
		defer s.making.Unlock()
		free, err := g.hold("delete")
		if err != nil {
			gameFail(w, err)
			return
		}
		if g.online() {
			if err := g.stop(ctx); err != nil {
				free()
				gameFail(w, err)
				return
			}
		}
		if err := s.removeServer(g, in.Files); err != nil {
			free()
			oops(w, err)
			return
		}
		s.log(a, "server_delete", "%s (%s)%s", n.Name, n.ID, map[bool]string{true: ", with files"}[in.Files])
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	s.hub.markState()
	reply(w, map[string]bool{"ok": true})
}

// removeServer takes a server away. Without files, its directory is only put aside.
func (s *server) removeServer(g *Game, files bool) error {
	dir := s.cfg.serverDir(g.id)
	if files {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	} else {
		aside := filepath.Join(s.cfg.GameDir, "removed")
		if err := os.MkdirAll(aside, 0755); err != nil {
			return err
		}
		if err := os.Rename(dir, filepath.Join(aside, g.id+"-"+time.Now().Format("20060102-150405"))); err != nil {
			return err
		}
	}
	g.end()
	s.gamesMu.Lock()
	delete(s.games, g.id)
	s.gamesMu.Unlock()
	for _, q := range []string{`DELETE FROM options WHERE name IN (CONCAT('rules:',?),CONCAT('messages:',?),CONCAT('planned:restart:',?),CONCAT('planned:reset:',?),CONCAT('messages_ready:',?),CONCAT('gifts:',?),CONCAT('strikes:',?),CONCAT('warnings:',?),CONCAT('contest:',?),CONCAT('wish:',?),CONCAT('turn:',?),CONCAT('start:',?))`, `DELETE FROM options WHERE name LIKE CONCAT('bag:%:',?)`} {
		if _, err := s.db.db.Exec(q, slices.Repeat([]any{g.id}, strings.Count(q, "?"))...); err != nil {
			return err
		}
	}
	for _, q := range []string{`DELETE FROM server_history WHERE server=?`, `DELETE FROM bans WHERE server=?`} {
		if _, err := s.db.db.Exec(q, g.id); err != nil {
			return err
		}
	}
	return nil
}

/* ---- the world and the players ---- */

func (s *server) getWorld(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q := r.URL.Query()
	var b json.RawMessage
	var err error
	switch what := r.PathValue("what"); what {
	case "residents", "props":
		b, err = g.ask(r.Context(), what)
	case "inventory":
		b, err = g.ask(r.Context(), what, q.Get("id"), q.Get("name"))
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, b)
}

func (s *server) postAction(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, Name, Text, Key, Thing, More, Dim string
		ID, Value, Number, Extra                  int
		X, Y                                      int
		H                                         *int
		On                                        bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Text = cleanText(in.Text)
	if len(in.Text) > 300 || in.Key != "" && !ruleForm.MatchString(in.Key) || len(in.More) > 30000 || in.Thing != "" && !thingForm.MatchString(in.Thing) {
		fail(w, http.StatusBadRequest, "bad_text")
		return
	}
	within := func(n, lo, hi int) bool { return n >= lo && n <= hi }
	height := ""
	if in.H != nil {
		height = strconv.Itoa(*in.H)
	}
	args, ok := []any{in.Action}, true
	switch in.Action {
	case "kick":
		g.mark(in.Name, "kicked")
		if in.Text == "" {
			in.Text = "You were disconnected by the administrator."
		}
		args = append(args, in.ID, in.Name, in.Text)
	case "kill":
		args = append(args, in.ID, in.Name)
	case "heal":
		args, ok = append(args, in.ID, in.Name, in.Value), within(in.Value, 1, 100000)
	case "buff":
		args, ok = append(args, in.ID, in.Name, in.Thing, in.Number, in.Extra), in.Thing != "" && within(in.Number, 1, 1000000) && within(in.Extra, 0, 255)
	case "give":
		args, ok = append(args, in.ID, in.Name, in.Thing, in.Number, in.More), in.Thing != "" && within(in.Number, 1, 6400)
	case "level":
		args, ok = append(args, in.ID, in.Name, in.Value), within(in.Value, 0, 100000)
	case "gamemode":
		args, ok = append(args, in.ID, in.Name, in.Value), within(in.Value, 0, 3)
	case "teleport":
		args = append(args, in.ID, in.Name, in.X, in.Y, height, in.Dim)
	case "inventoryset":
		args = append(args, in.ID, in.Name, in.Value, in.Thing, in.Number, in.More)
	case "boss":
		args, ok = append(args, in.ID, in.Name, in.Thing), in.Thing != ""
	case "npc":
		args, ok = append(args, in.ID, in.Name, in.Thing, in.Number), in.Thing != "" && within(in.Number, 1, 50)
	case "time":
		args, ok = append(args, in.On, in.Value), within(in.Value, 0, 23999)
	case "moon":
		args, ok = append(args, in.Value), within(in.Value, 0, 7)
	case "prop":
		args = append(args, in.Key, in.Text)
	case "event":
		args = append(args, in.Key, in.On)
	case "butcher", "sweep":
	case "mode":
		args, ok = append(args, in.Value), within(in.Value, 0, 3)
	case "spawn":
		args, ok = append(args, in.X, in.Y, height), in.H != nil
	default:
		ok = false
	}
	if !ok {
		fail(w, http.StatusBadRequest, "bad_value")
		return
	}
	b, err := g.ask(r.Context(), args...)
	if err != nil {
		gameFail(w, err)
		return
	}
	kind := "world"
	if in.Name != "" {
		kind = "player_action"
	}
	s.log(a, kind, "%s: %s", g.info().Name, shorten(strings.TrimSpace(fmt.Sprintln(args...)), 400))
	reply(w, map[string]any{"ok": true, "result": b})
}

// Administrators.

func (s *server) getAdmins(w http.ResponseWriter, r *http.Request, _ *Admin) {
	v, err := s.db.admins()
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, v)
}

func (s *server) postAdmin(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Action, Name, Password, Repeat string
		ID                             int64
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Action {
	case "create":
		if !adminName.MatchString(in.Name) {
			fail(w, http.StatusBadRequest, "bad_admin_name")
			return
		}
		if in.Password != in.Repeat {
			fail(w, http.StatusBadRequest, "passwords_differ")
			return
		}
		if err := validPassword(in.Password); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := s.db.db.Exec(`INSERT INTO admins (name,password,created) VALUES (?,?,?)`, in.Name, hashPassword(in.Password), time.Now().UTC()); err != nil {
			fail(w, http.StatusConflict, "admin_exists")
			return
		}
		s.log(a, "create_admin", "%s", in.Name)
	case "delete":
		if in.ID == a.ID {
			fail(w, http.StatusBadRequest, "delete_self")
			return
		}
		var name string
		s.db.db.QueryRow(`SELECT name FROM admins WHERE id=?`, in.ID).Scan(&name)
		if _, err := s.db.db.Exec(`DELETE FROM admins WHERE id=?`, in.ID); err != nil {
			oops(w, err)
			return
		}
		s.db.db.Exec(`DELETE FROM options WHERE name=? OR name LIKE CONCAT('bag:',?,':%')`, controlsOption(in.ID), in.ID)
		s.log(a, "delete_admin", "%s", name)
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	reply(w, map[string]bool{"ok": true})
}

func (s *server) postProfile(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Lang, Old, New, Repeat string
		Controls               map[string]any
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Controls != nil {
		b, _ := json.Marshal(in.Controls)
		if len(b) > 8000 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		if err := s.db.setOption(controlsOption(a.ID), string(b)); err != nil {
			oops(w, err)
			return
		}
	}
	if in.Lang == "en" || in.Lang == "cs" {
		if _, err := s.db.db.Exec(`UPDATE admins SET lang=? WHERE id=?`, in.Lang, a.ID); err != nil {
			oops(w, err)
			return
		}
	}
	if in.New != "" {
		if in.New != in.Repeat {
			fail(w, http.StatusBadRequest, "passwords_differ")
			return
		}
		key := "pw:" + strconv.FormatInt(a.ID, 10)
		if s.limit.blocked(key) {
			fail(w, http.StatusTooManyRequests, "too_many_attempts")
			return
		}
		var hash string
		if err := s.db.db.QueryRow(`SELECT password FROM admins WHERE id=?`, a.ID).Scan(&hash); err != nil {
			oops(w, err)
			return
		}
		if !checkPassword(hash, in.Old) {
			s.limit.fail(key)
			fail(w, http.StatusBadRequest, "bad_old_password")
			return
		}
		if err := validPassword(in.New); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := s.db.db.Exec(`UPDATE admins SET password=? WHERE id=?`, hashPassword(in.New), a.ID); err != nil {
			oops(w, err)
			return
		}
		s.db.db.Exec(`DELETE FROM sessions WHERE admin_id=? AND token<>?`, a.ID, sessionToken(r))
		s.log(a, "change_password", "")
	}
	reply(w, map[string]bool{"ok": true})
}
