package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Blocks, chests and signs of the running world.

const maxCells = 16384

type cellChange struct {
	x, y, z int
	state   string
}

// loaded runs a command that needs loaded chunks. Chunks where nobody is are kept loaded only for this moment.
func (b *bridge) loaded(dim string, x0, z0, x1, z1 int, work func() error) error {
	err := work()
	no, _ := err.(*refusal)
	if no == nil || !strings.Contains(strings.ToLower(no.detail), "not loaded") {
		return err
	}
	area := fmt.Sprintf("%d %d %d %d", x0, z0, x1, z1)
	if _, err := b.do("execute in " + dim + " run forceload add " + area); err != nil {
		if n, _ := err.(*refusal); n == nil || !strings.Contains(n.detail, "marked") {
			return err
		}
	}
	defer b.work.run("execute in " + dim + " run forceload remove " + area)
	for i := 0; i < 50; i++ {
		time.Sleep(100 * time.Millisecond)
		err = work()
		if no, _ = err.(*refusal); no == nil || !strings.Contains(strings.ToLower(no.detail), "not loaded") {
			return err
		}
	}
	return err
}

// boxes joins blocks of the same kind that lie in a row along x, and equal rows along z, into boxes.
func boxes(list []cellChange) [][7]any {
	slices.SortFunc(list, func(a, b cellChange) int {
		return cmp.Or(cmp.Compare(a.y, b.y), cmp.Compare(a.z, b.z), cmp.Compare(a.x, b.x))
	})
	type row struct {
		y, z, x0, x1, z1 int
		state            string
	}
	rows := []row{}
	for _, c := range list {
		if n := len(rows) - 1; n >= 0 && rows[n].y == c.y && rows[n].z == c.z && rows[n].x1 == c.x-1 && rows[n].state == c.state {
			rows[n].x1++
			continue
		}
		rows = append(rows, row{c.y, c.z, c.x, c.x, c.z, c.state})
	}
	out := []row{}
	for _, r := range rows {
		i := slices.IndexFunc(out, func(o row) bool {
			return o.y == r.y && o.x0 == r.x0 && o.x1 == r.x1 && o.z1 == r.z-1 && o.state == r.state && (o.x1-o.x0+1)*(r.z-o.z+1) <= 32768
		})
		if i >= 0 && len(out)-i < 400 {
			out[i].z1 = r.z
			continue
		}
		out = append(out, r)
	}
	list2 := make([][7]any, len(out))
	for i, r := range out {
		list2[i] = [7]any{r.x0, r.y, r.z, r.x1, r.y, r.z1, r.state}
	}
	return list2
}

