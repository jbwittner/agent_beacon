package display

import (
	"slices"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

var now = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func TestFormatDuration(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{-time.Hour, "< 1 min"},
		{0, "< 1 min"},
		{59 * time.Second, "< 1 min"},
		{time.Minute, "1 min"},
		{59*time.Minute + 59*time.Second, "59 min"}, // arrondi à l'inférieur
		{time.Hour, "1 h 00"},
		{time.Hour + 5*time.Minute, "1 h 05"},
		{23*time.Hour + 59*time.Minute, "23 h 59"},
		{24 * time.Hour, "1 j"},
		{25 * time.Hour, "1 j 1 h"},
		{3*24*time.Hour + 4*time.Hour + 59*time.Minute, "3 j 4 h"},
		{48 * time.Hour, "2 j"},
	} {
		if got := FormatDuration(c.d); got != c.want {
			t.Errorf("FormatDuration(%v) = %q, attendu %q", c.d, got, c.want)
		}
	}
}

func TestPercentAndCount(t *testing.T) {
	for _, c := range []struct {
		used float64
		want string
	}{
		{0, "0 %"}, {0.004, "0 %"}, {0.005, "1 %"}, {0.62, "62 %"}, {0.795, "80 %"}, {1, "100 %"}, {1.234, "123 %"},
	} {
		if got := FormatPercent(c.used); got != c.want {
			t.Errorf("FormatPercent(%v) = %q, attendu %q", c.used, got, c.want)
		}
	}
	for _, c := range []struct {
		n    int
		want string
	}{
		{0, "0"}, {999, "999"}, {1000, "1 000"}, {6000, "6 000"}, {12345, "12 345"}, {12345678, "12 345 678"}, {-1200, "-1 200"},
	} {
		if got := Thousands(c.n); got != c.want {
			t.Errorf("Thousands(%d) = %q, attendu %q", c.n, got, c.want)
		}
	}
	if got := FormatCount(2371, 6000); got != "2 371 / 6 000" {
		t.Errorf("FormatCount = %q", got)
	}
}

// Chaque seuil de niveau, et l'ordre des règles.
func TestWindowLevel(t *testing.T) {
	future, past := now.Add(time.Hour), now.Add(-time.Second)
	for _, c := range []struct {
		name  string
		w     core.QuotaWindow
		stale bool
		want  Level
	}{
		{"absente", core.QuotaWindow{}, false, Absent},
		{"absente même ancienne", core.QuotaWindow{}, true, Absent},
		{"0 %", core.QuotaWindow{Known: true}, false, Normal},
		{"79 %", core.QuotaWindow{Known: true, Used: 0.79}, false, Normal},
		{"79,4 % arrondi à 79", core.QuotaWindow{Known: true, Used: 0.794}, false, Normal},
		{"79,5 % arrondi à 80", core.QuotaWindow{Known: true, Used: 0.795}, false, Warning},
		{"80 %", core.QuotaWindow{Known: true, Used: 0.80}, false, Warning},
		{"94 %", core.QuotaWindow{Known: true, Used: 0.94}, false, Warning},
		{"94,5 % arrondi à 95", core.QuotaWindow{Known: true, Used: 0.945}, false, Critical},
		{"95 %", core.QuotaWindow{Known: true, Used: 0.95}, false, Critical},
		{"dépassement", core.QuotaWindow{Known: true, Used: 1.3}, false, Critical},
		{"ancienne", core.QuotaWindow{Known: true, Used: 0.99}, true, Stale},
		{"reset futur", core.QuotaWindow{Known: true, Used: 0.5, ResetAt: future}, false, Normal},
		{"reset passé", core.QuotaWindow{Known: true, Used: 0.99, ResetAt: past}, false, Expired},
		{"reset à l'instant", core.QuotaWindow{Known: true, Used: 0.5, ResetAt: now}, false, Expired},
		{"reset passé l'emporte sur ancienne", core.QuotaWindow{Known: true, Used: 0.5, ResetAt: past}, true, Expired},
	} {
		if got := WindowLevel(c.w, c.stale, now); got != c.want {
			t.Errorf("%s : %s, attendu %s", c.name, got, c.want)
		}
	}
}

