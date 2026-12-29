package main

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mods of one instance: what is in the directory mods, what it says about itself, whether it fits, and
// adding, switching off, updating and removing.

// modOrigin remembers where a file came from, so that updates can be found.
type modOrigin struct {
	File    string `json:"file"`
	Source  string `json:"source"`
	Project string `json:"project"`
	Release string `json:"release"`
	Pack    bool   `json:"pack,omitempty"` // it belongs to the modpack
}

func (c *Config) originFile(play string) string {
	return filepath.Join(filepath.Dir(play), "mods.json")
}

var originMu sync.Mutex

func (c *Config) origins(play string) []modOrigin {
	p := c.originFile(play)
	if filepath.Base(play) == "previous" { // it lies beside the present state
		p = filepath.Join(filepath.Dir(play), "mods.json")
	}
	out := []modOrigin{}
	if b, err := os.ReadFile(p); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

func (c *Config) addOrigins(play string, list []*modOrigin) error {
	originMu.Lock()
	defer originMu.Unlock()
	all := c.origins(play)
	for _, o := range list {
		if o == nil || o.File == "" {
			continue
		}
		all = slices.DeleteFunc(all, func(x modOrigin) bool { return x.File == o.File })
		all = append(all, *o)
	}
	b, _ := json.MarshalIndent(all, "", " ")
	return writeFile(c.originFile(play), strings.NewReader(string(b)+"\n"))
}

// markPack notes mods of a modpack whose place in a catalogue is not known.
func (c *Config) markPack(play string) error {
	known := map[string]bool{}
	for _, o := range c.origins(play) {
		known[o.File] = true
	}
	list := []*modOrigin{}
	es, _ := os.ReadDir(filepath.Join(play, "mods"))
	for _, e := range es {
		if f := strings.TrimSuffix(e.Name(), ".disabled"); strings.HasSuffix(f, ".jar") && !known[f] {
			list = append(list, &modOrigin{File: f, Source: "file", Pack: true})
		}
	}
	return c.addOrigins(play, list)
}

func (g *Game) modOrigins() []modOrigin { return g.srv.cfg.origins(g.srv.cfg.playDir(g.id)) }

/* ---- what a file says about itself ---- */

type modNeed struct {
	ID    string `json:"id"`
	Range string `json:"range"`
}

type modInfo struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Version string    `json:"version"`
	Text    string    `json:"text"`
	Authors string    `json:"authors,omitempty"`
	URL     string    `json:"url,omitempty"`
	Loaders []string  `json:"loaders"`
	Needs   []modNeed `json:"needs,omitempty"`
	Gives   []string  `json:"-"` // IDs of all mods inside
	Client  bool      `json:"client,omitempty"`
	Logo    string    `json:"-"`
	Sum     string    `json:"-"`
}

// tomlTables reads the simple form of TOML that descriptions of mods use: tables, lists of tables and values.
type tomlTable struct {
	name   string
	values map[string]string
}

func readToml(s string) []tomlTable {
	out := []tomlTable{{"", map[string]string{}}}
	lines := strings.Split(strings.ReplaceAll(s, "\r", ""), "\n")
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if l == "" || l[0] == '#' {
			continue
		}
		if l[0] == '[' {
			name := strings.Trim(strings.TrimSpace(strings.SplitN(l, "#", 2)[0]), "[] ")
			out = append(out, tomlTable{strings.ReplaceAll(strings.ReplaceAll(name, `"`, ""), "'", ""), map[string]string{}})
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		k, v = strings.Trim(strings.TrimSpace(k), `"'`), strings.TrimSpace(v)
		for _, q := range []string{"'''", `"""`} {
			if rest, ok := strings.CutPrefix(v, q); ok {
				for !strings.Contains(rest, q) && i+1 < len(lines) {
					i++
					rest += "\n" + lines[i]
				}
				v, _, _ = strings.Cut(rest, q)
				v = strings.TrimSpace(v)
				q = ""
				goto store
			}
		}
		if v != "" && (v[0] == '"' || v[0] == '\'') {
			if e := strings.IndexByte(v[1:], v[0]); e >= 0 {
				v = v[1 : e+1]
			}
		} else {
			v = strings.TrimSpace(strings.SplitN(v, "#", 2)[0])
		}
	store:
		out[len(out)-1].values[k] = v
	}
	return out
}

