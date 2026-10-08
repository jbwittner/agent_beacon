// Package api expose l'API de test de beacon-host : déposer un instantané
// d'essai qui part vers le Beacon, et lire l'état de la liaison.
//
//	PUT /v1/quota    instantané d'essai d'un fournisseur (format : docs/hote.md) ; toujours envoyé avec test: true
//	GET /v1/status   état de la liaison et de l'instantané courant de chaque fournisseur
//
// Elle n'écoute que sur la boucle locale : seuls les programmes de cet
// ordinateur peuvent l'appeler.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// DefaultAddr : adresse d'écoute par défaut, locale uniquement.
const DefaultAddr = "127.0.0.1:7341"

// maxBodyBytes : un instantané tient en quelques centaines d'octets.
const maxBodyBytes = 4096

// Store garde l'instantané d'un fournisseur déposé par l'API. Il implémente feed.Source :
// l'API écrit, la liaison lit, depuis deux goroutines.
type Store struct {
	mu      sync.Mutex
	current *quota.Snapshot
	changed bool
}

// Put remplace l'instantané courant ; il partira à la prochaine relecture.
func (s *Store) Put(snap *quota.Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current, s.changed = snap, true
}

// Refresh rend vrai une fois après chaque Put.
func (s *Store) Refresh(time.Time) (bool, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.changed
	s.changed = false
	return changed, nil, nil
}

// NextAt : l'API de test ne prévoit pas de mesure.
func (s *Store) NextAt() time.Time { return time.Time{} }

// Current rend le dernier instantané déposé, ou nil.
func (s *Store) Current() *quota.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// Stores : un magasin par fournisseur (quota.Providers), chacun relu par
// son propre feed.
type Stores map[string]*Store

// NewStores prépare un magasin vide par fournisseur.
func NewStores() Stores {
	stores := Stores{}
	for _, provider := range quota.Providers {
		stores[provider] = &Store{}
	}
	return stores
}

// Server répond aux requêtes de l'API.
type Server struct {
	Stores  Stores
	Monitor *link.Monitor
	MaxAge  time.Duration
	Log     *log.Logger
	Now     func() time.Time
}

// Handler rend le routeur HTTP de l'API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/quota", s.putQuota)
	mux.HandleFunc("GET /v1/status", s.status)
	return LocalOnly(mux)
}

// QuotaResponse : réponse à PUT /v1/quota.
type QuotaResponse struct {
	Line     string   `json:"line"`     // ligne qui part vers le Beacon
	State    string   `json:"state"`    // fresh, ou stale si acquired_at est déjà trop ancien
	Warnings []string `json:"warnings"` // parties ignorées (fenêtre invalide…)
}

func (s *Server) putQuota(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("corps de plus de %d octets", maxBodyBytes))
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	now := s.Now()
	snap, warnings, err := quota.ParseTest(data, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Stores[snap.Provider].Put(snap)
	for _, warning := range warnings {
		s.Log.Printf("API : %s", warning)
	}
	line, state, _ := protocol.Message(snap.Provider, snap, now, s.MaxAge, time.Time{}, protocol.Extra{})
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, http.StatusOK, QuotaResponse{Line: line, State: stateCode(state), Warnings: warnings})
}

// StatusResponse : réponse à GET /v1/status.
type StatusResponse struct {
	Link   link.Status            `json:"link"`
	Quotas map[string]QuotaStatus `json:"quotas"` // par fournisseur
}

// QuotaStatus : instantané courant et ce qu'il donne à l'émission.
type QuotaStatus struct {
	State    string          `json:"state"` // none, fresh ou stale
	AgeS     *int64          `json:"age_s,omitempty"`
	Snapshot *quota.Snapshot `json:"snapshot"`
	NextLine string          `json:"next_line"` // ligne qui partirait maintenant
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	now := s.Now()
	out := StatusResponse{Link: s.Monitor.Status(), Quotas: map[string]QuotaStatus{}}
	for provider, store := range s.Stores {
		snap := store.Current()
		line, state, _ := protocol.Message(provider, snap, now, s.MaxAge, time.Time{}, protocol.Extra{})
		status := QuotaStatus{State: stateCode(state), Snapshot: snap, NextLine: line}
		if snap != nil {
			age := int64(snap.Age(now) / time.Second)
			status.AgeS = &age
		}
		out.Quotas[provider] = status
	}
	writeJSON(w, http.StatusOK, out)
}

func stateCode(state protocol.State) string {
	switch state {
	case protocol.Fresh:
		return "fresh"
	case protocol.Stale:
		return "stale"
	default:
		return "none"
	}
}

// LocalOnly refuse les requêtes dont l'en-tête Host n'est pas local : une
// page web ouverte dans un navigateur ne peut pas viser l'API en faisant
// pointer un nom de domaine vers 127.0.0.1 (DNS rebinding).
func LocalOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if !IsLoopback(host) {
			writeError(w, http.StatusForbidden, "API locale uniquement")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IsLoopback dit si un nom d'hôte désigne cet ordinateur.
func IsLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	encoder.Encode(body)
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}
