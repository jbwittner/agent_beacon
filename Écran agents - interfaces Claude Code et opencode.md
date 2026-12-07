# Écran agents — interfaces Claude Code et opencode

7 décembre 2026 · Jean-Baptiste

## Synthèse

L'écran peut voir les demandes de permission et y répondre pour les quatre outils testés le 7 décembre 2026 : Claude Code CLI, Claude Desktop (onglet Code), opencode CLI et opencode Desktop. Aucun plugin n'est nécessaire pour opencode : la CLI et l'app Desktop passent par le même service d'arrière-plan.

| Outil | Version testée | Voir les demandes | Refuser depuis l'extérieur | Autoriser depuis l'extérieur | Branchement |
| --- | --- | --- | --- | --- | --- |
| Claude Desktop (Code) | Claude Code 2.1.335 | Oui | Oui, instantané | Oui, même après 25 s d'attente | Hooks de `~/.claude/settings.json` |
| Claude Code CLI | 2.1.335 | Oui | Oui | Oui | Hooks (même configuration) |
| opencode Desktop | opencode 2.4.4 | Oui | Non testé | Oui | Service d'arrière-plan, API REST + flux SSE |
| opencode CLI | 2.4.4 | Oui | Oui, avec message | Oui | Même service d'arrière-plan |

Deux mécanismes différents coexistent. Côté Claude, un hook bloquant attend la décision et la renvoie à Claude Code. Côté opencode, un client écoute le flux d'événements et répond par un appel REST.

Envoyer un message libre à une session (par exemple une réponse vocale) n'est possible que côté opencode, via le champ `message` de la réponse ou les routes de session. Côté Claude Desktop, aucune interface ne le permet.

## Architecture cible

```mermaid
flowchart LR
    subgraph Claude["Claude Code"]
        CD["Claude Desktop (Code)<br/>hooks · settings.json"]
        CC["Claude Code CLI<br/>mêmes hooks"]
    end
    subgraph OC["opencode"]
        OD["opencode Desktop<br/>app graphique"]
        OL["opencode CLI<br/>terminal"]
    end
    SVC["Service d'arrière-plan opencode<br/>REST + SSE · port variable"]
    GO["Service Go (Mac)<br/>normalise les événements<br/>garde les demandes ouvertes"]
    SCR["Écran P4<br/>cartes d'agents<br/>boutons, voix"]

    OD -->|même service| SVC
    OL -->|même service| SVC
    Claude <-->|hooks HTTP + décision| GO
    SVC <-->|flux SSE + POST reply| GO
    GO <-->|BLE| SCR
```

Côté Claude, le hook garde la demande ouverte jusqu'à la décision du service Go. Côté opencode, le service Go écoute le flux d'événements et répond par l'API ; la CLI et Desktop partagent le même service d'arrière-plan.

## Claude Code : les hooks

Les hooks se déclenchent dans l'onglet Code de Claude Desktop comme dans la CLI : les sessions locales lisent le même `~/.claude/settings.json`. Le test l'a confirmé sur les deux, avec les mêmes événements et le même contenu.

### Configuration

- Fichier : `~/.claude/settings.json`, clé `hooks`. Un même événement accepte plusieurs entrées : le hook `rtk hook claude` existant cohabite avec les hooks de test.
- Chemins de commande en absolu (`/Users/jbwittner/.claude/hooks/...`) : la configuration avec `~` n'a rien enregistré lors du premier essai.
- `"async": true` pour les hooks qui observent seulement : ils tournent en arrière-plan et ne peuvent pas décider.
- Un hook qui décide (permission) doit être synchrone, avec un `timeout` adapté (30 s dans le test).
- Les hooks HTTP existent (`"type": "http"`, `url`, `headers`, `timeout`) et permettront d'envoyer les événements au service Go sans script intermédiaire.

### Événements observés

