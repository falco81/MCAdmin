package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The database of mods. It is filled from CurseForge and Modrinth by a plan or by hand, so searching works
// at once and also when the catalogues do not answer. It holds mods for versions of the game that instances use.

type syncJob struct {
	Running bool      `json:"running"`
	Auto    bool      `json:"auto"`
	Now     string    `json:"now,omitempty"` // what is being read
	Done    int       `json:"done"`
	Whole   int       `json:"whole"`
	Found   int       `json:"found"`
	Icons   bool      `json:"icons"`
	Start   time.Time `json:"start"`
	Error   string    `json:"error,omitempty"`
	Detail  string    `json:"detail,omitempty"`
}

type modSync struct {
	mu   sync.Mutex
	job  syncJob
	stop context.CancelFunc
}

func (s *server) syncStatus() syncJob { s.sync.mu.Lock(); defer s.sync.mu.Unlock(); return s.sync.job }

func (s *server) syncStep(f func(j *syncJob)) {
	s.sync.mu.Lock()
	f(&s.sync.job)
	s.sync.mu.Unlock()
}

// startSync reads the catalogues. With icons it downloads pictures of all mods too.
func (s *server) startSync(auto, icons bool) error {
	s.sync.mu.Lock()
	defer s.sync.mu.Unlock()
	if s.sync.job.Running {
		return updateFail("sync_busy", nil)
	}
	ctx, stop := context.WithTimeout(s.ctx, 12*time.Hour)
	s.sync.job, s.sync.stop = syncJob{Running: true, Auto: auto, Icons: icons, Start: time.Now().UTC()}, stop
	go func() {
		defer stop()
		s.hub.broadcast("updates", nil) // a planned one starts without anybody asking
		err := s.syncMods(ctx, icons)
		f := &found{Time: time.Now().UTC(), Auto: auto}
		if err != nil {
			f.Error, f.Detail = codeOf(err)
			log.Printf("catalogue of mods: %v", err)
		}
		s.syncStep(func(j *syncJob) { j.Running, j.Now, j.Error, j.Detail = false, "", f.Error, f.Detail })
		s.db.setJSONOption("check_found_mods", f)
		s.hub.broadcast("updates", nil)
	}()
	return nil
}

