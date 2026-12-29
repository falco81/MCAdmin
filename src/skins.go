package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Skins of players come from Mojang, the same way as games of other players get them. Clothes are pictures of the
// game and of mods, they are put aside while the library is being made. All stays on this server.

var armorAt = regexp.MustCompile(`^assets/([a-z0-9_.-]+)/textures/(?:models/armor/([a-z0-9_.-]+)_layer_([12])|entity/equipment/humanoid(_leggings)?/([a-z0-9_.-]+))\.png$`)

// clothesName tells under which name a picture of clothes is kept: space, material and layer.
func clothesName(name string) string {
	p := armorAt.FindStringSubmatch(name)
	if p == nil {
		return ""
	}
	if p[2] != "" {
		return p[1] + "+" + p[2] + "+" + p[3]
	}
	layer := "1"
	if p[4] != "" {
		layer = "2"
	}
	return p[1] + "+" + p[5] + "+" + layer
}

const skinAge = 24 * time.Hour

func skinAddress(texture string) string {
	b, err := base64.StdEncoding.DecodeString(texture)
	if err != nil {
		return ""
	}
	var t struct {
		Textures struct{ SKIN struct{ URL string } }
	}
	if json.Unmarshal(b, &t) != nil {
		return ""
	}
	u, err := url.Parse(t.Textures.SKIN.URL)
	if err != nil || u.Host != "textures.minecraft.net" || !strings.HasPrefix(u.Path, "/texture/") {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}

func (s *server) fetchSkin(ctx context.Context, id string) ([]byte, error) {
	var v struct {
		Properties []struct{ Name, Value string }
	}
	if err := s.fetchJSON(ctx, http.MethodGet, "https://sessionserver.mojang.com/session/minecraft/profile/"+plainUUID(id), nil, &v); err != nil {
		return nil, err
	}
	for _, p := range v.Properties {
		if a := skinAddress(p.Value); p.Name == "textures" && a != "" {
			res, err := s.request(ctx, http.MethodGet, a, nil)
			if err != nil {
				return nil, err
			}
			defer res.Body.Close()
			b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
			if err == nil && !strings.HasPrefix(string(b), "\x89PNG") {
				err = errors.New("no picture")
			}
			return b, err
		}
	}
	return nil, nil // the usual one
}

func (s *server) getSkin(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	show := func(b []byte) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.Write(b)
	}
	id, name := "", r.URL.Query().Get("name")
	if st := g.now(); st != nil {
		for _, p := range st.Players {
			if p.Name == name {
				id = strings.ToLower(p.UUID)
			}
		}
	}
	if uuidForm.MatchString(id) && id[14] == '4' { // others are made from a name, Mojang does not know them
		dir := filepath.Join(s.assetsDir(), "skins")
		file := filepath.Join(dir, plainUUID(id)+".png")
		if time.Since(modTime(file)) > skinAge {
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			b, err := s.fetchSkin(ctx, id)
			cancel()
			if err == nil {
				os.MkdirAll(dir, 0755)
				os.WriteFile(file, b, 0644) // an empty file remembers that there is none
			}
		}
		if b, err := os.ReadFile(file); err == nil && len(b) > 0 {
			show(b)
			return
		}
	}
	if l, err := g.getLib(r.Context()); err == nil {
		if b, err := os.ReadFile(filepath.Join(g.libraryDir(l.Hash), "clothes", "player.png")); err == nil {
			show(b)
			return
		}
	}
	fail(w, http.StatusNotFound, "no_picture")
}

var clothesForm = regexp.MustCompile(`^[a-z0-9_.-]+\+[a-z0-9_.-]+\+[12]$`)

func (s *server) getClothes(w http.ResponseWriter, r *http.Request, _ *Admin, g *Game) {
	name := r.PathValue("name")
	l, err := g.getLib(r.Context())
	if err != nil || !clothesForm.MatchString(name) {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	b, err := os.ReadFile(filepath.Join(g.libraryDir(l.Hash), "clothes", name+".png"))
	if err != nil {
		fail(w, http.StatusNotFound, "no_picture")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(b)
}

// keepClothes puts pictures of clothes and of the usual player aside.
func keepClothes(jars []jarSource, dir string) error {
	to := filepath.Join(dir, "clothes")
	if err := os.MkdirAll(to, 0755); err != nil {
		return err
	}
	for _, j := range jars {
		for _, name := range j.names() {
			k := clothesName(name)
			if name == "assets/minecraft/textures/entity/player/wide/steve.png" || name == "assets/minecraft/textures/entity/steve.png" {
				k = "player"
			}
			if k == "" {
				continue
			}
			if b := j.read(name); len(b) > 0 && len(b) < 1<<20 {
				if err := os.WriteFile(filepath.Join(to, k+".png"), b, 0644); err != nil {
					return fmt.Errorf("clothes: %w", err)
				}
			}
		}
	}
	return nil
}
