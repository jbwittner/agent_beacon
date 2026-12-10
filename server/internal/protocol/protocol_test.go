package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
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

// helloExample : un exemple de hello, lu par Decode.
func helloExample(t *testing.T, name string) Hello {
	t.Helper()
	m, err := Decode(compact(t, readExample(t, name)))
	if err != nil {
		t.Fatalf("%s : %v", name, err)
	}
	return m.(Hello)
}

// defaults : les réglages d'une fiche neuve pour ce hello (tout ce qu'il
// propose coché), ceux des exemples d'instantanés.
func defaults(h Hello) Settings {
	s := Settings{Sections: map[Section]bool{}, MaxBytes: h.Limit(), CanReply: h.CanReply, Sounds: h.Sounds}
	for _, sec := range Offered(h) {
		s.Sections[sec] = true
	}
	return s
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
			if !slices.Equal(h.Sections, v.(*Hello).Sections) || h.MaxBytes != v.(*Hello).MaxBytes {
				t.Errorf("%s : Decode a changé l'exemple : %+v", name, h)
			}
		}
	}
	round, panel := helloExample(t, "hello-round-s3.json"), helloExample(t, "hello-crowpanel-p4.json")
	if round.Model != ModelRound || round.CanReply || !slices.Equal(round.Sections, []Section{SectionQuotas, SectionAgents, SectionNotifications, SectionRequests, SectionSessions}) {
		t.Errorf("rond : %+v", round)
	}
	// Depuis S32 le CrowPanel n'annonce plus quota_history (plus de courbes).
	if panel.Model != ModelCrowPanel || !panel.CanReply || !slices.Equal(panel.Sections, []Section{SectionQuotas, SectionAgents, SectionTools, SectionNotifications, SectionRequests, SectionSessions, SectionSessionFocus}) {
		t.Errorf("CrowPanel : %+v", panel)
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
		Server:         "2.0.0",
		Now:            now,
		ContextWindows: map[string]int{"claude-": 200000},
		Samples: func(provider string, from time.Time) []display.Sample {
			if provider != "claude" {
				return nil
			}
			return []display.Sample{
				{At: now.Add(-20 * time.Hour), Used: map[string]float64{"five_hour": 0.05, "seven_day": 0.70}},
				{At: now.Add(-3 * time.Hour), Used: map[string]float64{"five_hour": 0.40, "seven_day": 0.80}},
				{At: now.Add(-3 * time.Minute), Used: map[string]float64{"five_hour": 0.62, "seven_day": 0.834}},
			}
		},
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

// Les exemples d'instantanés sont exactement ce que le serveur produit pour
// les fiches neuves des deux exemples de hello.
func TestSnapshotExamples(t *testing.T) {
	round, panel := defaults(helloExample(t, "hello-round-s3.json")), defaults(helloExample(t, "hello-crowpanel-p4.json"))
	cases := []struct {
		name string
		in   Input
		s    Settings
	}{
		{"snapshot-round-s3.json", fixture(), round},
		{"snapshot-crowpanel-p4.json", fixture(), panel},
		{"snapshot-empty.json", Input{Server: "2.0.0", Now: now}, panel},
		{"snapshot-focus.json", focusFixture(), focusPanel(panel)},
	}
	for _, c := range cases {
		snap := Preview(c.in, c.s)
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
			t.Errorf("%s : diffère du serveur (go test ./internal/protocol -update pour le réécrire)\n%s", c.name, got)
		}
		strict(t, c.name, want, &Snapshot{})
	}
}

