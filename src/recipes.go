package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Recipes of an instance. They are read from the data of the game, of its mods and of data packs. Every mod
// writes recipes of its machines in its own way, so everything that is not known is read by the usual names:
// results and outputs are what is made, all other things are what is needed. Changes made by scripts while
// the game starts (KubeJS, CraftTweaker) are not in any data and cannot be known here.

const recipesBuild = "1"

// stack is one place of a recipe. More things mean that any of them will do.
type stack struct {
	Any    []string `json:"a"` // things, #tags and ~fluids
	N      int      `json:"n,omitempty"`
	Chance float64  `json:"c,omitempty"`
}

type recipe struct {
	ID   string  `json:"id"`
	Kind string  `json:"k"`
	Wide int     `json:"w,omitempty"` // columns of a shaped recipe
	In   []stack `json:"i"`
	Out  []stack `json:"o"`
	Time int     `json:"t,omitempty"` // ticks
	XP   float64 `json:"x,omitempty"`
}

type recipeBook struct {
	List []recipe            `json:"list"`
	Tags map[string][]string `json:"tags"` // only things, tags in tags are resolved

	made, used map[string][]int32
	tagsOf     map[string][]string
}

type recipeState struct {
	mu      sync.Mutex
	key     string
	book    *recipeBook
	checked time.Time
}

var (
	outWord   = regexp.MustCompile(`(?i)result|output|product|^drops?$|^secondary`)
	notInput  = regexp.MustCompile(`(?i)^(type|group|category|id|name|sound|pattern|key|show_notification|.*conditions|.*biomes?|.*dimensions?|.*entity.*|.*research.*|.*advancement.*|.*stage.*|components|nbt|.*color|.*particle.*|.*texture.*|.*model.*|transitional_?item)$`)
	recipeAt  = regexp.MustCompile(`^data/([a-z0-9_.-]+)/recipes?/(.+)\.json$`)
	itemTagAt = regexp.MustCompile(`^data/([a-z0-9_.-]+)/tags/items?/(.+)\.json$`)
	modLine   = regexp.MustCompile(`^\s*modId\s*=\s*["']([a-z0-9_.-]+)["']`)
)

/* ---- reading one recipe ---- */

func withSpace(id string) string {
	a, b := spaced(id)
	return a + ":" + b
}

type recipeReader struct{ known map[string]bool } // things of the library, empty when they are not known

func (r *recipeReader) thing(s string) bool {
	return thingForm.MatchString(withSpace(s)) && (len(r.known) == 0 && strings.Contains(s, ":") || r.known[withSpace(s)])
}

func wholeNumber(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if f, ok := m[k].(float64); ok && f >= 1 {
			return int(f)
		}
	}
	return 0
}

// stack reads one place: a thing, a tag, a fluid, or a list of things that will do.
func (r *recipeReader) stack(v any) (s stack, ok bool) {
	switch x := v.(type) {
	case string:
		if t, is := strings.CutPrefix(x, "#"); is {
			return stack{Any: []string{"#" + withSpace(t)}}, thingForm.MatchString(withSpace(t))
		}
		return stack{Any: []string{withSpace(x)}}, r.thing(x)
	case []any:
		for _, y := range x {
			if o, is := r.stack(y); is {
				s.Any = append(s.Any, o.Any...)
				s.N = max(s.N, o.N)
			}
		}
	case map[string]any:
		if w, is := x["type"].(string); is && strings.HasSuffix(w, "empty") {
			return s, false
		}
		s.N = wholeNumber(x, "count", "amount", "quantity")
		for _, k := range []string{"chance", "probability"} {
			if f, is := x[k].(float64); is && f > 0 && f < 1 {
				s.Chance = f
			}
		}
		add := func(prefix string, v any) {
			if t, is := v.(string); is {
				if u, tagged := strings.CutPrefix(t, "#"); tagged {
					t = u
				}
				if t = withSpace(t); thingForm.MatchString(t) {
					s.Any = append(s.Any, prefix+t)
				}
			}
		}
		_, fluid := x["fluid"].(string)
		switch {
		case fluid:
			add("~", x["fluid"])
		case x["fluid_tag"] != nil:
			add("~", x["fluid_tag"])
		case x["fluidTag"] != nil:
			add("~", x["fluidTag"])
		case x["chemical"] != nil:
			add("~", x["chemical"])
		case x["gas"] != nil:
			add("~", x["gas"])
		case x["tag"] != nil:
			if w, _ := x["type"].(string); strings.Contains(w, "fluid") {
				add("~", x["tag"])
			} else {
				add("#", x["tag"])
			}
		default:
			for _, k := range []string{"item", "id", "items", "ingredient", "ingredients", "children", "base", "base_ingredient", "stack", "fluids", "value", "values"} {
				if x[k] == nil {
					continue
				}
				if o, is := r.stack(x[k]); is {
					s.Any = append(s.Any, o.Any...)
					if s.N <= 1 {
						s.N = max(s.N, o.N)
					}
					break
				}
			}
		}
	}
	seen := map[string]bool{}
	s.Any = slices.DeleteFunc(s.Any, func(k string) bool { was := seen[k]; seen[k] = true; return was })
	return s, len(s.Any) > 0
}

