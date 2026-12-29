package main

import (
	"bufio"
	"context"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Performance of the machine and of the game servers. A sample is taken every few seconds, and one line
// with the averages of each minute goes to the database for the machine and for every running game server.

const sampleEvery = 10 * time.Second

// statusColumns are the stored figures, in the order of the table status_history. Percentages of
// processes count one processor core as 100. Names ending in _max and _min hold the extremes.
var statusColumns = []string{
	"cpu", "cpu_max", "cpu_wait", "cpu_steal", "load1", "mem", "swap",
	"disk", "disk_read", "disk_write", "net_in", "net_out",
	"app_cpu", "app_mem", "db_cpu", "db_mem",
}

// serverColumns belong to one game server, speed is in percent of the full speed. A server without
// players sleeps and has no speed.
var serverColumns = []string{"speed", "speed_min", "players", "npcs", "items", "game_cpu", "game_cpu_max", "game_mem"}

type figures map[string]float64

type fileSystem struct {
	Path  string `json:"path"`
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
}

// statusNow is the newest sample with everything that needs no history.
type statusNow struct {
	Time      time.Time    `json:"time"`
	Values    figures      `json:"values"`
	Cores     []float64    `json:"cores"`
	Load      [3]float64   `json:"load"`
	MemTotal  float64      `json:"memTotal"`
	SwapTotal float64      `json:"swapTotal"`
	Disks     []fileSystem `json:"disks"`
	BootTime  int64        `json:"bootTime"`
	OS        string       `json:"os"`
	Kernel    string       `json:"kernel"`
	Processor string       `json:"processor"`
	DBVersion string       `json:"dbVersion"`
	DBSize    float64      `json:"dbSize"`
	SavesSize float64      `json:"savesSize"`
	Servers   []serverNow  `json:"servers"`
}

// serverNow is the newest sample of a running game server.
type serverNow struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Since   int64   `json:"since"`
	Threads int     `json:"threads"`
	Values  figures `json:"values"`
}

type status struct {
	mu      sync.RWMutex
	now     *statusNow
	watched time.Time // when somebody last looked at the page
	recent  []recentSample
}

// procRoot is replaced by the tests.
var procRoot = "/proc"

type cpuTimes struct{ total, idle, wait, steal float64 }

type counters struct {
	at          time.Time
	cpu         []cpuTimes // the whole server first, then each core
	procs       map[int]float64
	read, write float64
	in, out     float64
}

type sampler struct {
	s        *server
	last     *counters
	dbPID    int
	fixed    statusNow
	slowNext time.Time
}

func readLines(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

func atof(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }

func readCPU() (out []cpuTimes, boot int64) {
	for _, l := range readLines(filepath.Join(procRoot, "stat")) {
		f := strings.Fields(l)
		if len(f) > 1 && f[0] == "btime" {
			boot, _ = strconv.ParseInt(f[1], 10, 64)
		}
		if len(f) < 9 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var c cpuTimes
		for i, v := range f[1:9] { // guest times are already part of user and nice
			n := atof(v)
			c.total += n
			switch i {
			case 3:
				c.idle = n
			case 4:
				c.wait = n
			case 7:
				c.steal = n
			}
		}
		out = append(out, c)
	}
	return out, boot
}

func readMemory() map[string]float64 {
	m := map[string]float64{}
	for _, l := range readLines(filepath.Join(procRoot, "meminfo")) {
		if f := strings.Fields(l); len(f) >= 2 {
			m[strings.TrimSuffix(f[0], ":")] = atof(f[1]) * 1024
		}
	}
	return m
}

// physical reports whether a disk or network card is a real one. Partitions, bridges and loop
// devices would count the same bytes twice.
func physical(class, name string) bool {
	_, err := os.Stat(filepath.Join("/sys", class, name, "device"))
	return err == nil
}

func readNetwork() (in, out float64) {
	var allIn, allOut float64
	real := false
	for _, l := range readLines(filepath.Join(procRoot, "net/dev")) {
		name, rest, ok := strings.Cut(l, ":")
		f := strings.Fields(rest)
		if name = strings.TrimSpace(name); !ok || name == "lo" || len(f) < 9 {
			continue
		}
		allIn, allOut = allIn+atof(f[0]), allOut+atof(f[8])
		if physical("class/net", name) {
			real = true
			in, out = in+atof(f[0]), out+atof(f[8])
		}
	}
	if !real {
		return allIn, allOut
	}
	return in, out
}

func readDisks() (read, write float64) {
	for _, l := range readLines(filepath.Join(procRoot, "diskstats")) {
		if f := strings.Fields(l); len(f) >= 10 && physical("block", f[2]) {
			read, write = read+atof(f[5])*512, write+atof(f[9])*512
		}
	}
	return read, write
}

type process struct {
	cpu, memory float64 // seconds used so far, bytes in memory
	threads     int
}

func readProcess(pid int) (process, bool) {
	dir := filepath.Join(procRoot, strconv.Itoa(pid))
	b, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return process{}, false
	}
	// The name in brackets may contain spaces and brackets.
	f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
	if len(f) < 22 {
		return process{}, false
	}
	threads, _ := strconv.Atoi(f[17])
	return process{(atof(f[11]) + atof(f[12])) / 100, atof(f[21]) * float64(os.Getpagesize()), threads}, true
}