| Événement | Quand il arrive | Contenu utile |
| --- | --- | --- |
| `SessionStart` | Ouverture d'une session | `session_id`, `cwd`, `transcript_path` |
| `UserPromptSubmit` | Chaque message envoyé | Début d'un tour |
| `PreToolUse` / `PostToolUse` | Avant et après chaque outil | `tool_name`, `tool_input` |
| `PermissionRequest` | Quand une permission est demandée | Commande, description, règle proposée |
| `Notification` (`permission_prompt`) | Desktop affiche son dialogue de permission | Signal « t'attend » |
| `Stop` | Fin de chaque réponse | Signal « terminé » |
| `SessionEnd` | Fermeture de la session | Retrait de la carte |

En mode `claude -p`, `Stop` n'a pas été enregistré : le processus s'arrête avant que le hook en arrière-plan écrive. En session interactive et dans Desktop, il arrive à chaque fin de réponse.

### Contenu d'un `PermissionRequest`

```json
{
  "session_id": "c20872f5-01d9-4c68-af5b-546e59f08711",
  "transcript_path": "/Users/jbwittner/.claude/projects/-Users-jbwittner-workspace-bankwiz/c20872f5-….jsonl",
  "cwd": "/Users/jbwittner/workspace/bankwiz",
  "permission_mode": "default",
  "effort": { "level": "high" },
  "hook_event_name": "PermissionRequest",
  "tool_name": "Bash",
  "tool_input": {
    "command": "curl -sI https://example.com | head -n 5",
    "description": "Fetch HTTP headers of example.com"
  },
  "permission_suggestions": [
    { "type": "addRules", "rules": [{ "toolName": "Bash", "ruleContent": "curl -sI https://example.com" }], "behavior": "allow", "destination": "localSettings" }
  ]
}
```

Le dialogue de Desktop affiche exactement ces données : la description, la commande et la règle « Toujours autoriser ». L'écran peut donc le reproduire à l'identique.

### Points d'attention

- Desktop appelle ses propres outils internes, `mcp__ccd_turn__update_plan` et `mcp__ccd_turn__wrap_up`. Le service doit les filtrer.
- Toutes les commandes `Bash` ne déclenchent pas de `PermissionRequest` : celles déjà autorisées (règles, `rtk`, commandes sans danger comme `ls` ou `echo`) passent directement.
- `rtk` peut réécrire la commande avant exécution : l'écran doit afficher la commande de `PermissionRequest`, celle qui sera réellement lancée.

## Claude Code : le transcript de session

Le fichier pointé par `transcript_path` complète les hooks avec le titre, le modèle, la branche, l'origine et la consommation de tokens. C'est un JSONL, une ligne par entrée, avec un champ `type`.

| Info pour la carte | Où la lire | Valeur observée |
| --- | --- | --- |
| Titre de la session | ligne `custom-title`, champ `customTitle` | « bonjour » (repris du premier message) |
| Modèle | ligne `assistant`, `message.model` | `claude-opus-5-5` |
| Branche Git, donc ticket | `gitBranch` | `feature/20-21-user-registration-login` |
| Origine de la session | `entrypoint` | `claude-desktop`, `cli` ou `sdk-cli` |
| Dernière demande | ligne `last-prompt`, `lastPrompt` | dernier message envoyé |
| Effort | `effort` | élevé |
| Contexte utilisé | `assistant`, `message.usage` de la dernière réponse | environ 89 000 tokens |
| Activité et durée | `timestamp` sur chaque ligne | horodatage ISO |
| Version de Claude Code | `version` | `2.1.335` |

Le contexte se calcule en additionnant `input_tokens`, `cache_read_input_tokens` et `cache_creation_input_tokens` de la dernière réponse (2 + 88 842 + 123 dans le test). Pour un pourcentage, la taille de fenêtre du modèle doit être un réglage du service.

### Valeurs de `entrypoint`

| Valeur | Origine | Pastille sur l'écran |
| --- | --- | --- |
| `claude-desktop` | Onglet Code de Claude Desktop | Desktop |
| `cli` | `claude` lancé en interactif dans un terminal | Terminal |
| `sdk-cli` | `claude -p`, mode non interactif | Autonome |

