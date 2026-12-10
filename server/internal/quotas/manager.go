package quotas

import (
	"context"
	"io"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
)

// providers : ordre des fournisseurs (Details, lignes de démarrage).
var providers = []string{Claude, Copilot}

// providerNames : noms montrés dans le journal et les lignes de démarrage.
var providerNames = map[string]string{Claude: "Claude", Copilot: "Copilot"}

// Settings : les réglages des quotas (config.Quotas traduite par
// cmd/agent-beacon). Une durée nulle garde la valeur par défaut.
type Settings struct {
	ClaudeOn, CopilotOn       bool
	ClaudeEvery, CopilotEvery time.Duration
	StaleAfter                time.Duration
}

func (s Settings) on(provider string) bool {
	switch provider {
	case Claude:
		return s.ClaudeOn
	case Copilot:
		return s.CopilotOn
	}
	return false
}

func (s Settings) every(provider string) time.Duration {
	switch provider {
	case Claude:
		return s.ClaudeEvery
	case Copilot:
		return s.CopilotEvery
	}
	return 0
}

// StoppedText : raison montrée pour un fournisseur désactivé.
func StoppedText(provider string) string {
	return "désactivée (quotas." + provider + ".enabled = false)"
}

// Manager tient un planificateur par fournisseur mesuré (Meters) : lance
// ceux qui sont activés, arrête et relance à chaud (Apply). Un fournisseur
// désactivé n'a aucune goroutine : ni lecture d'identifiants, ni requête ;
// son quota est publié `disabled`, sans fenêtres.
//
// Details et Since peuvent être appelés de n'importe quelle goroutine, et ne
// bloquent jamais sur l'arrêt d'un planificateur.
type Manager struct {
	Dir     string           // <cache>/quotas ; "" : aucun état gardé
	Meters  map[string]Meter // Claude, Copilot ; un fournisseur absent n'est pas suivi
	History *History         // nil : aucune courbe
	Publish func(core.Quota)
	Clear   func(provider string) // oublie le quota publié (réactivation) ; nil : rien
	Log     *log.Logger
	Now     func() time.Time

	tick   time.Duration                     // battement des planificateurs ; 0 : Tick (tests)
	jitter func(time.Duration) time.Duration // aléa des planificateurs ; nil : ±10 % (tests)

	once    sync.Once
	pollers map[string]*Poller // fixé par setup, jamais modifié ensuite

	// applyMu range Run et Apply (lancement, arrêt attendu) ; jamais pris
	// par Details.
	applyMu sync.Mutex
	runCtx  context.Context // contexte de Run ; nil hors de Run
	running map[string]*pollerRun

	mu       sync.Mutex // settings, lus par Details
	settings Settings
}

// pollerRun : un planificateur en marche.
type pollerRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// setup crée les planificateurs (sans rien lire ni lancer).
func (m *Manager) setup() {
	m.once.Do(func() {
		m.pollers = map[string]*Poller{}
		m.running = map[string]*pollerRun{}
		for _, p := range providers {
			meter, ok := m.Meters[p]
			if !ok || meter == nil {
				continue
			}
			state := ""
			if m.Dir != "" {
				state = filepath.Join(m.Dir, p+".json")
			}
			m.pollers[p] = &Poller{Provider: p, Meter: meter, StatePath: state, History: m.History,
				Publish: m.Publish, Log: m.Log, Now: m.Now, Jitter: m.jitter, tick: m.tick}
		}
	})
}

// Run lance les fournisseurs activés par s et publie `disabled` pour les
// autres ; revient à l'annulation de ctx, une fois tous les planificateurs
// arrêtés.
func (m *Manager) Run(ctx context.Context, s Settings) {
	m.setup()
	m.applyMu.Lock()
	m.runCtx = ctx
	m.setSettings(s)
	for _, p := range providers {
		poller := m.pollers[p]
		if poller == nil {
			continue
		}
		poller.Configure(s.every(p), s.StaleAfter)
		if s.on(p) {
			m.startLocked(p)
		} else {
			m.publishDisabled(p)
		}
	}
	m.applyMu.Unlock()

	<-ctx.Done()

	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	for _, p := range providers {
		m.stopLocked(p)
	}
	m.runCtx = nil
}

