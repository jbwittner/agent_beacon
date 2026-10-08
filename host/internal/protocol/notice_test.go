package protocol

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

func exampleNotices() []Notice {
	return []Notice{
		{Kind: NoticePermission, Project: "agent_beacon", Session: "agent-beacon-97", Since: t0.Add(-185 * time.Second), Seq: 1791464230},
		{Kind: NoticeDone, Project: "site-vitrine", Since: t0.Add(-20 * time.Second), Seq: 1791464100},
	}
}

func TestNoticeEventsMatchProtocolExample(t *testing.T) {
	one := 1
	line, _, _ := Message(quota.Claude, example(), t0, time.Hour, time.Time{}, Extra{Agents: &one, Notices: exampleNotices(), Cleared: []uint32{1791464001}})
	want := `"agents":1,"notif":[{"kind":"permission","project":"agent_beacon","session":"agent-beacon-97","since_s":185,"seq":1791464230},` +
		`{"kind":"done","project":"site-vitrine","since_s":20,"seq":1791464100}],"notif_clear":[1791464001]}`
	if !strings.HasSuffix(line, want) {
		t.Errorf("ligne %s\nfin attendue %s", line, want)
	}
}

func TestNoticesOnEveryKindOfLine(t *testing.T) {
	n := []Notice{{Kind: NoticeDone, Since: t0, Seq: 7}}
	want := `"notif":[{"kind":"done","since_s":60,"seq":7}]}`
	now := t0.Add(time.Minute)
	if line, _, _ := Message(quota.Copilot, nil, now, time.Hour, time.Time{}, Extra{Notices: n}); line != `{"provider":"copilot",`+want {
		t.Errorf("battement : %s", line)
	}
	if line := UnavailableLine(quota.Claude, quota.TokenExpired, Extra{Notices: n}, now); !strings.HasSuffix(line, `null},`+want) {
		t.Errorf("indisponible : %s", line)
	}
	// since_s recalculé à chaque envoi, jamais négatif.
	if line, _, _ := Message(quota.Copilot, nil, t0.Add(-time.Minute), time.Hour, time.Time{}, Extra{Notices: n}); !strings.Contains(line, `"since_s":0,`) {
		t.Errorf("début dans le futur : %s", line)
	}
	if line, _, _ := Message(quota.Copilot, nil, t0.Add(40*24*time.Hour), time.Hour, time.Time{}, Extra{Notices: n}); !strings.Contains(line, `"since_s":2764800,`) {
		t.Errorf("plus de 32 jours : %s", line)
	}
	// Aucune : pas de clé.
	if line, _, _ := Message(quota.Copilot, nil, now, time.Hour, time.Time{}, Extra{Notices: []Notice{}}); strings.Contains(line, "notif") {
		t.Errorf("liste vide : %s", line)
	}
}

func TestNoticesBoundedAndSeqNeverZero(t *testing.T) {
	var notices []Notice
	for i := range MaxNotices + 3 {
		notices = append(notices, Notice{Kind: NoticeQuestion, Since: t0, Seq: uint32(i)})
	}
	line, _, _ := Message(quota.Claude, nil, t0, time.Hour, time.Time{}, Extra{Notices: notices})
	if got := strings.Count(line, `"kind"`); got != MaxNotices {
		t.Errorf("%d notifications, attendu %d : %s", got, MaxNotices, line)
	}
	if !strings.Contains(line, `[{"kind":"question","since_s":0,"seq":1},{"kind":"question","since_s":0,"seq":1},`) {
		t.Errorf("seq 0 envoyé : %s", line)
	}
}

func TestDisplayable(t *testing.T) {
	cases := []struct {
		in    string
		limit int
		want  string
	}{
		{"agent_beacon", 40, "agent_beacon"},
		{"Café crème", 40, "Café crème"},
		{"Fix 🚀 déploiement", 40, "Fix ? déploiement"},
		{"ligne\nsuivante\t…", 40, "ligne?suivante??"},
		{"abcdé", 5, "abcd"}, // « é » fait 2 octets : pas coupé en deux
		{"abcdé", 6, "abcdé"},
	}
	for _, c := range cases {
		if got := Displayable(c.in, c.limit); got != c.want || !utf8.ValidString(got) {
			t.Errorf("Displayable(%q, %d) = %q, attendu %q", c.in, c.limit, got, c.want)
		}
	}
}

// longestCopilot : la plus longue ligne Copilot sans notification apparue
// (décimales longues, compteurs et échéances au maximum, levées au maximum).
func longestCopilot(notices []Notice) string {
	s := copilotExample()
	s.Month.Used = 0.39516666666666667
	s.Month.Count = &quota.Count{Used: 999999, Limit: 999999}
	agents := 999
	cleared := make([]uint32, MaxNoticeClears)
	for i := range cleared {
		cleared[i] = 4294967295
	}
	line, _, _ := Message(quota.Copilot, s, t0, time.Hour, t0.Add(32*24*time.Hour), Extra{Agents: &agents, Notices: notices, Cleared: cleared})
	return line
}

func TestLongestNoticesFitTheLine(t *testing.T) {
	// Textes Latin-1 au maximum (2 octets chacun) : tout part.
	var full []Notice
	for i := range MaxNotices {
		full = append(full, Notice{Kind: NoticePermission, Project: strings.Repeat("é", 20), Session: strings.Repeat("à", 30), Since: t0.Add(-40 * 24 * time.Hour), Seq: 4294967295 - uint32(i)})
	}
	line := longestCopilot(full)
	if len(line) > MaxLineBytes || strings.Count(line, strings.Repeat("é", 20)) != MaxNotices || strings.Count(line, strings.Repeat("à", 30)) != MaxNotices {
		t.Errorf("%d octets : %s", len(line), line)
	}

	// Caractères échappés en JSON : les dernières perdent leurs textes
	// d'abord ; toutes les notifications restent, la première entière.
	var escaped []Notice
	for i := range MaxNotices {
		escaped = append(escaped, Notice{Kind: NoticeQuestion, Project: strings.Repeat(`<`, 100), Session: strings.Repeat(`"`, 100), Since: t0, Seq: uint32(i + 1)})
	}
	line = longestCopilot(escaped)
	if len(line) > MaxLineBytes || strings.Count(line, `"kind"`) != MaxNotices {
		t.Errorf("%d octets : %s", len(line), line)
	}
	notif := strings.Split(line[strings.Index(line, `"notif":[`):], `{"kind"`)[1:]
	if !strings.Contains(notif[0], `"session"`) || !strings.Contains(notif[0], `"project"`) || strings.Contains(notif[MaxNotices-1], `"project"`) {
		t.Errorf("la première garde ses textes, pas la dernière : %s", line)
	}
}