Types de lignes relevés dans une session Desktop : `agent-name`, `api-request`, `api-request-blob`, `api-request-shape`, `assistant`, `atis-latch`, `attachment`, `bridge-session`, `custom-title`, `data-flow-records`, `file-history-snapshot`, `last-prompt`, `queue-operation`, `relocated`, `system`, `tools-used`, `user`.

Ce format est interne et non documenté comme une interface stable. Le service doit le lire de façon tolérante : ignorer les types inconnus et afficher « ? » quand un champ manque. Les hooks restent la source des états ; le transcript sert uniquement à enrichir les cartes.

## Claude Code : répondre aux permissions

Un hook `PermissionRequest` synchrone peut autoriser ou refuser à la place de l'utilisateur, y compris dans Claude Desktop. Claude considère la décision du hook comme celle de l'utilisateur (« you refused », « you allowed »).

### Format de la décision

Le hook écrit sur sa sortie standard :

```json
{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Refusé depuis l écran (test)"}}}
```

- `behavior` : `allow` ou `deny`.
- `message` (refus) : transmis à Claude, qui l'affiche dans sa réponse.
- La doc mentionne aussi `interrupt` (arrête Claude) et `updatedInput` (modifie la commande avant exécution).
- Ne rien écrire et sortir avec le code 0 laisse la décision au dialogue normal.

### Comportement observé dans Desktop

| Cas testé | Séquence d'événements | Résultat |
| --- | --- | --- |
| Refus immédiat (`touch /tmp/TEST-ECRAN-DENY`) | `PermissionRequest`, puis aucune `Notification` | Aucun dialogue affiché, refus avec le message, fichier non créé |
| Autorisation après 10 s puis 25 s (`touch /tmp/TEST-ECRAN-ALLOW`) | `PermissionRequest`, `Notification permission_prompt`, `PostToolUse` | Dialogue Desktop affiché pendant l'attente, puis exécution sans clic, fichier créé |

Conclusion : pendant que le hook attend, Desktop affiche aussi son dialogue. Le premier qui répond l'emporte : un bouton de l'écran (via le hook) ou un clic dans Desktop.

### Fonctionnement retenu pour le vrai système

1. Claude demande une permission ; le hook appelle le service Go et attend.
2. L'écran affiche la carte « t'attend » ; Desktop affiche son dialogue.
3. La réponse vient de l'écran (le hook la renvoie) ou de Desktop.
4. Sans réponse sur l'écran dans le délai fixé (par exemple 5 minutes), le hook sort sans décision : seul le dialogue Desktop reste, rien n'est autorisé par défaut.
5. Si l'utilisateur répond dans Desktop, le service détecte la suite (`PostToolUse`, ou `PermissionDenied` à ajouter) et retire la carte.

### Ce que Claude Desktop ne permet pas

- Pas de pilotage par script : `--print` et l'Agent SDK sont réservés à la CLI.
- Pas d'interface pour envoyer un message libre dans une session Desktop.
- Channels (messages externes poussés dans une session) : activés par l'option `--channels` de la CLI, aucun support documenté dans Desktop.
- Piste partielle : le lien `claude://code/new` ouvre une nouvelle session Desktop avec un prompt prérempli, sans jamais l'envoyer.

## opencode v2 : le service d'arrière-plan et son API

opencode 2.4.4 fait tourner un service d'arrière-plan partagé par la CLI et l'app Desktop. Un seul branchement sur ce service couvre donc les deux, sans plugin.

### Trouver et joindre le service

- Adresse : `opencode service status` renvoie l'URL, par exemple `http://127.0.0.1:49374`. Le port peut changer au redémarrage : le service Go doit le relire.
- Authentification : HTTP Basic, utilisateur `opencode`, mot de passe dans `~/.config/opencode/service.json` (clé `password`). Sans authentification, le serveur répond `UnauthorizedError`.
- Description de l'API : `GET /openapi.json` (OpenAPI 3.1). `/doc` renvoie une page HTML.
- `opencode api <méthode> <chemin>` interroge le service sans gérer port ni mot de passe, mais n'affiche pas un flux en continu : pour les événements, utiliser `curl -N -u opencode:<mot de passe>`.