// Apply change les réglages à chaud : désactivé, le planificateur est
// arrêté (une mesure en cours est abandonnée sans rien changer) et attendu,
// puis `disabled` est publié ; réactivé, le quota publié est oublié et le
// planificateur relancé (état relu, échéance respectée) ; intervalle et
// seuil « périmé » passent à chaque planificateur. Hors de Run, les
// réglages sont seulement retenus.
func (m *Manager) Apply(s Settings) {
	m.setup()
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.setSettings(s)
	if m.runCtx == nil {
		return
	}
	for _, p := range providers {
		poller := m.pollers[p]
		if poller == nil {
			continue
		}
		_, wasOn := m.running[p]
		switch on := s.on(p); {
		case on && !wasOn:
			poller.Configure(s.every(p), s.StaleAfter)
			if m.Clear != nil {
				m.Clear(p) // « en attente de données » jusqu'à la première publication
			}
			m.startLocked(p)
			m.logf("quotas %s : mesure relancée", p)
		case !on && wasOn:
			m.stopLocked(p) // attendu : aucune publication du planificateur après `disabled`
			m.publishDisabled(p)
			poller.Configure(s.every(p), s.StaleAfter)
			m.logf("quotas %s : mesure arrêtée, %s", p, StoppedText(p))
		default:
			poller.Configure(s.every(p), s.StaleAfter)
		}
	}
}

// startLocked lance le planificateur de p (sous applyMu, pendant Run).
func (m *Manager) startLocked(p string) {
	ctx, cancel := context.WithCancel(m.runCtx)
	done := make(chan struct{})
	poller := m.pollers[p]
	go func() {
		defer close(done)
		poller.Run(ctx)
	}()
	m.running[p] = &pollerRun{cancel: cancel, done: done}
}

// stopLocked arrête le planificateur de p et attend sa fin (sous applyMu) :
// plus aucune publication ne peut venir de lui ensuite.
func (m *Manager) stopLocked(p string) {
	r, ok := m.running[p]
	if !ok {
		return
	}
	r.cancel()
	<-r.done
	delete(m.running, p)
}

func (m *Manager) publishDisabled(p string) {
	if m.Publish != nil {
		m.Publish(core.Quota{Provider: p, Status: core.QuotaDisabled})
	}
}

func (m *Manager) setSettings(s Settings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings = s
}

// Details : l'état de chaque planificateur, Claude puis Copilot, désactivés
// compris (Stopped rempli, ni échéance ni attente).
func (m *Manager) Details() []Details {
	m.setup()
	m.mu.Lock()
	s := m.settings
	m.mu.Unlock()
	var out []Details
	for _, p := range providers {
		poller := m.pollers[p]
		if poller == nil {
			continue
		}
		d := poller.Details()
		d.Enabled = s.on(p)
		if !d.Enabled {
			d.Stopped = StoppedText(p)
			d.NextAt, d.Backoff = time.Time{}, 0
		}
		out = append(out, d)
	}
	return out
}

// Since : les mesures gardées de provider depuis from (courbes).
func (m *Manager) Since(provider string, from time.Time) []Point {
	return m.History.Since(provider, from)
}

// Samples : les mesures gardées de provider depuis from, pour la courbe
// 24 h des afficheurs (display.History) ; nil sans historique.
func (m *Manager) Samples(provider string, from time.Time) []display.Sample {
	if m.History == nil {
		return nil
	}
	points := m.History.Since(provider, from)
	out := make([]display.Sample, 0, len(points))
	for _, p := range points {
		used := make(map[string]float64, len(p.Windows))
		for name, v := range p.Windows {
			used[name] = v.Used
		}
		out = append(out, display.Sample{At: p.At, Used: used})
	}
	return out
}

// StartupLine : ce qu'on sait des identifiants d'un fournisseur au
// démarrage, sans lire le secret.
type StartupLine struct {
	Provider string
	Text     string // « quotas Claude : identifiants présents (…) »
	OK       bool   // activé et identifiants présents
	Optional bool   // désactivé, ou identifiants absents : rien à corriger
}

// Startup : une ligne par fournisseur suivi. Seul Meter.Present est appelé,
// et seulement pour un fournisseur activé : aucune requête, aucun secret lu.
func (m *Manager) Startup(ctx context.Context, s Settings) []StartupLine {
	var out []StartupLine
	for _, p := range providers {
		meter, ok := m.Meters[p]
		if !ok || meter == nil {
			continue
		}
		l := StartupLine{Provider: p}
		prefix := "quotas " + providerNames[p] + " : "
		if !s.on(p) {
			l.Text, l.Optional = prefix+"désactivés (quotas."+p+".enabled = false)", true
			out = append(out, l)
			continue
		}
		present, err := meter.Present(ctx)
		switch {
		case err != nil:
			l.Text = prefix + "identifiants illisibles (" + err.Error() + ")"
		case present:
			l.Text, l.OK = prefix+"identifiants présents ("+meter.Describe()+")", true
		default:
			l.Text, l.Optional = prefix+"identifiants absents ("+meter.Describe()+")", true
		}
		out = append(out, l)
	}
	return out
}

// StartupLines : les textes de Startup.
func (m *Manager) StartupLines(ctx context.Context, s Settings) []string {
	var out []string
	for _, l := range m.Startup(ctx, s) {
		out = append(out, l.Text)
	}
	return out
}

func (m *Manager) logf(format string, args ...any) {
	logger := m.Log
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	logger.Printf(format, args...)
}
