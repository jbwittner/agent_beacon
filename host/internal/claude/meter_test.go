package claude

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/poll"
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

func (s *fakeStore) Describe() string                      { return "faux stockage" }
func (s *fakeStore) Present(context.Context) (bool, error) { return s.err == nil, nil }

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

// newSource : le Meter dans la planification réelle (poll.Source), une
// mesure par minute sans jitter.
func newSource(store *fakeStore, fetcher *fakeFetcher) (*poll.Source, *clock) {
	c := &clock{now: t0}
	meter := &Meter{Store: store, Client: fetcher, Now: c.Now}
	return &poll.Source{Meter: meter, Provider: quota.Claude, Interval: time.Minute, Now: c.Now, Jitter: noJitter}, c
}

func noJitter(d time.Duration) time.Duration { return d }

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
	if next := src.NextAt(); !next.Equal(t0.Add(poll.CredentialRecheck)) {
		t.Errorf("stockage relu à %v, attendu dans CredentialRecheck", next)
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
	src.Meter.(*Meter).Store = &renewOnSecondRead{fakeStore: store, next: valid("b")}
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
	src.Meter.(*Meter).Store = &renewOnSecondRead{fakeStore: store, next: Credentials{AccessToken: "a", ExpiresAt: t0.Add(-time.Second)}}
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
