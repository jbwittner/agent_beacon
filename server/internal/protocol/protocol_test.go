package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// update : go test ./internal/protocol -update réécrit les exemples
// d'instantanés (à relire avant de commiter : ils sont la spécification).
var update = flag.Bool("update", false, "réécrire les exemples d'instantanés")

// examples : protocol/examples à la racine du dépôt.
var examples = filepath.Join("..", "..", "..", "protocol", "examples")

func readExample(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(examples, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func compact(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// strict : data lu dans v sans champ inconnu, puis réencodé à l'identique.
func strict(t *testing.T, name string, data []byte, v any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s : %v", name, err)
	}
	out, err := Encode(v)
	if err != nil {
		t.Fatalf("%s : %v", name, err)
	}
	if got, want := bytes.TrimSpace(out), compact(t, data); !bytes.Equal(got, want) {
		t.Fatalf("%s : réencodé\n%s\nattendu\n%s", name, got, want)
	}
}

// Messages des afficheurs : chaque exemple est lu par Decode, et lu
// strictement (aucun champ que le serveur ignorerait).
func TestDisplayExamples(t *testing.T) {
	cases := map[string]any{
		"hello-round-s3.json":     &Hello{},
		"hello-crowpanel-p4.json": &Hello{},
		"decision-allow.json":     &Decision{},
		"decision-deny.json":      &Decision{},
		"dismiss.json":            &Dismiss{},
		"ping.json":               &Ping{},
	}
	for name, v := range cases {
		data := readExample(t, name)
		m, err := Decode(compact(t, data))
		if err != nil {
			t.Fatalf("%s : %v", name, err)
		}
		strict(t, name, data, v)
		if h, ok := m.(Hello); ok {
			if HelloError(h) != "" {
				t.Errorf("%s : refusé : %s", name, HelloError(h))
			}
			if h.Capabilities != Profiles[h.Model] {
				t.Errorf("%s : capacités %+v, profil %+v", name, h.Capabilities, Profiles[h.Model])
			}
		}
	}
}

// Messages du serveur : chaque exemple correspond exactement à son type.
func TestServerExamples(t *testing.T) {
	cases := map[string]any{
		"result-ok.json":      &Result{},
		"result-paused.json":  &Result{},
		"error-protocol.json": &Error{},
	}
	for name, v := range cases {
		strict(t, name, readExample(t, name), v)
	}
	var e Error
	json.Unmarshal(readExample(t, "error-protocol.json"), &e)
	if got := HelloError(Hello{Protocol: 2}); got != e.Text {
		t.Errorf("HelloError = %q, exemple %q", got, e.Text)
	}
	var r Result
	json.Unmarshal(readExample(t, "result-paused.json"), &r)
	if r.Text != ResultText(core.ErrPaused) {
		t.Errorf("result-paused : %q, ResultText %q", r.Text, ResultText(core.ErrPaused))
	}
}

var now = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

// fixture : un état du serveur qui montre tout ce que porte un instantané.
func fixture() Input {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	return Input{
		Server: "2.0.0",
		Now:    now,
		Quotas: []core.Quota{
			{Provider: "claude", Status: core.QuotaOK, MeasuredAt: ago(3 * time.Minute), NextAt: now.Add(7 * time.Minute), Test: true, Windows: []core.QuotaWindow{
				{Name: core.WindowFiveHour, Known: true, Used: 0.62, ResetAt: now.Add(90 * time.Minute)},
				{Name: core.WindowSevenDay, Known: true, Used: 0.834, ResetAt: now.Add(76 * time.Hour)},
			}},
			{Provider: "copilot", Status: core.QuotaOK, MeasuredAt: ago(time.Minute), NextAt: now.Add(time.Minute), Test: true, Windows: []core.QuotaWindow{
				{Name: core.WindowMonth, Known: true, Used: 0.395, ResetAt: now.Add(23 * 24 * time.Hour), Count: 2371, Limit: 6000},
			}},
		},
		Core: core.Snapshot{
			Sources: []core.SourceInfo{{Name: "claude-code", Capabilities: core.Capabilities{ReplyPermission: true}, Health: core.Health{State: core.OK}}},
			Sessions: []core.Session{
				{ID: "claude-code/sess-1", Source: "claude-code", Tool: "claude-code", Origin: "Desktop", Provider: "claude", Project: "agent_beacon", Title: "Protocole des afficheurs", Model: "claude-opus-5-5", Branch: "main", State: core.Waiting, ContextTokens: 84846, Started: ago(65 * time.Minute)},
				{ID: "opencode/ses_2", Source: "opencode", Tool: "opencode", Provider: "copilot", Project: "site-web", Title: "Menu burger 🍔 cassé", Model: "claude-haiku-5.5", Branch: "fix/menu", State: core.Running, ContextTokens: 12000, Started: ago(12 * time.Minute)},
				{ID: "claude-code/sess-3", Source: "claude-code", Tool: "claude-code", Origin: "Terminal", Provider: "claude", Project: "notes", Title: "Ranger les brouillons", Model: "claude-sonnet-5-5", State: core.Done, Started: ago(3 * time.Hour)},
				{ID: "claude-code/sess-4", Source: "claude-code", Tool: "claude-code", Origin: "Autonome", Provider: "claude", Autonomous: true, Project: "agent_beacon", Title: "Revue nocturne", Model: "claude-haiku-5-5", State: core.Running, Started: ago(2 * time.Minute)},
			},
			Requests: []core.Request{
				{ID: "claude-code/toolu_01ABCD", SessionID: "claude-code/sess-1", Source: "claude-code", Kind: core.Permission, Text: "go test ./... -run 'Snapshot|Hello'", Description: "Lancer les tests du protocole", Answers: []core.Answer{core.AllowOnce, core.Deny}, Created: ago(95 * time.Second), Deadline: now.Add(205 * time.Second)},
				{ID: "opencode/frm_5", SessionID: "opencode/ses_2", Source: "opencode", Kind: core.Question, Text: "Quel nom pour la branche ?\nfix/menu ou fix/burger", Created: ago(20 * time.Second), Deadline: now.Add(280 * time.Second)},
			},
			Notifications: []core.Notification{
				{ID: "claude-code/toolu_01ABCD", Seq: 1796810305, Kind: core.NoticePermission, Source: "claude-code", SessionID: "claude-code/sess-1", RequestID: "claude-code/toolu_01ABCD", Since: ago(95 * time.Second)},
				{ID: "opencode/frm_5", Seq: 1796810380, Kind: core.NoticeQuestion, Source: "opencode", SessionID: "opencode/ses_2", RequestID: "opencode/frm_5", Since: ago(20 * time.Second)},
				{ID: "claude-code/sess-3#1796810400", Seq: 1796810400, Kind: core.NoticeDone, Source: "claude-code", SessionID: "claude-code/sess-3", Since: ago(25 * time.Minute)},
			},
		},
	}
}

// Les exemples d'instantanés sont exactement ce que Build produit.
func TestSnapshotExamples(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		caps Capabilities
	}{
		{"snapshot-round-s3.json", fixture(), Profiles[ModelRound]},
		{"snapshot-crowpanel-p4.json", fixture(), Profiles[ModelCrowPanel]},
		{"snapshot-empty.json", Input{Server: "2.0.0", Now: now}, Profiles[ModelCrowPanel]},
	}
	for _, c := range cases {
		snap := Preview(c.in, c.caps)
		got, err := json.MarshalIndent(snap, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(bytes.ReplaceAll(got, []byte(`&`), []byte("&")), '\n')
		path := filepath.Join(examples, c.name)
		if *update {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want := readExample(t, c.name)
		if !bytes.Equal(compact(t, got), compact(t, want)) {
			t.Errorf("%s : diffère de Build (go test ./internal/protocol -update pour le réécrire)\n%s", c.name, got)
		}
		strict(t, c.name, want, &Snapshot{})
	}
}

// Chaque exemple est vérifié par un test et cité dans protocol/README.md.
func TestExamplesListed(t *testing.T) {
	tested := []string{
		"hello-round-s3.json", "hello-crowpanel-p4.json", "decision-allow.json", "decision-deny.json", "dismiss.json", "ping.json",
		"result-ok.json", "result-paused.json", "error-protocol.json",
		"snapshot-round-s3.json", "snapshot-crowpanel-p4.json", "snapshot-empty.json",
	}
	entries, err := os.ReadDir(examples)
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(filepath.Join(examples, "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !slices.Contains(tested, e.Name()) {
			t.Errorf("%s : aucun test ne le vérifie", e.Name())
		}
		if !strings.Contains(string(readme), "examples/"+e.Name()) {
			t.Errorf("%s : absent de protocol/README.md", e.Name())
		}
	}
}

func TestDecodeErrors(t *testing.T) {
	long := `{"type":"ping","x":"` + strings.Repeat("a", MaxInLine) + `"}`
	cases := []struct {
		line string
		want error
	}{
		{`pas du json`, ErrUnreadable},
		{`{}`, ErrInvalid},
		{`{"type":"bonjour"}`, ErrUnknownType},
		{long, ErrTooLong},
		{`{"type":"hello","model":"round-s3","firmware":"1","capabilities":{"charset":"utf-8"}}`, ErrInvalid},
		{`{"type":"hello","protocol":1,"firmware":"1","capabilities":{"charset":"utf-8"}}`, ErrInvalid},
		{`{"type":"hello","protocol":1,"model":"x","capabilities":{"charset":"utf-8"}}`, ErrInvalid},
		{`{"type":"hello","protocol":1,"model":"x","firmware":"1","capabilities":{"charset":"ascii"}}`, ErrInvalid},
		{`{"type":"hello","protocol":1,"model":"x","firmware":"1","capabilities":{"charset":"utf-8","max_sessions":-1}}`, ErrInvalid},
		{`{"type":"hello","protocol":"1"}`, ErrUnreadable},
		{`{"type":"decision","answer":"deny"}`, ErrInvalid},
		{`{"type":"decision","request_id":"a/b","answer":"allow_always"}`, ErrInvalid},
		{`{"type":"decision","request_id":"a/b"}`, ErrInvalid},
		{`{"type":"dismiss"}`, ErrInvalid},
	}
	for _, c := range cases {
		if _, err := Decode([]byte(c.line)); !errors.Is(err, c.want) {
			t.Errorf("Decode(%.60q) = %v, attendu %v", c.line, err, c.want)
		}
	}
	// Champs inconnus ignorés, saut de ligne accepté.
	m, err := Decode([]byte(`{"type":"decision","request_id":"a/b","answer":"deny","plus":1}` + "\r\n"))
	if err != nil || m.(Decision).RequestID != "a/b" {
		t.Errorf("Decode tolérant : %v %v", m, err)
	}
}

func TestHelloError(t *testing.T) {
	if HelloError(Hello{Protocol: Version}) != "" {
		t.Error("version courante refusée")
	}
	if HelloError(Hello{Protocol: Version + 1}) == "" {
		t.Error("version inconnue acceptée")
	}
}

func TestFit(t *testing.T) {
	cases := []struct {
		in, charset string
		max         int
		want        string
	}{
		{"  bonjour  ", CharsetUTF8, 10, "bonjour"},
		{"a\nb\t\tc", CharsetUTF8, 10, "a b c"},
		{"Menu 🍔 été", CharsetLatin1, 20, "Menu ? été"},
		{"Menu 🍔 été", CharsetUTF8, 20, "Menu 🍔 été"},
		{"abcdefghij", CharsetUTF8, 10, "abcdefghij"},
		{"abcdefghijk", CharsetUTF8, 10, "abcdefghi…"},
		{"abcdefghijk", CharsetLatin1, 10, "abcdefg..."},
		{"abcd efghijk", CharsetUTF8, 6, "abcd…"},
		{"ééééééééééé", CharsetUTF8, 5, "éééé…"},
		{"\x7f\u0085x", CharsetUTF8, 5, "x"},
	}
	for _, c := range cases {
		if got := Fit(c.in, c.max, c.charset); got != c.want {
			t.Errorf("Fit(%q, %d, %s) = %q, attendu %q", c.in, c.max, c.charset, got, c.want)
		}
	}
}

// Rien ne sonne à la connexion ; une notification apparue ensuite sonne
// une fois, la plus urgente si plusieurs.
func TestSound(t *testing.T) {
	in := fixture()
	st := NewStream(Profiles[ModelRound])
	first := st.Next(in)
	if first.Seq != 1 || first.Sound != "" {
		t.Fatalf("premier : seq %d, son %q", first.Seq, first.Sound)
	}
	for _, n := range first.Notifications {
		if n.New {
			t.Errorf("%s nouvelle à la connexion", n.ID)
		}
	}
	in.Core.Notifications = append(in.Core.Notifications,
		core.Notification{ID: "x/s#2", Seq: 1796810500, Kind: core.NoticeDone, SessionID: "x/s", Since: now},
		core.Notification{ID: "x/t#3", Seq: 1796810501, Kind: core.NoticeFailed, SessionID: "x/t", Since: now})
	second := st.Next(in)
	if second.Seq != 2 || second.Sound != string(core.NoticeFailed) {
		t.Fatalf("second : seq %d, son %q", second.Seq, second.Sound)
	}
	third := st.Next(in)
	if third.Sound != "" {
		t.Errorf("troisième : son %q (déjà sonné)", third.Sound)
	}
	// Sans sons annoncés : jamais de son, mais New reste.
	caps := Profiles[ModelRound]
	caps.Sounds = false
	silent := NewStream(caps)
	silent.Next(fixture())
	s := silent.Next(in)
	if s.Sound != "" {
		t.Errorf("sans sons : %q", s.Sound)
	}
}

// Les capacités coupent les listes ; les réponses ne vont qu'à un
// afficheur qui sait répondre, pour une permission.
func TestCapabilities(t *testing.T) {
	round := Preview(fixture(), Profiles[ModelRound])
	if len(round.Sessions) != 0 || round.SessionsMore != 4 || len(round.Requests) != 0 || round.RequestsMore != 2 {
		t.Errorf("rond : %d sessions (+%d), %d demandes (+%d)", len(round.Sessions), round.SessionsMore, len(round.Requests), round.RequestsMore)
	}
	if len(round.Notifications) != 3 || round.More != "+2" {
		t.Errorf("rond : %d notifications, more %q", len(round.Notifications), round.More)
	}
	panel := Preview(fixture(), Profiles[ModelCrowPanel])
	if got := panel.Requests[0].Answers; len(got) != 2 {
		t.Errorf("CrowPanel : réponses %v", got)
	}
	if got := panel.Requests[1].Answers; len(got) != 0 {
		t.Errorf("question : réponses %v", got)
	}
	ids := []string{}
	for _, s := range panel.Sessions {
		ids = append(ids, s.ID)
	}
	want := []string{"claude-code/sess-1", "opencode/ses_2", "claude-code/sess-4", "claude-code/sess-3"}
	if !slices.Equal(ids, want) {
		t.Errorf("ordre des sessions %v, attendu %v", ids, want)
	}
	caps := Profiles[ModelCrowPanel]
	caps.CanReply = false
	if got := Preview(fixture(), caps).Requests[0].Answers; len(got) != 0 {
		t.Errorf("sans boutons : réponses %v", got)
	}
	caps.MaxNotifications = 1
	one := Preview(fixture(), caps)
	if len(one.Notifications) != 1 || one.NotificationsMore != 2 || one.More != "+2" {
		t.Errorf("une notification : %d (+%d) %q", len(one.Notifications), one.NotificationsMore, one.More)
	}
	// Acquittée : absente de l'instantané.
	in := fixture()
	in.Core.Notifications[0].Dismissed = true
	if got := Preview(in, Profiles[ModelRound]); len(got.Notifications) != 2 || got.Notifications[0].Kind != core.NoticeQuestion {
		t.Errorf("acquittée envoyée : %+v", got.Notifications)
	}
	// Capacités au-delà des limites : ramenées.
	if st := NewStream(Capabilities{MaxSessions: 99, MaxRequests: 99, MaxNotifications: 99}); st.Caps.MaxSessions != CapSessions || st.Caps.MaxRequests != CapRequests || st.Caps.MaxNotifications != CapNotifications {
		t.Errorf("limites : %+v", st.Caps)
	}
}

// Le pire cas tient dans MaxLine : les éléments en trop sont comptés.
func TestSnapshotFits(t *testing.T) {
	huge := strings.Repeat(`🍔"\`, 500)
	in := Input{Now: now, Server: huge, Message: huge}
	for i := range 40 {
		id := strings.Repeat("x", 100) + string(rune('a'+i%26)) + strings.Repeat("y", i)
		sid := "s/" + id
		in.Core.Sessions = append(in.Core.Sessions, core.Session{ID: sid, Tool: huge, Origin: huge, Provider: "claude", Project: huge, Title: huge, Model: huge, Branch: huge, State: core.Running, ContextTokens: 1 << 30, Started: now})
		in.Core.Requests = append(in.Core.Requests, core.Request{ID: "r/" + id, SessionID: sid, Kind: core.Permission, Text: huge, Description: huge, Answers: []core.Answer{core.AllowOnce, core.Deny}, Created: now, Deadline: now})
		in.Core.Notifications = append(in.Core.Notifications, core.Notification{ID: "r/" + id, Seq: uint64(i), Kind: core.NoticePermission, SessionID: sid, RequestID: "r/" + id, Since: now})
	}
	snap := Preview(in, Capabilities{CanReply: true, MaxSessions: 99, MaxRequests: 99, MaxNotifications: 99, Sounds: true, Charset: CharsetUTF8})
	data, err := Encode(snap)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > MaxLine {
		t.Fatalf("%d octets", len(data))
	}
	if total := len(snap.Sessions) + snap.SessionsMore; total != 40 {
		t.Errorf("sessions : %d + %d", len(snap.Sessions), snap.SessionsMore)
	}
	if total := len(snap.Requests) + snap.RequestsMore; total != 40 {
		t.Errorf("demandes : %d + %d", len(snap.Requests), snap.RequestsMore)
	}
	if total := len(snap.Notifications) + snap.NotificationsMore; total != 40 {
		t.Errorf("notifications : %d + %d", len(snap.Notifications), snap.NotificationsMore)
	}
	if len(snap.Notifications) == 0 {
		t.Error("plus aucune notification : la réduction retire trop")
	}
}
