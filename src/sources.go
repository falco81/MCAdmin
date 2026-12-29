package main

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Places on the internet where the game, Java, loaders, modpacks and mods come from. Every file is checked
// by its sum when the place gives one.

var (
	mojangList   = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	adoptiumAPI  = "https://api.adoptium.net/v3"
	neoforgeRepo = "https://maven.neoforged.net/releases/net/neoforged"
	forgeRepo    = "https://maven.minecraftforge.net/net/minecraftforge/forge"
	fabricAPI    = "https://meta.fabricmc.net/v2"
	quiltAPI     = "https://meta.quiltmc.org/v3"
	quiltRepo    = "https://maven.quiltmc.org/repository/release/org/quiltmc/quilt-installer"
	ftbAPI       = "https://api.feed-the-beast.com/v1/modpacks/public"
	curseAPI     = "https://api.curseforge.com/v1"
	modrinthAPI  = "https://api.modrinth.com/v2"
)

const curseKeyOption = "curseforge_key"

// Without a limit for the whole request, files may be large. A silent server ends the work after a while.
var webClient = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 60 * time.Second, TLSHandshakeTimeout: 15 * time.Second, MaxIdleConnsPerHost: 8}}

var pageTags = regexp.MustCompile(`(?s)<(style|script).*?</(style|script)>|<[^>]*>`)

// refusalText is the answer of a service in one short line.
func refusalText(res *http.Response, body []byte) string {
	t := strings.Join(strings.Fields(pageTags.ReplaceAllString(strings.ToValidUTF8(string(body), ""), " ")), " ")
	return strings.TrimSuffix("("+res.Status+") "+shorten(t, 200), " ")
}

func (s *server) request(ctx context.Context, method, addr string, body io.Reader) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, addr, body)
	if err != nil {
		return nil, updateFail("source_unreachable", err)
	}
	r.Header.Set("User-Agent", "falco81/MCAdmin/"+version+" (https://github.com/falco81/MCAdmin)")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if strings.HasPrefix(addr, curseAPI) {
		key, _ := s.db.option(curseKeyOption)
		if key == "" {
			return nil, updateFail("curse_key", nil)
		}
		r.Header.Set("x-api-key", key)
	}
	res, err := webClient.Do(r)
	if err != nil {
		return nil, updateFail("source_unreachable", err)
	}
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
		res.Body.Close()
		if strings.HasPrefix(addr, curseAPI) && (res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized) {
			log.Printf("CurseForge refused the key of %d characters: %s, server %q, %s", len(r.Header.Get("x-api-key")), refusalText(res, b), res.Header.Get("Server"), r.URL.Path) // never the key itself
			return nil, updateFail("curse_refused", errors.New(refusalText(res, b)))                                                                                                // what it says tells a wrong key from a blocked address
		}
		return nil, updateFail("source_unreachable", fmt.Errorf("%s: %s", r.URL.Host, res.Status))
	}
	return res, nil
}

func (s *server) fetchJSON(ctx context.Context, method, addr string, body, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(b)
	}
	res, err := s.request(ctx, method, addr, in)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 128<<20)).Decode(v); err != nil {
		return updateFail("source_answer", err)
	}
	return nil
}

func hashOf(algo string) hash.Hash {
	switch algo {
	case "sha1":
		return sha1.New()
	case "sha256":
		return sha256.New()
	case "sha512":
		return sha512.New()
	}
	return nil
}

func webAddress(addr string) bool {
	u, err := url.Parse(addr)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// download writes a file only when it is complete and its sum fits.
func (s *server) download(ctx context.Context, addr, to, algo, sum string, tell func(int64)) error {
	if !webAddress(addr) {
		return updateFail("source_unreachable", fmt.Errorf("%q", addr))
	}
	var last error
	for try := range 3 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(try*2) * time.Second):
			}
		}
		if last = s.downloadOnce(ctx, addr, to, algo, sum, tell); last == nil || ctx.Err() != nil {
			return last
		}
	}
	return last
}

