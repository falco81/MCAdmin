package main

import (
	"archive/zip"
	"bytes"
	"io"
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

// Files of an instance: the configuration of the game and of its mods, scripts and everything else in the
// directory of the game. os.Root keeps every request inside, also when there are links.

const maxFileText = 4 << 20

var filePathForm = regexp.MustCompile(`^[^\x00-\x1f\\]{0,500}$`)

func cleanPath(p string) (string, bool) {
	p = path.Clean("/" + p)[1:]
	if p == "" {
		p = "."
	}
	return p, filePathForm.MatchString(p) && filepath.IsLocal(filepath.FromSlash(p))
}

type fileRow struct {
	Name string    `json:"name"`
	Path string    `json:"path,omitempty"`
	Dir  bool      `json:"dir"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
	Text bool      `json:"text"`
	Data bool      `json:"data,omitempty"` // the editor of NBT opens it
}

var textEndings = []string{".toml", ".json", ".json5", ".jsonc", ".cfg", ".conf", ".properties", ".txt", ".md", ".js", ".ts", ".zs", ".yml", ".yaml", ".ini", ".xml", ".snbt", ".mcfunction", ".mcmeta", ".csv", ".log", ".sh", ".bat", ".html", ".css", ".lang", ".bak", ".hocon", ".groovy", ".java", ".lua"}

func isText(name string) bool { return slices.Contains(textEndings, strings.ToLower(path.Ext(name))) }

func (s *server) root(w http.ResponseWriter, g *Game) *os.Root {
	r, err := os.OpenRoot(s.cfg.playDir(g.id))
	if err != nil {
		oops(w, err)
		return nil
	}
	return r
}

func (s *server) getFiles(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	q := r.URL.Query()
	p, ok := cleanPath(q.Get("path"))
	if !ok {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	root := s.root(w, g)
	if root == nil {
		return
	}
	defer root.Close()
	if find := strings.ToLower(strings.TrimSpace(q.Get("find"))); find != "" {
		s.findFiles(w, r, root, p, find, q.Get("inside") == "1")
		return
	}
	fi, err := root.Stat(p)
	if err != nil {
		fail(w, http.StatusNotFound, "no_file")
		return
	}
	f, err := root.Open(p)
	if err != nil {
		oops(w, err)
		return
	}
	defer f.Close()
	if fi.IsDir() {
		es, err := f.ReadDir(-1)
		if err != nil {
			oops(w, err)
			return
		}
		out := []fileRow{}
		for _, e := range es {
			if i, err := e.Info(); err == nil && !strings.HasPrefix(e.Name(), ".mcadmin-") {
				out = append(out, fileRow{Name: e.Name(), Dir: e.IsDir(), Size: i.Size(), Time: i.ModTime().UTC(), Text: isText(e.Name()), Data: !e.IsDir() && isData(e.Name())})
			}
		}
		slices.SortFunc(out, func(a, b fileRow) int {
			if a.Dir != b.Dir {
				return map[bool]int{true: -1, false: 1}[a.Dir]
			}
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		reply(w, map[string]any{"dir": true, "path": strings.TrimPrefix(p, "."), "files": out})
		return
	}
	if q.Get("download") == "1" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename*=UTF-8''`+urlEscape(path.Base(p)))
		http.ServeContent(w, r, "", fi.ModTime(), f)
		return
	}
	if fi.Size() > maxFileText {
		fail(w, http.StatusConflict, "file_large")
		return
	}
	b, err := io.ReadAll(f)
	if err != nil {
		oops(w, err)
		return
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		fail(w, http.StatusConflict, "file_binary")
		return
	}
	text := string(b)
	if p == "server.properties" {
		text = regexp.MustCompile(`(?m)^(rcon\.password=).*$`).ReplaceAllString(text, "${1}…")
	}
	reply(w, map[string]any{"dir": false, "path": p, "text": text, "time": fileMark(fi)})
}

