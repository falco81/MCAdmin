package main

import (
	"archive/zip"
	"context"
	"encoding/json"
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
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Making instances: from a modpack of a catalogue, from an archive, or an empty one with a loader. The work
// goes on in the background and everybody sees its progress. An instance appears only when it is complete.

type job struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"` // install, upgrade, loader or copy
	Name   string    `json:"name"`
	Icon   string    `json:"icon,omitempty"`
	Step   string    `json:"step"` // wait, look, files, unpack, java, loader, finish, done, failed
	Text   string    `json:"text,omitempty"`
	Done   int64     `json:"done"` // bytes
	Whole  int64     `json:"whole"`
	Files  int       `json:"files"`
	Of     int       `json:"of"`
	Error  string    `json:"error,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Server string    `json:"server,omitempty"`
	Time   time.Time `json:"time"`
	By     string    `json:"by"`

	Missing []missingFile `json:"missing,omitempty"`
	stop    context.CancelFunc
}

// missingFile is a mod whose author does not allow other programs to download it.
type missingFile struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type jobs struct {
	mu   sync.Mutex
	list []*job
	turn sync.Mutex // one work at a time
	told time.Time
}

func (s *server) jobList() []job {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	out := []job{}
	for _, j := range s.jobs.list {
		out = append(out, *j)
	}
	return out
}

// step changes a job and tells browsers, not more often than they can follow.
func (s *server) step(j *job, f func()) {
	s.jobs.mu.Lock()
	was := j.Step
	f()
	due := j.Step != was || time.Since(s.jobs.told) > 400*time.Millisecond
	if due {
		s.jobs.told = time.Now()
	}
	s.jobs.mu.Unlock()
	if due {
		s.hub.broadcast("jobs", s.jobList())
	}
}

func (s *server) startJob(kind, name, icon, by string, work func(ctx context.Context, j *job) error) *job {
	ctx, stop := context.WithCancel(s.ctx)
	j := &job{ID: newID(), Kind: kind, Name: name, Icon: icon, Step: "wait", Time: time.Now().UTC(), By: by, stop: stop}
	s.jobs.mu.Lock()
	if s.jobs.list = append(s.jobs.list, j); len(s.jobs.list) > 12 {
		s.jobs.list = slices.DeleteFunc(s.jobs.list, func(o *job) bool {
			return (o.Step == "done" || o.Step == "failed") && o != j && time.Since(o.Time) > time.Minute
		})
	}
	s.jobs.mu.Unlock()
	s.hub.broadcast("jobs", s.jobList())
	go func() {
		defer stop()
		s.jobs.turn.Lock()
		defer s.jobs.turn.Unlock()
		err := ctx.Err()
		if err == nil {
			err = work(ctx, j)
		}
		if ctx.Err() != nil && err != nil {
			err = updateFail("job_stopped", nil)
		}
		s.step(j, func() {
			j.Time = time.Now().UTC()
			if j.Step = "done"; err != nil {
				j.Step = "failed"
				j.Error, j.Detail = codeOf(err)
				var no *refusal
				if errors.As(err, &no) {
					j.Error, j.Detail = no.code, no.detail
				}
				log.Printf("%s %s: %v", kind, name, err)
			}
		})
		s.hub.markState()
	}()
	return j
}

/* ---- putting a pack together ---- */

// wantedFile is one file that has to be downloaded into an instance.
type wantedFile struct {
	Path, URL, Algo, Sum string
	Size                 int64
	Origin               *modOrigin
}

type assembly struct {
	s   *server
	j   *job
	n   *instance
	dir string
}

func (a *assembly) fetch(ctx context.Context, list []wantedFile) error {
	total := int64(0)
	for _, f := range list {
		total += f.Size
	}
	a.s.step(a.j, func() { a.j.Step, a.j.Done, a.j.Whole, a.j.Files, a.j.Of = "files", 0, total, 0, len(list) })
	var done atomic.Int64
	origins := make([]*modOrigin, len(list))
	err := parallel(ctx, len(list), 6, func(ctx context.Context, i int) error {
		f := list[i]
		p := path.Clean(strings.ReplaceAll(strings.TrimPrefix(f.Path, "./"), `\`, "/"))
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			return updateFail("pack_archive", fmt.Errorf("%q", f.Path))
		}
		to := filepath.Join(a.dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
			return err
		}
		if err := a.s.download(ctx, f.URL, to, f.Algo, f.Sum, func(n int64) {
			x := done.Add(n)
			a.s.step(a.j, func() { a.j.Done = min(x, max(total, 1)) })
		}); err != nil {
			return err
		}
		if f.Origin != nil && path.Dir(p) == "mods" {
			f.Origin.File = path.Base(p)
			origins[i] = f.Origin
		}
		a.s.step(a.j, func() { a.j.Files++; a.j.Text = path.Base(p) })
		return nil
	})
	if err != nil {
		return err
	}
	return a.s.cfg.addOrigins(a.dir, origins)
}

// ftb reads the list of files that the catalogue of FTB publishes for a version.
func (a *assembly) ftb(ctx context.Context, id, version string) error {
	var v struct {
		Name    string
		Targets []ftbTarget
		Specs   struct{ Recommended int }
		Files   []struct {
			Name, Path, URL, SHA1 string
			Size                  int64
			ClientOnly            bool
			Type                  string
			Mirrors               []string
			CurseForge            *struct{ Project, File int64 }
		}
	}
	if err := a.s.fetchJSON(ctx, http.MethodGet, ftbAPI+"/modpack/"+id+"/"+version, nil, &v); err != nil {
		return err
	}
	for _, t := range v.Targets {
		switch t.Type {
		case "game":
			a.n.MC = t.Version
		case "modloader":
			a.n.Loader, a.n.LoaderV = t.Name, t.Version
		case "runtime":
			if n := compareGames(t.Version, "0"); n > 0 {
				a.n.Java = n
				if strings.HasPrefix(t.Version, "1.8") {
					a.n.Java = 8
				}
			}
		}
	}
	a.n.Pack.Version = v.Name
	if a.n.Memory == 0 {
		a.n.Memory = v.Specs.Recommended
	}
	list, ask := []wantedFile{}, []int64{}
	for _, f := range v.Files {
		if f.ClientOnly {
			continue
		}
		w := wantedFile{Path: path.Join(f.Path, f.Name), URL: f.URL, Algo: "sha1", Sum: f.SHA1, Size: f.Size}
		if f.CurseForge != nil && f.CurseForge.File > 0 {
			w.Origin = &modOrigin{Source: "curseforge", Project: strconv.FormatInt(f.CurseForge.Project, 10), Release: strconv.FormatInt(f.CurseForge.File, 10), Pack: true}
			if w.URL == "" {
				ask = append(ask, f.CurseForge.File)
			}
		}
		if w.URL == "" && len(f.Mirrors) > 0 {
			w.URL = f.Mirrors[0]
		}
		list = append(list, w)
	}
	if len(ask) > 0 {
		have, err := a.s.curseFiles(ctx, ask)
		if err != nil {
			return err
		}
		out := list[:0]
		for _, w := range list {
			if w.URL == "" && w.Origin != nil {
				id, _ := strconv.ParseInt(w.Origin.Release, 10, 64)
				if f := have[id]; f != nil && f.DownloadURL != nil {
					w.URL = *f.DownloadURL
				} else {
					a.miss(path.Base(w.Path), w.Origin.Project, w.Origin.Release)
					continue
				}
			}
			if w.URL != "" {
				out = append(out, w)
			}
		}
		list = out
	}
	return a.fetch(ctx, list)
}

func (a *assembly) miss(name, project, file string) {
	a.s.step(a.j, func() {
		a.j.Missing = append(a.j.Missing, missingFile{name, "https://www.curseforge.com/projects/" + project + "?file=" + file})
	})
}

// curse takes the archive for servers when the author has made one, otherwise the list of mods of the pack.
func (a *assembly) curse(ctx context.Context, id, version string) error {
	n, _ := strconv.ParseInt(version, 10, 64)
	have, err := a.s.curseFiles(ctx, []int64{n})
	if err != nil {
		return err
	}
	f := have[n]
	if f == nil || strconv.FormatInt(f.ModID, 10) != id {
		return updateFail("pack_version", nil)
	}
	r := f.release()
	a.n.Pack.Version = r.Name
	if len(r.Versions) > 0 {
		a.n.MC = r.Versions[0]
	}
	if len(r.Loaders) > 0 {
		a.n.Loader = r.Loaders[0]
	}
	if f.ServerPackFileID > 0 {
		more, err := a.s.curseFiles(ctx, []int64{f.ServerPackFileID})
		if err != nil {
			return err
		}
		if x := more[f.ServerPackFileID]; x != nil && x.DownloadURL != nil {
			err := a.archive(ctx, x.release())
			var u *updateError
			if err == nil || !errors.As(err, &u) || u.code != "pack_unknown" {
				return err
			}
			// The archive has only a script. The list of the pack says what belongs in.
			if err := os.RemoveAll(a.dir); err != nil {
				return err
			}
			if err := os.MkdirAll(a.dir, 0755); err != nil {
				return err
			}
		}
	}
	if r.Link == "" {
		return updateFail("pack_locked", nil)
	}
	return a.archive(ctx, r)
}

func (a *assembly) modrinth(ctx context.Context, version string) error {
	var v modrinthVersion
	if err := a.s.fetchJSON(ctx, http.MethodGet, modrinthAPI+"/version/"+version, nil, &v); err != nil {
		return err
	}
	if v.ProjectID != a.n.Pack.ID || v.file() == nil {
		return updateFail("pack_version", nil)
	}
	a.n.Pack.Version = v.VersionNumber
	return a.archive(ctx, v.release())
}

func (a *assembly) archive(ctx context.Context, r release) error {
	p := filepath.Join(filepath.Dir(a.dir), ".pack.zip")
	defer os.Remove(p)
	a.s.step(a.j, func() { a.j.Step, a.j.Text, a.j.Done, a.j.Whole, a.j.Files, a.j.Of = "files", r.File, 0, r.Size, 0, 1 })
	algo := ""
	if r.SHA1 != "" {
		algo = "sha1"
	}
	if err := a.s.download(ctx, r.Link, p, algo, r.SHA1, func(n int64) { a.s.step(a.j, func() { a.j.Done += n }) }); err != nil {
		return err
	}
	return a.unpack(ctx, p)
}

// unpack recognizes the kind of an archive: a pack of CurseForge or Modrinth, or files of a server.
func (a *assembly) unpack(ctx context.Context, file string) error {
	a.s.step(a.j, func() { a.j.Step, a.j.Text = "unpack", "" })
	z, err := zip.OpenReader(file)
	if err != nil {
		return updateFail("pack_archive", err)
	}
	defer z.Close()
	read := func(name string) []byte {
		f, err := z.Open(name)
		if err != nil {
			return nil
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, 64<<20))
		return b
	}
	if b := read("modrinth.index.json"); b != nil {
		return a.mrpack(ctx, &z.Reader, b)
	}
	if b := read("manifest.json"); b != nil {
		var m curseManifest
		if json.Unmarshal(b, &m) == nil && m.ManifestType == "minecraftModpack" {
			return a.curseClient(ctx, &z.Reader, &m)
		}
	}
	root := serverRoot(&z.Reader)
	if err := unpackZip(ctx, &z.Reader, root, a.dir, 64<<30, nil); err != nil {
		return err
	}
	detect(a.dir, a.n)
	if a.n.MC == "" || a.n.Loader == "" || a.n.Loader != "vanilla" && a.n.LoaderV == "" {
		return updateFail("pack_unknown", nil)
	}
	return nil
}

// serverRoot is the folder in which the files of the server lie.
func serverRoot(z *zip.Reader) string {
	marks := []string{"mods/", "config/", "server.properties", "libraries/", "eula.txt", "run.sh", "startserver.sh", "start.sh", "variables.txt", "server.jar"}
	best, score := "", 0
	seen := map[string]map[string]bool{}
	for _, f := range z.File {
		n := strings.ReplaceAll(f.Name, `\`, "/")
		for _, root := range []string{"", func() string { r, _, ok := strings.Cut(n, "/"); return map[bool]string{true: r + "/"}[ok] }()} {
			rest := strings.TrimPrefix(n, root)
			for _, m := range marks {
				if rest == m || strings.HasSuffix(m, "/") && strings.HasPrefix(rest, m) {
					if seen[root] == nil {
						seen[root] = map[string]bool{}
					}
					seen[root][m] = true
				}
			}
		}
	}
	for r, l := range seen {
		if len(l) > score || len(l) == score && len(r) < len(best) {
			best, score = r, len(l)
		}
	}
	return best
}

var (
	installerName = regexp.MustCompile(`^(neoforge|forge)-(?:(1\.\d+(?:\.\d+)?)-)?([\d.]+(?:-beta)?)(?:-[\d.]+)?-installer\.jar$`)
	scriptValue   = regexp.MustCompile(`(?m)^\s*(?:export |set |SET )?"?(MINECRAFT_VERSION|MC_VERSION|MODLOADER|MODLOADER_VERSION|LOADER_VERSION|NEOFORGE_VERSION|FORGE_VERSION|FABRIC_VERSION|FABRIC_LOADER_VERSION|QUILT_VERSION|JAVA_ARGS)"?\s*=\s*"?([^"\r\n]*)"?`)
	forgePath     = regexp.MustCompile(`net/minecraftforge/forge/(1\.\d+(?:\.\d+)?)-([\d.]+)`)
	neoPath       = regexp.MustCompile(`net/neoforged/neoforge/(\d[\w.-]*)`)
	oldNeoPath    = regexp.MustCompile(`net/neoforged/forge/(1\.20\.1)-([\d.]+)`)
	oldForgeJar   = regexp.MustCompile(`^(?:minecraft)?forge-(1\.\d+(?:\.\d+)?)-([\d.]+)`)
	vanillaJar    = regexp.MustCompile(`^minecraft_server[._-](\d+\.\d+(?:\.\d+)?)\.jar$`)
)

