# Configuration du serveur

Le serveur lit un fichier `config.json` facultatif au démarrage :

| Système | Fichier |
| --- | --- |
| macOS | `~/Library/Application Support/agent-beacon/config.json` (dossier du service) |
| ailleurs | `~/.config/agent-beacon/config.json` (`$XDG_CONFIG_HOME`) |

`agent-beacon -config <fichier>` en lit un autre (il doit alors exister).

## Règles

- Le fichier ne donne que les clés à changer ; les autres gardent leur valeur par défaut.
- Une **clé inconnue**, un mauvais type ou une **valeur hors bornes** est refusé : le serveur ne démarre pas et dit pourquoi. Un réglage mal écrit n'est jamais ignoré en silence.
- Le fichier est lu au démarrage : après une modification, `./dev.sh restart` (qui vérifie le fichier avant de relancer le service). `./dev.sh check` montre le fichier lu et les valeurs effectives.
- [`server/config.example.json`](../server/config.example.json) donne toutes les clés à leur valeur par défaut ; un test vérifie qu'il correspond au code et que chaque clé est décrite ici.

Exemple :

```json
{
  "logs": { "max_size_mb": 10 }
}
```

## Clés

### `logs` : journal du serveur

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `logs.max_size_mb` | `5` | 1 à 100 | Taille maximale du fichier de journal courant, en Mo. Au-delà, il devient `agent-beacon.log.1` et un nouveau fichier commence. |
| `logs.keep` | `3` | 1 à 20 | Nombre d'anciens fichiers gardés (`.1` à `.N`) ; le plus vieux est supprimé. |

Le journal occupe donc au plus (`keep` + 1) × `max_size_mb` Mo : 20 Mo par défaut. Voir [docs/serveur.md](serveur.md#journal).

### `requests` : demandes en attente

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `requests.timeout_s` | `300` | 10 à 540 | Délai d'une demande (permission, question), en secondes. Sans décision d'un afficheur dans ce délai, la demande est retirée et l'outil garde son dialogue normal : **jamais d'autorisation**. Les hooks de Claude Code sont déclarés avec un délai plus long d'une minute (plafonné à 600 s) : c'est toujours le serveur qui rend la main. |

La borne haute laisse une marge sous le délai par défaut des hooks de Claude Code (600 s) : leur hook est installé avec un délai plus long que celui-ci, pour que ce soit toujours le serveur qui rende la main. Après un changement de cette clé, `./dev.sh hooks install` remet ce délai à jour dans `~/.claude/settings.json` (l'onglet Statut et `./dev.sh hooks status` disent « à mettre à jour » d'ici là). Voir [docs/serveur.md](serveur.md#cycle-des-demandes).

### `web` : page de suivi

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `web.port` | `7342` | 0, ou 1024 à 65535 | Port de la page de suivi, servie sur `127.0.0.1` seulement. `0` ferme la page, et avec elle le point d'écoute des hooks de Claude Code (source `claude-code` en erreur) et l'icône. 7342 est le port de l'ancien tableau de bord : les favoris restent bons. |

Un port déjà pris n'empêche pas le serveur de tourner : le journal dit « page de suivi fermée » avec la raison. Voir [docs/interface.md](interface.md).

### `menubar` : icône de barre des menus

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `menubar.enabled` | `true` | `true` ou `false` | Le serveur lance l'icône (`beacon-menubar`, macOS seulement), la relance si elle plante et l'arrête avec lui. Elle lit l'état sur la page de suivi : avec `web.port` à `0`, pas d'icône. |

Programme absent ou plantages répétés : le serveur continue sans icône et le dit dans le journal. Voir [docs/interface.md](interface.md#icône-de-barre-des-menus).

### `notifications` : sortes de notifications

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `notifications.permission` | `true` | `true` ou `false` | Notification « Autorisation demandée » pour chaque permission en attente. |
| `notifications.question` | `true` | `true` ou `false` | Notification « Question posée » pour chaque question ou plan à approuver. |
| `notifications.failed` | `true` | `true` ou `false` | Notification « Échec » quand un tour finit sur une erreur (quota, API…). |
| `notifications.done` | `true` | `true` ou `false` | Notification « Terminé » quand un tour qui travaillait se termine (jamais pour une session autonome, `claude -p`). |

Une sorte désactivée n'entre plus dans la file : ni écran, ni son, ni ligne sur la page. Les demandes, elles, restent ouvertes et décidables : désactiver `permission` n'autorise ni ne refuse rien. Voir [docs/serveur.md](serveur.md#notifications).

Exemple, sans « Terminé » :

```json
{
  "notifications": { "done": false }
}
```

### `opencode` : source opencode

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `opencode.enabled` | `true` | `true` ou `false` | Le serveur suit le service local d'opencode (sessions de la TUI et d'opencode Desktop, permissions et questions) et y exécute les décisions. `false` : la source n'est pas lancée et rien n'est lu, pas même `service.json`. |

Service opencode arrêté : la source est en erreur dans l'onglet Statut, avec la raison, et réessaie seule (1 s à 30 s d'attente). Voir [docs/sources.md](sources.md#opencode).
