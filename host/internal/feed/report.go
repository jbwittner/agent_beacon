package feed

import (
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// Report : ce que le feed d'un fournisseur sait à un instant donné, pour
// l'afficher ailleurs que sur le Beacon (tableau de bord du PC).
type Report struct {
	Provider string
	State    protocol.State  // ce que la ligne transmet maintenant
	Status   quota.Status    // non vide : la source attend une action de l'utilisateur
	Snapshot *quota.Snapshot // dernière mesure valide, ou nil ; jamais modifiée après coup
	NextAt   time.Time       // prochaine mesure prévue ; zéro : aucune (API de test)
	Error    string          // erreur de la dernière mesure ; vide : réussie
	Agents   *int            // agents en cours pour ce fournisseur ; nil : non comptés
}

// report : l'état du feed, lu par la goroutine de la liaison seulement.
func (f *Feed) report(agents *int) Report {
	return Report{
		Provider: f.provider,
		State:    f.state,
		Status:   f.blocked,
		Snapshot: f.src.Current(),
		NextAt:   f.src.NextAt(),
		Error:    f.lastErr,
		Agents:   agents,
	}
}

// Latest garde les derniers Report, un par fournisseur : la liaison les
// écrit à chaque relecture (toutes les secondes, carte branchée ou non), le
// tableau de bord les lit depuis une autre goroutine.
type Latest struct {
	mu        sync.Mutex
	reports   []Report
	at        time.Time
	agentsErr string
}

func (l *Latest) set(reports []Report, agentsErr string, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reports, l.agentsErr, l.at = reports, agentsErr, at
}

// AgentsError : erreur du dernier relevé des agents (service OpenCode
// injoignable…) ; vide : relevé réussi ou pas de relevé.
func (l *Latest) AgentsError() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.agentsErr
}

// Get rend les derniers Report (dans l'ordre du Group) et l'heure de la
// relecture ; nil avant la première.
func (l *Latest) Get() ([]Report, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.reports, l.at
}
