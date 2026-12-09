# S19 — Fiches d'écrans, protocole revu, liaison USB : plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal :** relier les écrans par USB, chacun avec sa fiche (rubriques cochées) créée à son premier `hello`, le serveur envoyant des instantanés entiers, triés, limités à la taille annoncée.

**Architecture :** `internal/protocol` revu (nouveau `Hello`, catalogue de rubriques, `Stream` par rubriques et taille maximale) ; nouveau `internal/displays` (fiches `afficheurs.json`) ; nouveau `internal/serial` (port série brut sans dépendance) ; nouveau `internal/link` (une liaison par port + gestionnaire des ports) ; branchement dans `cmd/agent-beacon`, page (onglet Afficheurs, Statut), `/api/etat`, icône.

**Tech Stack :** Go ≥ 1.27, bibliothèque standard seulement (`syscall` pour termios / ioctl, comme `internal/pty`), htmx déjà embarqué ; module `menubar/` (cgo) pour une ligne de l'icône.

**Spec :** [`docs/superpowers/specs/2026-12-09-s19-afficheurs-design.md`](../specs/2026-12-09-s19-afficheurs-design.md) — la lire en entier ; protocole actuel : `protocol/README.md`, `server/internal/protocol`.

## Global Constraints

- `server/` sans dépendance ni cgo ; français partout (journal ASCII pour les journaux série seulement si un firmware écrit, pas concerné ici) ; aucun Python.
- **Rien écrit sur un port avant un `hello` valide ; un port exclu n'est jamais ouvert ; `afficheurs.json` invalide = aucun port ouvert et liaisons fermées.**
- DTR et RTS baissés dès l'ouverture, `HUPCL` retiré ; seulement `/dev/cu.*`.
- Jamais d'autorisation implicite ; une `decision` d'écran n'est acceptée que si `can_reply`, rubrique `requests` envoyée, et demande présente avec cette réponse dans le dernier instantané envoyé à cet écran.
- Un instantané ne dépasse **jamais** `max_bytes` (4 096 à 262 144, défaut 16 384) ; ordre de retrait : sessions au repos, sessions actives (plus anciennes d'abord), demandes (plus anciennes d'abord), notifications (moins prioritaires d'abord) ; quotas, agents et première notification gardés.
- Délais : `hello` attendu 15 s ; battement 10 s ; perte 30 s ; écriture 2 s ; fermeture abandonnée après 2 s ; carte figée réessayée après 30 s ; `afficheurs.json` relu toutes les 10 s.
- VID:PID connus : `303A:1001` (rond), `1A86:7522` (CrowPanel), plus `usb_en_plus`.
- Clé `displays.enabled` (`true`, à chaud) ; fichier `afficheurs.json` dans `paths.ConfigDir` (écriture atomique, mode et lien gardés comme `config.Save`).
- Chaque tâche : `./dev.sh test` au vert (`-race` pour `link`, `displays`, `serial`), un commit sur `main`, non poussé ; docs avec le code.

## Review Focus

1. **Carte qui crache son journal de démarrage puis envoie `hello`** : lignes non JSON ignorées, pas d'écriture avant le `hello` → `TestLinkIgnoresBootLog` (tâche 4).
2. **Carte qui répète `hello` sur une liaison déjà ouverte** (elle a redémarré) : liaison recommencée, `seq` à 1, rien ne sonne → `TestLinkHelloAgain` (tâche 4).
3. **Câble débranché pendant une écriture** : liaison fermée sans bloquer les autres, gestionnaire qui rouvre au rebranchement → `TestManagerUnplugReplug` (tâche 4).
4. **`afficheurs.json` édité à la main pendant qu'un écran est relié** (rubrique décochée, port exclu) : adopté en ≤ 10 s, liaison fermée si son port devient exclu → `TestManagerAdoptsHandEdit` (tâche 4).
5. **Instantané énorme** (100 sessions, commandes longues) sur un écran à 4 096 octets : jamais dépassé, compteurs `…_more` justes → cas de `TestStreamMaxBytes` (tâche 1).

---

### Task 1 : protocole revu

**Files :** `server/internal/protocol/protocol.go`, `snapshot.go`, `text.go`, `protocol_test.go` ; `protocol/README.md` ; `protocol/examples/*.json` (hello réécrits, instantanés régénérés, `-update`) ; `server/internal/web/view.go`, `web.go` et leurs tests (aperçu de l'onglet Afficheurs et `/api/instantane` sur une fiche fictive « tout coché, 16 Kio », `?ecran=` réservé à la tâche 6 : sans paramètre seulement pour l'instant).

**Interfaces (Produces) :**
```go
type Section string
const (SectionQuotas Section = "quotas"; SectionAgents = "agents"; SectionNotifications = "notifications"
       SectionRequests = "requests"; SectionSessions = "sessions"; SectionSessionDetails = "session_details")
var Catalog = []Section{…} // dans cet ordre ; SessionDetails est un interrupteur du serveur (jamais lu dans un hello)
type Hello struct { Type string; Protocol int; ID, Model, Firmware string; CanReply, Sounds bool; Sections []Section; MaxBytes int } // tags json du spec
const (DefaultMaxBytes = 16384; MinMaxBytes = 4096; MaxMaxBytes = 262144)
func (h Hello) Limit() int // MaxBytes ramené
func Offered(h Hello) []Section // rubriques proposables : annoncées connues + session_details si sessions|requests|notifications
type Settings struct { Sections map[Section]bool; MaxBytes int; CanReply, Sounds bool }
func NewStream(s Settings) *Stream
func (st *Stream) Next(in Input) Snapshot // ne dépasse jamais s.MaxBytes une fois encodé
func (st *Stream) Last() Snapshot          // dernier instantané envoyé (contrôle des décisions)
func Preview(in Input, s Settings) Snapshot
func AllSettings() Settings // fiche fictive : tout le catalogue coché, 16 Kio, CanReply et Sounds vrais
```
Supprimés : `Capabilities`, `Profiles`, `Charset*`, `Cap*`, repli Latin-1 (`Fit` garde les bornes de longueur, sans `charset`).

- [ ] **Step 1 : tests qui échouent** — `TestDecodeHello` (valide ; `id` vide, trop long ou avec `/` → invalide ; `max_bytes` 100 → 4 096, 10⁶ → 262 144, absent → 16 384 ; rubrique inconnue ignorée ; `session_details` annoncé ignoré) ; `TestOffered` ; `TestStreamSections` (rubrique non cochée ou non annoncée → liste vide et `…_more` 0 ; sans `session_details` → `project`, `title`, `name`, `model`, `branch`, `context` des sessions et `session`, `project` des demandes et notifications vides ; `sound` vide sans `notifications` ou sans `Sounds`) ; `TestStreamMaxBytes` (100 sessions, 8 demandes à commande de 400 caractères, 4 096 octets → encodé ≤ 4 096, ordre de retrait du spec, quotas/agents/première notification gardés, compteurs justes ; cas pathologique → textes raccourcis, toujours ≤) ; `TestStreamLast` ; exemples : hello des deux écrans au nouveau format, instantanés régénérés et cités dans le README (tests existants des exemples au vert).
- [ ] **Step 2 :** `cd server && go test ./internal/protocol` → FAIL.
- [ ] **Step 3 :** implémenter ; réécrire `protocol/README.md` (hello, catalogue, rubriques, réduction, règle de décision, limites) ; adapter l'aperçu web (un seul aperçu « tout coché ») pour garder le build vert.
- [ ] **Step 4 :** `./dev.sh test` → PASS.
- [ ] **Step 5 :** commit `feat: protocole des afficheurs par rubriques et taille maximale`.

### Task 2 : fiches `afficheurs.json`

**Files :** Create `server/internal/displays/displays.go`, `displays_test.go`.

**Interfaces (Produces) :**
```go
const FileName = "afficheurs.json"
type Card struct { Name, Model, Firmware string; Sections map[protocol.Section]bool; Seen time.Time } // tags json « nom », « modele », « firmware », « rubriques », « vu »
type File struct { Cards map[string]Card `json:"ecrans"`; Excluded []string `json:"ports_exclus"`; ExtraUSB []string `json:"usb_en_plus"` }
var ErrBroken = errors.New("afficheurs.json est à corriger")
var ErrChanged = errors.New("afficheurs.json a changé depuis l'affichage de la page")
type Store struct { /* chemin, dernière version lue, état cassé */ }
func Open(path string) *Store                       // lit ; absent = vide ; invalide = Broken()
func (s *Store) Reload() (changed bool)             // relit si l'empreinte a changé ; adopte un fichier valide ; invalide → Broken
func (s *Store) Broken() error                      // nil ou ErrBroken enveloppée (raison)
func (s *Store) Snapshot() (File, string)           // copie + version (empreinte sha256, « absent »)
func (s *Store) Hello(h protocol.Hello, now time.Time) (Card, bool, error) // crée (défauts du spec) ou met à jour Model/Firmware/Seen ; bool = nouvelle
func (s *Store) Update(version, id string, edit func(*Card)) error       // nom, rubriques ; ErrChanged, ErrBroken
func (s *Store) Forget(version, id string) error
func (s *Store) SetExcluded(version, port string, excluded bool) error
func (s *Store) AddExtraUSB(version, vidpid string) error                // « 10C4:EA60 », validé
func (s *Store) Settings(id string, h protocol.Hello) protocol.Settings   // fiche ∩ annoncé, MaxBytes, CanReply, Sounds
```
Écriture : relire sous verrou, vérifier l'empreinte, écrire d'un coup (comme `config.Save`, à réutiliser ou imiter).

- [ ] **Step 1 : tests qui échouent** — création au premier hello (nom « round-s3 a1f0 », toutes annoncées cochées + `session_details` quand proposé) ; hello suivant : `modele`/`firmware`/`vu` mis à jour, nom et rubriques gardés ; `Update`, `Forget`, `SetExcluded`, `AddExtraUSB` (VID:PID invalide refusé) ; version périmée → `ErrChanged`, rien écrit ; fichier invalide → `Broken`, toute écriture refusée, fichier intact à l'octet ; `Reload` adopte une édition à la main valide, signale un fichier devenu invalide puis corrigé ; `Settings` : rubrique cochée mais non annoncée → absente ; mode 0600 gardé, lien symbolique gardé.
- [ ] **Step 2 :** FAIL. **Step 3 :** implémenter. **Step 4 :** `./dev.sh test -race` → PASS. **Step 5 :** commit `feat: fiches des afficheurs dans afficheurs.json`.

### Task 3 : port série brut

**Files :** Create `server/internal/serial/serial.go`, `serial_darwin.go`, `serial_linux.go` (même logique, constantes de la plateforme ; linux pour la CI), `serial_other.go`, `serial_test.go` ; Modify `server/internal/pty` (exporter une paire maître/esclave sans commande : `func Pair() (master *os.File, slaveName string, err error)`, darwin + linux).

**Interfaces (Produces) :**
```go
type Port interface { io.ReadWriter; SetWriteDeadline(time.Time) error; Close() error }
// Open : /dev/cu.* seulement (autre préfixe sous darwin → erreur), mode brut 115 200 bauds, DTR et RTS baissés (TIOCMBIC) puis HUPCL retiré ;
// un port sans lignes de contrôle (pty) : réglage des lignes ignoré. Close vide la file de sortie et abandonne après 2 s.
func Open(path string) (Port, error)
```
Lecture bloquante possible par goroutine ; écriture avec délai (`os.File` en mode non bloquant, `SetWriteDeadline`).

- [ ] **Step 1 : tests qui échouent** (sur `pty.Pair`) — ouverture en mode brut (un octet `\n` passe tel quel, pas d'écho) ; écriture qui ne passe pas (personne ne lit, tampon plein) → erreur de délai en ≈ 2 s ; `Close` revient en ≤ 2,5 s même bloqué ; `/dev/tty.x` refusé sous darwin ; lignes de contrôle absentes tolérées.
- [ ] **Step 2 :** FAIL. **Step 3 :** implémenter (`internal/pty` montre les `ioctl` ; `TIOCGETA`/`TIOCSETA` sous darwin, `TCGETS`/`TCSETS` sous linux). **Step 4 :** `./dev.sh test -race` → PASS (Linux en CI : `GOOS=linux go vet ./...` doit passer). **Step 5 :** commit `feat: port série brut sans dépendance`.

### Task 4 : liaisons et gestionnaire des ports

**Files :** Create `server/internal/link/link.go` (une liaison), `manager.go` (ports), `link_test.go`, `manager_test.go`.

**Interfaces :**
- Consumes : `protocol` (tâche 1), `displays.Store` (tâche 2), `serial.Port`/`serial.Open` (tâche 3), `usb.Port`, `core.Core` (`Snapshot`, `Subscribe`, `Decide`, `Dismiss`, `Paused`).
- Produces :
```go
type Core interface { Snapshot() core.Snapshot; Subscribe() (<-chan struct{}, func()); Decide(context.Context, core.Decision) error; Dismiss(string) error }
type Status struct { Port, ID, Name, Model, Firmware string; State string; Since time.Time; Reason string; LastBytes, MaxBytes, Dropped int }
// State : « relié », « attente du hello », « aucun afficheur (pas de hello) », « refusé (protocole) », « refusé (identifiant déjà relié) », « libéré », « exclu », « figé, nouvel essai à … »
type Manager struct {
    Core Core; Store *displays.Store; Version string; Log *log.Logger; Now func() time.Time
    Open func(path string) (serial.Port, error) // nil : serial.Open
    Input func(core.Snapshot, time.Time) protocol.Input // construit l'entrée de l'instantané (quotas, message) ; fourni par main
}
func (m *Manager) Run(ctx context.Context)            // jusqu'à ctx ; tick 1 s pour les délais
func (m *Manager) Ports(ports []usb.Port)              // relevé du Watcher (OnChange et toutes les 10 s)
func (m *Manager) SetEnabled(on bool)                  // displays.enabled à chaud
func (m *Manager) Release(id string) error; func (m *Manager) Resume(id string) error; func (m *Manager) Retry(port string) error
func (m *Manager) Status() []Status                    // par port, puis fiches non reliées gérées par la page
func (m *Manager) Settings(id string)                  // fiche modifiée : rubriques réappliquées au prochain instantané
```
Ordre des événements d'une liaison : lire seulement jusqu'au `hello` valide (15 s) ; `error` et fermeture si protocole différent ou `id` déjà relié ; sinon `Store.Hello`, `Stream` neuf, instantané immédiat, puis à chaque changement du cœur et toutes les 10 s ; `decision` / `dismiss` contrôlés par `Stream.Last()` puis `core`, `result` ; `From` = « afficheur <nom> ».

- [ ] **Step 1 : tests qui échouent** (paires `net.Pipe`, ouvreur factice qui compte ses appels, horloge factice, cœur réel avec la source factice `sources/fake`) — `TestLinkSilentUntilHello` (aucun octet écrit avant le hello, même après 14 s) ; `TestLinkIgnoresBootLog` ; `TestLinkHandshake` (instantané `seq` 1, `sound` vide) ; `TestLinkProtocolMismatch` (`error` puis fermeture, pas rouvert) ; `TestLinkNoHello` (15 s → fermé, « aucun afficheur », pas rouvert avant rebranchement ou `Retry`) ; `TestLinkHelloAgain` ; `TestLinkHeartbeat` (10 s) ; `TestLinkSnapshotOnChange` ; `TestLinkDecision` (demande du dernier instantané → `core` décide, `result` ok, instantané suivant sans la demande) ; `TestLinkDecisionRefused` (sans `can_reply`, rubrique `requests` décochée, demande absente du dernier instantané, réponse hors `answers`, pause → `result` refusé, rien décidé) ; `TestLinkDismiss` ; `TestLinkSilence30s` ; `TestLinkFrozenWrite` (écriture bloquée → fermée en 2 s, autres liaisons servies, nouvel essai à 30 s) ; `TestManagerExcludedNeverOpened` ; `TestManagerOnlyKnownPorts` (VID:PID inconnu ou `/dev/tty.*` jamais ouvert ; `usb_en_plus` ouvert) ; `TestManagerUnplugReplug` ; `TestManagerReleaseResume` ; `TestManagerTwoDisplays` ; `TestManagerDuplicateID` ; `TestManagerDisabled` (`SetEnabled(false)` → liaisons fermées, aucun `Open`) ; `TestManagerBrokenStore` (fiches cassées → liaisons fermées, aucun `Open` ; corrigées → rouvert) ; `TestManagerAdoptsHandEdit` ; `TestManagerSettingsChange` (rubrique décochée depuis la page → instantané suivant sans elle).
- [ ] **Step 2 :** FAIL. **Step 3 :** implémenter. **Step 4 :** `./dev.sh test -race` → PASS. **Step 5 :** commit `feat: liaisons USB avec les afficheurs`.

### Task 5 : branchement, clé `displays.enabled`, `/api/etat`, icône

**Files :** `server/internal/config` (clé `displays.enabled`, aide, `config.example.json`, `docs/configuration.md` avec renvoi vers `afficheurs.json`) ; `server/cmd/agent-beacon/main.go` (Store ouvert depuis `paths.ConfigDir`, `Manager` lancé si la page est ouverte ou non — indépendant de `web.port` —, `usb.Watcher.OnChange` → `Manager.Ports`, relecture du Store toutes les 10 s, arrêt propre) ; `live.go` (`displays.enabled` à chaud) ; `server/internal/web/web.go` (`apiState.Displays []DisplayState` `json:"displays"` : `id`, `name`, `model`, `state`, `port`) ; `menubar/internal/feed`, `menubar/internal/menu` (+ tests), `menubar/cmd/beacon-menubar/main.go` (ligne « Afficheur : <nom> relié » / « Aucun afficheur relié », sous les sources) ; e2e : `"displays":{"enabled":false}` dans la config du serveur de test.

- [ ] **Step 1 : tests qui échouent** — config (défaut, aide, exemple, doc) ; `live` : `displays.enabled` faux → `Manager.SetEnabled(false)` ; `/api/etat` contient `displays` ; menu : ligne d'afficheur (relié, aucun, serveur injoignable → rien).
- [ ] **Step 2 :** FAIL. **Step 3 :** implémenter. **Step 4 :** `./dev.sh test -race` et `./dev.sh build` → PASS. **Step 5 :** commit `feat: afficheurs branchés au serveur, clé displays.enabled`.

### Task 6 : onglet Afficheurs, Statut, docs

**Files :** `server/internal/web` (onglet Afficheurs : cartes des fiches avec état, nom modifiable, rubriques — grisées si non proposées —, taille du dernier instantané / maximum et retraits, boutons Libérer / Reprendre / Oublier ; ports vus avec leur sort et Ne jamais ouvrir / Autoriser / Essayer ce port / Réessayer ; aperçu par fiche ; `POST /action/afficheur` derrière jeton de page + origine + formulaire, 409 sur version périmée, refus si fiches cassées ; `GET /api/instantane?ecran=<id>` ; ligne Statut « Afficheurs : … » ; tests `s19_test.go`) ; docs `docs/interface.md` (capture refaite de l'onglet Afficheurs en démo avec un écran simulé si possible, sinon fiches seules), `docs/serveur.md`, `docs/architecture.md` (si elle parle de capacités), `CLAUDE.md`, `ROADMAP.md` (étape 4 : transport USB et échange cochés « Fait en S19 », S20 restant).

- [ ] **Step 1 : tests qui échouent** — cartes (relié, non relié, nouvel écran, cassé) ; chaque action (renommer, cocher/décocher, oublier, libérer, reprendre, exclure, autoriser, essayer, réessayer) avec les refus de sécurité habituels (Origin, jeton, méthode, corps) et 409 ; Statut ; `/api/instantane?ecran=` (inconnu → 404).
- [ ] **Step 2 :** FAIL. **Step 3 :** implémenter + docs. **Step 4 :** `./dev.sh test -race`, `./dev.sh build` → PASS ; essai isolé (`AGENT_BEACON_HOME`, port libre, menubar/opencode/quotas désactivés, `-demo`) avec un faux écran branché sur un pty (`pty.Pair` + `usb_en_plus` n'est pas utilisable sans VID réel : tester via une fiche créée par un test ou une commande de dev si elle existe, sinon montrer les fiches et l'aperçu) ; capture ; ne jamais toucher au service ni au vrai dossier de config.
- [ ] **Step 5 :** commit `feat: onglet Afficheurs avec les fiches des écrans`.
