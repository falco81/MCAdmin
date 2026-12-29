package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The command import: an existing server becomes an instance of MCAdmin.

var javaVersionLine = regexp.MustCompile(`(?m)^JAVA_VERSION="?(\d+)(?:\.(\d+))?`)

// javaOf reads the main version from the file release of a runtime.
func javaOf(home string) int {
	b, _ := os.ReadFile(filepath.Join(home, "release"))
	m := javaVersionLine.FindStringSubmatch(string(b))
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if n == 1 {
		n, _ = strconv.Atoi(m[2])
	}
	return n
}

// ownJava finds a runtime that came with the instance, the installer of FTB puts one into jre.
func ownJava(play string, major int) (string, int) {
	best, found := "", 0
	for _, p := range []string{"jre/bin/java", "jre/*/bin/java", "java/bin/java", "java/*/bin/java"} {
		l, _ := filepath.Glob(filepath.Join(play, p))
		for _, x := range l {
			if v := javaOf(filepath.Dir(filepath.Dir(x))); isFile(x) && v > 0 && (major == 0 || v == major) && v > found {
				best, found = x, v
			}
		}
	}
	return best, found
}

var scriptMemory = regexp.MustCompile(`-Xmx(\d+)([MmGg])`)

// memoryOf looks for the heap in files with arguments and in scripts.
func memoryOf(dir string) int {
	for _, p := range []string{"user_jvm_args.txt", "variables.txt", "*.sh"} {
		l, _ := filepath.Glob(filepath.Join(dir, p))
		for _, f := range l {
			b, _ := os.ReadFile(f)
			for _, line := range strings.Split(string(b), "\n") {
				if m := scriptMemory.FindStringSubmatch(line); m != nil && !strings.HasPrefix(strings.TrimSpace(line), "#") {
					n, _ := strconv.Atoi(m[1])
					if strings.EqualFold(m[2], "g") {
						n *= 1024
					}
					return n
				}
			}
		}
	}
	return 0
}

func runImport(ctx context.Context, cfg *Config, args []string) error {
	usage := errors.New("usage: mcadmin import DIRECTORY [--name NAME] [--stop UNIT] [--memory MB] [--java N] [--move] [--yes]")
	dir, name, unit, memory, java, yes, move := "", "", "", "", "", false, false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--yes":
			yes = true
		case a == "--move":
			move = true
		case slices.Contains([]string{"--name", "--stop", "--memory", "--java"}, a) && i+1 < len(args):
			i++
			*map[string]*string{"--name": &name, "--stop": &unit, "--memory": &memory, "--java": &java}[a] = args[i]
		case dir == "" && !strings.HasPrefix(a, "-"):
			dir = a
		default:
			return usage
		}
	}
	if dir == "" {
		return usage
	}
	if os.Getuid() != 0 && !cfg.Direct {
		return errors.New("run this as root")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	if rel, err := filepath.Rel(dir, cfg.GameDir); err == nil && filepath.IsLocal(rel) {
		return fmt.Errorf("%s contains the directory of MCAdmin", dir)
	}
	if rel, err := filepath.Rel(cfg.GameDir, dir); err == nil && filepath.IsLocal(rel) {
		return fmt.Errorf("%s already belongs to MCAdmin", dir)
	}
	if _, err := launch(dir); err != nil {
		return err
	}
	if name == "" {
		name = filepath.Base(dir)
	}
	if name = cleanText(name); !goodServerName(name) {
		return errors.New("choose another name with --name NAME")
	}
	n := &instance{Name: name, Created: time.Now().UTC(), Every: 24, Keep: 7, Snapshot: time.Now().UTC()}
	detect(dir, n)
	if n.MC == "" {
		return errors.New("the version of Minecraft could not be found out")
	}
	if n.Loader == "" {
		n.Loader = "vanilla"
	}
	if n.Memory, _ = strconv.Atoi(memory); memory == "" {
		if n.Memory = memoryOf(dir); n.Memory == 0 {
			n.Memory = 6144
		}
	}
	if n.Memory < 512 || n.Memory > 1<<20 {
		return errors.New("bad number of megabytes")
	}
	if java != "" {
		if n.Java, _ = strconv.Atoi(java); n.Java < 8 || n.Java > 99 {
			return errors.New("bad version of Java")
		}
	} else if _, v := ownJava(dir, 0); v > 0 && v != usualJava(n.MC) {
		n.Java = v // the pack was made for it
	}
	conf := &gameConfig{}
	if b, err := os.ReadFile(filepath.Join(dir, "server.properties")); err == nil {
		conf = parseGameConfig(b)
	}
	world := worldFileName(conf)
	n.Plain = compareGames(n.MC, "1.13") < 0
	_, bundled := ownJava(dir, n.javaMajor())
	fmt.Printf("\nServer:   %s\nFrom:     %s\nVersion:  %s\nJava:     %d%s\nMemory:   %d MB\n", name, dir, n.label(), n.javaMajor(), cond(bundled > 0, ", it is in the directory", ""), n.Memory)
	if fi, err := os.Stat(filepath.Join(dir, world, "level.dat")); err == nil {
		fmt.Printf("World:    %s, saved %s\n", world, fi.ModTime().Format("2006-01-02 15:04"))
	} else {
		fmt.Printf("World:    a new one will be made\n")
	}
	if unit != "" {
		fmt.Printf("Stop:     %s will be stopped and disabled\n", unit)
	}
	if move {
		fmt.Println("Move:     the directory will be moved, not copied")
	}
	if n.Plain {
		fmt.Println("\nMinecraft before 1.13 has other commands. The console, files, mods and backups work, control of the world does not.")
	}
	if l, _ := filepath.Glob("/proc/[0-9]*/cwd"); unit == "" {
		for _, p := range l {
			if at, err := os.Readlink(p); err == nil && at == dir {
				return errors.New("a process works in this directory. Stop the server first, or use --stop UNIT")
			}
		}
	}
	if !yes {
		fmt.Println("\nNothing was changed. Run the command again with --yes to import the server.")
		return nil
	}
	if unit != "" {
		for _, verb := range []string{"stop", "disable"} {
			if b, err := exec.CommandContext(ctx, "systemctl", verb, unit).CombinedOutput(); err != nil {
				return fmt.Errorf("systemctl %s %s: %s", verb, unit, strings.TrimSpace(string(b)))
			}
		}
	}
	n.ID = cfg.newID(name)
	if err := takeIn(cfg, n, dir, move); err != nil {
		return err
	}
	if !cfg.Direct {
		if err := giveTo(cfg.GameDir, "mcadmin.service"); err != nil {
			return err
		}
		if err := exec.CommandContext(ctx, "systemctl", "try-restart", "mcadmin.service").Run(); err != nil {
			return err
		}
	}
	fmt.Printf("\nDone. The instance %s is in MCAdmin and can be started there.\n", n.ID)
	return nil
}

