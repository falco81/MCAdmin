package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	"syscall"
	"time"
)

// Updates from the internet.
//
// The web service has no rights to change the program. It only shows what is available and asks
// systemd to start mcadmin-update@VERSION.service. That unit runs "mcadmin update VERSION"
// as root, which downloads and verifies everything again on its own and trusts nothing but the
// release key compiled into this program.

const (
	defaultUpdateURL = "https://raw.githubusercontent.com/falco81/MCAdmin/main/release"
	updateState      = "/var/lib/MCAdmin/update.json"
	updateLock       = "/run/mcadmin-update.lock"
	updateDir        = "/opt/MCAdmin.update" // next to the program, because /var may be mounted noexec
	maxPackage       = 512 << 20
	maxUnpacked      = 2 << 30
)

//go:embed release.pub
var releasePub []byte

var releaseKey = mustKey(releasePub)

var updateClient = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if r.URL.Scheme != "https" || len(via) > 5 {
		return errors.New("refused redirect")
	}
	return nil
}}

func mustKey(b []byte) ed25519.PublicKey {
	if p, _ := pem.Decode(b); p != nil {
		if k, err := x509.ParsePKIXPublicKey(p.Bytes); err == nil {
			if e, ok := k.(ed25519.PublicKey); ok {
				return e
			}
		}
	}
	panic("release.pub is not an Ed25519 public key")
}

// updateError has a code that the web interface translates.
type updateError struct{ code, detail string }

func (e *updateError) Error() string { return strings.TrimSpace(e.code + " " + e.detail) }

func updateFail(code string, err error) error {
	if err == nil {
		return &updateError{code, ""}
	}
	return &updateError{code, err.Error()}
}

// Release is one version in the signed list of releases.
type Release struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Notes   string `json:"notes"`
}

func (r Release) name() string { return "MCAdmin-" + r.Version }

var versionForm = regexp.MustCompile(`^(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$`)

// newer reports whether version a is higher than b. A development build is older than any release.
func newer(a, b string) bool {
	x, y := versionForm.FindStringSubmatch(a), versionForm.FindStringSubmatch(b)
	if x == nil || y == nil {
		return x != nil
	}
	for i := 1; i < 4; i++ {
		n, _ := strconv.Atoi(x[i])
		m, _ := strconv.Atoi(y[i])
		if n != m {
			return n > m
		}
	}
	return false
}

func cleanUpdateURL(s string) (string, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(s) > 500 {
		return "", false
	}
	return s, true
}

func fetch(ctx context.Context, addr string, limit int64, w io.Writer) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return updateFail("update_unreachable", err)
	}
	r.Header.Set("User-Agent", "MCAdmin")
	res, err := updateClient.Do(r)
	if err != nil {
		return updateFail("update_unreachable", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return updateFail("update_unreachable", fmt.Errorf("%s: %s", addr, res.Status))
	}
	n, err := io.Copy(w, io.LimitReader(res.Body, limit+1))
	if err != nil {
		return updateFail("update_unreachable", err)
	}
	if n > limit {
		return updateFail("update_damaged", fmt.Errorf("%s is larger than expected", addr))
	}
	return nil
}

// fetchReleases downloads the list of releases and verifies its signature. The list travels in one
// file with its signature, so that a cache can never deliver two that do not belong together.
func fetchReleases(ctx context.Context, base string) ([]Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var b bytes.Buffer
	if err := fetch(ctx, base+"/releases.json", 4<<20, &b); err != nil {
		return nil, err
	}
	var env struct {
		Signed    string `json:"signed"`
		Signature []byte `json:"signature"`
	}
	if err := json.Unmarshal(b.Bytes(), &env); err != nil || env.Signed == "" {
		return nil, updateFail("update_index", err)
	}
	if !ed25519.Verify(releaseKey, []byte(env.Signed), env.Signature) {
		return nil, updateFail("update_signature", nil)
	}
	var list struct{ Releases []Release }
	if err := json.Unmarshal([]byte(env.Signed), &list); err != nil {
		return nil, updateFail("update_index", err)
	}
	out := []Release{}
	for _, r := range list.Releases {
		if versionForm.MatchString(r.Version) && r.Size > 0 && r.Size <= maxPackage {
			out = append(out, r)
		}
	}
	return out, nil
}

