package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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

// Catalogues of modpacks and mods: Feed The Beast, CurseForge and Modrinth, all in one form.

type project struct {
	Source    string    `json:"source"`
	ID        string    `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	Text      string    `json:"text"`
	Author    string    `json:"author"`
	Icon      string    `json:"icon"`
	URL       string    `json:"url"`
	Downloads int64     `json:"downloads"`
	Updated   time.Time `json:"updated"`
	Versions  []string  `json:"versions"` // of the game
	Loaders   []string  `json:"loaders"`
	Kinds     []string  `json:"kinds"` // categories
	Side      string    `json:"side,omitempty"`
}

// release is one version of a project.
type release struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Type     string    `json:"type"` // release, beta, alpha
	Date     time.Time `json:"date"`
	Versions []string  `json:"versions"`
	Loaders  []string  `json:"loaders"`
	Size     int64     `json:"size"`
	Memory   int       `json:"memory,omitempty"`

	File    string   `json:"file,omitempty"` // name of the file
	Link    string   `json:"-"`
	SHA1    string   `json:"-"`
	Server  int64    `json:"-"` // CurseForge: another file with the server
	Needs   []string `json:"needs,omitempty"`
	Project string   `json:"-"`
	Locked  bool     `json:"locked,omitempty"` // the author does not allow downloads by other programs
}

var loaderWords = []string{"neoforge", "forge", "fabric", "quilt"}

/* ---- CurseForge ---- */

const (
	curseMods, cursePacks = 6, 4471
)

type curseFile struct {
	ID, ModID        int64
	DisplayName      string
	FileName         string
	ReleaseType      int
	FileDate         time.Time
	FileLength       int64
	DownloadURL      *string `json:"downloadUrl"`
	GameVersions     []string
	ServerPackFileID int64 `json:"serverPackFileId"`
	Hashes           []struct {
		Value string
		Algo  int
	}
	Dependencies []struct {
		ModID        int64
		RelationType int
	}
	IsAvailable bool
}

type curseMod struct {
	ID            int64
	Slug, Name    string
	Summary       string
	DownloadCount float64
	DateModified  time.Time
	Links         struct{ WebsiteURL string }
	Authors       []struct{ Name string }
	Logo          *struct{ ThumbnailURL, URL string }
	Categories    []struct {
		ID   int
		Slug string
	}
	LatestFilesIndexes []struct {
		GameVersion string
		ModLoader   *int
	}
}

var curseLoaders = map[int]string{1: "forge", 4: "fabric", 5: "quilt", 6: "neoforge"}

func (m *curseMod) project() project {
	p := project{Source: "curseforge", ID: strconv.FormatInt(m.ID, 10), Slug: m.Slug, Name: m.Name, Text: m.Summary, Downloads: int64(m.DownloadCount), Updated: m.DateModified, URL: m.Links.WebsiteURL, Versions: []string{}, Loaders: []string{}, Kinds: []string{}}
	if len(m.Authors) > 0 {
		p.Author = m.Authors[0].Name
	}
	if m.Logo != nil {
		if p.Icon = m.Logo.ThumbnailURL; p.Icon == "" {
			p.Icon = m.Logo.URL
		}
	}
	for _, c := range m.Categories {
		p.Kinds = append(p.Kinds, kindOf(c.Slug))
	}
	for _, f := range m.LatestFilesIndexes {
		if mcForm.MatchString(f.GameVersion) && !slices.Contains(p.Versions, f.GameVersion) {
			p.Versions = append(p.Versions, f.GameVersion)
		}
		if f.ModLoader != nil {
			if l := curseLoaders[*f.ModLoader]; l != "" && !slices.Contains(p.Loaders, l) {
				p.Loaders = append(p.Loaders, l)
			}
		}
	}
	slices.SortFunc(p.Versions, func(a, b string) int { return compareGames(b, a) })
	slices.Sort(p.Kinds)
	p.Kinds = slices.Compact(p.Kinds)
	return p
}

func (f *curseFile) release() release {
	r := release{ID: strconv.FormatInt(f.ID, 10), Name: f.DisplayName, Type: map[int]string{1: "release", 2: "beta", 3: "alpha"}[f.ReleaseType], Date: f.FileDate, Size: f.FileLength, File: filepath.Base(f.FileName),
		Versions: []string{}, Loaders: []string{}, Server: f.ServerPackFileID, Project: strconv.FormatInt(f.ModID, 10)}
	for _, v := range f.GameVersions {
		if l := strings.ToLower(v); slices.Contains(loaderWords, l) {
			r.Loaders = append(r.Loaders, l)
		} else if mcForm.MatchString(v) {
			r.Versions = append(r.Versions, v)
		}
	}
	for _, h := range f.Hashes {
		if h.Algo == 1 {
			r.SHA1 = h.Value
		}
	}
	for _, d := range f.Dependencies {
		if d.RelationType == 3 {
			r.Needs = append(r.Needs, strconv.FormatInt(d.ModID, 10))
		}
	}
	if f.DownloadURL != nil {
		r.Link = *f.DownloadURL
	}
	r.Locked = r.Link == ""
	return r
}

// onlyClient tells files that the author has marked for computers of players only.
func (f *curseFile) onlyClient() bool {
	return slices.Contains(f.GameVersions, "Client") && !slices.Contains(f.GameVersions, "Server")
}

type query struct {
	Text, MC, Loader, Kind, Sort string
	From, Size                   int
}

func (s *server) curseSearch(ctx context.Context, class int, q query) ([]project, int, error) {
	v := url.Values{"gameId": {"432"}, "classId": {strconv.Itoa(class)}, "sortOrder": {"desc"}, "index": {strconv.Itoa(q.From)}, "pageSize": {strconv.Itoa(min(50, q.Size))}}
	v.Set("sortField", map[string]string{"updated": "3", "name": "4", "downloads": "6"}[q.Sort])
	if q.Sort == "" {
		v.Set("sortField", "2") // popularity
	}
	if q.Sort == "name" {
		v.Set("sortOrder", "asc")
	}
	if q.Text != "" {
		v.Set("searchFilter", q.Text)
	}
	if q.MC != "" {
		v.Set("gameVersion", q.MC)
	}
	for n, l := range curseLoaders {
		if l == q.Loader && q.MC != "" { // the service takes a loader only with a version
			v.Set("modLoaderType", strconv.Itoa(n))
		}
	}
	if q.Kind != "" {
		if id := curseKinds[q.Kind]; id > 0 {
			v.Set("categoryId", strconv.Itoa(id))
		}
	}
	var a struct {
		Data       []curseMod
		Pagination struct{ TotalCount int }
	}
	if err := s.fetchJSON(ctx, http.MethodGet, curseAPI+"/mods/search?"+v.Encode(), nil, &a); err != nil {
		return nil, 0, err
	}
	out := []project{}
	for _, m := range a.Data {
		out = append(out, m.project())
	}
	return out, min(10000, a.Pagination.TotalCount), nil
}

func (s *server) curseFiles(ctx context.Context, ids []int64) (map[int64]*curseFile, error) {
	out := map[int64]*curseFile{}
	for part := range slices.Chunk(ids, 400) {
		var a struct{ Data []*curseFile }
		if err := s.fetchJSON(ctx, http.MethodPost, curseAPI+"/mods/files", map[string]any{"fileIds": part}, &a); err != nil {
			return nil, err
		}
		for _, f := range a.Data {
			out[f.ID] = f
		}
	}
	return out, nil
}

/* ---- Modrinth ---- */

type modrinthFile struct {
	Hashes   struct{ SHA1, SHA512 string }
	URL      string
	Filename string
	Primary  bool
	Size     int64
}

type modrinthVersion struct {
	ID            string
	ProjectID     string `json:"project_id"`
	Name          string
	VersionNumber string    `json:"version_number"`
	VersionType   string    `json:"version_type"`
	DatePublished time.Time `json:"date_published"`
	GameVersions  []string  `json:"game_versions"`
	Loaders       []string
	Files         []modrinthFile
	Dependencies  []struct {
		ProjectID      string `json:"project_id"`
		DependencyType string `json:"dependency_type"`
	}
}

func (v *modrinthVersion) file() *modrinthFile {
	if len(v.Files) == 0 {
		return nil
	}
	return &v.Files[max(0, slices.IndexFunc(v.Files, func(f modrinthFile) bool { return f.Primary }))]
}

func (v *modrinthVersion) release() release {
	r := release{ID: v.ID, Name: v.VersionNumber, Type: v.VersionType, Date: v.DatePublished, Versions: v.GameVersions, Loaders: v.Loaders, Project: v.ProjectID}
	if f := v.file(); f != nil {
		r.File, r.Link, r.SHA1, r.Size = filepath.Base(f.Filename), f.URL, f.Hashes.SHA1, f.Size
	}
	for _, d := range v.Dependencies {
		if d.DependencyType == "required" && d.ProjectID != "" {
			r.Needs = append(r.Needs, d.ProjectID)
		}
	}
	return r
}

func (s *server) modrinthSearch(ctx context.Context, kind string, q query) ([]project, int, error) {
	facets := [][]string{{"project_type:" + kind}}
	if q.MC != "" {
		facets = append(facets, []string{"versions:" + q.MC})
	}
	if q.Loader != "" {
		facets = append(facets, []string{"categories:" + q.Loader})
	}
	if q.Kind != "" && modrinthKinds[q.Kind] != "" {
		facets = append(facets, []string{"categories:" + modrinthKinds[q.Kind]})
	}
	if kind == "mod" {
		facets = append(facets, []string{"server_side:required", "server_side:optional", "server_side:unknown"})
	}
	f, _ := json.Marshal(facets)
	v := url.Values{"facets": {string(f)}, "limit": {strconv.Itoa(min(100, q.Size))}, "offset": {strconv.Itoa(q.From)}, "query": {q.Text}}
	if i := map[string]string{"updated": "updated", "downloads": "downloads"}[q.Sort]; i != "" {
		v.Set("index", i)
	} else if q.Text == "" {
		v.Set("index", "downloads")
	}
	var a struct {
		Hits []struct {
			ProjectID     string `json:"project_id"`
			Slug, Title   string
			Description   string
			Author        string
			IconURL       string `json:"icon_url"`
			Downloads     int64
			DateModified  time.Time `json:"date_modified"`
			Versions      []string
			Categories    []string
			ServerSide    string `json:"server_side"`
			DisplayGroups []string
		}
		TotalHits int `json:"total_hits"`
	}
	if err := s.fetchJSON(ctx, http.MethodGet, modrinthAPI+"/search?"+v.Encode(), nil, &a); err != nil {
		return nil, 0, err
	}
	out := []project{}
	for _, h := range a.Hits {
		p := project{Source: "modrinth", ID: h.ProjectID, Slug: h.Slug, Name: h.Title, Text: h.Description, Author: h.Author, Icon: h.IconURL, Downloads: h.Downloads, Updated: h.DateModified, URL: "https://modrinth.com/" + kind + "/" + h.Slug, Side: h.ServerSide, Versions: []string{}, Loaders: []string{}, Kinds: []string{}}
		for _, v := range h.Versions {
			if mcForm.MatchString(v) {
				p.Versions = append(p.Versions, v)
			}
		}
		slices.Reverse(p.Versions)
		for _, c := range h.Categories {
			if slices.Contains(loaderWords, c) {
				p.Loaders = append(p.Loaders, c)
			} else if k := kindOf(c); k != "other" && !slices.Contains(p.Kinds, k) {
				p.Kinds = append(p.Kinds, k)
			}
		}
		out = append(out, p)
	}
	return out, a.TotalHits, nil
}

/* ---- Feed The Beast ---- */

type ftbTarget struct{ Name, Version, Type string }

type ftbPack struct {
	ID          int64
	Name, Slug  string
	Synopsis    string
	Description string
	Updated     int64
	Installs    int64
	Private     bool
	Art         []struct{ URL, Type string }
	Authors     []struct{ Name string }
	Tags        []struct{ Name string }
	Versions    []struct {
		ID       int64
		Name     string
		Type     string
		Released int64
		Updated  int64
		Private  bool
		Specs    struct{ Minimum, Recommended int }
		Targets  []ftbTarget
	}
}

type ftbShelf struct {
	mu    sync.Mutex
	at    time.Time
	packs []*ftbPack
}

func (p *ftbPack) project() project {
	x := project{Source: "ftb", ID: strconv.FormatInt(p.ID, 10), Slug: p.Slug, Name: p.Name, Text: p.Synopsis, Author: "FTB", Downloads: p.Installs, Updated: time.Unix(p.Updated, 0).UTC(), URL: "https://www.feed-the-beast.com/modpacks/" + strconv.FormatInt(p.ID, 10) + "-" + p.Slug, Versions: []string{}, Loaders: []string{}, Kinds: []string{}}
	for _, a := range p.Art {
		if a.Type == "square" || x.Icon == "" {
			x.Icon = a.URL
		}
	}
	for _, v := range p.Versions {
		for _, t := range v.Targets {
			if t.Type == "game" && !slices.Contains(x.Versions, t.Version) {
				x.Versions = append(x.Versions, t.Version)
			}
			if t.Type == "modloader" && !slices.Contains(x.Loaders, t.Name) {
				x.Loaders = append(x.Loaders, t.Name)
			}
		}
	}
	slices.SortFunc(x.Versions, func(a, b string) int { return compareGames(b, a) })
	return x
}

func (s *server) ftbPacks(ctx context.Context) ([]*ftbPack, error) {
	s.ftb.mu.Lock()
	defer s.ftb.mu.Unlock()
	if len(s.ftb.packs) > 0 && time.Since(s.ftb.at) < 3*time.Hour {
		return s.ftb.packs, nil
	}
	var ids struct{ Packs []int64 }
	if err := s.fetchJSON(ctx, http.MethodGet, ftbAPI+"/modpack/all", nil, &ids); err != nil {
		if len(s.ftb.packs) > 0 {
			return s.ftb.packs, nil
		}
		return nil, err
	}
	out := make([]*ftbPack, len(ids.Packs))
	err := parallel(ctx, len(ids.Packs), 8, func(ctx context.Context, i int) error {
		p := &ftbPack{}
		if err := s.fetchJSON(ctx, http.MethodGet, fmt.Sprintf("%s/modpack/%d", ftbAPI, ids.Packs[i]), nil, p); err == nil && !p.Private && len(p.Versions) > 0 {
			out[i] = p // one that does not answer is only left out
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out = slices.DeleteFunc(out, func(p *ftbPack) bool { return p == nil })
	if len(out) == 0 {
		return nil, updateFail("source_answer", nil)
	}
	slices.SortStableFunc(out, func(a, b *ftbPack) int { return int(b.Installs/1000 - a.Installs/1000) })
	s.ftb.packs, s.ftb.at = out, time.Now()
	return out, nil
}

// parallel does more things at once and stops at the first failure.
func parallel(ctx context.Context, n, width int, work func(ctx context.Context, i int) error) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var wg sync.WaitGroup
	next := make(chan int)
	for range min(width, max(1, n)) {
		wg.Go(func() {
			for i := range next {
				if err := work(ctx, i); err != nil {
					stop(err)
					return
				}
			}
		})
	}
feed:
	for i := range n {
		select {
		case next <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	return context.Cause(ctx)
}

/* ---- both together ---- */

// kindNames are categories of the web interface with their names in both catalogues.
var kindNames = map[string][]string{
	"tech":      {"technology", "tech", "technology-automation", "technology-energy", "technology-processing", "technology-item-fluid-energy-transport", "technology-farming", "technology-genetics", "technology-player-transport", "applied-energistics-2", "create", "mc-create", "thermal-expansion", "industrial-craft", "galacticraft"},
	"magic":     {"magic", "thaumcraft", "blood-magic"},
	"adventure": {"adventure-rpg", "adventure", "adventure-and-rpg", "quests"}, "storage": {"storage", "applied-energistics"},
	"world": {"world-gen", "worldgen", "world-biomes", "world-dimensions", "world-structures", "world-ores-resources", "worldgeneration"},
	"mobs":  {"mobs", "world-mobs"}, "food": {"food", "mc-food"}, "decoration": {"decoration", "cosmetic"}, "equipment": {"equipment", "armor-weapons-tools"},
	"library": {"library", "library-api"}, "utility": {"utility", "utility-qol", "game-mechanics", "management", "server-utility", "map-information"},
	"speed": {"optimization", "performance"}, "social": {"social", "economy", "education", "twitch-integration", "integration"}, "redstone": {"redstone"}, "transport": {"transportation"},
	"skyblock": {"skyblock"}, "kitchen": {"kitchen-sink", "extra-large", "multiplayer"}, "light": {"small-light", "lightweight"}, "hard": {"hardcore", "challenging", "expert"}, "combat": {"combat-pvp", "combat"}, "vanilla": {"vanilla"},
}

var modrinthKinds = map[string]string{"tech": "technology", "magic": "magic", "adventure": "adventure", "storage": "storage", "world": "worldgen", "mobs": "mobs", "food": "food", "decoration": "decoration", "equipment": "equipment",
	"library": "library", "utility": "utility", "speed": "optimization", "social": "social", "transport": "transportation", "kitchen": "kitchen-sink", "light": "lightweight", "hard": "challenging", "combat": "combat"}

var curseKinds = map[string]int{"tech": 412, "magic": 419, "adventure": 422, "storage": 420, "world": 406, "mobs": 411, "food": 436, "decoration": 424, "equipment": 434, "library": 421, "utility": 5191, "speed": 6814, "social": 435, "redstone": 4558, "transport": 414}

func kindOf(slug string) string {
	for k, l := range kindNames {
		if slices.Contains(l, slug) {
			return k
		}
	}
	return "other"
}

func (s *server) searchPacks(ctx context.Context, source string, q query) ([]project, int, error) {
	switch source {
	case "ftb":
		l, err := s.ftbPacks(ctx)
		if err != nil {
			return nil, 0, err
		}
		out := []project{}
		for _, p := range l {
			x := p.project()
			if q.Text != "" && !strings.Contains(strings.ToLower(x.Name+" "+x.Text), strings.ToLower(q.Text)) || q.MC != "" && !slices.Contains(x.Versions, q.MC) || q.Loader != "" && !slices.Contains(x.Loaders, q.Loader) {
				continue
			}
			out = append(out, x)
		}
		switch q.Sort {
		case "name":
			slices.SortFunc(out, func(a, b project) int { return strings.Compare(a.Name, b.Name) })
		case "updated":
			slices.SortFunc(out, func(a, b project) int { return b.Updated.Compare(a.Updated) })
		}
		n := len(out)
		return out[min(q.From, n):min(q.From+q.Size, n)], n, nil
	case "curseforge":
		q.Kind = ""
		return s.curseSearch(ctx, cursePacks, q)
	case "modrinth":
		return s.modrinthSearch(ctx, "modpack", q)
	}
	return nil, 0, updateFail("source_unknown", errors.New(source))
}

var (
	numberID = regexp.MustCompile(`^\d{1,12}$`)
	wordID   = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)
)

func goodProject(source, id string) bool {
	return source == "modrinth" && wordID.MatchString(id) || (source == "ftb" || source == "curseforge") && numberID.MatchString(id)
}

// releases lists versions of a project, the newest first. For mods they can be limited to a version of the game.
func (s *server) releases(ctx context.Context, source, id, mc, loader string) ([]release, error) {
	if !goodProject(source, id) {
		return nil, updateFail("source_unknown", nil)
	}
	out := []release{}
	switch source {
	case "ftb":
		p := &ftbPack{}
		if err := s.fetchJSON(ctx, http.MethodGet, ftbAPI+"/modpack/"+id, nil, p); err != nil {
			return nil, err
		}
		for _, v := range p.Versions {
			if v.Private {
				continue
			}
			r := release{ID: strconv.FormatInt(v.ID, 10), Name: v.Name, Type: strings.ToLower(v.Type), Date: time.Unix(max(v.Released, v.Updated), 0).UTC(), Memory: v.Specs.Recommended, Project: id}
			for _, t := range v.Targets {
				switch t.Type {
				case "game":
					r.Versions = append(r.Versions, t.Version)
				case "modloader":
					r.Loaders = append(r.Loaders, t.Name)
				}
			}
			out = append(out, r)
		}
	case "curseforge":
		v := url.Values{"pageSize": {"50"}}
		if mc != "" {
			v.Set("gameVersion", mc)
			for n, l := range curseLoaders {
				if l == loader {
					v.Set("modLoaderType", strconv.Itoa(n))
				}
			}
		}
		var a struct{ Data []curseFile }
		if err := s.fetchJSON(ctx, http.MethodGet, curseAPI+"/mods/"+id+"/files?"+v.Encode(), nil, &a); err != nil {
			return nil, err
		}
		for _, f := range a.Data {
			out = append(out, f.release())
		}
	case "modrinth":
		v := url.Values{}
		if mc != "" {
			v.Set("game_versions", `["`+mc+`"]`)
		}
		if loader != "" {
			l := []string{loader}
			if loader == "quilt" {
				l = append(l, "fabric")
			}
			b, _ := json.Marshal(l)
			v.Set("loaders", string(b))
		}
		var a []modrinthVersion
		if err := s.fetchJSON(ctx, http.MethodGet, modrinthAPI+"/project/"+url.PathEscape(id)+"/version?"+v.Encode(), nil, &a); err != nil {
			return nil, err
		}
		for _, x := range a {
			out = append(out, x.release())
		}
	}
	slices.SortStableFunc(out, func(a, b release) int { return b.Date.Compare(a.Date) })
	return out, nil
}

// describe returns the long description as plain paragraphs, so that no foreign page runs in the browser.
func (s *server) describe(ctx context.Context, source, id string) (string, error) {
	if !goodProject(source, id) {
		return "", updateFail("source_unknown", nil)
	}
	switch source {
	case "ftb":
		p := &ftbPack{}
		if err := s.fetchJSON(ctx, http.MethodGet, ftbAPI+"/modpack/"+id, nil, p); err != nil {
			return "", err
		}
		return plainMarkdown(p.Description), nil
	case "curseforge":
		var a struct{ Data string }
		if err := s.fetchJSON(ctx, http.MethodGet, curseAPI+"/mods/"+id+"/description", nil, &a); err != nil {
			return "", err
		}
		return plainHTML(a.Data), nil
	}
	var a struct{ Body string }
	if err := s.fetchJSON(ctx, http.MethodGet, modrinthAPI+"/project/"+url.PathEscape(id), nil, &a); err != nil {
		return "", err
	}
	return plainMarkdown(a.Body), nil
}

var (
	htmlBreak   = regexp.MustCompile(`(?i)<(?:br|/p|/h[1-6]|/li|/div|/tr)[^>]*>`)
	htmlItem    = regexp.MustCompile(`(?i)<li[^>]*>`)
	htmlSilent  = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(?:script|style)>`)
	htmlTag     = regexp.MustCompile(`<[^>]*>`)
	manyLines   = regexp.MustCompile(`\n\s*\n\s*\n+`)
	mdPicture   = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	mdLink      = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdHeadlines = regexp.MustCompile(`(?m)^#{1,6}\s*`)
)

