package protocol

import (
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

// Instantané de l'exemple de docs/protocole.md, mesuré à t0.
func example() *quota.Snapshot {
	return &quota.Snapshot{
		Provider:   "claude",
		AcquiredAt: t0,
		FiveHour:   &quota.Window{Used: 0.62, ResetsAt: t0.Add(5400 * time.Second)},
		SevenDay:   &quota.Window{Used: 0.35, ResetsAt: t0.Add(302400 * time.Second)},
	}
}

func message(t *testing.T, s *quota.Snapshot, now time.Time) (string, State) {
	t.Helper()
	provider := quota.Claude
	if s != nil {
		provider = s.Provider
	}
	line, state, _ := Message(provider, s, now, 5*time.Minute, time.Time{}, Extra{})
	return line, state
}

func TestMatchesProtocolExample(t *testing.T) {
	line, state, _ := Message(quota.Claude, example(), t0, 5*time.Minute, t0.Add(10*time.Minute), Extra{})
	want := `{"quota":{"provider":"claude","test":false,"age_s":0,"next_in_s":600,"five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}}}`
	if line != want || state != Fresh {
		t.Errorf("ligne :\n  %s\nattendu :\n  %s (état %v)", line, want, state)
	}
}

func TestNoSnapshotSendsHeartbeat(t *testing.T) {
	if line, state := message(t, nil, t0); line != `{"provider":"claude"}` || state != NoData {
		t.Errorf("sans instantané : %q (%v), attendu un battement (aucune donnée)", line, state)
	}
}

func TestNoSnapshotAnnouncesNextMeasure(t *testing.T) {
	line, state, _ := Message(quota.Claude, nil, t0, time.Hour, t0.Add(14*time.Minute+500*time.Millisecond), Extra{})
	if line != `{"provider":"claude","next_in_s":840}` || state != NoData {
		t.Errorf("sans instantané, mesure prévue : %q (%v)", line, state)
	}
	// Mesure due (requête en cours) : 0, jamais négatif.
	if line, _, _ = Message(quota.Claude, nil, t0, time.Hour, t0.Add(-time.Second), Extra{}); line != `{"provider":"claude","next_in_s":0}` {
		t.Errorf("échéance passée : %q", line)
	}
}

func TestUnknownStaysDistinctFromMeasured(t *testing.T) {
	s := example()
	s.SevenDay = nil                  // fenêtre inconnue
	s.FiveHour.ResetsAt = time.Time{} // reset inconnu
	line, _ := message(t, s, t0)
	want := `{"quota":{"provider":"claude","test":false,"age_s":0,"five_hour":{"used":0.62},"seven_day":null}}`
	if line != want {
		t.Errorf("ligne :\n  %s\nattendu :\n  %s", line, want)
	}
}

func TestZeroIsSentAsMeasuredZero(t *testing.T) {
	s := example()
	s.FiveHour.Used = 0
	if line, _ := message(t, s, t0); !strings.Contains(line, `"five_hour":{"used":0,`) {
		t.Errorf("un 0 mesuré doit partir comme 0 : %s", line)
	}
}

func TestValuesAreNotAltered(t *testing.T) {
	for used, want := range map[float64]string{
		0: "0", 0.005: "0.005", 0.62: "0.62", 0.795: "0.795", 1: "1", 1.08: "1.08", 12.5: "12.5",
	} {
		s := example()
		s.FiveHour.Used = used
		line, _ := message(t, s, t0)
		if !strings.Contains(line, `"five_hour":{"used":`+want+`,`) {
			t.Errorf("used=%v : %s, attendu used %s", used, line, want)
		}
	}
}

func TestRetransmissionDoesNotRefresh(t *testing.T) {
	// 10 min plus tard (limite 1 h) : même valeur, reset décompté depuis la mesure.
	line, _, _ := Message(quota.Claude, example(), t0.Add(10*time.Minute), time.Hour, time.Time{}, Extra{})
	if !strings.Contains(line, `"five_hour":{"used":0.62,"reset_in_s":4800}`) {
		t.Errorf("reset_in_s doit décroître avec le temps : %s", line)
	}
	if !strings.Contains(line, `"seven_day":{"used":0.35,"reset_in_s":301800}`) {
		t.Errorf("reset_in_s 7 jours : %s", line)
	}
}

func TestStaleSnapshotIsSentAsAbsent(t *testing.T) {
	maxAge := 5 * time.Minute
	if _, state, _ := Message(quota.Claude, example(), t0.Add(maxAge), maxAge, time.Time{}, Extra{}); state != Fresh {
		t.Errorf("à la limite exacte, encore à jour : %v", state)
	}
	s := example()
	s.Test = true
	line, state, _ := Message(quota.Claude, s, t0.Add(maxAge+time.Second), maxAge, time.Time{}, Extra{})
	want := `{"quota":{"provider":"claude","test":true,"five_hour":null,"seven_day":null}}`
	if line != want || state != Stale {
		t.Errorf("mesure périmée :\n  %s (%v)\nattendu :\n  %s (périmé)", line, state, want)
	}
}

func TestPassedResetIsZero(t *testing.T) {
	s := example()
	s.FiveHour.ResetsAt = t0.Add(-time.Minute)
	if line, _ := message(t, s, t0); !strings.Contains(line, `"five_hour":{"used":0.62,"reset_in_s":0}`) {
		t.Errorf("reset passé : %s", line)
	}
}

func TestResetRoundsDown(t *testing.T) {
	s := example()
	s.FiveHour.ResetsAt = t0.Add(90*time.Second + 900*time.Millisecond)
	if line, _ := message(t, s, t0); !strings.Contains(line, `"reset_in_s":90}`) {
		t.Errorf("arrondi vers le bas attendu : %s", line)
	}
}

func TestResetBeyondThirtyTwoDaysIsUnknown(t *testing.T) {
	s := example()
	s.SevenDay.ResetsAt = t0.Add(MaxResetIn + time.Second)
	line, _, notes := Message(quota.Claude, s, t0, time.Hour, time.Time{}, Extra{})
	if !strings.Contains(line, `"seven_day":{"used":0.35}`) || len(notes) != 1 {
		t.Errorf("reset trop lointain : %s, notes %v", line, notes)
	}
}

func TestTestFlagIsKept(t *testing.T) {
	s := example()
	s.Test = true
	if line, _ := message(t, s, t0); !strings.Contains(line, `"test":true`) {
		t.Errorf("test perdu : %s", line)
	}
}

func TestLineFitsTheBeacon(t *testing.T) {
	s := example()
	s.FiveHour.Used = 1.7976931348623157e308
	s.SevenDay.Used = 4.9406564584124654e-324
	line, _ := message(t, s, t0)
	if len(line) > MaxLineBytes {
		t.Errorf("%d octets, limite %d", len(line), MaxLineBytes)
	}
}

func TestUnavailableLine(t *testing.T) {
	want := `{"quota":{"provider":"claude","test":false,"status":"token_expired","five_hour":null,"seven_day":null}}`
	if got := UnavailableLine(quota.Claude, quota.TokenExpired, Extra{}, t0); got != want {
		t.Errorf("ligne %s\nattendu %s", got, want)
	}
}

func TestStatusAbsentFromMeasuredQuota(t *testing.T) {
	line, _, _ := Message(quota.Claude, &quota.Snapshot{Provider: "claude", AcquiredAt: t0}, t0, time.Minute, time.Time{}, Extra{})
	if strings.Contains(line, "status") {
		t.Errorf("status dans une mesure : %s", line)
	}
}

func TestAgeAndNextRefresh(t *testing.T) {
	now := t0.Add(25*time.Minute + 30*time.Second)
	line, _, _ := Message(quota.Claude, example(), now, time.Hour, now.Add(4*time.Minute+500*time.Millisecond), Extra{})
	if !strings.Contains(line, `"age_s":1530,"next_in_s":240,`) {
		t.Errorf("âge et prochaine mesure (arrondis vers le bas) : %s", line)
	}
	// Mesure en retard sur l'échéance (requête en cours) : 0, jamais négatif.
	line, _, _ = Message(quota.Claude, example(), now, time.Hour, now.Add(-time.Second), Extra{})
	if !strings.Contains(line, `"next_in_s":0,`) {
		t.Errorf("échéance passée : %s", line)
	}
	// Sans échéance (API de test) : pas de next_in_s.
	if line, _, _ = Message(quota.Claude, example(), now, time.Hour, time.Time{}, Extra{}); strings.Contains(line, "next_in_s") {
		t.Errorf("next_in_s sans échéance : %s", line)
	}
}

// --- Copilot ---------------------------------------------------------------------

func copilotExample() *quota.Snapshot {
	return &quota.Snapshot{
		Provider:   quota.Copilot,
		AcquiredAt: t0,
		Month:      &quota.Window{Used: 0.3952, ResetsAt: t0.Add(2073600 * time.Second), Count: &quota.Count{Used: 2371, Limit: 6000}},
	}
}

func TestCopilotMatchesProtocolExample(t *testing.T) {
	line, state, _ := Message(quota.Copilot, copilotExample(), t0, time.Hour, t0.Add(10*time.Minute), Extra{})
	want := `{"quota":{"provider":"copilot","test":false,"age_s":0,"next_in_s":600,"month":{"used":0.3952,"reset_in_s":2073600,"count":2371,"limit":6000}}}`
	if line != want || state != Fresh {
		t.Errorf("ligne :\n  %s\nattendu :\n  %s (état %v)", line, want, state)
	}
}

func TestCopilotWithoutCountOrWindow(t *testing.T) {
	s := copilotExample()
	s.Month.Count = nil
	if line, _ := message(t, s, t0); strings.Contains(line, "count") || strings.Contains(line, "limit") {
		t.Errorf("compteur inventé : %s", line)
	}
	s.Month = nil
	line, _, _ := Message(quota.Copilot, s, t0, time.Hour, time.Time{}, Extra{})
	if !strings.Contains(line, `"month":null`) || strings.Contains(line, "five_hour") {
		t.Errorf("fenêtre absente : %s", line)
	}
}

func TestCopilotStaleAndHeartbeat(t *testing.T) {
	line, state, _ := Message(quota.Copilot, copilotExample(), t0.Add(2*time.Hour), time.Hour, time.Time{}, Extra{})
	if line != `{"quota":{"provider":"copilot","test":false,"month":null}}` || state != Stale {
		t.Errorf("périmé : %s (%v)", line, state)
	}
	if line, _, _ := Message(quota.Copilot, nil, t0, time.Hour, t0.Add(5*time.Minute), Extra{}); line != `{"provider":"copilot","next_in_s":300}` {
		t.Errorf("battement : %s", line)
	}
}

func TestMonthlyResetUpTo32Days(t *testing.T) {
	s := copilotExample()
	s.Month.ResetsAt = t0.Add(31 * 24 * time.Hour)
	if line, _ := message(t, s, t0); !strings.Contains(line, `"reset_in_s":2678400`) {
		t.Errorf("31 jours refusés : %s", line)
	}
}

func TestCopilotUnavailableLine(t *testing.T) {
	want := `{"quota":{"provider":"copilot","test":false,"status":"no_credentials","month":null}}`
	if got := UnavailableLine(quota.Copilot, quota.NoCredentials, Extra{}, t0); got != want {
		t.Errorf("ligne %s\nattendu %s", got, want)
	}
}

func TestAgentsAtRootOfEveryLine(t *testing.T) {
	two, zero := 2, 0
	if line, _, _ := Message(quota.Claude, example(), t0, 5*time.Minute, time.Time{}, Extra{Agents: &two}); !strings.HasSuffix(line, `}},"agents":2}`) {
		t.Errorf("quota : %s", line)
	}
	// Zéro est un compte : il part, l'écran cache alors la pastille.
	if line, _, _ := Message(quota.Copilot, nil, t0, time.Hour, time.Time{}, Extra{Agents: &zero}); line != `{"provider":"copilot","agents":0}` {
		t.Errorf("battement : %s", line)
	}
	if line := UnavailableLine(quota.Claude, quota.TokenExpired, Extra{Agents: &two}, t0); line != `{"quota":{"provider":"claude","test":false,"status":"token_expired","five_hour":null,"seven_day":null},"agents":2}` {
		t.Errorf("indisponible : %s", line)
	}
	// Non compté : pas de clé.
	if line, _, _ := Message(quota.Claude, nil, t0, time.Hour, time.Time{}, Extra{}); strings.Contains(line, "agents") {
		t.Errorf("sans compte : %s", line)
	}
}
