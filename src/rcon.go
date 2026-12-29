package main

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// longCommand: the game reads a packet of at most 1460 bytes, longer commands go to its console.
const longCommand = 1400

// rcon is one connection to the remote console of the game. It is used only inside this machine.
type rcon struct {
	addr, password string
	turn           *sync.Mutex // shared by all connections to one game
	mu             sync.Mutex
	c              net.Conn
	id             int32
	long           func(string) (string, error)
}

func (r *rcon) write(kind int32, text string) error {
	b := make([]byte, 0, len(text)+14)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(text)+10))
	b = binary.LittleEndian.AppendUint32(b, uint32(r.id))
	b = binary.LittleEndian.AppendUint32(b, uint32(kind))
	b = append(append(b, text...), 0, 0)
	_, err := r.c.Write(b)
	return err
}

func (r *rcon) read() (int32, string, error) {
	var h [4]byte
	if _, err := io.ReadFull(r.c, h[:]); err != nil {
		return 0, "", err
	}
	n := binary.LittleEndian.Uint32(h[:])
	if n < 10 || n > 1<<20 {
		return 0, "", errors.New("unexpected answer of RCON")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r.c, b); err != nil {
		return 0, "", err
	}
	return int32(binary.LittleEndian.Uint32(b)), string(b[8 : n-2]), nil
}

func (r *rcon) close() {
	if r.c != nil {
		r.c.Close()
		r.c = nil
	}
}

func (r *rcon) open() error {
	c, err := net.DialTimeout("tcp", r.addr, 3*time.Second)
	if err != nil {
		return err
	}
	r.c, r.id = c, 1
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if err = r.write(3, r.password); err == nil {
		var id int32
		if id, _, err = r.read(); err == nil && id != 1 {
			err = errors.New("the game refused the password of RCON")
		}
	}
	if err != nil {
		r.close()
	}
	return err
}

// answerPart is the length of one packet of an answer, a shorter one is the last.
const answerPart = 4096

// run sends a command and returns everything that the game answers. Long answers come in more packets
// without a mark at the end, so an unknown kind of request follows and its answer ends the reading.
// That one may be sent only after the game has begun to answer: it expects one packet in one reading
// and closes the connection when two arrive together.
func (r *rcon) run(command string) (string, error) {
	if len(command) > longCommand && r.long != nil {
		return r.long(command)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// The game collects answers for all connections in one place. Two commands at once would get
	// mixed answers, for example identifiers of creatures among names of players.
	if r.turn != nil {
		r.turn.Lock()
		defer r.turn.Unlock()
	}
	if r.c == nil {
		if err := r.open(); err != nil {
			return "", err
		}
	}
	r.c.SetDeadline(time.Now().Add(45 * time.Second))
	r.id += 2
	mine := r.id
	err := r.write(2, command)
	asked := false
	var out strings.Builder
	for err == nil {
		var id int32
		var text string
		if id, text, err = r.read(); err != nil {
			break
		}
		if id == mine+1 {
			return out.String(), nil
		}
		if id == mine {
			out.WriteString(text)
			if !asked {
				if len(text) < answerPart {
					return out.String(), nil
				}
				asked = true
				r.id++
				err = r.write(100, "")
			}
		}
	}
	r.close()
	return "", err
}