func plainHTML(s string) string {
	s = htmlSilent.ReplaceAllString(s, "")
	s = htmlItem.ReplaceAllString(s, "• ")
	s = htmlBreak.ReplaceAllString(s, "\n")
	s = html.UnescapeString(htmlTag.ReplaceAllString(s, ""))
	return shorten(strings.TrimSpace(manyLines.ReplaceAllString(s, "\n\n")), 12000)
}

func plainMarkdown(s string) string {
	s = mdLink.ReplaceAllString(mdPicture.ReplaceAllString(s, ""), "$1")
	s = strings.NewReplacer("**", "", "__", "", "`", "").Replace(mdHeadlines.ReplaceAllString(s, ""))
	return plainHTML(s)
}

/* ---- pictures of projects ---- */

func (s *server) iconFile(source, id string) string {
	return filepath.Join(s.assetsDir(), "icons", source, id)
}

var iconHosts = []string{"media.forgecdn.net", "cdn.modrinth.com", "cdn.feed-the-beast.com", "apps.modpacks.ch"}

// getIcon hands out a picture of a project. It is downloaded the first time and stays here.
func (s *server) getIcon(w http.ResponseWriter, r *http.Request, _ *Admin) {
	source, id, link := r.PathValue("source"), r.PathValue("id"), r.URL.Query().Get("u")
	if !goodProject(source, id) {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	p := s.iconFile(source, id)
	if !isFile(p) {
		if link == "" {
			s.db.db.QueryRow(`SELECT icon FROM catalogue WHERE source=? AND id=?`, source, id).Scan(&link)
		}
		if err := s.fetchIcon(r.Context(), source, id, link); err != nil {
			fail(w, http.StatusNotFound, "no_picture")
			return
		}
	}
	b, err := os.ReadFile(p)
	kind := http.DetectContentType(b)
	if err != nil || !strings.HasPrefix(kind, "image/") {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=604800")
	w.Write(b)
}

func (s *server) fetchIcon(ctx context.Context, source, id, link string) error {
	u, err := url.Parse(link)
	if err != nil || !slices.Contains(iconHosts, u.Hostname()) && !s.cfg.Direct {
		return updateFail("source_unreachable", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	p := s.iconFile(source, id)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	res, err := s.request(ctx, http.MethodGet, link, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return writeFile(p, http.MaxBytesReader(nil, res.Body, 4<<20))
}
