package feed

import (
	"errors"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// Disabled : source d'un fournisseur désactivé dans la configuration. Elle
// ne mesure rien ; ses lignes portent le statut "disabled" (le Beacon retire
// le fournisseur de la rotation), avec ses agents et ses notifications.
type Disabled struct{}

// errDisabled : bloque la source pour toujours, journalisé une fois.
var errDisabled = &quota.UnavailableError{
	Status: quota.Disabled,
	Err:    errors.New("désactivé dans la configuration, aucune mesure"),
}

func (Disabled) Refresh(time.Time) (bool, []string, error) { return false, nil, errDisabled }
func (Disabled) Current() *quota.Snapshot                  { return nil }
func (Disabled) NextAt() time.Time                         { return time.Time{} }
