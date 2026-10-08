package claude

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// fakeStore rend les identifiants que le test y place, et compte les lectures.
type fakeStore struct {
	creds    Credentials
	warnings []string
	err      error
	reads    int
}

func (s *fakeStore) Read(context.Context) (Credentials, []string, error) {
	s.reads++
	return s.creds, s.warnings, s.err
}

func (s *fakeStore) Describe() string { return "faux stockage" }

// fakeFetcher rend les réponses prévues dans l'ordre (la dernière se répète),
// et note les jetons reçus.
type fakeFetcher struct {
	replies []reply
	tokens  []string
}

type reply struct {
	body string
	err  error
}

func (f *fakeFetcher) Fetch(_ context.Context, token string) ([]byte, error) {
	f.tokens = append(f.tokens, token)
	r := f.replies[min(len(f.tokens), len(f.replies))-1]
	return []byte(r.body), r.err
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

const okBody = `{"five_hour":{"utilization":3.0,"resets_at":"2026-10-08T15:00:00Z"},"seven_day":{"utilization":6.0,"resets_at":"2026-10-13T07:00:00Z"}}`

func newSource(store *fakeStore, fetcher *fakeFetcher) (*Source, *clock) {
	c := &clock{now: t0}
	return &Source{Store: store, Client: fetcher, Interval: time.Minute, Now: c.Now}, c
}

func valid(token string) Credentials {
	return Credentials{AccessToken: token, ExpiresAt: t0.Add(8 * time.Hour)}
}

func status(err error) quota.Status {
	var unavailable *quota.UnavailableError
	if errors.As(err, &unavailable) {
		return unavailable.Status
	}
	return ""
}

func TestValidTokenIsReadOnceAndUsed(t *testing.T) {
	store := &fakeStore{creds: valid("a")}
	fetcher := &fakeFetcher{replies: []reply{{body: okBody}}}
	src, c := newSource(store, fetcher)

	if wait := src.Poll(context.Background()); wait != time.Minute {
		t.Errorf("prochaine mesure dans %s, attendu l'intervalle", wait)
	}
	changed, _, err := src.Refresh(t0)
	if !changed || err != nil {
		t.Fatalf("première mesure : changed=%v err=%v", changed, err)
	}
	snap := src.Current()
	if snap.Test || snap.FiveHour.Used != 0.03 || !snap.AcquiredAt.Equal(t0) {
		t.Errorf("instantané %+v", snap)
	}

	c.now = t0.Add(time.Minute)
	src.Poll(context.Background())
	if store.reads != 1 || !slices.Equal(fetcher.tokens, []string{"a", "a"}) {
		t.Errorf("lectures %d, jetons %v", store.reads, fetcher.tokens)
	}
	// Mêmes valeurs : pas d'émission anticipée, mais la mesure est rajeunie.
	if changed, _, _ := src.Refresh(c.now); changed {
		t.Error("valeurs identiques signalées comme nouvelles")
	}
	if !src.Current().AcquiredAt.Equal(c.now) {
		t.Errorf("date de mesure non mise à jour : %v", src.Current().AcquiredAt)
	}
}

func TestTokenMarginBoundary(t *testing.T) {
	for name, c := range map[string]struct {
		remaining time.Duration
		rereads   bool
	}{
		"à 61 s": {61 * time.Second, false},
		"à 60 s": {60 * time.Second, false},
		"à 59 s": {59 * time.Second, true},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{creds: Credentials{AccessToken: "a", ExpiresAt: t0.Add(time.Hour)}}
			fetcher := &fakeFetcher{replies: []reply{{body: okBody}}}
			src, clk := newSource(store, fetcher)
			src.Poll(context.Background())

			clk.now = store.creds.ExpiresAt.Add(-c.remaining)
			store.creds = Credentials{AccessToken: "b", ExpiresAt: t0.Add(9 * time.Hour)}
			src.Poll(context.Background())
			if rereads := store.reads == 2; rereads != c.rereads {
				t.Errorf("relecture %v, attendu %v", rereads, c.rereads)
			}
			want := "a"
			if c.rereads {
				want = "b" // le jeton neuf relu sert à l'appel
			}
			if last := fetcher.tokens[len(fetcher.tokens)-1]; last != want {
				t.Errorf("appel avec %q, attendu %q", last, want)
			}
		})
	}
}