// newerReleases returns the releases above the installed version, the newest first.
func newerReleases(all []Release) []Release {
	out := []Release{}
	for _, r := range all {
		if !newer(r.Version, version) {
			continue
		}
		i := 0
		for i < len(out) && newer(out[i].Version, r.Version) {
			i++
		}
		out = append(out[:i], append([]Release{r}, out[i:]...)...)
	}
	return out
}

// fetchPackage downloads a package into memory and returns it only with a valid signature.
func fetchPackage(ctx context.Context, base string, r Release) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	addr := base + "/" + r.name() + ".tar.gz"
	var sig, pkg bytes.Buffer
	if err := fetch(ctx, addr+".sig", 1<<10, &sig); err != nil {
		return nil, err
	}
	if err := fetch(ctx, addr, r.Size, &pkg); err != nil {
		return nil, err
	}
	if !ed25519.Verify(releaseKey, pkg.Bytes(), sig.Bytes()) {
		return nil, updateFail("update_signature", nil)
	}
	if sum := sha256.Sum256(pkg.Bytes()); int64(pkg.Len()) != r.Size || hex.EncodeToString(sum[:]) != r.SHA256 {
		return nil, updateFail("update_damaged", nil)
	}
	return pkg.Bytes(), nil
}

// unpack extracts plain files and directories below the directory name and nothing else.
func unpack(pkg []byte, name, to string) error {
	z, err := gzip.NewReader(bytes.NewReader(pkg))
	if err != nil {
		return err
	}
	t, left := tar.NewReader(z), int64(maxUnpacked)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		p := filepath.Clean(h.Name)
		if !filepath.IsLocal(p) || p != name && !strings.HasPrefix(p, name+"/") {
			return fmt.Errorf("unexpected path %q", h.Name)
		}
		p = filepath.Join(to, p)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if left -= h.Size; left < 0 {
				return errors.New("the package is too large")
			}
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				return err
			}
			f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644|fs.FileMode(h.Mode)&0111)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, t)
			if e := f.Close(); err == nil {
				err = e
			}
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("unexpected kind of file %q", h.Name)
		}
	}
}

// verifyFiles checks the signed list of checksums inside a package. Every file must be on it.
func verifyFiles(dir string) error {
	list, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return updateFail("update_damaged", err)
	}
	sig, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS.sig"))
	if err != nil {
		return updateFail("update_damaged", err)
	}
	if !ed25519.Verify(releaseKey, list, sig) {
		return updateFail("update_signature", nil)
	}
	sums := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(list)), "\n") {
		if sum, name, ok := strings.Cut(l, "  "); ok {
			sums[filepath.Clean(name)] = sum
		}
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(dir, p)
		if err != nil || name == "SHA256SUMS" || name == "SHA256SUMS.sig" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if sum := sha256.Sum256(b); sums[name] != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("%s has a wrong checksum", name)
		}
		delete(sums, name)
		return nil
	})
	if err == nil && len(sums) > 0 {
		err = fmt.Errorf("%d files are missing", len(sums))
	}
	if err != nil {
		return updateFail("update_damaged", err)
	}
	return nil
}

