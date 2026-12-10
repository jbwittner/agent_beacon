# Configuration du serveur

Le serveur lit un fichier `config.json` facultatif au démarrage ; l'onglet **Réglages** de la page de suivi le modifie et applique la plupart des clés sans redémarrer ([docs/interface.md](interface.md#réglages)) :

| Système | Fichier |
| --- | --- |
| macOS | `~/Library/Application Support/agent-beacon/config.json` (dossier du service) |
| ailleurs | `~/.config/agent-beacon/config.json` (`$XDG_CONFIG_HOME`) |

`agent-beacon -config <fichier>` en lit un autre (il doit alors exister).

## Règles

- Le fichier ne donne que les clés à changer ; les autres gardent leur valeur par défaut.
- Une **clé inconnue**, un mauvais type ou une **valeur hors bornes** est refusé : le serveur ne démarre pas et dit pourquoi. Un réglage mal écrit n'est jamais ignoré en silence.
- Le fichier est lu au démarrage. Modifié depuis l'onglet **Réglages**, il est vérifié, écrit d'un coup (seulement les clés qui diffèrent du défaut, un fichier modifié à la main entre-temps n'est jamais écrasé) et appliqué tout de suite, sauf les clés marquées « au redémarrage » ci-dessous. Modifié à la main, il est pris en compte au redémarrage (`./dev.sh restart`, qui vérifie le fichier avant de relancer le service) ou au prochain enregistrement depuis la page. `./dev.sh check` montre le fichier lu et les valeurs effectives.
- Chaque clé est décrite aussi dans le code (aide, bornes, à chaud ou non, `internal/config/edit.go`) pour le formulaire ; un test vérifie qu'aucune ne manque.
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

Le journal occupe donc au plus (`keep` + 1) × `max_size_mb` Mo : 20 Mo par défaut. **À chaud** : le nouveau plafond vaut dès la prochaine écriture, et les anciens fichiers au-delà d'un `keep` plus petit sont supprimés tout de suite. Voir [docs/serveur.md](serveur.md#journal).

### `requests` : demandes en attente

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `requests.timeout_s` | `300` | 10 à 540 | Délai d'une demande (permission, question), en secondes. Sans décision d'un afficheur dans ce délai, la demande est retirée et l'outil garde son dialogue normal : **jamais d'autorisation**. Les hooks de Claude Code sont déclarés avec un délai plus long d'une minute (plafonné à 600 s) : c'est toujours le serveur qui rend la main. |

La borne haute laisse une marge sous le délai par défaut des hooks de Claude Code (600 s) : leur hook est installé avec un délai plus long que celui-ci, pour que ce soit toujours le serveur qui rende la main. Après un changement de cette clé, `./dev.sh hooks install` remet ce délai à jour dans `~/.claude/settings.json` (l'onglet Statut et `./dev.sh hooks status` disent « à mettre à jour » d'ici là). **À chaud** : le nouveau délai vaut pour les demandes ouvertes ensuite ; celles déjà ouvertes gardent le leur. Le retour de l'onglet Réglages rappelle de réinstaller les hooks. Voir [docs/serveur.md](serveur.md#cycle-des-demandes).

### `web` : page de suivi

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `web.port` | `7342` | 0, ou 1024 à 65535 | Port de la page de suivi, servie sur `127.0.0.1` seulement. `0` ferme la page, et avec elle le point d'écoute des hooks de Claude Code (source `claude-code` en erreur) et l'icône. 7342 est le port de l'ancien tableau de bord : les favoris restent bons. |

**Au redémarrage** seulement : la page elle-même changerait d'adresse. Un port déjà pris n'empêche pas le serveur de tourner : le journal dit « page de suivi fermée » avec la raison. Voir [docs/interface.md](interface.md).

### `menubar` : icône de barre des menus

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `menubar.enabled` | `true` | `true` ou `false` | Le serveur lance l'icône (`beacon-menubar`, macOS seulement), la relance si elle plante et l'arrête avec lui. Elle lit l'état sur la page de suivi : avec `web.port` à `0`, pas d'icône. |

**À chaud** : passée à `false`, l'icône est arrêtée ; à `true`, elle est lancée. Programme absent ou plantages répétés : le serveur continue sans icône et le dit dans le journal. Voir [docs/interface.md](interface.md#icône-de-barre-des-menus).

### `notifications` : sortes de notifications

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `notifications.permission` | `true` | `true` ou `false` | Notification « Autorisation demandée » pour chaque permission en attente. |
| `notifications.question` | `true` | `true` ou `false` | Notification « Question posée » pour chaque question ou plan à approuver. |
| `notifications.failed` | `true` | `true` ou `false` | Notification « Échec » quand un tour finit sur une erreur (quota, API…). |
| `notifications.done` | `true` | `true` ou `false` | Notification « Terminé » quand un tour qui travaillait se termine (jamais pour une session autonome, `claude -p`). |

**À chaud**. Une sorte désactivée n'entre plus dans la file : ni écran, ni son, ni ligne sur la page. Les demandes, elles, restent ouvertes et décidables : désactiver `permission` n'autorise ni ne refuse rien. Voir [docs/serveur.md](serveur.md#notifications).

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

**À chaud** : passée à `false`, la source est arrêtée, ses sessions et ses demandes oubliées sans aucune décision (le dialogue d'opencode reste seul juge) ; à `true`, elle est relancée tout de suite. Service opencode arrêté : la source est en erreur dans l'onglet Statut, avec la raison, et réessaie seule (1 s à 30 s d'attente). Voir [docs/sources.md](sources.md#opencode).

### `displays` : liaisons USB avec les afficheurs

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `displays.enabled` | `true` | `true` ou `false` | Le serveur ouvre les ports USB des afficheurs connus et leur envoie l'état. `false` : aucun port n'est ouvert et les liaisons sont fermées. |

**À chaud** : passée à `false`, les liaisons se ferment tout de suite ; à `true`, les ports candidats sont rouverts. Les fiches des écrans (nom, rubriques envoyées, ports exclus, `usb_en_plus`) ne sont pas dans `config.json` mais dans `afficheurs.json`, même dossier, réglées depuis l'onglet Afficheurs (voir [docs/serveur.md](serveur.md#fiches-des-afficheurs)). Le serveur de test e2e désactive les afficheurs : aucun port ouvert en CI.

### `quotas` : mesure des quotas Claude et Copilot

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `quotas.claude.enabled` | `true` | `true` ou `false` | Mesure des quotas Claude. `false` : planificateur arrêté, aucun identifiant lu, aucune requête ; le quota est publié `disabled`. |
| `quotas.claude.interval_min` | `10` | 5 à 15 min | Minutes entre deux mesures des quotas Claude. Plus court, Anthropic risque de refuser (429) ; au-delà de 15, une mesure saine risquerait de passer pour périmée. |
| `quotas.copilot.enabled` | `true` | `true` ou `false` | Mesure des quotas Copilot, mêmes règles que Claude. |
| `quotas.copilot.interval_min` | `2` | 1 à 15 min | Minutes entre deux mesures des quotas Copilot. |
| `quotas.stale_min` | `20` | 20 à 120 min | Âge au-delà duquel une mesure est montrée périmée (grisée, avec son âge) et ne compte plus dans l'alerte de quota ; commun aux deux fournisseurs. La borne basse (20) reste au-dessus de 15 × 1,1 : jamais de contradiction avec l'intervalle le plus long. |

**À chaud** : désactiver un fournisseur arrête sa mesure (une mesure en cours est abandonnée sans rien changer) ; le réactiver la relance, en respectant l'échéance déjà connue. Changer `stale_min` republie les deux quotas avec le nouveau seuil ; changer un intervalle ramène l'échéance au plus à « maintenant + nouvel intervalle », sans jamais écourter une attente consécutive à un 429 ni l'attente de 30 min après un accès au trousseau macOS refusé. Le serveur de test e2e désactive les deux fournisseurs : aucune requête réelle en CI.

### `context` : taille du contexte des modèles

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `context.windows` | `{"claude-": 200000}` | au plus 32 entrées ; préfixe de 1 à 64 caractères sans espace, `=` ni `,` ; 1 à 10 000 000 tokens | Tokens de contexte par **préfixe de nom de modèle**, pour le contexte en % de la page et des afficheurs (« 84 846 tokens · 42 % »). Le plus long préfixe qui commence le nom du modèle l'emporte (`claude-opus-5-5` passe avant `claude-`). La taille donnée par l'outil passe avant la table (opencode la donne pour ses modèles, Claude Code jamais). Un calcul au-dessus de 100 % (session à 1 M de contexte non déclarée) ne montre pas de pourcentage plutôt qu'un chiffre faux. Table vide : pas de pourcentage. |

Dans le fichier, la table est un objet qui **remplace** celle par défaut (un préfixe en double est refusé) (`{"context": {"windows": {"claude-": 200000, "gpt-5": 400000}}}` ; `null` = table vide). Dans l'onglet Réglages, c'est un champ texte d'une entrée `préfixe = tokens` par ligne.

**À chaud** : la nouvelle table sert dès le prochain rendu de la page et le prochain instantané des afficheurs.