// gameOfNeo turns a version of NeoForge into the version of the game.
func gameOfNeo(v string) string {
	p := strings.Split(v, ".")
	if len(p) < 3 {
		return ""
	}
	if n, _ := strconv.Atoi(p[0]); n >= 26 {
		if p[2] != "0" && len(p) > 3 {
			return strings.Join(p[:3], ".")
		}
		return strings.Join(p[:2], ".")
	}
	if p[1] == "0" {
		return "1." + p[0]
	}
	return "1." + p[0] + "." + p[1]
}

// detect finds out the version of the game and its loader from files of a server.
func detect(dir string, n *instance) {
	set := func(loader, mc, v string) {
		if v != "" && n.LoaderV == "" {
			n.Loader, n.LoaderV = loader, v
			if mc != "" {
				n.MC = mc
			}
		}
	}
	paths := []string{}
	for _, p := range []string{"libraries/net/neoforged/neoforge/*", "libraries/net/neoforged/forge/*", "libraries/net/minecraftforge/forge/*"} {
		l, _ := filepath.Glob(filepath.Join(dir, p, "unix_args.txt"))
		for _, x := range l {
			paths = append(paths, filepath.ToSlash(x))
		}
	}
	for _, x := range paths {
		if m := oldNeoPath.FindStringSubmatch(x); m != nil {
			set("neoforge", m[1], m[2])
		} else if m := neoPath.FindStringSubmatch(x); m != nil {
			set("neoforge", gameOfNeo(m[1]), m[1])
		} else if m := forgePath.FindStringSubmatch(x); m != nil {
			set("forge", m[1], m[2])
		}
	}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if m := installerName.FindStringSubmatch(e.Name()); m != nil {
			mc := m[2]
			if m[1] == "neoforge" {
				mc = gameOfNeo(m[3])
			}
			set(m[1], mc, m[3])
		} else if m := oldForgeJar.FindStringSubmatch(e.Name()); m != nil {
			set("forge", m[1], m[2])
		}
	}
	values := map[string]string{}
	for _, e := range es {
		if fi, err := e.Info(); err != nil || !fi.Mode().IsRegular() || fi.Size() > 256<<10 || !slices.Contains([]string{".sh", ".txt", ".bat", ".cfg", ".properties", ".ps1"}, filepath.Ext(e.Name())) {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		for _, m := range scriptValue.FindAllStringSubmatch(string(b), -1) {
			if v := strings.TrimSpace(m[2]); v != "" && !strings.ContainsAny(v, "$%") && values[m[1]] == "" {
				values[m[1]] = v
			}
		}
	}
	if n.MC == "" {
		for _, k := range []string{"MINECRAFT_VERSION", "MC_VERSION"} {
			if mcForm.MatchString(values[k]) {
				n.MC = values[k]
			}
		}
	}
	if v := values["NEOFORGE_VERSION"]; v != "" {
		set("neoforge", gameOfNeo(v), v)
	}
	for k, l := range map[string]string{"FORGE_VERSION": "forge", "FABRIC_VERSION": "fabric", "FABRIC_LOADER_VERSION": "fabric", "QUILT_VERSION": "quilt"} {
		if v := values[k]; v != "" {
			mc, rest, ok := strings.Cut(v, "-")
			if ok && mcForm.MatchString(mc) {
				set(l, mc, rest)
			} else {
				set(l, "", v)
			}
		}
	}
	if l := strings.ToLower(values["MODLOADER"]); slices.Contains(loaderWords, l) {
		v := values["MODLOADER_VERSION"]
		if v == "" {
			v = values["LOADER_VERSION"]
		}
		set(l, "", v)
	}
	for _, e := range es { // a server without any mods
		if m := vanillaJar.FindStringSubmatch(e.Name()); m != nil && n.MC == "" {
			n.MC = m[1]
		}
	}
	if n.MC == "" && isFile(filepath.Join(dir, "server.jar")) {
		n.MC = jarGame(filepath.Join(dir, "server.jar"))
	}
	if n.Loader == "" && n.MC != "" {
		if l, _ := filepath.Glob(filepath.Join(dir, "mods", "*.jar")); len(l) == 0 {
			n.Loader = "vanilla"
		}
	}
}

