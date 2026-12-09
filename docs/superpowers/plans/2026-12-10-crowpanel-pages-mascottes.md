# CrowPanel : onglets, pages et mascottes (suite de S21) — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remplacer la page provisoire du simulateur CrowPanel par la vraie mise en page de S21 — onglets Tout / un par outil, page Tout, pages d'outil avec cartes, mascottes animées — avec ce que le serveur doit envoyer en plus pour qu'aucune règle ne soit recopiée dans le firmware.

**Architecture:** Le serveur calcule par outil et par fournisseur les compteurs « travaille / attend » (`internal/display`), les envoie dans une rubrique `tools` et dans `agents[]` (protocole v1, champs nouveaux), et `displays/common` les lit. Le code commun gagne une logique pure testée (pages, poses des mascottes) et un widget LVGL de mascotte partagé avec le futur rond. La mise en page CrowPanel (`displays/crowpanel-p4/ui/`) s'appuie dessus ; les captures du simulateur la valident, pilotées par un scénario qui sait maintenant « toucher » l'écran (`@touch`).

**Tech Stack:** Go 1.27 (serveur, sans dépendance), C++17 sans dépendance (`displays/common`), LVGL 9.5 + SDL2 (simulateur), make (`displays/sim.mk`).

**Spec:** [`docs/superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md`](../specs/2026-12-10-crowpanel-mise-en-page-design.md)

Hors de ce plan (S22) : détail d'une carte et Autoriser / Refuser, compte à rebours, alerte pulsée, bandeau de pause, colonne de notifications cliquable et Acquitter, réactions des mascottes à l'écran, économiseur, contexte en %, historique 24 h. Le rond : S24. Les poses « attend » et « fâché » sont pourtant codées et testées ici (Task 4), parce que la logique de pose est un seul morceau.

## Global Constraints

- Commentaires, textes d'interface et docs **en français** ; journaux série en ASCII ; aucun Python côté poste.
- Le serveur décide, l'afficheur dessine : niveaux, regroupements, compteurs, textes français viennent du serveur ; l'afficheur ne choisit que l'apparence (couleur selon `level`, pose de mascotte selon `activity` et `level`).
- Protocole v1 : champs nouveaux seulement, jamais renommés ; `Decode` reste tolérant ; chaque exemple de `protocol/examples/` est relu champ par champ par `displays/common` (un champ non lu fait échouer `./dev.sh test-common`).
- Rien n'est jamais autorisé implicitement (aucun bouton Autoriser dans ce plan).
- Couleurs (spec) : Claude `#D85A30` ; Copilot tête `#C875D1`, lunettes `#5AB6D7`, yeux `#63CF91` ; autre fournisseur `#8A94A6` ; mascotte inactive `#5A6170` ; orange (attend, warning) `#F5A623` ; rouge (critical) `#E5484D` ; vert (normal, travaille) `#4CAF7A` ; fond `#10141C` ; panneau `#1B2230` ; ligne `#222A3A` ; texte `#E8ECF2` ; texte discret `#8A94A6`.
- Mascottes (v1.4.0, `git show v1.4.0:firmware/src/ui/claude_logo.cpp` et `copilot_logo.cpp`) : Claude 16 × 5 pixels, images de 150 ms, marche en 4 phases, clignement à l'image 19 de chaque cycle de 20 ; Copilot 22 × 18 pixels, images de 100 ms, coup d'œil à gauche aux images 28–33 puis à droite 34–39 d'un cycle de 40, clignement à l'image 24 d'un cycle de 25.
- Une session au repos ou en échec ne compte jamais comme agent ; une session sans fournisseur ne compte pour aucun fournisseur.
- Après tout changement : `./dev.sh test` (Go + C++) ; après un changement d'affichage : `./dev.sh captures crowpanel-p4` sans erreur.
- Commits directs sur `main`, messages en français au format `type: résumé`, terminés par `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. **Outil qui disparaît pendant qu'on regarde sa page** (opencode désactivé dans les réglages) : l'écran revient sur Tout, sans plantage ni onglet fantôme — test `pager_page_retiree_revient_a_tout` (Task 4).
2. **Session sans fournisseur ou d'un fournisseur inconnu** (`openai`) : comptée dans son outil, pas dans `agents[]` des fournisseurs connus, pastille grise sur l'écran — tests `TestToolsFournisseurInconnu` (Task 1) et le cas `openai` du scénario de captures (Task 6).
3. **Snapshot ancien sans `tools`** (serveur pas encore mis à jour, ou fiche où la rubrique est décochée) : l'écran montre seulement l'onglet Tout — test `protocole_sans_tools_vide` (Task 2) et `pager_sans_outil_seulement_tout` (Task 4).
4. **Plus de cartes que la page n'en tient** (8 sessions Claude Code) : 6 cartes et « +2 », jamais de débordement hors écran — capture `claude-code-plein` (Task 6).
5. **Onglet touché pendant l'économie d'inactivité** : un toucher remet à zéro le retour à Tout (60 s) — test `pager_retour_a_tout_apres_inactivite` (Task 4).

---

### Task 1: Compteurs par outil et par fournisseur (`internal/display`)

**Files:**
- Create: `server/internal/display/tools.go`
- Test: `server/internal/display/tools_test.go`

**Interfaces:**
- Consumes: `core.Snapshot` (`Sources []SourceInfo` avec `Name`, `Health.State` ; `Sessions` avec `Tool`, `Provider`, `State`), `ProviderName(p string) string` (existant).
- Produces:
  - `type Counts struct{ Running, Waiting int }` et `func (c Counts) Activity() string` → `"waiting"` si `Waiting > 0`, sinon `"running"` si `Running > 0`, sinon `"idle"`.
  - `func ProviderCounts(sessions []core.Session) map[string]Counts` — sessions `running` / `waiting` seulement, fournisseur non vide.
  - `type ToolView struct{ Tool, Name string; Providers []string; Counts }`.
  - `func Tools(snap core.Snapshot) []ToolView` — un outil par `Tool` vu dans les sessions, plus chaque outil connu dont une source du même nom n'est pas `core.Stopped` ; ordre : `claude-code`, `opencode`, puis les autres par nom. `Name` : « Claude Code », « opencode », sinon l'identifiant. `Providers` : fournisseurs des sessions de l'outil (toutes, repos compris), ordre `claude`, `copilot`, puis les autres par nom ; si aucun, le fournisseur par défaut (`claude-code` → `claude`, `opencode` → `copilot`, autre → aucun, liste vide).
  - `func Via(tool, provider string) string` — `""` si `provider` est vide ou est le fournisseur par défaut de l'outil, sinon `"via " + ProviderName(provider)`.

- [ ] **Step 1: Write the failing tests** (tableau, comme `display_test.go`)

```go
func TestCountsActivity(t *testing.T) {
	cases := []struct{ c Counts; want string }{
		{Counts{}, "idle"}, {Counts{Running: 2}, "running"}, {Counts{Running: 1, Waiting: 1}, "waiting"},
	}
	for _, c := range cases { if got := c.c.Activity(); got != c.want { t.Errorf("%+v : %q, attendu %q", c.c, got, c.want) } }
}

