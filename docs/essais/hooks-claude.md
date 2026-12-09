# Essai : hooks de Claude Code pour le serveur

8 décembre 2026 · session S1 de la [feuille de route](../../ROADMAP.md)

## Verdict

**Plan B retenu : un petit binaire Go, `beacon-hook`, déclaré en hook `command` pour tous les événements.** Les hooks HTTP (`"type": "http"`) fonctionnent pour bloquer et décider, mais ils ne sont pas silencieux quand le serveur est arrêté et ne reçoivent pas `SessionStart`. Le binaire lit l'événement sur l'entrée standard, le poste au serveur en boucle locale avec le jeton, recopie la réponse ; serveur absent, erreur ou délai : il sort avec le code 0 sans rien écrire.

| Critère | Hooks HTTP | Binaire en hook `command` |
| --- | --- | --- |
| `PermissionRequest` bloquant, allow / deny / sans décision | oui | oui |
| Silencieux serveur arrêté | **non** : « UserPromptSubmit hook error · connect ECONNREFUSED » dans le terminal, erreur `SessionEnd` en `-p` | oui (CLI interactif, `-p` et Desktop) |
| `SessionStart` reçu | **non** (ni asynchrone ni synchrone, ni en `-p` ni en interactif) | oui |
| Coût par événement | aucun processus | ~6 ms (lancement + POST local) |
| Jeton | en-tête par variable d'environnement (`allowedEnvVars`) ou en clair dans `settings.json` | lu par le binaire dans un fichier du serveur |

Versions : Claude Code CLI 2.1.323, Claude Desktop (onglet Code) avec Claude Code 2.1.335, macOS.

## Montage de l'essai

Code jetable, non versionné : un serveur Go (`127.0.0.1:7399`) qui journalise chaque hook en JSONL, garde chaque `PermissionRequest` ouverte et attend une décision donnée à la main (`POST /decide?id=…&d=allow|deny|none|interrupt`), ou une décision automatique. Un dossier de test avec un `.claude/settings.json` déclarant les hooks (projet, pour ne pas toucher `~/.claude/settings.json`). Essais automatiques avec `claude -p --model haiku`, puis interactifs dans un terminal et dans une session Desktop.

```mermaid
sequenceDiagram
    participant C as Claude Code (CLI ou Desktop)
    participant H as beacon-hook
    participant S as Serveur
    C->>H: PermissionRequest (stdin)
    H->>S: POST /hook + jeton
    Note over C: le dialogue normal s'affiche aussi
    alt décision depuis un afficheur
        S-->>H: {"hookSpecificOutput": …allow|deny…}
        H-->>C: stdout
        Note over C: dialogue fermé, décision appliquée
    else réponse dans le terminal ou Desktop
        C--xH: processus du hook tué
        Note over S: connexion coupée → demande retirée
    else délai du serveur
        S-->>H: 200 vide
        H-->>C: rien → le dialogue reste seul juge
    end
```

## Constats

### Décider une permission

- Réponse d'autorisation : `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`. Refus : `"behavior":"deny","message":"…"` ; Claude cite le message.
- Décision tardive : autorisée après 12, 14, 17 et 25 s ; le dialogue affiché pendant l'attente se **ferme tout seul** (CLI et Desktop) et la commande s'exécute (`PostToolUse`). Attente de 5 min 5 s (binaire, hook à 420 s) : autorisation appliquée normalement.
- **Sans décision** : réponse vide (200), `{}`, 204 ou 500 rendent tous la main au dialogue normal ; en `-p`, personne ne répond, donc refus. Avec le binaire : rien sur la sortie, code 0. Le serveur répondra 200 vide.
- `interrupt: true` (avec `deny`) arrête la session net (« Execution error » en `-p`), sans `Stop`. À ne pas utiliser.
- **Délai côté Claude** : un hook à `timeout: 8` est annulé à 8,0 s pile (le serveur voit la connexion coupée), puis dialogue normal. Défaut documenté : 600 s pour `command` et `http`. Le délai du hook doit rester supérieur à celui du serveur pour que ce soit le serveur qui rende la main.
- Pendant l'attente, le dialogue normal s'affiche (CLI et Desktop) et une `Notification` `permission_prompt` arrive ~6 s après la demande.

### Demande répondue ailleurs

| Cas | Ce que voit le serveur |
| --- | --- |
| Permission d'outil autorisée ou refusée dans le terminal ou dans Desktop | la requête du hook est **coupée** (processus tué, 3 à 5 s après la demande) ; si autorisée, `PostToolUse` suit |