func (s *server) downloadOnce(ctx context.Context, addr, to, algo, sum string, tell func(int64)) error {
	res, err := s.request(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	h := hashOf(algo)
	var in io.Reader = &countReader{res.Body, tell}
	if h != nil {
		in = io.TeeReader(in, h)
	}
	f, err := os.CreateTemp(filepath.Dir(to), ".mcadmin-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, in)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return updateFail("source_unreachable", err)
	}
	if res.ContentLength >= 0 && n != res.ContentLength {
		return updateFail("source_damaged", errors.New(filepath.Base(to)))
	}
	if h != nil && sum != "" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sum) {
		return updateFail("source_damaged", errors.New(filepath.Base(to)))
	}
	os.Chmod(f.Name(), 0644)
	return os.Rename(f.Name(), to)
}

type countReader struct {
	in   io.Reader
	tell func(int64)
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.in.Read(p)
	if c.tell != nil && n > 0 {
		c.tell(int64(n))
	}
	return n, err
}

/* ---- the game itself ---- */

type mojangFile struct {
	SHA1 string
	URL  string
	Size int64
}

type mojangGame struct {
	ID          string
	JavaVersion struct{ MajorVersion int }
	Downloads   struct {
		Client, Server mojangFile
		Names          mojangFile `json:"client_mappings"`
	}
}

type gameEntry struct {
	ID, Type, URL string
	ReleaseTime   time.Time
}

type gameIndex struct {
	mu   sync.Mutex
	at   time.Time
	list []gameEntry
	full map[string]*mojangGame
	made map[string][]string // versions of loaders by loader and version of the game
	when map[string]time.Time
}

func (s *server) mojangGames(ctx context.Context) ([]gameEntry, error) {
	x := &s.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.list) > 0 && time.Since(x.at) < 6*time.Hour {
		return x.list, nil
	}
	var v struct{ Versions []gameEntry }
	if err := s.fetchJSON(ctx, http.MethodGet, mojangList, nil, &v); err != nil {
		if len(x.list) > 0 {
			return x.list, nil
		}
		return nil, err
	}
	x.list, x.at = v.Versions, time.Now()
	return x.list, nil
}

func (s *server) mojangVersion(ctx context.Context, mc string) (*mojangGame, error) {
	list, err := s.mojangGames(ctx)
	if err != nil {
		return nil, err
	}
	x := &s.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if v := x.full[mc]; v != nil {
		return v, nil
	}
	i := slices.IndexFunc(list, func(e gameEntry) bool { return e.ID == mc })
	if i < 0 {
		return nil, updateFail("game_list", errors.New(mc))
	}
	v := &mojangGame{}
	if err := s.fetchJSON(ctx, http.MethodGet, list[i].URL, nil, v); err != nil {
		return nil, err
	}
	if x.full == nil {
		x.full = map[string]*mojangGame{}
	}
	x.full[mc] = v
	return v, nil
}

/* ---- Java ---- */

func (c *Config) javaDir(major int) string {
	return filepath.Join(c.GameDir, "java", strconv.Itoa(major))
}

// usualJava is the main version of Java for a version of the game when Mojang cannot be asked.
func usualJava(mc string) int {
	switch {
	case compareGames(mc, "26.1") >= 0:
		return 25
	case compareGames(mc, "1.20.5") >= 0:
		return 21
	case compareGames(mc, "1.18") >= 0:
		return 17
	case compareGames(mc, "1.17") >= 0:
		return 16
	}
	return 8
}

func (n *instance) javaMajor() int {
	if n.Java > 0 {
		return n.Java
	}
	return usualJava(n.MC)
}

func (c *Config) javaFor(n *instance) (string, error) {
	p := filepath.Join(c.javaDir(n.javaMajor()), "bin", "java")
	if !isFile(p) && n.ID != "" {
		if own, _ := ownJava(c.playDir(n.ID), n.javaMajor()); own != "" {
			return own, nil
		}
	}
	if !isFile(p) {
		return "", fmt.Errorf("Java %d is not installed", n.javaMajor())
	}
	return p, nil
}

type javaInfo struct {
	Major int      `json:"major"`
	Name  string   `json:"name"`
	Used  []string `json:"used"`
	New   string   `json:"new,omitempty"`
}

