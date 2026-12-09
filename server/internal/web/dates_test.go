package web

import (
	"testing"
	"time"
)

func TestStamp(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local) // mercredi
	cases := []struct {
		t    time.Time
		text string
	}{
		{now.Add(-30 * time.Minute), "09:30:00"},
		{time.Date(2026, 12, 9, 0, 0, 1, 0, time.Local), "00:00:01"},
		{time.Date(2026, 12, 8, 22, 31, 14, 0, time.Local), "hier 22:31"},
		{time.Date(2026, 12, 6, 22, 31, 14, 0, time.Local), "dim. 22:31"},
		{time.Date(2026, 12, 1, 8, 5, 0, 0, time.Local), "1 déc. 08:05"},
		{time.Date(2025, 12, 31, 23, 0, 0, 0, time.Local), "31 déc. 2025"},
	}
	for _, c := range cases {
		if got := stamp(c.t, now); got.Text != c.text || got.Unix != c.t.UnixMilli() {
			t.Errorf("%v : %q, attendu %q", c.t, got.Text, c.text)
		}
	}
	if got := stamp(time.Date(2026, 12, 8, 22, 31, 14, 0, time.Local), now).Full; got != "mardi 8 décembre 2026 à 22:31:14" {
		t.Errorf("Full = %q", got)
	}
	if (stamp(time.Time{}, now) != when{}) {
		t.Error("date inconnue non vide")
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{30 * time.Second: "à l'instant", 3 * time.Minute: "il y a 3 min", 52 * time.Hour: "il y a 2 j 4 h"} {
		if got := ago(now.Add(-d), now); got != want {
			t.Errorf("%v : %q, attendu %q", d, got, want)
		}
	}
	if ago(time.Time{}, now) != "" {
		t.Error("date inconnue")
	}
}