func TestExpiredTokenMakesNoRequest(t *testing.T) {
	store := &fakeStore{creds: Credentials{AccessToken: "a", ExpiresAt: t0.Add(-time.Minute)}}
	fetcher := &fakeFetcher{replies: []reply{{body: okBody}}}
	src, _ := newSource(store, fetcher)

	src.Poll(context.Background())
	_, _, err := src.Refresh(t0)
	if !errors.Is(err, ErrTokenExpired) || status(err) != quota.TokenExpired {
		t.Fatalf("ErrTokenExpired attendu : %v", err)
	}
	if len(fetcher.tokens) != 0 {
		t.Errorf("requête faite avec un jeton expiré")
	}
}

func TestResumeAfterClaudeCodeRenewsToken(t *testing.T) {
	store := &fakeStore{creds: Credentials{AccessToken: "a", ExpiresAt: t0.Add(-time.Minute)}}
	fetcher := &fakeFetcher{replies: []reply{{body: okBody}}}
	src, clk := newSource(store, fetcher)
	src.Poll(context.Background())

	// Expiré à chaque tick tant que Claude Code n'a pas renouvelé.
	clk.now = t0.Add(time.Minute)
	src.Poll(context.Background())
	if _, _, err := src.Refresh(clk.now); status(err) != quota.TokenExpired || store.reads != 2 {
		t.Fatalf("toujours expiré attendu (%d lectures) : %v", store.reads, err)
	}

	// Claude Code a renouvelé : reprise au tick suivant.
	store.creds = Credentials{AccessToken: "b", ExpiresAt: t0.Add(8 * time.Hour)}
	clk.now = t0.Add(2 * time.Minute)
	src.Poll(context.Background())
	changed, _, err := src.Refresh(clk.now)
	if err != nil || !changed || !slices.Equal(fetcher.tokens, []string{"b"}) {
		t.Errorf("reprise : changed=%v err=%v jetons %v", changed, err, fetcher.tokens)
	}
}

func Test401ThenSuccessAfterReread(t *testing.T) {
	store := &fakeStore{creds: Credentials{AccessToken: "a"}} // expiration inconnue
	fetcher := &fakeFetcher{replies: []reply{{err: ErrUnauthorized}, {body: okBody}}}
	src, _ := newSource(store, fetcher)
	src.Store = &renewOnSecondRead{fakeStore: store, next: valid("b")}
	src.Poll(context.Background())

	_, _, err := src.Refresh(t0)
	if err != nil || src.Current() == nil {
		t.Fatalf("succès attendu après relecture : %v", err)
	}
	if !slices.Equal(fetcher.tokens, []string{"a", "b"}) || store.reads != 2 {
		t.Errorf("jetons %v, lectures %d", fetcher.tokens, store.reads)
	}
}

// renewOnSecondRead : Claude Code renouvelle le jeton entre deux lectures.
type renewOnSecondRead struct {
	*fakeStore
	next Credentials
}

func (s *renewOnSecondRead) Read(ctx context.Context) (Credentials, []string, error) {
	creds, w, err := s.fakeStore.Read(ctx)
	if s.reads == 1 {
		s.creds = s.next
	}
	return creds, w, err
}

func TestSecond401StopsWithoutThirdCall(t *testing.T) {
	store := &fakeStore{creds: valid("a")}
	fetcher := &fakeFetcher{replies: []reply{{err: ErrUnauthorized}}}
	src, _ := newSource(store, fetcher)
	src.Poll(context.Background())

	_, _, err := src.Refresh(t0)
	if !errors.Is(err, ErrAuthRefused) || status(err) != quota.AuthRefused {
		t.Fatalf("ErrAuthRefused attendu : %v", err)
	}
	if len(fetcher.tokens) != 2 || store.reads != 2 {
		t.Errorf("%d appels, %d lectures : attendu 2 et 2", len(fetcher.tokens), store.reads)
	}
}

