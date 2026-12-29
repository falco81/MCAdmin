package main

import (
	"encoding/binary"
	"net"
	"strings"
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