// syncTargets are versions of the game with their loaders for which mods are needed.
func (s *server) syncTargets() [][2]string {
	out := [][2]string{}
	for _, g := range s.allGames() {
		n := g.info()
		if t := [2]string{n.MC, n.Loader}; n.MC != "" && n.Loader != "vanilla" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func (s *server) syncMods(ctx context.Context, icons bool) error {
	targets := s.syncTargets()
	if len(targets) == 0 {
		return updateFail("sync_nothing", nil)
	}
	sources := []string{"modrinth"}
	if k, _ := s.db.option(curseKeyOption); k != "" {
		sources = append(sources, "curseforge")
	}
	began := time.Now().UTC()
	var trouble error
	total := 0
	for _, source := range sources {
		for _, t := range targets {
			// The services hand out ten thousand results of one question at most, categories get to the rest.
			kinds := []string{""}
			for i := 0; i < len(kinds); i++ {
				k := kinds[i]
				label := fmt.Sprintf("%s · %s %s", map[string]string{"modrinth": "Modrinth", "curseforge": "CurseForge"}[source], t[0], loaderNames[t[1]])
				for from := 0; from < 10000; {
					q := query{MC: t[0], Loader: t[1], Kind: k, Sort: "downloads", From: from, Size: 100}
					var l []project
					var n int
					var err error
					if source == "curseforge" {
						q.Size = 50
						l, n, err = s.curseSearch(ctx, curseMods, q)
					} else {
						l, n, err = s.modrinthSearch(ctx, "mod", q)
					}
					if err == nil {
						err = s.db.keepProjects(ctx, l, t)
					}
					if err != nil {
						if ctx.Err() != nil {
							return ctx.Err()
						}
						trouble = err
						break
					}
					if k == "" && from == 0 && n >= 10000 {
						for x := range kindNames {
							if source == "curseforge" && curseKinds[x] > 0 || source == "modrinth" && modrinthKinds[x] != "" {
								kinds = append(kinds, x)
							}
						}
					}
					total += len(l)
					from += len(l)
					s.syncStep(func(j *syncJob) { j.Now, j.Done, j.Whole, j.Found = label, from, n, total })
					s.hub.broadcast("sync", s.syncStatus())
					if len(l) == 0 || from >= n {
						break
					}
					time.Sleep(250 * time.Millisecond) // the services are for everybody
				}
			}
		}
	}
	if trouble != nil {
		return trouble
	}
	if _, err := s.db.db.ExecContext(ctx, `DELETE FROM catalogue_for WHERE seen<?`, began.Add(-time.Second)); err != nil {
		return err
	}
	if _, err := s.db.db.ExecContext(ctx, `DELETE c FROM catalogue c LEFT JOIN catalogue_for f ON f.source=c.source AND f.id=c.id WHERE f.id IS NULL`); err != nil {
		return err
	}
	if icons {
		return s.syncIcons(ctx)
	}
	return nil
}

func (s *server) syncIcons(ctx context.Context) error {
	rows, err := s.db.db.QueryContext(ctx, `SELECT source,id,icon FROM catalogue WHERE icon<>'' ORDER BY downloads DESC`)
	if err != nil {
		return err
	}
	list := [][3]string{}
	for rows.Next() {
		var x [3]string
		if err := rows.Scan(&x[0], &x[1], &x[2]); err != nil {
			rows.Close()
			return err
		}
		if !isFile(s.iconFile(x[0], x[1])) {
			list = append(list, x)
		}
	}
	rows.Close()
	done := 0
	return parallel(ctx, len(list), 6, func(ctx context.Context, i int) error {
		s.fetchIcon(ctx, list[i][0], list[i][1], list[i][2]) // a missing picture is no reason to stop
		s.syncStep(func(j *syncJob) { done++; j.Now, j.Done, j.Whole = "icons", done, len(list) })
		if i%25 == 0 {
			s.hub.broadcast("sync", s.syncStatus())
		}
		return ctx.Err()
	})
}

func (s *store) keepProjects(ctx context.Context, list []project, target [2]string) error {
	if len(list) == 0 {
		return nil
	}
	now := time.Now().UTC()
	q, a := []string{}, []any{}
	f, b := []string{}, []any{}
	for _, p := range list {
		v, _ := json.Marshal(p.Versions)
		l, _ := json.Marshal(p.Loaders)
		q = append(q, "(?,?,?,?,?,?,?,?,?,?,?,?,?)")
		a = append(a, p.Source, p.ID, shorten(p.Slug, 190), shorten(p.Name, 190), shorten(p.Text, 1000), shorten(p.Author, 90), p.Icon, p.URL, p.Downloads, p.Updated.UTC(), string(v), string(l), " "+strings.Join(p.Kinds, " ")+" ")
		f = append(f, "(?,?,?,?,?)")
		b = append(b, p.Source, p.ID, target[0], target[1], now)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO catalogue (source,id,slug,name,text,author,icon,url,downloads,updated,versions,loaders,kinds) VALUES `+strings.Join(q, ",")+
		` ON DUPLICATE KEY UPDATE slug=VALUES(slug),name=VALUES(name),text=VALUES(text),author=VALUES(author),icon=VALUES(icon),url=VALUES(url),downloads=VALUES(downloads),updated=VALUES(updated),versions=VALUES(versions),loaders=VALUES(loaders),kinds=VALUES(kinds)`, a...)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO catalogue_for (source,id,mc,loader,seen) VALUES `+strings.Join(f, ",")+` ON DUPLICATE KEY UPDATE seen=VALUES(seen)`, b...)
	return err
}

// getModCatalogue searches the database for mods that fit an instance.
func (s *server) getModCatalogue(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q, n := r.URL.Query(), g.info()
	where, a := []string{"f.mc=?", "f.loader=?"}, []any{n.MC, n.Loader}
	for _, word := range strings.Fields(cleanText(q.Get("q"))) {
		where = append(where, "(c.name LIKE ? OR c.text LIKE ? OR c.slug LIKE ?)")
		x := like(word)
		a = append(a, x, x, x)
	}
	if x := q.Get("source"); x != "" {
		where, a = append(where, "c.source=?"), append(a, x)
	}
	base := ` FROM catalogue_for f JOIN catalogue c ON c.source=f.source AND c.id=f.id WHERE ` + strings.Join(where, " AND ")
	kinds := map[string]int{}
	rows, err := s.db.db.QueryContext(r.Context(), `SELECT c.kinds,COUNT(*)`+base+` GROUP BY c.kinds`, a...)
	if err != nil {
		oops(w, err)
		return
	}
	for rows.Next() {
		var k string
		var c int
		if rows.Scan(&k, &c) == nil {
			kinds["all"] += c
			for _, x := range strings.Fields(k) {
				kinds[x] += c
			}
		}
	}
	rows.Close()
	if k := q.Get("kind"); k != "" {
		base += " AND c.kinds LIKE ?"
		a = append(a, like(" "+k+" "))
	}
	total := 0
	if err := s.db.db.QueryRowContext(r.Context(), `SELECT COUNT(*)`+base, a...).Scan(&total); err != nil {
		oops(w, err)
		return
	}
	order := map[string]string{"name": "c.name", "updated": "c.updated DESC"}[q.Get("by")]
	if order == "" {
		order = "c.downloads DESC"
		if t := cleanText(q.Get("q")); t != "" { // the same name comes first
			order = "c.name=? DESC,c.name LIKE ? DESC," + order
			a = append(a, t, strings.TrimPrefix(like(t), "%"))
		}
	}
	from, _ := strconv.Atoi(q.Get("from"))
	a = append(a, 24, max(0, from))
	rows, err = s.db.db.QueryContext(r.Context(), `SELECT c.source,c.id,c.slug,c.name,c.text,c.author,c.icon,c.url,c.downloads,c.updated,c.versions,c.loaders,c.kinds`+base+` ORDER BY `+order+` LIMIT ? OFFSET ?`, a...)
	if err != nil {
		oops(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		project
		Have bool `json:"have"`
	}
	out := []row{}
	have := g.modOrigins()
	for rows.Next() {
		var p row
		var v, l, k string
		if err := rows.Scan(&p.Source, &p.ID, &p.Slug, &p.Name, &p.Text, &p.Author, &p.Icon, &p.URL, &p.Downloads, &p.Updated, &v, &l, &k); err != nil {
			oops(w, err)
			return
		}
		json.Unmarshal([]byte(v), &p.Versions)
		json.Unmarshal([]byte(l), &p.Loaders)
		p.Kinds = strings.Fields(k)
		for _, o := range have {
			p.Have = p.Have || o.Source == p.Source && o.Project == p.ID
		}
		out = append(out, p)
	}
	all := 0
	s.db.db.QueryRow(`SELECT COUNT(*) FROM catalogue`).Scan(&all)
	reply(w, map[string]any{"total": total, "all": all, "kinds": kinds, "items": out, "mc": n.MC, "loader": n.Loader, "sync": s.syncStatus()})
}

func (s *server) postSync(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Action, Key string
		Icons       bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	var err error
	switch in.Action {
	case "start":
		if err = s.startSync(false, in.Icons); err == nil {
			s.log(a, "mods_sync", "")
		}
	case "stop":
		s.sync.mu.Lock()
		if s.sync.stop != nil {
			s.sync.stop()
		}
		s.sync.mu.Unlock()
	case "key": // of CurseForge, it is tried before it is stored
		in.Key = strings.TrimSpace(in.Key)
		if len(in.Key) > 200 || strings.ContainsAny(in.Key, " \r\n\t") {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		old, _ := s.db.option(curseKeyOption)
		if err = s.db.setOption(curseKeyOption, in.Key); err == nil && in.Key != "" {
			if _, _, err = s.curseSearch(r.Context(), curseMods, query{Size: 1}); err != nil {
				s.db.setOption(curseKeyOption, old)
			}
		}
		if err == nil {
			s.log(a, "curse_key", "%s", map[bool]string{true: "removed", false: "changed"}[in.Key == ""])
		}
	default:
		err = errors.New("bad_request")
	}
	if err != nil {
		gameFail(w, err)
		return
	}
	s.hub.broadcast("updates", nil)
	reply(w, map[string]bool{"ok": true})
}