func (s *server) javas() []javaInfo {
	out := []javaInfo{}
	es, _ := os.ReadDir(filepath.Join(s.cfg.GameDir, "java"))
	for _, e := range es {
		n, err := strconv.Atoi(e.Name())
		if err != nil || !isFile(filepath.Join(s.cfg.javaDir(n), "bin", "java")) {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(s.cfg.javaDir(n), ".mcadmin"))
		x := javaInfo{Major: n, Name: strings.TrimSpace(string(b)), Used: []string{}}
		for _, g := range s.allGames() {
			if i := g.info(); i.javaMajor() == n {
				x.Used = append(x.Used, i.Name)
			}
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b javaInfo) int { return b.Major - a.Major })
	return out
}

type javaRelease struct {
	Name, Link, Sum string
	Size            int64
}

func (s *server) newestJava(ctx context.Context, major int) (*javaRelease, error) {
	for _, kind := range []string{"jre", "jdk"} { // some versions have only the larger one
		var v []struct {
			Binary struct {
				Package struct {
					Checksum, Link string
					Size           int64
				}
			}
			ReleaseName string `json:"release_name"`
		}
		err := s.fetchJSON(ctx, http.MethodGet, fmt.Sprintf("%s/assets/latest/%d/hotspot?architecture=x64&image_type=%s&os=linux&vendor=eclipse", adoptiumAPI, major, kind), nil, &v)
		if err != nil {
			return nil, err
		}
		if len(v) > 0 && v[0].Binary.Package.Link != "" {
			p := v[0].Binary.Package
			return &javaRelease{v[0].ReleaseName, p.Link, p.Checksum, p.Size}, nil
		}
	}
	return nil, updateFail("java_none", errors.New(strconv.Itoa(major)))
}

// installJava downloads a runtime from Eclipse Temurin. A newer one replaces the old one; a game that runs
// keeps its files open and takes the new one at its next start.
func (s *server) installJava(ctx context.Context, major int, again bool, tell func(int64)) error {
	s.javaMu.Lock()
	defer s.javaMu.Unlock()
	dir := s.cfg.javaDir(major)
	if isFile(filepath.Join(dir, "bin", "java")) && !again {
		return nil
	}
	if major < 8 || major > 99 {
		return updateFail("java_none", errors.New(strconv.Itoa(major)))
	}
	j, err := s.newestJava(ctx, major)
	if err != nil {
		return err
	}
	base := filepath.Join(s.cfg.GameDir, "java")
	if err := os.MkdirAll(base, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(base, ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	pkg := filepath.Join(tmp, "java.tar.gz")
	if err := s.download(ctx, j.Link, pkg, "sha256", j.Sum, tell); err != nil {
		return err
	}
	to := filepath.Join(tmp, "java")
	if err := untar(pkg, to); err != nil {
		return updateFail("source_damaged", err)
	}
	if b, err := exec.CommandContext(ctx, filepath.Join(to, "bin", "java"), "-version").CombinedOutput(); err != nil {
		return updateFail("java_broken", errors.New(shorten(strings.TrimSpace(string(b)), 200)))
	}
	os.WriteFile(filepath.Join(to, ".mcadmin"), []byte(j.Name+"\n"), 0644)
	old := filepath.Join(tmp, "old")
	if err := os.Rename(dir, old); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(to, dir)
}

// untar unpacks a runtime without its first folder.
func untar(file, to string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	t := tar.NewReader(z)
	left := int64(2 << 30)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		_, name, ok := strings.Cut(filepath.ToSlash(filepath.Clean(h.Name)), "/")
		if !ok || name == "" {
			continue
		}
		if !filepath.IsLocal(name) {
			return fmt.Errorf("unexpected path %q", h.Name)
		}
		p := filepath.Join(to, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(p, 0755)
		case tar.TypeReg:
			if left -= h.Size; left < 0 {
				return errors.New("too large")
			}
			var out *os.File
			if out, err = os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644|os.FileMode(h.Mode)&0111); err == nil {
				_, err = io.Copy(out, t)
				if e := out.Close(); err == nil {
					err = e
				}
			}
		case tar.TypeSymlink:
			if filepath.IsLocal(filepath.Join(filepath.Dir(name), h.Linkname)) {
				err = os.Symlink(h.Linkname, p)
			}
		}
		if err != nil {
			return err
		}
	}
}

