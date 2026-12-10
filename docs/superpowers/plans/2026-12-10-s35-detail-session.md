# S35 — Détail d'une session à la demande : opencode, protocole, liaison, démo — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (choisi par l'auteur : exécution ici). Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** le détail d'une session (S34) s'ouvre aussi pour opencode et pour la démo, et un afficheur peut le demander : message `focus`, rubrique `session_focus`, champ `focus` de l'instantané, rafraîchi par la liaison sans jamais retarder une demande ; le simulateur console sait l'ouvrir.

**Architecture:** la source opencode implémente `core.Detailer` en interrogeant le service à la demande (cache 2 s) ; la démo aussi (détail scripté). `internal/protocol` gagne le message `focus`, la rubrique `session_focus` et `Snapshot.Focus`, construit depuis `Input.Focus` avec `display.Detail`, réduit avant les sessions et avec sa session épinglée. `internal/link` garde le focus de chaque liaison, calcule le détail hors de sa boucle et n'envoie un instantané dû au détail que s'il a changé, au plus toutes les 2 s. `displays/common` décode `focus`, l'encode, le renvoie après chaque `hello` ; le simulateur console a la commande `f N`.

**Tech Stack:** Go ≥ 1.27 sans dépendance ; C++17 (`displays/common`, simulateur console).

**Spec:** [docs/superpowers/specs/2026-12-10-detail-session-design.md](../specs/2026-12-10-detail-session-design.md) — « Source opencode », « Protocole », « Liaison », « Tests », ligne S35 du « Découpage » ; décisions D81, D82.

## Global Constraints

- Français pour commentaires, textes, docs ; journaux série ASCII ; fonctionnalité = code + tests + doc dans le même changement.
- Rien n'est demandé à opencode sans `Detail` (aucune requête sans vue ouverte) ; cache 2 s par session, jamais rafraîchi sans appel.
- Protocole reste v1 : champs inconnus ignorés des deux côtés ; `focus` absent de l'instantané sans focus.
- Un instantané n'attend jamais le détail (D82) ; une demande en attente n'est jamais retirée pour le détail, la session ouverte n'est jamais retirée (D81).
- `session_focus` placée avant `session_details` dans `Catalog` (qui reste la dernière) ; seul le CrowPanel l'annoncera (S36) ; une fiche existante ne la coche pas d'office (documenté).
- Après chaque tâche : `./dev.sh test` ; `./dev.sh e2e sim` quand la liaison ou le simulateur change.

## Review Focus

1. **Focus sur une session qui se ferme pendant que la vue est ouverte** : `available: false`, raison « session fermée », jamais d'erreur ni d'instantané refusé (tests tâches 1 et 2).
2. **Focus reçu avant le `hello` ou sans la rubrique cochée** : ignoré, rien n'est calculé (test tâche 2).
3. **`Detail` lent ou bloqué** (service opencode qui ne répond pas) : la liaison continue de battre et d'envoyer, le résultat tardif d'un ancien focus est jeté (test tâche 2).
4. **Instantané minuscule (`max_bytes` 4096) avec un focus plein et une demande** : la demande et la session ouverte restent, le focus est réduit, rien ne dépasse (test tâche 1).
5. **Service opencode qui renvoie des messages incomplets** (part sans `state`, `time` absent, message `user` sans `metadata`) : détail partiel, jamais de panique (test tâche 3).

---

### Task 1: Protocole — message `focus`, rubrique, champ de l'instantané

**Files:**
- Modify: `server/internal/protocol/protocol.go` (`SectionSessionFocus`, `Catalog`, `TypeFocus`, `Focus` message, `Decode`), `server/internal/protocol/snapshot.go` (types, `Input.Focus`, `build`, plan, `shorten`, `squeeze`)
- Modify: `server/internal/protocol/protocol_test.go`
- Create: `protocol/examples/focus.json`, `protocol/examples/focus-close.json`, `protocol/examples/snapshot-focus.json` (régénéré par `-update`)
- Modify: `protocol/README.md`

