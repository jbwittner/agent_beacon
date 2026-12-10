# Détail d'une session à la demande

Conception de l'entrée « Détail d'une session façon transcript sur le CrowPanel » du « Plus tard » de la [feuille de route](../../../ROADMAP.md) (planche E de la [conception du style terminal](2026-12-10-crowpanel-tui-design.md), reportée en S31), élargie à la page de suivi. Discutée en séance le 10 décembre 2026.

## Intention

Toucher une session sur le CrowPanel, ou cliquer dessus dans la page de suivi, doit dire **où elle en est** : ce qu'on lui a demandé, ce qu'elle vient de faire, ce qu'il lui reste, ce qu'elle a dit en dernier. Aujourd'hui le détail d'une session sans demande n'affiche que le titre, une ligne projet · branche · modèle · contexte et « Rien en attente pour cette session. » ; la page n'a rien au clic.

Règle de l'auteur : **ces informations ne remontent que quand on les demande**, c'est-à-dire quand une vue a ouvert la session. Rien n'est envoyé en plus, et rien n'est demandé en plus à un outil, tant que personne ne regarde. Côté Claude, le transcript est **déjà** lu en continu par la source (titre, modèle, contexte) : le détail y est extrait au passage, dans un résumé borné en mémoire, sans aucune lecture disque de plus (choix de l'auteur après la relecture).

## Objectifs

Pour la session ouverte, sur la page et sur le CrowPanel, rafraîchi tant qu'elle reste ouverte :

1. **Dernier prompt** de l'utilisateur.
2. **5 dernières actions** : outil, argument court, ✓ / ✗ / en cours, durée.
3. **Tâches** de l'agent : progression « 3/7 », éléments ✓ fait · ● en cours · ○ à faire.
4. **Dernière phrase** de l'agent.
5. **Sous-agents actifs** : description, depuis quand.
6. **Mode** : plan, éditions acceptées, auto…
7. **Fichiers touchés** : nombre, derniers chemins, +N −M quand l'outil le dit.

Pour Claude Code (CLI et Desktop) et opencode (CLI et Desktop).

## Non-objectifs

- **Coût** en euros ou en dollars : écarté par l'auteur (abonnements, chiffre fictif pour Claude).
- **Totaux de tokens** : le contexte en % est déjà montré, rien de plus.
- **Écran rond** : il n'annonce pas la rubrique, rien ne change pour lui.
- **Agir** depuis le détail (répondre à une question, approuver un plan, envoyer un message) : F13 / F14, plus tard.
- **Historique complet** des actions ou défilement du transcript : 5 actions, pas plus.
- Contenu des sorties d'outil, diffs ligne à ligne : jamais.

## Anti-objectifs (échec même si « ça marche »)

- Une **requête opencode** ou une **ouverture de fichier** de plus pour une session que personne n'a ouverte ; un **octet de détail** dans un instantané sans focus.
- Un résumé Claude **non borné** : sa taille ne dépend pas de la longueur de la session (listes plafonnées).
- Un instantané qui **dépasse `max_bytes`** ou qui fait sortir une demande en attente parce que le détail a pris la place.
- Une demande ou une notification **retardée** vers un écran parce que son détail se calcule.
- Le serveur ou le CrowPanel **plus lent** quand un détail est ouvert (boucle d'une source bloquée, page qui gèle, carte qui saccade).
- Un texte de prompt ou d'action qui casse l'affichage (ligne trop longue, retour à la ligne, caractère de contrôle, rappel système glissé dans le prompt).
- Une boîte de permission moins lisible qu'aujourd'hui : quand une demande attend, **elle passe avant** le transcript.

## Approches

| Approche | Ce qu'elle donne | Retenue |
| --- | --- | --- |
| **A — Détail à la demande** : capacité optionnelle `Detail` des sources, appelée seulement pour une session ouverte ; écran → `focus`, rubrique dans les instantanés de sa liaison ; page `?session=` | rien n'est envoyé ni demandé à un outil quand personne ne regarde ; rafraîchi avec le flux existant | **oui** (choix de l'auteur) |
| B — Suivi continu de tout dans les sources, envoyé seulement à l'ouverture | requêtes opencode permanentes pour toutes les sessions : contredit « que quand je le demande » | non |
| C — Question / réponse ponctuelle : `detail_request` de l'écran, message `detail` à part hors instantané | instantané inchangé, mais pas de rafraîchissement sans redemander ; deuxième chemin à côté de la réduction à la taille | non |

**Révision après relecture** (choix de l'auteur) : dans A, la source Claude devait relire tout le transcript au premier clic. Or elle le lit déjà en entier au démarrage puis par morceaux toutes les 5 s. Le détail Claude est donc extrait **par cette lecture existante** dans un résumé borné, et seulement **envoyé** à la demande ; opencode reste interrogé à la demande. Conséquence : pas de lecteur à créer ni à oublier, pas de compte des lecteurs dans le cœur, détail instantané à l'ouverture.

## Ce que l'auteur a décidé

- Les sept informations des objectifs, sans coût.
- Approche A, avec l'extraction Claude dans la lecture existante du transcript.
- Envoi (et requêtes opencode) **uniquement quand une vue a ouvert la session**.
- Des tests, sur des données réelles anonymisées.

Le reste est marqué « mon choix » ou laissé au constructeur.

## Constats sur les données réelles

Relevés le 10 décembre 2026 sur les transcripts de l'auteur (Claude Code 2.1.3xx, Desktop et CLI) et son service opencode 2.4.4. Formats non documentés : la lecture reste tolérante, comme celle du transcript aujourd'hui.

**Claude Code** (`transcript_path`, JSONL) :

- Ligne `{"type":"last-prompt","lastPrompt":"…"}` écrite par Claude à chaque prompt : le dernier prompt tel qu'affiché, sans rappel système.
- Lignes `assistant` : `message.content[]` de types `text`, `thinking`, `tool_use` (`id`, `name`, `input`).
- Lignes `user` : `message.content[]` de type `tool_result` (`tool_use_id`, `is_error`) avec `toolUseResult` à côté (selon l'outil : `stdout`/`stderr`/`interrupted`, `filePath` + `structuredPatch`, `isAsync` + `agentId` + `status` pour un sous-agent lancé en fond…) ; `permissionMode` (« auto », « plan »…) sur les lignes `user` de prompt.
- Sous-agent : `tool_use` `Agent` (`description`, `subagent_type`, `run_in_background`) ; synchrone : fini à son `tool_result` ; en fond : le `tool_result` arrive tout de suite (`isAsync`), la fin arrive plus tard dans un message `user` dont le texte commence par `<task-notification>` et porte `<tool-use-id>`. Transcripts propres dans `<session>/subagents/agent-*.jsonl` (inutiles ici).
- Tâches : dans Desktop, l'outil `mcp__ccd_turn__update_plan` (`items[]` `{content, status}` remplace la liste ; `advance`, `done: [n]`, `start: n` la font avancer, numéros à partir de 1) ; dans la CLI, `TaskCreate` / `TaskUpdate` (et `TodoWrite` dans les versions plus anciennes, `todos[]` complet).
- Fichiers : `tool_use` `Edit`, `Write`, `NotebookEdit` (`file_path` / `notebook_path`).

**opencode** (service local, mêmes identifiants que la source) :

- `GET /api/session/{id}/message?limit=N&order=desc` : messages typés `user` (`metadata.displayText` = prompt affiché, `text` brut avec rappels), `assistant` (`agent` = build / plan…, `content[]` de types `reasoning`, `text`, `tool` — `name`, `state.status`, `state.input`, `time.created|ran|completed` en ms), `system`, `synthetic` (résultat de sous-agent en fond, `metadata.childID`, `metadata.state`), `idle`.
- Outils vus : `shell`, `read`, `grep`, `execute`, `edit`, `write`, `subagent`, `skill`, `question`, `webfetch`, `bash`. **Aucun `todowrite`** dans les 15 dernières sessions : les tâches opencode sont à confirmer en séance (voir « Laissé au constructeur »).
- `GET /api/session/{id}/diff` : `[{file, additions, deletions, status, patch}]` sur toute la session.
- Sous-agents : sessions enfants (`parentID`), déjà suivies par la source sans être publiées.

## Conception

### Vue d'ensemble

```mermaid
sequenceDiagram
    participant E as CrowPanel
    participant L as link (liaison)
    participant C as core
    participant S as source (claude-code / opencode)
    participant P as page
    Note over S: claude-code : résumé tenu par la lecture existante du transcript<br/>opencode : rien tant que Detail n'est pas appelé
    E->>L: focus {session_id}
    L->>E: snapshot (dernier détail connu, ou chargement)
    loop tant que le focus est posé
        L-)C: Detail(id), hors de la boucle de la liaison
        C->>S: Detail(ctx, id local)
        S-->>C: SessionDetail
        C--)L: SessionDetail
        L->>E: snapshot + focus{…} (seulement s'il a changé, 2 s au plus souvent)
    end
    E->>L: focus {}
    P->>C: Detail(id) à chaque rendu de /?session=id
```

### Cœur — `internal/core`

- Nouveau type **`SessionDetail`** (modèle commun, sans texte d'affichage) :
  - `Prompt string` ; `Said string` (dernière phrase) ; `Mode string` (valeur brute de l'outil : `default`, `plan`, `acceptEdits`, `auto`, `bypassPermissions`, ou l'agent opencode `build`, `plan`…).
  - `Actions []Action` (au plus 5, la plus récente en dernier) : `Tool`, `Arg` (une ligne), `Status` (`running` | `ok` | `error`), `Started`, `Ended time.Time` (zéro : en cours).
  - `Tasks []Task` : `Text`, `Status` (`todo` | `active` | `done`) ; `nil` = l'agent n'a pas de liste, vide = liste vidée.
  - `Agents []SubAgent` (actifs seulement) : `Description`, `Kind` (`subagent_type`, agent opencode), `Started`.
  - `Files []File` (les plus récemment touchés en premier, au plus 5) + `FilesCount int` : `Path` (relatif au dossier de la session quand il est dedans), `Added`, `Removed` (-1 : inconnu).
  - `Updated time.Time`.
- Interface optionnelle **`Detailer`** qu'une source peut implémenter : `Detail(ctx, id string) (SessionDetail, error)`, appelable depuis n'importe quelle goroutine, rapide (pas d'entrée-sortie pour Claude ; requêtes bornées par `ctx` pour opencode). `core.Capabilities` gagne `Detail bool` (lu une fois à l'ajout de la source, constant) pour la page (« pas de détail pour cette source »).
- **`core.Detail(ctx, id)`** : route `<source>/<id>` comme `Decide`, `ErrUnknownSession` pour une session inconnue (fermée), `ErrNoDetail` (nouveau) si la source n'a pas la capacité ou est arrêtée.
- Pas de compte des lecteurs ni de `Forget` (révision) : Claude ne garde qu'un résumé borné par session, libéré avec la session ; opencode n'a qu'un cache de 2 s qui expire seul.

### Source Claude — `internal/sources/claude`

- **Aucune lecture nouvelle** : le `record` du lecteur existant (`transcript.go`, lu en entier au premier passage puis par morceaux après chaque événement et toutes les 5 s, dans la boucle de la source) décode en plus `message.content[]`, `toolUseResult`, `permissionMode` et les lignes `last-prompt` ; un accumulateur **`activity`** à côté de `transcriptInfo` en tire le résumé.
- **Bornes** du résumé (taille indépendante de la longueur de la session) : 5 dernières actions terminées ; appels sans résultat gardés au plus 64 (les plus anciens oubliés) ; liste de tâches au plus 50 éléments ; sous-agents en cours au plus 16 ; ensemble des fichiers au plus 1 000 chemins (au-delà, `FilesCount` continue de compter sans retenir le chemin) et 5 derniers gardés ; textes coupés à la lecture (prompt, phrase : 1 000 octets avant la coupe d'affichage ; argument : 512).
- **Partage** : la boucle de la source est seule à écrire ; après chaque passage qui change le résumé, elle en publie une copie (valeur, pas de pointeur partagé) sous un verrou court de la source ; `Detail` lit cette copie, sans entrée-sortie, jamais en attente de la boucle. Résumé libéré avec la session (fermeture, pierre tombale).
- Lignes antérieures au démarrage du serveur : lues comme aujourd'hui au premier passage, donc tâches, fichiers et sous-agents sont justes dès l'amorçage.
- Extraction (fil principal seulement, `isSidechain` faux) :
  - **Prompt** : dernier `last-prompt` ; à défaut, dernier texte `user` qui n'est ni un `tool_result` ni un `<task-notification>`, débarrassé des blocs `<system-reminder>…</system-reminder>`.
  - **Mode** : `permissionMode` de la dernière ligne `user` qui en porte un.
  - **Actions** : `tool_use` appariés à leur `tool_result` par `id` ; `error` si `is_error` ou `toolUseResult.interrupted` ; durée = horodatage du résultat − celui de l'appel. **Outils masqués** : `mcp__ccd_*` (comme pour les demandes ; le plan apparaît dans les tâches), `ToolSearch` (mon choix : bruit). Argument court par outil : `Bash` → `command` ; `Read` / `Edit` / `Write` / `NotebookEdit` → nom du fichier ; `Grep` / `Glob` → `pattern` ; `Agent` → `description` ; `WebFetch` → hôte ; `WebSearch` → `query` ; `Skill` → `skill` ; `mcp__<serveur>__<outil>` → outil « `<outil>` » et argument vide ; autres → premier champ texte de l'entrée. Une ligne, caractères de contrôle remplacés par des espaces.
  - **Tâches** : rejoue `update_plan`, `TaskCreate` / `TaskUpdate` et `TodoWrite` dans l'ordre du transcript (la liste de l'outil le plus récent gagne).
  - **Dernière phrase** : dernier bloc `text` d'une réponse `assistant` ; dernier paragraphe non vide.
  - **Sous-agents** : `Agent` sans `tool_result` (synchrone en cours), ou `isAsync` sans `<task-notification>` portant son `tool-use-id`. `Started` = horodatage de l'appel.
  - **Fichiers** : chemins des `Edit` / `Write` / `NotebookEdit` réussis, dédoublonnés, le plus récent d'abord ; `Added` / `Removed` comptés depuis `structuredPatch` quand il est là, sinon -1.

### Source opencode — `internal/sources/opencode`

- `Detail` interroge le service à la demande : messages récents (`limit` assez grand pour remonter au dernier `user`, mon choix 50, plus si le dernier `user` n'y est pas, au plus 200), `/diff`, et l'état des sessions enfants déjà connu de la source.
- **Cache de 2 s** par session (mon choix) : plusieurs liaisons et la page ne déclenchent pas plusieurs rafales de requêtes ; une entrée expirée est retirée au prochain appel ou à la fermeture de la session, jamais rafraîchie sans appel.
- Correspondances : prompt = `metadata.displayText` du dernier `user` (sinon `text` sans `<system-reminder>`) ; mode = `agent` du dernier `assistant` ; actions = parts `tool` (`running` / `completed` / `error` d'après `state.status`, durée `completed − ran`) ; argument : `shell` / `bash` / `execute` → commande, `read` / `edit` / `write` → fichier, `grep` → motif, `subagent` → description, sinon premier champ texte ; dernière phrase = dernière part `text` ; sous-agents = enfants en cours ; fichiers = `/diff` (le plus récent d'abord n'étant pas connu, ordre du service).
- Service injoignable : `Detail` rend une erreur, la vue affiche « détail indisponible », rien n'est retenté avant le prochain instantané.

### Règles d'affichage — `internal/display`

Textes français calculés par le serveur, comme le reste (mon choix, cohérent avec la règle « conclusions côté serveur ») :

- `ModeText` : `default` → vide (rien à signaler), `plan` → « plan », `acceptEdits` → « éditions acceptées », `auto` → « auto », `bypassPermissions` → « sans permission » (niveau d'alerte, en ambre), opencode `build` → vide, autre agent → son nom.
- Durées d'action : « 0,2 s », « 12 s », « 1:20 », « 1 h 05 » ; en cours : depuis le début, recalculé à chaque instantané.
- `TaskProgress` : « 3/7 ».
- Coupe des textes : prompt et dernière phrase à 300 caractères, argument à 120, chemins coupés par le début (« …/internal/core/model.go ») ; toujours sur des frontières UTF-8.

### Protocole — `protocol/README.md`, `internal/protocol`

Reste en **v1** (champs inconnus ignorés des deux côtés).

- **Message de l'afficheur `focus`** : `{"type":"focus","session_id":"claude-code/abc"}` ouvre, `{"type":"focus","session_id":""}` ferme. Une seule session à la fois par liaison ; un nouveau `focus` remplace l'ancien. Le serveur oublie le focus à la perte de liaison et à chaque nouveau `hello` ; l'écran le renvoie après chaque `hello` s'il a encore un détail ouvert.
- **Nouvelle rubrique `session_focus`** dans le catalogue, annoncée dans `hello.sections` par le CrowPanel seulement ; case à cocher dans la fiche de l'écran comme les autres. Sans la rubrique cochée et annoncée, `focus` est ignoré.
- **Champ `focus` de l'instantané** : absent sans focus ; sinon :

```json
{
  "session_id": "claude-code/abc",
  "available": true,
  "reason": "",
  "mode": "plan",
  "mode_alert": false,
  "prompt": "ajoute le détail de session…",
  "said": "La conception est écrite dans docs/…",
  "actions": [{"tool": "Bash", "arg": "go test ./...", "status": "ok", "duration": "2,1 s", "since_s": -1},
              {"tool": "Agent", "arg": "Builder check", "status": "running", "duration": "", "since_s": 80}],
  "tasks": {"listed": true, "progress": "3/7", "items": [{"text": "Écrire la conception", "status": "active"}], "more": 0},
  "agents": [{"description": "Builder check", "kind": "general-purpose", "since_s": 80}],
  "files": {"count": 5, "items": [{"path": "…/core/model.go", "change": "+12 −3"}]}
}
```

  Forme réalisée en S35 (référence : `protocol/README.md`, exemple `snapshot-focus.json`) : les durées qui courent sont des secondes (`since_s`) que l'écran fait avancer, les fichiers portent leur `change` déjà écrit, `tasks.listed` distingue « pas de liste » d'une liste vide.

  `available: false` (et le reste vide) : session fermée, source sans détail ou détail indisponible, avec `reason` (« session fermée », « détail indisponible »). Bornes : 5 actions, 10 tâches (`more` pour le reste), 4 sous-agents, 5 fichiers.
- **Réduction à la taille** : le focus est demandé par l'utilisateur, il passe **avant les sessions au repos et les sessions actives** mais **après les demandes et la première notification** (mon choix). Dans le plan de réduction, on retire d'abord les fichiers, puis les tâches au-delà de 3, puis les actions au-delà de 2, puis on raccourcit prompt et phrase, avant de retirer la moindre session ; une demande en attente n'est jamais retirée pour lui.
- **Session ouverte épinglée** (après relecture) : tant qu'elle est le focus de la liaison, sa ligne `sessions[]` n'est **jamais** retirée par la réduction. Sinon le CrowPanel, qui ferme le détail quand la session disparaît de l'instantané (`DetailState`), le fermerait tout seul, et l'en-tête du détail (titre, projet, branche, modèle) viendrait à manquer. `Stream` reçoit donc l'identifiant épinglé avec le focus.
- Exemples : `protocol/examples/focus.json` (message de l'écran), `snapshot-focus.json` (instantané construit depuis un état fixé, régénéré par `-update`), cités dans le README.

### Liaison — `internal/link`

- `decision` / `dismiss` / `ping` gagnent `focus` : session gardée dans l'état de la liaison (goroutine de la liaison seulement), oubliée au `focus` vide, à la perte de liaison et au nouveau `hello`.
- **L'instantané n'attend jamais le détail** (après relecture ; aujourd'hui `send()` construit et écrit dans la goroutine de la liaison, et `Stream.Last()` sert au contrôle des décisions) : chaque instantané part tout de suite avec le **dernier détail connu** de la liaison (`Input.Focus`, `available: false` + « chargement… » avant le premier).
- **Rafraîchissement** : un changement du résumé Claude ne prévient pas le cœur (sinon chaque ligne de transcript de n'importe quelle session réveillerait la page et toutes les liaisons) ; c'est donc la vue ouverte qui relit : **toutes les 2 s tant que le focus est posé** (mon choix), à chaque changement du cœur, et aussitôt après un `focus`, la liaison lance `core.Detail` dans une goroutine (une seule à la fois, délai 1 s) ; le résultat revient dans la boucle de la liaison par un canal. **S'il diffère** du dernier détail connu (comparaison des textes affichés, durées comprises), un nouvel instantané part, **au plus un toutes les 2 s** dû au détail (mon choix) ; s'il est identique, rien n'est envoyé. Un résultat arrivé après un changement de focus est jeté.

### Page de suivi — `internal/web`

- Un clic sur une ligne de session (En cours, au repos) est un **lien** vers `/?session=<id>` (pas de JS ajouté, comme les périodes de l'onglet Quotas) ; le flux devient `/events?session=<id>` et pousse un nouvel événement **`detail`** (fragment `#detail`, envoyé seulement quand son HTML change, comme les autres). Le rendu complet de la page et chaque rendu du flux appellent `core.Detail` ; rien à retenir ni à libérer côté page. Avec `?session=`, le flux se rend aussi **toutes les 2 s** (seul `detail` change alors, les morceaux identiques ne repartent pas), pour la raison donnée à la liaison.
- Panneau sous le tableau (mon choix : sous la ligne serait mieux mais casse le tri client et le filtre) : mêmes sept blocs que le CrowPanel, plus de place, « Fermer » = lien vers `/`. Session fermée : « Session fermée » et le lien de fermeture.
- Ligne de la session ouverte marquée (`aria-current`).
- `/api/etat` ne change pas.

### CrowPanel — `displays/common`, `displays/crowpanel-p4`

- `displays/common/protocol.*` : `encode_focus(session_id)`, décodage du champ `focus` (absent = pas de détail ; types stricts comme le reste ; un champ du protocole non lu par le C++ fait échouer les tests d'exemples).
- `Link` : `focus(id)` (gardé, renvoyé après chaque `hello`, `NotLinked` sinon), `focus("")` à la fermeture.
- `DetailState` (S32), qui ne tient pas de `Link` aujourd'hui, reçoit un rappel d'envoi : `focus(id)` à l'ouverture d'une session, `focus("")` à la fermeture et au `reset`.
- **Vue** : quand la session ouverte **n'a ni permission ni question**, le bloc « Rien en attente pour cette session. » est remplacé par le transcript ; **avec une demande**, la boîte de permission reste telle quelle (aucun transcript ajouté, mon choix : lisibilité de la décision). **Ouvert depuis une notification terminé / échec** (sans doute le chemin le plus courant : voir ce que l'agent a conclu) : le transcript, avec le bouton **Acquitter** en bas à droite à la place habituelle (mon choix, proposé à l'auteur). Esquisse 1024×600, style terminal, JetBrains Mono 14, lignes de 21 px :

```
┌ ● en cours · Claude · Desktop ────────────────────────────── esc ┐
│ Détail de session à la demande                     mode : plan    │
│ agent_beacon · main · opus-5-5 · Desktop · 12 min                 │
│ ❯ ajoute le détail de session sur le CrowPanel et la page, avec   │
│   les tests…                                                      │
│ ┌ actions ──────────────────────────┐ ┌ tâches · 3/7 ───────────┐ │
│ │ ⏺ Bash(go test ./...)     ✓ 2,1 s │ │ ✓ Examiner les sources  │ │
│ │ ⏺ Edit(detail.cpp)        ✓ 0,1 s │ │ ✓ Cadrer le besoin      │ │
│ │ ⏺ Read(model.go)          ✓ 0,0 s │ │ ● Écrire la conception  │ │
│ │ ⏺ Agent(Builder check)    … 1:20  │ │ ○ Faire relire          │ │
│ │ ⏺ Bash(./dev.sh test)     ✗ 8,4 s │ │ +3                      │ │
│ └───────────────────────────────────┘ └─────────────────────────┘ │
│ ┌ sous-agents · 1 ──────────────────┐ ┌ fichiers · 5 ───────────┐ │
│ │ Builder check · general · 1:20    │ │ …/core/model.go  +12 −3 │ │
│ └───────────────────────────────────┘ │ …/link/link.go    +4 −1 │ │
│ ⏺ La conception est écrite ; un relecteur la lit avant que je…    │
└───────────────────────────────────────────────────────────────────┘
* 3 en cours · 1 attend · 2 au repos                    (barre d'état)
```

  Cadres absents quand vides (pas de « sous-agents · 0 ») ; `available: false` → une ligne grise avec la raison ; avant le premier focus reçu : « * chargement… ». Mode `bypassPermissions` en ambre. Couleurs : ✓ `kAllow`, ✗ `kRed`, en cours `kAmber`, reste `tui::` existant. Pas de flex, positions calculées (comme S31).
- `ui/hello.h` du CrowPanel annonce `session_focus`. Le rond ne change pas.
- **Fiche existante** : dans `afficheurs.json`, une rubrique absente d'une fiche est décochée ; seule une fiche créée par son premier `hello` coche tout ce qui est annoncé. La fiche actuelle du CrowPanel de l'auteur **ne recevra donc pas** `session_focus` après le flash : il faut cocher la case une fois dans l'onglet Afficheurs (mon choix, proposé à l'auteur : documenté dans `docs/afficheurs/crowpanel-p4.md` et `docs/installation.md`, plutôt qu'un changement général des fiches qui cocherait d'office toute nouvelle rubrique).
- Performance : le transcript est reconstruit seulement quand le contenu du focus change (empreinte, comme les pages).

## Tests (demande de l'auteur)

- **Fixtures réelles anonymisées** dans `server/internal/sources/claude/testdata/` et `server/internal/sources/opencode/testdata/` : extraits de vrais transcripts (Desktop avec `update_plan` et sous-agents en fond, CLI avec `TaskCreate`, prompt avec rappel système, ligne énorme, ligne illisible) et vraies réponses `message` / `diff` d'opencode ; textes et chemins remplacés, structure gardée.
- **Extraction** testée en tableaux : chaque information, appariement appel / résultat, outil en échec, interrompu, en cours, sous-agent synchrone et en fond (avant et après sa notification), tâches rejouées (`advance`, `done`, `start`, liste remplacée), outils masqués, coupe UTF-8.
- **Lecture existante** : le résumé suit les ajouts par morceaux (une action ajoutée après coup apparaît au passage suivant), fichier raccourci relu, **bornes tenues** sur une session synthétique de 100 000 actions et 5 000 fichiers (taille du résumé constante — anti-objectif), autant d'ouvertures de fichier qu'avant (test qui les compte), `Detail` ne bloque pas pendant un passage de la boucle, résumé libéré à la fermeture.
- **opencode** : serveur de test (`httptest`) ; **aucune requête sans `Detail`** (anti-objectif), cache de 2 s, service coupé.
- **Cœur** : routage, session fermée (`ErrUnknownSession`), source sans capacité ou arrêtée (`ErrNoDetail`).
- **Protocole** : exemples relus strictement et réencodés à l'identique ; réduction : un focus énorme ne fait jamais sortir une demande, la session épinglée n'est jamais retirée, rien ne dépasse `max_bytes` ; aucun champ `focus` sans focus.
- **Liaison** : `focus` refusé sans la rubrique, oublié à la perte et au `hello` ; un `Detail` lent (source factice qui bloque) ne retarde ni l'instantané ni une demande ; instantané dû au détail seulement s'il a changé et au plus toutes les 2 s (horloge factice) ; résultat jeté après un changement de focus.
- **Page** : `/?session=` rend le panneau, `/events?session=` pousse `detail`, session inconnue → « Session fermée », aucun appel `Detail` sans `?session=`.
- **C++** (`./dev.sh test-common`) : décodage du champ `focus` contre l'exemple, `encode_focus`, `Link` renvoie le focus après un `hello`, `DetailState` envoie et retire le focus (ouverture, fermeture, `reset`), y compris ouvert depuis une notification terminé.
- **Scénario** `displays/scenarios/crowpanel-transcript.txt` + captures (`transcript`, `transcript-vide`, `transcript-indisponible`, `transcript-plein`, `transcript-termine` avec Acquitter) relues par l'auteur.
- **Bout en bout** : `./dev.sh e2e sim` gagne un cas « focus envoyé par le simulateur console → rubrique reçue » (la source démo implémente `Detailer` avec un détail scripté) ; `./dev.sh e2e claude` vérifie qu'une vraie session donne un prompt et au moins une action.

## Doc (même changement)

`protocol/README.md` (message, rubrique, réduction), `docs/serveur.md` (cœur, sources, liaison), `docs/sources.md` (ce qui est lu, quand), `docs/interface.md` (panneau, captures), `docs/afficheurs/crowpanel-p4.md` (vue, captures), `docs/afficheurs/commun.md` (`Link::focus`), `docs/decisions.md` (D80 : détail envoyé et demandé à opencode seulement quand une vue a ouvert la session, extrait côté Claude par la lecture existante dans un résumé borné ; D81 : le focus passe après les demandes dans la réduction et sa session est épinglée ; D82 : l'instantané n'attend jamais le détail), `docs/installation.md` (case `session_focus` à cocher sur une fiche existante), `ROADMAP.md` (ligne du « Plus tard » remplacée par les sessions ci-dessous), `CLAUDE.md`.

## Découpage proposé

| | Contenu | Fin de session : on vérifie que… |
| --- | --- | --- |
| S34 | Cœur (`SessionDetail`, `Detailer`), source Claude (résumé tenu par la lecture existante, bornes), règles d'affichage, panneau de la page | sur la page, cliquer une vraie session Claude Desktop montre les sept blocs à jour ; bornes et ouvertures de fichier tenues (tests) |
| S35 | Source opencode, protocole (`focus`, rubrique, réduction, exemples), liaison, source démo, et (avancé de S36 pour le test `e2e sim`) `displays/common` + simulateur console | page avec une vraie session opencode ; `e2e sim` avec le focus |
| S36 | Vue du CrowPanel (`DetailState` qui pose et retire le focus), scénario et captures, carte, doc finale | sur la carte, toucher une session montre son transcript qui avance ; captures relues |

## Laissé au constructeur

- Le format exact des entrées `TaskCreate` / `TaskUpdate` (à relever sur un vrai transcript CLI avant d'écrire le rejeu) et les tâches opencode (`todowrite` ou autre, à relever en lançant une vraie session qui en crée ; sans source de tâches, `Tasks` reste `nil` et le cadre n'apparaît pas).
- Le découpage précis des fichiers Go (nouveaux fichiers `detail.go` par paquet attendus) et des fichiers C++ (`ui/transcript.*` attendu).
- Les positions au pixel de la vue CrowPanel dans l'esquisse ci-dessus.