### Routes clés

| Route | Rôle pour l'écran |
| --- | --- |
| `GET /api/event` | Flux d'événements en direct (SSE), tous projets confondus, filtrable par `types` |
| `GET /api/session/active` | Sessions en cours (`"type": "running"`) |
| `GET /api/permission/request` | Demandes de permission en attente, par projet |
| `POST /api/session/{sessionID}/permission/{requestID}/reply` | Répondre à une demande |
| `GET /api/session/{sessionID}` | Détail d'une session |
| `GET /api/vcs/status` | État Git du projet |
| `PUT /api/experimental/push/session/{sessionID}` | Notifications push (expérimental) |

Les routes liées à un projet prennent le paramètre `location[directory]=<chemin absolu>`. Sans lui, le serveur utilise son dossier par défaut (le dossier personnel), et la liste des demandes revient vide.

### Permissions : configuration

Sans règle, opencode exécute les commandes shell sans demander. Pour le test, un `opencode.json` dans le projet a activé les demandes, suivi de `opencode reload` :

```json
{ "$schema": "https://opencode.ai/config.json", "permission": { "bash": "ask" } }
```

La clé `permission` est marquée dépréciée dans le schéma ; la nouvelle forme est une liste `permissions` de règles `action`, `resource`, `effect`, dont la syntaxe exacte reste à vérifier.

## opencode : événements et réponse aux permissions

Le flux `GET /api/event` livre chaque demande de permission en temps réel, avec tout ce que la carte doit afficher. Le service Go n'a pas besoin d'interroger l'API pour savoir quoi montrer : l'événement suffit.

### Format du flux

Chaque événement est une ligne `data: {…}`. Le flux commence par `server.connected`, puis envoie des lignes `: heartbeat` pour maintenir la connexion.

```text
data: {"id":"evt_2525a3cd1002Z94l7b33v9o5WY","created":1796677975249,"type":"permission.asked","location":{"directory":"/Users/jbwittner/workspace/bankwiz"},"data":{"id":"per_2525a3cd1001LJ4a51D0hrTtth","sessionID":"ses_dada88474ffed06sp9W0t1Jff4","action":"shell","resources":["touch /tmp/TEST-OC"],"save":["touch *"],"source":{"type":"tool","messageID":"msg_2525a389d001ZfUuZFKFTljVDv","id":"toolu_01MGJZEzycvKPzUWmzde1fbR"}}}

data: {"id":"evt_2525a9372001p0Ky0eymCCbWHp","created":1796677997426,"type":"permission.replied","location":{"directory":"/Users/jbwittner/workspace/bankwiz"},"data":{"sessionID":"ses_dada88474ffed06sp9W0t1Jff4","requestID":"per_2525a3cd1001LJ4a51D0hrTtth","reply":"once"}}
```

| Champ de `permission.asked` | Usage sur l'écran |
| --- | --- |
| `location.directory` | Projet (dernier dossier du chemin) |
| `data.action` | Type de demande, ici `shell` |
| `data.resources` | Commande exacte |
| `data.save` | Règle proposée pour « Toujours autoriser » |
| `data.sessionID`, `data.id` | Identifiants pour répondre |

### Types d'événements utiles

| Événement | Usage sur l'écran |
| --- | --- |
| `permission.asked` / `permission.replied` | « t'attend » / demande traitée |
| `session.status`, `session.idle` | En cours / terminé |
| `session.execution.started`, `.succeeded`, `.failed`, `.interrupted` | Début, fin, échec d'une exécution |
| `session.tool.called`, `.success`, `.failed` | Fil d'activité |
| `session.usage.updated` | Consommation de tokens en direct |
| `session.renamed`, `session.model.selected`, `vcs.branch.updated` | Titre, modèle, branche donc ticket |
| `session.compaction.started`, `.ended` | Compaction du contexte |
| `session.created`, `session.deleted`, `session.archived` | Ajout et retrait des cartes |