func TestWindowView(t *testing.T) {
	for _, c := range []struct {
		name  string
		w     core.QuotaWindow
		stale bool
		want  WindowView
	}{
		{"absente", core.QuotaWindow{Name: core.WindowFiveHour},
			false, WindowView{Name: "five_hour", Caption: "Session 5 h", Level: Absent, Value: "--", Reset: "donnée absente", ResetInS: -1}},
		{"reset passé", core.QuotaWindow{Name: core.WindowSevenDay, Known: true, Used: 0.4, ResetAt: now.Add(-time.Minute)},
			false, WindowView{Name: "seven_day", Caption: "7 jours", Level: Expired, Value: "--", Reset: "reset atteint", ResetInS: -1}},
		{"62 %, reset dans 1 h 30", core.QuotaWindow{Name: core.WindowFiveHour, Known: true, Used: 0.62, ResetAt: now.Add(90*time.Minute + 30*time.Second)},
			false, WindowView{Name: "five_hour", Caption: "Session 5 h", Level: Normal, Percent: 62, Arc: 62, Value: "62 %", Reset: "reset dans 1 h 30", ResetInS: 5430}},
		{"reset inconnu", core.QuotaWindow{Name: core.WindowFiveHour, Known: true, Used: 0.81},
			false, WindowView{Name: "five_hour", Caption: "Session 5 h", Level: Warning, Percent: 81, Arc: 81, Value: "81 %", Reset: "reset inconnu", ResetInS: -1}},
		{"dépassement : anneau plein", core.QuotaWindow{Name: core.WindowMonth, Known: true, Used: 1.2, Count: 7200, Limit: 6000, ResetAt: now.Add(72 * time.Hour)},
			false, WindowView{Name: "month", Caption: "Crédits du mois", Level: Critical, Percent: 120, Arc: 100, Value: "120 %", Reset: "reset dans 3 j", ResetInS: 259200, Count: "7 200 / 6 000"}},
		{"ancienne : valeur gardée", core.QuotaWindow{Name: core.WindowMonth, Known: true, Used: 0.3952, Count: 2371, Limit: 6000},
			true, WindowView{Name: "month", Caption: "Crédits du mois", Level: Stale, Percent: 40, Arc: 40, Value: "40 %", Reset: "reset inconnu", ResetInS: -1, Count: "2 371 / 6 000"}},
	} {
		if got := Window(c.w, c.stale, now); got != c.want {
			t.Errorf("%s :\n%+v\nattendu\n%+v", c.name, got, c.want)
		}
	}
}

func TestStatusTexts(t *testing.T) {
	for _, c := range []struct {
		provider      string
		status        core.QuotaStatus
		title, detail string
	}{
		{"claude", core.QuotaOK, "", ""},
		{"claude", core.QuotaTokenExpired, "Jeton expiré", "Lance claude dans un terminal"},
		{"copilot", core.QuotaTokenExpired, "Quotas indisponibles", "Voir Agent Beacon sur le PC"},
		{"claude", core.QuotaAuthRefused, "Accès Claude refusé", "Reconnecte Claude Code"},
		{"copilot", core.QuotaAuthRefused, "Accès Copilot refusé", "Reconnecte opencode"},
		{"claude", core.QuotaNoCredentials, "Claude Code introuvable", "Connecte-toi à Claude Code"},
		{"copilot", core.QuotaNoCredentials, "Copilot introuvable", "Connecte-toi dans opencode"},
		{"claude", core.QuotaKeychainDenied, "Trousseau refusé", "Autorise agent-beacon sur le Mac"},
		{"copilot", core.QuotaKeychainDenied, "Quotas indisponibles", "Voir Agent Beacon sur le PC"},
		{"claude", core.QuotaDisabled, "Désactivé", "Voir Agent Beacon sur le PC"},
		{"claude", core.QuotaUnavailable, "Quotas indisponibles", "Voir Agent Beacon sur le PC"},
		{"claude", "inconnu", "Quotas indisponibles", "Voir Agent Beacon sur le PC"},
	} {
		title, detail := StatusTexts(c.provider, c.status)
		if title != c.title || detail != c.detail {
			t.Errorf("%s %s : %q / %q", c.provider, c.status, title, detail)
		}
	}
}

