package feed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Deux états reçus, puis le serveur coupe : perte de liaison signalée, puis
// reconnexion et nouvel état.
func TestFollowAndReconnect(t *testing.T) {
	var mu sync.Mutex
	conns := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/events" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		conns++
		n := conns
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": ping\n\n")
		fmt.Fprintf(w, "event: etat\ndata: {\"paused\":true,\"requests\":[{\"id\":\"r%d\",\"kind\":\"permission\"}],\"inconnu\":1}\n\n", n)
		fmt.Fprint(w, "event: autre\ndata: ignoré\n\n")
		fmt.Fprint(w, "event: etat\ndata: {\"sessions\":[{\"id\":\"s\",\"state\":\"running\"}]}\n\n")
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var got []Update
	done := make(chan struct{})
	go func() {
		Follow(ctx, srv.URL+"/", func(u Update) {
			got = append(got, u)
			if len(got) == 4 {
				cancel()
			}
		})
		close(done)
	}()
	<-done
	if len(got) < 4 {
		t.Fatalf("mises à jour : %+v", got)
	}
	first := got[0]
	if !first.Connected || !first.Snap.Paused || len(first.Snap.Requests) != 1 || first.Snap.Requests[0].ID != "r1" {
		t.Errorf("premier état : %+v", first)
	}
	if !got[1].Connected || len(got[1].Snap.Sessions) != 1 {
		t.Errorf("second état : %+v", got[1])
	}
	if got[2].Connected || got[2].Err == nil {
		t.Errorf("perte de liaison : %+v", got[2])
	}
	if !got[3].Connected || got[3].Snap.Requests[0].ID != "r2" {
		t.Errorf("après reconnexion : %+v", got[3])
	}
}

func TestServerDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var got Update
	Follow(ctx, url, func(u Update) { got = u; cancel() })
	if got.Connected || got.Err == nil {
		t.Errorf("serveur arrêté : %+v", got)
	}
}

func TestRefusedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "hôte refusé", http.StatusMisdirectedRequest)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var got Update
	Follow(ctx, srv.URL, func(u Update) { got = u; cancel() })
	if got.Connected || got.Err == nil {
		t.Errorf("réponse refusée : %+v", got)
	}
}

func TestSnapshotDecodesDisplays(t *testing.T) {
	var s Snapshot
	in := `{"displays":[{"id":"rond-1","name":"Rond du bureau","model":"round-s3","state":"relié","port":"/dev/cu.usbmodem1"}]}`
	if err := json.Unmarshal([]byte(in), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Displays) != 1 || s.Displays[0] != (Display{ID: "rond-1", Name: "Rond du bureau", State: "relié"}) {
		t.Errorf("displays : %+v", s.Displays)
	}
}
