package main

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Kinds of creatures. The game tells only the name of a creature and a named one hides what it is. It can answer
// whether somebody is of a kind, so a few questions about halves of the list are enough.

var (
	kindForm = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)
)

type kindShelf struct {
	mu     sync.Mutex
	known  map[string]string // by UUID, empty when it was not found
	wrong  map[string]bool   // names in languages of mods that are no kinds
	asking bool
}

// withKinds adds kinds of creatures whose name says nothing. New ones are found out beside it.
func (g *Game) withKinds(b []byte) any {
	var in map[string]any
	if !g.lib.mu.TryLock() { // the library is just being made
		return json.RawMessage(b)
	}
	l := g.lib.lib
	g.lib.mu.Unlock()
	if l == nil || json.Unmarshal(b, &in) != nil {
		return json.RawMessage(b)
	}
	npcs, _ := in["npcs"].([]any)
	names := l.names()
	g.kinds.mu.Lock()
	defer g.kinds.mu.Unlock()
	if g.kinds.known == nil || len(g.kinds.known) > 5000 {
		g.kinds.known = map[string]string{}
	}
	if g.kinds.wrong == nil {
		g.kinds.wrong = map[string]bool{}
	}
	var unknown []string
	for _, v := range npcs {
		n, _ := v.(map[string]any)
		id, name := asText(n["id"]), asText(n["name"])
		if n == nil || id == "" || asText(n["kind"]) != "" || names[name] {
			continue
		}
		if k, ok := g.kinds.known[id]; ok {
			n["kind"] = k
		} else {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 && !g.kinds.asking {
		g.kinds.asking = true
		go g.findKinds(unknown, l)
	}
	return in
}

func (l *library) names() map[string]bool {
	out := make(map[string]bool, len(l.Entities)+len(l.Folk))
	for _, n := range l.Entities {
		out[n] = true
	}
	for n := range l.Folk {
		out[n] = true
	}
	return out
}

func (g *Game) findKinds(ids []string, l *library) {
	defer func() {
		g.kinds.mu.Lock()
		g.kinds.asking = false
		g.kinds.mu.Unlock()
	}()
	kinds := []string{}
	for k := range l.Entities {
		if kindForm.MatchString(k) {
			kinds = append(kinds, k)
		}
	}
	slices.SortFunc(kinds, func(a, b string) int { // those of the game first
		if x, y := strings.HasPrefix(a, "minecraft:"), strings.HasPrefix(b, "minecraft:"); x != y {
			return int(b2f(y) - b2f(x))
		}
		return strings.Compare(a, b)
	})
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stop()
	for _, id := range ids {
		k, err := searchKind(kinds, g.kinds.isWrong, g.kinds.setWrong, func(l []string) (string, error) {
			time.Sleep(300 * time.Millisecond) // the console has more important things to do
			b, err := g.ask(ctx, "noneof", id, strings.Join(l, ","))
			var s string
			if err == nil {
				err = json.Unmarshal(b, &s)
			}
			return s, err
		})
		if err != nil {
			time.Sleep(5 * time.Second)
			return
		}
		g.kinds.mu.Lock()
		g.kinds.known[id] = k
		g.kinds.mu.Unlock()
	}
}

func (s *kindShelf) isWrong(k string) bool { s.mu.Lock(); defer s.mu.Unlock(); return s.wrong[k] }
func (s *kindShelf) setWrong(k string)     { s.mu.Lock(); defer s.mu.Unlock(); s.wrong[k] = true }

// searchKind finds the one kind of the list for which none says "no". The console takes about 1400 letters at once.
func searchKind(kinds []string, isWrong func(string) bool, setWrong func(string), none func([]string) (string, error)) (string, error) {
	gone := false
	var in func(l []string) (string, error)
	in = func(l []string) (string, error) {
		if len(l) == 0 || gone {
			return "", nil
		}
		s, err := none(l)
		if err != nil {
			return "", err
		}
		switch {
		case s == "gone":
			gone = true
			return "", nil
		case s == "yes":
			return "", nil
		case len(l) == 1:
			if s == "no" {
				return l[0], nil
			}
			setWrong(l[0])
			return "", nil
		}
		k, err := in(l[:len(l)/2])
		if k != "" || err != nil {
			return k, err
		}
		return in(l[len(l)/2:])
	}
	for at := 0; at < len(kinds) && !gone; {
		part, size := []string{}, 0
		for ; at < len(kinds) && len(part) < 40 && size < 1100; at++ {
			if !isWrong(kinds[at]) {
				part = append(part, kinds[at])
				size += len(kinds[at]) + 7
			}
		}
		if k, err := in(part); k != "" || err != nil {
			return k, err
		}
	}
	return "", nil
}