L'API déclare une centaine de types au total, plus des événements `rpc.*` ; le paramètre `types` du flux accepte une valeur ou une liste.

### Répondre à une demande

```text
POST /api/session/{sessionID}/permission/{requestID}/reply?location[directory]=<chemin du projet>
{ "decision": "once", "message": "texte optionnel" }
```

- `decision` (obligatoire) : `once` (autoriser une fois), `always` (toujours), `reject` (refuser).
- `message` (optionnel) : transmis à l'agent. Lors du test, opencode a cité « Refusé depuis l'écran (test) » dans sa réponse.
- La réponse ferme la demande dans l'interface (CLI comme Desktop) et déclenche `permission.replied` dans le flux.

### Résultats des tests

| Outil | Décision envoyée | Résultat |
| --- | --- | --- |
| opencode CLI | `reject` + message | Commande refusée, message cité par l'agent |
| opencode CLI | `once` | Commande exécutée, `/tmp/TEST-OC` créé |
| opencode Desktop | `once` | `permission.replied` reçu, commande exécutée |

L'interface d'opencode affiche aussi le modèle (Claude Sonnet 5.5 via GitHub Copilot), le contexte utilisé (31 036 tokens, 3 %) et le coût (0,02 $) : des infos que `session.usage.updated` devrait fournir.

## Correspondance événements → états des cartes

Les deux sources se ramènent aux mêmes états de carte. Le service Go normalise les événements Claude et opencode dans son propre format, et l'écran ne voit pas la différence.

| État de la carte | Claude Code (hooks) | opencode (flux) |
| --- | --- | --- |
| Nouvelle carte | `SessionStart` | `session.created` |
| En cours | `UserPromptSubmit`, `PreToolUse` | `session.status`, `session.execution.started` |
| T'attend | `PermissionRequest` (+ `Notification permission_prompt` si Desktop affiche son dialogue) | `permission.asked` |
| Demande traitée | `PostToolUse` sur le même outil, ou `PermissionDenied` | `permission.replied` |
| Terminé (attend un message) | `Stop` | `session.idle`, `session.execution.succeeded` |
| Échec | `PostToolUseFailure`, `StopFailure` (non testés) | `session.execution.failed` |
| Carte retirée | `SessionEnd` | `session.deleted`, `session.archived` |

### Identifiants et enrichissement

| Info | Claude Code | opencode |
| --- | --- | --- |
| Identifiant de carte | `session_id` | `sessionID` |
| Projet | `cwd` | `location.directory` |
| Titre | transcript, `customTitle` | `session.renamed` ou `GET /api/session/{id}` |
| Modèle | transcript, `message.model` | `session.model.selected` |
| Branche, donc ticket | transcript, `gitBranch` | `vcs.branch.updated` |
| Contexte | transcript, `message.usage` | `session.usage.updated` |
| Origine | transcript, `entrypoint` | opencode (CLI et Desktop indiscernables à ce stade) |

Les valeurs entre parenthèses ou marquées « non testés » viennent de la liste des événements disponibles, pas d'un essai.

## Limites, points ouverts et risques

Le principal point ouvert est la source des quotas : aucun des mécanismes testés ne donne le pourcentage de la fenêtre de 5 heures ou de la semaine du forfait Claude Max.

| Sujet | Constat | Conséquence |
| --- | --- | --- |
| Quotas Claude Max et Copilot | Absents des hooks, du transcript et de l'API opencode testée | Source à trouver avant l'écran de quotas |
| Format du transcript Claude | Interne, non documenté comme stable | Lecture tolérante, à revalider à chaque mise à jour |
| Message libre vers Claude Desktop | Aucune interface | Réponse vocale possible seulement via un refus avec message, ou côté opencode |
| Taille de fenêtre de contexte | Non fournie par Claude Code | Réglage par modèle dans le service |
| Port du service opencode | Peut changer au redémarrage | Relire `opencode service status` |
| API opencode | Une partie des routes est marquée expérimentale | Surveiller les changements de version |
| Clé `permission` d'opencode | Dépréciée au profit de `permissions` | Syntaxe des nouvelles règles à vérifier |
| Ticket Windows sur Desktop | Un ticket GitHub décrit un hook d'autorisation ignoré sous Windows | Non reproduit sur Mac ; à retester après mises à jour |
| Conteneurs et agents autonomes | Authentification par jeton et conditions d'usage de l'abonnement non vérifiées | À vérifier avant toute exécution en conteneur |