func (p *sampler) findDatabase() int {
	is := func(pid int) bool {
		b, _ := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "comm"))
		n := strings.TrimSpace(string(b))
		return n == "mariadbd" || n == "mysqld"
	}
	if p.dbPID != 0 && is(p.dbPID) {
		return p.dbPID
	}
	p.dbPID = 0
	dirs, _ := os.ReadDir(procRoot)
	for _, d := range dirs {
		if n, err := strconv.Atoi(d.Name()); err == nil && is(n) {
			p.dbPID = n
			break
		}
	}
	return p.dbPID
}

func share(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return math.Min(100, math.Max(0, part/whole*100))
}

func (p *sampler) sample(ctx context.Context) *statusNow {
	n := p.fixed
	v := figures{}
	n.Values, n.Cores = v, []float64{}

	n.Servers = []serverNow{}
	now := &counters{at: time.Now(), procs: map[int]float64{}}
	now.cpu, n.BootTime = readCPU()
	now.in, now.out = readNetwork()
	now.read, now.write = readDisks()

	mem := readMemory()
	n.MemTotal, n.SwapTotal = mem["MemTotal"], mem["SwapTotal"]
	v["mem"], v["swap"] = mem["MemTotal"]-mem["MemAvailable"], mem["SwapTotal"]-mem["SwapFree"]
	if f := strings.Fields(strings.Join(readLines(filepath.Join(procRoot, "loadavg")), " ")); len(f) >= 3 {
		n.Load = [3]float64{atof(f[0]), atof(f[1]), atof(f[2])}
		v["load1"] = n.Load[0]
	}

	groups := map[string][]int{"app": {os.Getpid()}}
	if pid := p.findDatabase(); pid != 0 {
		groups["db"] = []int{pid}
	}
	for _, g := range p.s.allGames() {
		g.mu.RLock()
		x := serverNow{ID: g.id, Name: g.inst.Name, Since: g.since, Values: figures{}}
		pid, st := g.pid, g.state
		g.mu.RUnlock()
		q, ok := readProcess(pid)
		if pid == 0 || !ok {
			continue
		}
		now.procs[pid] = q.cpu
		x.Threads, x.Values["game_mem"] = q.threads, q.memory
		if p.last != nil {
			if before, ok := p.last.procs[pid]; ok {
				x.Values["game_cpu"] = math.Max(0, q.cpu-before) / math.Max(0.1, now.at.Sub(p.last.at).Seconds()) * 100
			}
		}
		if st != nil {
			x.Values["players"], x.Values["npcs"], x.Values["items"] = float64(len(st.Players)), float64(st.NPCs), float64(st.Items)
			if len(st.Players) > 0 {
				x.Values["speed"] = math.Min(100, st.Rate/fullRate*100)
			}
		}
		n.Servers = append(n.Servers, x)
	}
	used := map[string]float64{}
	for name, pids := range groups {
		for _, pid := range pids {
			q, ok := readProcess(pid)
			if !ok {
				continue
			}
			now.procs[pid] = q.cpu
			v[name+"_mem"] += q.memory
			if p.last != nil {
				if before, ok := p.last.procs[pid]; ok {
					used[name] += math.Max(0, q.cpu-before)
					v[name+"_cpu"] = 0
				}
			}
		}
	}

	if l := p.last; l != nil {
		if secs := now.at.Sub(l.at).Seconds(); secs > 0 {
			for name, u := range used {
				v[name+"_cpu"] = u / secs * 100
			}
			for name, d := range map[string]float64{"disk_read": now.read - l.read, "disk_write": now.write - l.write, "net_in": now.in - l.in, "net_out": now.out - l.out} {
				v[name] = math.Max(0, d/secs)
			}
		}
		if len(l.cpu) == len(now.cpu) {
			for i := range now.cpu {
				a, b := l.cpu[i], now.cpu[i]
				total := b.total - a.total
				busy := share(total-(b.idle-a.idle)-(b.wait-a.wait), total)
				if i > 0 {
					n.Cores = append(n.Cores, busy)
					continue
				}
				v["cpu"], v["cpu_wait"], v["cpu_steal"] = busy, share(b.wait-a.wait, total), share(b.steal-a.steal, total)
			}
		}
	}
	p.last = now

	n.Disks = p.disks()
	for _, d := range n.Disks {
		if d.Path == p.s.cfg.GameDir || len(n.Disks) == 1 {
			v["disk"] = float64(d.Used)
		}
	}
	if _, ok := v["disk"]; !ok && len(n.Disks) > 0 {
		v["disk"] = float64(n.Disks[0].Used)
	}
	n.Time = now.at
	return &n
}