// findFiles looks for files by their names, or by words in them.
func (s *server) findFiles(w http.ResponseWriter, r *http.Request, root *os.Root, at, find string, inside bool) {
	out, looked := []fileRow{}, 0
	fsys := root.FS()
	var walk func(d string) bool
	walk = func(d string) bool {
		f, err := fsys.Open(d)
		if err != nil {
			return true
		}
		dir, ok := f.(interface {
			ReadDir(int) ([]os.DirEntry, error)
		})
		if !ok {
			f.Close()
			return true
		}
		es, _ := dir.ReadDir(-1)
		f.Close()
		slices.SortFunc(es, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, e := range es {
			if looked++; looked > 60000 || len(out) >= 300 || r.Context().Err() != nil {
				return false
			}
			p := path.Join(d, e.Name())
			if e.IsDir() {
				if !slices.Contains([]string{"libraries", "region", "entities", "poi", "logs", "crash-reports", "versions"}, e.Name()) && !walk(p) {
					return false
				}
				continue
			}
			hit := !inside && strings.Contains(strings.ToLower(e.Name()), find)
			i, err := e.Info()
			if err != nil {
				continue
			}
			if inside && isText(e.Name()) && i.Size() <= 1<<20 {
				if b, err := root.ReadFile(p); err == nil {
					hit = strings.Contains(strings.ToLower(string(b)), find)
				}
			}
			if hit {
				out = append(out, fileRow{Name: e.Name(), Path: p, Size: i.Size(), Time: i.ModTime().UTC(), Text: isText(e.Name())})
			}
		}
		return true
	}
	all := walk(at)
	reply(w, map[string]any{"found": true, "files": out, "all": all})
}

// fileMark changes with every writing. It is a text because browsers round such large numbers.
func fileMark(fi os.FileInfo) string {
	return strconv.FormatInt(fi.ModTime().UnixNano(), 10) + "-" + strconv.FormatInt(fi.Size(), 10)
}

func (s *server) postFiles(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	var in struct {
		Action, Path, To, Text, Time string
	}
	if !readLarge(w, r, &in, 2*maxFileText) {
		return
	}
	p, ok := cleanPath(in.Path)
	to, ok2 := cleanPath(in.To)
	if !ok || !ok2 || p == "." || in.Action == "rename" && to == "." {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	root := s.root(w, g)
	if root == nil {
		return
	}
	defer root.Close()
	var err error
	switch in.Action {
	case "write":
		if len(in.Text) > maxFileText || !utf8.ValidString(in.Text) {
			fail(w, http.StatusBadRequest, "file_large")
			return
		}
		fi, e := root.Stat(p)
		if e == nil && in.Time != "" && fileMark(fi) != in.Time { // the game or somebody else has changed it
			fail(w, http.StatusConflict, "file_changed")
			return
		}
		if e == nil && in.Time == "" {
			fail(w, http.StatusConflict, "file_exists")
			return
		}
		if p == "server.properties" { // the password was hidden from the browser
			if old, err := s.cfg.gameConfig(g.id); err == nil {
				in.Text = strings.ReplaceAll(in.Text, "rcon.password=…", "rcon.password="+old.get("rcon.password"))
			}
		}
		if e == nil { // one step back is always possible
			if b, err := root.ReadFile(p); err == nil && !strings.HasSuffix(p, ".bak") {
				root.WriteFile(p+".bak", b, 0644)
			}
		}
		if err = root.MkdirAll(path.Dir(p), 0755); err == nil {
			err = root.WriteFile(p, []byte(in.Text), 0644)
		}
	case "mkdir":
		err = root.MkdirAll(p, 0755)
	case "rename":
		if _, e := root.Lstat(to); e == nil {
			fail(w, http.StatusConflict, "file_exists")
			return
		}
		err = root.Rename(p, to)
	case "delete":
		if world, e := g.worldDir(); e == nil && g.online() && (p == filepath.Base(world) || strings.HasPrefix(p, filepath.Base(world)+"/")) {
			fail(w, http.StatusConflict, "stop_first")
			return
		}
		err = root.RemoveAll(p)
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err != nil {
		if os.IsNotExist(err) {
			fail(w, http.StatusNotFound, "no_file")
			return
		}
		oops(w, err)
		return
	}
	s.log(a, "file_"+in.Action, "%s: %s", g.info().Name, strings.TrimSuffix(p+" → "+in.To, " → "))
	fi, _ := root.Stat(p)
	at := ""
	if fi != nil {
		at = fileMark(fi)
	}
	reply(w, map[string]any{"ok": true, "time": at})
}

func (s *server) uploadFile(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	q := r.URL.Query()
	p, ok := cleanPath(q.Get("path"))
	if !ok || p == "." {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	root := s.root(w, g)
	if root == nil {
		return
	}
	defer root.Close()
	if fi, err := root.Lstat(p); err == nil && (fi.IsDir() || q.Get("force") != "1") {
		fail(w, http.StatusConflict, "file_exists")
		return
	}
	tmp := path.Join(path.Dir(p), ".mcadmin-"+newID())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		oops(w, err)
		return
	}
	defer root.Remove(tmp)
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, maxWorld))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = root.Rename(tmp, p)
	}
	if err != nil {
		oops(w, err)
		return
	}
	s.log(a, "file_upload", "%s: %s", g.info().Name, p)
	reply(w, map[string]bool{"ok": true})
}

// downloadFolder packs a folder, for example all configuration.
func (s *server) downloadFolder(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	p, ok := cleanPath(r.URL.Query().Get("path"))
	root := s.root(w, g)
	if root == nil {
		return
	}
	defer root.Close()
	if fi, err := root.Stat(p); !ok || err != nil || !fi.IsDir() {
		fail(w, http.StatusNotFound, "no_file")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename*=UTF-8''`+urlEscape(g.id+"-"+strings.ReplaceAll(strings.Trim(p, "."), "/", "-")+".zip"))
	z := zip.NewWriter(w)
	defer z.Close()
	var walk func(d string)
	walk = func(d string) {
		f, err := root.Open(d)
		if err != nil {
			return
		}
		es, _ := f.ReadDir(-1)
		f.Close()
		for _, e := range es {
			n := path.Join(d, e.Name())
			if e.IsDir() {
				walk(n)
				continue
			}
			if !e.Type().IsRegular() || n == "server.properties" || r.Context().Err() != nil {
				continue
			}
			in, err := root.Open(n)
			if err != nil {
				continue
			}
			if out, err := z.Create(strings.TrimPrefix(strings.TrimPrefix(n, p), "/")); err == nil {
				io.Copy(out, in)
			}
			in.Close()
		}
	}
	walk(p)
}