func Test401WithExpiredRereadToken(t *testing.T) {
	store := &fakeStore{creds: Credentials{AccessToken: "a"}}
	fetcher := &fakeFetcher{replies: []reply{{err: ErrUnauthorized}}}
	src, _ := newSource(store, fetcher)
	src.Store = &renewOnSecondRead{fakeStore: store, next: Credentials{AccessToken: "a", ExpiresAt: t0.Add(-time.Second)}}
	src.Poll(context.Background())

	if _, _, err := src.Refresh(t0); status(err) != quota.TokenExpired {
		t.Fatalf("jeton relu expiré : %v", err)
	}
	if len(fetcher.tokens) != 1 {
		t.Errorf("%d appels, attendu 1 (pas d'appel avec un jeton expiré)", len(fetcher.tokens))
	}
}

func Test403IsRefusedWithoutRetry(t *testing.T) {
	store := &fakeStore{creds: valid("a")}
	fetcher := &fakeFetcher{replies: []reply{{err: ErrForbidden}}}
	src, _ := newSource(store, fetcher)
	src.Poll(context.Background())
	if _, _, err := src.Refresh(t0); status(err) != quota.AuthRefused || len(fetcher.tokens) != 1 {
		t.Errorf("403 : %v, %d appels", err, len(fetcher.tokens))
	}
}

func TestMissingCredentials(t *testing.T) {
	for _, storeErr := range []error{ErrNoCredentials, ErrCredentialsDenied, ErrCredentialsCorrupt} {
		store := &fakeStore{err: storeErr}
		fetcher := &fakeFetcher{replies: []reply{{body: okBody}}}
		src, _ := newSource(store, fetcher)
		src.Poll(context.Background())
		if _, _, err := src.Refresh(t0); !errors.Is(err, storeErr) || status(err) != quota.NoCredentials || len(fetcher.tokens) != 0 {
			t.Errorf("%v : %v, %d appels", storeErr, err, len(fetcher.tokens))
		}
	}
}

func TestNetworkErrorKeepsLastSuccess(t *testing.T) {
	store := &fakeStore{creds: valid("a")}
	fetcher := &fakeFetcher{replies: []reply{{body: okBody}, {err: errors.New("connexion refusée")}, {err: &StatusError{Code: 503}}}}
	src, clk := newSource(store, fetcher)
	src.Poll(context.Background())
	src.Refresh(t0)

	for i := 1; i <= 2; i++ {
		clk.now = t0.Add(time.Duration(i) * time.Minute)
		if wait := src.Poll(context.Background()); wait != time.Minute {
			t.Errorf("erreur %d : prochaine mesure dans %s", i, wait)
		}
		changed, _, err := src.Refresh(clk.now)
		if err == nil || status(err) != "" || changed {
			t.Errorf("erreur %d : réseau/serveur n'est ni un blocage ni un changement : %v", i, err)
		}
		if snap := src.Current(); snap == nil || !snap.AcquiredAt.Equal(t0) {
			t.Errorf("erreur %d : dernière mesure perdue ou rajeunie : %+v", i, snap)
		}
	}
}