// disks lists the file systems of the server, the game and the database, each of them once.
func (p *sampler) disks() []fileSystem {
	out, seen := []fileSystem{}, map[uint64]bool{}
	for _, path := range []string{p.s.cfg.GameDir, "/", "/var/lib/mysql"} {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		dev := uint64(info.Sys().(*syscall.Stat_t).Dev)
		var f syscall.Statfs_t
		if seen[dev] || syscall.Statfs(path, &f) != nil || f.Blocks == 0 {
			continue
		}
		seen[dev] = true
		size := uint64(f.Bsize)
		out = append(out, fileSystem{path, (f.Blocks - f.Bfree + f.Bavail) * size, (f.Blocks - f.Bfree) * size})
	}
	return out
}

// slow collects what hardly changes and costs more to find out.
func (p *sampler) slow(ctx context.Context) {
	p.slowNext = time.Now().Add(10 * time.Minute)
	f := &p.fixed
	if f.OS == "" {
		for _, l := range readLines("/etc/os-release") {
			if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
				f.OS = strings.Trim(v, `"`)
			}
		}
		f.Kernel = strings.Join(readLines(filepath.Join(procRoot, "sys/kernel/osrelease")), "")
		if c, err := os.Open(filepath.Join(procRoot, "cpuinfo")); err == nil {
			for s := bufio.NewScanner(c); f.Processor == "" && s.Scan(); {
				if k, v, _ := strings.Cut(s.Text(), ":"); strings.TrimSpace(k) == "model name" {
					f.Processor = strings.TrimSpace(v)
				}
			}
			c.Close()
		}
		if f.Processor == "" {
			f.Processor = runtime.GOARCH
		}
	}
	p.s.db.db.QueryRowContext(ctx, `SELECT VERSION(),COALESCE((SELECT SUM(data_length+index_length) FROM information_schema.tables WHERE table_schema=DATABASE()),0)`).Scan(&f.DBVersion, &f.DBSize)
	f.SavesSize = 0
	filepath.WalkDir(filepath.Join(p.s.cfg.GameDir, "servers"), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				f.SavesSize += float64(i.Size())
			}
		}
		return nil
	})
}

// minute collects the samples of one minute.
type minute struct {
	start  time.Time
	sum, n figures
	ext    figures
}

func (m *minute) add(v figures) {
	for k, x := range v {
		m.sum[k] += x
		m.n[k]++
		if old, ok := m.ext[k+"_max"]; !ok || x > old {
			m.ext[k+"_max"] = x
		}
		if old, ok := m.ext[k+"_min"]; !ok || x < old {
			m.ext[k+"_min"] = x
		}
	}
}

// row returns the values for the database, nil where nothing was measured.
func (m *minute) row(columns []string) []any {
	out := []any{}
	for _, c := range columns {
		if x, ok := m.ext[c]; ok {
			out = append(out, x)
		} else if m.n[c] > 0 {
			out = append(out, m.sum[c]/m.n[c])
		} else {
			out = append(out, nil)
		}
	}
	return out
}