func TestProviderCounts(t *testing.T) {
	got := ProviderCounts([]core.Session{
		{Provider: "claude", State: core.Running}, {Provider: "claude", State: core.Waiting},
		{Provider: "claude", State: core.Done}, {Provider: "copilot", State: core.Failed}, {Provider: "", State: core.Running},
	})
	want := map[string]Counts{"claude": {Running: 1, Waiting: 1}}
	if !maps.Equal(got, want) { t.Errorf("%v, attendu %v", got, want) }
}

func TestToolsOrdreEtDefauts(t *testing.T) {
	snap := core.Snapshot{
		Sources: []core.SourceInfo{{Name: "claude-code", Health: core.Health{State: core.OK}}, {Name: "opencode", Health: core.Health{State: core.Error}}, {Name: "demo", Health: core.Health{State: core.OK}}},
		Sessions: []core.Session{{Tool: "claude-code", Provider: "claude", State: core.Waiting}, {Tool: "claude-code", Provider: "claude", State: core.Done}},
	}
	got := Tools(snap)
	// claude-code (sessions), opencode (source en erreur mais pas arrêtée, fournisseur par défaut), pas de « demo ».
	want := []ToolView{
		{Tool: "claude-code", Name: "Claude Code", Providers: []string{"claude"}, Counts: Counts{Waiting: 1}},
		{Tool: "opencode", Name: "opencode", Providers: []string{"copilot"}},
	}
	if !reflect.DeepEqual(got, want) { t.Errorf("%+v\nattendu %+v", got, want) }
}

func TestToolsSourceArreteeSansSession(t *testing.T) {
	snap := core.Snapshot{Sources: []core.SourceInfo{{Name: "opencode", Health: core.Health{State: core.Stopped}}}}
	if got := Tools(snap); len(got) != 0 { t.Errorf("%+v, attendu aucun outil", got) }
}

func TestToolsFournisseurInconnu(t *testing.T) {
	snap := core.Snapshot{Sessions: []core.Session{
		{Tool: "opencode", Provider: "openai", State: core.Running}, {Tool: "opencode", Provider: "copilot", State: core.Done},
	}}
	want := []ToolView{{Tool: "opencode", Name: "opencode", Providers: []string{"copilot", "openai"}, Counts: Counts{Running: 1}}}
	if got := Tools(snap); !reflect.DeepEqual(got, want) { t.Errorf("%+v\nattendu %+v", got, want) }
}