### Non testé à ce stade

- Refus envoyé depuis l'extérieur vers opencode Desktop (seule l'autorisation a été essayée).
- Décision `always` côté opencode, et `updatedInput` ou `interrupt` côté Claude.
- Événements `PermissionDenied`, `PostToolUseFailure` et `StopFailure` côté Claude.
- Hooks HTTP (`"type": "http"`) : seuls les hooks de type commande ont été essayés.
- Distinction CLI / Desktop dans les événements opencode.

## Prochaines étapes

L'étape suivante est un service Go en mode texte : il reçoit les hooks Claude, écoute le flux opencode, affiche les demandes dans le terminal et répond au clavier. L'écran P4 remplacera ensuite le terminal.

1. Définir le format d'événements commun (session, demande, décision, statut, usage).
2. Côté Claude : un hook HTTP `PermissionRequest` bloquant vers le service, avec délai et sortie sans décision par défaut, plus des hooks asynchrones pour les autres événements.
3. Côté opencode : connexion au flux `/api/event` (Basic, mot de passe de `service.json`) et réponse via la route `reply`.
4. Enrichissement des cartes : lecture tolérante du transcript Claude, événements de session opencode.
5. Empaqueter la partie Claude en plugin (hooks dans `hooks/hooks.json`) pour une installation unique.
6. Brancher l'écran P4 à la place du terminal.
7. Chercher une source pour les quotas.

## Annexe : commandes de test

### Claude Code

```bash
# Enregistrer chaque événement (hook asynchrone)
cat > ~/.claude/hooks/log-event.sh <<'EOF'
#!/bin/sh
printf '%s\n' "$(cat)" >> "$HOME/claude-hooks-test.jsonl"
EOF
chmod +x ~/.claude/hooks/log-event.sh

# Lire le journal
jq -c '{e: .hook_event_name, tool: .tool_name, type: .notification_type, cmd: .tool_input.command}' ~/claude-hooks-test.jsonl

# Infos d'une session depuis son transcript
jq -c 'select(.type=="assistant") | {model: .message.model, branch: .gitBranch, usage: .message.usage}' "$T" | tail -1
jq -r 'select(.type=="custom-title") | .customTitle' "$T" | tail -1
jq -r '.entrypoint // empty' "$T" | sort -u
```

### opencode

```bash
# Adresse du service et description de l'API
opencode service status
opencode api GET /openapi.json > /tmp/oc-openapi.json

# Flux d'événements en direct
PORT=$(opencode service status | sed -E 's#.*:([0-9]+).*#\1#')
OC_PASS=$(jq -r .password ~/.config/opencode/service.json)
curl -N -u "opencode:$OC_PASS" "http://127.0.0.1:$PORT/api/event?types=permission.asked&types=permission.replied&types=session.status&types=session.idle"

# Demandes en attente pour un projet
opencode api GET '/api/permission/request?location[directory]=/Users/jbwittner/workspace/bankwiz' | jq

# Répondre
opencode api POST "/api/session/$SID/permission/$RID/reply?location[directory]=/Users/jbwittner/workspace/bankwiz" -d '{"decision":"once"}'
```

Pièges rencontrés sur ce Mac : `grep`, `cat`, `ls` et `cp` sont des alias (`rg`, `bat`, `eza`, `cp -i`) ; préfixer par `command`. Sous zsh, un motif sans correspondance annule toute la commande : utiliser `(N)`, par exemple `rm -f /tmp/TEST-OC*(N)`.