func TestQuotaRefresh(t *testing.T) {
	fresh, old := now.Add(-5*time.Minute), now.Add(-25*time.Minute)
	for _, c := range []struct {
		name     string
		q        core.Quota
		want     string
		stale    bool
		age, nxt int
	}{
		{"rien de connu", core.Quota{}, "", false, -1, -1},
		{"prochaine mesure", core.Quota{MeasuredAt: fresh, NextAt: now.Add(7 * time.Minute)}, "Maj : 7 min", false, 300, 420},
		{"mesure en cours", core.Quota{MeasuredAt: fresh, NextAt: now.Add(-time.Second)}, "Maj : en cours", false, 300, 0},
		{"20 min tout juste : pas ancienne", core.Quota{MeasuredAt: now.Add(-StaleAfter)}, "", false, 1200, -1},
		{"ancienne, prochaine connue", core.Quota{MeasuredAt: old, NextAt: now.Add(3 * time.Minute)}, "il y a 25 min · Maj : 3 min", true, 1500, 180},
		{"ancienne, en cours", core.Quota{MeasuredAt: old, NextAt: now}, "il y a 25 min · Maj : en cours", true, 1500, 0},
		{"ancienne seule", core.Quota{MeasuredAt: old}, "mesuré il y a 25 min", true, 1500, -1},
	} {
		c.q.Status = core.QuotaOK
		v := Quota("claude", &c.q, now)
		if v.Refresh != c.want || v.Stale != c.stale || v.AgeS != c.age || v.NextInS != c.nxt {
			t.Errorf("%s : %q stale=%v âge=%d prochaine=%d", c.name, v.Refresh, v.Stale, v.AgeS, v.NextInS)
		}
	}
}

func TestQuotaView(t *testing.T) {
	if v := Quota("claude", nil, now); v.Title != "En attente de données" || v.Name != "Claude" || len(v.Windows) != 0 {
		t.Errorf("sans mesure : %+v", v)
	}
	q := core.Quota{Provider: "claude", Status: core.QuotaAuthRefused, Windows: []core.QuotaWindow{{Name: core.WindowFiveHour, Known: true, Used: 0.5}}}
	if v := Quota("claude", &q, now); v.Title != "Accès Claude refusé" || len(v.Windows) != 0 {
		t.Errorf("illisible : valeurs montrées : %+v", v)
	}
	q = core.Quota{Provider: "claude", Status: core.QuotaOK, Test: true, MeasuredAt: now.Add(-30 * time.Minute), Windows: []core.QuotaWindow{
		{Name: core.WindowFiveHour, Known: true, Used: 0.97}, {Name: core.WindowSevenDay},
	}}
	v := Quota("claude", &q, now)
	if !v.Test || !v.Stale || len(v.Windows) != 2 || v.Windows[0].Level != Stale || v.Windows[1].Level != Absent {
		t.Errorf("ancienne : %+v", v)
	}

	// Jeton de Claude expiré : la dernière mesure reste, avec l'avertissement
	// et son âge seul (plus de « Maj : ») ; périmée au-delà du seuil.
	q = core.Quota{Provider: "claude", Status: core.QuotaTokenExpired, MeasuredAt: now.Add(-17 * time.Minute), NextAt: now.Add(time.Minute),
		Windows: []core.QuotaWindow{{Name: core.WindowFiveHour, Known: true, Used: 0.29}}}
	v = Quota("claude", &q, now)
	if v.Title != "" || v.Detail != "Jeton expiré · lance claude" || v.Refresh != "il y a 17 min" || v.Stale ||
		len(v.Windows) != 1 || v.Windows[0].Level != Normal || v.Windows[0].Value != "29 %" {
		t.Errorf("jeton expiré, mesure gardée : %+v", v)
	}
	q.MeasuredAt = now.Add(-25 * time.Minute)
	if v = Quota("claude", &q, now); !v.Stale || v.Windows[0].Level != Stale || v.Refresh != "il y a 25 min" {
		t.Errorf("jeton expiré, mesure périmée : %+v", v)
	}
	q = core.Quota{Provider: "claude", Status: core.QuotaTokenExpired}
	if v = Quota("claude", &q, now); v.Title != "Jeton expiré" || v.Detail != "Lance claude dans un terminal" || len(v.Windows) != 0 {
		t.Errorf("jeton expiré sans mesure : %+v", v)
	}
	q = core.Quota{Provider: "copilot", Status: core.QuotaTokenExpired, Windows: []core.QuotaWindow{{Name: core.WindowMonth, Known: true, Used: 0.5}}}
	if v = Quota("copilot", &q, now); v.Title != "Quotas indisponibles" || len(v.Windows) != 0 {
		t.Errorf("Copilot, statut inattendu : valeurs montrées : %+v", v)
	}
}

