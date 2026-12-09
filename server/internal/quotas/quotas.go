// Package quotas mesure les vrais quotas des abonnements : Claude (fenêtres
// 5 h et 7 jours, `GET /api/oauth/usage` chez Anthropic) et Copilot (crédits
// premium du mois, `GET /copilot_internal/user` chez GitHub). Les deux
// points d'accès ne sont pas documentés : leur format peut changer.
//
// Règles communes :
//   - le jeton est lu là où l'outil le range (trousseau macOS ou fichier de
//     Claude Code, auth.json d'opencode), en lecture seule ; jamais
//     rafraîchi, jamais écrit : l'outil reste seul à le renouveler ;
//   - le jeton ne vit qu'en mémoire et ne part que vers l'origine prévue
//     (TLS vérifié, redirections refusées) ; il n'apparaît dans aucune
//     erreur, aucun avertissement, aucun texte formaté ; le corps des
//     réponses n'est jamais repris non plus ;
//   - une fenêtre absente ou illisible est rendue `Known: false`, jamais 0 %.
//
// Un mesureur n'est utilisé que par une goroutine à la fois.
package quotas

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Fournisseurs mesurés (core.Quota.Provider).
const (
	Claude  = "claude"
	Copilot = "copilot"
)

const (
	// RequestTimeout borne une requête (connexion, réponse, lecture du corps).
	RequestTimeout = 10 * time.Second
	// MaxRetryAfter plafonne le délai demandé par un fournisseur limité : un
	// Retry-After énorme ne doit ni déborder time.Duration (attente négative,
	// donc trop courte) ni suspendre la mesure indéfiniment.
	MaxRetryAfter = 24 * time.Hour
	// TokenMargin : un jeton Claude qui expire dans moins de 60 s fait relire
	// les identifiants avant l'appel.
	TokenMargin = 60 * time.Second
)

// Result : une mesure. Rempli même en erreur (Requested, Warnings).
type Result struct {
	// Windows : Claude, five_hour puis seven_day ; Copilot, month ;
	// Known=false si absente. Nil si la mesure a échoué.
	Windows []core.QuotaWindow
	// MeasuredAt : heure murale (Round(0)) de la réponse réussie : l'âge
	// d'une mesure doit compter le temps passé en veille.
	MeasuredAt time.Time
	// Warnings : ce qui ne bloque pas la mesure (fichier trop ouvert,
	// fenêtre illisible…), sans secret.
	Warnings []string
	// Requested : une requête est partie chez le fournisseur (un nouvel
	// essai rapide ne coûte rien sinon).
	Requested bool
}

// Meter mesure les quotas d'un fournisseur.
type Meter interface {
	// Measure lit les identifiants si besoin, interroge le fournisseur et
	// lit sa réponse. Erreurs typées : *Unavailable (action de
	// l'utilisateur nécessaire), *RateLimited ; toute autre erreur est
	// passagère.
	Measure(ctx context.Context) (Result, error)
	// Present dit si les identifiants sont là, sans lire le secret.
	Present(ctx context.Context) (bool, error)
	// Describe dit où sont lus les identifiants (« trousseau macOS
	// (« Claude Code-credentials ») », « fichier … »).
	Describe() string
}

// Unavailable : la mesure est bloquée jusqu'à une action de l'utilisateur
// (Status : core.QuotaTokenExpired, core.QuotaAuthRefused,
// core.QuotaNoCredentials, core.QuotaKeychainDenied). Le texte dit quoi
// faire.
type Unavailable struct {
	Status core.QuotaStatus
	Err    error
}

func (e *Unavailable) Error() string {
	if e.Err == nil {
		return string(e.Status)
	}
	return e.Err.Error()
}

func (e *Unavailable) Unwrap() error { return e.Err }

// RateLimited : le fournisseur demande de ralentir (429, ou 403 limité chez
// GitHub). RetryAfter zéro : délai non précisé.
type RateLimited struct {
	RetryAfter time.Duration
}

func (e *RateLimited) Error() string {
	if e.RetryAfter <= 0 {
		return "trop de requêtes (429)"
	}
	return "trop de requêtes (429), nouvel essai demandé dans " + shortDuration(e.RetryAfter)
}

// shortDuration : « 45 s » sous la minute, sinon des minutes arrondies au-dessus.
func shortDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int((d+time.Second-1)/time.Second))
	}
	return fmt.Sprintf("%d min", int((d+time.Minute-1)/time.Minute))
}

// statusError : réponse HTTP inattendue (5xx…), erreur passagère. Le corps
// n'est pas repris.
type statusError struct {
	provider string // « Anthropic », « GitHub »
	code     int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("réponse HTTP %d de %s", e.code, e.provider)
}