func readModJar(p string) (*modInfo, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return nil, updateFail("mod_file", err)
	}
	defer z.Close()
	m := &modInfo{Loaders: []string{}}
	read := func(name string) []byte {
		f, err := z.Open(name)
		if err != nil {
			return nil
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, 4<<20))
		return b
	}
	manifest := func() string { // the version of many mods is only there
		for _, l := range strings.Split(string(read("META-INF/MANIFEST.MF")), "\n") {
			if v, ok := strings.CutPrefix(l, "Implementation-Version:"); ok {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	for _, x := range []struct{ file, loader string }{{"META-INF/neoforge.mods.toml", "neoforge"}, {"META-INF/mods.toml", "forge"}} {
		b := read(x.file)
		if b == nil {
			continue
		}
		m.Loaders = append(m.Loaders, x.loader)
		if m.ID != "" {
			continue
		}
		tables := readToml(string(b))
		for _, t := range tables {
			switch {
			case t.name == "mods":
				m.Gives = append(m.Gives, t.values["modId"])
				if m.ID == "" {
					m.ID, m.Name, m.Version, m.Text, m.Authors, m.URL, m.Logo = t.values["modId"], t.values["displayName"], t.values["version"], t.values["description"], t.values["authors"], t.values["displayURL"], t.values["logoFile"]
				}
			case t.name == "":
				m.Client = t.values["clientSideOnly"] == "true"
				if m.Logo == "" {
					m.Logo = t.values["logoFile"]
				}
			case strings.HasPrefix(t.name, "dependencies"):
				kind := strings.ToLower(t.values["type"])
				if id := t.values["modId"]; id != "" && (t.values["mandatory"] == "true" || kind == "required" || kind == "" && t.values["mandatory"] == "") && strings.ToUpper(t.values["side"]) != "CLIENT" {
					m.Needs = append(m.Needs, modNeed{id, t.values["versionRange"]})
				}
			}
		}
		if strings.Contains(m.Version, "${") {
			m.Version = manifest()
		}
	}
	if b := read("fabric.mod.json"); b != nil {
		var f struct {
			ID, Name, Version, Description, Environment, Icon string
			Contact                                           struct{ Homepage string }
			Depends                                           map[string]any
			Provides                                          []string
		}
		var loose map[string]json.RawMessage
		if json.Unmarshal(b, &loose) == nil { // the icon may be an object
			delete(loose, "authors")
			if len(loose["icon"]) > 0 && loose["icon"][0] != '"' {
				delete(loose, "icon")
			}
			b, _ = json.Marshal(loose)
		}
		m.Loaders = append(m.Loaders, "fabric")
		if json.Unmarshal(b, &f) == nil && m.ID == "" {
			m.ID, m.Name, m.Version, m.Text, m.URL, m.Logo = f.ID, f.Name, f.Version, f.Description, f.Contact.Homepage, f.Icon
			m.Gives = append([]string{f.ID}, f.Provides...)
			m.Client = f.Environment == "client"
			for k, v := range f.Depends {
				r := ""
				switch x := v.(type) {
				case string:
					r = x
				case []any:
					parts := []string{}
					for _, e := range x {
						if t, ok := e.(string); ok {
							parts = append(parts, t)
						}
					}
					r = strings.Join(parts, " || ")
				}
				m.Needs = append(m.Needs, modNeed{k, r})
			}
			slices.SortFunc(m.Needs, func(a, b modNeed) int { return strings.Compare(a.ID, b.ID) })
		}
	}
	if b := read("quilt.mod.json"); b != nil {
		m.Loaders = append(m.Loaders, "quilt")
		var q struct {
			Loader struct {
				ID, Version string
				Metadata    struct{ Name, Description, Icon string }
			} `json:"quilt_loader"`
		}
		if json.Unmarshal(b, &q) == nil && m.ID == "" {
			m.ID, m.Name, m.Version, m.Text, m.Logo = q.Loader.ID, q.Loader.Metadata.Name, q.Loader.Version, q.Loader.Metadata.Description, q.Loader.Metadata.Icon
			m.Gives = []string{q.Loader.ID}
		}
	}
	if b := read("mcmod.info"); b != nil && m.ID == "" { // up to 1.12
		var l []struct{ ModID, Name, Version, Description, URL, LogoFile, MCVersion string }
		if json.Unmarshal(b, &l) != nil {
			var o struct {
				ModList []struct{ ModID, Name, Version, Description, URL, LogoFile, MCVersion string }
			}
			json.Unmarshal(b, &o)
			l = o.ModList
		}
		if len(l) > 0 {
			m.Loaders = append(m.Loaders, "forge")
			m.ID, m.Name, m.Version, m.Text, m.URL, m.Logo, m.Gives = l[0].ModID, l[0].Name, l[0].Version, l[0].Description, l[0].URL, l[0].LogoFile, []string{l[0].ModID}
			if mcForm.MatchString(l[0].MCVersion) {
				m.Needs = append(m.Needs, modNeed{"minecraft", "[" + l[0].MCVersion + "]"})
			}
		}
	}
	for _, f := range z.File { // libraries inside count as present
		if strings.HasPrefix(f.Name, "META-INF/jarjar/") || strings.HasPrefix(f.Name, "META-INF/jars/") {
			if n := strings.TrimSuffix(filepath.Base(f.Name), ".jar"); n != filepath.Base(f.Name) {
				m.Gives = append(m.Gives, "jar:"+strings.ToLower(n))
			}
		}
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	m.Text = shorten(strings.TrimSpace(m.Text), 1500)
	return m, nil
}

/* ---- does it fit ---- */

// inRange compares a version with a range in the form of Maven or of Fabric. known is false when the range is not understood.
func inRange(v, r string) (fits, known bool) {
	r = strings.TrimSpace(r)
	if r == "" || r == "*" || r == "any" {
		return true, true
	}
	if r[0] == '[' || r[0] == '(' {
		for r != "" {
			e := strings.IndexAny(r, "])")
			if e < 0 {
				return false, false
			}
			lowIn, highIn, in := r[0] == '[', r[e] == ']', r[1:e]
			lo, hi, two := strings.Cut(in, ",")
			lo, hi = strings.TrimSpace(lo), strings.TrimSpace(hi)
			if !two {
				hi = lo
			}
			c1, c2 := compareGames(v, lo), compareGames(v, hi)
			if (lo == "" || c1 > 0 || lowIn && c1 == 0) && (hi == "" || c2 < 0 || highIn && c2 == 0) {
				return true, true
			}
			r = strings.TrimLeft(r[e+1:], ", ")
		}
		return false, true
	}
	for _, any := range strings.Split(r, "||") {
		all := true
		for _, p := range strings.Fields(strings.ReplaceAll(any, ",", " ")) {
			op := strings.TrimRight(p, "0123456789.xX*+-abcdefghijklmnopqrstuvwyzABCDEFGHIJKLMNOPQRSTUVWYZ")
			w := strings.TrimSuffix(p[len(op):], "-")
			if w == "" || strings.Trim(w, "0123456789.xX*") != "" && strings.Trim(w[:1], "0123456789") != "" {
				return false, false
			}
			c := compareGames(v, w)
			parts := strings.Split(strings.TrimRight(w, ".xX*"), ".")
			under := func(n int) bool { // the first n numbers are the same
				a := strings.Split(v, ".")
				for i := range n {
					x := "0"
					if i < len(a) {
						x = a[i]
					}
					if i < len(parts) && x != parts[i] {
						return false
					}
				}
				return true
			}
			ok := false
			switch op {
			case ">=":
				ok = c >= 0
			case ">":
				ok = c > 0
			case "<=":
				ok = c <= 0
			case "<":
				ok = c < 0
			case "~":
				ok = c >= 0 && under(min(2, len(parts)))
			case "^":
				ok = c >= 0 && under(1)
			case "", "=":
				if ok = c == 0; strings.ContainsAny(w, "xX*") {
					ok = under(len(parts))
				}
			default:
				return false, false
			}
			all = all && ok
		}
		if all {
			return true, true
		}
	}
	return false, true
}

// fitsLoader tells whether an instance can run a mod for these loaders.
func (n *instance) fitsLoader(l []string) bool {
	return len(l) == 0 || slices.Contains(l, n.Loader) || n.Loader == "quilt" && slices.Contains(l, "fabric") || n.Loader == "neoforge" && n.MC == "1.20.1" && slices.Contains(l, "forge")
}

// unfit returns the reason why a mod does not belong into an instance, empty when it does.
func (n *instance) unfit(m *modInfo) (code, detail string) {
	if n.Loader == "vanilla" {
		return "mod_vanilla", ""
	}
	if m.ID == "" && len(m.Loaders) == 0 {
		return "", "" // a library without a description
	}
	if !n.fitsLoader(m.Loaders) {
		return "mod_loader", strings.Join(m.Loaders, ", ")
	}
	for _, d := range m.Needs {
		if d.ID == "minecraft" {
			if ok, known := inRange(n.MC, d.Range); known && !ok {
				return "mod_game", d.Range
			}
		}
	}
	return "", ""
}

/* ---- the list ---- */

type modRow struct {
	*modInfo
	File    string     `json:"file"`
	Size    int64      `json:"size"`
	Time    time.Time  `json:"time"`
	On      bool       `json:"on"`
	Broken  bool       `json:"broken,omitempty"`
	Unfit   string     `json:"unfit,omitempty"`
	Why     string     `json:"why,omitempty"`
	Missing []string   `json:"missing,omitempty"`
	Twice   bool       `json:"twice,omitempty"`
	Origin  *modOrigin `json:"origin,omitempty"`
	Logo    bool       `json:"logo"`
}

type modShelf struct {
	mu   sync.Mutex
	seen map[string]*modInfo // by the path, size and time

	newer   []modNews
	checked time.Time
}

// modNews is a newer file for a mod.
type modNews struct {
	File    string `json:"file"`
	Name    string `json:"name"`
	Source  string `json:"source"`
	Project string `json:"project"`
	Release string `json:"release"`
	New     string `json:"new"`
}

func (g *Game) modsDir() string { return filepath.Join(g.srv.cfg.playDir(g.id), "mods") }

var modFileForm = regexp.MustCompile(`^[^/\\\x00-\x1f]{1,200}\.jar(\.disabled)?$`)

func (g *Game) modList() ([]modRow, error) {
	es, err := os.ReadDir(g.modsDir())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	n, origins := g.info(), g.modOrigins()
	out := []modRow{}
	g.mods.mu.Lock()
	defer g.mods.mu.Unlock()
	fresh := map[string]*modInfo{}
	for _, e := range es {
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() || !modFileForm.MatchString(e.Name()) {
			continue
		}
		x := modRow{File: e.Name(), Size: fi.Size(), Time: fi.ModTime().UTC(), On: strings.HasSuffix(e.Name(), ".jar")}
		key := fmt.Sprintf("%s|%d|%d", strings.TrimSuffix(e.Name(), ".disabled"), fi.Size(), fi.ModTime().UnixNano())
		m := g.mods.seen[key]
		if m == nil {
			if m, err = readModJar(filepath.Join(g.modsDir(), e.Name())); err != nil {
				m = &modInfo{Name: e.Name(), Loaders: []string{}, Text: err.Error()}
				x.Broken = true
			}
		}
		fresh[key] = m
		if x.modInfo = m; m.Name == "" {
			c := *m
			c.Name = strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".disabled"), ".jar")
			x.modInfo = &c
		}
		x.Logo = m.Logo != ""
		if x.On && !x.Broken {
			x.Unfit, x.Why = n.unfit(m)
		}
		for i := range origins {
			if origins[i].File == strings.TrimSuffix(e.Name(), ".disabled") {
				x.Origin = &origins[i]
			}
		}
		out = append(out, x)
	}
	g.mods.seen = fresh
	have := map[string]int{"minecraft": 1, "java": 1, "neoforge": 1, "forge": 1, "fml": 1, "fabricloader": 1, "fabric-loader": 1, "quilt_loader": 1, "mixinextras": 1, "lowcodefml": 1, "javafml": 1}
	inside := []string{}
	for _, x := range out {
		if x.On {
			for i, id := range x.Gives {
				if rest, ok := strings.CutPrefix(id, "jar:"); ok {
					inside = append(inside, plainID(rest))
				} else if have[id]++; i > 0 && have[id] > 1 { // more names of one file are not two files
					have[id]--
				}
			}
		}
	}
	for i := range out {
		x := &out[i]
		if !x.On {
			continue
		}
		x.Twice = x.ID != "" && have[x.ID] > 1
		for _, d := range x.Needs {
			if have[d.ID] == 0 && !slices.ContainsFunc(inside, func(f string) bool { return strings.Contains(f, plainID(d.ID)) }) && !strings.HasPrefix(d.ID, "fabric-") {
				x.Missing = append(x.Missing, d.ID)
			}
		}
	}
	slices.SortFunc(out, func(a, b modRow) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

func plainID(s string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(s))
}

func (s *server) getMods(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	l, err := g.modList()
	if err != nil {
		oops(w, err)
		return
	}
	g.mods.mu.Lock()
	newer, at := append([]modNews{}, g.mods.newer...), g.mods.checked
	g.mods.mu.Unlock()
	fi, err := os.Stat(filepath.Join(s.cfg.serverDir(g.id), "previous"))
	reply(w, map[string]any{"mods": l, "newer": newer, "checked": at, "previous": err == nil && fi.IsDir(), "waits": g.waits()})
}

// waits tells whether files of mods have changed since the start of the running game.
func (g *Game) waits() bool {
	g.mu.RLock()
	since, on := g.since, g.conn != nil
	g.mu.RUnlock()
	return on && modTime(g.modsDir()).Unix() > since
}

func (s *server) getModLogo(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	f := r.URL.Query().Get("file")
	if !modFileForm.MatchString(f) {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	p := filepath.Join(g.modsDir(), f)
	m, err := readModJar(p)
	if err != nil || m.Logo == "" {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	z, err := zip.OpenReader(p)
	if err != nil {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	defer z.Close()
	in, err := z.Open(strings.TrimPrefix(m.Logo, "/"))
	if err != nil {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	defer in.Close()
	b, _ := io.ReadAll(io.LimitReader(in, 4<<20))
	kind := http.DetectContentType(b)
	if !strings.HasPrefix(kind, "image/") {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(b)
}

/* ---- adding and updating ---- */

// findRelease returns one version of a mod with its address.
func (s *server) findRelease(ctx context.Context, source, project, id string) (*release, error) {
	switch source {
	case "curseforge":
		n, _ := strconv.ParseInt(id, 10, 64)
		l, err := s.curseFiles(ctx, []int64{n})
		if err != nil {
			return nil, err
		}
		if f := l[n]; f != nil && strconv.FormatInt(f.ModID, 10) == project {
			r := f.release()
			return &r, nil
		}
	case "modrinth":
		var v modrinthVersion
		if err := s.fetchJSON(ctx, http.MethodGet, modrinthAPI+"/version/"+url.PathEscape(id), nil, &v); err != nil {
			return nil, err
		}
		if v.ProjectID == project {
			r := v.release()
			return &r, nil
		}
	}
	return nil, updateFail("mod_release", nil)
}

// fitting picks the newest version of a mod for an instance, a finished one before a trial.
func (s *server) fitting(ctx context.Context, n *instance, source, project string) (*release, error) {
	l, err := s.releases(ctx, source, project, n.MC, n.Loader)
	if err != nil {
		return nil, err
	}
	l = slices.DeleteFunc(l, func(r release) bool { return !n.fitsRelease(&r) })
	if len(l) == 0 {
		return nil, updateFail("mod_none", nil)
	}
	i := max(0, slices.IndexFunc(l, func(r release) bool { return r.Type == "release" }))
	return &l[i], nil
}

func (n *instance) fitsRelease(r *release) bool {
	return slices.Contains(r.Versions, n.MC) && n.fitsLoader(slices.DeleteFunc(slices.Clone(r.Loaders), func(l string) bool { return !slices.Contains(loaderWords, l) }))
}

type modPlan struct {
	Source  string   `json:"source"`
	Project string   `json:"project"`
	Release *release `json:"release"`
	Needed  bool     `json:"needed"` // because of another one
	Have    string   `json:"have,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// plan collects a mod with everything it needs and is not here yet.
func (g *Game) planMod(ctx context.Context, source, project, id string) ([]modPlan, error) {
	n, s := g.info(), g.srv
	have := g.modOrigins()
	out, seen := []modPlan{}, map[string]bool{}
	var add func(project, id string, needed bool, deep int) error
	add = func(project, id string, needed bool, deep int) error {
		if seen[project] || deep > 6 {
			return nil
		}
		seen[project] = true
		p := modPlan{Source: source, Project: project, Needed: needed}
		for _, o := range have {
			if o.Source == source && o.Project == project {
				p.Have = o.File
			}
		}
		if needed && p.Have != "" {
			return nil
		}
		var err error
		if id != "" {
			p.Release, err = s.findRelease(ctx, source, project, id)
		} else {
			p.Release, err = s.fitting(ctx, &n, source, project)
		}
		if err != nil {
			if !needed {
				return err
			}
			p.Error, _ = codeOf(err)
			out = append(out, p)
			return nil
		}
		if p.Release.Locked {
			p.Error = "mod_locked"
		} else if !n.fitsRelease(p.Release) {
			p.Error = "mod_unfit"
		}
		out = append(out, p)
		for _, d := range p.Release.Needs {
			if err := add(d, "", true, deep+1); err != nil {
				return err
			}
		}
		return nil
	}
	return out, errors.Join(add(project, id, false, 0))
}

func (g *Game) putMod(ctx context.Context, p modPlan) error {
	name := p.Release.File
	if !modFileForm.MatchString(name) {
		return updateFail("mod_file", errors.New(name))
	}
	if err := os.MkdirAll(g.modsDir(), 0755); err != nil {
		return err
	}
	algo := ""
	if p.Release.SHA1 != "" {
		algo = "sha1"
	}
	tmp := filepath.Join(g.modsDir(), "."+name+".new")
	defer os.Remove(tmp)
	if err := g.srv.download(ctx, p.Release.Link, tmp, algo, p.Release.SHA1, nil); err != nil {
		return err
	}
	if _, err := readModJar(tmp); err != nil {
		return err
	}
	pack := false
	for _, o := range g.modOrigins() {
		pack = pack || p.Have != "" && o.File == p.Have && o.Pack
	}
	if p.Have != "" && p.Have != name {
		os.Remove(filepath.Join(g.modsDir(), p.Have))
		os.Remove(filepath.Join(g.modsDir(), p.Have+".disabled"))
		g.dropOrigin(p.Have)
	}
	if err := os.Rename(tmp, filepath.Join(g.modsDir(), name)); err != nil {
		return err
	}
	return g.srv.cfg.addOrigins(g.srv.cfg.playDir(g.id), []*modOrigin{{File: name, Source: p.Source, Project: p.Project, Release: p.Release.ID, Pack: pack}})
}

func (g *Game) dropOrigin(file string) {
	originMu.Lock()
	defer originMu.Unlock()
	play := g.srv.cfg.playDir(g.id)
	all := slices.DeleteFunc(g.srv.cfg.origins(play), func(o modOrigin) bool { return o.File == strings.TrimSuffix(file, ".disabled") })
	b, _ := json.MarshalIndent(all, "", " ")
	writeFile(g.srv.cfg.originFile(play), strings.NewReader(string(b)+"\n"))
}

func fileSum(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// recognize finds files of unknown origin in Modrinth by their sums.
func (g *Game) recognize(ctx context.Context) error {
	known, pack := map[string]bool{}, map[string]bool{}
	for _, o := range g.modOrigins() {
		known[o.File], pack[o.File] = o.Project != "", o.Pack
	}
	l, err := g.modList()
	if err != nil {
		return err
	}
	sums, by := []string{}, map[string]string{}
	for _, m := range l {
		f := strings.TrimSuffix(m.File, ".disabled")
		if !known[f] {
			if s := fileSum(filepath.Join(g.modsDir(), m.File)); s != "" {
				sums, by[s] = append(sums, s), f
			}
		}
	}
	if len(sums) == 0 {
		return nil
	}
	found := map[string]modrinthVersion{}
	if err := g.srv.fetchJSON(ctx, http.MethodPost, modrinthAPI+"/version_files", map[string]any{"hashes": sums, "algorithm": "sha1"}, &found); err != nil {
		return err
	}
	out := []*modOrigin{}
	for s, v := range found {
		if f := by[strings.ToLower(s)]; f != "" {
			out = append(out, &modOrigin{File: f, Source: "modrinth", Project: v.ProjectID, Release: v.ID, Pack: pack[f]})
		}
	}
	return g.srv.cfg.addOrigins(g.srv.cfg.playDir(g.id), out)
}

// checkMods looks for newer versions of all mods with a known origin.
func (g *Game) checkMods(ctx context.Context) error {
	if err := g.recognize(ctx); err != nil {
		return err
	}
	n, list := g.info(), g.modOrigins()
	names := map[string]string{}
	if l, err := g.modList(); err == nil {
		for _, m := range l {
			names[strings.TrimSuffix(m.File, ".disabled")] = m.Name
		}
	}
	var mu sync.Mutex
	out := []modNews{}
	key, _ := g.srv.db.option(curseKeyOption)
	err := parallel(ctx, len(list), 6, func(ctx context.Context, i int) error {
		o := list[i]
		if names[o.File] == "" || o.Source == "curseforge" && key == "" {
			return nil
		}
		r, err := g.srv.fitting(ctx, &n, o.Source, o.Project)
		if err != nil || r.ID == o.Release {
			return ctx.Err()
		}
		old, err := g.srv.findRelease(ctx, o.Source, o.Project, o.Release)
		if err == nil && r.Date.After(old.Date) {
			mu.Lock()
			out = append(out, modNews{o.File, names[o.File], o.Source, o.Project, r.ID, r.Name})
			mu.Unlock()
		}
		return ctx.Err()
	})
	if err != nil {
		return err
	}
	slices.SortFunc(out, func(a, b modNews) int { return strings.Compare(a.Name, b.Name) })
	g.mods.mu.Lock()
	g.mods.newer, g.mods.checked = out, time.Now().UTC()
	g.mods.mu.Unlock()
	return nil
}

func (s *server) postMods(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct {
		Action, Source, Project, Release string
		Files                            []string
		Force                            bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	for _, f := range in.Files {
		if !modFileForm.MatchString(f) {
			fail(w, http.StatusBadRequest, "bad_name")
			return
		}
	}
	ctx := context.WithoutCancel(r.Context())
	name := g.info().Name
	var err error
	switch in.Action {
	case "plan":
		if !goodProject(in.Source, in.Project) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		l, err := g.planMod(r.Context(), in.Source, in.Project, in.Release)
		if err != nil {
			gameFail(w, err)
			return
		}
		reply(w, l)
		return
	case "install":
		if !goodProject(in.Source, in.Project) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		var l []modPlan
		if l, err = g.planMod(ctx, in.Source, in.Project, in.Release); err != nil {
			break
		}
		for _, p := range l {
			if p.Error != "" && !p.Needed && !(in.Force && p.Error == "mod_unfit") {
				err = updateFail(p.Error, nil)
				break
			}
			if p.Error != "" && p.Error != "mod_unfit" {
				continue
			}
			if err = g.putMod(ctx, p); err != nil {
				break
			}
			s.log(a, "mod_install", "%s: %s", name, p.Release.File)
		}
	case "update":
		g.mods.mu.Lock()
		todo := slices.Clone(g.mods.newer)
		g.mods.mu.Unlock()
		for _, m := range todo {
			if len(in.Files) > 0 && !slices.Contains(in.Files, m.File) {
				continue
			}
			var x *release
			if x, err = s.findRelease(ctx, m.Source, m.Project, m.Release); err != nil {
				break
			}
			if x.Locked {
				err = updateFail("mod_locked", errors.New(m.Name))
				break
			}
			if err = g.putMod(ctx, modPlan{Source: m.Source, Project: m.Project, Release: x, Have: m.File}); err != nil {
				break
			}
			s.log(a, "mod_update", "%s: %s → %s", name, m.File, x.File)
			g.mods.mu.Lock()
			g.mods.newer = slices.DeleteFunc(g.mods.newer, func(o modNews) bool { return o.File == m.File })
			g.mods.mu.Unlock()
		}
	case "check":
		err = g.checkMods(ctx)
	case "on", "off", "remove":
		for _, f := range in.Files {
			p := filepath.Join(g.modsDir(), f)
			switch plain := strings.TrimSuffix(f, ".disabled"); in.Action {
			case "on":
				err = os.Rename(p, filepath.Join(g.modsDir(), plain))
			case "off":
				err = os.Rename(p, filepath.Join(g.modsDir(), plain+".disabled"))
			case "remove":
				if err = os.Remove(p); err == nil {
					g.dropOrigin(f)
				}
			}
			if err != nil {
				break
			}
		}
		s.log(a, "mod_"+in.Action, "%s: %s", name, shorten(strings.Join(in.Files, ", "), 500))
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err != nil {
		if os.IsNotExist(err) {
			err = updateFail("mod_gone", nil)
		}
		gameFail(w, err)
		return
	}
	s.hub.markState()
	reply(w, map[string]bool{"ok": true, "restart": g.online()})
}

// uploadMod takes a mod from the computer of the administrator. One that does not fit needs a confirmation.
func (s *server) uploadMod(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	name := r.URL.Query().Get("file")
	if !modFileForm.MatchString(name) || strings.HasPrefix(name, ".") {
		fail(w, http.StatusBadRequest, "mod_file")
		return
	}
	if err := os.MkdirAll(g.modsDir(), 0755); err != nil {
		oops(w, err)
		return
	}
	tmp := filepath.Join(g.modsDir(), "."+name+".upload")
	defer os.Remove(tmp)
	if err := writeFile(tmp, http.MaxBytesReader(w, r.Body, 1<<30)); err != nil {
		oops(w, err)
		return
	}
	m, err := readModJar(tmp)
	if err != nil {
		gameFail(w, err)
		return
	}
	n := g.info()
	if code, detail := n.unfit(m); code != "" && r.URL.Query().Get("force") != "1" {
		failDetail(w, http.StatusConflict, code, detail)
		return
	}
	if err := os.Rename(tmp, filepath.Join(g.modsDir(), name)); err != nil {
		oops(w, err)
		return
	}
	g.dropOrigin(name)
	s.cfg.addOrigins(s.cfg.playDir(g.id), []*modOrigin{{File: name, Source: "file"}})
	s.log(a, "mod_upload", "%s: %s", n.Name, name)
	reply(w, map[string]any{"ok": true, "name": m.Name, "restart": g.online()})
}
