# Sources

Une **source** branche un outil d'agent sur le cœur du serveur : elle publie ses sessions et ses demandes, et exécute les décisions qu'on lui confie (interface `core.Source`, voir [docs/serveur.md](serveur.md#cœur)). Ce document décrit chaque source réelle ; la source de démonstration (`-demo`) et la source factice des tests sont décrites dans [docs/serveur.md](serveur.md#modules).

| Source | Outil | Arrivée | Répond aux permissions |
| --- | --- | --- | --- |
| `claude-code` | Claude Code : CLI, Desktop, autonome (`claude -p`) | S8 (réception des hooks), S9 (transcript, installation des hooks) | oui |
| `opencode` | opencode : TUI (CLI) et Desktop, par leur service local commun | S12 (suivi), S13 (réponses) | oui (`once` / `reject`, jamais `always`) |

Les quotas des abonnements (Claude, Copilot) ne sont pas une source du cœur, mais ils lisent aussi des identifiants des outils : voir [Quotas](#quotas-claude-et-copilot).

## Claude Code

Paquet `internal/sources/claude`, programme `beacon-hook` (`server/cmd/beacon-hook`). Choix tranché par l'essai S1 ([docs/essais/hooks-claude.md](essais/hooks-claude.md)) : des hooks `command` vers un petit binaire, parce que les hooks HTTP de Claude Code ne sont pas silencieux quand le serveur est arrêté et ne reçoivent pas `SessionStart`.

```mermaid
sequenceDiagram
    participant C as Claude Code (CLI, Desktop, -p)
    participant H as beacon-hook
    participant S as Serveur (POST /hook/claude)
    participant D as Afficheur ou agent-beacon decide
    C->>H: événement (entrée standard)
    H->>S: POST + jeton local (acces.json)
    alt événement d'état (async)
        S-->>H: 200 vide
    else PermissionRequest
        Note over S: demande ouverte, montrée sur la page
        alt décision
            D->>S: allow_once / deny (+ message)
            S-->>H: hookSpecificOutput allow / deny
            H-->>C: sortie standard : décision appliquée
        else délai du serveur (requests.timeout_s)
            S-->>H: 200 vide
            Note over C: le dialogue normal reste seul juge
        else répondue dans le dialogue de Claude
            C->>H: PostToolUse, Stop, UserPromptSubmit… (autres hooks)
            Note over S: demande retirée ; le hook qui attend reçoit une réponse vide
        end
    end
```

### beacon-hook

- Déclaré pour chaque événement dans `settings.json` (`agent-beacon hooks` affiche le bloc, voir plus bas). Il lit l'événement sur l'entrée standard, lit l'adresse et le jeton du serveur dans `acces.json` (dossier de cache, droits 0600 ; écrit par le serveur une fois son port pris, retiré à l'arrêt), poste l'événement à `POST /hook/claude` et recopie la réponse sur sa sortie standard.
- **Ne décide jamais rien** : serveur arrêté, fichier d'accès absent ou trop ouvert, erreur, réponse vide ou qui n'est pas du JSON → rien sur la sortie, code 0, et Claude Code continue comme sans lui. Rien n'est écrit sur la sortie d'erreur.
- Attente : PermissionRequest aussi longtemps qu'il le faut (garde-fou de 15 min ; le serveur rend la main à son délai, Claude tue le hook au sien), les autres événements 3 s.
- Il recopie `CLAUDE_CODE_ENTRYPOINT` de son environnement dans l'en-tête `X-Beacon-Entrypoint`, d'où une première origine de la session (`cli` → Terminal, `claude-desktop` → Desktop, `sdk-cli` → Autonome). Cette variable est héritée : un `claude` lancé depuis une session Desktop se dit Desktop. Le transcript prend ensuite le relais (plus bas), sans lever ce cas : Claude y écrit lui-même l'origine héritée.

### Événements

| Événement | Effet |
| --- | --- |
| `SessionStart` | session créée ou reprise, état `done` (attend un message) ; modèle lu s'il est donné |
| `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PermissionDenied` | état `running` |
| `PermissionRequest` | demande ouverte (voir plus bas), état `waiting` tant qu'elle l'est |
| `Notification` | `idle_prompt` : état `done` (sauf sous-agent de fond, ci-dessous) ; les autres sont ignorées |
| `Stop` | état `done`, sauf si Claude se dit encore `busy` dans `sessions/<pid>.json` : un sous-agent lancé en tâche de fond travaille encore (le tour de la session est fini, pas son travail) ; elle reste `running`, sans notification « terminé », jusqu'à ce que le relevé (toutes les 5 s) lise `idle`. Une simple commande de fond laisse Claude `idle` dès la fin du tour (relevé sur 2.1.341). Sans cela la session passait « terminée » puis clignotait au gré des outils du sous-agent |
| `StopFailure` | état `failed` (erreur d'API : quota, modèle introuvable…) ; un outil en échec (`PostToolUseFailure`) n'est pas un échec de session |
| `SessionEnd` | session fermée, ses demandes retirées ; pendant 10 min, ni réamorcée par un `sessions/<pid>.json` pas encore retiré, ni recréée par un événement asynchrone arrivé en retard (seul un `SessionStart`, reprise par `claude --resume`, la fait revenir) |
| autres (`SubagentStop`…) | session créée si inconnue, état inchangé |

Certains de ces événements retirent aussi les demandes répondues dans Claude (voir plus bas). Une session inconnue qui envoie un événement est créée (sessions ouvertes avant le serveur). Projet : dernier dossier de `cwd`. Chaque événement fait relire le transcript de sa session (plus bas).

### Transcript

Claude Code écrit le fil de chaque session dans un fichier JSONL (`transcript_path` des hooks, sous `~/.claude/projects/<dossier>/<session>.jsonl` ; format non documenté). La source le lit **par morceaux** : après chaque événement de la session, et à chaque relevé (toutes les 5 s, sans rien relire si la taille n'a pas bougé), elle reprend à la dernière ligne complète lue ; une ligne en cours d'écriture attend le passage suivant, un fichier raccourci est relu depuis le début, une ligne de plus de 32 Mo (sortie d'outil énorme) est sautée sans être chargée. **Lecture tolérante** : ligne illisible, type inconnu ou champ absent sont ignorés ; ce qui manque reste vide sur la page.

| Information | D'où |
| --- | --- |
| Titre | `custom-title` (renommage, titre Desktop), sinon le `name` de `sessions/<pid>.json`, sinon `agent-name`, sinon `summary` (anciennes versions) |
| Modèle | `message.model` de la dernière réponse (`assistant`) ; sinon celui de `SessionStart` |
| Contexte | `input_tokens + cache_read_input_tokens + cache_creation_input_tokens` de la dernière réponse |
| Branche | `gitBranch` le plus récent (`HEAD` hors branche) |
| Origine | `entrypoint` : `cli` → Terminal, `claude-desktop` → Desktop, `sdk-cli`… → Autonome ; passe avant `sessions/<pid>.json` et l'en-tête de `beacon-hook`. **Limite** : un `claude` lancé depuis une autre session hérite de son `CLAUDE_CODE_ENTRYPOINT`, et Claude écrit cette origine héritée partout (transcript, `sessions/<pid>.json`, qui dit même `kind: interactive` pour un `claude -p`) ; constaté le 8 décembre avec un `claude -p` lancé depuis Claude Desktop, vu « Desktop », non autonome, et qui a donc eu son « Terminé ». Lancé depuis un vrai terminal, il est bien « Autonome » |
| Début | le plus tardif du premier horodatage du transcript et du lancement du processus (`startedAt`) : une session reprise (`--resume`) compte depuis la reprise, une session vidée (`/clear`) depuis son nouveau transcript. La page en tire la durée |
| Dernière activité | le plus récent de l'horodatage le plus récent du transcript (message, réponse, appel d'outil, sous-agents compris) et du dernier événement de hook reçu ; ne bouge pas quand le serveur redémarre |

Les réponses des sous-agents (`isSidechain`) et les messages produits par Claude Code lui-même (modèle `<synthetic>`) ne comptent ni pour le modèle ni pour le contexte. Un chemin de transcript n'est retenu que s'il est absolu, propre et finit en `.jsonl` ; il n'est que lu, pour ces quelques champs.

**Détail de la session** (S34, montré seulement quand une vue l'a ouverte : page `/?session=`) : la même lecture tire au passage un résumé de son activité, sans ouvrir aucun fichier de plus ; `Detail` (capacité `detail` de la source) en rend la dernière copie sans rien relire, et un changement du résumé ne réveille pas le cœur (la vue ouverte relit toutes les 2 s). Fil principal seulement (`isSidechain` ignoré).

| Information | Tirée de |
| --- | --- |
| Dernier prompt | ligne `last-prompt` ; à défaut, dernier texte de l'utilisateur qui n'est ni un résultat d'outil, ni une `<task-notification>`, ni une ligne `isMeta`, blocs `<system-reminder>` retirés |
| Mode | `permissionMode` des lignes de prompt (`default`, `plan`, `acceptEdits`, `auto`, `bypassPermissions`) |
| Actions | `tool_use` appariés à leur `tool_result` (`is_error` ou `interrupted` = échec), durée entre les deux horodatages ; masqués : `mcp__ccd_*`, `ToolSearch` et les outils de liste de tâches (`TaskCreate`, `TaskUpdate`, `TaskList`, `TaskGet`, `TodoWrite`) ; argument court : commande de `Bash`, nom du fichier de `Read` / `Edit` / `Write`, motif de `Grep` / `Glob`, description d'`Agent`, hôte de `WebFetch`… |
| Tâches | `mcp__ccd_turn__update_plan` de Claude Desktop rejoué (`items`, `advance`, `done`, `start`), `TaskCreate` (identifiant pris dans son résultat) / `TaskUpdate`, `TodoWrite` |
| Dernière phrase | dernier paragraphe du dernier texte de l'assistant (pas les messages `<synthetic>`) |
| Sous-agents actifs | `Agent` sans résultat, ou lancé en fond (`isAsync`) tant qu'aucune `<task-notification>` ne cite son `tool-use-id` |
| Fichiers touchés | `Edit` / `Write` / `NotebookEdit` réussis, relatifs au `cwd` s'ils sont dedans ; +/- comptés sur `structuredPatch`, inconnus sinon |

**Bornes** (le résumé ne grossit pas avec la session) : 8 actions, 64 appels sans résultat (les plus anciens oubliés), 50 tâches, 16 sous-agents, 1 000 chemins retenus (au-delà, le nombre de fichiers continue de compter, approché : un fichier non retenu modifié de nouveau est recompté), 10 derniers fichiers ; prompt et dernière phrase coupés à 1 000 octets, argument à 512, sur une frontière de caractère.

**Sessions autonomes** (`claude -p`, SDK : `entrypoint` `sdk-…`, ou `kind` autre que `interactive` dans `sessions/<pid>.json`) : marquées `autonomous` (« autonome » sur la page). Leurs permissions sont montrées comme les autres ; les règles d'affichage (S10) ne leur feront pas de notification « terminé », personne n'étant devant l'écran.

### Amorçage par `sessions/<pid>.json`

Claude Code écrit `~/.claude/sessions/<pid>.json` pour chaque processus en marche (identifiant de session, dossier, `kind`, `entrypoint`, `name`, `status`, `startedAt` ; format non documenté) et le retire à sa sortie. Toutes les 5 s, la source relit ce dossier (lecture seule ; les fichiers `.key` voisins ne sont jamais ouverts) :

- **session vivante inconnue** (processus vivant, signal 0) → **amorcée** : ouverte avant le serveur, ou sans hooks installés. Son état vient du `status` du fichier (`busy` → `running`, `waiting` → `waiting`, sinon `done`) ; les hooks le tiennent ensuite, et `busy` garde `running` une session dont le tour est fini (sous-agent de fond, voir `Stop`). Son transcript est cherché à l'endroit où Claude le range (`projects/<dossier de travail, tout caractère autre que lettre ou chiffre changé en « - »>/<session>.jsonl`, sinon dans tous les projets) ;
- **session connue** → son processus lui est rattaché (et son `name`, s'il change dans Desktop) ;
- **processus mort** sans `SessionEnd` (Claude tué, plantage), ou **passé à une autre session** (`/clear`) → session fermée, ses demandes retirées (le hook qui attendait reçoit une réponse vide) ;
- fichier retiré mais processus encore vivant (sortie en cours), ou fichier illisible (en cours d'écriture) → rien ne change à ce relevé.

Sans hooks, on voit donc les sessions, leur titre, modèle, contexte… mais **pas leurs demandes** ni leurs changements d'état au fil de l'eau.

### Demandes

| Outil demandé | Sorte | Texte | Description |
| --- | --- | --- | --- |
| `Bash` | permission | la commande exacte (`rtk` compris s'il l'a réécrite) | `Bash · <description de l'agent>` |
| `Write`, `Edit`, `MultiEdit`, `Read`, `NotebookEdit` | permission | le chemin du fichier | le nom de l'outil |
| `WebFetch`, `WebSearch` | permission | l'adresse, la recherche | le nom de l'outil |
| outil MCP et autres | permission | nom de l'outil et arguments JSON | vide |
| `AskUserQuestion` | **question** | la première question | `AskUserQuestion · <en-tête> · N questions` |
| `ExitPlanMode` | **question** | la première ligne du plan | `ExitPlanMode · plan à approuver` |
| `mcp__ccd_*` | aucune | outils internes de Claude Desktop : réponse vide immédiate | |

Texte coupé à 2 000 caractères. Identifiants des demandes : `claude-code/r1`, `claude-code/r2`… (un compteur par lancement du serveur).

- **Permission** : seules les permissions d'outils sont décidables, en `allow_once` ou `deny` (jamais « toujours autoriser »). Réponse au hook : `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`, ou `"behavior":"deny","message":"…"` (message par défaut : « Refusé depuis Agent Beacon. ») ; Claude cite le message à l'agent. La première décision gagne ; une décision qui arrive quand le hook n'attend plus échoue (« le hook n'attend plus ») et la demande disparaît. Une décision abandonnée en route (client parti, délai de 30 s) est soit reprise avant que le hook la prenne (rien n'est décidé, la demande reste décidable), soit écrite et réussie : jamais « en échec » pour le serveur et appliquée par Claude.
- **Question et plan** : montrés, jamais décidés (pas de réponses possibles) ; Claude ne coupe pas leur hook quand on y répond, donc ils sont retirés par les mêmes règles que les permissions répondues dans Claude (ci-dessous) : `PostToolUse` du même outil (Claude ajoute les réponses aux arguments, qui ne sont donc plus les mêmes), fin du tour, nouveau message, fin de session ; un plan refusé avec un commentaire n'a que le `Stop` final. Réponse vide au hook.
- **Répondue dans Claude** (dialogue du terminal ou de Desktop) : Claude applique la réponse mais **ne tue pas toujours le hook** qui attend (constaté en S8 et par `./dev.sh e2e claude`, Claude Code 2.1.323 en terminal : il coupe le hook sur un refus — Échap —, pas sur une autorisation ; l'essai S1 concluait qu'il le coupe toujours). La demande est donc retirée à l'activité qui suit, avec deux règles seulement : `PostToolUse` ou `PostToolUseFailure` **du même appel** (même outil, mêmes arguments en JSON canonique, `rtk` compris puisque la demande montre déjà la commande réécrite) quand elle a été accordée ; `UserPromptSubmit`, `Stop` ou `StopFailure` (nouveau message, tour fini) dans tous les cas, refus compris. Rien d'autre : les hooks asynchrones arrivent parfois dans le désordre (le `PreToolUse` d'un appel après sa `PermissionRequest`), un autre outil peut tourner en parallèle, et `idle_prompt` pourrait arriver pendant qu'un dialogue reste ouvert (non vérifié) ; aucun ne retire une demande. Limites : une permission accordée pour une commande longue (`make` de 10 min) reste affichée jusqu'à son `PostToolUse` ; refusée dans le dialogue, jusqu'au message suivant (ou au délai du serveur). Une décision envoyée entre-temps est transmise sans effet, Claude ayant déjà sa réponse. Le hook reçoit alors une réponse vide, sans effet. Si Claude coupe le hook, la connexion coupée retire aussi la demande. Une décision envoyée après coup est refusée (demande inconnue).
- **Délai** : à `requests.timeout_s` (5 min par défaut), le cœur retire la demande et le hook reçoit une réponse vide ; la session reste `waiting` (le dialogue de Claude attend encore). Le hook est déclaré avec un délai plus long d'une minute (plafonné à 600 s), pour que ce soit toujours le serveur qui rende la main.
- Source arrêtée ou relancée : le hook rend la main sans décision ; au lancement suivant, la source republie ses sessions et demandes encore ouvertes.

### Installer les hooks

Une fois le service installé (ou mis à jour : l'ancien programme du service ne connaît pas ces commandes) :

```bash
./dev.sh install
```

```bash
./dev.sh hooks install
```

`agent-beacon hooks install` ajoute une entrée `beacon-hook` pour chacun des événements du tableau plus haut dans `~/.claude/settings.json` (ou `$CLAUDE_CONFIG_DIR/settings.json`, ou le fichier donné par `-settings`) :

- **le reste du fichier n'est pas touché** : autres réglages, hooks des autres outils (le `PreToolUse` de `rtk` reste en place, avant le nôtre), ordre des clés, caractères (`&`, `<`… gardés tels quels). Notre entrée est ajoutée dans un groupe à elle, sans `matcher` ; un retrait rend le fichier d'origine à l'octet près (vérifié sur le `settings.json` de l'auteur) ;
- une entrée est à nous si sa commande lance un programme nommé **`beacon-hook`**, quel que soit son dossier : installer deux fois ne change rien (aucune écriture), installer depuis un autre dossier (`.build` puis le service) ou après avoir changé `requests.timeout_s` **remplace** les entrées au lieu d'en ajouter ;
- avant chaque écriture, l'ancien fichier est **sauvegardé** dans le cache du serveur (`sauvegardes-settings-claude/settings-<date>.json`, droits 0600, 10 gardées) ; l'écriture est atomique (fichier temporaire puis renommage) et garde les droits du fichier ; un `settings.json` qui est un lien (dépôt de configuration) reste un lien, sa cible est réécrite ;
- un fichier illisible ou d'une forme inattendue (`hooks` qui n'est pas un objet…) n'est jamais réécrit : la commande s'arrête sur l'erreur.

`./dev.sh hooks status` dit si nos hooks sont **installés** (toutes les entrées, vers ce `beacon-hook`, avec les bons délais), **absents** ou **à mettre à jour** ; l'onglet Statut de la page le montre aussi. `./dev.sh hooks uninstall` les retire, et `./dev.sh uninstall` le fait avant de retirer le service. Les hooks restent en place quand le serveur est arrêté : `beacon-hook` se tait alors (aucune erreur, aucune attente). Les sessions déjà ouvertes prennent les hooks en compte quand Claude relit sa configuration ; au besoin, relancer la session.

**Ne pas cumuler** : si les hooks sont installés dans `~/.claude/settings.json`, ne pas déclarer aussi `beacon-hook` dans le `settings.json` d'un projet. Claude lancerait les deux, et chaque permission ferait deux demandes sur la page (constaté par l'e2e, qui lance donc Claude avec `--setting-sources project,local`).

`./dev.sh hooks` seul affiche le bloc, pour un essai limité à un projet :

```bash
mkdir -p ~/essai-beacon/.claude && ./dev.sh hooks > ~/essai-beacon/.claude/settings.json
```

`./dev.sh hooks` désigne le `beacon-hook` du service (`~/Library/Application Support/agent-beacon/beacon-hook`, chemin entre apostrophes pour le shell), sinon celui de `.build`. Puis `claude` (terminal) ou une session Desktop : la session apparaît dans l'onglet « En cours » de la page de suivi, et chaque permission avec son identifiant. Pour décider :

```bash
./dev.sh decide claude-code/r1 allow
```

```bash
./dev.sh decide -m "pas sur main" claude-code/r2 deny
```

`/hooks` dans Claude montre les hooks chargés et leur source. Si le service est désinstallé, retirer un `settings.json` d'essai écrit à la main : Claude ne trouverait plus `beacon-hook` (`./dev.sh uninstall` ne retire que ceux de `~/.claude/settings.json`).

Essai du 8 décembre (Claude Code 2.1.323, `claude -p --model haiku` dans un projet d'essai) : la permission `touch /tmp/…` apparaît sur la page en ~2 s, `decide … allow` → la commande s'exécute et Claude répond « OK » ; `decide -m … deny` → Claude recopie le message de refus mot pour mot ; une seconde décision sur la même demande est refusée.

### Tests de bout en bout (`./dev.sh e2e claude`)

Les tests unitaires de la source rejouent des suites d'événements écrites à la main : ils ne disent pas ce que fait **vraiment** Claude Code (l'essai S1 supposait que Claude tue le hook quand on répond dans son dialogue ; c'était faux en terminal). `./dev.sh e2e claude` lance le vrai Claude Code et le pilote comme au clavier (les tests d'opencode ont leur commande à part, `./dev.sh e2e opencode`, [plus bas](#opencode)) :

```bash
./dev.sh e2e claude
./dev.sh e2e claude -run 'TestE2E/refusée'   # un cas seul
```

- Un **serveur de test** tourne à part : dossiers dans `.build/e2e/<date>/home` (variable `AGENT_BEACON_HOME`, voir [docs/serveur.md](serveur.md#fichiers)), port libre, délai des demandes de 10 s, sans icône, source opencode coupée (elle a son propre cas, plus bas). Le service n'est pas touché ; `beacon-hook`, qui hérite de la variable par Claude, joint ce serveur-là. Ce serveur amorce aussi les sessions Claude ouvertes ailleurs sur le poste (`sessions/<pid>.json`) : le test ne regarde que celle du projet d'essai.
- Un **projet d'essai** fixe (`.build/e2e/projet`, pour que la confiance du dossier reste acquise) déclare `beacon-hook` dans son `.claude/settings.json` et dit à l'agent, dans son `CLAUDE.md`, de lancer les commandes telles quelles.
- Un vrai **`claude --model haiku --permission-mode default --setting-sources project,local`** interactif tourne (réglages du projet d'essai seulement : des hooks installés dans `~/.claude/settings.json` doubleraient chaque demande) dans un terminal virtuel (paquet `internal/pty`, Go pur). Le test tape les messages et les réponses aux dialogues (Entrée pour « Yes », Échap pour non), au moment où le serveur montre la demande ; il vérifie l'état du serveur (`/api/etat`), le disque (fichier créé ou non) et l'écran de Claude.

| Cas | Ce qui est vérifié |
| --- | --- |
| session | outil `claude-code`, origine Terminal, projet, fournisseur |
| autorisée par le serveur | demande (texte, décidable, session `waiting`), `/api/decision` allow → commande lancée, tour fini, seconde décision 404 |
| transcript lu | modèle haiku, contexte, branche, début lus dans le transcript ; origine Terminal, pas autonome |
| refusée par le serveur | deny avec message → commande non lancée, message affiché par Claude |
| autorisée dans le dialogue | Entrée → demande retirée par `PostToolUse` (lu dans le journal du serveur de test), commande lancée |
| refusée dans le dialogue | Échap → commande non lancée ; demande retirée (Claude coupe le hook, sinon au message suivant ; la raison est notée) ; décision tardive 404 |
| délai du serveur | demande retirée à 10 s sans décision, session `waiting`, **aucune autorisation implicite** |
| question | `AskUserQuestion` : sorte question, décision refusée (409), retirée par son `PostToolUse` après la réponse au clavier |
| serveur arrêté | dialogue normal seul juge, aucun message d'erreur de hook dans Claude |

Il faut un Claude Code connecté ; un passage dure environ une minute et consomme un peu de tokens (haiku). Jamais lancé par `./dev.sh test`. L'écran de Claude (`ecran.txt`) et le journal du serveur de test restent dans `.build/e2e/<date>/` ; le chemin est affiché à la fin. À relancer après chaque mise à jour de Claude Code et chaque changement de la source. Desktop ne se pilote pas ainsi : il reste à essayer à la main.

#### En CI (GitHub Actions)

Un seul workflow, [`ci`](../.github/workflows/ci.yml), un seul job, deux étapes de test :

| Étape | Quand | Ce qu'elle fait |
| --- | --- | --- |
| 1. Tests unitaires | chaque jour à 5 h 17 UTC, et à la main (onglet Actions, « Run workflow ») ; pas à chaque push pour l'instant | `go vet` et `go test -race` du serveur sous Linux, sans aucun secret (ni Claude ni jeton : les tests unitaires n'en ont pas besoin) ; vérifie aussi que l'e2e compile. L'icône (cgo, AppKit) n'est pas testée en CI pour l'instant : il faudrait un runner macOS |
| 2. Tests de bout en bout | dans le même passage, juste après | `./dev.sh e2e claude` sous Linux contre la **dernière version** de Claude Code (`npm install -g @anthropic-ai/claude-code`) : une mise à jour qui change les hooks ou les dialogues se voit le lendemain |

L'e2e a besoin d'un secret du dépôt (Settings → Secrets and variables → Actions), l'un ou l'autre :

- `CLAUDE_CODE_OAUTH_TOKEN` : jeton de l'abonnement, créé sur le poste par `claude setup-token` ;
- `ANTHROPIC_API_KEY` : clé d'API, facturée à l'usage (quelques centimes par passage avec haiku).

Le secret n'est donné qu'aux étapes qui en ont besoin (pas à `npm install`). Une machine neuve poserait à Claude les questions du premier lancement (thème, confirmation de la clé d'API, confiance du dossier d'essai et du dépôt, où Claude 2.1.337 propose « No, exit » par défaut parce que le dossier déclare des hooks) : le workflow écrit les réponses d'avance dans `~/.claude.json`, et le test sait encore choisir « Yes » s'il voit le dialogue de confiance, et un Claude non connecté arrête le test tout de suite avec l'écran. En cas d'échec, l'écran de Claude et le journal du serveur de test sont joints au passage (artefact `e2e-<numéro>`, 14 jours), et GitHub prévient par courriel l'auteur du workflow.

## opencode

Paquet `internal/sources/opencode`, source `opencode` (désactivable, même en marche depuis l'onglet Réglages : `opencode.enabled`, voir [docs/configuration.md](configuration.md#opencode--source-opencode) ; désactivée, elle reste listée « arrêtée » avec sa raison). Depuis opencode 2.x, la TUI (`opencode`) et opencode Desktop se branchent sur un même **service local** (`opencode serve --service`, lancé par l'un ou l'autre) : la source suit ce service, donc les deux clients à la fois. Elle ne distingue pas l'un de l'autre (le service ne le dit pas) : libellé « opencode » sans origine. Une session lancée avec `opencode run --standalone` (service privé) n'est pas vue.

Essayé le 8 décembre avec opencode 2.4.4 (TUI) et le service 2.4.6 d'opencode Desktop, sur le poste de l'auteur : sessions du jour retrouvées au démarrage avec modèle, fournisseur, branche et contexte ; permission shell vue en ~1 s, refusée avec un message (l'agent recopie le motif, la commande n'est pas lancée) puis autorisée une fois (commande lancée, aucune règle « toujours » enregistrée dans opencode).

```mermaid
sequenceDiagram
    participant OC as service opencode
    participant Src as source opencode
    participant Core as cœur
    Src->>OC: lit service.json (adresse, mot de passe)
    Src->>OC: GET /api/event?types=… (SSE)
    OC-->>Src: server.connected
    Src->>OC: état initial : sessions récentes, en cours, permissions, questions, contexte, branche
    Src->>Core: sessions et demandes (ce qui a disparu est fermé)
    loop flux
        OC-->>Src: session.*, permission.*, form.*, vcs.branch.updated
        Src->>Core: état complet des sessions touchées
    end
    Core->>Src: Decide(allow_once | deny + message)
    Src->>OC: POST /api/session/{id}/permission/{req}/reply?location[directory]=… once | reject
    OC-->>Src: permission.replied
```

### Ce qui est lu, et ce qui ne sort jamais

- **`service.json`** : `$XDG_STATE_HOME/opencode/service.json`, sinon `~/.local/state/opencode/service.json` (même sur macOS ; le chemin `~/.config/…` du compte rendu d'essais est faux). Relu, en lecture seule, à chaque (re)connexion : l'adresse et le mot de passe changent quand le service redémarre. L'adresse doit être en boucle locale (`127.0.0.1`, `localhost`, `::1`), sans identifiants : sinon, refusée.
- Le **mot de passe** reste en mémoire, ne part qu'en `Basic opencode:<mot de passe>` vers la boucle locale (jamais par un proxy, aucune redirection suivie), n'apparaît dans aucun log, aucune erreur, aucune page (testé).
- Rien d'autre du poste n'est lu ; le contenu des messages n'est pas demandé (seuls les tokens du dernier message de l'agent, pour le contexte).

### Flux et état initial

- **Flux** `GET /api/event`, filtré aux événements utiles (`types=` répété) : création, renommage, changement de modèle ou de dossier, archivage, suppression, début et fin d'exécution (`succeeded`, `failed`, `interrupted`), fin d'étape (tokens), `permission.asked` / `.replied`, `form.created` / `.replied` / `.cancelled`, `vcs.branch.updated`. Les textes en cours, les outils et les fichiers ne sont pas demandés. Un service qui refuserait le filtre (version qui ne connaît pas un type) : flux complet. Un événement de plus de 8 Mio est sauté ; sans rien reçu pendant 90 s (le service envoie un commentaire « heartbeat » régulier), la liaison est considérée perdue.
- **À chaque connexion** (`server.connected`), tout est relu et remplace ce qui était suivi : les 50 sessions racines les plus récentes non archivées (`GET /api/session?parentID=null&archived=false`), les sessions en cours (`GET /api/session/active`, sous-agents compris, avec leurs ancêtres), les permissions et questions en attente de chacune (`…/permission`, `…/form`), le contexte (tokens du dernier message de l'agent), la branche de chaque dossier (`GET /api/vcs`) et la taille de contexte des modèles qu'opencode connaît pour ce dossier (`GET /api/model`, `limit.context` par fournisseur et modèle ; relue aussi quand un événement nomme un dossier encore jamais lu ; en échec, pas de taille et rien d'autre ne change). Ce qui a disparu entre-temps est fermé.
- **Reconnexion** : attente de 1 s doublée jusqu'à 30 s (revenue à 1 s après une liaison qui a tenu une minute). À la perte, les demandes sont retirées tout de suite (plus personne ne peut les décider par le serveur ; elles restent dans opencode) ; les sessions restent montrées une minute (service qui redémarre), puis sont fermées. Service arrêté, `service.json` absent ou mot de passe refusé : la source est en erreur avec la raison dans l'onglet Statut.

### Sessions

| opencode | Session du cœur |
| --- | --- |
| permission ou question en attente (de la session ou d'un de ses sous-agents) | `waiting` |
| exécution en cours (de la session ou d'un de ses sous-agents) | `running` |
| dernière exécution `failed` | `failed` |
| sinon (`succeeded`, `interrupted`, jamais lancée) | `done` ; `interrupted` : marquée `interrupted`, sans notification « terminé » |
| `model.id`, `model.providerID` | modèle ; abonnement : `github-copilot` → `copilot`, `anthropic` → `claude`, tout autre gardé sous son nom (`openai`, `google`… : montré « via OpenAI », « via Gemini », compté dans ses propres pastilles) |
| `location.directory` | projet (dernier dossier), branche de ce dossier |
| tokens de la dernière étape (entrée + cache lu + cache écrit) | contexte |
| `time.created` | début |
| `time.updated` (et chaque événement reçu), le plus récent de la racine et de ses sous-agents | dernière activité |

- **Sous-agents** (`parentID`) : jamais publiés comme sessions ; leurs demandes vont à la session racine, qui reste « travaille » tant que l'un d'eux travaille — même quand la racine a fini son tour : opencode 2.4 peut lancer un sous-agent en tâche de fond, la racine attend alors sa fin sans exécution en cours (sans cela elle passait « terminée », notification comprise, et disparaissait des écrans).
- **Fin du suivi** : une session opencode ne se ferme jamais. La source la suit tant qu'elle travaille, a une demande ouverte, ou a bougé depuis moins de 12 h (la durée de vie d'une notification de fin) ; archivée ou supprimée, elle est fermée tout de suite. Une session plus ancienne qui se remet à travailler est relue à son premier événement.

### Demandes

| opencode | Demande du cœur |
| --- | --- |
| `permission.asked` | permission décidable ; texte : les ressources (`resources`, la commande exacte pour un shell, les fichiers pour une modification), description : l'action en clair (« Commande shell », « Modification de fichier », « Accès web »…) et le message d'opencode s'il y en a un |
| `form.created` | question, jamais décidée par le serveur ; texte : le titre du formulaire, description : ses champs |
| `permission.replied`, `form.replied`, `form.cancelled` | retirée (répondue dans opencode, d'où qu'elle vienne) |

Décision : `POST /api/session/{session}/permission/{demande}/reply?location[directory]=<dossier>` avec `{"decision":"once"}` ou `{"decision":"reject","message":"…"}`. **Jamais `always`** : la source ne connaît que ces deux réponses (testé). Demande déjà répondue dans opencode (404) : la décision échoue proprement et la demande reste jusqu'à son `permission.replied`. Délai du serveur dépassé : rien n'est envoyé, la demande reste dans opencode, qui garde son propre dialogue.

### Détail d'une session (S35)

Demandé au service **seulement** quand une vue a ouvert la session (page `/?session=`, afficheur avec `focus`), jamais en tâche de fond : `GET /api/session/{id}/message?limit=50&order=desc` (200 si aucun prompt n'y est) et `GET /api/session/{id}/diff`, gardés 2 s (plusieurs vues sur la même session ne font qu'une rafale).

| Information | Tirée de |
| --- | --- |
| Dernier prompt | `metadata.displayText` du dernier message `user`, sinon son `text` sans `<system-reminder>` |
| Mode | `agent` du dernier message `assistant` (`build` = rien à signaler, `plan`…) |
| Actions | parts `tool` (`completed` = réussie, `error` = échec, sinon en cours ; `time.ran` → `time.completed`), 8 dernières ; masquées : `todowrite`, `todoread`, `question` ; argument : commande de `shell`, fichier de `read` / `edit` / `write`, motif de `grep`, description de `subagent`, `id` de `skill`… |
| Tâches | dernier `todowrite` (`todos[]`) |
| Dernière phrase | dernier paragraphe de la dernière part `text` |
| Sous-agents | sessions enfants en cours, déjà suivies par la source (titre, début) |
| Fichiers | `/diff` : `file`, `additions`, `deletions` ; 10 premiers, nombre total |

Réponse incomplète (part sans `state`, message sans `metadata`) : détail partiel. Erreur passagère du service : le dernier bon détail de la session est rendu, et un `/diff` en échec garde les fichiers précédents (jamais « 0 fichier » par erreur) ; sans détail antérieur : « détail indisponible ».

### Tests

- Unitaires, contre un faux service (`httptest`) fidèle à l'API 2.4 : état initial (sous-agent rattaché, racine au repos dont un sous-agent tourne en tâche de fond, session trop ancienne ignorée, contexte, branche, filtre du flux), chaque événement (dont la racine qui finit son tour pendant que son sous-agent travaille : en cours, sans notification, jusqu'à la fin du sous-agent), décisions (route, dossier, corps, jamais `always`, 404), reconnexion vers un service redémarré (nouveau port, nouveau mot de passe), perte de liaison, filtre refusé, `service.json` invalide, mot de passe jamais dans le journal.
- **Bout en bout** : `./dev.sh e2e opencode` contre le vrai service opencode du poste, à lancer avant (opencode Desktop ou la TUI ; en échec sinon, `BEACON_E2E_OPENCODE=required`) ; à part des tests de Claude et pas en CI pour l'instant : un serveur de test à part suit le service ; une session d'essai, créée par l'API comme le fait un client, avec une règle « demander » sur le shell et le modèle `github-copilot/claude-haiku-5.5` (`BEACON_E2E_OPENCODE_MODEL` pour un autre), demande `touch` : refusée avec un message (fichier absent, motif recopié par l'agent), puis autorisée une fois (fichier créé) ; aucune règle « toujours » ajoutée ; sessions d'essai archivées à la fin. Quelques secondes, quelques tokens.
- Reste à l'œil, à la main : que le dialogue de permission d'**opencode Desktop** et de la TUI se ferme bien quand la réponse vient du serveur (le service est le même, le chemin de la décision aussi).

## Quotas (Claude et Copilot)

Paquet `internal/quotas`, lancé par `cmd/agent-beacon` à côté du cœur. Ce n'est **pas** une source au sens du cœur (ni session ni demande) : un planificateur par fournisseur mesure les quotas de l'abonnement et les publie dans le cœur (`core.SetQuota`), d'où ils vont à la page, à l'icône (`quota_alert`) et à l'instantané des afficheurs. Réglages : clés `quotas.*`, toutes à chaud ([docs/configuration.md](configuration.md#quotas--mesure-des-quotas-claude-et-copilot)).

```mermaid
flowchart LR
    KC["Trousseau macOS<br/>« Claude Code-credentials »<br/>(fichier .credentials.json ailleurs)"] --> CM["Mesureur Claude"]
    AJ["auth.json d'opencode<br/>entrée github-copilot"] --> GM["Mesureur Copilot"]
    CM -->|"GET /api/oauth/usage"| AN["api.anthropic.com"]
    GM -->|"GET /copilot_internal/user"| GH["api.github.com"]
    CM --> P1["Planificateur claude"]
    GM --> P2["Planificateur copilot"]
    P1 & P2 -->|SetQuota| CORE["Cœur"]
    P1 & P2 --> F["cache/quotas/<br/>claude.json, copilot.json,<br/>historique.jsonl"]
```

**Points d'accès non documentés.** Ni Anthropic ni GitHub ne documentent ces deux points d'accès (ce sont ceux qu'utilisent leurs propres outils) : leur format peut changer sans préavis. Une fenêtre absente, `null` ou illisible est montrée « donnée absente », jamais 0 % ; seul un corps qui n'est pas un objet JSON est une erreur.

| Fournisseur | Requête | Fenêtres |
| --- | --- | --- |
| Claude | `GET https://api.anthropic.com/api/oauth/usage`, `Authorization: Bearer <jeton>`, `anthropic-beta: oauth-2025-04-20` | `five_hour` (session de 5 h) et `seven_day` (7 jours) : `utilization` en pour cent, réinitialisation `resets_at` |
| Copilot | `GET https://api.github.com/copilot_internal/user`, `Authorization: token <jeton>` | `quota_snapshots.premium_interactions` : crédits du mois consommés sur inclus (peut dépasser 100 %), réinitialisation `quota_reset_date_utc` ; illimité = fenêtre absente |

Pour les deux : TLS vérifié, **redirections refusées** (le jeton ne part jamais ailleurs que vers l'origine prévue), délai 10 s, corps au plus 64 Kio (Claude) ou 256 Kio (Copilot), `User-Agent: agent-beacon/<version>`.

### Ce qui est lu, et ce qui ne sort jamais

- **Claude** : sous macOS, le trousseau, par `/usr/bin/security find-generic-password -s "Claude Code-credentials" -w` (macOS peut demander l'autorisation la première fois : délai 30 s). **Accès refusé ou sans réponse** (bouton « Refuser », fenêtre ignorée pendant 30 s, tout échec de `security` autre que l'élément absent, code 44) : macOS ne retient pas le refus et redemanderait à chaque lecture ; la lecture suivante attend donc au moins l'intervalle, et 30 min au moins (une seule demande par attente), statut `keychain_denied`, carte et onglet Statut : « Accès au trousseau refusé : autorise agent-beacon dans la fenêtre de macOS, ou désactive quotas.claude.enabled ». Choisir « Toujours autoriser » dans la fenêtre évite toute nouvelle demande. L'élément absent (44) ne fait aucune demande : nouvel essai dans 1 min ; ailleurs (Linux, CI), `$CLAUDE_CONFIG_DIR/.credentials.json` ou `~/.claude/.credentials.json`. Seuls `claudeAiOauth.accessToken` et `expiresAt` sont décodés ; le **refresh token n'est jamais décodé**. Jeton relu s'il manque ou expire dans moins de 60 s ; jamais de requête avec un jeton expiré. Seul le `claude` en ligne de commande renouvelle ce jeton (il dure environ 8 h) : les sessions de Claude Desktop passent par l'authentification de l'application et ne le réécrivent pas, si bien qu'il expire chaque jour quand on ne travaille que dans Desktop. Statut `token_expired` : la dernière mesure reste affichée (niveaux et « périmé » comme d'habitude, alerte comprise) avec « Jeton expiré · lance claude » (`display.KeepsValues`) ; sans mesure, « Jeton expiré / Lance claude dans un terminal ». agent-beacon ne renouvelle pas le jeton lui-même : il faudrait lire le refresh token et réécrire le trousseau, au risque d'invalider la connexion du CLI ; après un 401, une seule relecture et un seul nouvel essai.
- **Copilot** : `$XDG_DATA_HOME/opencode/auth.json` ou `~/.local/share/opencode/auth.json` (aussi sous macOS, comme opencode), seule l'entrée `github-copilot.refresh` (jeton GitHub durable) ; le jeton `access` n'est jamais décodé. Relu après un 401 ou tant qu'il manque.
- Les jetons sont lus **en lecture seule**, jamais rafraîchis ni écrits : Claude Code et opencode restent seuls à les renouveler. Ils ne vivent qu'en mémoire et n'apparaissent dans **aucun** journal, fichier, message d'erreur, page ou réponse JSON (erreurs de décodage à texte fixe, corps des réponses jamais repris ; testé). Un fichier d'identifiants lisible par d'autres comptes donne un avertissement dans le journal.
- Ce qui reste sur le disque, dans `<cache>/quotas/` (dossier 0700, fichiers 0600, écriture atomique) : `claude.json` et `copilot.json` (prochaine mesure, attente après 429, dernière mesure réussie, dernier incident) et `historique.jsonl` (une ligne par mesure réelle réussie, 35 jours ; ajout en fin de fichier, réécriture complète au plus une fois par jour, quand la plus ancienne ligne a 36 jours ; une ligne illisible ou de plus de 64 Kio est sautée au chargement, comptée dans le journal, et le fichier réécrit sans elle) et `reprise-beacon-host.json` (le témoin de la reprise unique de l'ancien beacon-host, voir [serveur.md](serveur.md#quotas)) — des heures et des parts utilisées, **aucun secret**. Seuls les pourcentages et compteurs quittent le serveur, vers la page, l'icône et les afficheurs.
- **Désactivé ou `-demo` : rien n'est lu, rien n'est demandé.** Un fournisseur désactivé (`quotas.<fournisseur>.enabled = false`, même en marche) n'a aucune goroutine : ni lecture d'identifiants, ni requête ; son quota est publié `disabled`. Avec `-demo`, aucun mesureur n'est même construit : seuls les quotas de test de la démonstration, et un historique de test en mémoire, jamais écrit.
- Au démarrage et dans `agent-beacon check`, une ligne par fournisseur dit si les identifiants sont là **sans lire le secret** (`security find-generic-password` sans `-w`, qui ne demande aucune autorisation ; entrée `github-copilot` présente dans `auth.json` sans la décoder) : « quotas Claude : identifiants présents (trousseau macOS (« Claude Code-credentials »)) », « … : identifiants absents (…) », ou « … : désactivés (quotas.claude.enabled = false) ». Aucune requête.

### Planification

- Échéance en **heure murale**, comparée toutes les 5 s : une mesure due part dans les 5 s d'un réveil de veille, aucune si elle n'est pas due.
- Après une mesure réussie, ou une erreur après connexion (500, délai…) : l'intervalle (`quotas.<fournisseur>.interval_min`) ± 10 %. Après un **429** (ou un 403 limité chez GitHub) : `Retry-After` s'il est donné (jamais moins que l'intervalle, au plus 24 h), sinon une attente doublée à chaque 429, de 2 × l'intervalle jusqu'à 30 min ; remise à zéro par une réussite seulement. Sans requête partie (identifiants absents ou expirés, réseau injoignable) : nouvel essai dans 1 min, ce qui ne risque aucun 429 ; sauf trousseau refusé ou sans réponse : au moins l'intervalle, et 30 min au moins (voir plus haut).
- Une erreur ne remplace ni ne rajeunit la dernière mesure réussie : elle devient « périmée » après `quotas.stale_min`. Statuts publiés : `ok`, `token_expired`, `auth_refused`, `no_credentials`, `keychain_denied` (trousseau macOS refusé ou sans réponse), `unavailable` (aucune mesure et erreur passagère), `disabled`.
- **Redémarrage** : l'état gardé est relu, l'échéance respectée (ramenée au plus à maintenant + 1,1 × l'intervalle) : un redémarrage ne coûte aucune requête. Une mesure gardée de moins de 24 h est republiée tout de suite. La même borne (1,1 × la plus longue attente possible : intervalle, attente après 429 ou après un trousseau refusé) est reprise à chaque tour : une horloge reculée en marche (correction d'heure) ne suspend pas la mesure plus d'un intervalle.
- **À chaud** : désactiver arrête le planificateur (une mesure en cours est abandonnée sans rien changer), attend sa fin, puis publie `disabled` ; réactiver oublie le quota publié (« en attente de données ») et relance le planificateur, état relu.
- Journal : une ligne au changement de statut, à chaque 429 (avec la prochaine tentative), aux avertissements (une fois tant qu'ils se répètent), aux erreurs d'écriture (une fois, puis « rétabli »).

### Limites

- Les deux points d'accès peuvent changer ou disparaître : la carte passe alors en « indisponible » (le dernier incident dit pourquoi dans l'onglet Quotas), le reste du serveur n'est pas touché.
- Claude renvoie des 429 persistants si on l'interroge trop souvent (d'où 10 min par défaut, 5 min au plus court). Aucun bouton « mesurer maintenant » : c'est le chemin le plus court vers ces 429.
- Le forfait Max et d'autres fenêtres ne sont pas lus pour l'instant.
- Tests : faux serveurs `httptest`, faux trousseau et faux fichiers, horloge factice ; aucune requête réelle dans `./dev.sh test` ni en CI (le serveur de test e2e désactive les deux fournisseurs).