// jarGame reads the version from the program of the game.
func jarGame(p string) string {
	z, err := zip.OpenReader(p)
	if err != nil {
		return ""
	}
	defer z.Close()
	f, err := z.Open("version.json")
	if err != nil {
		return ""
	}
	defer f.Close()
	var v struct{ ID, Name string }
	if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&v) != nil {
		return ""
	}
	for _, x := range []string{v.ID, v.Name} {
		if mcForm.MatchString(x) {
			return x
		}
	}
	return ""
}

type curseManifest struct {
	ManifestType string
	Name         string
	Version      string
	Overrides    string
	Minecraft    struct {
		Version    string
		ModLoaders []struct {
			ID      string
			Primary bool
		}
	}
	Files []struct {
		ProjectID, FileID int64
		Required          *bool
	}
}

func (a *assembly) curseClient(ctx context.Context, z *zip.Reader, m *curseManifest) error {
	a.n.MC = m.Minecraft.Version
	for _, l := range m.Minecraft.ModLoaders {
		if k, v, ok := strings.Cut(l.ID, "-"); ok && (l.Primary || a.n.LoaderV == "") {
			a.n.Loader, a.n.LoaderV = k, strings.TrimPrefix(v, m.Minecraft.Version+"-")
		}
	}
	if a.n.Pack != nil && a.n.Pack.Version == "" {
		a.n.Pack.Version = m.Version
		if a.n.Pack.Name == "" {
			a.n.Pack.Name = m.Name
		}
	}
	if m.Overrides == "" {
		m.Overrides = "overrides"
	}
	if err := unpackZip(ctx, z, strings.Trim(m.Overrides, "/")+"/", a.dir, 64<<30, nil); err != nil {
		return err
	}
	ids := []int64{}
	for _, f := range m.Files {
		if f.Required == nil || *f.Required {
			ids = append(ids, f.FileID)
		}
	}
	have, err := a.s.curseFiles(ctx, ids)
	if err != nil {
		return err
	}
	list, sums := []wantedFile{}, []string{}
	for _, f := range m.Files {
		x := have[f.FileID]
		if x == nil || x.onlyClient() {
			continue
		}
		r := x.release()
		if r.Link == "" {
			a.miss(r.File, r.Project, r.ID)
			continue
		}
		folder := "mods"
		if strings.HasSuffix(r.File, ".zip") {
			folder = "resourcepacks"
		}
		list = append(list, wantedFile{Path: folder + "/" + r.File, URL: r.Link, Algo: "sha1", Sum: r.SHA1, Size: r.Size, Origin: &modOrigin{Source: "curseforge", Project: r.Project, Release: r.ID, Pack: true}})
		sums = append(sums, r.SHA1)
	}
	hidden := a.s.clientOnly(ctx, sums)
	list = slices.DeleteFunc(list, func(f wantedFile) bool {
		return hidden[strings.ToLower(f.Sum)] || strings.HasPrefix(f.Path, "resourcepacks/")
	})
	return a.fetch(ctx, list)
}

