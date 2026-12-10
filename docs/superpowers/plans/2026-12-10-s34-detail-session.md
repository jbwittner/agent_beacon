# S34 — Détail d'une session à la demande : cœur, Claude, page — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** cliquer une session Claude Code dans la page de suivi ouvre un panneau qui montre son dernier prompt, ses 5 dernières actions, ses tâches, sa dernière phrase, ses sous-agents actifs, son mode et ses fichiers touchés, rafraîchi tant qu'il est ouvert.

**Architecture:** le cœur gagne un modèle `SessionDetail` et une capacité optionnelle `Detailer` routée par `core.Detail` comme `Decide`. La source Claude tire ce résumé de la lecture **existante** du transcript (accumulateur borné à côté de `transcriptInfo`, aucune lecture disque de plus) et en publie une copie sous son verrou. `internal/display` calcule les textes ; la page l'affiche sur `/?session=<id>`, poussé par SSE (`detail`) toutes les 2 s tant qu'il est ouvert.

**Tech Stack:** Go ≥ 1.27, sans dépendance ni cgo ; `html/template`, htmx déjà embarqué.

**Spec:** [docs/superpowers/specs/2026-12-10-detail-session-design.md](../specs/2026-12-10-detail-session-design.md) — sections « Cœur », « Source Claude », « Règles d'affichage », « Page de suivi », « Tests », ligne S34 du « Découpage ». opencode, protocole, liaison et CrowPanel : S35–S36, hors de ce plan.

## Global Constraints

- Français pour commentaires, textes de page, docs ; fonctionnalité = code + tests + doc dans le même changement.
- Rien n'est demandé à un outil ni affiché en plus tant qu'aucune vue n'a ouvert la session ; côté Claude, **aucune ouverture de fichier de plus** qu'aujourd'hui.
- Résumé Claude **borné** : 5 actions terminées, 64 appels sans résultat, 50 tâches, 16 sous-agents en cours, 1 000 chemins de fichiers retenus (au-delà, `FilesCount` compte seul), 5 derniers fichiers ; textes coupés à la lecture à 1 000 octets (prompt, phrase) et 512 (argument), sur frontière UTF-8.
- Coupes d'affichage : prompt et phrase 300 caractères, argument 120, chemin coupé par le début (« …/core/model.go ») ; une ligne, caractères de contrôle → espace.
- Outils masqués des actions : `mcp__ccd_*`, `ToolSearch`.
- Fil principal seulement : lignes `isSidechain: true` ignorées.
- Page : CSP stricte, pas de style en ligne, pas de JS ajouté (le clic est un lien) ; un morceau identique au dernier envoyé ne repart pas.
- Après chaque tâche : `./dev.sh test` vert.

## Review Focus

1. **Transcript réécrit plus court** (Claude le raccourcit, `/clear` dans le même fichier) : l'accumulateur repart de zéro avec `transcriptInfo`, rien n'est compté deux fois (test tâche 3).
2. **Session fermée panneau ouvert** : le flux rend « Session fermée » et le lien Fermer, sans erreur ni panneau vide (test tâche 5).
3. **Résultat d'outil sans appel connu** (transcript repris au milieu, appel évincé au-delà des 64) : ignoré, aucune action fantôme (test tâche 2).
4. **Prompt fait seulement d'un rappel système, de sauts de ligne ou d'emoji au point de coupe** : ligne vide ou coupée proprement, jamais de UTF-8 invalide (tests tâches 2 et 4).
5. **`update_plan` avec `done`/`start` hors bornes, `advance` après la dernière étape, `TaskUpdate` d'une tâche inconnue** : ignoré sans panique (test tâche 2).

---

### Task 1: Modèle et routage dans le cœur

**Files:**
- Modify: `server/internal/core/model.go` (types, `Capabilities.Detail`), `server/internal/core/source.go` (`Detailer`, contrat), `server/internal/core/core.go` (`ErrNoDetail`, `Detail`)
- Modify: `server/internal/sources/fake/fake.go` (détail réglable)
- Test: `server/internal/core/core_test.go`

