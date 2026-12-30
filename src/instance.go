package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Instances on the disk.
//
//	<minecraft_dir>/java/<version>/     Java runtimes, shared by all instances
//	<minecraft_dir>/servers/<id>/       one instance: instance.json, worlds/ with copies
//	<minecraft_dir>/servers/<id>/game/  the directory of the game itself: mods, config, the world

// instance is what MCAdmin remembers about a server outside of its own files.
type instance struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Version  string    `json:"version"` // a readable form of the next three
	MC       string    `json:"mc"`
	Loader   string    `json:"loader"` // vanilla, neoforge, forge, fabric, quilt
	LoaderV  string    `json:"loaderVersion"`
	Java     int       `json:"java"`    // main version, 0 for the one the game wants
	Memory   int       `json:"memory"`  // MB
	Args     string    `json:"args"`    // more arguments for Java
	Auto     bool      `json:"auto"`    // start after a boot, only one instance can have it
	Unmeter  bool      `json:"unmeter"` // without the program that measures blocks
	Plain    bool      `json:"plain"`   // without the control of the world, only the console works then
	Created  time.Time `json:"created"`
	Every    int       `json:"every"` // hours between copies of the world, 0 for none
	Keep     int       `json:"keep"`
	Snapshot time.Time `json:"snapshot"` // of the last copy
	Pack     *packRef  `json:"pack,omitempty"`
}

// packRef says where a modpack came from.
type packRef struct {
	Source  string `json:"source"` // ftb, curseforge, modrinth or file
	ID      string `json:"id"`
	Name    string `json:"name"`
	File    string `json:"file"` // ID of the version
	Version string `json:"version"`
	Icon    string `json:"icon"`
}

var (
	idForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	mcForm = regexp.MustCompile(`^\d{1,2}\.\d{1,2}(\.\d{1,2})?$`)
	// 26.4-snapshot-3, 26.4-pre-1, 25w14craftmine, 1.14 Pre-Release 2
	previewForm = regexp.MustCompile(`^\d[0-9A-Za-z._ -]{1,39}$`)
)

var loaderNames = map[string]string{"vanilla": "Vanilla", "neoforge": "NeoForge", "forge": "Forge", "fabric": "Fabric", "quilt": "Quilt"}

func (n *instance) label() string {
	if n.Loader == "vanilla" || n.Loader == "" {
		return strings.TrimSpace(n.MC + " Vanilla")
	}
	return strings.TrimSpace(n.MC + " " + loaderNames[n.Loader] + " " + n.LoaderV)
}

func (c *Config) serverDir(id string) string { return filepath.Join(c.GameDir, "servers", id) }
func (c *Config) playDir(id string) string   { return filepath.Join(c.serverDir(id), "game") }
func (c *Config) worldsDir(id string) string { return filepath.Join(c.serverDir(id), "worlds") }
func (c *Config) settingsFile(id string) string {
	return filepath.Join(c.playDir(id), "server.properties")
}
func (c *Config) socket(id string) string { return filepath.Join(c.RunDir, id, "socket") }
func serverUnit(id string) string         { return "mcadmin-server@" + id + ".service" }

func (c *Config) readInstance(id string) (*instance, error) {
	if !idForm.MatchString(id) {
		return nil, errors.New("this is not the name of a server")
	}
	b, err := os.ReadFile(filepath.Join(c.serverDir(id), "instance.json"))
	if err != nil {
		return nil, err
	}
	n := &instance{}
	if err := json.Unmarshal(b, n); err != nil {
		return nil, fmt.Errorf("server %s: %w", id, err)
	}
	n.ID, n.Version = id, n.label()
	return n, nil
}

func (c *Config) saveInstance(n *instance) error {
	n.Version = n.label()
	b, err := json.MarshalIndent(n, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(c.serverDir(n.ID), "instance.json"), bytes.NewReader(append(b, '\n')))
}