// clientOnly asks Modrinth which files are of no use on a server. Without an answer nothing is left out.
func (s *server) clientOnly(ctx context.Context, sums []string) map[string]bool {
	out := map[string]bool{}
	sums = slices.DeleteFunc(slices.Clone(sums), func(x string) bool { return x == "" })
	if len(sums) == 0 {
		return out
	}
	by := map[string]modrinthVersion{}
	if err := s.fetchJSON(ctx, http.MethodPost, modrinthAPI+"/version_files", map[string]any{"hashes": sums, "algorithm": "sha1"}, &by); err != nil {
		log.Printf("sides of mods: %v", err)
		return out
	}
	ids := []string{}
	for _, v := range by {
		if !slices.Contains(ids, v.ProjectID) {
			ids = append(ids, v.ProjectID)
		}
	}
	side := map[string]string{}
	for part := range slices.Chunk(ids, 100) {
		b, _ := json.Marshal(part)
		var l []struct {
			ID         string
			ServerSide string `json:"server_side"`
		}
		if err := s.fetchJSON(ctx, http.MethodGet, modrinthAPI+"/projects?ids="+urlEscape(string(b)), nil, &l); err != nil {
			return out
		}
		for _, p := range l {
			side[p.ID] = p.ServerSide
		}
	}
	for sum, v := range by {
		if side[v.ProjectID] == "unsupported" {
			out[strings.ToLower(sum)] = true
		}
	}
	return out
}