func newMinute(t time.Time) *minute {
	return &minute{t.UTC().Truncate(time.Minute), figures{}, figures{}, figures{}}
}

func (s *server) watchStatus(ctx context.Context) {
	p := &sampler{s: s}
	tick := time.NewTicker(sampleEvery)
	defer tick.Stop()
	m, games := newMinute(time.Now()), map[string]*minute{}
	for {
		if time.Now().After(p.slowNext) {
			p.slow(ctx)
		}
		n := p.sample(ctx)
		if ctx.Err() != nil {
			return
		}
		s.status.mu.Lock()
		s.status.now = n
		s.status.remember(n)
		s.status.mu.Unlock()
		if t := n.Time.UTC().Truncate(time.Minute); !t.Equal(m.start) {
			if len(m.n) > 0 {
				if err := s.db.addStatus(m.start, m.row(statusColumns)); err != nil {
					log.Printf("status: %v", err)
				}
			}
			for id, g := range games {
				if err := s.db.addServerStatus(id, g.start, g.row(serverColumns)); err != nil {
					log.Printf("status: %v", err)
				}
			}
			m, games = newMinute(t), map[string]*minute{}
		}
		for _, x := range n.Servers {
			if games[x.ID] == nil {
				games[x.ID] = newMinute(n.Time)
			}
			games[x.ID].add(x.Values)
		}
		m.add(n.Values)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *store) addStatus(at time.Time, row []any) error {
	_, err := s.db.Exec(`REPLACE INTO status_history (time,`+strings.Join(statusColumns, ",")+`) VALUES (?`+strings.Repeat(",?", len(row))+`)`, append([]any{at}, row...)...)
	return err
}

func (s *store) addServerStatus(id string, at time.Time, row []any) error {
	_, err := s.db.Exec(`REPLACE INTO server_history (server,time,`+strings.Join(serverColumns, ",")+`) VALUES (?,?`+strings.Repeat(",?", len(row))+`)`, append([]any{id, at}, row...)...)
	return err
}

type statusHistory struct {
	Step   int                   `json:"step"`
	Time   []int64               `json:"t"`
	Values map[string][]*float64 `json:"values"`
}

func (s *store) statusHistory(server string, hours int) (*statusHistory, error) {
	step := map[int]int{1: 60, 24: 300, 168: 1800, 2160: 21600}[hours]
	if step == 0 {
		hours, step = 24, 300
	}
	columns, from, args := statusColumns, `status_history WHERE`, []any{step, step}
	if server != "" {
		columns, from, args = serverColumns, `server_history WHERE server=? AND`, append(args, server)
	}
	q := `SELECT UNIX_TIMESTAMP(time) DIV ? * ?`
	for _, c := range columns {
		switch {
		case strings.HasSuffix(c, "_max"):
			q += ",MAX(" + c + ")"
		case strings.HasSuffix(c, "_min"):
			q += ",MIN(" + c + ")"
		default:
			q += ",AVG(" + c + ")"
		}
	}
	rows, err := s.db.Query(q+` FROM `+from+` time>=? GROUP BY 1 ORDER BY 1`, append(args, time.Now().UTC().Add(-time.Duration(hours)*time.Hour))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	h := &statusHistory{Step: step, Time: []int64{}, Values: map[string][]*float64{}}
	for _, c := range columns {
		h.Values[c] = []*float64{}
	}
	for rows.Next() {
		var t int64
		row, to := make([]*float64, len(columns)), []any{&t}
		for i := range row {
			to = append(to, &row[i])
		}
		if err := rows.Scan(to...); err != nil {
			return nil, err
		}
		h.Time = append(h.Time, t)
		for i, c := range columns {
			if row[i] != nil {
				*row[i] = math.Round(*row[i]*1000) / 1000
			}
			h.Values[c] = append(h.Values[c], row[i])
		}
	}
	return h, rows.Err()
}

func (s *server) getStatus(w http.ResponseWriter, _ *http.Request, _ *Admin) {
	s.status.mu.Lock()
	s.status.watched = time.Now()
	n := s.status.now
	s.status.mu.Unlock()
	reply(w, n)
}

func (s *server) getStatusHistory(w http.ResponseWriter, r *http.Request, _ *Admin) {
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	h, err := s.db.statusHistory(r.URL.Query().Get("server"), hours)
	if err != nil {
		oops(w, err)
		return
	}
	reply(w, h)
}