/* ---- loaders ---- */

var mavenVersion = regexp.MustCompile(`<version>([^<]+)</version>`)

// neoPrefix is how versions of NeoForge for a version of the game begin.
func neoPrefix(mc string) string {
	rest, old := strings.CutPrefix(mc, "1.")
	if !old {
		return mc + "."
	}
	if !strings.Contains(rest, ".") {
		rest += ".0"
	}
	return rest + "."
}

func (s *server) mavenVersions(ctx context.Context, repo string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	res, err := s.request(ctx, http.MethodGet, repo+"/maven-metadata.xml", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, updateFail("source_unreachable", err)
	}
	out := []string{}
	for _, m := range mavenVersion.FindAllStringSubmatch(string(b), -1) {
		out = append(out, m[1])
	}
	return out, nil
}

// loaderVersions lists versions of a loader for a version of the game, the newest first.
func (s *server) loaderVersions(ctx context.Context, loader, mc string) ([]string, error) {
	k := loader + " " + mc
	x := &s.index
	x.mu.Lock()
	if x.made == nil {
		x.made, x.when = map[string][]string{}, map[string]time.Time{}
	}
	have, at := x.made[k], x.when[k]
	x.mu.Unlock()
	if have != nil && time.Since(at) < time.Hour {
		return have, nil
	}
	out := []string{}
	switch loader {
	case "vanilla":
	case "neoforge":
		if mc == "1.20.1" {
			l, err := s.mavenVersions(ctx, neoforgeRepo+"/forge")
			if err != nil {
				return nil, err
			}
			for _, v := range l {
				if r, ok := strings.CutPrefix(v, "1.20.1-"); ok {
					out = append(out, r)
				}
			}
			break
		}
		l, err := s.mavenVersions(ctx, neoforgeRepo+"/neoforge")
		if err != nil {
			return nil, err
		}
		for _, v := range l {
			if strings.HasPrefix(v, neoPrefix(mc)) {
				out = append(out, v)
			}
		}
	case "forge":
		l, err := s.mavenVersions(ctx, forgeRepo)
		if err != nil {
			return nil, err
		}
		for _, v := range l {
			if r, ok := strings.CutPrefix(v, mc+"-"); ok {
				out = append(out, r)
			}
		}
	case "fabric", "quilt":
		base := map[string]string{"fabric": fabricAPI, "quilt": quiltAPI}[loader]
		var l []struct{ Loader struct{ Version string } }
		if err := s.fetchJSON(ctx, http.MethodGet, base+"/versions/loader/"+url.PathEscape(mc), nil, &l); err != nil {
			return nil, err
		}
		for _, v := range l {
			out = append(out, v.Loader.Version)
		}
	default:
		return nil, updateFail("loader_unknown", errors.New(loader))
	}
	slices.SortStableFunc(out, func(a, b string) int {
		beta := func(v string) int { return cmp.Compare(strings.Count(v, "beta")+strings.Count(v, "alpha"), 0) }
		return cmp.Or(beta(a)-beta(b), compareGames(b, a))
	})
	x.mu.Lock()
	x.made[k], x.when[k] = out, time.Now()
	x.mu.Unlock()
	return out, nil
}

