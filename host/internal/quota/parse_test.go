package quota

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var receivedAt = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

func mustParse(t *testing.T, data string) (*Snapshot, []string) {
	t.Helper()
	snap, warnings, err := ParseTest([]byte(data), receivedAt)
	if err != nil {
		t.Fatalf("ParseTest : %v", err)
	}
	return snap, warnings
}

func TestKeepsValuesAndAbsoluteTimes(t *testing.T) {
	snap, warnings := mustParse(t, `{
		"provider": "claude",
		"acquired_at": "2026-10-08T14:00:00+02:00",
		"five_hour": {"used": 0.62, "resets_at": "2026-10-08T15:30:00+02:00"},
		"seven_day": {"used": 1.08, "resets_at": "2026-10-11T08:00:00Z"}
	}`)
	if len(warnings) != 0 {
		t.Errorf("avertissements inattendus : %v", warnings)
	}
	if !snap.AcquiredAt.Equal(receivedAt) { // 14:00+02:00 = 12:00Z
		t.Errorf("acquired_at = %v, attendu %v", snap.AcquiredAt, receivedAt)
	}
	if snap.FiveHour.Used != 0.62 || snap.SevenDay.Used != 1.08 {
		t.Errorf("valeurs altérées : %v / %v", snap.FiveHour.Used, snap.SevenDay.Used)
	}
	if want := time.Date(2026, 10, 8, 13, 30, 0, 0, time.UTC); !snap.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("reset 5 h = %v, attendu %v", snap.FiveHour.ResetsAt, want)
	}
}

func TestAlwaysTestData(t *testing.T) {
	snap, warnings := mustParse(t, `{"provider":"claude"}`)
	if !snap.Test || len(warnings) != 0 {
		t.Errorf("sans test : Test=%v, avertissements %v", snap.Test, warnings)
	}
	// Une fixture ne peut pas se faire passer pour du réel.
	snap, warnings = mustParse(t, `{"provider":"claude","test":false}`)
	if !snap.Test || len(warnings) != 1 {
		t.Errorf("test: false : Test=%v, avertissements %v", snap.Test, warnings)
	}
}

func TestDatedAtReceptionByDefault(t *testing.T) {
	snap, _ := mustParse(t, `{"provider":"claude","five_hour":{"used":0.4,"reset_in_s":3600}}`)
	if !snap.AcquiredAt.Equal(receivedAt) {
		t.Errorf("acquired_at = %v, attendu la réception %v", snap.AcquiredAt, receivedAt)
	}
	if want := receivedAt.Add(time.Hour); !snap.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("reset_in_s doit partir de l'acquisition : %v, attendu %v", snap.FiveHour.ResetsAt, want)
	}
}

func TestGivenAcquisitionTimeIsKept(t *testing.T) {
	// Permet d'essayer une mesure périmée.
	snap, _ := mustParse(t, `{"provider":"claude","acquired_at":"2020-01-01T00:00:00Z",
		"five_hour":{"used":0.4,"reset_in_s":60}}`)
	if snap.AcquiredAt.Year() != 2020 {
		t.Errorf("acquired_at ignoré : %v", snap.AcquiredAt)
	}
	if want := time.Date(2020, 1, 1, 0, 1, 0, 0, time.UTC); !snap.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("reset_in_s relatif à acquired_at : %v, attendu %v", snap.FiveHour.ResetsAt, want)
	}
}

func TestMissingWindowsAreAbsentWithoutWarning(t *testing.T) {
	snap, warnings := mustParse(t, `{"provider":"claude","five_hour": null}`)
	if snap.FiveHour != nil || snap.SevenDay != nil {
		t.Errorf("fenêtres absentes attendues : %+v %+v", snap.FiveHour, snap.SevenDay)
	}
	if len(warnings) != 0 {
		t.Errorf("une fenêtre inconnue n'est pas une erreur : %v", warnings)
	}
}

func TestInvalidWindowBecomesAbsentOthersKept(t *testing.T) {
	cases := map[string]string{
		"used négatif":       `{"used": -0.1}`,
		"used texte":         `{"used": "0.5"}`,
		"sans used":          `{"resets_at": "2026-10-08T15:00:00Z"}`,
		"pas un objet":       `0.5`,
		"used null explicit": `{"used": null}`,
	}
	for name, window := range cases {
		t.Run(name, func(t *testing.T) {
			snap, warnings := mustParse(t, `{"provider":"claude",
				"five_hour": `+window+`, "seven_day": {"used": 0.35}}`)
			if snap.FiveHour != nil {
				t.Errorf("fenêtre invalide gardée : %+v", snap.FiveHour)
			}
			if snap.SevenDay == nil || snap.SevenDay.Used != 0.35 {
				t.Errorf("l'autre fenêtre doit rester : %+v", snap.SevenDay)
			}
			if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "five_hour") {
				t.Errorf("un avertissement five_hour attendu : %v", warnings)
			}
		})
	}
}