func TestVia(t *testing.T) {
	cases := []struct{ tool, provider, want string }{
		{"claude-code", "claude", ""}, {"opencode", "copilot", ""}, {"opencode", "claude", "via Claude"},
		{"opencode", "", ""}, {"autre", "copilot", "via Copilot"},
	}
	for _, c := range cases { if got := Via(c.tool, c.provider); got != c.want { t.Errorf("Via(%q, %q) = %q, attendu %q", c.tool, c.provider, got, c.want) } }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/display -run 'Counts|Tools|Via'`
Expected: FAIL (`undefined: Counts`, `undefined: Tools`…)

- [ ] **Step 3: Implement `tools.go`** with the signatures above. `Agents()` (existing) stays as is; it equals `Running + Waiting` of `ProviderCounts`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go vet ./internal/display && go test ./internal/display`
Expected: `ok`

- [ ] **Step 5: Commit**

```bash
git add server/internal/display/tools.go server/internal/display/tools_test.go
git commit -m "feat: compteurs par outil et par fournisseur pour les écrans"
```

---

### Task 2: Protocole — rubrique `tools`, activité des agents, `via` (serveur et `displays/common`)

Un seul changement des deux côtés : le test croisé des exemples l'exige.

**Files:**
- Modify: `server/internal/protocol/protocol.go` (section `SectionTools`, `Catalog`)
- Modify: `server/internal/protocol/snapshot.go` (`Tool`, `Agent`, `Session`, `Snapshot.Tools`, `build`, plan de réduction inchangé)
- Modify: `server/internal/protocol/protocol_test.go` (cas `tools` décochée)
- Modify: `server/internal/web/afficheurs.go:70` (libellé de la case)
- Modify: `protocol/examples/hello-crowpanel-p4.json` (ajoute `"tools"` aux `sections`), `protocol/examples/snapshot-*.json` (réécrits par `-update`)
- Modify: `protocol/README.md` (rubrique `tools`, champs `running`, `waiting`, `activity` d'un agent, `via` d'une session)
- Modify: `displays/common/protocol.h`, `displays/common/protocol.cpp`, `displays/common/tests/test_protocol.cpp`
- Modify: `displays/console/main.cpp` (rubriques par défaut + ligne « outils » du résumé)
- Modify: `displays/scenarios/visite.txt` (instantanés recopiés des nouveaux exemples)

**Interfaces:**
- Consumes: `display.Tools`, `display.ProviderCounts`, `display.Via`, `Counts.Activity` (Task 1).
- Produces (Go, JSON) :
  - `SectionTools Section = "tools"` ; `Catalog = {quotas, agents, tools, notifications, requests, sessions, session_details}`.
  - `type Tool struct{ Tool string "tool"; Name string "name"; Providers []string "providers"; Running int "running"; Waiting int "waiting" }` ; `Snapshot.Tools []Tool "tools"`, placé après `agents`, toujours présent (`[]`), rempli seulement si la rubrique est cochée.
  - `Agent` gagne `Running int "running"`, `Waiting int "waiting"`, `Activity string "activity"` (`idle` / `running` / `waiting`) ; `Count` reste `Running + Waiting`.
  - `Session` gagne `Via string "via"` (« via Copilot » ou vide), envoyé même sans `session_details`.
- Produces (C++) : `struct Tool { std::string tool, name; std::vector<std::string> providers; int64_t running = 0, waiting = 0; };` ; `Snapshot::tools` ; `Agent::running`, `Agent::waiting`, `Agent::activity` ; `Session::via`. Champs absents = défauts (listes vides, 0, `""`).
- La réduction à la taille (`max_bytes`) ne retire jamais `tools` (comme `quotas` et `agents`) ; ses textes passent par `Fit(…, MaxShort)`.

- [ ] **Step 1: Write the failing Go test** in `protocol_test.go`

```go
func TestToolsRubrique(t *testing.T) {
	in := fixture() // état fixe des exemples
	all := Preview(in, AllSettings())
	if len(all.Tools) == 0 || all.Tools[0].Tool != "claude-code" || all.Tools[0].Name != "Claude Code" {
		t.Fatalf("tools : %+v", all.Tools)
	}
	s := AllSettings()
	delete(s.Sections, SectionTools)
	if got := Preview(in, s).Tools; got == nil || len(got) != 0 {
		t.Errorf("rubrique décochée : %+v, attendu []", got)
	}
	for _, a := range all.Agents {
		if a.Count != a.Running+a.Waiting { t.Errorf("%s : count %d ≠ %d + %d", a.Provider, a.Count, a.Running, a.Waiting) }
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `cd server && go test ./internal/protocol -run TestToolsRubrique`
Expected: FAIL (`all.Tools undefined`)

- [ ] **Step 3: Implement the Go side** (types, `build` : `display.Tools(in.Core)` → `[]Tool` ; agents depuis `display.ProviderCounts(in.Core.Sessions)` ; `Via: display.Via(s.Tool, s.Provider)`), libellé page « Outils (onglets) », `"tools"` dans `hello-crowpanel-p4.json`, puis réécrire les exemples :

Run: `cd server && go test ./internal/protocol -update && go test ./internal/protocol ./internal/web ./internal/scenario`
Expected: `ok` (la page Afficheurs et les scénarios relisent les nouveaux champs)

- [ ] **Step 4: Run the C++ tests to verify they fail**

Run: `./dev.sh test-common`
Expected: FAIL avec « champ non lu par protocol.cpp : tools » (et `running`, `waiting`, `activity`, `via`)

- [ ] **Step 5: Write the failing C++ tests** in `test_protocol.cpp`

```cpp
TEST(protocole_tools_et_activite) {
  beacon::ServerMessage m = beacon::decode(check::read_file(std::string(EXAMPLES_DIR) + "/snapshot-crowpanel-p4.json"));
  CHECK(m.type == beacon::MessageType::Snapshot);
  CHECK(!m.snapshot.tools.empty());
  CHECK_EQ(m.snapshot.tools[0].tool, std::string("claude-code"));
  CHECK_EQ(m.snapshot.tools[0].name, std::string("Claude Code"));
  CHECK(!m.snapshot.tools[0].providers.empty());
  for (const auto& a : m.snapshot.agents) CHECK_EQ(a.count, a.running + a.waiting);
}

TEST(protocole_sans_tools_vide) {
  // Instantané d'avant ce changement : snapshot-empty.json tel qu'il était avant -update
  // (sans « tools » ni running / waiting / activity), copié ici en chaîne brute.
  beacon::ServerMessage m = beacon::decode(kSnapshotAvantTools);
  CHECK(m.type == beacon::MessageType::Snapshot);
  CHECK(m.snapshot.tools.empty());
  CHECK_EQ(m.snapshot.agents[0].activity, std::string(""));
}
```

- [ ] **Step 6: Implement the C++ side** (`protocol.h` structures ci-dessus, `protocol.cpp` lecture tolérante comme les champs voisins), console : `"tools"` dans les rubriques par défaut et une ligne `   outils : Claude Code ●1 ⧗1 · opencode ●1` dans `render`. Recopier dans `displays/scenarios/visite.txt` les instantanés des exemples réécrits (mêmes états qu'aujourd'hui, nouveaux champs en plus).

- [ ] **Step 7: Run all tests**

Run: `./dev.sh test`
Expected: `ok` partout, `displays/common : NN tests ok`

- [ ] **Step 8: Docs and commit** — `protocol/README.md` : ligne `tools` dans le tableau des rubriques et de l'instantané, paragraphe **Outil** (`tools[]`), champs d'agent et `via` de session.

```bash
git add server/internal/protocol server/internal/web/afficheurs.go protocol displays/common displays/console displays/scenarios/visite.txt
git commit -m "feat: protocole, rubrique tools et activité des agents par fournisseur"
```

---

### Task 3: Scénarios — commande `@touch x y`

**Files:**
- Modify: `server/internal/scenario/scenario.go` (+ en-tête), `server/internal/scenario/scenario_test.go`
- Modify: `displays/common/host/scenario.h`, `displays/common/host/scenario.cpp`, `displays/common/tests/test_scenario.cpp`
- Modify: `docs/afficheurs/commun.md` (tableau des commandes)

**Interfaces:**
- Produces (Go) : `Touch Kind` ; `Step.X, Step.Y int`. `Parse` : `@touch <x> <y>`, entiers ≥ 0, sinon erreur `ligne N : @touch attend deux coordonnées : "<arg>"`. `Player` : affiche `# toucher (x, y) : à faire à la main (ligne N)` et attend `Pause` comme `@shot`.
- Produces (C++) : `Step::Kind::Touch`, `Step::x`, `Step::y` (`int`), même message d'erreur ; le message des commandes inconnues devient `commande inconnue @x (@wait, @shot, @touch, @quit)` des deux côtés.

- [ ] **Step 1: Write failing tests** (Go et C++), mêmes cas des deux côtés :

```go
// scenario_test.go
steps, err := Parse(strings.NewReader("@touch 240 30\n"))
// err == nil, steps[0].Kind == Touch, steps[0].X == 240, steps[0].Y == 30
for _, bad := range []string{"@touch", "@touch 10", "@touch -1 5", "@touch a b", "@touch 1 2 3"} {
	// Parse renvoie l'erreur « ligne 1 : @touch attend deux coordonnées : "<arg>" »
}
```

```cpp
// test_scenario.cpp
TEST(scenario_touch) {
  std::vector<Step> steps; std::string error;
  CHECK(parse_scenario("@touch 240 30", steps, error));
  CHECK(steps[0].kind == Step::Kind::Touch); CHECK_EQ(steps[0].x, 240); CHECK_EQ(steps[0].y, 30);
  CHECK_EQ(error_of("@touch 10"), std::string("ligne 1 : @touch attend deux coordonnées : \"10\""));
  CHECK_EQ(error_of("@toucher 1 2"), std::string("ligne 1 : commande inconnue @toucher (@wait, @shot, @touch, @quit)"));
}
```

(Le test C++ existant `scenario_refus` qui attend `@touch 10 10` comme commande inconnue est remplacé par `@toucher`.)

- [ ] **Step 2: Run to verify they fail**

Run: `cd server && go test ./internal/scenario && cd .. && ./dev.sh test-common`
Expected: FAIL sur les nouveaux cas

- [ ] **Step 3: Implement** in both parsers and the Go `Player` (case `Touch`).

- [ ] **Step 4: Run to verify they pass**

Run: `./dev.sh test`
Expected: `ok`

- [ ] **Step 5: Commit**

```bash
git add server/internal/scenario displays/common/host displays/common/tests/test_scenario.cpp docs/afficheurs/commun.md
git commit -m "feat: scénarios, commande @touch pour piloter un écran tactile"
```

---

### Task 4: Code commun pur — pages et poses des mascottes

**Files:**
- Create: `displays/common/pager.h`, `displays/common/pager.cpp`, `displays/common/tests/test_pager.cpp`
- Create: `displays/common/mascot_pose.h`, `displays/common/mascot_pose.cpp`, `displays/common/tests/test_mascot_pose.cpp`
- Modify: `dev.sh` (`COMMON_SRC` += `pager.cpp mascot_pose.cpp`), `displays/sim.mk` (`APP_CXX` += les deux)

**Interfaces:**
- Consumes: `beacon::Agent`, `beacon::Quota` (Task 2).
- Produces:
  - `class Pager` : `explicit Pager(uint64_t idle_ms = 60000)` ; `void set_pages(std::vector<std::string> keys)` (la première est l'accueil ; garde la page courante si sa clé reste, sinon revient à la première ; liste vide = une page `""`) ; `bool select(std::string_view key, uint64_t now_ms)` ; `void next(uint64_t now_ms)` / `void previous(uint64_t now_ms)` (sans boucler) ; `void touch(uint64_t now_ms)` ; `void tick(uint64_t now_ms)` (revient à la première après `idle_ms` sans `touch`/`select`/`next`/`previous`) ; `const std::string& current() const` ; `size_t index() const` ; `const std::vector<std::string>& pages() const`.
  - `enum class Kind { Claude, Copilot, Other };` `Kind mascot_kind(std::string_view provider)`.
  - `enum class Mood { Still, Moving, Waiting, Critical, Grey };`
  - `Mood mood_of(const Agent* agent, const Quota* quota)` — ordre : `Waiting` (`agent->activity == "waiting"`) > `Critical` (une fenêtre `level == "critical"`) > `Grey` (pas de quota, `quota->stale`, ou aucune fenêtre de niveau `normal` / `warning` / `critical`) > `Moving` (`activity == "running"`) > `Still`.
  - `struct ClaudePose { int phase; bool blink; bool bang; };` `ClaudePose claude_pose(uint32_t step, Mood m)` — `Moving` : `phase = step % 4`, `blink = step % 20 == 19`, `bang = false` ; `Waiting` : `phase = 0`, `blink = false`, `bang = (step / 3) % 2 == 0` ; `Still`, `Critical`, `Grey` : `{0, false, false}`.
  - `struct CopilotPose { int shift; bool blink; bool angry; };` `CopilotPose copilot_pose(uint32_t step, Mood m)` — `Moving` et `Waiting` : `g = step % 40`, `shift = g >= 34 ? 1 : g >= 28 ? -1 : 0`, `blink = step % 25 == 24` ; `Critical` : `{0, false, true}` ; `Still`, `Grey` : `{0, false, false}`.
  - Constantes : `kClaudeFrameMs = 150`, `kCopilotFrameMs = 100`.

- [ ] **Step 1: Write the failing tests**

```cpp
// test_pager.cpp
TEST(pager_sans_outil_seulement_tout) {
  beacon::Pager p; p.set_pages({"tout"});
  CHECK_EQ(p.current(), std::string("tout")); p.next(0); CHECK_EQ(p.index(), size_t(0));
}
TEST(pager_page_retiree_revient_a_tout) {
  beacon::Pager p; p.set_pages({"tout", "claude-code", "opencode"});
  CHECK(p.select("opencode", 0)); p.set_pages({"tout", "claude-code"});
  CHECK_EQ(p.current(), std::string("tout"));
  CHECK(p.select("claude-code", 0)); p.set_pages({"tout", "claude-code", "opencode"});
  CHECK_EQ(p.current(), std::string("claude-code"));
  CHECK(!p.select("absent", 0));
}
TEST(pager_retour_a_tout_apres_inactivite) {
  beacon::Pager p(60000); p.set_pages({"tout", "claude-code"});
  p.select("claude-code", 0); p.tick(59000); CHECK_EQ(p.index(), size_t(1));
  p.touch(59000); p.tick(118000); CHECK_EQ(p.index(), size_t(1));
  p.tick(119000); CHECK_EQ(p.index(), size_t(0));
}
TEST(pager_glissement_sans_boucler) {
  beacon::Pager p; p.set_pages({"a", "b"});
  p.previous(0); CHECK_EQ(p.index(), size_t(0)); p.next(0); p.next(0); CHECK_EQ(p.index(), size_t(1));
}

// test_mascot_pose.cpp
TEST(mascotte_humeur_priorites) {
  beacon::Agent w; w.activity = "waiting";
  beacon::Agent r; r.activity = "running";
  beacon::Quota ok; ok.windows.push_back({}); ok.windows[0].level = "normal";
  beacon::Quota crit = ok; crit.windows[0].level = "critical";
  beacon::Quota stale = ok; stale.stale = true;
  CHECK(beacon::mood_of(&w, &crit) == beacon::Mood::Waiting);
  CHECK(beacon::mood_of(&r, &crit) == beacon::Mood::Critical);
  CHECK(beacon::mood_of(&r, &stale) == beacon::Mood::Grey);
  CHECK(beacon::mood_of(&r, nullptr) == beacon::Mood::Grey);
  CHECK(beacon::mood_of(&r, &ok) == beacon::Mood::Moving);
  CHECK(beacon::mood_of(nullptr, &ok) == beacon::Mood::Still);
}
TEST(mascotte_poses_claude) {
  auto p = beacon::claude_pose(19, beacon::Mood::Moving); CHECK_EQ(p.phase, 3); CHECK(p.blink);
  auto w0 = beacon::claude_pose(0, beacon::Mood::Waiting), w3 = beacon::claude_pose(3, beacon::Mood::Waiting);
  CHECK(w0.bang); CHECK(!w3.bang); CHECK_EQ(w0.phase, 0);
  auto s = beacon::claude_pose(5, beacon::Mood::Grey); CHECK_EQ(s.phase, 0); CHECK(!s.blink); CHECK(!s.bang);
}
TEST(mascotte_poses_copilot) {
  CHECK_EQ(beacon::copilot_pose(28, beacon::Mood::Moving).shift, -1);
  CHECK_EQ(beacon::copilot_pose(34, beacon::Mood::Moving).shift, 1);
  CHECK(beacon::copilot_pose(24, beacon::Mood::Moving).blink);
  CHECK(beacon::copilot_pose(7, beacon::Mood::Critical).angry);
  CHECK_EQ(beacon::copilot_pose(30, beacon::Mood::Still).shift, 0);
  CHECK(beacon::mascot_kind("openai") == beacon::Kind::Other);
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `./dev.sh test-common`
Expected: FAIL à la compilation (`pager.h` introuvable)

- [ ] **Step 3: Implement** `pager.*` and `mascot_pose.*` (namespace `beacon`), add them to `COMMON_SRC` and `sim.mk`.

- [ ] **Step 4: Run to verify they pass**

Run: `./dev.sh test-common`
Expected: `displays/common : NN tests ok`

- [ ] **Step 5: Commit**

```bash
git add displays/common/pager.* displays/common/mascot_pose.* displays/common/tests/test_pager.cpp displays/common/tests/test_mascot_pose.cpp dev.sh displays/sim.mk
git commit -m "feat: pages et poses des mascottes, code commun des écrans"
```

---

### Task 5: Widget LVGL de mascotte partagé (`displays/common/ui`)

**Files:**
- Create: `displays/common/ui/mascot.h`, `displays/common/ui/mascot.cpp`, `displays/common/ui/palette.h`
- Modify: `displays/sim.mk` (`APP_CXX` += `$(wildcard $(COMMUN)/ui/*.cpp)`), `displays/compile_flags.txt` (rien si déjà couvert)
- Modify: `docs/afficheurs/commun.md` (section `ui/` : LVGL, jamais dans les tests C++)

**Interfaces:**
- Consumes: `Kind`, `Mood`, `claude_pose`, `copilot_pose`, `kClaudeFrameMs`, `kCopilotFrameMs` (Task 4).
- Produces:
  - `palette.h` : `namespace beacon::palette` — constantes `lv_color_t` des Global Constraints (`kClaude`, `kCopilotHead`, `kCopilotGoggles`, `kCopilotEyes`, `kOtherProvider`, `kInactive`, `kAmber`, `kRed`, `kGreen`, `kBackground`, `kPanel`, `kRow`, `kText`, `kMuted`) et `lv_color_t provider_color(std::string_view provider)` (`claude` → `kClaude`, `copilot` → `kCopilotHead`, sinon `kOtherProvider`) et `lv_color_t level_color(std::string_view level)` (`critical` → rouge, `warning` → orange, `normal` → vert, sinon `kMuted`).
  - `class Mascot` : `Mascot(lv_obj_t* parent, Kind kind, int pixel_w, int pixel_h)` (Copilot : pixels carrés, `pixel_h` ignoré ; `Kind::Other` : une pastille ronde `kOtherProvider` de 5 pixels de côté, sans animation) ; `~Mascot()` supprime son timer ; `void set_mood(Mood m)` (couleurs `kInactive` en `Grey`, pose recalculée) ; `lv_obj_t* obj() const`. Un `lv_timer` par mascotte à `kClaudeFrameMs` / `kCopilotFrameMs` fait avancer `step` et applique la pose ; seul ce qui change touche LVGL. Dessins : segments de v1.4.0 (corps, paupières, pattes ; tête, lunettes, yeux) ; « ! » Claude = deux colonnes `kAmber` aux colonnes 17–18 d'une grille de 20 (barre de 2,6 lignes, point d'une ligne en dessous) ; Copilot fâché = yeux d'une ligne (ligne 12) et sourcils de deux pixels (ligne 10, colonnes 8–9 et 12–13), en `kRed`.

- [ ] **Step 1: Implement `palette.h` and `Mascot`**, porting v1.4.0 (`lv_obj_clear_flag` → `lv_obj_remove_flag`, `timer->user_data` → `lv_timer_get_user_data(timer)`, `lv_style_t` par couleur).

- [ ] **Step 2: Build the simulator to verify it compiles**

Run: `./dev.sh captures crowpanel-p4`
Expected: compilation sans avertissement (-Werror), six captures écrites (la page provisoire ne s'en sert pas encore)

- [ ] **Step 3: Commit**

```bash
git add displays/common/ui displays/sim.mk docs/afficheurs/commun.md
git commit -m "feat: mascottes animées de Claude et Copilot, widget LVGL commun"
```

---

### Task 6: Mise en page CrowPanel — onglets, page Tout, pages d'outil

**Files:**
- Modify: `displays/crowpanel-p4/ui/fonts/tailles` (`16 20 24 28 40`), régénérer (`./dev.sh fonts crowpanel-p4`), `ui/fonts/fonts.h`
- Modify: `displays/crowpanel-p4/ui/screen.h`, `ui/screen.cpp` (racine, onglets, `Pager`, glissement, retour à Tout, plein écran « Déconnecté » / refus)
- Create: `displays/crowpanel-p4/ui/page_all.h`, `ui/page_all.cpp`, `ui/page_tool.h`, `ui/page_tool.cpp`
- Modify: `displays/crowpanel-p4/sim/main.cpp` (pointeur LVGL virtuel en mode captures pour `@touch` ; `Screen::show(link, now)`)
- Create: `displays/scenarios/crowpanel.txt`
- Create: `docs/afficheurs/crowpanel-p4/*.png` (captures)

**Interfaces:**
- Consumes: `Pager`, `mood_of`, `mascot_kind` (Task 4) ; `Mascot`, `palette` (Task 5) ; `Snapshot::tools`, `Agent::activity`, `Session::via` (Task 2) ; `Step::Kind::Touch` (Task 3).
- Produces:
  - `Screen::show(const Link& link, uint64_t now_ms)` (remplace `show(link)`) : redessine sur changement de `revision()`, appelle `Pager::tick(now)` à chaque appel.
  - Onglets : `kTabWidth = 220`, `kTabHeight = 52`, `kTabGap = 10`, onglet *i* à x = `18 + i * 230`, y = 12 (coordonnées fixes : les scénarios touchent `(128, 38)` Tout, `(358, 38)` 2ᵉ, `(588, 38)` 3ᵉ). Texte : nom, « ● N » vert si `running > 0`, « ⧗ N » orange si `waiting > 0` ; l'onglet Tout montre « ⧗ N » = somme des `waiting` des outils. Pages = `{"tout"}` + `tools[].tool` dans l'ordre reçu.
  - Glissement horizontal sur le contenu (`LV_EVENT_GESTURE`, `LV_DIR_LEFT` / `LV_DIR_RIGHT`) → `Pager::next` / `previous` ; tout appui → `Pager::touch`.
  - `class PageAll` (Tout) : ligne des quotas (pour chaque `quotas[]` : `Mascot` 3 × 6 px ou pastille, puis chaque fenêtre « 5 h 62 % » avec le pourcentage en `level_color`, ou `title` quand il remplace les valeurs) ; à gauche « Agents · N » et une ligne par session (pastille `provider_color`, `title` ou `name` ou `id`, sous-ligne « label · project · model » + « · via » si non vide, état à droite : « ⧗ Attend » orange, « ● durée » vert, « Au repos » / « En échec » discret), au plus 7 lignes puis « +N » ; à droite « Notifications · N » + `more`, au plus 4 notifications (bord coloré par `kind` : permission orange, question `#5BA3F5`, done vert, failed rouge ; titre, `since_text`, session, label).
  - `class PageTool` : en-tête avec `Mascot` 5 × 10 px (Copilot 4 px) du premier de `tools[].providers` et, pour chacun de ses fournisseurs, les barres de ses fenêtres (`lv_bar`, couleur `level_color`, légende `caption`, `value`, `reset`, `count`) ; grille de cartes 3 colonnes des sessions de l'outil, au plus 6 puis « +N » : état coloré, `title`, « project · branch », « label · model · context » (+ `via`), `duration`.
  - Mascottes : `set_mood(mood_of(agent du fournisseur, quota du fournisseur))` à chaque redessin.
  - Mode captures : `lv_indev_create()` de type pointeur dont le `read_cb` lit `(x, y, pressed)` réglés par le pas `Touch` : appuyé à `(x, y)` pendant 100 ms virtuelles puis relâché.

- [ ] **Step 1: Write the scenario** `displays/scenarios/crowpanel.txt`, instantanés construits depuis `protocol/examples/snapshot-crowpanel-p4.json` (seq réécrit par le joueur) :

```
// Captures du CrowPanel : ./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel.txt
@shot deconnecte
{…instantané complet de l'exemple…}
@wait 1000
@shot tout
@touch 358 38
@wait 500
@shot claude-code
@touch 588 38
@wait 500
@shot opencode
{…même instantané + une session opencode « openai » et 8 sessions claude-code…}
@touch 358 38
@wait 500
@shot claude-code-plein
@touch 128 38
@wait 500
@shot tout-plein
@wait 61000
@shot retour-tout
```

- [ ] **Step 2: Run to verify it fails**

Run: `./dev.sh captures crowpanel-p4 -o .build/captures/s21 displays/scenarios/crowpanel.txt`
Expected: échec de lecture `@touch` si la Task 3 manque, sinon captures de la page provisoire (identiques entre elles : aucun onglet)

- [ ] **Step 3: Implement** fonts, `Screen`, `PageAll`, `PageTool`, the virtual pointer.

- [ ] **Step 4: Run captures and look at each PNG**

Run: `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel.txt`
Expected: 8 PNG ; `tout` montre onglets, quotas en %, agents et notifications ; `claude-code` les barres Claude et les cartes ; `opencode` la mascotte Copilot et « via » sur la session openai, pastille grise ; `claude-code-plein` 6 cartes et « +2 » ; `retour-tout` = page Tout ; `deconnecte` le plein écran. Ouvrir chaque image pour le vérifier.

- [ ] **Step 5: Check the window against a test server** (comme en S21) : `AGENT_BEACON_HOME=<scratch>` + `serve -demo`, `./dev.sh sim crowpanel-p4`, onglets touchés à la souris, glissement, Ctrl-C retire le `.pty`.

- [ ] **Step 6: Run all tests and commit**

Run: `./dev.sh test`
Expected: `ok`

```bash
git add displays/crowpanel-p4 displays/scenarios/crowpanel.txt docs/afficheurs/crowpanel-p4
git commit -m "feat: S21, onglets, page Tout et pages d'outil du CrowPanel"
```

---

### Task 7: Docs, feuille de route, CLAUDE.md

**Files:**
- Modify: `docs/afficheurs/crowpanel-p4.md` (mise en page avec captures, pages, onglets, mascottes, `crowpanel.txt`), `docs/afficheurs/commun.md` (pager, poses, `ui/`), `docs/serveur.md` (rubrique `tools`), `docs/interface.md` (case « Outils (onglets) » de l'onglet Afficheurs)
- Modify: `ROADMAP.md` : étape 5, cocher « Cartes de session simultanées » (Fait en S21 : …) ; tableau des sessions : S21 « onglets, pages Tout / outil, cartes, mascottes », S22 « détail et Autoriser / Refuser, compte à rebours, alerte, pause, notifications et Acquitter, réactions des mascottes, économiseur ; contexte en % et historique 24 h côté serveur », S24 « Rond refondu (spec du 10 décembre) »
- Modify: `CLAUDE.md` (protocole : `tools`, `activity`, `via` ; `displays/common` : pager, mascot_pose, `ui/` ; `crowpanel-p4/ui` : pages ; scénario `@touch`)

- [ ] **Step 1: Update the docs above**; liens vers la spec.

- [ ] **Step 2: Verify**

Run: `./dev.sh test` ; relire les liens relatifs des docs modifiées.
Expected: `ok`

- [ ] **Step 3: Commit**

```bash
git add docs ROADMAP.md CLAUDE.md
git commit -m "docs: S21, mise en page du CrowPanel, rubrique tools, mascottes"
```