func TestSinceText(t *testing.T) {
	for _, c := range []struct {
		waiting bool
		d       time.Duration
		want    string
	}{
		{true, 0, "à l'instant"},
		{false, 59 * time.Second, "à l'instant"},
		{true, 3 * time.Minute, "depuis 3 min"},
		{false, 5 * time.Minute, "il y a 5 min"},
		{false, 2*time.Hour + 7*time.Minute, "il y a 2 h 07"},
	} {
		if got := SinceText(c.waiting, c.d); got != c.want {
			t.Errorf("SinceText(%v, %v) = %q", c.waiting, c.d, got)
		}
	}
}

func TestLabels(t *testing.T) {
	for _, c := range []struct {
		s     core.Session
		label string
		name  string
	}{
		{core.Session{Tool: "claude-code", Origin: "Desktop", Project: "beacon", Title: "Lance S10"}, "Claude · Desktop", "beacon · Lance S10"},
		{core.Session{Tool: "claude-code", Origin: "Autonome", Project: "beacon"}, "Claude · Autonome", "beacon"},
		{core.Session{Tool: "claude-code", Title: "Sans projet"}, "Claude", "Sans projet"},
		{core.Session{Tool: "opencode"}, "opencode", ""},
		{core.Session{Origin: "Terminal"}, "Terminal", ""},
		{core.Session{Tool: "autre", Origin: "x"}, "autre · x", ""},
	} {
		if got := OriginLabel(c.s); got != c.label {
			t.Errorf("OriginLabel(%+v) = %q", c.s, got)
		}
		if got := SessionName(c.s); got != c.name {
			t.Errorf("SessionName(%+v) = %q", c.s, got)
		}
	}
	for st, want := range map[core.State]string{core.Running: "Travaille", core.Waiting: "Attend une réponse", core.Done: "Au repos", core.Failed: "En échec"} {
		if got := StateLabel(st); got != want {
			t.Errorf("StateLabel(%s) = %q", st, got)
		}
	}
	for k, want := range map[core.NoticeKind]string{core.NoticePermission: "Autorisation demandée", core.NoticeQuestion: "Question posée", core.NoticeFailed: "Échec", core.NoticeDone: "Terminé"} {
		if got := NoticeTitle(k); got != want {
			t.Errorf("NoticeTitle(%s) = %q", k, got)
		}
	}
	if ContextText(0, -1) != "" || ContextText(84846, -1) != "84 846 tokens" {
		t.Error("ContextText")
	}
}

func TestAgentsAndBadge(t *testing.T) {
	sessions := []core.Session{
		{Provider: "claude", State: core.Running},
		{Provider: "claude", State: core.Waiting},
		{Provider: "claude", State: core.Done},   // au repos : pas compté
		{Provider: "claude", State: core.Failed}, // fini : pas compté
		{Provider: "copilot", State: core.Running},
		{Provider: "", State: core.Running}, // sans fournisseur : aucun
	}
	got := Agents(sessions)
	if got["claude"] != 2 || got["copilot"] != 1 || len(got) != 2 {
		t.Errorf("Agents : %v", got)
	}
	for n, want := range map[int]string{0: "", -1: "", 1: "1", 99: "99", 100: "99+"} {
		if b := Badge(n); b != want {
			t.Errorf("Badge(%d) = %q", n, b)
		}
	}
	for n, want := range map[int]string{0: "", 1: "", 2: "+1", 5: "+4"} {
		if m := More(n); m != want {
			t.Errorf("More(%d) = %q", n, m)
		}
	}
}