func TestInvalidResetKeepsValue(t *testing.T) {
	for name, window := range map[string]string{
		"resets_at illisible": `{"used": 0.5, "resets_at": "demain"}`,
		"reset_in_s négatif":  `{"used": 0.5, "reset_in_s": -3}`,
	} {
		t.Run(name, func(t *testing.T) {
			snap, warnings := mustParse(t, `{"provider":"claude","five_hour": `+window+`}`)
			if snap.FiveHour == nil || snap.FiveHour.Used != 0.5 || snap.FiveHour.ResetKnown() {
				t.Errorf("valeur gardée, reset inconnu attendus : %+v", snap.FiveHour)
			}
			if len(warnings) != 1 {
				t.Errorf("un avertissement attendu : %v", warnings)
			}
		})
	}
}

func TestResetsAtWinsOverResetInS(t *testing.T) {
	snap, warnings := mustParse(t, `{"provider":"claude",
		"five_hour": {"used": 0.5, "resets_at": "2026-10-08T13:00:00Z", "reset_in_s": 60}}`)
	if want := receivedAt.Add(time.Hour); !snap.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("reset = %v, attendu resets_at %v", snap.FiveHour.ResetsAt, want)
	}
	if len(warnings) != 1 {
		t.Errorf("le doublon doit être signalé : %v", warnings)
	}
}

func TestUnusableSnapshots(t *testing.T) {
	for name, data := range map[string]string{
		"JSON illisible":    `{"provider":`,
		"sans fournisseur":  `{"five_hour":{"used":0.5}}`,
		"autre fournisseur": `{"provider":"openai"}`,
		"date illisible":    `{"provider":"claude","acquired_at":"hier"}`,
		"pas un objet":      `[1, 2]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ParseTest([]byte(data), receivedAt); err == nil {
				t.Error("erreur attendue")
			}
		})
	}
}

func TestMarshalUsesInputFormat(t *testing.T) {
	snap := &Snapshot{Provider: "claude", Test: true, AcquiredAt: receivedAt,
		FiveHour: &Window{Used: 0.62, ResetsAt: receivedAt.Add(time.Hour)},
		SevenDay: &Window{Used: 0.35}}
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"provider":"claude","test":true,"acquired_at":"2026-10-08T12:00:00Z",` +
		`"five_hour":{"used":0.62,"resets_at":"2026-10-08T13:00:00Z"},"seven_day":{"used":0.35}}`
	if string(data) != want {
		t.Errorf("JSON :\n  %s\nattendu :\n  %s", data, want)
	}
	// Relu tel quel : même instantané.
	back, _, err := ParseTest(data, time.Time{})
	if err != nil || !back.AcquiredAt.Equal(snap.AcquiredAt) || back.FiveHour.Used != 0.62 {
		t.Errorf("relecture : %+v, %v", back, err)
	}
}

func TestAgeNeverNegative(t *testing.T) {
	s := Snapshot{AcquiredAt: receivedAt}
	if got := s.Age(receivedAt.Add(-time.Minute)); got != 0 {
		t.Errorf("horloge du producteur en avance : âge %v, attendu 0", got)
	}
	if got := s.Age(receivedAt.Add(time.Minute)); got != time.Minute {
		t.Errorf("âge %v, attendu 1 min", got)
	}
}

func TestParseCopilotTestSnapshot(t *testing.T) {
	snap, warnings, err := ParseTest([]byte(`{"provider":"copilot","month":{"used":0.3952,"reset_in_s":60,"count":2371,"limit":6000},"five_hour":{"used":0.1}}`), receivedAt)
	if err != nil || snap.Provider != Copilot || !snap.Test || snap.Month == nil {
		t.Fatalf("%+v %v", snap, err)
	}
	if snap.Month.Count == nil || *snap.Month.Count != (Count{Used: 2371, Limit: 6000}) || !snap.Month.ResetsAt.Equal(receivedAt.Add(time.Minute)) {
		t.Errorf("mois %+v", snap.Month)
	}
	if snap.FiveHour != nil || len(warnings) != 1 {
		t.Errorf("fenêtre de Claude acceptée pour Copilot : %+v %v", snap.FiveHour, warnings)
	}
}

func TestInvalidCountKeepsTheValue(t *testing.T) {
	for _, window := range []string{`{"used":0.4,"count":10}`, `{"used":0.4,"count":10,"limit":0}`, `{"used":0.4,"count":-1,"limit":10}`, `{"used":0.4,"count":1.5,"limit":10}`} {
		snap, warnings, err := ParseTest([]byte(`{"provider":"copilot","month":`+window+`}`), receivedAt)
		if err != nil || snap.Month == nil || snap.Month.Count != nil || len(warnings) != 1 {
			t.Errorf("%s : %+v %v %v", window, snap.Month, warnings, err)
		}
	}
}