func (a *assembly) mrpack(ctx context.Context, z *zip.Reader, index []byte) error {
	var m struct {
		Name         string
		VersionID    string `json:"versionId"`
		Dependencies map[string]string
		Files        []struct {
			Path      string
			Hashes    struct{ SHA1, SHA512 string }
			Env       struct{ Server string }
			Downloads []string
			FileSize  int64
		}
	}
	if err := json.Unmarshal(index, &m); err != nil {
		return updateFail("pack_archive", err)
	}
	a.n.MC, a.n.Loader = m.Dependencies["minecraft"], "vanilla"
	for k, l := range map[string]string{"neoforge": "neoforge", "forge": "forge", "fabric-loader": "fabric", "quilt-loader": "quilt"} {
		if v := m.Dependencies[k]; v != "" {
			a.n.Loader, a.n.LoaderV = l, v
		}
	}
	if a.n.Pack != nil && a.n.Pack.Version == "" {
		a.n.Pack.Version = m.VersionID
		if a.n.Pack.Name == "" {
			a.n.Pack.Name = m.Name
		}
	}
	for _, root := range []string{"overrides/", "server-overrides/"} {
		if err := unpackZip(ctx, z, root, a.dir, 64<<30, nil); err != nil {
			return err
		}
	}
	list := []wantedFile{}
	for _, f := range m.Files {
		if f.Env.Server == "unsupported" || len(f.Downloads) == 0 {
			continue
		}
		w := wantedFile{Path: f.Path, URL: f.Downloads[0], Algo: "sha512", Sum: f.Hashes.SHA512, Size: f.FileSize}
		if p := strings.Split(f.Downloads[0], "/"); len(p) > 6 && p[3] == "data" { // cdn.modrinth.com/data/PROJECT/versions/VERSION/file
			w.Origin = &modOrigin{Source: "modrinth", Project: p[4], Release: p[6], Pack: true}
		}
		list = append(list, w)
	}
	return a.fetch(ctx, list)
}

// complete adds Java, the loader and what every instance has.
func (a *assembly) complete(ctx context.Context, eula bool) error {
	n := a.n
	if !goodGame(n.MC, n.Loader) || loaderNames[n.Loader] == "" {
		return updateFail("pack_unknown", errors.New(strings.TrimSpace(n.MC+" "+n.Loader)))
	}
	if n.Loader == "vanilla" {
		n.LoaderV = ""
	}
	major := n.Java
	if major == 0 {
		if major = a.s.wantedJava(ctx, n.MC); major != usualJava(n.MC) {
			n.Java = major
		}
	}
	a.s.step(a.j, func() {
		a.j.Step, a.j.Text, a.j.Done, a.j.Whole, a.j.Files, a.j.Of = "java", "Java "+strconv.Itoa(major), 0, 0, 0, 0
	})
	if err := a.s.installJava(ctx, major, false, func(k int64) { a.s.step(a.j, func() { a.j.Done += k }) }); err != nil {
		return err
	}
	a.s.step(a.j, func() { a.j.Step, a.j.Text, a.j.Done = "loader", n.label(), 0 })
	if _, err := launch(a.dir); err != nil {
		if err := a.s.installLoader(ctx, n, a.dir, func(l string) { a.s.step(a.j, func() { a.j.Text = l }) }); err != nil {
			return err
		}
	}
	a.s.step(a.j, func() { a.j.Step, a.j.Text = "finish", "" })
	if eula {
		if err := os.WriteFile(filepath.Join(a.dir, "eula.txt"), []byte("# Accepted by "+a.j.By+" in MCAdmin, https://aka.ms/MinecraftEULA\neula=true\n"), 0644); err != nil {
			return err
		}
	}
	if n.Pack != nil { // everything that has come with the pack belongs to it
		if err := a.s.cfg.markPack(a.dir); err != nil {
			return err
		}
	}
	if n.Memory == 0 {
		n.Memory = map[bool]int{true: 2048, false: 6144}[n.Loader == "vanilla"]
	}
	return nil
}

/* ---- new instances ---- */

type wishedServer struct {
	Name, MC, Loader, LoaderV string
	Source, ID, Version       string
	PackName, Icon            string
	Memory                    int
	EULA, Start               bool
	World                     *newWorld
	From                      string // another instance

	file string // an uploaded archive
}

