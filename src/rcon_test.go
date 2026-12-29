package main

import (
	"encoding/binary"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// strictGame answers like the game: it takes one packet from one reading and closes the connection
// when the length does not fit. The pause lets everything that was sent at once arrive together.
func strictGame(t *testing.T, answers map[string]string) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	serve := func(c net.Conn) {
		defer c.Close()
		b := make([]byte, 1460)
		for {
			time.Sleep(5 * time.Millisecond)
			n, err := c.Read(b)
			if err != nil || n < 14 || int(binary.LittleEndian.Uint32(b)) != n-4 {
				return
			}
			kind, text := binary.LittleEndian.Uint32(b[8:]), string(b[12:n-2])
			id := binary.LittleEndian.Uint32(b[4:])
			send := func(s string) {
				p := binary.LittleEndian.AppendUint32(nil, uint32(len(s)+10))
				p = binary.LittleEndian.AppendUint32(p, id)
				p = binary.LittleEndian.AppendUint32(p, 0)
				c.Write(append(append(p, s...), 0, 0))
			}
			switch kind {
			case 3:
				send("")
			case 2:
				for s := answers[text]; ; {
					k := min(4096, len(s))
					send(s[:k])
					if s = s[k:]; s == "" {
						break
					}
				}
			default:
				send("Unknown request")
			}
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return l.Addr().String()
}

func TestRconTakesTurns(t *testing.T) {
	answers := map[string]string{"list": "There are 0 of a max of 20 players online: ", "nothing": "",
		"whole": strings.Repeat("a", 4096), "long": strings.Repeat("b", 10000)}
	r := &rcon{addr: strictGame(t, answers), password: "x"}
	defer r.close()
	for range 3 {
		for q, want := range answers {
			if got, err := r.run(q); err != nil || got != want {
				t.Fatalf("%s: %d bytes, %v", q, len(got), err)
			}
		}
	}
}

// sharedGame collects answers of all connections in one place, like the game does.
func sharedGame(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var all string
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 1460)
				for {
					n, err := c.Read(b)
					if err != nil || n < 14 {
						return
					}
					s := ""
					if binary.LittleEndian.Uint32(b[8:]) == 2 {
						mu.Lock()
						all = ""
						mu.Unlock()
						time.Sleep(time.Millisecond) // the main thread of the game does the work
						mu.Lock()
						all += string(b[12 : n-2])
						mu.Unlock()
						time.Sleep(time.Millisecond)
						mu.Lock()
						s = all
						mu.Unlock()
					}
					p := binary.LittleEndian.AppendUint32(nil, uint32(len(s)+10))
					p = append(append(p, b[4:8]...), 0, 0, 0, 0)
					c.Write(append(append(p, s...), 0, 0))
				}
			}()
		}
	}()
	return l.Addr().String()
}

func TestAnswersDoNotMix(t *testing.T) {
	addr, turn := sharedGame(t), &sync.Mutex{}
	var wg sync.WaitGroup
	for _, word := range []string{"list", "creatures", "avatar"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := &rcon{addr: addr, password: "x", turn: turn}
			defer r.close()
			for range 60 {
				if got, err := r.run(word); err != nil || got != word {
					t.Errorf("%s: %q, %v", word, got, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestPlayersIn(t *testing.T) {
	for s, want := range map[string]string{
		"There are 0 of a max of 20 players online: ":                  "",
		"There are 2 of a max of 20 players online: Alex, [VIP] Steve": "Alex Steve",
		"There are 1/20 players online:\nAlex":                         "Alex",
		"There are 1 of a max of 20 players online: 12345":             "12345",
	} {
		here, most, ok := playersIn(s)
		if got := strings.Join(slices.Sorted(maps.Keys(here)), " "); got != want || most != 20 || !ok {
			t.Errorf("%q: %q %d %v", s, got, most, ok)
		}
	}
	if _, _, ok := playersIn("There are 0 of a max of 20 players online: Cow has the following entity data: {UUID: [I; -12, 746278746, 995774784, 5]}"); ok {
		t.Error("a mixed answer was taken for a list")
	}
	if notPlayer(Player{Name: "12345", IP: "1.2.3.4"}) || notPlayer(Player{Name: "Alex"}) || !notPlayer(Player{Name: "746278746"}) {
		t.Error("notPlayer")
	}
}
