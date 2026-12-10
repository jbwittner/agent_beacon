package web

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
)

// Détail d'une session (S34) : ouvert par un lien /?session=<id>, poussé
// par le flux /events?session=<id> (événement « detail ») ; rien n'est
// demandé à la source sans ce paramètre.

// detailEvery : cadence du flux quand un détail est ouvert (un changement
// du détail ne réveille pas le cœur).
const detailEvery = 2 * time.Second

// detailTimeout : attente maximale du détail d'une source.
const detailTimeout = time.Second

// detailView : le panneau de détail. Open : un détail est demandé ;
// Query : « session=<id> » échappé, pour le flux ; Closed : session
// inconnue ou fermée ; None : sa source ne donne pas de détail ; Reason :
// détail indisponible.
type detailView struct {
	ID, Query, Title string
	Open, Closed     bool
	None             bool
	Reason           string
	display.DetailView
}

// detailFor : le panneau de la session id à l'instant now ; id vide :
// panneau fermé, rien n'est demandé.
func (s *Server) detailFor(ctx context.Context, id string, snap core.Snapshot, now time.Time) detailView {
	if id == "" {
		return detailView{}
	}
	v := detailView{ID: id, Query: "session=" + url.QueryEscape(id), Open: true, Title: id}
	active := false
	for _, x := range snap.Sessions {
		if x.ID == id {
			v.Title = display.SessionName(x)
			active = x.State == core.Running || x.State == core.Waiting
		}
	}
	ctx, cancel := context.WithTimeout(ctx, detailTimeout)
	defer cancel()
	d, err := s.Core.Detail(ctx, id)
	switch {
	case errors.Is(err, core.ErrUnknownSession):
		v.Closed = true
	case errors.Is(err, core.ErrNoDetail):
		v.None = true
	case err != nil:
		v.Reason = "détail indisponible"
	default:
		v.DetailView = display.Detail(d, now, active)
	}
	return v
}

// openDetail remplit le panneau de détail de v et marque la ligne de sa
// session ; id vide : rien.
func (s *Server) openDetail(ctx context.Context, v *view, id string, snap core.Snapshot) {
	if id == "" {
		return
	}
	v.Detail = s.detailFor(ctx, id, snap, s.now())
	v.ActiveTable.Open, v.IdleTable.Open = id, id
}