func (s *server) makeInstance(a *Admin, in wishedServer) *job {
	kind := "install"
	if in.From != "" {
		kind = "copy"
	}
	return s.startJob(kind, in.Name, in.Icon, a.Name, func(ctx context.Context, j *job) error {
		if in.file != "" {
			defer os.Remove(in.file)
		}
		s.step(j, func() { j.Step = "look" })
		base := filepath.Join(s.cfg.GameDir, "servers")
		if err := os.MkdirAll(base, 0755); err != nil {
			return err
		}
		tmp, err := os.MkdirTemp(base, ".new-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		os.Chmod(tmp, 0755)
		n := &instance{Name: in.Name, MC: in.MC, Loader: in.Loader, LoaderV: in.LoaderV, Memory: in.Memory, Created: time.Now().UTC(), Every: 24, Keep: 7, Snapshot: time.Now().UTC()}
		w := &assembly{s: s, j: j, n: n, dir: filepath.Join(tmp, "game")}
		if err := os.Mkdir(w.dir, 0755); err != nil {
			return err
		}
		switch {
		case in.From != "":
			g := s.game(in.From)
			if g == nil {
				return &refusal{"no_server", ""}
			}
			o := g.info()
			o.ID, o.Name, o.Auto, o.Created, o.Memory = "", in.Name, false, n.Created, in.Memory
			*n = o
			thaw, err := g.still(ctx)
			if err != nil {
				return err
			}
			err = copyTree(s.cfg.playDir(g.id), w.dir, func(rel string) bool {
				return rel == "logs" || rel == "crash-reports" || path.Base(rel) == "session.lock"
			})
			thaw()
			if err != nil {
				return err
			}
			copyFile(s.cfg.originFile(s.cfg.playDir(g.id)), s.cfg.originFile(w.dir))
		case in.file != "":
			n.Pack = &packRef{Source: "file", Name: in.PackName}
			err = w.unpack(ctx, in.file)
		case in.Source != "":
			n.Pack = &packRef{Source: in.Source, ID: in.ID, File: in.Version, Name: in.PackName, Icon: in.Icon}
			err = w.pack(ctx)
		}
		if in.MC != "" && in.file != "" { // the administrator knows it better than the archive
			n.MC, n.Loader, n.LoaderV = in.MC, in.Loader, in.LoaderV
			var u *updateError
			if errors.As(err, &u) && u.code == "pack_unknown" {
				err = nil
			}
		}
		if err != nil {
			return err
		}
		if err := w.complete(ctx, in.EULA || in.From != ""); err != nil {
			return err
		}
		conf := &gameConfig{}
		if b, err := os.ReadFile(filepath.Join(w.dir, "server.properties")); err == nil {
			conf = parseGameConfig(b)
		}
		conf.set("server-port", strconv.Itoa(s.cfg.Port))
		conf.drop("server-ip") // both IPv4 and IPv6
		if in.World != nil {
			in.World.write(conf)
		}
		if err := writeFile(filepath.Join(w.dir, "server.properties"), strings.NewReader(strings.Join(conf.lines, "\n")+"\n")); err != nil {
			return err
		}
		s.making.Lock()
		defer s.making.Unlock()
		n.ID = s.cfg.newID(in.Name)
		n.Version = n.label()
		b, _ := json.MarshalIndent(n, "", "  ")
		if err := os.WriteFile(filepath.Join(tmp, "instance.json"), append(b, '\n'), 0644); err != nil {
			return err
		}
		if err := os.Rename(tmp, s.cfg.serverDir(n.ID)); err != nil {
			return err
		}
		if in.World != nil {
			s.db.setJSONOption("wish:"+n.ID, in.World)
			s.db.setJSONOption("start:"+n.ID, in.World.Start)
		}
		if g := s.game(in.From); g != nil {
			rules := g.rules.current().clone()
			for _, k := range []string{restartRule, worldRule} { // a copy must not lose its world by surprise
				x := rules.Rules[k]
				x.On = false
				rules.Rules[k] = x
			}
			s.db.setJSONOption("rules:"+n.ID, rules)
			g.auto.mu.Lock()
			s.db.setJSONOption("messages:"+n.ID, g.auto.rules)
			s.db.setOption("messages_ready:"+n.ID, messagesReady)
			g.auto.mu.Unlock()
		}
		if err := s.addGame(n); err != nil {
			return err
		}
		s.step(j, func() { j.Server = n.ID })
		s.applyBans(ctx)
		s.db.addAudit(a.Name, "server_create", fmt.Sprintf("%s (%s), %s", n.Name, n.ID, n.label()))
		if !isFile(s.clientJar(n.MC)) {
			s.fetchPictures()
		}
		if in.Start {
			return s.game(n.ID).start(context.WithoutCancel(ctx))
		}
		return nil
	})
}

func (a *assembly) pack(ctx context.Context) error {
	p := a.n.Pack
	switch p.Source {
	case "ftb":
		return a.ftb(ctx, p.ID, p.File)
	case "curseforge":
		return a.curse(ctx, p.ID, p.File)
	case "modrinth":
		return a.modrinth(ctx, p.File)
	}
	return updateFail("source_unknown", errors.New(p.Source))
}

/* ---- another version of the pack ---- */

// keptFiles stay when a pack changes its version: the world, players and settings of the server.
var keptFiles = []string{"server.properties", "eula.txt", "ops.json", "whitelist.json", "banned-ips.json", "banned-players.json", "usercache.json", "usernamecache.json", "server-icon.png", "logs", "backups"}

// upgradePack changes the version of the pack, or only of the loader. The world stays and the previous state too.
// upgradePack moves an instance to another version of its modpack, of the loader, or of the game without mods.
func (s *server) upgradePack(a *Admin, g *Game, version, loaderV, mc string) *job {
	n := g.info()
	icon := ""
	if n.Pack != nil {
		icon = n.Pack.Icon
	}
	return s.startJob("upgrade", n.Name, icon, a.Name, func(ctx context.Context, j *job) error {
		s.step(j, func() { j.Step, j.Server = "look", g.id })
		home, play := s.cfg.serverDir(g.id), s.cfg.playDir(g.id)
		tmp, err := os.MkdirTemp(home, ".next-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		w := &assembly{s: s, j: j, n: &n, dir: filepath.Join(tmp, "game")}
		if err := os.Mkdir(w.dir, 0755); err != nil {
			return err
		}
		if version != "" {
			if n.Pack == nil {
				return updateFail("pack_none", nil)
			}
			p := *n.Pack
			p.File, p.Version = version, ""
			n.Pack, n.Loader, n.LoaderV, n.Java = &p, "", "", 0
			if err := w.pack(ctx); err != nil {
				return err
			}
		} else if mc != "" {
			n.MC, n.Java = mc, 0
		} else {
			n.LoaderV = loaderV
		}
		if err := w.complete(ctx, false); err != nil {
			return err
		}
		free, err := g.hold("upgrade")
		if err != nil {
			return err
		}
		defer free()
		ran := g.online()
		if err := g.keepCopy(ctx, "-upgrade"); err != nil {
			return err
		}
		if ran {
			if st := g.now(); st != nil && len(st.Players) > 0 {
				g.say(ctx, "", "The server stops in 20 seconds for an upgrade.")
				time.Sleep(20 * time.Second)
			}
			if err := g.stop(ctx); err != nil {
				return err
			}
		}
		if version == "" { // only the loader changes: its new files go over the old ones
			if err := os.RemoveAll(filepath.Join(play, "libraries")); err != nil {
				return err
			}
			if err := copyTree(w.dir, play, nil); err != nil {
				return err
			}
		} else {
			world, err := g.worldDir()
			if err != nil {
				return err
			}
			keep := append(slices.Clone(keptFiles), filepath.Base(world))
			own := []string{}
			for _, o := range s.cfg.origins(play) { // mods that the administrator has added
				if !o.Pack {
					own = append(own, o.File)
				}
			}
			old := filepath.Join(home, "previous")
			if err := os.RemoveAll(old); err != nil {
				return err
			}
			if err := os.Rename(play, old); err != nil {
				return err
			}
			back := func(why error) error {
				for _, k := range keep { // what has moved already
					if _, err := os.Lstat(filepath.Join(old, k)); os.IsNotExist(err) {
						os.Rename(filepath.Join(play, k), filepath.Join(old, k))
					}
				}
				os.RemoveAll(play)
				os.Rename(old, play)
				return why
			}
			copyFile(filepath.Join(home, "instance.json"), filepath.Join(home, "previous.json")) // for the way back
			if err := os.Rename(w.dir, play); err != nil {
				return back(err)
			}
			for _, k := range keep {
				if _, err := os.Lstat(filepath.Join(old, k)); err != nil {
					continue
				}
				os.RemoveAll(filepath.Join(play, k))
				if err := os.Rename(filepath.Join(old, k), filepath.Join(play, k)); err != nil {
					return back(err)
				}
			}
			os.MkdirAll(filepath.Join(play, "mods"), 0755)
			for _, f := range own {
				copyFile(filepath.Join(old, "mods", f), filepath.Join(play, "mods", f))
			}
			from := s.cfg.origins(old)
			s.cfg.addOrigins(play, slices.Collect(func(yield func(*modOrigin) bool) {
				for i := range from {
					if !from[i].Pack && !yield(&from[i]) {
						return
					}
				}
			}))
		}
		if err := g.change(func(x *instance) {
			x.MC, x.Loader, x.LoaderV, x.Java, x.Pack = n.MC, n.Loader, n.LoaderV, n.Java, n.Pack
		}); err != nil {
			return err
		}
		s.db.addAudit(a.Name, "server_upgrade", n.Name+": "+n.label())
		if !isFile(s.clientJar(n.MC)) {
			s.fetchPictures()
		}
		if ran {
			return g.start(context.WithoutCancel(ctx))
		}
		return nil
	})
}

// goBack returns the files from before the last upgrade of the pack. The world of now stays, the one from that
// time is among the copies.
func (g *Game) goBack(ctx context.Context) error {
	home, play := g.srv.cfg.serverDir(g.id), g.srv.cfg.playDir(g.id)
	old := filepath.Join(home, "previous")
	if fi, err := os.Stat(old); err != nil || !fi.IsDir() {
		return &refusal{"no_previous", ""}
	}
	if g.online() {
		return &refusal{"stop_first", ""}
	}
	free, err := g.hold("upgrade")
	if err != nil {
		return err
	}
	defer free()
	world, err := g.worldDir()
	if err != nil {
		return err
	}
	for _, k := range append(slices.Clone(keptFiles), filepath.Base(world)) {
		if _, err := os.Lstat(filepath.Join(play, k)); err == nil {
			os.RemoveAll(filepath.Join(old, k))
			if err := os.Rename(filepath.Join(play, k), filepath.Join(old, k)); err != nil {
				return err
			}
		}
	}
	aside := filepath.Join(home, ".aside")
	os.RemoveAll(aside)
	if err := os.Rename(play, aside); err != nil {
		return err
	}
	if err := os.Rename(old, play); err != nil {
		os.Rename(aside, play)
		return err
	}
	if err := os.Rename(aside, old); err != nil {
		return err
	}
	was := &instance{}
	b, _ := os.ReadFile(filepath.Join(home, "previous.json"))
	json.Unmarshal(b, was)
	copyFile(filepath.Join(home, "instance.json"), filepath.Join(home, "previous.json"))
	return g.change(func(x *instance) {
		if was.MC != "" && was.Pack != nil {
			x.MC, x.Loader, x.LoaderV, x.Java, x.Pack = was.MC, was.Loader, was.LoaderV, was.Java, was.Pack
			return
		}
		n := instance{}
		detect(play, &n)
		if n.MC != "" && n.LoaderV != "" {
			x.MC, x.Loader, x.LoaderV, x.Java = n.MC, n.Loader, n.LoaderV, 0
		}
	})
}

/* ---- the web interface ---- */

func (s *server) getPacks(w http.ResponseWriter, r *http.Request, _ *Admin) {
	q := r.URL.Query()
	from, _ := strconv.Atoi(q.Get("from"))
	l, n, err := s.searchPacks(r.Context(), q.Get("source"), query{Text: cleanText(q.Get("q")), MC: q.Get("mc"), Loader: q.Get("loader"), Sort: q.Get("by"), From: max(0, from), Size: 24})
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, map[string]any{"items": l, "total": n})
}

func (s *server) getReleases(w http.ResponseWriter, r *http.Request, _ *Admin) {
	q := r.URL.Query()
	l, err := s.releases(r.Context(), q.Get("source"), q.Get("id"), q.Get("mc"), q.Get("loader"))
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, l)
}

