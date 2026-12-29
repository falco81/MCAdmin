// MCAdmin is a web administration interface for modded Minecraft servers.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

// DBConfig holds the database connection.
type DBConfig struct {
	Address  string `json:"address"` // host:port or an absolute socket path
	Name     string `json:"name"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// Config is read from /etc/MCAdmin/config.json.
type Config struct {
	Listen  string   `json:"listen"`
	GameDir string   `json:"minecraft_dir"`
	WebDir  string   `json:"web_dir"`
	Meter   string   `json:"meter_file"` // measures blocks inside of the game
	RunDir  string   `json:"run_dir"`    // sockets of running servers
	Port    int      `json:"port"`       // of the game, the same for all instances because only one runs
	Direct  bool     `json:"direct"`     // start game servers without systemd, for development only
	DB      DBConfig `json:"database"`

	path string
}

func loadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{Listen: "127.0.0.1:8092", GameDir: "/opt/minecraft-servers", WebDir: "/opt/MCAdmin/web", Meter: "/opt/MCAdmin/meter.jar", RunDir: "/run/mcadmin", Port: 25565}
	c.path = path
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

const usageText = `MCAdmin %s

Usage: mcadmin [--config FILE] COMMAND

Commands:
  serve              run the web service
  set-password NAME  create an administrator or reset a password (read from standard input)
  servers            list the instances
  alias [add|remove NAME...]
                     list or change other addresses of the web interface (as root)
  import DIRECTORY [--name NAME] [--stop UNIT] [--memory MB] [--java N] [--move] [--yes]
                     take over an existing Minecraft server with its mods, settings and world
                     (as root). It is copied, or with --move moved, which needs no more space.
                     --stop stops and disables its old systemd service first
  run ID             run one game server (used by mcadmin-server@ID.service)
  autostart          start the instance that should run after a boot (used at boot)
  update VERSION     download, verify and install a release (as root, used by the web interface)
  restore FILE [--yes] [--only app|game] [--password-file FILE]
                     show what is in a backup, with --yes put it back (as root)
  migrate            create or update the database tables
  version            print the version
`

func main() {
	log.SetFlags(0)
	cfgPath := flag.String("config", "/etc/MCAdmin/config.json", "configuration file")
	flag.Usage = func() { fmt.Fprintf(os.Stderr, usageText, version) }
	flag.Parse()
	switch flag.Arg(0) {
	case "version":
		fmt.Println(version)
		return
	case "help":
		fmt.Printf(usageText, version)
		return
	case "serve", "migrate", "set-password", "update", "run", "autostart", "servers", "import", "restore", "alias":
	default:
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if flag.Arg(0) == "alias" { // needs no configuration and no database
		if err := runAlias(flag.Args()[1:]); err != nil {
			log.Fatal("error: ", err)
		}
		return
	}
	if err := command(ctx, *cfgPath, flag.Args()); err != nil {
		log.Fatal("error: ", err)
	}
}

func command(ctx context.Context, path string, args []string) error {
	cfg, err := loadConfig(path)
	if err != nil {
		return err
	}
	arg := ""
	if len(args) > 1 {
		arg = args[1]
	}
	switch args[0] { // these work without the database
	case "run":
		return runServer(ctx, cfg, arg)
	case "autostart":
		return autostart(ctx, cfg)
	case "servers":
		return printServers(cfg)
	case "import":
		return runImport(ctx, cfg, args[1:])
	case "restore":
		return runRestore(ctx, cfg, args[1:])
	}
	db, err := openStore(ctx, cfg.DB)
	if err != nil {
		return err
	}
	switch args[0] {
	case "serve":
		return serve(ctx, cfg, db)
	case "set-password":
		return setPassword(db, arg)
	case "update":
		return runUpdate(ctx, db, arg)
	}
	return nil
}

func setPassword(db *store, name string) error {
	if !adminName.MatchString(name) {
		return errors.New("the name must have 2-32 letters, digits, dots, dashes or underscores")
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" && err != nil {
		return errors.New("no password on standard input")
	}
	if validPassword(pw) != nil {
		return errors.New("the password must have at least 10 characters")
	}
	_, err = db.db.Exec(`INSERT INTO admins (name,password,created) VALUES (?,?,?) ON DUPLICATE KEY UPDATE password=VALUES(password)`, name, hashPassword(pw), time.Now().UTC())
	if err != nil {
		return err
	}
	_, err = db.db.Exec(`DELETE s FROM sessions s JOIN admins a ON a.id=s.admin_id WHERE a.name=?`, name)
	return err
}

func newServer(cfg *Config, db *store) *server {
	s := &server{cfg: cfg, db: db, hub: newHub(), limit: newThrottle(), games: map[string]*Game{}}
	s.backups = backups{srv: s, dir: backupState}
	return s
}

func serve(ctx context.Context, cfg *Config, db *store) error {
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	s := newServer(cfg, db)
	s.quit, s.ctx = quit, ctx
	if err := s.closeVisits(); err != nil {
		return err
	}
	if err := s.dropNumbers(); err != nil {
		return err
	}
	if err := s.db.seedTemplates(false); err != nil {
		return err
	}
	s.loadRoles()
	s.loadTags()
	if err := s.loadPlayers(); err != nil {
		return err
	}
	for _, p := range []string{"servers/.new-*", "servers/*/.next-*", "servers/*/.world-*", ".upload-*", "java/.new-*"} { // what an interrupted work has left
		old, _ := filepath.Glob(filepath.Join(cfg.GameDir, p))
		for _, d := range old {
			os.RemoveAll(d)
		}
	}
	if err := s.loadGames(); err != nil {
		return err
	}
	go s.hub.stateLoop(ctx, s.overview)
	go s.watchStatus(ctx)
	go s.watchUpdates(ctx)
	go s.watchBans(ctx)
	go s.backups.watch(ctx)
	go func() {
		for t := time.NewTicker(time.Hour); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.db.cleanup()
			}
		}
	}()

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(c)
		srv.Close()
	}()
	log.Printf("MCAdmin %s listening on %s", version, cfg.Listen)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
