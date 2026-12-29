package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
)

// ChatMessage is one line of the chat history.
type ChatMessage struct {
	ID     int64     `json:"id"`
	Server string    `json:"server"`
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"` // chat, command, admin, private, auto, join, leave, death, boss, event, warned
	Author string    `json:"author"`
	Text   string    `json:"text"`

	visit int64
}

// AuditEntry records one administrative action.
type AuditEntry struct {
	ID     int64     `json:"id"`
	Time   time.Time `json:"time"`
	Admin  string    `json:"admin"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}

// Admin is a web administrator.
type Admin struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Lang      string     `json:"lang"`
	Created   time.Time  `json:"created"`
	LastLogin *time.Time `json:"lastLogin"`
}

type store struct{ db *sql.DB }

// migrations are applied in order and must never be edited once released.
var migrations = [][]string{
	{
		`ALTER DATABASE CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci`,
		`CREATE TABLE admins (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			name VARCHAR(64) NOT NULL UNIQUE,
			password VARCHAR(255) NOT NULL,
			lang CHAR(2) NOT NULL DEFAULT 'en',
			created DATETIME NOT NULL,
			last_login DATETIME NULL)`,
		`CREATE TABLE sessions (
			token BINARY(32) PRIMARY KEY,
			admin_id BIGINT NOT NULL,
			expires DATETIME NOT NULL,
			KEY (expires),
			FOREIGN KEY (admin_id) REFERENCES admins(id) ON DELETE CASCADE)`,
		`CREATE TABLE audit (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			time DATETIME(3) NOT NULL,
			admin VARCHAR(64) NOT NULL,
			action VARCHAR(64) NOT NULL,
			detail TEXT NOT NULL,
			KEY (time))`,
		`CREATE TABLE options (
			name VARCHAR(100) PRIMARY KEY,
			value MEDIUMTEXT NOT NULL)`,
		`CREATE TABLE players (
			player VARCHAR(100) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin PRIMARY KEY,
			name VARCHAR(100) NOT NULL,
			first DATETIME NOT NULL,
			seen DATETIME NOT NULL,
			role VARCHAR(16) NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT '',
			KEY (seen))`,
		`CREATE TABLE visits (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			server VARCHAR(32) NOT NULL,
			player VARCHAR(100) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
			name VARCHAR(100) NOT NULL,
			ip VARCHAR(64) NOT NULL,
			started DATETIME(3) NOT NULL,
			seen DATETIME(3) NOT NULL,
			ended DATETIME(3) NULL,
			reason VARCHAR(16) NOT NULL,
			KEY (player, id),
			KEY (ip),
			KEY (ended))`,
		`CREATE TABLE chat (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			server VARCHAR(32) NOT NULL,
			time DATETIME(3) NOT NULL,
			kind VARCHAR(16) NOT NULL,
			author VARCHAR(255) NOT NULL,
			player VARCHAR(100) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '',
			text TEXT NOT NULL,
			visit BIGINT NOT NULL DEFAULT 0,
			KEY (server, id),
			KEY (player, id),
			KEY (visit),
			KEY (time))`,
		`CREATE TABLE bans (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			server VARCHAR(32) NOT NULL,
			kind VARCHAR(8) NOT NULL,
			value VARCHAR(100) NOT NULL,
			name VARCHAR(255) NOT NULL,
			reason TEXT NOT NULL,
			admin VARCHAR(64) NOT NULL,
			made DATETIME NOT NULL,
			until DATETIME NULL)`,
		`CREATE TABLE message_templates (
			id CHAR(12) PRIMARY KEY,
			created DATETIME(6) NOT NULL,
			data MEDIUMTEXT NOT NULL)`,
		`CREATE TABLE status_history (
			time DATETIME PRIMARY KEY,
			cpu FLOAT NULL,
			cpu_max FLOAT NULL,
			cpu_wait FLOAT NULL,
			cpu_steal FLOAT NULL,
			load1 FLOAT NULL,
			mem DOUBLE NULL,
			swap DOUBLE NULL,
			disk DOUBLE NULL,
			disk_read FLOAT NULL,
			disk_write FLOAT NULL,
			net_in FLOAT NULL,
			net_out FLOAT NULL,
			app_cpu FLOAT NULL,
			app_mem DOUBLE NULL,
			db_cpu FLOAT NULL,
			db_mem DOUBLE NULL)`,
		`CREATE TABLE server_history (
			server VARCHAR(32) NOT NULL,
			time DATETIME NOT NULL,
			speed FLOAT NULL,
			speed_min FLOAT NULL,
			players FLOAT NULL,
			npcs FLOAT NULL,
			items FLOAT NULL,
			game_cpu FLOAT NULL,
			game_cpu_max FLOAT NULL,
			game_mem DOUBLE NULL,
			PRIMARY KEY (server, time),
			KEY (time))`,
		`CREATE TABLE backup_targets (
			id CHAR(12) PRIMARY KEY,
			created DATETIME(6) NOT NULL,
			data MEDIUMTEXT NOT NULL,
			last TEXT NULL)`,
		`CREATE TABLE backup_log (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			time DATETIME NOT NULL,
			kind VARCHAR(8) NOT NULL,
			data MEDIUMTEXT NOT NULL,
			KEY (kind, id))`,
		`CREATE TABLE catalogue (
			source VARCHAR(12) NOT NULL,
			id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
			slug VARCHAR(191) NOT NULL,
			name VARCHAR(191) NOT NULL,
			text TEXT NOT NULL,
			author VARCHAR(100) NOT NULL,
			icon TEXT NOT NULL,
			url TEXT NOT NULL,
			downloads BIGINT NOT NULL,
			updated DATETIME NOT NULL,
			versions TEXT NOT NULL,
			loaders VARCHAR(200) NOT NULL,
			kinds VARCHAR(255) NOT NULL,
			PRIMARY KEY (source, id),
			KEY (downloads),
			KEY (name))`,
		`CREATE TABLE catalogue_for (
			source VARCHAR(12) NOT NULL,
			id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
			mc VARCHAR(16) NOT NULL,
			loader VARCHAR(12) NOT NULL,
			seen DATETIME NOT NULL,
			PRIMARY KEY (source, id, mc, loader),
			KEY (mc, loader))`,
	},
}

// dataSource describes the connection. With parse, times are read as times and not as texts.
func dataSource(c DBConfig, parse bool) string {
	m := mysql.NewConfig()
	m.User, m.Passwd, m.DBName = c.User, c.Password, c.Name
	m.Net, m.Addr = "tcp", c.Address
	if len(c.Address) > 0 && c.Address[0] == '/' {
		m.Net = "unix"
	}
	m.ParseTime, m.Loc = parse, time.UTC
	m.Params = map[string]string{"time_zone": "'+00:00'"}
	m.Collation = "utf8mb4_unicode_ci"
	m.Timeout = 5 * time.Second
	return m.FormatDSN()
}

func openStore(ctx context.Context, c DBConfig) (*store, error) {
	db, err := sql.Open("mysql", dataSource(c, true))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(3 * time.Minute)
	for i := 0; ; i++ {
		if err = db.PingContext(ctx); err == nil {
			break
		}
		if i == 15 || ctx.Err() != nil {
			return nil, fmt.Errorf("cannot reach the database: %w", err)
		}
		time.Sleep(2 * time.Second)
	}
	s := &store{db}
	return s, s.migrate(ctx)
}

func (s *store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INT NOT NULL)`); err != nil {
		return err
	}
	have := 0
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM schema_version`).Scan(&have); err != nil {
		return err
	}
	if have > len(migrations) {
		return fmt.Errorf("the database schema (%d) is newer than this version of MCAdmin", have)
	}
	for v := have; v < len(migrations); v++ {
		for _, q := range migrations[v] {
			if _, err := s.db.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("database migration %d: %w", v+1, err)
			}
		}
		if _, err := s.db.ExecContext(ctx, `INSERT INTO schema_version VALUES (?)`, v+1); err != nil {
			return err
		}
	}
	return nil
}

// option returns a setting of MCAdmin itself, empty when it was never changed.
func (s *store) option(name string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM options WHERE name=?`, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return v, err
}