func TestBuild(t *testing.T) {
	snap := core.Snapshot{
		Sessions: []core.Session{
			{ID: "c/s1", Tool: "claude-code", Origin: "Desktop", Provider: "claude", Project: "beacon", Title: "S10", State: core.Waiting, Started: now.Add(-65 * time.Minute)},
			{ID: "c/s2", Tool: "claude-code", Origin: "Terminal", Provider: "claude", Project: "essai", State: core.Done},
		},
		Requests: []core.Request{
			{ID: "c/r1", SessionID: "c/s1", Kind: core.Permission, Text: "ls", Created: now.Add(-3 * time.Minute), Deadline: now.Add(90*time.Second + time.Millisecond)},
			{ID: "c/r2", SessionID: "c/inconnue", Kind: core.Question, Text: "?", Created: now, Deadline: now.Add(-time.Second)},
		},
		Notifications: []core.Notification{
			{ID: "c/r1", Kind: core.NoticePermission, SessionID: "c/s1", RequestID: "c/r1", Since: now.Add(-3 * time.Minute)},
			{ID: "c/r2", Kind: core.NoticeQuestion, SessionID: "c/inconnue", RequestID: "c/r2", Since: now, Dismissed: true},
			{ID: "c/s2#1", Kind: core.NoticeDone, SessionID: "c/s2", Since: now.Add(-5 * time.Minute)},
		},
	}
	a := Build(snap, now, nil)
	if len(a.Sessions) != 2 || a.Sessions[0].Duration != "1 h 05" || a.Sessions[0].StateLabel != "Attend une réponse" || a.Sessions[1].DurationS != -1 {
		t.Errorf("sessions : %+v", a.Sessions)
	}
	r := a.Requests
	if r[0].Title != "Autorisation demandée" || r[0].Session != "beacon · S10" || r[0].Label != "Claude · Desktop" || r[0].SinceText != "depuis 3 min" || r[0].RemainingS != 91 {
		t.Errorf("demande : %+v", r[0])
	}
	if r[1].Title != "Question posée" || r[1].Session != "c/inconnue" || r[1].RemainingS != 0 {
		t.Errorf("demande d'une session inconnue : %+v", r[1])
	}
	var ids []string
	for _, n := range a.Notices {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []string{"c/r1", "c/s2#1"}) || a.More != "+1" || len(a.Dismissed) != 1 || a.Dismissed[0].ID != "c/r2" {
		t.Errorf("notifications : %v, plus %q, acquittées %+v", ids, a.More, a.Dismissed)
	}
	if n := a.Notices[1]; n.Title != "Terminé" || n.SinceText != "il y a 5 min" || n.Provider != "claude" || n.Label != "Claude · Terminal" {
		t.Errorf("fin : %+v", n)
	}
	if a.Agents["claude"] != 1 {
		t.Errorf("agents : %v", a.Agents)
	}
}

func TestIsStaleUsesQuotaThreshold(t *testing.T) {
	for _, c := range []struct {
		name string
		q    core.Quota
		want bool
	}{
		{"30 min, seuil par défaut 20 min", core.Quota{MeasuredAt: now.Add(-30 * time.Minute)}, true},
		{"30 min, seuil du quota 1 h", core.Quota{MeasuredAt: now.Add(-30 * time.Minute), StaleAfterS: 3600}, false},
		{"61 min, seuil du quota 1 h", core.Quota{MeasuredAt: now.Add(-61 * time.Minute), StaleAfterS: 3600}, true},
		{"19 min, seuil par défaut (0)", core.Quota{MeasuredAt: now.Add(-19 * time.Minute), StaleAfterS: 0}, false},
	} {
		if got := IsStale(c.q, now); got != c.want {
			t.Errorf("%s : IsStale = %v, veut %v", c.name, got, c.want)
		}
	}
}

func TestRecent(t *testing.T) {
	for _, c := range []struct {
		name     string
		state    core.State
		activity time.Duration // avant now ; -1 : activité inconnue
		updated  time.Duration
		want     bool
	}{
		{"en cours, récente", core.Running, time.Minute, time.Minute, false},
		{"attend", core.Waiting, time.Minute, time.Minute, false},
		{"finie il y a 9 min 59 s", core.Done, 9*time.Minute + 59*time.Second, time.Minute, true},
		{"finie il y a 10 min", core.Done, 10 * time.Minute, time.Minute, false},
		{"en échec il y a 1 min", core.Failed, time.Minute, time.Minute, true},
		{"activité inconnue, mise à jour il y a 2 min", core.Done, -1, 2 * time.Minute, true},
		{"activité inconnue, mise à jour il y a 1 h", core.Done, -1, time.Hour, false},
	} {
		s := core.Session{State: c.state, Updated: now.Add(-c.updated)}
		if c.activity >= 0 {
			s.Activity = now.Add(-c.activity)
		}
		if got := Recent(s, now); got != c.want {
			t.Errorf("%s : Recent = %v, attendu %v", c.name, got, c.want)
		}
	}
}