// updateJob is the progress of an update, kept in a file so that it survives the restart.
type updateJob struct {
	Version string    `json:"version"`
	From    string    `json:"from"`
	State   string    `json:"state"` // start, download, verify, install, done, failed
	Error   string    `json:"error,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	Time    time.Time `json:"time"`

	path string
}

func (j *updateJob) running() bool { return j != nil && j.State != "done" && j.State != "failed" }

func (j *updateJob) set(state string) {
	j.State, j.Time = state, time.Now().UTC()
	log.Printf("update to %s: %s %s", j.Version, state, j.Error)
	b, _ := json.Marshal(j)
	err := os.MkdirAll(filepath.Dir(j.path), 0755)
	if err == nil {
		err = os.WriteFile(j.path+".new", b, 0644)
	}
	if err == nil {
		err = os.Rename(j.path+".new", j.path)
	}
	if err != nil {
		log.Printf("update state: %v", err)
	}
}

func readUpdateJob(path string) *updateJob {
	b, err := os.ReadFile(path)
	j := &updateJob{}
	if err != nil || json.Unmarshal(b, j) != nil {
		return nil
	}
	return j
}

// runUpdate is the command "update VERSION". It runs as root.
func runUpdate(ctx context.Context, db *store, v string) error {
	if os.Getuid() != 0 {
		return errors.New("updates must run as root")
	}
	if !versionForm.MatchString(v) {
		return errors.New("usage: mcadmin update VERSION")
	}
	lock, err := os.OpenFile(updateLock, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("another update is running")
	}
	j := &updateJob{Version: v, From: version, path: updateState}
	if err := doUpdate(ctx, db, j); err != nil {
		var u *updateError
		if !errors.As(err, &u) {
			u = &updateError{"internal", err.Error()}
		}
		j.Error, j.Detail = u.code, u.detail
		j.set("failed")
		return err
	}
	j.set("done")
	return nil
}

func doUpdate(ctx context.Context, db *store, j *updateJob) error {
	j.set("download")
	base, err := db.updateURL()
	if err != nil {
		return err
	}
	all, err := fetchReleases(ctx, base)
	if err != nil {
		return err
	}
	var rel *Release
	for _, r := range newerReleases(all) {
		if r.Version == j.Version {
			rel = &r
		}
	}
	if rel == nil {
		return updateFail("update_version", nil)
	}
	pkg, err := fetchPackage(ctx, base, *rel)
	if err != nil {
		return err
	}
	j.set("verify")
	if err := os.RemoveAll(updateDir); err != nil {
		return err
	}
	defer os.RemoveAll(updateDir)
	if err := os.Mkdir(updateDir, 0700); err != nil {
		return err
	}
	if err := unpack(pkg, rel.name(), updateDir); err != nil {
		return updateFail("update_damaged", err)
	}
	dir := filepath.Join(updateDir, rel.name())
	if err := verifyFiles(dir); err != nil {
		return err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "VERSION")); err != nil || strings.TrimSpace(string(b)) != j.Version {
		return updateFail("update_damaged", err)
	}
	j.set("install")
	out := &lastLines{}
	cmd := exec.Command("/bin/bash", filepath.Join(dir, "install"), "--upgrade")
	cmd.Dir = dir
	cmd.Stdout = io.MultiWriter(os.Stdout, out)
	cmd.Stderr = cmd.Stdout
	if err := cmd.Run(); err != nil {
		return &updateError{"update_install", out.String()}
	}
	return nil
}

// lastLines keeps the end of the output of the installer.
type lastLines struct{ b []byte }

func (l *lastLines) Write(p []byte) (int, error) {
	if l.b = append(l.b, p...); len(l.b) > 4000 {
		l.b = append([]byte(nil), l.b[len(l.b)-4000:]...)
	}
	return len(p), nil
}

var terminalCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

func (l *lastLines) String() string {
	return strings.TrimSpace(strings.ToValidUTF8(terminalCodes.ReplaceAllString(string(l.b), ""), ""))
}

func (s *store) updateURL() (string, error) {
	v, err := s.option("update_url")
	if err == nil && v == "" {
		v = defaultUpdateURL
	}
	return v, err
}

// updates remembers a requested update until its unit reports the first progress.
type updates struct {
	mu      sync.Mutex
	version string
	since   time.Time
}

func (u *updates) unit(v string) string {
	return "mcadmin-update@" + v + ".service"
}

func (u *updates) read() *updateJob {
	return readUpdateJob(updateState)
}

// status returns the running or the last update, nil when there was none.
func (u *updates) status(from string) *updateJob {
	u.mu.Lock()
	want, since := u.version, u.since
	u.mu.Unlock()
	j := u.read()
	if want != "" && (j == nil || j.Time.Before(since)) {
		j = &updateJob{Version: want, From: from, State: "start", Time: since}
	}
	if !j.running() || time.Since(j.Time) < 5*time.Second {
		return j
	}
	// The unit may have ended without a word, for example because the computer was switched off.
	b, _ := exec.Command("systemctl", "show", "-p", "ActiveState", "--value", u.unit(j.Version)).Output()
	if st := strings.TrimSpace(string(b)); st == "failed" || st == "inactive" {
		if n := u.read(); n != nil && n.Time.After(j.Time) {
			return n
		}
		j.State, j.Error = "failed", "update_interrupted"
	}
	return j
}

// start asks systemd to run the update.
func (u *updates) start(ctx context.Context, v string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	b, err := exec.CommandContext(ctx, "systemctl", "--no-ask-password", "--no-block", "start", u.unit(v)).CombinedOutput()
	if err != nil {
		return updateFail("update_start", errors.New(strings.TrimSpace(string(b))))
	}
	u.version, u.since = v, time.Now().UTC()
	return nil
}

func (s *server) getUpdate(w http.ResponseWriter, r *http.Request, _ *Admin) {
	u, err := s.db.updateURL()
	if err != nil {
		oops(w, err)
		return
	}
	zone, _ := time.Now().Zone()
	reply(w, map[string]any{
		"version": version, "url": u, "default": defaultUpdateURL, "job": s.updates.status(version),
		"plan": s.db.plan("app"), "found": s.lastCheck(r.Context(), "app"), "zone": zone, "now": time.Now().Format("15:04"),
		"game":     map[string]any{"javas": s.javas(), "plan": s.db.plan("game"), "found": s.lastCheck(r.Context(), "game")},
		"mods":     map[string]any{"plan": s.db.plan("mods"), "found": s.lastCheck(r.Context(), "mods"), "job": s.syncStatus(), "key": s.hasCurseKey(), "counts": s.db.catalogueCounts(), "targets": s.syncTargets()},
		"pictures": map[string]any{"job": s.pictureStatus(), "found": s.lastCheck(r.Context(), "pictures")},
	})
}

func (s *server) postUpdate(w http.ResponseWriter, r *http.Request, a *Admin) {
	var in struct {
		Action, URL, Version, Kind string
		Plan                       checkPlan
	}
	if !readJSON(w, r, &in) {
		return
	}
	game := in.Kind == "game"
	if !game && in.Kind != "pictures" && in.Kind != "mods" {
		in.Kind = "app"
	}
	switch in.Action {
	case "url":
		u, ok := cleanUpdateURL(in.URL)
		if !ok {
			fail(w, http.StatusBadRequest, "bad_update_url")
			return
		}
		if err := s.db.setOption("update_url", u); err != nil {
			oops(w, err)
			return
		}
		s.db.setOption("check_found_app", "") // it came from the old address
		s.log(a, "update_url", "%s", u)
	case "plan":
		if !in.Plan.valid() {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		in.Plan.Since = time.Now()
		if err := s.db.setJSONOption("check_plan_"+in.Kind, in.Plan); err != nil {
			oops(w, err)
			return
		}
		s.log(a, "update_plan", "%s: %s %s", map[string]string{"app": "MCAdmin", "game": "modpacks and Java", "mods": "catalogue of mods"}[in.Kind], in.Plan.Every, in.Plan.Time)
	case "check":
		if in.Kind == "pictures" {
			if err := s.fetchPictures(); err != nil {
				gameFail(w, err)
				return
			}
			s.log(a, "pictures_load", "")
			break
		}
		f, err := s.check(r.Context(), in.Kind, false)
		var e *updateError
		if errors.As(err, &e) {
			failDetail(w, http.StatusBadGateway, e.code, e.detail)
			return
		}
		if err != nil {
			oops(w, err)
			return
		}
		reply(w, f)
		return
	case "java": // install a version or bring a new one
		n, _ := strconv.Atoi(in.Version)
		if n < 8 || n > 99 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		s.startJob("java", "Java "+in.Version, "", a.Name, func(ctx context.Context, j *job) error {
			s.step(j, func() { j.Step = "java" })
			if r, err := s.newestJava(ctx, n); err == nil {
				s.step(j, func() { j.Whole = r.Size })
			}
			err := s.installJava(ctx, n, true, func(k int64) { s.step(j, func() { j.Done += k }) })
			s.hub.broadcast("updates", nil)
			return err
		})
		s.log(a, "java_install", "%d", n)
	case "remove": // a Java that nobody needs
		n, _ := strconv.Atoi(in.Version)
		for _, x := range s.javas() {
			if x.Major == n && len(x.Used) > 0 {
				fail(w, http.StatusConflict, "java_used")
				return
			}
		}
		if n < 8 || n > 99 {
			fail(w, http.StatusBadRequest, "bad_value")
			return
		}
		if err := os.RemoveAll(s.cfg.javaDir(n)); err != nil {
			oops(w, err)
			return
		}
		s.log(a, "java_remove", "%d", n)
	case "install":
		if in.Kind != "app" {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		if s.updates.status(version).running() || s.working() {
			fail(w, http.StatusConflict, "update_busy")
			return
		}
		if !versionForm.MatchString(in.Version) || !newer(in.Version, version) {
			fail(w, http.StatusBadRequest, "update_version")
			return
		}
		if s.backups.status().Running { // an update restarts this service
			fail(w, http.StatusConflict, "bak_busy")
			return
		}
		s.log(a, "update", "%s → %s", version, in.Version)
		err := s.updates.start(r.Context(), in.Version)
		var e *updateError
		if errors.As(err, &e) {
			failDetail(w, http.StatusInternalServerError, e.code, e.detail)
			return
		}
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	reply(w, map[string]bool{"ok": true})
}

func (s *server) hasCurseKey() bool { k, _ := s.db.option(curseKeyOption); return k != "" }

func (s *store) catalogueCounts() map[string]int {
	out := map[string]int{}
	rows, err := s.db.Query(`SELECT source,COUNT(*) FROM catalogue GROUP BY source`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if rows.Scan(&k, &n) == nil {
			out[k] = n
		}
	}
	return out
}

// newerThings looks for newer versions of modpacks, of Java and of mods in all instances.
func (s *server) newerThings(ctx context.Context) ([]string, error) {
	out := []string{}
	for _, j := range s.javas() {
		r, err := s.newestJava(ctx, j.Major)
		if err != nil {
			return nil, err
		}
		if r.Name != "" && r.Name != j.Name {
			out = append(out, fmt.Sprintf("java:%d:%s", j.Major, r.Name))
		}
	}
	for _, g := range s.allGames() {
		n := g.info()
		if n.Pack != nil && n.Pack.Source != "file" {
			if n.Pack.Source == "curseforge" && !s.hasCurseKey() {
				continue
			}
			l, err := s.releases(ctx, n.Pack.Source, n.Pack.ID, "", "")
			if err != nil {
				log.Printf("%s: versions of the modpack: %v", g.id, err)
				continue
			}
			i := slices.IndexFunc(l, func(r release) bool { return r.Type == "release" })
			k := slices.IndexFunc(l, func(r release) bool { return r.ID == n.Pack.File })
			if i >= 0 && l[i].ID != n.Pack.File && (k < 0 || l[i].Date.After(l[k].Date)) {
				out = append(out, "pack:"+g.id+":"+l[i].ID+":"+l[i].Name)
			}
		}
		if n.Loader != "vanilla" {
			if err := g.checkMods(ctx); err != nil {
				log.Printf("%s: updates of mods: %v", g.id, err)
			}
		}
	}
	return out, nil
}