**Interfaces:**
- Produces (paquet `core`) :
  - `type ActionStatus string` — `ActionRunning = "running"`, `ActionOK = "ok"`, `ActionError = "error"`.
  - `type Action struct { Tool, Arg string; Status ActionStatus; Started, Ended time.Time }` (`Ended` zéro = en cours).
  - `type TaskStatus string` — `TaskTodo = "todo"`, `TaskActive = "active"`, `TaskDone = "done"` ; `type Task struct { Text string; Status TaskStatus }`.
  - `type SubAgent struct { Description, Kind string; Started time.Time }`.
  - `type File struct { Path string; Added, Removed int }` (-1 = inconnu).
  - `type SessionDetail struct { Prompt, Said, Mode string; Actions []Action; Tasks []Task; Agents []SubAgent; Files []File; FilesCount int; Updated time.Time }` — `Actions` du plus ancien au plus récent ; `Tasks` nil = pas de liste ; `Files` le plus récent d'abord.
  - `Capabilities.Detail bool` (`json:"detail"`).
  - `type Detailer interface { Detail(ctx context.Context, id string) (SessionDetail, error) }` — appelable de toute goroutine, rapide.
  - `var ErrNoDetail = errors.New("pas de détail pour cette session")`.
  - `func (c *Core) Detail(ctx context.Context, id string) (SessionDetail, error)` — `id` portée (`claude-code/abc`) ; session absente → `ErrUnknownSession` (enveloppée) ; source sans `caps.Detail`, n'implémentant pas `Detailer` ou arrêtée → `ErrNoDetail` ; sinon appel **hors du verrou** avec l'identifiant natif.
  - `fake.Source.SetDetail(id string, d core.SessionDetail)` et `DetailCalls() int` ; `fake.Source` implémente `Detailer` (erreur `core.ErrUnknownSession` pour un id sans détail réglé).

- [ ] **Step 1: Tests qui échouent** (`core_test.go`) : `TestDetailRoute` — source factice `Capabilities{Detail: true}`, session `s1` publiée, `SetDetail("s1", {Prompt: "p"})` : `c.Detail(ctx, "fake/s1")` rend `Prompt == "p"` et `DetailCalls() == 1`. `TestDetailErrors` en table : `"fake/inconnue"` → `errors.Is(err, ErrUnknownSession)` ; source sans `Detail` → `ErrNoDetail` ; source arrêtée par `SetEnabled(false)` → `ErrUnknownSession` (ses sessions sont oubliées) ; aucun appel à la source dans ces cas (`DetailCalls() == 0`). `TestDetailOutsideLock` : un `Detail` factice qui appelle `c.Snapshot()` ne bloque pas (délai 1 s).
- [ ] **Step 2:** `cd server && go test ./internal/core -run Detail` — Expected : FAIL (indéfini).
- [ ] **Step 3:** Implémenter types, interface, `Core.Detail`, et le détail réglable de `fake` ; compléter le commentaire de contrat de `Source` (une source peut implémenter `Detailer` ; `Capabilities.Detail` le dit à la page).
- [ ] **Step 4:** `./dev.sh test` — Expected : PASS.
- [ ] **Step 5: Commit** `feat(core): détail de session à la demande (S34)`.

### Task 2: Accumulateur d'activité Claude

**Files:**
- Create: `server/internal/sources/claude/activity.go`, `server/internal/sources/claude/activity_test.go`
- Create: `server/internal/sources/claude/testdata/activite-desktop.jsonl`, `testdata/activite-cli.jsonl` (extraits de vrais transcripts, textes et chemins remplacés, structure gardée)