// installLoader puts the server of the game with its loader into a directory.
func (s *server) installLoader(ctx context.Context, n *instance, dir string, say func(string)) error {
	java, err := s.cfg.javaFor(n)
	if err != nil {
		return err
	}
	run := func(args ...string) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, java, args...)
		cmd.Dir = dir
		cmd.Env = append([]string{"HOME=" + dir, "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}, slices.DeleteFunc(os.Environ(), func(v string) bool {
			return !strings.HasPrefix(v, "JAVA_TOOL_OPTIONS=") && !strings.HasPrefix(strings.ToLower(v), "http")
		})...)
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		cmd.Stderr = cmd.Stdout
		if err := cmd.Start(); err != nil {
			return err
		}
		last := ""
		b := make([]byte, 32<<10)
		for {
			k, err := out.Read(b)
			if l := strings.Split(strings.TrimSpace(string(b[:k])), "\n"); l[len(l)-1] != "" {
				last = shorten(strings.TrimSpace(strings.ToValidUTF8(l[len(l)-1], "?")), 160)
				say(last)
			}
			if err != nil {
				break
			}
		}
		if err := cmd.Wait(); err != nil {
			return updateFail("loader_failed", errors.New(last))
		}
		return nil
	}
	installer := filepath.Join(dir, ".installer.jar")
	defer os.Remove(installer)
	defer os.Remove(installer + ".log")
	switch n.Loader {
	case "vanilla":
		return s.vanillaServer(ctx, n.MC, filepath.Join(dir, "server.jar"))
	case "neoforge":
		at := neoforgeRepo + "/neoforge/" + n.LoaderV + "/neoforge-" + n.LoaderV
		if n.MC == "1.20.1" {
			at = neoforgeRepo + "/forge/1.20.1-" + n.LoaderV + "/forge-1.20.1-" + n.LoaderV
		}
		if err := s.download(ctx, at+"-installer.jar", installer, "", "", nil); err != nil {
			return err
		}
		err = run("-jar", installer, "--installServer")
	case "forge":
		v := n.MC + "-" + n.LoaderV
		if err := s.download(ctx, forgeRepo+"/"+v+"/forge-"+v+"-installer.jar", installer, "", "", nil); err != nil {
			return err
		}
		err = run("-jar", installer, "--installServer")
	case "fabric":
		var l []struct {
			Version string
			Stable  bool
		}
		if err := s.fetchJSON(ctx, http.MethodGet, fabricAPI+"/versions/installer", nil, &l); err != nil {
			return err
		}
		if len(l) == 0 {
			return updateFail("source_answer", nil)
		}
		i := max(0, slices.IndexFunc(l, func(v struct {
			Version string
			Stable  bool
		}) bool {
			return v.Stable
		}))
		if err := s.download(ctx, fmt.Sprintf("%s/versions/loader/%s/%s/%s/server/jar", fabricAPI, n.MC, n.LoaderV, l[i].Version), filepath.Join(dir, "fabric-server-launch.jar"), "", "", nil); err != nil {
			return err
		}
		return s.vanillaServer(ctx, n.MC, filepath.Join(dir, "server.jar"))
	case "quilt":
		l, err := s.mavenVersions(ctx, quiltRepo)
		if err != nil {
			return err
		}
		if len(l) == 0 {
			return updateFail("source_answer", nil)
		}
		v := slices.MaxFunc(l, compareGames)
		if err := s.download(ctx, quiltRepo+"/"+v+"/quilt-installer-"+v+".jar", installer, "", "", nil); err != nil {
			return err
		}
		if err := run("-jar", installer, "install", "server", n.MC, n.LoaderV, "--install-dir="+dir, "--download-server"); err != nil {
			return err
		}
	default:
		return updateFail("loader_unknown", errors.New(n.Loader))
	}
	if err != nil {
		return err
	}
	if _, err := launch(dir); err != nil {
		return updateFail("loader_failed", err)
	}
	return nil
}

func (s *server) vanillaServer(ctx context.Context, mc, to string) error {
	v, err := s.mojangVersion(ctx, mc)
	if err != nil {
		return err
	}
	if v.Downloads.Server.URL == "" {
		return updateFail("game_list", errors.New(mc))
	}
	return s.download(ctx, v.Downloads.Server.URL, to, "sha1", v.Downloads.Server.SHA1, nil)
}

// wantedJava asks Mojang which Java a version of the game needs.
func (s *server) wantedJava(ctx context.Context, mc string) int {
	if v, err := s.mojangVersion(ctx, mc); err == nil && v.JavaVersion.MajorVersion > 0 {
		return v.JavaVersion.MajorVersion
	}
	return usualJava(mc)
}