// Chaque exemple est vérifié par un test et cité dans protocol/README.md.
func TestExamplesListed(t *testing.T) {
	tested := []string{
		"hello-round-s3.json", "hello-crowpanel-p4.json", "decision-allow.json", "decision-deny.json", "dismiss.json", "ping.json",
		"result-ok.json", "result-paused.json", "error-protocol.json",
		"focus.json", "focus-close.json", "snapshot-focus.json",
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
		{`{"type":"hello","id":"a","model":"round-s3","firmware":"1"}`, ErrInvalid},
		{`{"type":"hello","protocol":1,"id":"a","firmware":"1"}`, ErrInvalid},
		{`{"type":"hello","protocol":1,"id":"a","model":"x"}`, ErrInvalid},
		{`{"type":"hello","protocol":1,"model":"x","firmware":"1"}`, ErrInvalid},
		{`{"type":"hello","protocol":"1"}`, ErrUnreadable},
		{`{"type":"hello","protocol":1,"id":"a","model":"x","firmware":"1","sections":"quotas"}`, ErrUnreadable},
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

// Le hello : identifiant contrôlé, taille maximale ramenée, rubriques
// inconnues ou réservées au serveur ignorées.
func TestDecodeHello(t *testing.T) {
	hello := func(fields string) (Hello, error) {
		m, err := Decode([]byte(`{"type":"hello","protocol":1,"model":"round-s3","firmware":"2.0.0"` + fields + `}`))
		if err != nil {
			return Hello{}, err
		}
		return m.(Hello), nil
	}
	h, err := hello(`,"id":"rond-3c84a1f0","can_reply":true,"sounds":true,"sections":["quotas","agents"],"max_bytes":32768,"plus":1`)
	if err != nil {
		t.Fatal(err)
	}
	want := Hello{Type: TypeHello, Protocol: 1, ID: "rond-3c84a1f0", Model: "round-s3", Firmware: "2.0.0", CanReply: true, Sounds: true, Sections: []Section{SectionQuotas, SectionAgents}, MaxBytes: 32768}
	if !slices.Equal(h.Sections, want.Sections) || h.ID != want.ID || h.MaxBytes != want.MaxBytes || !h.CanReply || !h.Sounds || h.Model != want.Model || h.Firmware != want.Firmware {
		t.Errorf("hello : %+v", h)
	}
	for _, id := range []string{``, `""`, `"` + strings.Repeat("a", 65) + `"`, `"a/b"`, `"a b"`, `"é"`, `"a:b"`} {
		field := ""
		if id != "" {
			field = `,"id":` + id
		}
		if _, err := hello(field); !errors.Is(err, ErrInvalid) {
			t.Errorf("id %s : %v, attendu ErrInvalid", id, err)
		}
	}
	if _, err := hello(`,"id":"` + strings.Repeat("a", 64) + `"`); err != nil {
		t.Errorf("id de 64 caractères : %v", err)
	}
	if _, err := hello(`,"id":"A-z_0.9"`); err != nil {
		t.Errorf("id A-z_0.9 : %v", err)
	}
	for _, c := range []struct {
		field string
		want  int
	}{{`,"max_bytes":100`, MinMaxBytes}, {`,"max_bytes":1000000`, MaxMaxBytes}, {``, DefaultMaxBytes}, {`,"max_bytes":-5`, MinMaxBytes}, {`,"max_bytes":8000`, 8000}} {
		h, err := hello(`,"id":"x"` + c.field)
		if err != nil || h.MaxBytes != c.want || h.Limit() != c.want {
			t.Errorf("max_bytes %q : %d (%v), attendu %d", c.field, h.MaxBytes, err, c.want)
		}
	}
	if (Hello{MaxBytes: 100}).Limit() != MinMaxBytes || (Hello{}).Limit() != DefaultMaxBytes || (Hello{MaxBytes: 1 << 30}).Limit() != MaxMaxBytes {
		t.Error("Limit ne ramène pas")
	}
	h, err = hello(`,"id":"x","sections":["quotas","grille-pain","session_details","sessions","quotas"]`)
	if err != nil || !slices.Equal(h.Sections, []Section{SectionQuotas, SectionSessions}) {
		t.Errorf("rubriques : %v (%v)", h.Sections, err)
	}
	h, err = hello(`,"id":"x"`)
	if err != nil || h.Sections == nil || len(h.Sections) != 0 {
		t.Errorf("sans rubriques : %#v (%v)", h.Sections, err)
	}
}

// Rubriques proposables : les annoncées connues, plus session_details pour
// un écran qui montre des sessions, des demandes ou des notifications.
func TestOffered(t *testing.T) {
	cases := []struct {
		in   []Section
		want []Section
	}{
		{nil, []Section{}},
		{[]Section{SectionQuotas}, []Section{SectionQuotas}},
		{[]Section{SectionAgents, SectionQuotas}, []Section{SectionQuotas, SectionAgents}},
		{[]Section{SectionQuotas, SectionNotifications}, []Section{SectionQuotas, SectionNotifications, SectionSessionDetails}},
		{[]Section{SectionRequests}, []Section{SectionRequests, SectionSessionDetails}},
		{[]Section{SectionSessions, "inconnue", SectionSessionDetails}, []Section{SectionSessions, SectionSessionDetails}},
		{Catalog[:len(Catalog)-1], Catalog},
	}
	for _, c := range cases {
		if got := Offered(Hello{Sections: c.in}); !slices.Equal(got, c.want) {
			t.Errorf("Offered(%v) = %v, attendu %v", c.in, got, c.want)
		}
	}
	if Catalog[len(Catalog)-1] != SectionSessionDetails || Catalog[len(Catalog)-2] != SectionSessionFocus || len(Catalog) != 9 {
		t.Errorf("catalogue : %v", Catalog)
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
		in   string
		max  int
		want string
	}{
		{"  bonjour  ", 10, "bonjour"},
		{"a\nb\t\tc", 10, "a b c"},
		{"Menu 🍔 été", 20, "Menu 🍔 été"},
		{"abcdefghij", 10, "abcdefghij"},
		{"abcdefghijk", 10, "abcdefghi…"},
		{"abcd efghijk", 6, "abcd…"},
		{"ééééééééééé", 5, "éééé…"},
		{"\x7f\u0085x", 5, "x"},
		{"abc", 1, "…"},
		{"abc", 0, ""},
	}
	for _, c := range cases {
		if got := Fit(c.in, c.max); got != c.want {
			t.Errorf("Fit(%q, %d) = %q, attendu %q", c.in, c.max, got, c.want)
		}
	}
}

// AllSettings : tout le catalogue, 16 Kio, réponses et sons.
func TestAllSettings(t *testing.T) {
	s := AllSettings()
	if s.MaxBytes != DefaultMaxBytes || !s.CanReply || !s.Sounds || len(s.Sections) != len(Catalog) {
		t.Fatalf("AllSettings : %+v", s)
	}
	for _, sec := range Catalog {
		if !s.Sections[sec] {
			t.Errorf("%s non coché", sec)
		}
	}
}

// Rien ne sonne à la connexion ; une notification apparue ensuite sonne
// une fois, la plus urgente si plusieurs.
func TestSound(t *testing.T) {
	in := fixture()
	st := NewStream(AllSettings())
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
	// Sans sons annoncés, ou sans la rubrique notifications : jamais de son.
	for name, mod := range map[string]func(*Settings){
		"sans sons":          func(s *Settings) { s.Sounds = false },
		"sans notifications": func(s *Settings) { delete(s.Sections, SectionNotifications) },
	} {
		s := AllSettings()
		mod(&s)
		silent := NewStream(s)
		silent.Next(fixture())
		if got := silent.Next(in); got.Sound != "" {
			t.Errorf("%s : %q", name, got.Sound)
		}
	}
}

// Last : le dernier instantané envoyé sur la liaison.
func TestStreamLast(t *testing.T) {
	st := NewStream(AllSettings())
	if last := st.Last(); last.Seq != 0 || len(last.Requests) != 0 {
		t.Fatalf("avant le premier : %+v", last)
	}
	first := st.Next(fixture())
	if got := st.Last(); got.Seq != 1 || len(got.Requests) != 2 || got.Requests[0].ID != first.Requests[0].ID {
		t.Errorf("après le premier : %+v", got)
	}
	in := fixture()
	in.Core.Requests = in.Core.Requests[1:]
	st.Next(in)
	if got := st.Last(); got.Seq != 2 || len(got.Requests) != 1 || got.Requests[0].ID != "opencode/frm_5" {
		t.Errorf("après le second : %+v", got)
	}
	// Les réglages passés à NewStream ne sont plus lus ensuite.
	s := AllSettings()
	st = NewStream(s)
	delete(s.Sections, SectionRequests)
	if got := st.Next(fixture()); len(got.Requests) != 2 {
		t.Errorf("réglages partagés avec l'appelant : %d demandes", len(got.Requests))
	}
}

// Une rubrique non envoyée garde ses listes vides et ses compteurs à 0 ;
// sans session_details, les champs de détail sont vides.
func TestStreamSections(t *testing.T) {
	only := func(secs ...Section) Settings {
		s := Settings{Sections: map[Section]bool{}, CanReply: true, Sounds: true}
		for _, sec := range secs {
			s.Sections[sec] = true
		}
		return s
	}
	none := Preview(fixture(), only())
	if none.Type != TypeSnapshot || none.Seq != 1 || none.Server != "2.0.0" {
		t.Errorf("en-tête : %+v", none)
	}
	if none.Quotas == nil || len(none.Quotas) != 0 || len(none.Agents) != 0 || len(none.Sessions) != 0 || len(none.Requests) != 0 || len(none.Notifications) != 0 ||
		none.SessionsMore != 0 || none.RequestsMore != 0 || none.NotificationsMore != 0 || none.More != "" || none.Sound != "" {
		t.Errorf("aucune rubrique : %+v", none)
	}
	data, _ := Encode(none)
	if bytes.Contains(data, []byte("null")) {
		t.Errorf("null envoyé : %s", data)
	}

	q := Preview(fixture(), only(SectionQuotas))
	if len(q.Quotas) != 2 || len(q.Agents) != 0 || len(q.Notifications) != 0 {
		t.Errorf("quotas seuls : %+v", q)
	}
	a := Preview(fixture(), only(SectionAgents))
	if len(a.Quotas) != 0 || len(a.Agents) != 2 || a.Agents[0].Count != 2 {
		t.Errorf("agents seuls : %+v", a)
	}
	n := Preview(fixture(), only(SectionNotifications))
	if len(n.Notifications) != 3 || n.More != "+2" || len(n.Requests) != 0 || len(n.Sessions) != 0 {
		t.Errorf("notifications seules : %+v", n)
	}

	// Sans détails : rien qui nomme le projet ou la session.
	bare := Preview(fixture(), only(SectionSessions, SectionRequests, SectionNotifications))
	if len(bare.Sessions) != 4 || len(bare.Requests) != 2 || len(bare.Notifications) != 3 {
		t.Fatalf("sans détails : %+v", bare)
	}
	for _, s := range bare.Sessions {
		if s.Project != "" || s.Title != "" || s.Name != "" || s.Model != "" || s.Branch != "" || s.Context != "" {
			t.Errorf("session %s avec détails : %+v", s.ID, s)
		}
		if s.ID == "" || s.Tool == "" || s.Label == "" || s.StateLabel == "" || s.Duration == "" {
			t.Errorf("session %s sans l'essentiel : %+v", s.ID, s)
		}
	}
	for _, r := range bare.Requests {
		if r.Session != "" || r.Project != "" {
			t.Errorf("demande %s avec détails : %+v", r.ID, r)
		}
		if r.Text == "" || r.Label == "" {
			t.Errorf("demande %s sans l'essentiel : %+v", r.ID, r)
		}
	}
	for _, x := range bare.Notifications {
		if x.Session != "" || x.Project != "" {
			t.Errorf("notification %s avec détails : %+v", x.ID, x)
		}
	}
	full := Preview(fixture(), only(SectionSessions, SectionRequests, SectionNotifications, SectionSessionDetails))
	if s := full.Sessions[0]; s.Project != "agent_beacon" || s.Name == "" || s.Model == "" || s.Branch != "main" || s.Context == "" {
		t.Errorf("avec détails : %+v", s)
	}
	if r := full.Requests[0]; r.Session == "" || r.Project != "agent_beacon" {
		t.Errorf("demande avec détails : %+v", r)
	}
	if x := full.Notifications[0]; x.Session == "" || x.Project != "agent_beacon" {
		t.Errorf("notification avec détails : %+v", x)
	}
}

// Les réponses ne vont qu'à un afficheur qui sait répondre, pour une
// permission ; ordre des sessions ; acquittées absentes.
func TestStreamReplies(t *testing.T) {
	panel := Preview(fixture(), AllSettings())
	if got := panel.Requests[0].Answers; len(got) != 2 {
		t.Errorf("réponses %v", got)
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
	s := AllSettings()
	s.CanReply = false
	if got := Preview(fixture(), s).Requests[0].Answers; got == nil || len(got) != 0 {
		t.Errorf("sans boutons : réponses %#v", got)
	}
	in := fixture()
	in.Core.Notifications[0].Dismissed = true
	if got := Preview(in, AllSettings()); len(got.Notifications) != 2 || got.Notifications[0].Kind != core.NoticeQuestion {
		t.Errorf("acquittée envoyée : %+v", got.Notifications)
	}
}

// crowd : 100 sessions (moitié au repos), 8 demandes à commande de 400
// caractères, une notification par demande et par fin.
func crowd() Input {
	in := fixture()
	in.Core.Sessions, in.Core.Requests, in.Core.Notifications = nil, nil, nil
	for i := range 100 {
		state := core.Running
		switch {
		case i%2 == 1:
			state = core.Done
		case i%10 == 0:
			state = core.Waiting
		}
		in.Core.Sessions = append(in.Core.Sessions, core.Session{
			ID: fmt.Sprintf("claude-code/s%03d", i), Tool: "claude-code", Origin: "Terminal", Provider: "claude", Project: "projet", Title: fmt.Sprintf("Session %d", i),
			Model: "claude-opus-5-5", Branch: "main", State: state, ContextTokens: 1000 + i, Started: now.Add(-time.Duration(200-i) * time.Minute),
		})
	}
	for i := range 8 {
		sid := fmt.Sprintf("claude-code/s%03d", i*10)
		rid := fmt.Sprintf("claude-code/r%d", i)
		in.Core.Requests = append(in.Core.Requests, core.Request{
			ID: rid, SessionID: sid, Source: "claude-code", Kind: core.Permission, Text: strings.Repeat(fmt.Sprint(i), 400), Description: "Décrire",
			Answers: []core.Answer{core.AllowOnce, core.Deny}, Created: now.Add(-time.Duration(60-i) * time.Second), Deadline: now.Add(time.Minute),
		})
		in.Core.Notifications = append(in.Core.Notifications, core.Notification{ID: rid, Seq: uint64(1000 + i), Kind: core.NoticePermission, SessionID: sid, RequestID: rid, Since: now.Add(-time.Duration(60-i) * time.Second)})
	}
	for i := 1; i < 30; i += 2 {
		sid := fmt.Sprintf("claude-code/s%03d", i)
		in.Core.Notifications = append(in.Core.Notifications, core.Notification{ID: sid + "#1", Seq: uint64(2000 + i), Kind: core.NoticeDone, SessionID: sid, Since: now.Add(-time.Hour)})
	}
	return in
}

func encodedLen(t *testing.T, snap Snapshot) int {
	t.Helper()
	data, err := Encode(snap)
	if err != nil {
		t.Fatal(err)
	}
	return len(data)
}

// La taille maximale n'est jamais dépassée ; on retire d'abord les sessions
// au repos, puis les actives, puis les demandes, puis les notifications, les
// plus anciennes (les moins prioritaires) d'abord ; quotas, agents et
// première notification restent.
func TestStreamMaxBytes(t *testing.T) {
	in := crowd()
	full := Preview(in, Settings{Sections: AllSettings().Sections, MaxBytes: MaxMaxBytes, CanReply: true, Sounds: true})
	if full.SessionsMore+full.RequestsMore+full.NotificationsMore != 0 || len(full.Sessions) != 100 || len(full.Notifications) != 23 {
		t.Fatalf("à 256 Kio, rien ne devrait être retiré : %d sessions (+%d) %d notifications (+%d)", len(full.Sessions), full.SessionsMore, len(full.Notifications), full.NotificationsMore)
	}
	sizes := []int{MinMaxBytes, 6000, 8192, 12000, 16384, 24000, 32768, 40000, 48000}
	stages := map[string]bool{}
	for _, max := range sizes {
		s := AllSettings()
		s.MaxBytes = max
		snap := Preview(in, s)
		if n := encodedLen(t, snap); n > max {
			t.Fatalf("%d : %d octets", max, n)
		}
		name := fmt.Sprintf("%d octets", max)
		if len(snap.Sessions)+snap.SessionsMore != 100 || len(snap.Requests)+snap.RequestsMore != 8 || len(snap.Notifications)+snap.NotificationsMore != 23 {
			t.Errorf("%s : compteurs faux : %d+%d %d+%d %d+%d", name, len(snap.Sessions), snap.SessionsMore, len(snap.Requests), snap.RequestsMore, len(snap.Notifications), snap.NotificationsMore)
		}
		if len(snap.Quotas) != 2 || len(snap.Quotas[0].Windows) != 2 || len(snap.Agents) != 2 || snap.Agents[0].Count != 50 {
			t.Errorf("%s : quotas ou agents retirés", name)
		}
		if len(snap.Notifications) == 0 || snap.Notifications[0].ID != full.Notifications[0].ID || snap.More != "+22" {
			t.Errorf("%s : première notification perdue (%d, %q)", name, len(snap.Notifications), snap.More)
		}
		// Ordre de retrait.
		if snap.RequestsMore > 0 && len(snap.Sessions) > 0 {
			t.Errorf("%s : demandes retirées avant les sessions", name)
		}
		if snap.NotificationsMore > 0 && len(snap.Requests) > 0 {
			t.Errorf("%s : notifications retirées avant les demandes", name)
		}
		kept := map[string]bool{}
		for _, x := range snap.Sessions {
			kept[x.ID] = true
		}
		resting := 0
		for _, x := range snap.Sessions {
			if x.State == core.Done {
				resting++
			}
		}
		if resting > 0 && len(snap.Sessions)-resting != 50 {
			t.Errorf("%s : sessions actives retirées avant celles au repos", name)
		}
		// Les plus anciennes partent d'abord : ce qui reste de chaque sorte
		// est le plus récent.
		for i, x := range in.Core.Sessions {
			if kept[x.ID] {
				continue
			}
			for _, y := range in.Core.Sessions[:i] {
				if active(y.State) == active(x.State) && kept[y.ID] {
					t.Errorf("%s : %s retirée, %s plus ancienne gardée", name, x.ID, y.ID)
				}
			}
		}
		for i, r := range snap.Requests {
			if want := in.Core.Requests[snap.RequestsMore+i].ID; r.ID != want {
				t.Errorf("%s : demande %d = %s, attendu %s (les plus anciennes d'abord)", name, i, r.ID, want)
			}
		}
		for i, x := range snap.Notifications {
			if x.ID != full.Notifications[i].ID {
				t.Errorf("%s : notification %d = %s, attendu %s (les moins prioritaires d'abord)", name, i, x.ID, full.Notifications[i].ID)
			}
		}
		// Étape où la réduction s'arrête (chaque étape doit être atteinte par une taille).
		switch {
		case snap.NotificationsMore > 0:
			stages["notifications"] = true
		case snap.RequestsMore > 0:
			stages["demandes"] = true
		case snap.SessionsMore > 50:
			stages["actives"] = true
		case snap.SessionsMore > 0:
			stages["au repos"] = true
		}
		if len(snap.Requests) > 0 && snap.Requests[0].Text != full.Requests[snap.RequestsMore].Text {
			t.Errorf("%s : commande raccourcie alors que la demande tient", name)
		}
	}
	for _, stage := range []string{"notifications", "demandes", "actives", "au repos"} {
		if !stages[stage] {
			t.Errorf("aucune taille n'arrête la réduction aux %s : tailles à revoir", stage)
		}
	}
}

// Le plus petit retrait est choisi : une demande de plus ne tiendrait pas.
func TestStreamMaxBytesMinimal(t *testing.T) {
	in := crowd()
	for _, max := range []int{MinMaxBytes, 6000, 8192, 16384} {
		s := AllSettings()
		s.MaxBytes = max
		snap := Preview(in, s)
		// Remettre le dernier élément retiré dépasse.
		bigger := snap
		switch {
		case snap.NotificationsMore > 0:
			full := Preview(in, AllSettings())
			bigger.Notifications = full.Notifications[:len(snap.Notifications)+1]
			bigger.NotificationsMore--
		case snap.RequestsMore > 0:
			bigger.Requests = append([]Request{{ID: "x", Text: strings.Repeat("0", 400), Answers: []core.Answer{}}}, snap.Requests...)
			bigger.RequestsMore--
		default:
			continue
		}
		if encodedLen(t, bigger) <= max {
			t.Errorf("%d : un élément de plus tiendrait encore (%d octets)", max, encodedLen(t, bigger))
		}
	}
}

// Cas pathologique : ce qui reste toujours (quotas, agents, première
// notification, message) ne tient pas ; les textes sont raccourcis, la
// taille n'est jamais dépassée.
func TestStreamMaxBytesPathological(t *testing.T) {
	huge := strings.Repeat(`🍔"\`, 500)
	build := func(providers int) Input {
		in := crowd()
		in.Message, in.Server = huge, huge
		for i := range providers {
			p := fmt.Sprintf("fournisseur-%02d-%s", i, strings.Repeat("z", 30))
			in.Quotas = append(in.Quotas, core.Quota{Provider: p, Status: core.QuotaOK, MeasuredAt: now, Windows: []core.QuotaWindow{{Name: core.WindowFiveHour, Known: true, Used: 0.5, ResetAt: now.Add(time.Hour)}}})
		}
		in.Core.Sessions[0].Project, in.Core.Sessions[0].Title = huge, huge
		return in
	}
	in := build(4)
	s := AllSettings()
	s.MaxBytes = MinMaxBytes
	snap := Preview(in, s)
	if n := encodedLen(t, snap); n > MinMaxBytes {
		t.Fatalf("%d octets", n)
	}
	if len(snap.Quotas) != 6 || len(snap.Agents) != 6 || len(snap.Notifications) != 1 {
		t.Errorf("quotas %d, agents %d, notifications %d : textes à raccourcir avant de retirer", len(snap.Quotas), len(snap.Agents), len(snap.Notifications))
	}
	if len([]rune(snap.Message)) >= MaxMessage {
		t.Errorf("message non raccourci : %d caractères", len([]rune(snap.Message)))
	}
	if len(snap.Sessions)+snap.SessionsMore != 100 || snap.NotificationsMore != 22 {
		t.Errorf("compteurs : %d+%d, +%d", len(snap.Sessions), snap.SessionsMore, snap.NotificationsMore)
	}
	// Au-delà de tout : la taille tient quand même.
	for _, providers := range []int{30, 200} {
		snap := Preview(build(providers), s)
		if n := encodedLen(t, snap); n > MinMaxBytes {
			t.Errorf("%d fournisseurs : %d octets", providers, n)
		}
		data, _ := Encode(snap)
		if bytes.Contains(data, []byte("null")) {
			t.Errorf("%d fournisseurs : null envoyé", providers)
		}
	}
}

// Encode accepte jusqu'à MaxMaxBytes.
func TestEncodeLimit(t *testing.T) {
	if _, err := Encode(Error{Type: TypeError, Text: strings.Repeat("a", 100_000)}); err != nil {
		t.Errorf("100 000 octets : %v", err)
	}
	if _, err := Encode(Error{Type: TypeError, Text: strings.Repeat("a", MaxMaxBytes)}); !errors.Is(err, ErrTooLong) {
		t.Errorf("au-delà de MaxMaxBytes : %v", err)
	}
}

// active : la session travaille ou attend (pas au repos).
func active(s core.State) bool { return s == core.Running || s == core.Waiting }

// SetSettings : les rubriques changent sans recommencer la liaison (seq
// continue, rien ne sonne de nouveau) ; les réglages sont copiés.
func TestStreamSetSettings(t *testing.T) {
	st := NewStream(AllSettings())
	st.Next(fixture())
	s := AllSettings()
	delete(s.Sections, SectionRequests)
	s.MaxBytes = 1
	st.SetSettings(s)
	s.Sections[SectionRequests] = true
	got := st.Next(fixture())
	if got.Seq != 2 || len(got.Requests) != 0 || got.Sound != "" {
		t.Fatalf("après SetSettings : seq %d, %d demandes, son %q", got.Seq, len(got.Requests), got.Sound)
	}
	if data, _ := Encode(got); len(data) > MinMaxBytes {
		t.Errorf("taille non ramenée : %d octets", len(data))
	}
	if len(got.Sessions) == 0 {
		t.Errorf("sessions perdues")
	}
}

// ValidID : 1 à MaxID caractères parmi [A-Za-z0-9._-].
func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{
		"rond-3c84a1f0": true, "A.b_c-9": true, strings.Repeat("a", MaxID): true,
		"": false, strings.Repeat("a", MaxID+1): false, "a b": false, "é": false, "a/b": false,
	} {
		if got := ValidID(id); got != want {
			t.Errorf("ValidID(%q) = %v", id, got)
		}
	}
}

// La rubrique tools donne les onglets du CrowPanel ; décochée, la liste est
// vide (jamais absente). Les agents séparent qui travaille et qui attend.
func TestToolsRubrique(t *testing.T) {
	in := fixture()
	all := Preview(in, AllSettings())
	want := []Tool{
		{Tool: "claude-code", Name: "Claude Code", Providers: []string{"claude"}, Running: 1, Waiting: 1},
		{Tool: "opencode", Name: "opencode", Providers: []string{"copilot"}, Running: 1},
	}
	if !reflect.DeepEqual(all.Tools, want) {
		t.Fatalf("tools : %+v\nattendu %+v", all.Tools, want)
	}
	s := AllSettings()
	delete(s.Sections, SectionTools)
	if got := Preview(in, s).Tools; got == nil || len(got) != 0 {
		t.Errorf("rubrique décochée : %+v, attendu []", got)
	}
	activity := map[string]string{}
	for _, a := range all.Agents {
		if a.Count != a.Running+a.Waiting {
			t.Errorf("%s : count %d ≠ %d + %d", a.Provider, a.Count, a.Running, a.Waiting)
		}
		activity[a.Provider] = a.Activity
	}
	if activity["claude"] != "waiting" || activity["copilot"] != "running" {
		t.Errorf("activités : %v", activity)
	}
}

func TestQuotaHistoryContextClock(t *testing.T) {
	in := fixture()
	all := Preview(in, AllSettings())
	if all.ClockS != 36000 {
		t.Errorf("clock_s = %d, attendu 36000 (10:00:00)", all.ClockS)
	}
	five := all.Quotas[0].Windows[0]
	if five.Name != core.WindowFiveHour || len(five.History) != display.HistoryPoints {
		t.Fatalf("courbe 5 h : %+v", five)
	}
	if five.History[3] != 5 || five.History[17] != 40 || five.History[19] != 62 || five.History[0] != -1 {
		t.Errorf("courbe 5 h : %v", five.History)
	}
	if cop := all.Quotas[1].Windows[0]; len(cop.History) != display.HistoryPoints || slices.ContainsFunc(cop.History, func(v int) bool { return v != -1 }) {
		t.Errorf("courbe Copilot sans mesure : %v", cop.History)
	}
	pct := map[string]int{}
	for _, s := range all.Sessions {
		pct[s.ID] = s.ContextPercent
	}
	if pct["claude-code/sess-1"] != 42 || pct["opencode/ses_2"] != 6 || pct["claude-code/sess-3"] != -1 {
		t.Errorf("context_percent : %v", pct)
	}

	s := AllSettings()
	delete(s.Sections, SectionQuotaHistory)
	delete(s.Sections, SectionSessionDetails)
	bare := Preview(in, s)
	if h := bare.Quotas[0].Windows[0].History; h == nil || len(h) != 0 {
		t.Errorf("sans la rubrique : %v, attendu []", h)
	}
	if bare.Sessions[0].ContextPercent != -1 || bare.Sessions[0].Context != "" {
		t.Errorf("sans session_details : %+v", bare.Sessions[0])
	}
	in.Now = time.Time{}
	if got := Preview(in, s).ClockS; got != -1 {
		t.Errorf("heure inconnue : %d", got)
	}
}

// Trop gros même textes coupés : les courbes partent avant les onglets.
func TestSqueezeDropsHistoryFirst(t *testing.T) {
	snap := Preview(fixture(), AllSettings())
	noHist := snap
	noHist.Quotas = slices.Clone(snap.Quotas)
	for i := range noHist.Quotas {
		noHist.Quotas[i].Windows = slices.Clone(noHist.Quotas[i].Windows)
		for j := range noHist.Quotas[i].Windows {
			noHist.Quotas[i].Windows[j].History = []int{}
		}
	}
	data, _ := encode(shorten(noHist, 1))
	got := squeeze(snap, len(data))
	if len(got.Tools) != len(snap.Tools) || len(got.Quotas) != len(snap.Quotas) {
		t.Fatalf("onglets ou quotas retirés avant les courbes : %d outils, %d quotas", len(got.Tools), len(got.Quotas))
	}
	for _, q := range got.Quotas {
		for _, w := range q.Windows {
			if len(w.History) != 0 {
				t.Fatalf("courbe gardée : %v", w.History)
			}
		}
	}
}

func TestNoticeSessionID(t *testing.T) {
	all := Preview(fixture(), AllSettings())
	got := map[string]string{}
	for _, n := range all.Notifications {
		got[n.ID] = n.SessionID
	}
	if got["claude-code/sess-3#1796810400"] != "claude-code/sess-3" || got["claude-code/toolu_01ABCD"] != "claude-code/sess-1" {
		t.Errorf("session_id : %v", got)
	}
}

// Trop gros : les courbes partent avant toute session, demande ou
// notification (une demande ne disparaît jamais pour garder une courbe).
func TestReduceDropsHistoryBeforeRequests(t *testing.T) {
	in := fixture()
	s := AllSettings()
	delete(s.Sections, SectionQuotaHistory)
	bare := Preview(in, s)
	size := encodedLen(t, bare)
	if size < MinMaxBytes {
		t.Fatalf("fixture trop petite (%d octets) pour ce test", size)
	}
	s = AllSettings()
	s.MaxBytes = size
	got := Preview(in, s)
	if got.SessionsMore+got.RequestsMore+got.NotificationsMore != 0 {
		t.Errorf("retirés : %d sessions, %d demandes, %d notifications", got.SessionsMore, got.RequestsMore, got.NotificationsMore)
	}
	for _, q := range got.Quotas {
		for _, w := range q.Windows {
			if len(w.History) != 0 {
				t.Errorf("courbe gardée : %s %s", q.Provider, w.Name)
			}
		}
	}
	if len(got.Requests) > 0 && got.Requests[0].Text != bare.Requests[0].Text {
		t.Error("commande raccourcie")
	}
}