**Interfaces:**
- Consumes: types de la tâche 1.
- Produces (non exportés, paquet `claude`) :
  - `type activity struct { … }` — état borné ; `func (a *activity) apply(rec *activityRecord, ts time.Time)` ; `func (a *activity) detail() core.SessionDetail` (copie profonde, rien de partagé) ; `func (a *activity) changed() bool` remis à faux par `detail()`.
  - `type activityRecord struct` — champs supplémentaires d'une ligne : `Type`, `IsSidechain`, `Cwd`, `LastPrompt` (`lastPrompt`), `PermissionMode`, `Message.Content json.RawMessage` (chaîne ou tableau), `ToolUseResult json.RawMessage`. Décodé dans `transcript.apply` à partir de la même ligne (tâche 3).
  - Constantes : `maxActions = 5`, `maxPending = 64`, `maxTasks = 50`, `maxAgents = 16`, `maxFiles = 1000`, `lastFiles = 5`, `maxText = 1000`, `maxArg = 512`.

Règles (spec, « Source Claude ») : prompt = dernier `last-prompt`, sinon dernier texte `user` qui n'est ni `tool_result` ni `<task-notification>`, blocs `<system-reminder>…</system-reminder>` retirés ; mode = dernier `permissionMode` ; actions = `tool_use` appariés par `tool_use_id`, `error` si `is_error` ou `toolUseResult.interrupted`, outils masqués ; argument : `Bash` → `command`, `Read`/`Edit`/`Write`/`NotebookEdit` → base du chemin, `Grep`/`Glob` → `pattern`, `Agent` → `description`, `WebFetch` → hôte de `url`, `WebSearch` → `query`, `Skill` → `skill`, `mcp__<srv>__<outil>` → outil `<outil>` sans argument, autre → premier champ texte de l'entrée par ordre des clés ; dernière phrase = dernier paragraphe non vide du dernier bloc `text` d'un `assistant` ; fichiers = `Edit`/`Write`/`NotebookEdit` réussis, chemin relatif au `cwd` de la ligne s'il est dedans, `Added`/`Removed` comptés sur les lignes `+`/`-` de `toolUseResult.structuredPatch[].lines`, sinon -1.
Tâches : `mcp__ccd_turn__update_plan` (`items[]` `{content, status}` remplace ; `advance` : l'élément `in_progress` passe `completed` et le suivant `pending` passe `in_progress` ; `done: [n]` et `start: n`, numérotés à partir de 1) ; `TaskCreate` (`subject`, ajouté `todo` ; son identifiant vient du `tool_result` : `toolUseResult.task.id`) puis `TaskUpdate` (`taskId`, `status` `pending|in_progress|completed`, `deleted` retire) ; `TodoWrite` (`todos[]` `{content, status}` remplace). Statuts `pending → todo`, `in_progress → active`, `completed → done`.
Sous-agents : `Agent` sans résultat ; ou résultat avec `toolUseResult.isAsync: true` tant qu'aucun texte `user` commençant par `<task-notification>` ne contient `<tool-use-id>` + son id + `</tool-use-id>`.

- [ ] **Step 1: Fixtures** : extraire de vrais transcripts (Desktop : `update_plan`, `Agent` en fond puis sa notification, `Edit` avec `structuredPatch`, `last-prompt`, prompt avec rappel ; CLI : `TaskCreate`/`TaskUpdate`, `Bash` en échec, ligne `isSidechain`) ; remplacer tout texte libre et chemin ; garder clés et types. Pas de secret, pas de nom de projet réel.
- [ ] **Step 2: Tests qui échouent** (`activity_test.go`) : `TestActivityDesktop` et `TestActivityCLI` rejouent les fixtures ligne à ligne et comparent `detail()` à un `core.SessionDetail` attendu écrit en dur (prompt, mode `auto`, 5 actions avec statuts et durées, tâches, un sous-agent actif puis aucun après la notification, fichiers et +/-). `TestActivityRules` en table, une ligne JSON construite par cas : outil masqué, appel sans résultat = `running`, résultat sans appel ignoré, `interrupted` = `error`, argument par outil (chaque entrée de la liste ci-dessus), `mcp__srv__outil`, prompt fait d'un seul rappel → vide, `<task-notification>` jamais pris pour prompt, coupe UTF-8 à 1 000 octets sur un emoji (`utf8.ValidString`), retour à la ligne et tabulation → espace dans l'argument, chemin hors `cwd` gardé absolu. `TestActivityTasksOddities` : `done: [0]`, `done: [99]`, `start: 99`, `advance` sans élément en cours ou après le dernier, `TaskUpdate` d'un id inconnu → aucune panique, liste inchangée. `TestActivityBounds` : 100 000 actions et 5 000 fichiers distincts appliqués → `len(Actions) == 5`, `FilesCount == 5000`, `len(Files) == 5`, taille interne des chemins retenus ≤ 1 000, 200 appels sans résultat → 64 gardés, les plus anciens oubliés (leur résultat tardif ignoré).
- [ ] **Step 3:** `cd server && go test ./internal/sources/claude -run Activity` — Expected : FAIL (indéfini).
- [ ] **Step 4:** Implémenter `activity.go`. Durées et `Started`/`Ended` depuis les horodatages des lignes d'appel et de résultat.
- [ ] **Step 5:** `cd server && go test ./internal/sources/claude -run Activity -race` — Expected : PASS.
- [ ] **Step 6: Commit** `feat(claude): résumé d'activité tiré du transcript (S34)`.

### Task 3: Résumé tenu par la lecture existante et capacité `Detail`

**Files:**
- Modify: `server/internal/sources/claude/transcript.go` (décodage de `activityRecord` dans `apply`, champ `act activity`, `read` rend aussi le changement d'activité), `server/internal/sources/claude/loop.go` (`refresh` publie la copie), `server/internal/sources/claude/claude.go` (`session.detail core.SessionDetail`, `Capabilities`, `Detail`)
- Test: `server/internal/sources/claude/enrich_test.go` (ou nouveau `detail_test.go` avec les aides `newClaudeDir`/`setupDir`)

**Interfaces:**
- Consumes: `activity` (tâche 2), `core.Detailer` (tâche 1).
- Produces: `func (r *transcript) read() (info, act bool, err error)` ; `func (s *Source) Detail(ctx context.Context, id string) (core.SessionDetail, error)` — lit `session.detail` sous `s.mu`, rien d'autre ; session inconnue → `core.ErrUnknownSession`. `Capabilities()` rend `Detail: true`.

`transcriptInfo` reste comparable (`!=` dans `read`) : l'activité vit à côté, pas dedans. Fichier raccourci : `*t = transcript{path: t.path}` remet aussi l'activité à zéro. Dans `refresh`, si `act` : sous `s.mu`, `x.detail = r.act.detail()` **sans** `publish` (un changement d'activité ne réveille pas le cœur) ; si `info` : comme aujourd'hui.

- [ ] **Step 1: Tests qui échouent** : `TestDetailFromTranscript` — rig `setupDir`, transcript avec un `last-prompt` et un `Bash` réussi ; `waitFor` la session ; `core.Detail(ctx, "claude-code/s1")` rend le prompt et une action `Bash` `ok` ; ajouter une ligne `tool_use` au fichier, forcer un relevé : l'action apparaît `running` en 6e position et la plus ancienne sort. `TestDetailShrunk` : transcript réécrit plus court → détail recalculé depuis le nouveau contenu seul. `TestDetailNoExtraOpen` : compteur d'ouvertures (petite indirection `openFile` dans `transcript.read`, remplaçable en test) : même nombre d'ouvertures sur N relevés avec et sans appels `Detail`. `TestDetailClosed` : après `SessionEnd`, `core.Detail` → `ErrUnknownSession` et `s.readers`/`session.detail` libérés.
- [ ] **Step 2:** `cd server && go test ./internal/sources/claude -run Detail` — Expected : FAIL.
- [ ] **Step 3:** Implémenter.
- [ ] **Step 4:** `./dev.sh test -race` — Expected : PASS (les tests existants du transcript inchangés).
- [ ] **Step 5:** `docs/sources.md` (Claude) : ce que le transcript donne en plus, bornes, « jamais envoyé sans vue ouverte » ; `docs/serveur.md` (`internal/core` : `SessionDetail`, `Detailer`, `Detail` ; `internal/sources/claude` : `activity`).
- [ ] **Step 6: Commit** `feat(claude): détail de session sans lecture de plus (S34)`.

### Task 4: Textes du détail

**Files:**
- Create: `server/internal/display/detail.go`, `server/internal/display/detail_test.go`

**Interfaces:**
- Consumes: `core.SessionDetail`.
- Produces (paquet `display`) :
  - `func ModeText(mode string) (text string, alert bool)` — `""`/`default`/`build` → `""` ; `plan` → « plan » ; `acceptEdits` → « éditions acceptées » ; `auto` → « auto » ; `bypassPermissions` → « sans permission », `alert` vrai ; autre → la valeur telle quelle.
  - `func ActionDuration(d time.Duration) string` — < 10 s : « 0,2 s », « 2,1 s » (un chiffre après la virgule, tronqué) ; < 60 s : « 12 s » ; < 1 h : « 1:20 » ; au-delà : `FormatDuration`.
  - `func TaskProgress(tasks []core.Task) string` — « 3/7 » (faites/total) ; vide si `tasks` est vide.
  - `func CutText(s string, n int) string` — une ligne (contrôles → espace, espaces répétés réduits), au plus `n` caractères, « … » final, frontière de rune.
  - `func CutPath(p string, n int) string` — coupé par le début : « …/core/model.go ».
  - `type DetailView struct { Prompt, Said, Mode string; ModeAlert bool; Actions []ActionView; Progress string; Tasks []TaskView; TasksMore int; Agents []AgentView; Files []FileView; FilesCount int }`, `ActionView{Tool, Arg, Status, Duration string}`, `TaskView{Text, Status string}`, `AgentView{Description, Kind, Since string}`, `FileView{Path, Change string}` (« +12 −3 », vide si inconnu).
  - `func Detail(d core.SessionDetail, now time.Time) DetailView` — coupes 300/120, chemin 60 (mon choix pour la page), 10 tâches + `TasksMore`, 4 sous-agents ; durée d'une action en cours et des sous-agents = depuis `Started`.

- [ ] **Step 1: Tests qui échouent** en table : `TestModeText` (chaque valeur), `TestActionDuration` (0, 200 ms, 2,15 s, 9,99 s, 12 s, 80 s, 3 900 s), `TestTaskProgress`, `TestCutText` (emoji au point de coupe, `\n\t`, 301 caractères → 300 dont « … »), `TestCutPath`, `TestDetail` (action en cours « … 1:20 » avec `now` fixé, 12 tâches → 10 + `TasksMore == 2`, fichier sans compte → `Change == ""`).
- [ ] **Step 2:** `cd server && go test ./internal/display -run 'Mode|ActionDuration|TaskProgress|Cut|Detail'` — Expected : FAIL.
- [ ] **Step 3:** Implémenter.
- [ ] **Step 4:** `./dev.sh test` — Expected : PASS.
- [ ] **Step 5: Commit** `feat(display): textes du détail de session (S34)`.

### Task 5: Panneau de la page

**Files:**
- Modify: `server/internal/web/web.go` (`render` et `serveEvents` lisent `?session=`, événement `detail`, cadence 2 s), `server/internal/web/view.go` (champ de vue), `server/internal/web/page.html` (lignes de session en liens, `aria-current`, morceau `detail`), `server/internal/web/static/page.css` (styles du panneau, classes seulement)
- Create: `server/internal/web/s34_test.go`
- Modify: `docs/interface.md` (panneau, capture)

**Interfaces:**
- Consumes: `core.Core.Detail`, `display.Detail`, `core.Capabilities.Detail`.
- Produces: vue `detailView struct { ID, Title string; Open, Closed, None bool; Reason string; display.DetailView }` dans `view.Detail` ; morceau de modèle `detail` (`<section id="detail">`) ajouté à `htmlEvents` après `tabActivity` ; helper `func (s *Server) detailFor(ctx context.Context, id string, now time.Time) detailView` — id vide → `Open` faux, rien n'est appelé ; `ErrUnknownSession` → `Closed` (« Session fermée ») ; `ErrNoDetail` → `None` (« pas de détail pour cette source ») ; autre erreur → `Reason` « détail indisponible » ; délai 1 s.

Lien d'une ligne : `/?session={{id}}` (échappé par `html/template`) ; Fermer = `/`. Le flux de la page ouverte est `/events?session=<id>` (même mécanisme que `?periode=`). `stream` gagne une cadence de rendu optionnelle : avec `?session=`, `send()` toutes les 2 s (les morceaux identiques ne repartent pas).

- [ ] **Step 1: Tests qui échouent** (`s34_test.go`, source factice `Detail: true`) : `TestDetailPanel` — `GET /?session=fake/s1` contient le prompt, l'action et « 3/7 », la ligne de `s1` porte `aria-current` ; `GET /` ne contient pas `id="detail"` ouvert et `DetailCalls() == 0`. `TestDetailClosed` — session retirée : le panneau dit « Session fermée » et garde le lien vers `/`. `TestDetailNoSource` — source sans `Detail` : « pas de détail pour cette source ». `TestDetailEscape` — `?session=<script>` : rien d'interprété, « Session fermée ». `TestDetailStream` — `/events?session=fake/s1` envoie `detail` ; changer le détail factice : un nouvel événement `detail` arrive en moins de 3 s sans changement du cœur ; détail inchangé : pas de second envoi. `TestDetailStreamWithout` — `/events` sans `session` : aucun appel `Detail` en 5 s.
- [ ] **Step 2:** `cd server && go test ./internal/web -run Detail` — Expected : FAIL.
- [ ] **Step 3:** Implémenter ; tableaux triables inchangés (le lien est dans la cellule du titre, `data-tri` intact).
- [ ] **Step 4:** `./dev.sh test` — Expected : PASS.
- [ ] **Step 5:** Vérifier en vrai : `./dev.sh run -demo` n'a pas de détail (démo sans `Detailer` en S34 : « pas de détail pour cette source ») ; avec le service, cliquer une vraie session Claude Desktop dans `http://127.0.0.1:7342/` : les sept blocs, mis à jour pendant qu'elle travaille. Capture pour `docs/interface.md`.
- [ ] **Step 6: Commit** `feat(web): panneau de détail d'une session (S34)`.

### Task 6: Bout en bout, décisions, feuille de route

**Files:**
- Modify: `server/e2e/` (test Claude existant `TestE2E`)
- Modify: `docs/decisions.md` (D80, D82), `ROADMAP.md`, `CLAUDE.md`

- [ ] **Step 1:** Dans `TestE2E`, après le tour de la vraie session : `GET /?session=claude-code/<id>` contient le texte du prompt envoyé et au moins une ligne d'action.
- [ ] **Step 2:** `./dev.sh e2e claude` — Expected : PASS (quelques tokens, ~1 min).
- [ ] **Step 3:** `docs/decisions.md` : D80 (détail envoyé et demandé à un outil seulement quand une vue a ouvert la session ; côté Claude, extrait par la lecture existante dans un résumé borné, sans prévenir le cœur ; la vue relit toutes les 2 s) et D82 (l'instantané n'attend jamais le détail — écrite maintenant, appliquée en S35). `ROADMAP.md` : la ligne « Détail d'une session façon transcript » du « Plus tard » remplacée par une étape 9 avec S34 coché, S35, S36 ; ajout des trois lignes au tableau des sessions. `CLAUDE.md` : `core` (`SessionDetail`, `Detailer`, `Detail`, `ErrNoDetail`), `sources/claude` (`activity`, bornes), `display` (`detail.go`), `web` (`?session=`, `detail`, 2 s).
- [ ] **Step 4:** `./dev.sh test` — Expected : PASS.
- [ ] **Step 5: Commit** `docs: détail de session, S34 terminée`.