var errRedirect = errors.New("redirection refusée")

// newHTTPClient : transport par défaut de Go (TLS vérifié), délai
// RequestTimeout, redirections refusées.
func newHTTPClient() *http.Client {
	return &http.Client{Timeout: RequestTimeout, CheckRedirect: refuseRedirect}
}

func refuseRedirect(*http.Request, []*http.Request) error { return errRedirect }

// reply : réponse reçue. Le corps n'est lu que pour un 200.
type reply struct {
	code   int
	header http.Header
	body   []byte
}

// get envoie la requête avec ces en-têtes. Quel que soit le client donné,
// les redirections sont refusées (le jeton ne part jamais ailleurs que vers
// l'origine prévue) et un délai est posé. Le corps d'un 200 est lu jusqu'à
// `limit` octets ; au-delà, erreur. Les erreurs ne contiennent ni le jeton,
// ni les en-têtes, ni le corps ; l'erreur du transport reste enveloppée
// (une connexion impossible se reconnaît par errors.As(*net.OpError)).
func get(ctx context.Context, client *http.Client, url string, header http.Header, limit int64) (reply, error) {
	c := *newHTTPClient()
	if client != nil {
		c = *client
		c.CheckRedirect = refuseRedirect
		if c.Timeout <= 0 {
			c.Timeout = RequestTimeout
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return reply{}, errors.New("requête de quotas impossible à préparer")
	}
	req.Header = header
	resp, err := c.Do(req)
	if err != nil {
		return reply{}, fmt.Errorf("requête de quotas : %w", err)
	}
	defer resp.Body.Close()
	// Vider (borné) pour réutiliser la connexion.
	defer io.Copy(io.Discard, io.LimitReader(resp.Body, limit))

	r := reply{code: resp.StatusCode, header: resp.Header}
	if resp.StatusCode != http.StatusOK {
		return r, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return reply{}, fmt.Errorf("lecture de la réponse : %w", err)
	}
	if int64(len(body)) > limit {
		return reply{}, fmt.Errorf("réponse de plus de %d Kio refusée", limit>>10)
	}
	r.body = body
	return r, nil
}

// retryAfter lit l'en-tête Retry-After : des secondes ou une date HTTP ;
// zéro si absent, nul, négatif, illisible ou déjà passé ; au plus
// MaxRetryAfter.
func retryAfter(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	// Hors de int64, ParseInt rend ErrRange et la borne : plafonnée ensuite.
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil || errors.Is(err, strconv.ErrRange) {
		if seconds <= 0 {
			return 0
		}
		return time.Duration(min(seconds, int64(MaxRetryAfter/time.Second))) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return untilCapped(at, now)
	}
	return 0
}

// untilCapped : durée jusqu'à `at`, zéro si passé, au plus MaxRetryAfter
// (time.Sub sature sans déborder).
func untilCapped(at, now time.Time) time.Duration {
	if !at.After(now) {
		return 0
	}
	return min(at.Sub(now), MaxRetryAfter)
}

// wallClock : l'horloge du mesureur, sinon time.Now.
func wallClock(now func() time.Time) time.Time {
	if now != nil {
		return now()
	}
	return time.Now()
}

// fileErrors : erreurs à texte fixe d'un fichier d'identifiants.
type fileErrors struct {
	missing, denied error
}

// readCredentialFile lit un fichier d'identifiants sans le modifier. Le
// contenu rendu est à effacer (clear) par l'appelant. Un fichier lisible par
// d'autres comptes donne un avertissement.
func readCredentialFile(path string, errs fileErrors) ([]byte, []string, error) {
	if path == "" {
		return nil, nil, fmt.Errorf("%w : dossier personnel introuvable", errs.missing)
	}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil, fmt.Errorf("%w : %s absent", errs.missing, path)
	case errors.Is(err, fs.ErrPermission):
		clear(data)
		return nil, nil, fmt.Errorf("%w : %s", errs.denied, path)
	case err != nil:
		clear(data)
		return nil, nil, fmt.Errorf("%w : %s illisible", errs.denied, path)
	}
	var warnings []string
	if runtime.GOOS != "windows" { // sous Windows, les ACL du profil protègent le fichier
		if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
			warnings = append(warnings, fmt.Sprintf("%s lisible par d'autres comptes (%04o, attendu 0600)", path, info.Mode().Perm()))
		}
	}
	return data, warnings, nil
}

// statPresent : le fichier existe-t-il, sans le lire.
func statPresent(path string, denied error) (bool, error) {
	if path == "" {
		return false, nil
	}
	_, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%w : %s", denied, path)
	}
	return true, nil
}

// userAgent : « agent-beacon/<version> ».
func userAgent(version string) string { return "agent-beacon/" + version }
