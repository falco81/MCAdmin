package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The connection between a running game server and the web service: a unix socket with one JSON
// value on a line. The game goes on while the web service is updated or restarted.

// desk is the side of the game server.
type desk struct {
	mu      sync.Mutex
	hello   map[string]any
	lines   []consoleLine
	next    int64
	state   string // the last one, as the game has sent it
	now     string // progress of the start
	trouble string
	started bool
	guests  map[*guest]bool
}

type consoleLine struct {
	N    int64  `json:"n"`
	Time int64  `json:"time"` // milliseconds
	Text string `json:"text"`
}

type guest struct {
	out  chan []byte
	once sync.Once
}

func (g *guest) end() { g.once.Do(func() { close(g.out) }) }

func (r *runner) listen(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	os.Chmod(path, 0600)
	r.guests, r.next = map[*guest]bool{}, time.Now().UnixMilli()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go r.serve(c)
		}
	}()
	return nil
}

func pack(v any) []byte { b, _ := json.Marshal(v); return append(b, '\n') }

func (r *runner) serve(c net.Conn) {
	defer c.Close()
	g := &guest{out: make(chan []byte, keepLines+2000)}
	r.mu.Lock()
	hello := map[string]any{"ready": r.started, "progress": r.now, "trouble": r.trouble}
	for k, v := range r.hello {
		hello[k] = v
	}
	g.out <- pack(hello)
	for _, l := range r.lines {
		g.out <- pack(map[string]any{"t": "line", "old": true, "line": l})
	}
	if r.state != "" {
		g.out <- pack(map[string]any{"t": "state", "state": json.RawMessage(r.state)})
	}
	g.out <- pack(map[string]any{"t": "live"})
	r.guests[g] = true
	r.mu.Unlock()
	go func() {
		defer c.Close()
		for b := range g.out {
			c.SetWriteDeadline(time.Now().Add(20 * time.Second))
			if _, err := c.Write(b); err != nil {
				return
			}
		}
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var in struct{ Kind, Text string }
		if json.Unmarshal(sc.Bytes(), &in) == nil {
			r.take(in.Kind, in.Text)
		}
	}
	r.mu.Lock()
	delete(r.guests, g)
	r.mu.Unlock()
	g.end()
}

// send passes a value to everybody. Somebody who does not listen is let go and connects again.
func (r *runner) send(v any) {
	b := pack(v)
	for g := range r.guests {
		select {
		case g.out <- b:
		default:
			delete(r.guests, g)
			g.end()
		}
	}
}

func (r *runner) isReady() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.started }

func (r *runner) line(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	l := consoleLine{r.next, time.Now().UnixMilli(), text}
	if r.lines = append(r.lines, l); len(r.lines) > keepLines {
		r.lines = append([]consoleLine(nil), r.lines[len(r.lines)-keepLines:]...)
	}
	r.send(map[string]any{"t": "line", "line": l})
}

func (r *runner) progress(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now != text {
		r.now = text
		r.send(map[string]any{"t": "progress", "text": text})
	}
}

func (r *runner) ready() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started, r.now = true, ""
	r.send(map[string]any{"t": "ready"})
}

// fromGame passes on what the program inside the game says, see host/Host.cs.
func (r *runner) fromGame(l string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kind, rest, _ := strings.Cut(l, "\t")
	switch kind {
	case "state":
		if json.Valid([]byte(rest)) {
			r.state = rest
			r.send(map[string]any{"t": "state", "state": json.RawMessage(rest)})
		}
	case "ok", "no":
		id, data, _ := strings.Cut(rest, "\t")
		n, _ := strconv.ParseInt(id, 10, 64)
		if kind == "ok" && json.Valid([]byte(data)) {
			r.send(map[string]any{"t": "answer", "id": n, "data": json.RawMessage(data)})
			return
		}
		code, detail, _ := strings.Cut(data, "\t")
		r.send(map[string]any{"t": "answer", "id": n, "error": code, "detail": unfold(detail)})
	case "trouble":
		if t := unfold(rest); t != r.trouble {
			r.trouble = t
			r.send(map[string]any{"t": "trouble", "text": t})
		}
	}
}

var folds = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", "", "\t", `\t`)

func unfold(s string) string {
	return strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t").Replace(s)
}

func dialServer(cfg *Config, id string) (net.Conn, error) {
	return net.DialTimeout("unix", cfg.socket(id), 2*time.Second)
}