// some reads all places under one name of a recipe.
func (r *recipeReader) some(name string, v any, deep int) (out []stack) {
	if l, ok := v.([]any); ok && !strings.HasSuffix(strings.ToLower(name), "ingredient") {
		for _, x := range l {
			out = append(out, r.some("", x, deep)...)
		}
		return out
	}
	if s, ok := r.stack(v); ok {
		return []stack{s}
	}
	if m, ok := v.(map[string]any); ok && deep < 4 {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if !notInput.MatchString(k) && !outWord.MatchString(k) {
				out = append(out, r.some(k, m[k], deep+1)...)
			}
		}
	}
	return out
}

func (r *recipeReader) recipe(id string, m map[string]any) (*recipe, bool) {
	kind, _ := m["type"].(string)
	if inner, ok := m["recipe"].(map[string]any); ok && m["result"] == nil { // a recipe in a wrapper
		return r.recipe(id, inner)
	}
	x := &recipe{ID: id, Kind: withSpace(kind)}
	rows, _ := m["pattern"].([]any)
	keys, _ := m["key"].(map[string]any)
	if len(rows) > 0 && keys != nil {
		for _, l := range rows {
			s, _ := l.(string)
			x.Wide = max(x.Wide, len([]rune(s)))
		}
		if x.Wide > 13 || len(rows) > 13 {
			return nil, false
		}
		for _, l := range rows {
			s, _ := l.(string)
			line := []rune(s)
			for i := range x.Wide {
				p := stack{Any: []string{}}
				if i < len(line) && line[i] != ' ' {
					p, _ = r.stack(keys[string(line[i])])
				}
				if p.Any == nil {
					p.Any = []string{}
				}
				x.In = append(x.In, p)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		switch {
		case outWord.MatchString(k):
			l := r.some(k, m[k], 0)
			if n := wholeNumber(m, "count"); len(l) == 1 && l[0].N == 0 && n > 1 { // the old form of the stonecutter
				l[0].N = n
			}
			x.Out = append(x.Out, l...)
		case !notInput.MatchString(k) && !(x.Wide > 0 && k == "ingredients"):
			x.In = append(x.In, r.some(k, m[k], 0)...)
		}
	}
	if strings.HasPrefix(x.Kind, "minecraft:smithing") { // in the order of the table
		x.In = nil
		for _, k := range []string{"template", "base", "addition"} {
			x.In = append(x.In, r.some(k, m[k], 0)...)
		}
	}
	x.Time = wholeNumber(m, "cookingtime", "cookingTime", "processing_time", "processingTime", "time", "duration", "ticks", "process_time")
	x.XP, _ = m["experience"].(float64)
	some := slices.ContainsFunc(x.In, func(s stack) bool { return len(s.Any) > 0 })
	return x, some && len(x.Out) > 0 && len(x.In) < 200 && len(x.Out) < 60
}

// allowed evaluates conditions of a recipe. Those that are not known are taken as fulfilled.
func allowed(v any, mods, things map[string]bool) bool {
	switch x := v.(type) {
	case []any:
		for _, y := range x {
			if !allowed(y, mods, things) {
				return false
			}
		}
	case map[string]any:
		kind, _ := x["type"].(string)
		if kind == "" {
			kind, _ = x["condition"].(string)
		}
		_, kind = spaced(kind)
		word := func(k string) string { s, _ := x[k].(string); return s }
		switch kind {
		case "false", "never":
			return false
		case "mod_loaded":
			return mods[word("modid")]
		case "all_mods_loaded", "any_mods_loaded", "any_mod_loaded":
			l, _ := x["values"].([]any)
			n := 0
			for _, y := range l {
				if s, _ := y.(string); mods[s] {
					n++
				}
			}
			return n == len(l) || n > 0 && strings.HasPrefix(kind, "any")
		case "item_exists":
			return len(things) == 0 || things[withSpace(word("item"))]
		case "not":
			return !allowed(x["value"], mods, things) || !decided(x["value"])
		case "and":
			return allowed(x["values"], mods, things)
		case "or":
			l, _ := x["values"].([]any)
			return len(l) == 0 || slices.ContainsFunc(l, func(y any) bool { return allowed(y, mods, things) })
		}
	}
	return true
}

// decided tells whether the result of a condition is known for sure.
func decided(v any) bool {
	m, _ := v.(map[string]any)
	kind, _ := m["type"].(string)
	_, kind = spaced(kind)
	return slices.Contains([]string{"false", "never", "true", "mod_loaded", "item_exists", "not"}, kind)
}

func modsOfJar(j jarSource) (out []string) {
	for _, f := range []string{"META-INF/neoforge.mods.toml", "META-INF/mods.toml"} {
		own := false
		for _, l := range strings.Split(string(j.read(f)), "\n") {
			if s := strings.TrimSpace(l); strings.HasPrefix(s, "[") {
				own = strings.HasPrefix(s, "[[mods]]")
			}
			if m := modLine.FindStringSubmatch(l); m != nil && own {
				out = append(out, m[1])
			}
		}
	}
	var f struct{ ID string }
	if b := j.read("fabric.mod.json"); b != nil && json.Unmarshal(b, &f) == nil && f.ID != "" {
		out = append(out, f.ID)
	}
	return out
}

/* ---- the whole book ---- */

func makeBook(ctx context.Context, jars []jarSource, things map[string]bool, loader string) (*recipeBook, error) {
	mods := map[string]bool{"minecraft": true, loader: true}
	for _, j := range jars {
		for _, m := range modsOfJar(j) {
			mods[m] = true
		}
	}
	read := &recipeReader{known: things}
	all, raw := map[string]*recipe{}, map[string][]string{}
	for _, j := range jars {
		for _, name := range j.names() {
			if !strings.HasPrefix(name, "data/") {
				continue
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if p := recipeAt.FindStringSubmatch(name); p != nil {
				id := p[1] + ":" + p[2]
				var m map[string]any
				if json.Unmarshal(j.read(name), &m) != nil {
					continue
				}
				if l, ok := m["recipes"].([]any); ok && strings.HasSuffix(asText(m["type"]), ":conditional") { // Forge before 1.20.2
					m = nil
					for _, v := range l {
						if y, ok := v.(map[string]any); ok && allowed(y["conditions"], mods, things) {
							m, _ = y["recipe"].(map[string]any)
							break
						}
					}
				}
				delete(all, id) // a later source replaces it, also by nothing
				if m == nil || !allowed(m["neoforge:conditions"], mods, things) || !allowed(m["conditions"], mods, things) || !allowed(m["fabric:load_conditions"], mods, things) {
					continue
				}
				if x, ok := read.recipe(id, m); ok {
					all[id] = x
				}
			} else if p := itemTagAt.FindStringSubmatch(name); p != nil {
				var t struct {
					Replace bool
					Values  []any
				}
				if json.Unmarshal(j.read(name), &t) != nil {
					continue
				}
				id := p[1] + ":" + p[2]
				if t.Replace {
					raw[id] = nil
				}
				for _, v := range t.Values {
					if m, ok := v.(map[string]any); ok {
						v = m["id"]
					}
					if s, _ := v.(string); s != "" {
						if u, ok := strings.CutPrefix(s, "#"); ok {
							s = "#" + withSpace(u)
						} else {
							s = withSpace(s)
						}
						raw[id] = append(raw[id], s)
					}
				}
			}
		}
	}
	b := &recipeBook{Tags: map[string][]string{}}
	for _, id := range slices.Sorted(maps.Keys(all)) {
		b.List = append(b.List, *all[id])
	}
	for id := range raw {
		seen, out := map[string]bool{}, []string{}
		var walk func(string)
		walk = func(t string) {
			if seen["#"+t] {
				return
			}
			seen["#"+t] = true
			for _, v := range raw[t] {
				if u, ok := strings.CutPrefix(v, "#"); ok {
					walk(u)
				} else if !seen[v] && (len(things) == 0 || things[v]) {
					seen[v] = true
					out = append(out, v)
				}
			}
		}
		walk(id)
		b.Tags[id] = out
	}
	b.index()
	return b, nil
}

func (b *recipeBook) index() {
	b.made, b.used, b.tagsOf = map[string][]int32{}, map[string][]int32{}, map[string][]string{}
	for t, l := range b.Tags {
		for _, id := range l {
			b.tagsOf[id] = append(b.tagsOf[id], t)
		}
	}
	add := func(to map[string][]int32, l []stack, i int32) {
		for _, s := range l {
			for _, k := range s.Any {
				if n := len(to[k]); n == 0 || to[k][n-1] != i {
					to[k] = append(to[k], i)
				}
			}
		}
	}
	for i := range b.List {
		add(b.made, b.List[i].Out, int32(i))
		add(b.used, b.List[i].In, int32(i))
	}
}

// find returns recipes that make a thing or use it.
func (b *recipeBook) find(id string, use bool) []int32 {
	from := b.made
	if use {
		from = b.used
	}
	seen := map[int32]bool{}
	out := []int32{}
	add := func(l []int32) {
		for _, i := range l {
			if !seen[i] {
				seen[i] = true
				out = append(out, i)
			}
		}
	}
	add(from[id])
	for _, t := range b.tagsOf[id] {
		add(from["#"+t])
	}
	slices.Sort(out)
	return out
}

// told replaces tags by their things. The one that was asked for goes first.
func (b *recipeBook) told(l []stack, asked string) []map[string]any {
	out := []map[string]any{}
	for _, s := range l {
		things, tag := []string{}, ""
		for _, k := range s.Any {
			if t, ok := strings.CutPrefix(k, "#"); ok {
				tag = t
				things = append(things, b.Tags[t]...)
			} else {
				things = append(things, k)
			}
		}
		if i := slices.Index(things, asked); i > 0 {
			things[0], things[i] = things[i], things[0]
		}
		x := map[string]any{"a": things[:min(len(things), 60)], "n": max(1, s.N)}
		if tag != "" {
			x["tag"] = tag
		}
		if s.Chance > 0 {
			x["c"] = s.Chance
		}
		out = append(out, x)
	}
	return out
}

/* ---- the book of an instance ---- */

// dataPacks are data that administrators can change without changing mods.
func (g *Game) dataPacks() []string {
	out := []string{}
	if d := filepath.Join(g.srv.cfg.playDir(g.id), "kubejs"); isDir(filepath.Join(d, "data")) {
		out = append(out, d)
	}
	if w, err := g.worldDir(); err == nil {
		l, _ := os.ReadDir(filepath.Join(w, "datapacks"))
		for _, e := range l {
			if p := filepath.Join(w, "datapacks", e.Name()); strings.HasSuffix(p, ".zip") || isDir(filepath.Join(p, "data")) {
				out = append(out, p)
			}
		}
	}
	return out
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

func (g *Game) getBook(ctx context.Context) (*recipeBook, error) {
	lib, err := g.getLib(ctx)
	if err != nil {
		return nil, err
	}
	st := &g.book
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.book != nil && time.Since(st.checked) < 15*time.Second {
		return st.book, nil
	}
	h, packs := sha256.New(), g.dataPacks()
	fmt.Fprintln(h, recipesBuild, lib.Hash)
	for _, p := range packs {
		filepath.WalkDir(p, func(f string, d os.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if fi, err := d.Info(); err == nil {
					fmt.Fprintln(h, f, fi.Size(), fi.ModTime().Unix())
				}
			}
			return nil
		})
	}
	key := hex.EncodeToString(h.Sum(nil)[:10])
	st.checked = time.Now()
	if st.book != nil && st.key == key {
		return st.book, nil
	}
	dir := g.libraryDir(lib.Hash)
	file := filepath.Join(dir, "recipes-"+key+".json.gz")
	if f, err := os.Open(file); err == nil {
		defer f.Close()
		if z, err := gzip.NewReader(f); err == nil {
			b := &recipeBook{}
			if json.NewDecoder(z).Decode(b) == nil {
				b.index()
				st.book, st.key = b, key
				return b, nil
			}
		}
	}
	ctx = context.WithoutCancel(ctx) // it is finished for the next one even when this one leaves
	began := time.Now()
	jars, closeAll, err := g.openSources(ctx, "data/")
	if err != nil {
		return nil, err
	}
	defer closeAll()
	for _, p := range packs {
		if !strings.HasSuffix(p, ".zip") {
			jars = append(jars, jarSource{name: filepath.Base(p), dir: p})
		} else if z, err := zip.OpenReader(p); err == nil {
			defer z.Close()
			jars = append(jars, jarSource{name: filepath.Base(p), z: &z.Reader})
		}
	}
	things := map[string]bool{}
	if lib.Vanilla {
		for _, i := range lib.Items {
			things[i.ID] = true
		}
	}
	b, err := makeBook(ctx, jars, things, g.info().Loader)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	json.NewEncoder(z).Encode(b)
	z.Close()
	old, _ := filepath.Glob(filepath.Join(dir, "recipes-*.json.gz"))
	for _, p := range old {
		os.Remove(p)
	}
	if err := writeFile(file, &out); err != nil {
		log.Printf("%s: recipes: %v", g.id, err) // they are only read again next time
	}
	log.Printf("%s: %d recipes and %d tags from %d archives in %s", g.id, len(b.List), len(b.Tags), len(jars), time.Since(began).Round(time.Millisecond))
	st.book, st.key = b, key
	return b, nil
}

// kindOrder puts recipes of the game itself first.
func kindOrder(k string) int {
	if i := slices.Index([]string{"minecraft:crafting_shaped", "minecraft:crafting_shapeless", "minecraft:smelting", "minecraft:blasting", "minecraft:smoking", "minecraft:campfire_cooking", "minecraft:stonecutting", "minecraft:smithing_transform"}, k); i >= 0 {
		return i
	}
	return 100
}

// oneKind joins the kinds that are made on the same table.
func oneKind(k string) string {
	if strings.HasPrefix(k, "minecraft:crafting") {
		return "minecraft:crafting"
	}
	if strings.HasPrefix(k, "minecraft:smithing") {
		return "minecraft:smithing"
	}
	return k
}

func (s *server) getRecipes(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	b, err := g.getBook(r.Context())
	if err != nil {
		gameFail(w, err)
		return
	}
	q := r.URL.Query()
	id, kind := q.Get("id"), q.Get("kind")
	from, _ := strconv.Atoi(q.Get("from"))
	type group struct {
		Kind string `json:"kind"`
		N    int    `json:"n"`
		at   int
	}
	groups, list := []*group{}, b.find(id, q.Get("use") == "1")
	for _, i := range list {
		k := oneKind(b.List[i].Kind)
		at := slices.IndexFunc(groups, func(x *group) bool { return x.Kind == k })
		if at < 0 {
			at = len(groups)
			groups = append(groups, &group{k, 0, kindOrder(b.List[i].Kind)})
		}
		groups[at].N++
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return cmp.Or(a.at-b.at, strings.Compare(a.Kind, b.Kind)) })
	if kind == "" && len(groups) > 0 {
		kind = groups[0].Kind
	}
	list = slices.DeleteFunc(list, func(i int32) bool { return oneKind(b.List[i].Kind) != kind })
	from = min(max(0, from), len(list))
	out := []map[string]any{}
	for _, i := range list[from:min(len(list), from+24)] {
		x := &b.List[i]
		out = append(out, map[string]any{"id": x.ID, "kind": x.Kind, "w": x.Wide, "in": b.told(x.In, id), "out": b.told(x.Out, id), "time": x.Time, "xp": x.XP})
	}
	tags := append([]string{}, b.tagsOf[id]...)
	slices.Sort(tags)
	reply(w, map[string]any{"kinds": groups, "kind": kind, "from": from, "list": out, "tags": tags, "all": len(b.List)})
}

// getTagged returns things in all tags whose name has the given text.
func (s *server) getTagged(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	b, err := g.getBook(r.Context())
	if err != nil {
		gameFail(w, err)
		return
	}
	find, seen := strings.ToLower(r.URL.Query().Get("find")), map[string]bool{}
	for t, l := range b.Tags {
		if find != "" && strings.Contains(t, find) {
			for _, id := range l {
				seen[id] = true
			}
		}
	}
	reply(w, append([]string{}, slices.Sorted(maps.Keys(seen))...))
}

/* ---- the bag of an administrator who walks in the world ---- */

func bagOption(a *Admin, g *Game) string { return "bag:" + strconv.FormatInt(a.ID, 10) + ":" + g.id }

func (s *server) getBag(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	v, err := s.db.option(bagOption(a, g))
	if err != nil {
		oops(w, err)
		return
	}
	if v == "" {
		v = "null"
	}
	reply(w, json.RawMessage(v))
}

func (s *server) postBag(w http.ResponseWriter, r *http.Request, a *Admin, g *Game) {
	var in struct{ Bag map[string]any }
	if !readLarge(w, r, &in, 1<<20) {
		return
	}
	b, _ := json.Marshal(in.Bag)
	if in.Bag == nil {
		fail(w, http.StatusBadRequest, "bad_value")
		return
	}
	if err := s.db.setOption(bagOption(a, g), string(b)); err != nil {
		oops(w, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// openSources opens the program of the game, the loader, all mods and mods inside of mods that have the given part.
func (g *Game) openSources(ctx context.Context, part string) ([]jarSource, func(), error) {
	jars, open := []jarSource{}, []io.Closer{}
	closeAll := func() {
		for _, c := range open {
			c.Close()
		}
	}
	if z, err := zip.OpenReader(g.srv.clientJar(g.info().MC)); err == nil {
		open = append(open, z)
		jars = append(jars, jarSource{name: "minecraft", z: &z.Reader})
	}
	play := g.srv.cfg.playDir(g.id)
	files := []string{}
	// Tags that are common for all mods, and models of buckets.
	for _, p := range []string{"libraries/net/neoforged/neoforge/*/neoforge-*-universal.jar", "libraries/net/minecraftforge/forge/*/forge-*-universal.jar"} {
		l, _ := filepath.Glob(filepath.Join(play, p))
		files = append(files, l...)
	}
	mods, _ := filepath.Glob(filepath.Join(play, "mods", "*.jar"))
	for _, p := range append(files, mods...) {
		if ctx.Err() != nil {
			closeAll()
			return nil, nil, ctx.Err()
		}
		z, err := zip.OpenReader(p)
		if err != nil {
			continue
		}
		open = append(open, z)
		jars = append(jars, jarSource{name: filepath.Base(p), z: &z.Reader})
		for _, f := range z.File { // mods carry other mods inside
			if (strings.HasPrefix(f.Name, "META-INF/jarjar/") || strings.HasPrefix(f.Name, "META-INF/jars/")) && strings.HasSuffix(f.Name, ".jar") && f.UncompressedSize64 < 64<<20 {
				in, err := f.Open()
				if err != nil {
					continue
				}
				b, err := io.ReadAll(in)
				in.Close()
				if err != nil {
					continue
				}
				if y, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); err == nil && slices.ContainsFunc(y.File, func(f *zip.File) bool { return strings.HasPrefix(f.Name, part) }) {
					jars = append(jars, jarSource{name: f.Name, z: y})
				}
			}
		}
	}
	return jars, closeAll, nil
}
