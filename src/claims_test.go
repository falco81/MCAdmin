package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

const ftbOne = "11111111-2222-3333-4444-555555555555"

func TestClaims(t *testing.T) {
	play := t.TempDir()
	world := filepath.Join(play, "world")
	put := func(name, text string) {
		p := filepath.Join(world, name)
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(play, "x"), nil, 0644)
	put("../usercache.json", `[{"name":"Ann","uuid":"aaaaaaaa-0000-0000-0000-000000000001"},{"name":"Bob","uuid":"aaaaaaaa-0000-0000-0000-000000000002"}]`)
	put("region/r.0.0.mca", "")
	put("ftbteams/party/"+ftbOne+".snbt", "{\n\tid: \""+ftbOne+"\"\n\ttype: \"party\"\n\tranks: {\n\t\taaaaaaaa-0000-0000-0000-000000000001: \"owner\"\n\t\taaaaaaaa-0000-0000-0000-000000000002: \"member\"\n\t\taaaaaaaa-0000-0000-0000-000000000009: \"ally\"\n\t}\n\tproperties: {\n\t\t\"ftbteams:display_name\": \"Ann's Party\"\n\t\t\"ftbteams:color\": \"#FFA500\"\n\t}\n}\n")
	put("ftbchunks/"+ftbOne+".snbt", "{\n\t# a note\n\tmax_claim_chunks: 50000\n\tmax_force_load_chunks: 2500\n\tchunks: {\n\t\t\"minecraft:overworld\": [\n\t\t\t{ x: 1, z: -2, time: 1700000000000L, force_loaded: 1700000000001L }\n\t\t\t{ x: 2, z: -2, time: 1700000000000L }\n\t\t]\n\t\t\"allthemodium:mining\": [{ x: 9, z: 9, time: 1L, force_loaded: 0L }]\n\t}\n\tmember_data: { }\n}\n")
	put("ftbchunks/broken.snbt", "{")
	// the form since Minecraft 26.1, numbers have no letter behind them and it wins over the old file
	const two = "99999999-2222-3333-4444-555555555555"
	put("ftbteams/player/"+two+".json5", `{ "id": "`+two+`", "player_name": "Dan", }`)
	put("ftbchunks/"+two+".snbt", `{chunks: {"minecraft:overworld": [{x: 50, z: 50}]}}`)
	put("ftbchunks/"+two+".json5", `{ // note
		"max_claim_chunks": 500, "extra_claim_chunks": 20, "chunks": { "minecraft:overworld": [ { "x": -40, "z": 41, "time": 1766000000000, "force_loaded": 1766999999999 }, ] } }`)
	b := readClaims(play, world)
	if d := b.teams[0]; len(b.teams) != 2 || d.Name != "Dan" || d.Claimed != 1 || d.Loaded != 1 || d.Most != 520 {
		t.Fatalf("%+v", b.teams)
	}
	b.teams = b.teams[1:]
	delete(b.marks, claimPlace{"minecraft:overworld", -40, 41})
	if len(b.teams) != 1 || len(b.marks) != 3 {
		t.Fatalf("%d teams, %d chunks", len(b.teams), len(b.marks))
	}
	x := b.teams[0]
	if x.Name != "Ann's Party" || x.Colour != "#FFA500" || len(x.Members) != 2 || x.Claimed != 3 || x.Loaded != 1 || x.Most != 50000 || x.MostOn != 2500 || x.Dims["allthemodium:mining"] != 1 {
		t.Errorf("%+v", x)
	}
	if m := b.marks[claimPlace{"minecraft:overworld", 1, -2}]; m == nil || !m.loaded {
		t.Error("the loaded chunk is missing")
	}
	// the other mod keeps places under the state that is common for them
	got := map[[3]int]string{}
	eachChunk(compound{"username": "Cid", "dimensions": compound{"minecraft:the_nether": compound{"claims": []any{
		compound{"state": compound{"forceloaded": int8(1)}, "positions": []any{compound{"x": int32(3), "z": int32(4)}}},
		compound{"state": compound{"forceloaded": int8(0)}, "positions": []any{compound{"x": int32(5), "z": int32(6)}}}}}}}, "", false, 0, func(dim string, x, z int, on bool) {
		n := 0
		if on {
			n = 1
		}
		got[[3]int{x, z, n}] = dim
	})
	if len(got) != 2 || got[[3]int{3, 4, 1}] != "minecraft:the_nether" || got[[3]int{5, 6, 0}] == "" {
		t.Error(got)
	}
	if x, z := placeOf(-2<<32 | 7); x != 7 || z != -2 {
		t.Error(x, z)
	}
}

func TestForced(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "data"), 0755)
	at := func(x, z int32) uint64 { return uint64(uint32(x)) | uint64(uint32(z))<<32 }
	name := func(kind byte, n string) []byte { return append([]byte{kind, 0, byte(len(n))}, n...) }
	join := func(l ...[]byte) []byte { return bytes.Join(l, nil) }
	be := binary.BigEndian
	forced := join(name(12, "Forced"), []byte{0, 0, 0, 2}, be.AppendUint64(nil, at(3, -2)), be.AppendUint64(nil, at(-7, 9)))
	ticket := func(kind string, x, z int32) []byte {
		return join(name(8, "type"), []byte{0, byte(len(kind))}, []byte(kind), name(11, "chunk_pos"), []byte{0, 0, 0, 2}, be.AppendUint32(nil, uint32(x)), be.AppendUint32(nil, uint32(z)), []byte{0})
	}
	tickets := join(name(9, "tickets"), []byte{10, 0, 0, 0, 3}, ticket("minecraft:forced", 3, -2), ticket("minecraft:forced", -7, 9), ticket("minecraft:portal", 1, 1))
	for _, c := range [][]byte{forced, tickets} {
		var f bytes.Buffer
		z := gzip.NewWriter(&f)
		z.Write(join(name(10, ""), name(10, "data"), c, []byte{0, 0}))
		z.Close()
		if err := os.WriteFile(filepath.Join(dir, "data", "chunks.dat"), f.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		b := &claimBook{marks: map[claimPlace]*claimMark{{"d:d", 3, -2}: {0, false, false}}, teams: []*claimTeam{{Key: "ftb:1", Kind: "ftb"}}}
		b.forced("d:d", dir)
		if len(b.marks) != 2 || !b.marks[claimPlace{"d:d", 3, -2}].loaded || b.marks[claimPlace{"d:d", -7, 9}] == nil {
			t.Errorf("%+v", b.marks)
		}
	}
}

func TestTeamWords(t *testing.T) {
	x := teamWords(&claimTeam{Key: "ftb:1111111122223333", Name: "Ann's Party", Members: []string{"Ann", "Bob"}})
	if len(x) != 4 || x[0] != "AnnsParty#11111111" || x[1] != "Ann_s_Party#11111111" || x[2] != "Ann" {
		t.Error(x)
	}
	for s, n := range map[string]int{"Claimed chunks: 1": 1, "Unclaimed chunks: 0": 0, "ftbchunks.commands.claimed": -1, "Un-forceloaded chunks: 3 (of 8 total claimed)": 3} {
		if claimCount(s) != n {
			t.Errorf("%s: %d", s, claimCount(s))
		}
	}
}