func (s *store) setOption(name, value string) error {
	_, err := s.db.Exec(`REPLACE INTO options VALUES (?,?)`, name, value)
	return err
}

func (s *store) addChat(m *ChatMessage) error {
	m.Time = time.Now().UTC()
	player := ""
	switch m.Kind {
	case "chat", "command", "join", "leave", "death", "warned":
		player = playerKey(m.Author)
	}
	r, err := s.db.Exec(`INSERT INTO chat (server,time,kind,author,player,text,visit) VALUES (?,?,?,?,?,?,?)`, m.Server, m.Time, m.Kind, m.Author, player, m.Text, m.visit)
	if err == nil {
		m.ID, _ = r.LastInsertId()
	}
	return err
}

func chatRows(rows *sql.Rows, err error) ([]ChatMessage, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatMessage{}
	for rows.Next() {
		var m ChatMessage
		if err := rows.Scan(&m.ID, &m.Server, &m.Time, &m.Kind, &m.Author, &m.Text); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

const chatSelect = `SELECT id,server,time,kind,author,text FROM chat `

func (s *store) chat(server string, before int64, limit int) ([]ChatMessage, error) {
	if before <= 0 {
		before = 1 << 62
	}
	return chatRows(s.db.Query(chatSelect+`WHERE server=? AND id<? ORDER BY id DESC LIMIT ?`, server, before, limit))
}

func (s *store) chatOf(player string, limit int) ([]ChatMessage, error) {
	return chatRows(s.db.Query(chatSelect+`WHERE player=? AND kind IN ('chat','command','warned') ORDER BY id DESC LIMIT ?`, player, limit))
}

func (s *store) searchChat(server, text string, limit int) ([]ChatMessage, error) {
	return chatRows(s.db.Query(chatSelect+`WHERE (?='' OR server=?) AND text LIKE ? AND kind IN ('chat','command','admin','private') ORDER BY id DESC LIMIT ?`, server, server, like(text), limit))
}

func (s *store) addAudit(admin, action, detail string) error {
	_, err := s.db.Exec(`INSERT INTO audit (time,admin,action,detail) VALUES (?,?,?,?)`, time.Now().UTC(), admin, action, detail)
	return err
}

func (s *store) audit(limit int) ([]AuditEntry, error) {
	return auditRows(s.db.Query(`SELECT id,time,admin,action,detail FROM audit ORDER BY id DESC LIMIT ?`, limit))
}

func (s *store) auditOf(admin string, limit int) ([]AuditEntry, error) {
	return auditRows(s.db.Query(`SELECT id,time,admin,action,detail FROM audit WHERE admin=? ORDER BY id DESC LIMIT ?`, admin, limit))
}

func auditRows(rows *sql.Rows, err error) ([]AuditEntry, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		if err := rows.Scan(&a.ID, &a.Time, &a.Admin, &a.Action, &a.Detail); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *store) admins() ([]Admin, error) {
	rows, err := s.db.Query(`SELECT id,name,lang,created,last_login FROM admins ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Admin{}
	for rows.Next() {
		var a Admin
		if err := rows.Scan(&a.ID, &a.Name, &a.Lang, &a.Created, &a.LastLogin); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *store) cleanup() {
	now := time.Now().UTC()
	s.db.Exec(`DELETE FROM sessions WHERE expires<?`, now)
	s.db.Exec(`DELETE FROM status_history WHERE time<?`, now.AddDate(0, 0, -90))
	s.db.Exec(`DELETE FROM server_history WHERE time<?`, now.AddDate(0, 0, -90))
	s.db.Exec(`DELETE FROM audit WHERE time<?`, now.AddDate(-1, 0, 0))
	if days := s.historyDays(); days > 0 {
		old := now.AddDate(0, 0, -days)
		s.db.Exec(`DELETE FROM chat WHERE time<?`, old)
		s.db.Exec(`DELETE FROM visits WHERE ended<?`, old)
		s.db.Exec(`DELETE p FROM players p LEFT JOIN visits v ON v.player=p.player WHERE v.id IS NULL AND p.seen<? AND p.role='' AND p.note=''`, old)
	}
}
