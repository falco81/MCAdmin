package main

import (
	"slices"
	"strings"
	"unicode"
)

// Names that look like the team of the server: "Admin", "(M0derator) Bob" and the like.

const teamNames = "team_names"

// commonTeamWords is what the administrator starts with. Many of the odd forms would be found by
// themselves, the list shows what is meant.
const commonTeamWords = "[admin], (admin), {admin}, <admin>, «admin», \"admin\", 'admin', „admin“, |admin|, *admin*, -admin-, _admin_, =admin=, ~admin~, " +
	"[mod], (mod), {mod}, <mod>, «mod», \"mod\", 'mod', |mod|, -mod-, _mod_, [vip], (vip), {vip}, <vip>, «vip», \"vip\", 'vip', |vip|, -vip-, _vip_, " +
	"admin*, adm, 4dmin*, @dmin*, adm1n*, 4dm1n*, @dm1n*, admln*, admlin*, addmin*, adnin*, aadmin*, administrator*, superadmin*, headadmin*, mainadmin*, serveradmin*, theadmin*, realadmin*, coadmin*, " +
	"mod, mods, m0d, moderator*, m0derator*, moderat*, supermod, headmod, vip, v1p, vlp, " +
	"owner, 0wner, coowner, server, s3rver, serverteam, staff, st4ff, support, supp0rt, operator, 0perator, sysop, sysadmin*, webmaster, gamemaster, gm, host, hoster, root, r00t, console, rcon, system, " +
	"spravce, spravca, majitel, vlastnik, vedeni, sef, boss"

// lookAlike are signs that people write in place of letters, also the Cyrillic ones that look the same.
var lookAlike = map[rune]rune{'0': 'o', '1': 'i', '!': 'i', '|': 'i', '3': 'e', '4': 'a', '@': 'a', '5': 's', '$': 's', '7': 't',
	'а': 'a', 'е': 'e', 'о': 'o', 'р': 'p', 'с': 'c', 'х': 'x', 'у': 'y', 'і': 'i', 'м': 'm', 'т': 't', 'к': 'k', 'в': 'b', 'н': 'h'}

const wrapping = " []{}()<>«»‹›\"'„“”‚‘’`´|-_=~+.:;/\\#^°·"

func foldLetter(c rune, swap bool) rune {
	if swap {
		if x, ok := lookAlike[unicode.ToLower(c)]; ok {
			return x
		}
	}
	for _, x := range plainLetters(string(unicode.ToLower(c))) {
		return x
	}
	return c
}

func foldName(s string) string {
	return strings.Map(func(c rune) rune { return foldLetter(c, true) }, strings.Join(strings.Fields(s), " "))
}

// teamWord tells whether a word of a name is one of the forbidden ones.
func teamWord(word string, words []string) bool {
	for _, w := range words {
		start, any := strings.CutSuffix(w, "*")
		if start != "" && (word == start || any && strings.HasPrefix(word, start)) {
			return true
		}
	}
	return false
}

// decentName takes forbidden words out of a name. The rest may be empty.
func decentName(name, words string, tags []string) (string, bool) {
	var list []string
	for _, w := range strings.Split(words, ",") {
		// Signs around a word are of no importance, a name is searched without them.
		w = strings.TrimRight(strings.TrimLeft(w, wrapping+"*"), wrapping)
		if w = strings.ReplaceAll(w, "**", "*"); w != "" {
			// digits in a name count as letters, so they must in the word as well
			list = append(list, strings.Map(func(c rune) rune {
				if c == '*' {
					return c
				}
				return foldLetter(c, true)
			}, w))
		}
	}
	for _, tag := range tags { // the word in a tag is forbidden without its brackets, too
		word := strings.TrimFunc(tag, func(c rune) bool { return !unicode.IsLetter(c) })
		if len([]rune(word)) > 1 {
			list = append(list, foldName(word))
		}
	}
	// A d m i n
	letters := strings.FieldsFunc(name, func(c rune) bool { x := foldLetter(c, true); return !unicode.IsLetter(x) })
	if len(letters) > 2 && !slices.ContainsFunc(letters, func(l string) bool { return len([]rune(l)) > 1 }) && teamWord(foldName(strings.Join(letters, "")), list) {
		return "", true
	}
	// A name is looked at twice: with signs that stand for letters and with the same signs as separators.
	runes, found := []rune(name), false
	for _, swap := range []bool{true, false} {
		var out []rune
		for i := 0; i < len(runes); {
			j, word := i, []rune{}
			for ; j < len(runes); j++ {
				c := foldLetter(runes[j], swap)
				if !unicode.IsLetter(c) && !(!swap && unicode.IsDigit(c)) {
					break
				}
				word = append(word, c)
			}
			if j == i {
				out = append(out, runes[i])
				i++
				continue
			}
			if teamWord(string(word), list) {
				found = true
			} else {
				out = append(out, runes[i:j]...)
			}
			i = j
		}
		runes = out
	}
	if !found {
		return name, false
	}
	rest := strings.NewReplacer("[]", "", "()", "", "{}", "", "<>", "", "«»", "").Replace(string(runes))
	rest = strings.TrimFunc(strings.Join(strings.Fields(rest), " "), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) })
	if !strings.ContainsFunc(rest, unicode.IsLetter) {
		rest = ""
	}
	return rest, true
}
