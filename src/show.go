package main

import (
	"context"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Ways to show a longer text. The chat forgets its lines quickly, so a text may also be in a window that
// stays until the player closes it, or beside the game on the right for some time. Neither of them needs
// anything on the computer of the player. The program inside the game does the work, this file only
// breaks texts into lines and pages.

const (
	windowWidth, windowLines = 455, 200 // the window has 460 points and ten lines, the rest would be cut
	sideWidth, sideLines     = 34, 14
)

var showForms = []string{"", "window", "side"} // empty for the chat

var chatTag = regexp.MustCompile(`\[c/([0-9a-fA-F]{6}):((?:\\\]|[^\]])*)\]|\[[iagn](?:/[^:\]]*)?:[^\]]*\]`)

// cell is one letter of a text or a picture in it.
type cell struct {
	r       rune
	picture string
	colour  string
}

func (c cell) width() int {
	if c.picture != "" {
		return 3
	}
	return 1
}

// points is the width in the letters of the game, measured on its window and rounded up.
func (c cell) points() int {
	switch {
	case c.r == ' ':
		return 7
	case strings.ContainsRune("iIlíì.,:;'!|1()[]", c.r):
		return 6
	case strings.ContainsRune("mwMW@%", c.r):
		return 13
	case c.r >= 0x1100:
		return 20
	case unicode.IsUpper(c.r):
		return 10
	}
	return 9
}

func (c cell) space() bool { return c.picture == "" && unicode.IsSpace(c.r) }

func cells(line string) []cell {
	var out []cell
	letters := func(s, colour string) {
		for _, r := range s {
			out = append(out, cell{r: r, colour: colour})
		}
	}
	at := 0
	for _, m := range chatTag.FindAllStringSubmatchIndex(line, -1) {
		letters(line[at:m[0]], "")
		if at = m[1]; m[2] >= 0 {
			letters(strings.ReplaceAll(line[m[4]:m[5]], `\]`, "]"), strings.ToUpper(line[m[2]:m[3]]))
		} else {
			out = append(out, cell{picture: line[m[0]:m[1]]})
		}
	}
	letters(line[at:], "")
	return out
}

// paint writes the cells again, with pictures and colours or as a plain text.
func paint(line []cell, colour string, plain bool) string {
	var b strings.Builder
	for i := 0; i < len(line); {
		if c := line[i]; c.picture != "" || plain {
			if c.picture == "" {
				b.WriteRune(c.r)
			} else if !plain {
				b.WriteString(c.picture)
			}
			i++
			continue
		}
		var run strings.Builder
		own := line[i].colour
		for ; i < len(line) && line[i].picture == "" && line[i].colour == own; i++ {
			run.WriteRune(line[i].r)
		}
		if own == "" {
			own = colour
		}
		if text := run.String(); own == "" || own == "FFFFFF" || strings.TrimSpace(text) == "" {
			b.WriteString(text)
		} else {
			b.WriteString("[c/" + own + ":" + strings.ReplaceAll(text, "]", `\]`) + "]")
		}
	}
	return strings.TrimSpace(b.String())
}

// pages breaks a text into pages of short lines. A plain text loses its decorations.
func pages(text, colour string, width, lines int, plain bool) []string {
	colour = strings.ToUpper(strings.TrimPrefix(colour, "#"))
	size := cell.width
	if plain {
		size = cell.points
	}
	var all []string
	for _, l := range strings.Split(text, "\n") {
		row := cells(strings.TrimRight(l, " \r"))
		if plain && len(row) > 0 {
			kept := row[:0:0]
			some := false
			for _, c := range row {
				if c.picture == "" {
					kept = append(kept, c)
					some = some || unicode.IsLetter(c.r) || unicode.IsDigit(c.r)
				}
			}
			if row = kept; !some {
				continue
			}
		}
		for {
			n, last, wide := 0, 0, 0
			for ; n < len(row) && wide+size(row[n]) <= width; n++ {
				if row[n].space() {
					last = n
				}
				wide += size(row[n])
			}
			if n == len(row) {
				all = append(all, paint(row, colour, plain))
				break
			}
			if !row[n].space() && last > 0 {
				n = last
			}
			all = append(all, paint(row[:n], colour, plain))
			for n < len(row) && row[n].space() {
				n++
			}
			if row = row[n:]; len(row) == 0 {
				break
			}
		}
	}
	for len(all) > 0 && all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	if len(all) <= lines {
		return []string{strings.Join(all, "\n")}
	}
	if !plain {
		var out []string
		for ; len(all) > 0; all = all[min(lines-1, len(all)):] {
			out = append(out, strings.Join(all[:min(lines-1, len(all))], "\n"))
		}
		for i := range out {
			out[i] += "\n(" + strconv.Itoa(i+1) + "/" + strconv.Itoa(len(out)) + ")"
		}
		return out
	}
	// The number of the page is behind the last line, so that no line is lost.
	const mark = 70
	wide := func(l string) (n int) {
		for _, r := range l {
			n += cell{r: r}.points()
		}
		return
	}
	var out [][]string
	for len(all) > 0 {
		n := min(lines, len(all))
		if n == lines && wide(all[n-1]) > width-mark {
			n--
		}
		out, all = append(out, all[:n:n]), all[n:]
	}
	list := make([]string, len(out))
	for i, page := range out {
		number := "(" + strconv.Itoa(i+1) + "/" + strconv.Itoa(len(out)) + ")"
		if last := len(page) - 1; wide(page[last]) > width-mark {
			page = append(page, number)
		} else {
			page[last] += "  " + number
		}
		list[i] = strings.Join(page, "\n")
	}
	return list
}

// readingTime is how long a page stays before the next one replaces it.
func readingTime(text string) time.Duration {
	return min(max(8, time.Duration(utf8.RuneCountInString(text)/12+3)), 60) * time.Second
}

// shown is the last longer text of a player, so that the command !message can open it again.
type shown struct {
	stop              context.CancelFunc
	how, colour, text string
	seconds           int
}

// show gives a player a longer text. When it is not possible, the text goes to the chat.
func (g *Game) show(p Player, how, colour, text string, seconds int) error {
	list := pages(text, colour, windowWidth, windowLines, true)
	if how == "side" {
		list = pages(text, colour, sideWidth, sideLines, false)
	}
	if strings.TrimSpace(list[0]) == "" {
		return nil
	}
	one := func(ctx context.Context, page string) (time.Duration, error) {
		stay := readingTime(page)
		if how != "side" { // the program in the game turns the pages when the player closes the window
			_, err := g.ask(ctx, "window", p.ID, p.Name, page)
			return stay, err
		}
		if seconds > 0 {
			stay = time.Duration(seconds) * time.Second
		}
		_, err := g.ask(ctx, "side", p.ID, p.Name, page, int(stay/time.Second)+1)
		return stay, err
	}
	if how != "side" {
		list = []string{strings.Join(list, "\f")}
	}
	ctx, stop := context.WithCancel(g.srv.ctx)
	k := playerKey(p.Name)
	g.shownMu.Lock()
	if g.shown == nil {
		g.shown = map[string]shown{}
	}
	if old, ok := g.shown[k]; ok {
		old.stop()
	}
	g.shown[k] = shown{stop, how, colour, text, seconds}
	g.shownMu.Unlock()
	first, cancel := context.WithTimeout(ctx, 10*time.Second)
	stay, err := one(first, list[0])
	cancel()
	if err != nil || len(list) == 1 {
		stop()
		return err
	}
	go func() {
		defer stop()
		for _, page := range list[1:] {
			select {
			case <-time.After(stay):
			case <-ctx.Done():
				return
			}
			if stay, err = one(ctx, page); err != nil {
				if ctx.Err() == nil {
					log.Printf("%s: message for %s: %v", g.id, p.Name, err)
				}
				return
			}
		}
	}()
	return nil
}

// again shows the last longer text once more.
func (g *Game) again(p Player) bool {
	g.shownMu.Lock()
	x, ok := g.shown[playerKey(p.Name)]
	g.shownMu.Unlock()
	return ok && g.show(p, x.how, x.colour, x.text, x.seconds) == nil
}