func (s *server) getDescription(w http.ResponseWriter, r *http.Request, _ *Admin) {
	q := r.URL.Query()
	t, err := s.describe(r.Context(), q.Get("source"), q.Get("id"))
	if err != nil {
		gameFail(w, err)
		return
	}
	reply(w, map[string]string{"text": t})
}

// getChoices lists versions of the game, or versions of a loader for one of them.
func (s *server) getChoices(w http.ResponseWriter, r *http.Request, _ *Admin) {
	q := r.URL.Query()
	if mc := q.Get("mc"); mc != "" {
		if !mcForm.MatchString(mc) {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		l, err := s.loaderVersions(r.Context(), q.Get("loader"), mc)
		if err != nil {
			gameFail(w, err)
			return
		}
		reply(w, l)
		return
	}
	l, err := s.mojangGames(r.Context())
	if err != nil {
		gameFail(w, err)
		return
	}
	if q.Get("all") == "1" { // with previews, for instances without mods
		type game struct {
			ID   string    `json:"id"`
			Kind string    `json:"kind"`
			Time time.Time `json:"time"`
		}
		all := []game{}
		for _, v := range l {
			if (v.Type == "release" || v.Type == "snapshot") && previewForm.MatchString(v.ID) && !v.ReleaseTime.Before(time.Date(2012, 3, 29, 0, 0, 0, 0, time.UTC)) { // older ones have no server to download
				all = append(all, game{v.ID, v.Type, v.ReleaseTime})
			}
		}
		reply(w, all)
		return
	}
	out := []string{}
	for _, v := range l {
		if v.Type == "release" && mcForm.MatchString(v.ID) {
			out = append(out, v.ID)
		}
	}
	reply(w, out)
}

func (s *server) getJobs(w http.ResponseWriter, r *http.Request, _ *Admin) { reply(w, s.jobList()) }

func (s *server) postJobs(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct{ Action, ID string }
	if !readJSON(w, r, &in) {
		return
	}
	s.jobs.mu.Lock()
	for _, j := range s.jobs.list {
		if j.ID == in.ID && in.Action == "stop" {
			j.stop()
		}
	}
	if in.Action == "clear" {
		s.jobs.list = slices.DeleteFunc(s.jobs.list, func(j *job) bool { return j.Step == "done" || j.Step == "failed" })
	}
	s.jobs.mu.Unlock()
	s.hub.broadcast("jobs", s.jobList())
	reply(w, map[string]bool{"ok": true})
}

func goodServerName(n string) bool { return n != "" && utf8.RuneCountInString(n) <= 60 }

// uploadPack makes an instance from an archive that the browser sends.
func (s *server) uploadPack(w http.ResponseWriter, r *http.Request, a *Admin) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "bad_origin")
		return
	}
	q := r.URL.Query()
	memory, _ := strconv.Atoi(q.Get("memory"))
	in := wishedServer{Name: cleanText(q.Get("name")), PackName: shorten(cleanText(q.Get("file")), 100), MC: q.Get("mc"), Loader: q.Get("loader"), LoaderV: q.Get("version"), Memory: memory, EULA: q.Get("eula") == "1", Start: q.Get("start") == "1"}
	if !goodServerName(in.Name) {
		fail(w, http.StatusBadRequest, "bad_name")
		return
	}
	if err := in.check(); err != nil {
		gameFail(w, err)
		return
	}
	if err := os.MkdirAll(s.cfg.GameDir, 0755); err != nil {
		oops(w, err)
		return
	}
	in.file = filepath.Join(s.cfg.GameDir, ".upload-"+newID()+".zip")
	if err := writeFile(in.file, http.MaxBytesReader(w, r.Body, maxWorld)); err != nil {
		oops(w, err)
		return
	}
	reply(w, map[string]string{"job": s.makeInstance(a, in).ID})
}

var loaderVersionForm = regexp.MustCompile(`^[0-9][0-9A-Za-z.+_-]{0,40}$`)

func (in *wishedServer) check() error {
	if !in.EULA && in.From == "" {
		return &refusal{"eula_needed", ""}
	}
	if in.MC != "" && (!goodGame(in.MC, in.Loader) || loaderNames[in.Loader] == "" || in.Loader != "vanilla" && !loaderVersionForm.MatchString(in.LoaderV)) ||
		in.Memory != 0 && (in.Memory < 512 || in.Memory > 1<<20) || in.Source != "" && (!goodProject(in.Source, in.ID) || !wordID.MatchString(in.Version)) {
		return &refusal{"bad_value", ""}
	}
	if in.World != nil {
		return in.World.valid()
	}
	return nil
}
