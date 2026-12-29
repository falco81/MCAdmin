package main

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// cleanText removes characters that a line of text must not have.
func cleanText(s string) string {
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < 32 || c == 127 || c >= 0x200E && c <= 0x200F || c >= 0x202A && c <= 0x202E || c >= 0x2066 && c <= 0x2069 || c == 0xFFFD {
			return -1
		}
		return c
	}, s))
}

var secretCommand = regexp.MustCompile(`(?i)^(\s*password)\s.*$`)

func urlEscape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

func modTime(p string) time.Time {
	if fi, err := os.Lstat(p); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

func isFile(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }

func makeDirs(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	if err := makeDirs(filepath.Dir(dir)); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	return os.Chmod(dir, 0755)
}

var withoutAccents = strings.NewReplacer("á", "a", "ä", "a", "č", "c", "ć", "c", "ď", "d", "é", "e", "ě", "e", "ę", "e", "ą", "a", "í", "i", "ĺ", "l", "ľ", "l", "ł", "l", "ň", "n", "ń", "n",
	"ó", "o", "ô", "o", "ö", "o", "ř", "r", "ŕ", "r", "š", "s", "ś", "s", "ß", "ss", "ť", "t", "ú", "u", "ů", "u", "ü", "u", "ý", "y", "ž", "z", "ź", "z", "ż", "z")

func plainLetters(s string) string { return withoutAccents.Replace(s) }

func tokens(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" .,;:!?()\"'-_/*[]<>", r) })
}

// rude reports whether a text contains one of the words. A star at the end stands for any ending.
func rude(text, words string) bool {
	text, words = plainLetters(strings.ToLower(text)), plainLetters(strings.ToLower(words))
	parts := tokens(text)
	for _, w := range strings.FieldsFunc(words, func(r rune) bool { return r == ',' || r == '\n' }) {
		start, open := strings.CutSuffix(strings.TrimSpace(w), "*")
		if start == "" {
			continue
		}
		if strings.Contains(start, " ") && strings.Contains(text, start) ||
			slices.ContainsFunc(parts, func(t string) bool { return t == start || open && strings.HasPrefix(t, start) }) {
			return true
		}
	}
	return false
}