> **Correction (S8)** : avec Claude Code 2.1.323 dans un terminal interactif, une permission autorisée dans le dialogue a été appliquée sans que le hook en attente soit tué (toujours vivant une minute et demie plus tard) ; refusée par Échap, le hook est bien coupé. La coupure n'est donc pas une garantie : la source retire aussi la demande à l'activité suivante de la session (`PostToolUse` du même appel, `Stop`, `UserPromptSubmit`). Vérifié automatiquement par `./dev.sh e2e claude`. Voir [docs/sources.md](../sources.md#demandes).

| Question (`AskUserQuestion`) répondue | requête **non coupée** ; `PostToolUse` de `AskUserQuestion` (avec `answers`), puis `Stop` |
| Plan (`ExitPlanMode`) refusé avec un commentaire | requête **non coupée** ; ni `PostToolUse` ni `PermissionDenied`, seulement `Stop` à la fin de la réponse |
| Session arrêtée pendant l'attente | `SessionEnd`, puis requête coupée |

`PermissionDenied` ne vient **que du mode auto** (refus du classifieur), jamais d'un refus de l'utilisateur. Règle pour le serveur : une demande disparaît quand sa connexion est coupée, et une question ou un plan disparaît à la première activité suivante de sa session (`PostToolUse` de cet outil, `PreToolUse` d'un autre, `Stop`, `UserPromptSubmit`, `SessionEnd`).

### Questions et plans

- `AskUserQuestion` et `ExitPlanMode` passent par `PermissionRequest`, comme une permission d'outil. `tool_input` d'une question : `questions[]` (`question`, `header`, `options[]` `label`/`description`, `multiSelect`) ; d'un plan : `plan` (Markdown) et `planFilePath`.
- La question ou le plan s'affiche normalement pendant que le hook attend. Le serveur les montre et répond **sans décision** (conception : jamais décidés par le serveur).
- Testé en CLI ; en Desktop, seule la permission d'outil l'a été.

### Autres événements

- `PostToolUseFailure` : une commande autorisée qui échoue (`error` « Exit code 2… », `is_interrupt`, `duration_ms`, `tool_use_id`). C'est un échec **d'outil**, courant ; ce n'est pas l'« échec » d'une session.
- `StopFailure` : fin de tour sur erreur d'API (`error` : `model_not_found`, `rate_limit`, `server_error`…, `last_assistant_message`). C'est lui, l'« échec » d'une session.
- `Notification` : `permission_prompt` (dialogue affiché) et `idle_prompt` (« Claude is waiting for your input », ~60 s après `Stop`).
- `SubagentStop` arrive après certains tours sans sous-agent visible (tâche interne de Claude) : à ignorer pour l'état.
- Pas de `Stop` après un refus dans le dialogue (« Interrupted · What should Claude do instead? »).
- `SessionStart` (avec `source` `startup`/`resume`/`clear`…, `model`, `transcript_path`) n'arrive qu'aux hooks `command`.
- Desktop : `entrypoint` du transcript = `claude-desktop`, `cli` pour un `claude` lancé dans un terminal (y compris celui de l'app Desktop).

### Ce qui ne déclenche aucune demande

- **Mode auto** : les commandes validées par le classifieur passent sans `PermissionRequest`. L'afficheur ne verra que ce que le classifieur renvoie à l'utilisateur (et `PermissionDenied` pour ses refus).
- En interactif, des commandes sans danger (`touch` dans `/tmp`, `curl -sI` déjà autorisé) passent directement ; en `-p`, la même commande demande une permission (hors du dossier de travail).
- `rtk` réécrit la commande avant la demande : `PermissionRequest` montre `rtk curl -sI …`, la commande réellement lancée.

### Serveur arrêté

- Hooks HTTP : erreurs visibles (`UserPromptSubmit hook error`, `SessionEnd hook … failed: connect ECONNREFUSED`), pas de latence mesurable (refus de connexion immédiat).
- Binaire : rien d'affiché, ni en CLI ni en Desktop, aucun ralentissement senti ; `-p` sans serveur : sortie propre.

## Conséquences pour la source Claude Code (S8–S9)

- `beacon-hook` dans `server/cmd/`, installé à côté du serveur ; toutes les entrées de `settings.json` en `command` vers son chemin absolu. Événements observés en `async: true` avec un délai court ; `PermissionRequest` synchrone, délai du hook (ex. 360 s) > délai du serveur (5 min).
- Le binaire ne décide jamais rien lui-même : il ne fait que recopier la réponse du serveur. Toute erreur = rien écrit.
- Jeton lu dans un fichier du dossier du serveur (droits 0600) : rien à mettre dans l'environnement de Claude Desktop, rien en clair dans `settings.json`.
- Retrait d'une demande : connexion coupée (permission répondue ailleurs, session fermée, délai de Claude) ; questions et plans retirés à l'activité suivante de la session.
- « Échec » d'une session = `StopFailure` ; `PostToolUseFailure` ne sert qu'au fil d'activité.
- Nouvelle session : `SessionStart` ; sessions déjà ouvertes : amorçage depuis `~/.claude/sessions/<pid>.json`, et toute session inconnue qui envoie un événement est créée.
- `/hooks` dans Claude montre les hooks installés et leur source, utile pour la doc d'installation.

## Non testé

- Question et plan dans Desktop.
- Plusieurs demandes simultanées de sessions différentes (le serveur d'essai les gère, aucun cas réel provoqué).
- Délai maximal accepté pour `timeout` (non documenté ; 600 s par défaut ; 420 s essayé avec une attente de 5 min).
- Comportement pendant une mise à jour de Claude Code ou un changement de `settings.json` en cours de session (Claude surveille le fichier : `ConfigChange`).