func TestRateLimitBackoff(t *testing.T) {
	store := &fakeStore{creds: valid("a")}
	limited := &RateLimitError{}
	fetcher := &fakeFetcher{replies: []reply{{err: limited}}}
	src, _ := newSource(store, fetcher)

	var waits []time.Duration
	for range 5 {
		waits = append(waits, src.Poll(context.Background()))
	}
	want := []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	if !slices.Equal(waits, want) {
		t.Errorf("attentes %v, attendu %v", waits, want)
	}
	if _, _, err := src.Refresh(t0); status(err) != "" || err == nil {
		t.Errorf("429 : erreur ordinaire attendue : %v", err)
	}

	limited.RetryAfter = 30 * time.Minute
	if wait := src.Poll(context.Background()); wait != 30*time.Minute {
		t.Errorf("Retry-After ignoré : %s", wait)
	}
	limited.RetryAfter = 5 * time.Second
	if wait := src.Poll(context.Background()); wait != time.Minute {
		t.Errorf("jamais moins que l'intervalle : %s", wait)
	}

	fetcher.replies = []reply{{body: okBody}}
	fetcher.tokens = nil
	if wait := src.Poll(context.Background()); wait != time.Minute {
		t.Errorf("après succès, retour à l'intervalle : %s", wait)
	}
	if _, _, err := src.Refresh(t0); err != nil {
		t.Errorf("succès : %v", err)
	}
}

func TestWarningsReportedOnce(t *testing.T) {
	store := &fakeStore{creds: valid("a")}
	fetcher := &fakeFetcher{replies: []reply{{body: `{"five_hour":{"utilization":3.0}}`}}}
	src, _ := newSource(store, fetcher)

	src.Poll(context.Background())
	if _, warnings, _ := src.Refresh(t0); len(warnings) != 1 {
		t.Errorf("avertissement attendu : %v", warnings)
	}
	src.Poll(context.Background())
	if _, warnings, _ := src.Refresh(t0); len(warnings) != 0 {
		t.Errorf("même avertissement répété : %v", warnings)
	}
}

// blockingFetcher attend le feu vert : une requête lente.
type blockingFetcher struct{ release chan struct{} }

func (f *blockingFetcher) Fetch(ctx context.Context, _ string) ([]byte, error) {
	<-f.release
	return []byte(okBody), nil
}

func TestRefreshNeverWaitsForTheNetwork(t *testing.T) {
	fetcher := &blockingFetcher{release: make(chan struct{})}
	src := &Source{Store: &fakeStore{creds: valid("a")}, Client: fetcher, Interval: time.Hour, Now: func() time.Time { return t0 }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go src.Run(ctx)

	done := make(chan struct{})
	go func() {
		src.Refresh(t0)
		src.Current()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Refresh bloqué par une requête en cours")
	}
	close(fetcher.release)
}

func TestRunStopsOnCancel(t *testing.T) {
	src := &Source{Store: &fakeStore{creds: valid("a")}, Client: &fakeFetcher{replies: []reply{{body: okBody}}},
		Interval: time.Hour, Now: func() time.Time { return t0 }}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		src.Run(ctx)
		close(stopped)
	}()
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Run ne s'arrête pas")
	}
}

func TestSleptComparesWallAndMonotonic(t *testing.T) {
	cases := []struct {
		name            string
		wall, monotonic time.Duration
		want            bool
	}{
		{"éveillé", 5 * time.Second, 5 * time.Second, false},
		{"petit recalage", 25 * time.Second, 5 * time.Second, false},
		{"veille de 2 h", 2*time.Hour + 5*time.Second, 5 * time.Second, true},
		{"horloge reculée", -time.Minute, 5 * time.Second, false},
	}
	for _, c := range cases {
		if got := slept(c.wall, c.monotonic); got != c.want {
			t.Errorf("%s : %v, attendu %v", c.name, got, c.want)
		}
	}
}

func TestWaitNext(t *testing.T) {
	next, check := make(chan time.Time, 1), make(chan time.Time, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result := make(chan bool, 1)
	go func() { result <- waitNext(ctx, next, check) }()
	check <- time.Now() // contrôle sans veille : on continue d'attendre
	select {
	case <-result:
		t.Fatal("mesure avancée sans veille")
	case <-time.After(50 * time.Millisecond):
	}
	next <- time.Now()
	if !<-result {
		t.Error("l'échéance doit lancer la mesure")
	}

	go func() { result <- waitNext(ctx, next, check) }()
	cancel()
	if <-result {
		t.Error("annulation : Run doit s'arrêter")
	}
}