**Interfaces:**
- Produces (paquet `protocol`) :
  - `SectionSessionFocus Section = "session_focus"`, dans `Catalog` juste avant `SectionSessionDetails`.
  - `TypeFocus = "focus"` ; `type FocusRequest struct { Type string \`json:"type"\`; SessionID string \`json:"session_id"\` }` (message de l'afficheur ; `""` ferme ; `Decode` le rend, refuse un `session_id` de plus de 256 octets ou avec un caractère de contrôle → `ErrInvalid`… même erreur que les autres messages invalides).
  - `type FocusInput struct { SessionID string; Detail core.SessionDetail; Err error; Loading bool }` ; `Input.Focus *FocusInput` (nil : pas de focus).
  - `Snapshot.Focus *Focus \`json:"focus,omitempty"\`` ; `type Focus struct { SessionID string; Available bool; Reason, Mode string; ModeAlert bool; Prompt, Said string; Actions []FocusAction; Tasks FocusTasks; Agents []FocusAgent; Files FocusFiles }` (JSON : `session_id`, `available`, `reason`, `mode`, `mode_alert`, `prompt`, `said`, `actions`, `tasks`, `agents`, `files`) ; `FocusAction{Tool, Arg, Status, Duration string; SinceS int}` (`since_s` : secondes écoulées pour une action en cours, -1 sinon) ; `FocusTasks{Listed bool; Progress string; Items []FocusTask; More int}` ; `FocusTask{Text, Status string}` ; `FocusAgent{Description, Kind string; SinceS int}` ; `FocusFiles{Count int; Items []FocusFile}` ; `FocusFile{Path, Change string}`. Listes jamais `null`.
  - `Reason` : `Loading` → « chargement… » ; `errors.Is(Err, core.ErrUnknownSession)` → « session fermée » ; `core.ErrNoDetail` → « pas de détail pour cette source » ; autre erreur → « détail indisponible ».
  - Construction avec `display.Detail(d, now, active)` (active : la session est running/waiting dans `in.Core`) ; `since_s` = `now - StartMS` ; chemin coupé à 48 caractères (`display.CutPath`).

Réduction (D81) : dans le plan, avant toute session, quatre pas du focus (`listFocus`, index 0 à 3) : 0 retire les fichiers (`Count` gardé), 1 garde 3 tâches (`More` compte le reste), 2 garde les 2 dernières actions, 3 coupe prompt et phrase à 60 caractères ; puis les sessions **sauf celle du focus** (épinglée), puis demandes, puis notifications (comme aujourd'hui). `shorten` coupe aussi les textes du focus ; le dernier repli de `squeeze` garde `Focus{SessionID, Available: false, Reason: "trop grand"}`.

- [ ] **Step 1: Tests qui échouent** (`protocol_test.go`) : `TestFocusDecode` (`focus.json` et `focus-close.json` rendus en `FocusRequest`, `session_id` de 300 octets et `"a\nb"` refusés) ; `TestFocusSnapshot` (rubrique cochée + `Input.Focus` → `Focus.Prompt`, une action en cours avec `SinceS` = 80 pour un début 80 s avant `Now`, `Tasks.Progress` « 3/7 », `Files.Items[0].Change` « +12 −3 ») ; `TestFocusAbsent` (rubrique non cochée, ou `Input.Focus` nil → `Focus` nil et `"focus"` absent du JSON) ; `TestFocusReasons` en table (Loading, `ErrUnknownSession`, `ErrNoDetail`, autre) ; `TestFocusSqueeze` (`MaxBytes` 4096, 40 sessions, une demande, focus plein avec prompt de 300 caractères, 10 tâches, 5 fichiers : la demande et la session du focus restent, `Focus.Files.Items` vide mais `Count` 5, encodé ≤ 4096) ; `TestCatalog` mis à jour (9 rubriques, `session_details` dernière, `session_focus` juste avant).
- [ ] **Step 2:** `cd server && go test ./internal/protocol -run 'Focus|Catalog'` — Expected : FAIL (indéfini).
- [ ] **Step 3:** Implémenter ; exemples `focus.json`, `focus-close.json` ; `snapshot-focus.json` construit depuis un état fixé dans le test d'exemples (comme les autres instantanés), puis `go test ./internal/protocol -update`.
- [ ] **Step 4:** `./dev.sh test` — Expected : PASS sauf `test-common` si un exemple nouveau n'est pas lu par le C++ : `snapshot-focus.json` n'est **pas** ajouté à la liste C++ avant la tâche 5.
- [ ] **Step 5:** `protocol/README.md` : message `focus`, rubrique `session_focus`, champ `focus` (tableau des champs), réduction (D81), exemples cités.
- [ ] **Step 6: Commit** `feat(protocol): détail d'une session demandé par un afficheur (S35)`.

### Task 2: Liaison — focus, détail hors boucle, renvoi borné

**Files:**
- Modify: `server/internal/link/link.go` (champs de goroutine, `handle`, `onHello`, `check`, `send`, boucle), `server/internal/link/manager.go` (`Manager.Detail`)
- Modify: `server/cmd/agent-beacon/` (branchement `Manager.Detail = core.Detail`)
- Test: `server/internal/link/link_test.go`

**Interfaces:**
- Consumes: `protocol.FocusRequest`, `protocol.FocusInput`, `protocol.SectionSessionFocus`, `core.Core.Detail`.
- Produces: `Manager.Detail func(ctx context.Context, id string) (core.SessionDetail, error)` (nil : focus ignoré) ; constantes `FocusEvery = 2 * time.Second`, `FocusTimeout = time.Second`.

Règles : `focus` accepté seulement après le `hello` et si la rubrique est envoyée ; sinon ignoré. Un `focus` non vide pose le focus (`Loading`), envoie tout de suite un instantané et lance le calcul ; `""` l'efface et envoie un instantané. Un seul calcul à la fois (goroutine, délai `FocusTimeout`, résultat par canal avec un numéro de génération ; résultat d'une génération passée jeté). Calcul relancé à chaque changement du cœur et dès que `FocusEvery` s'est écoulé depuis le précédent (dans `check`, au rythme de `Tick`). Résultat : comparé (`reflect.DeepEqual` sur `FocusInput` sans `Loading`) au dernier connu ; différent → retenu, instantané envoyé si le dernier instantané dû au détail date d'au moins `FocusEvery`, sinon marqué et envoyé au premier `check` qui le permet. `send()` met le dernier `FocusInput` connu dans l'`Input`. Focus effacé au nouveau `hello`.

- [ ] **Step 1: Tests qui échouent** (`link_test.go`, `net.Pipe`, horloge factice, `Manager.Detail` factice) : `TestFocusIgnoredBeforeHello` et `TestFocusIgnoredWithoutSection` (aucun appel à `Detail`) ; `TestFocusLoadingThenDetail` (après `focus`, un instantané avec `focus.reason` « chargement… », puis un avec le prompt) ; `TestFocusSlowDetail` (`Detail` bloqué : un changement du cœur envoie quand même un instantané dans la seconde ; ping et battement continuent) ; `TestFocusStaleResult` (focus A puis B pendant le calcul de A : le résultat de A n'apparaît jamais) ; `TestFocusRateLimit` (détail qui change à chaque appel : au plus un instantané dû au détail par `FocusEvery` sur l'horloge factice ; identique : aucun) ; `TestFocusClosedSession` (`Detail` → `ErrUnknownSession` : `available` faux, « session fermée ») ; `TestFocusClearedByHello` et `TestFocusClose` (`""` : plus de champ `focus`).
- [ ] **Step 2:** `cd server && go test ./internal/link -run Focus` — Expected : FAIL.
- [ ] **Step 3:** Implémenter ; brancher `Manager.Detail` dans `cmd/agent-beacon` (`core.Detail`).
- [ ] **Step 4:** `./dev.sh test -race` — Expected : PASS.
- [ ] **Step 5:** `docs/serveur.md` (Liaison USB : focus) ; décisions D81 et D82 passées de « appliquée en S35 » à appliquées.
- [ ] **Step 6: Commit** `feat(link): focus d'un afficheur sur une session (S35)`.

### Task 3: opencode — détail à la demande

**Files:**
- Create: `server/internal/sources/opencode/detail.go`, `server/internal/sources/opencode/detail_test.go`
- Modify: `server/internal/sources/opencode/opencode.go` (`Capabilities` : `Detail: true`), `server/internal/sources/opencode/opencode_test.go` (faux service : `messages`, `diffs`)
- Create: `server/internal/sources/opencode/testdata/messages.json`, `testdata/diff.json` (vraies réponses anonymisées)

**Interfaces:**
- Produces: `func (s *Source) Detail(ctx context.Context, id string) (core.SessionDetail, error)` — session racine inconnue → `core.ErrUnknownSession` ; pas de service → erreur ; cache par session de `detailCache = 2 * time.Second` (entrée expirée retirée au prochain appel ; `SessionClosed` la retire).

Correspondances (spec « Source opencode ») : `GET /api/session/{id}/message?limit=50&order=desc` (remis dans l'ordre) puis `limit=200` si aucun `user` n'y est ; prompt = `metadata.displayText` du dernier `user`, sinon `text` sans `<system-reminder>` ; mode = `agent` du dernier `assistant` ; actions = parts `tool` : `completed` → ok, `error` → error, `pending`/`running` → running ; `Started` = `time.ran` sinon `time.created`, `Ended` = `time.completed` ; argument : `shell`/`bash` → `input.command`, `read`/`edit`/`write` → base de `input.path` (ou `filePath`), `grep`/`glob` → `input.pattern`, `subagent` → `input.description`, `skill` → `input.id`, sinon premier champ texte ; outils masqués : `todowrite`, `todoread` (et `question`) ; tâches = dernier `todowrite` (`input.todos[]` `{content, status}`), nil sinon ; dernière phrase = dernier paragraphe de la dernière part `text` ; sous-agents = sessions enfants (`parent` = id) `running`, description = titre, `Started` = `created` ; fichiers = `GET /api/session/{id}/diff` (`file`, `additions`, `deletions`), 5 premiers, `FilesCount` = nombre total ; mêmes bornes et coupes que Claude (réutiliser les règles en les copiant dans le paquet, pas d'import croisé de `sources/claude`).

- [ ] **Step 1: Fixtures** : relever une réponse `message` et une `diff` du vrai service (lecture seule), remplacer textes et chemins, garder la structure.
- [ ] **Step 2: Tests qui échouent** : `TestDetailMapping` (fixture → `SessionDetail` attendu écrit en dur) ; `TestDetailNoRequestWithoutCall` (sur un rig qui tourne, aucune requête `…/message?limit=50` ni `…/diff` tant que `Detail` n'est pas appelé) ; `TestDetailCache` (deux appels dans les 2 s : une seule rafale ; après 2 s sur l'horloge `Now` : une nouvelle) ; `TestDetailUnknown` (`ErrUnknownSession`) ; `TestDetailServiceDown` (erreur, pas de panique) ; `TestDetailPartial` (part sans `state`, `time` absent, `user` sans `metadata`) ; `TestDetailSubagents` (enfant `running` listé, enfant fini non).
- [ ] **Step 3:** `cd server && go test ./internal/sources/opencode -run Detail` — Expected : FAIL.
- [ ] **Step 4:** Implémenter.
- [ ] **Step 5:** `./dev.sh test -race` — Expected : PASS. Puis `./dev.sh e2e opencode` si le service tourne (sinon le dire) et, sur un serveur de test isolé, cliquer une vraie session opencode dans la page.
- [ ] **Step 6:** `docs/sources.md` (opencode : ce qui est lu au clic, cache) ; **Commit** `feat(opencode): détail de session à la demande (S35)`.

### Task 4: Démo — détail scripté et capture

**Files:**
- Modify: `server/internal/sources/demo/demo.go` (`Capabilities.Detail`, `Detail`), `server/internal/sources/demo/demo_test.go`
- Create: `docs/interface/page-detail-demo.jpg` ; Modify: `docs/interface.md`

**Interfaces:**
- Produces: `func (s *Source) Detail(ctx context.Context, id string) (core.SessionDetail, error)` — pour chaque session de la démo, un détail tiré de son tour du scénario (prompt, 3 à 5 actions dont une en cours quand la session travaille, une liste de tâches, un sous-agent pour l'une d'elles, des fichiers) ; inconnue → `core.ErrUnknownSession`.

- [ ] **Step 1: Test qui échoue** : `TestDemoDetail` (chaque session publiée a un détail avec prompt et au moins une action ; une session inconnue → `ErrUnknownSession`).
- [ ] **Step 2:** `cd server && go test ./internal/sources/demo -run Detail` — Expected : FAIL.
- [ ] **Step 3:** Implémenter.
- [ ] **Step 4:** `./dev.sh test` — Expected : PASS. Capture du panneau avec `-demo` sur un serveur de test isolé, comme les autres captures de `docs/interface/` ; ligne et image dans `docs/interface.md`.
- [ ] **Step 5: Commit** `feat(demo): détail scripté des sessions et capture (S35)`.

### Task 5: Côté écran — `displays/common` et simulateur console, `e2e sim`

**Files:**
- Modify: `displays/common/protocol.{h,cpp}` (struct `Focus`…, `Snapshot::focus` + `has_focus`, décodage, `encode_focus`), `displays/common/link.{h,cpp}` (`focus(id)`, renvoi après `hello`), `displays/common/tests/test_protocol.cpp` (`snapshot-focus.json` dans la liste « tous les champs lus » + clés), `displays/common/tests/test_link.cpp`
- Modify: `displays/console/main.cpp` (commandes `f N`, `f`, résumé du focus)
- Modify: `server/e2e/sim_test.go` (cas focus)
- Modify: `docs/afficheurs/commun.md`

**Interfaces:**
- Produces (C++, namespace `beacon`) : `struct FocusAction { std::string tool, arg, status, duration; int since_s = -1; }`, `struct FocusTask { std::string text, status; }`, `struct FocusAgent { std::string description, kind; int since_s = -1; }`, `struct FocusFile { std::string path, change; }`, `struct Focus { std::string session_id; bool available = false; std::string reason, mode; bool mode_alert = false; std::string prompt, said; std::vector<FocusAction> actions; bool tasks_listed = false; std::string tasks_progress; std::vector<FocusTask> tasks; int tasks_more = 0; std::vector<FocusAgent> agents; int files_count = 0; std::vector<FocusFile> files; }` ; `Snapshot::has_focus`, `Snapshot::focus` ; `std::string encode_focus(std::string_view session_id)` ; `Gesture Link::focus(std::string_view session_id)` (`NotLinked` sans liaison, sinon gardé et envoyé ; renvoyé après chaque `hello` tant qu'il n'est pas vide).
- Console : `f N` ouvre le détail de la N-ième session listée, `f` le ferme ; à chaque instantané qui porte un focus différent, une ligne `focus : <titre> · <prompt> · <n> actions` (ou la raison).

- [ ] **Step 1: Tests qui échouent** : `protocole_exemples_tous_les_champs_lus` avec `snapshot-focus.json` ; `protocole_focus` (champs lus de l'exemple) ; `protocole_encode_focus` (égal à `focus.json` et `focus-close.json`) ; `lien_focus_renvoye_apres_hello` ; `lien_focus_sans_liaison`.
- [ ] **Step 2:** `./dev.sh test-common` — Expected : échec (non défini).
- [ ] **Step 3:** Implémenter ; commande console.
- [ ] **Step 4:** Test qui échoue puis passe : cas `focus` dans `server/e2e/sim_test.go` (la fiche de test coche `session_focus` ; le simulateur console reçoit `f 1` ; sa sortie contient `focus :` et le prompt d'une session de la démo) ; `./dev.sh e2e sim` — Expected : PASS.
- [ ] **Step 5:** `./dev.sh test` — Expected : PASS ; `docs/afficheurs/commun.md` (`Link::focus`, commande `f`).
- [ ] **Step 6: Commit** `feat(afficheurs): focus côté écran et simulateur console (S35)`.

### Task 6: Doc, décisions, feuille de route

**Files:** `docs/superpowers/specs/2026-12-10-detail-session-design.md` (forme JSON réelle du focus : `mode_alert`, `change`, `since_s`, `tasks.listed` ; code commun C++ avancé en S35), `docs/decisions.md`, `ROADMAP.md`, `CLAUDE.md`, `docs/installation.md` (case `session_focus` à cocher sur une fiche existante).

- [ ] **Step 1:** Mettre à jour ces fichiers (étape 9 : S35 coché, ce qui a été fait).
- [ ] **Step 2:** `./dev.sh test` — Expected : PASS.
- [ ] **Step 3: Commit** `docs: détail de session, S35 terminée`.