func (b *bridge) edit(a *arguments) (any, error) {
	dim := a.dim()
	var in struct {
		States []string `json:"s"`
		Cells  [][4]int `json:"c"`
	}
	if json.Unmarshal([]byte(a.text()), &in) != nil || len(in.Cells) == 0 || len(in.Cells) > maxCells {
		return nil, errValue
	}
	for _, s := range in.States {
		if !stateForm.MatchString(s) {
			return nil, errValue
		}
	}
	groups := map[[2]int][]cellChange{} // chunks are loaded in small areas
	for _, c := range in.Cells {
		if c[3] < 0 || c[3] >= len(in.States) || c[1] < -2048 || c[1] > 2047 {
			return nil, errValue
		}
		k := [2]int{floorDiv(c[0], 64), floorDiv(c[2], 64)}
		groups[k] = append(groups[k], cellChange{c[0], c[1], c[2], in.States[c[3]]})
	}
	for k, list := range groups {
		x0, z0 := k[0]*64, k[1]*64
		for _, r := range boxes(list) {
			c := fmt.Sprintf("execute in %s run fill %d %d %d %d %d %d %s", append([]any{dim}, r[:]...)...)
			if r[0] == r[3] && r[2] == r[5] {
				c = fmt.Sprintf("execute in %s run setblock %d %d %d %s", dim, r[0], r[1], r[2], r[6])
			}
			err := b.loaded(dim, x0, z0, x0+63, z0+63, func() error {
				s, err := b.work.run(c)
				if err != nil || !failedAnswer.MatchString(s) || strings.HasPrefix(s, "Could not set the block") || strings.HasPrefix(s, "No blocks were filled") {
					return err // the same block is there already
				}
				return says(s)
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return len(in.Cells), nil
}

// clone copies a box with everything in it, also with contents of chests.
func (b *bridge) clone(a *arguments) (any, error) {
	dim := a.dim()
	n := [9]int{}
	for i := range n {
		n[i] = a.int()
	}
	if (n[3]-n[0]+1)*(n[4]-n[1]+1)*(n[5]-n[2]+1) > 32768 {
		return nil, &refusal{"too_big", ""}
	}
	w, l := n[3]-n[0], n[5]-n[2]
	c := fmt.Sprintf("execute in %s run clone %d %d %d %d %d %d %d %d %d replace force", dim, n[0], n[1], n[2], n[3], n[4], n[5], n[6], n[7], n[8])
	work := func() error {
		s, err := b.work.run(c)
		if err != nil || strings.HasPrefix(s, "No blocks were cloned") || !failedAnswer.MatchString(s) {
			return err
		}
		return says(s)
	}
	return nil, b.loaded(dim, n[0], n[2], n[3], n[5], func() error { return b.loaded(dim, n[6], n[8], n[6]+w, n[8]+l, work) })
}

/* ---- things in chests ---- */

// stuff is one slot. More holds everything special about the thing in the form for commands.
type stuff struct {
	Slot int    `json:"slot"`
	ID   string `json:"id"`
	N    int    `json:"n"`
	Name string `json:"name,omitempty"`
	More string `json:"more,omitempty"`
}

func stuffOf(v any) (stuff, bool) {
	m, ok := v.(compound)
	if !ok || asText(m["id"]) == "" {
		return stuff{}, false
	}
	x := stuff{Slot: int(asInt(m["Slot"])), ID: asText(m["id"]), N: int(asInt(m["Count"]))}
	if n, ok := m["count"]; ok {
		x.N = int(asInt(n))
	}
	x.N = max(1, x.N)
	if c, ok := m["components"].(compound); ok && len(c) > 0 {
		parts := []string{}
		for k, v := range c {
			parts = append(parts, k+"="+writeSNBT(v))
		}
		slices.Sort(parts)
		x.More = "[" + strings.Join(parts, ",") + "]"
		x.Name = plainComponent(c["minecraft:custom_name"])
	} else if t, ok := m["tag"].(compound); ok && len(t) > 0 {
		x.More = writeSNBT(t)
		x.Name = plainComponent(dig(t, "display", "Name"))
	}
	return x, true
}

func stuffList(v any) []stuff {
	out := []stuff{}
	l, _ := v.([]any)
	for _, e := range l {
		if x, ok := stuffOf(e); ok {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b stuff) int { return a.Slot - b.Slot })
	return out
}

func containerSize(id string, items []stuff) int {
	n := 27
	switch strings.TrimPrefix(id, "minecraft:") {
	case "hopper", "brewing_stand":
		n = 5
	case "dispenser", "dropper", "crafter":
		n = 9
	case "furnace", "blast_furnace", "smoker":
		n = 3
	case "campfire", "soul_campfire":
		n = 4
	case "chiseled_bookshelf":
		n = 6
	}
	for _, x := range items {
		if x.Slot >= n {
			n = (x.Slot/9 + 1) * 9
		}
	}
	return n
}

func (a *arguments) place() (dim string, x, y, z int) { return a.dim(), a.int(), a.int(), a.int() }

func (b *bridge) block(dim string, x, y, z int) (compound, error) {
	var out compound
	err := b.loaded(dim, x, z, x, z, func() error {
		s, err := b.work.run(fmt.Sprintf("execute in %s run data get block %d %d %d", dim, x, y, z))
		if err != nil {
			return err
		}
		at := entityData.FindStringIndex(s)
		if at == nil {
			return says(s)
		}
		v, _, err := parseSNBT(s[at[1]:])
		out, _ = v.(compound)
		return err
	})
	return out, err
}

func (b *bridge) chest(a *arguments) (any, error) {
	dim, x, y, z := a.place()
	c, err := b.block(dim, x, y, z)
	if err != nil {
		return nil, err
	}
	if t := asText(c["LootTable"]); t != "" && c["Items"] == nil {
		return map[string]any{"id": asText(c["id"]), "loot": t, "size": 27, "items": []stuff{}}, nil // nobody has opened it yet
	}
	_, has := c["Items"]
	items := stuffList(c["Items"])
	return map[string]any{"id": asText(c["id"]), "name": plainComponent(c["CustomName"]), "size": containerSize(asText(c["id"]), items), "items": items, "vanilla": has || strings.HasPrefix(asText(c["id"]), "minecraft:")}, nil
}

func (b *bridge) put(target, slot, id string, n int, more string) (any, error) {
	if id == "" || n < 1 {
		id, n, more = "minecraft:air", 1, ""
	}
	if !thingForm.MatchString(id) || more != "" && !strings.HasPrefix(more, "[") && !strings.HasPrefix(more, "{") {
		return nil, errValue
	}
	c := fmt.Sprintf("item replace %s %s with %s%s %d", target, slot, id, more, min(n, 99))
	if !b.since("1.17") {
		c = fmt.Sprintf("replaceitem %s %s %s%s %d", target, slot, id, more, min(n, 64))
	}
	_, err := b.do(c)
	if no, _ := err.(*refusal); no != nil && strings.Contains(no.detail, "already") {
		err = nil
	}
	return nil, err
}

func (b *bridge) chestSet(a *arguments) (any, error) {
	dim, x, y, z := a.place()
	slot, id, n, more := a.int(), a.text(), a.int(), oneLine(a.text())
	if slot < 0 || slot > 1000 {
		return nil, errValue
	}
	return nil, b.loaded(dim, x, z, x, z, func() error {
		if id == "" || n < 1 {
			id, n, more = "minecraft:air", 1, ""
		}
		if !thingForm.MatchString(id) || more != "" && !strings.HasPrefix(more, "[") && !strings.HasPrefix(more, "{") {
			return errValue
		}
		c := fmt.Sprintf("execute in %s run item replace block %d %d %d container.%d with %s%s %d", dim, x, y, z, slot, id, more, min(n, 99))
		if !b.since("1.17") {
			c = fmt.Sprintf("execute in %s run replaceitem block %d %d %d container.%d %s%s %d", dim, x, y, z, slot, id, more, min(n, 64))
		}
		_, err := b.do(c)
		return err
	})
}

// playerSlot translates a slot of the saved inventory to the name that commands use.
func playerSlot(n int) string {
	switch {
	case n >= 0 && n < 9:
		return "hotbar." + strconv.Itoa(n)
	case n >= 9 && n < 36:
		return "inventory." + strconv.Itoa(n-9)
	case n >= 100 && n < 104:
		return []string{"armor.feet", "armor.legs", "armor.chest", "armor.head"}[n-100]
	case n == 150:
		return "weapon.offhand"
	case n >= 200 && n < 227:
		return "enderchest." + strconv.Itoa(n-200)
	}
	return ""
}

// inventoryOf joins what the versions of the game keep in different places.
func inventoryOf(inventory, equipment, ender any) map[string]any {
	items := stuffList(inventory)
	for i := range items {
		if items[i].Slot == -106 {
			items[i].Slot = 150
		}
	}
	if m, ok := equipment.(compound); ok { // since 1.21.5
		for k, slot := range map[string]int{"feet": 100, "legs": 101, "chest": 102, "head": 103, "offhand": 150} {
			if x, ok := stuffOf(m[k]); ok {
				x.Slot = slot
				items = append(items, x)
			}
		}
	}
	return map[string]any{"items": items, "ender": stuffList(ender)}
}

func (b *bridge) inventory(name string) (any, error) {
	inv, err := b.data(b.work, "entity "+name+" Inventory")
	if err != nil {
		return nil, err
	}
	var eq any
	if b.since("1.21.5") {
		eq, _ = b.data(b.work, "entity "+name+" equipment")
	}
	ender, _ := b.data(b.work, "entity "+name+" EnderItems")
	return inventoryOf(inv, eq, ender), nil
}

/* ---- signs ---- */

func signTexts(c compound) string {
	lines := []string{}
	if l, ok := dig(c, "front_text", "messages").([]any); ok {
		for _, v := range l {
			lines = append(lines, plainComponent(v))
		}
	} else {
		for i := 1; i < 5; i++ {
			lines = append(lines, plainComponent(c["Text"+strconv.Itoa(i)]))
		}
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func (b *bridge) sign(a *arguments) (any, error) {
	dim, x, y, z := a.place()
	c, err := b.block(dim, x, y, z)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(asText(c["id"]), "sign") {
		return nil, &refusal{"no_sign", ""}
	}
	return signTexts(c), nil
}

func (b *bridge) signText(a *arguments) (any, error) {
	dim, x, y, z := a.place()
	lines := strings.SplitN(a.text(), "\n", 5)
	for len(lines) < 4 {
		lines = append(lines, "")
	}
	word := func(s string) string {
		s = shorten(oneLine(s), 90)
		if b.since("1.21.5") {
			return snbtQuote(s)
		}
		j, _ := json.Marshal(map[string]string{"text": s})
		return snbtQuote(string(j))
	}
	data := fmt.Sprintf("{Text1:%s,Text2:%s,Text3:%s,Text4:%s}", word(lines[0]), word(lines[1]), word(lines[2]), word(lines[3]))
	if b.since("1.20") {
		data = fmt.Sprintf("{front_text:{messages:[%s,%s,%s,%s]}}", word(lines[0]), word(lines[1]), word(lines[2]), word(lines[3]))
	}
	return nil, b.loaded(dim, x, z, x, z, func() error {
		_, err := b.do(fmt.Sprintf("execute in %s run data merge block %d %d %d %s", dim, x, y, z, data))
		return err
	})
}