func cond(b bool, x, y string) string {
	if b {
		return x
	}
	return y
}

// takeIn copies or moves a server. The instance appears when everything is ready.
func takeIn(cfg *Config, n *instance, dir string, move bool) error {
	base := filepath.Join(cfg.GameDir, "servers")
	if err := os.MkdirAll(base, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(base, ".new-")
	if err != nil {
		return err
	}
	game, moved := filepath.Join(tmp, "game"), false
	defer func() {
		if !moved {
			os.RemoveAll(tmp)
		} else {
			os.Remove(tmp) // only when it is empty, a server that was moved is never deleted
		}
	}()
	os.Chmod(tmp, 0755)
	if move {
		moved = os.Rename(dir, game) == nil // another file system needs a copy
	}
	if !moved {
		if err := copyTree(dir, game, func(rel string) bool {
			return rel == "logs" || rel == "crash-reports" || filepath.Base(rel) == "session.lock"
		}); err != nil {
			return err
		}
	}
	back := func(err error) error {
		if moved {
			if e := os.Rename(game, dir); e != nil {
				return fmt.Errorf("%w; the server stayed in %s: %v", err, game, e)
			}
		}
		return err
	}
	p := filepath.Join(game, "server.properties")
	conf := &gameConfig{}
	if b, err := os.ReadFile(p); err == nil {
		conf = parseGameConfig(b)
	}
	conf.set("server-port", strconv.Itoa(cfg.Port))
	conf.drop("server-ip")
	if err := writeFile(p, strings.NewReader(strings.Join(conf.lines, "\n")+"\n")); err != nil {
		return back(err)
	}
	if err := os.Rename(tmp, cfg.serverDir(n.ID)); err != nil {
		return back(err)
	}
	if err := cfg.saveInstance(n); err != nil {
		return err
	}
	if move && !moved {
		return os.RemoveAll(dir)
	}
	return nil
}

// giveTo gives everything in a directory to the user of a unit.
func giveTo(dir, unit string) error {
	uid, gid, err := unitUser(unit)
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}
func unitUser(unit string) (int, int, error) {
	b, err := exec.Command("systemctl", "show", "-p", "User", "--value", unit).Output()
	if err != nil {
		return 0, 0, err
	}
	u, err := user.Lookup(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, 0, err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	if uid == 0 {
		return 0, 0, fmt.Errorf("%s must not run as root", unit)
	}
	return uid, gid, nil
}
