// Commande beacon-hook : le hook de Claude Code d'Agent Beacon, déclaré en
// hook « command » pour chaque événement dans settings.json (voir
// « agent-beacon hooks »).
//
// Il lit l'événement sur l'entrée standard, le poste au serveur
// (POST /hook/claude, adresse et jeton lus dans acces.json du dossier de
// cache), et recopie sur la sortie standard ce que le serveur répond. Il ne
// décide jamais rien lui-même : serveur arrêté, fichier d'accès absent,
// erreur ou délai, il sort avec le code 0 sans rien écrire, et Claude Code
// continue comme sans lui (dialogue normal pour une permission). Rien n'est
// jamais écrit sur la sortie d'erreur : Claude Code reste silencieux.
//
// PermissionRequest attend la réponse du serveur aussi longtemps qu'il le
// faut (le serveur rend la main à son délai, Claude tue le hook au sien) ;
// les autres événements n'attendent que quelques secondes.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/paths"
	"github.com/jbwittner/agent_beacon/server/internal/sources/claude"
)

// Délais d'attente du serveur (variables pour les tests).
var (
	eventTimeout      = 3 * time.Second
	permissionTimeout = 15 * time.Minute // garde-fou : Claude et le serveur rendent la main bien avant
)

// maxReply : taille maximale de la réponse recopiée.
const maxReply = 1 << 20

func main() {
	path := ""
	if dir, err := paths.CacheDir(); err == nil {
		path = filepath.Join(dir, access.FileName)
	}
	run(os.Stdin, os.Stdout, os.Getenv, path, http.DefaultClient)
	os.Exit(0) // toujours : une erreur du hook ne doit rien changer pour Claude
}

// run relaie un événement ; toute erreur est tue.
func run(in io.Reader, out io.Writer, env func(string) string, accessPath string, client *http.Client) {
	data, err := io.ReadAll(io.LimitReader(in, claude.MaxEvent+1))
	if err != nil || len(data) > claude.MaxEvent || accessPath == "" {
		return
	}
	a, err := access.Read(accessPath)
	if err != nil {
		return // serveur jamais lancé, ou arrêté proprement
	}
	var ev struct {
		Name string `json:"hook_event_name"`
	}
	json.Unmarshal(data, &ev)
	timeout := eventTimeout
	if ev.Name == "PermissionRequest" {
		timeout = permissionTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint("hook/claude"), bytes.NewReader(data))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if e := env("CLAUDE_CODE_ENTRYPOINT"); e != "" && len(e) <= 64 {
		req.Header.Set(claude.EntrypointHeader, e)
	}
	a.Set(req)
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	reply, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(reply) > maxReply || ev.Name != "PermissionRequest" || !isDecision(reply) {
		return // réponse vide (aucune décision), coupée ou douteuse : rien
	}
	out.Write(reply)
}

// isDecision : reply est une décision de PermissionRequest, la seule réponse
// recopiée : un acces.json resté après un plantage pourrait désigner
// un autre programme local, qui ne doit pas pouvoir piloter Claude.
func isDecision(reply []byte) bool {
	var r struct {
		Out struct {
			Event    string `json:"hookEventName"`
			Decision struct {
				Behavior string `json:"behavior"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if json.Unmarshal(reply, &r) != nil || r.Out.Event != "PermissionRequest" {
		return false
	}
	return r.Out.Decision.Behavior == "allow" || r.Out.Decision.Behavior == "deny"
}