func (c *Config) instances() ([]*instance, error) {
	es, err := os.ReadDir(filepath.Join(c.GameDir, "servers"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	out := []*instance{}
	for _, e := range es {
		if !e.IsDir() || !idForm.MatchString(e.Name()) {
			continue
		}
		n, err := c.readInstance(e.Name())
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b *instance) int { return a.Created.Compare(b.Created) })
	return out, nil
}

var notInID = regexp.MustCompile(`[^a-z0-9]+`)

// newID makes a name of a directory and a unit from the name of a server.
func (c *Config) newID(name string) string {
	id := strings.Trim(notInID.ReplaceAllString(plainLetters(strings.ToLower(name)), "-"), "-")
	if id = strings.Trim(id[:min(len(id), 24)], "-"); id == "" {
		id = "server"
	}
	for i := 1; ; i++ {
		try := id
		if i > 1 {
			try = id + "-" + strconv.Itoa(i)
		}
		if _, err := os.Lstat(c.serverDir(try)); os.IsNotExist(err) {
			return try
		}
	}
}

// weekly says to which version snapshots named by a week belong. Newer ones have the version in the name.
var weekly = []struct{ from, version string }{{"25w41", "1.21.11"}, {"25w31", "1.21.9"}, {"25w15", "1.21.6"}, {"25w02", "1.21.5"}, {"24w44", "1.21.4"}, {"24w33", "1.21.2"}, {"24w18", "1.21"}, {"23w51", "1.20.5"}, {"23w40", "1.20.3"},
	{"23w31", "1.20.2"}, {"23w12", "1.20"}, {"23w03", "1.19.4"}, {"22w42", "1.19.3"}, {"22w11", "1.19"}, {"22w03", "1.18.2"}, {"21w37", "1.18"}, {"20w45", "1.17"}, {"20w06", "1.16"}, {"19w34", "1.15"}, {"18w43", "1.14"}, {"17w43", "1.13"}, {"13w01", "1.7"}}

var weekForm = regexp.MustCompile(`^\d\dw\d\d`)

// gameNumbers takes the parts of a version of the game that can be compared.
func gameNumbers(v string) []string {
	if weekForm.MatchString(v) {
		for _, w := range weekly {
			if v[:5] >= w.from {
				v = w.version
				break
			}
		}
	}
	return strings.FieldsFunc(v, notDigit)
}

// goodGame accepts previews of the game only without a loader of mods.
func goodGame(mc, loader string) bool {
	return mcForm.MatchString(mc) || loader == "vanilla" && previewForm.MatchString(mc)
}

func compareGames(a, b string) int {
	x, y := gameNumbers(a), gameNumbers(b)
	for i := range max(len(x), len(y)) {
		n, m := 0, 0
		if i < len(x) {
			n, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			m, _ = strconv.Atoi(y[i])
		}
		if n != m {
			return n - m
		}
	}
	return 0
}

func notDigit(r rune) bool { return r < '0' || r > '9' }

/* ---- the configuration of the game ---- */

// gameConfig is server.properties. Comments and unknown lines stay where they are.
type gameConfig struct{ lines []string }

func parseGameConfig(b []byte) *gameConfig {
	text := strings.TrimRight(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r", ""), "\n")
	c := &gameConfig{}
	if text != "" {
		c.lines = strings.Split(text, "\n")
	}
	return c
}

func (c *Config) gameConfig(id string) (*gameConfig, error) {
	b, err := os.ReadFile(c.settingsFile(id))
	if err != nil {
		return nil, err
	}
	return parseGameConfig(b), nil
}

func lineKey(l string) string {
	k, _, ok := strings.Cut(l, "=")
	if !ok || strings.HasPrefix(strings.TrimSpace(l), "#") {
		return ""
	}
	return strings.TrimSpace(k)
}

var unicodeEscape = regexp.MustCompile(`\\u([0-9a-fA-F]{4})`)

func unescapeProperty(v string) string {
	v = unicodeEscape.ReplaceAllStringFunc(v, func(m string) string {
		n, _ := strconv.ParseUint(m[2:], 16, 16)
		return string(rune(n))
	})
	return strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\:`, ":", `\=`, "=", `\#`, "#", `\!`, "!", `\ `, " ").Replace(v)
}

func escapeProperty(v string) string {
	var b strings.Builder
	for i, r := range v {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == ' ' && i == 0:
			b.WriteString(`\ `)
		case r > 126 && r < 0x10000: // every version of the game reads this form
			fmt.Fprintf(&b, `\u%04x`, r)
		case r >= 32:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (g *gameConfig) get(key string) string {
	for i := len(g.lines) - 1; i >= 0; i-- {
		if lineKey(g.lines[i]) == key {
			_, v, _ := strings.Cut(g.lines[i], "=")
			return unescapeProperty(strings.TrimSpace(v))
		}
	}
	return ""
}

func (g *gameConfig) set(key, value string) {
	line := key + "=" + escapeProperty(value)
	if i := slices.IndexFunc(g.lines, func(l string) bool { return lineKey(l) == key }); i >= 0 {
		g.lines[i] = line
		return
	}
	g.lines = append(g.lines, line)
}

func (g *gameConfig) drop(key string) {
	g.lines = slices.DeleteFunc(g.lines, func(l string) bool { return lineKey(l) == key })
}

func (c *Config) saveGameConfig(id string, g *gameConfig) error {
	return writeFile(c.settingsFile(id), strings.NewReader(strings.Join(g.lines, "\n")+"\n"))
}

/* ---- files ---- */

// writeFile replaces a file in one step, so that nobody ever sees a half of it.
func writeFile(to string, in io.Reader) error { return writeThrough(to, in, true) }

// writePicture does not wait for the disk. It is for things that can be made again, there are thousands of them.
func writePicture(to string, in io.Reader) error { return writeThrough(to, in, false) }

func writeThrough(to string, in io.Reader, wait bool) error {
	f, err := os.CreateTemp(filepath.Dir(to), ".mcadmin-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = io.Copy(f, in); err == nil && wait {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), to)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if err := writeFile(to, in); err != nil {
		return err
	}
	os.Chmod(to, fi.Mode().Perm()|0600)
	return os.Chtimes(to, fi.ModTime(), fi.ModTime())
}

// copyTree copies plain files and directories. Links that leave the tree are not followed.
func copyTree(from, to string, skip func(rel string) bool) error {
	return filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil // the game removes files while it runs
			}
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		if skip != nil && rel != "." && skip(filepath.ToSlash(rel)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if err := copyFile(p, filepath.Join(to, rel)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}

/* ---- the command run ---- */

const (
	keepLines   = 1000
	stopTimeout = 170 * time.Second // systemd waits a little longer, large modpacks need it
)

// runner keeps one game server and passes its console and its state to the web service.
type runner struct {
	desk
	in     io.Writer
	bridge *bridge
}

// launch finds out how the server in a directory is started: arguments behind those for Java.
func launch(dir string) ([]string, error) {
	for _, p := range []string{"libraries/net/neoforged/neoforge/*/unix_args.txt", "libraries/net/neoforged/forge/*/unix_args.txt", "libraries/net/minecraftforge/forge/*/unix_args.txt"} {
		if l, _ := filepath.Glob(filepath.Join(dir, p)); len(l) > 0 {
			slices.SortFunc(l, func(a, b string) int {
				return compareGames(filepath.Base(filepath.Dir(b)), filepath.Base(filepath.Dir(a)))
			})
			rel, _ := filepath.Rel(dir, l[0])
			return []string{"@" + rel, "nogui"}, nil
		}
	}
	for _, p := range []string{"fabric-server-launch.jar", "quilt-server-launch.jar", "forge-*.jar", "minecraftforge-*.jar", "server.jar", "minecraft_server*.jar"} {
		l, _ := filepath.Glob(filepath.Join(dir, p))
		l = slices.DeleteFunc(l, func(f string) bool { return strings.Contains(filepath.Base(f), "installer") })
		if len(l) > 0 {
			return []string{"-jar", filepath.Base(l[len(l)-1]), "nogui"}, nil
		}
	}
	return nil, errors.New("there is no server of Minecraft in " + dir)
}

// memoryArgument recognizes settings of the heap, the memory belongs to the instance.
var memoryArgument = regexp.MustCompile(`^-Xm[xs]`)

func (n *instance) javaArgs() []string {
	mb := max(512, n.Memory)
	out := []string{fmt.Sprintf("-Xmx%dM", mb), fmt.Sprintf("-Xms%dM", min(mb, max(512, mb/2)))}
	for _, a := range strings.Fields(n.Args) {
		if !memoryArgument.MatchString(a) {
			out = append(out, a)
		}
	}
	return append(out, "-Dlog4j2.formatMsgNoLookups=true", "-Djava.awt.headless=true")
}

// meterArgs lets the small program that measures blocks and creatures into the game. It sleeps until it is asked.
func (c *Config) meterArgs(n *instance) []string {
	dir := c.ticksDir(n.ID)
	if n.Unmeter || !isFile(c.Meter) || strings.ContainsAny(c.Meter+dir, " =") || os.MkdirAll(dir, 0755) != nil {
		return nil
	}
	return []string{"-javaagent:" + c.Meter + "=" + dir}
}

func freeLocalPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func runServer(ctx context.Context, cfg *Config, id string) error {
	n, err := cfg.readInstance(id)
	if err != nil {
		return err
	}
	dir := cfg.playDir(id)
	java, err := cfg.javaFor(n)
	if err != nil {
		return err
	}
	start, err := launch(dir)
	if err != nil {
		return err
	}
	g, err := cfg.gameConfig(id)
	if os.IsNotExist(err) {
		g, err = &gameConfig{}, nil
	}
	if err != nil {
		return err
	}
	// All instances share the port, so only one of them can run. The rest belongs to the control of the world.
	g.set("server-port", strconv.Itoa(cfg.Port))
	if n.Plain {
		g.set("enable-rcon", "false")
	}
	r := &runner{}
	if !n.Plain {
		port, err := freeLocalPort()
		if err != nil {
			return err
		}
		secret := make([]byte, 24)
		rand.Read(secret)
		r.bridge = &bridge{r: r, dir: dir, mc: n.MC, addr: "127.0.0.1:" + strconv.Itoa(port), password: hex.EncodeToString(secret), conf: g}
		g.set("enable-rcon", "true")
		g.set("rcon.port", strconv.Itoa(port))
		g.set("rcon.password", r.bridge.password)
		g.set("broadcast-rcon-to-ops", "false")
	}
	if err := cfg.saveGameConfig(id, g); err != nil {
		return err
	}
	os.Chmod(cfg.settingsFile(id), 0600)
	if b, _ := os.ReadFile(filepath.Join(dir, "eula.txt")); !strings.Contains(string(b), "eula=true") {
		return errors.New("the EULA of Minecraft was not accepted for this instance")
	}

	sock := cfg.socket(id)
	if err := os.MkdirAll(filepath.Dir(sock), 0700); err != nil {
		return err
	}
	os.Remove(sock)
	cmd := exec.Command(java, append(append(cfg.meterArgs(n), n.javaArgs()...), start...)...)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + cfg.serverDir(id), "PATH=" + filepath.Dir(java) + ":/usr/bin:/bin", "JAVA_HOME=" + filepath.Dir(filepath.Dir(java)), "TERM=dumb", "LANG=C.UTF-8"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	r.in = stdin
	if err := cmd.Start(); err != nil {
		return err
	}
	r.hello = map[string]any{"t": "hello", "pid": cmd.Process.Pid, "started": time.Now().Unix(), "version": n.label(), "bridge": !n.Plain, "build": bridgeBuild}
	if err := r.listen(sock); err != nil {
		cmd.Process.Kill()
		return err
	}
	defer os.Remove(sock)
	done := make(chan struct{})
	go func() { r.readConsole(stdout); close(done) }()

	ended := make(chan struct{})
	defer close(ended)
	go func() {
		select {
		case <-ctx.Done():
		case <-ended:
			return
		}
		fmt.Println("MCAdmin: saving and stopping")
		io.WriteString(stdin, "stop\n")
		select {
		case <-time.After(stopTimeout):
			fmt.Println("MCAdmin: the game did not stop, ending it")
			cmd.Process.Kill()
		case <-ended:
		}
	}()
	<-done
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	return err
}

var (
	progressLine = regexp.MustCompile(`(?i)(?:preparing spawn area|loading|progress).*?(\d{1,3})\s*%`)
	logPrefix    = regexp.MustCompile(`^(?:\[[^\]]{2,60}\]\s?)+(?:\[[^\]]{0,80}\]\s?)*:?\s*`)
	ansiColour   = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	doneLine     = regexp.MustCompile(`^Done \([\d.,]+ ?m?s\)! For help`)
	quietLine    = regexp.MustCompile(`Thread RCON Client /127\.0\.0\.1 |RCON Client /127\.0\.0\.1 .*shutting down`)
)

// message is a line of the log without its time, thread and logger.
func message(l string) string { return logPrefix.ReplaceAllString(l, "") }

func (r *runner) readConsole(in io.Reader) {
	b := bufio.NewReaderSize(in, 64<<10)
	for {
		l, err := b.ReadString('\n')
		l = strings.TrimRight(ansiColour.ReplaceAllString(strings.ToValidUTF8(l, "?"), ""), "\r\n\t ")
		if l != "" {
			if len(l) > 4000 {
				l = l[:4000] + "…"
			}
			r.heard(l)
		}
		if err != nil {
			return
		}
	}
}

func (r *runner) heard(l string) {
	m := message(l)
	if quietLine.MatchString(l) {
		return
	}
	fmt.Println(l)
	if !r.isReady() {
		if p := progressLine.FindStringSubmatch(m); p != nil {
			r.progress(p[1] + " %")
		}
		if doneLine.MatchString(m) {
			r.ready()
			if r.bridge != nil {
				go r.bridge.run()
			}
		}
	}
	if r.bridge != nil {
		r.bridge.heard(m)
	}
	r.line(l)
}

func (r *runner) take(kind, text string) {
	if kind == "console" {
		io.WriteString(r.in, strings.NewReplacer("\n", " ", "\r", " ").Replace(text)+"\n")
	} else if r.bridge != nil {
		go r.bridge.order(text)
	}
}

/* ---- other commands ---- */

// unit asks systemd to change the state of a game server.
func (c *Config) unit(ctx context.Context, verb, id string) error {
	if c.Direct {
		return c.direct(verb, id)
	}
	b, err := exec.CommandContext(ctx, "systemctl", "--no-ask-password", verb, serverUnit(id)).CombinedOutput()
	if err != nil {
		return errors.New(strings.TrimSpace(string(b)))
	}
	return nil
}

func (c *Config) direct(verb, id string) error {
	pidFile := filepath.Join(c.RunDir, id+".pid")
	alive := func() int {
		b, _ := os.ReadFile(pidFile)
		if n, _ := strconv.Atoi(string(b)); n > 0 && syscall.Kill(n, 0) == nil {
			return n
		}
		return 0
	}
	if n := alive(); n > 0 && verb != "start" {
		syscall.Kill(n, syscall.SIGTERM)
		for i := 0; i < 1800 && alive() > 0; i++ {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if verb == "stop" || alive() > 0 {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.RunDir, 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(filepath.Join(c.RunDir, id+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := exec.Command(self, "--config", c.path, "run", id)
	cmd.Stdout, cmd.Stderr, cmd.SysProcAttr = out, out, &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0600)
}

// autostart starts the instance that should run after a boot.
func autostart(ctx context.Context, cfg *Config) error {
	list, err := cfg.instances()
	if err != nil {
		return err
	}
	for _, n := range list {
		if n.Auto {
			fmt.Println("starting", n.Name)
			return cfg.unit(ctx, "start", n.ID) // they share the port, so only the first one
		}
	}
	return nil
}

func printServers(cfg *Config) error {
	list, err := cfg.instances()
	if err != nil {
		return err
	}
	for _, n := range list {
		state := "stopped"
		if c, err := dialServer(cfg, n.ID); err == nil {
			c.Close()
			state = "running"
		}
		fmt.Printf("%-26s %-8s %-28s %s\n", n.ID, state, n.label(), n.Name)
	}
	return nil
}
