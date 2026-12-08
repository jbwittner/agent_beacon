# Sources

Une **source** branche un outil d'agent sur le cœur du serveur : elle publie ses sessions et ses demandes, et exécute les décisions qu'on lui confie (interface `core.Source`, voir [docs/serveur.md](serveur.md#cœur)). Ce document décrit chaque source réelle ; la source de démonstration (`-demo`) et la source factice des tests sont décrites dans [docs/serveur.md](serveur.md#modules).

| Source | Outil | Arrivée | Répond aux permissions |
| --- | --- | --- | --- |
| `claude-code` | Claude Code : CLI, Desktop, autonome (`claude -p`) | S8 (réception des hooks), S9 (transcript, installation des hooks) | oui |
| `opencode` | opencode : CLI et Desktop | S12–S13 | à venir |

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
        else répondue dans le terminal ou Desktop
            C--xH: hook tué
            Note over S: connexion coupée : demande retirée
        end
    end
```

### beacon-hook

- Déclaré pour chaque événement dans `settings.json` (`agent-beacon hooks` affiche le bloc, voir plus bas). Il lit l'événement sur l'entrée standard, lit l'adresse et le jeton du serveur dans `acces.json` (dossier de cache, droits 0600 ; écrit par le serveur une fois son port pris, retiré à l'arrêt), poste l'événement à `POST /hook/claude` et recopie la réponse sur sa sortie standard.
- **Ne décide jamais rien** : serveur arrêté, fichier d'accès absent ou trop ouvert, erreur, réponse vide ou qui n'est pas du JSON → rien sur la sortie, code 0, et Claude Code continue comme sans lui. Rien n'est écrit sur la sortie d'erreur.
- Attente : PermissionRequest aussi longtemps qu'il le faut (garde-fou de 15 min ; le serveur rend la main à son délai, Claude tue le hook au sien), les autres événements 3 s.
- Il recopie `CLAUDE_CODE_ENTRYPOINT` de son environnement dans l'en-tête `X-Beacon-Entrypoint`, d'où une première origine de la session (`cli` → Terminal, `claude-desktop` → Desktop, `sdk-cli` → Autonome). Cette variable est héritée : un `claude` lancé depuis une session Desktop se dit Desktop. Le transcript (S9) donnera l'origine exacte.

### Événements

| Événement | Effet |
| --- | --- |
| `SessionStart` | session créée ou reprise, état `done` (attend un message) ; modèle lu s'il est donné |
| `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PermissionDenied` | état `running` |
| `PermissionRequest` | demande ouverte (voir plus bas), état `waiting` tant qu'elle l'est |
| `Notification` | `idle_prompt` : état `done` ; les autres sont ignorées |
| `Stop` | état `done` |
| `StopFailure` | état `failed` (erreur d'API : quota, modèle introuvable…) ; un outil en échec (`PostToolUseFailure`) n'est pas un échec de session |
| `SessionEnd` | session fermée, ses demandes retirées |
| autres (`SubagentStop`…) | session créée si inconnue, état inchangé |

Une session inconnue qui envoie un événement est créée (sessions ouvertes avant le serveur). Projet : dernier dossier de `cwd`. Titre, branche, contexte et origine exacte viendront du transcript (S9) ; les sessions fermées sans `SessionEnd` (Claude tué) restent affichées jusqu'à l'amorçage par `~/.claude/sessions/<pid>.json` (S9).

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

- **Permission** : seules les permissions d'outils sont décidables, en `allow_once` ou `deny` (jamais « toujours autoriser »). Réponse au hook : `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`, ou `"behavior":"deny","message":"…"` (message par défaut : « Refusé depuis Agent Beacon. ») ; Claude cite le message à l'agent. La première décision gagne ; une décision qui arrive quand le hook n'attend plus échoue (« le hook n'attend plus ») et la demande disparaît.
- **Question et plan** : montrés, jamais décidés (pas de réponses possibles) ; Claude ne coupe pas leur hook quand on y répond, donc ils sont retirés à l'activité suivante de leur session (`UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`, `StopFailure`, `SessionEnd`), avec une réponse vide au hook.
- **Répondue ailleurs** : Claude tue le hook ; la connexion coupée retire la demande.
- **Délai** : à `requests.timeout_s` (5 min par défaut), le cœur retire la demande et le hook reçoit une réponse vide ; la session reste `waiting` (le dialogue de Claude attend encore). Le hook est déclaré avec un délai plus long d'une minute (plafonné à 600 s), pour que ce soit toujours le serveur qui rende la main.
- Source arrêtée ou relancée : le hook rend la main sans décision ; au lancement suivant, la source republie ses sessions et demandes encore ouvertes.

### Brancher Claude Code (essai)

L'installation dans `~/.claude/settings.json` (sans toucher aux autres hooks, avec sauvegarde) arrive en S9. D'ici là, pour essayer dans un projet :

```bash
./dev.sh install
```

```bash
mkdir -p ~/essai-beacon/.claude && ./dev.sh hooks > ~/essai-beacon/.claude/settings.json
```

`./dev.sh hooks` désigne le `beacon-hook` du service (`~/Library/Application Support/agent-beacon/beacon-hook`, chemin entre apostrophes pour le shell). Puis, dans ce dossier, `claude` (terminal) ou une session Desktop qui l'ouvre : la session apparaît dans l'onglet « En cours » de la page de suivi, et chaque permission avec son identifiant. Pour décider :

```bash
./dev.sh decide claude-code/r1 allow
```

```bash
./dev.sh decide -m "pas sur main" claude-code/r2 deny
```

`/hooks` dans Claude montre les hooks chargés et leur source. Si le service est désinstallé, retirer ce `settings.json` d'essai : Claude ne trouverait plus `beacon-hook`.

Essai du 8 décembre (Claude Code 2.1.323, `claude -p --model haiku` dans un projet d'essai) : la permission `touch /tmp/…` apparaît sur la page en ~2 s, `decide … allow` → la commande s'exécute et Claude répond « OK » ; `decide -m … deny` → Claude recopie le message de refus mot pour mot ; une seconde décision sur la même demande est refusée.
