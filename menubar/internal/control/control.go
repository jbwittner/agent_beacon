// Package control envoie à son serveur les actions de l'icône (Pause,
// Reprendre). Comme agent-beacon decide, elle lit le fichier d'accès du
// serveur (acces.json, dans son cache : adresse et jeton local, droits 0600)
// et envoie le jeton dans l'en-tête Authorization. Le fichier est relu à
// chaque action : un serveur relancé change de jeton.
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
)

// Access : contenu du fichier d'accès.
type Access struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// Read lit path avec les mêmes refus que le serveur : lien symbolique,
// fichier d'un autre utilisateur ou lisible par d'autres, adresse hors de
// 127.0.0.1, jeton mal formé.
func Read(path string) (Access, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Access{}, err
	}
	if !info.Mode().IsRegular() {
		return Access{}, fmt.Errorf("%s : pas un fichier ordinaire", path)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return Access{}, fmt.Errorf("%s : n'appartient pas à l'utilisateur", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Access{}, fmt.Errorf("%s : droits %v trop ouverts (0600 attendu)", path, info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Access{}, err
	}
	var a Access
	if err := json.Unmarshal(data, &a); err != nil {
		return Access{}, fmt.Errorf("%s : %v", path, err)
	}
	u, err := url.Parse(a.URL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return Access{}, fmt.Errorf("%s : adresse %q refusée", path, a.URL)
	}
	if len(a.Token) != 64 || strings.Trim(a.Token, "0123456789abcdef") != "" {
		return Access{}, fmt.Errorf("%s : jeton invalide", path)
	}
	return a, nil
}

// PausePath : route de la pause sur le serveur.
const PausePath = "/api/pause"

// SetPaused met le serveur en pause (aucune décision acceptée, la
// surveillance continue) ou la lève.
func SetPaused(ctx context.Context, accessPath string, paused bool) error {
	a, err := Read(accessPath)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("serveur arrêté (pas de fichier d'accès)")
	}
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"paused": paused, "from": "icône"})
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(a.URL, "/")+PausePath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("serveur injoignable : %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	json.Unmarshal(data, &res)
	if resp.StatusCode != http.StatusOK || !res.OK {
		if res.Error == "" {
			res.Error = resp.Status
		}
		return errors.New(res.Error)
	}
	return nil
}
