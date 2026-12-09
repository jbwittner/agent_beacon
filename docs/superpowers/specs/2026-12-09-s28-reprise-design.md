# S28 — Reprise de ce que beacon-host a laissé

Session S28 de la [feuille de route](../../../ROADMAP.md), F47 de la [conception de la refonte](2026-12-07-refonte-agent-beacon-design.md). Suite de [S27](2026-12-09-s27-quotas-design.md).

## Intention

beacon-host (supprimé en S5) a laissé dans `<cache>` (`~/Library/Caches/agent-beacon/`) 35 jours d'historique des quotas et son dernier état de mesure. Les graphes de l'onglet Quotas n'ont que ce que le nouveau serveur a mesuré depuis S27 : on reprend l'ancien historique pour qu'ils soient pleins tout de suite, et l'état pour qu'un premier démarrage ne fasse pas de requête en trop.

## Décidé avec l'auteur

- Reprise **automatique au démarrage**, **une seule fois**.
- La vérification de **parité avec `v1.4.0`** attend les écrans (après S26) : non traitée ici, reste « à faire » dans la ROADMAP.

## Approches

| | Approche | Retenue |
| --- | --- | --- |
| A | Automatique au démarrage, une fois, notée dans un fichier témoin | **oui** (choix de l'auteur) : rien à retenir, un `./dev.sh restart` suffit |
| B | Commande à part (`./dev.sh import`) | non : geste à ne pas oublier, serveur à arrêter pendant la reprise |

## Ce qui est repris

| Ancien fichier (`<cache>/`) | Nouveau | Règle |
| --- | --- | --- |
| `history.jsonl` (`{"at","provider","windows":{"five_hour":{"used","resets_at"},…}}`) | fusionné dans `<cache>/quotas/historique.jsonl` | lignes illisibles sautées (comptées) ; `resets_at` → `reset_at` ; pas de compte Copilot (l'ancien n'en avait pas) ; fournisseurs `claude` et `copilot` seulement ; seuls les points des 35 derniers jours ; **sans doublon** (même fournisseur, même instant à la seconde près) ; un point déjà présent dans le nouvel historique l'emporte ; le résultat est trié par date et écrit d'un coup (réécriture atomique) |
| `claude-state.json`, `copilot-state.json` (`{"next_at","backoff_s","snapshot":{"acquired_at","five_hour"|"seven_day"|"month":{"used","resets_at","count":{"used","limit"}}}}`) | `<cache>/quotas/claude.json`, `copilot.json` | **seulement si le nouveau fichier n'existe pas** ; traduits au format S27 (`next_at`, `backoff_s`, `measure.measured_at`, `measure.windows`) ; le planificateur applique ensuite ses règles habituelles au chargement (échéance ramenée au plus à 1,1 × max(intervalle, attente), mesure de plus de 24 h ignorée) |
| ancienne config | — | aucune à traduire : le seul emplacement possible est le fichier `config.json` du serveur actuel ; dit dans la doc |

Les anciens fichiers ne sont **jamais modifiés ni supprimés** (leur suppression sera dite dans `docs/installation.md`, S29).

## Quand

Au démarrage de `serve`, sans `-demo`, après l'ouverture de l'historique et **avant** le lancement des planificateurs (l'état repris doit être lu par eux), que les fournisseurs soient activés ou non (un fichier local, aucune requête).

- Témoin `<cache>/quotas/reprise-beacon-host.json` : `{"at", "history": {"read", "imported", "skipped", "unreadable"}, "state": {"claude": "repris"|"déjà présent"|"absent"|"illisible", "copilot": …}}`. Présent : la reprise n'est jamais refaite.
- Rien de beacon-host trouvé (ni `history.jsonl` ni état) : aucun témoin, aucune ligne de journal (cas d'une installation neuve ou du serveur de test e2e).
- Erreur (fichier illisible en entier, écriture impossible) : une ligne de journal, pas de témoin, nouvel essai au démarrage suivant ; jamais bloquant.
- Journal : une ligne `reprise beacon-host : 6 559 mesures lues, 4 812 reprises (…), état Claude déjà présent, état Copilot déjà présent`.
- Onglet **Statut**, section des quotas : une ligne « Reprise de beacon-host le 9 déc. 15:20 : 4 812 mesures » quand le témoin existe.

## Non-objectifs

- Parité avec `v1.4.0` (après les écrans).
- Suppression des anciens fichiers.
- Reprise de l'ancien `beacon-host.lock` (laissé tel quel).

## Tests

Fichiers d'exemple au format de `v1.4.0` (`git show v1.4.0:host/internal/history/history.go`, `poll/state.go`) dans `testdata/` : fusion triée et sans doublon (un point déjà dans le nouvel historique gardé tel quel), points de plus de 35 jours écartés, ligne illisible comptée, `resets_at` traduit ; état repris quand le nouveau manque, laissé quand il existe, illisible signalé ; témoin écrit puis reprise non refaite ; rien trouvé → aucun fichier créé ; erreur → pas de témoin ; anciens fichiers identiques à l'octet après la reprise ; aucune requête réseau (la reprise ne touche pas aux mesureurs). Page : ligne Statut.

## Doc

`docs/serveur.md` (fichiers du cache, reprise), `docs/sources.md` (section quotas), `docs/interface.md` (ligne Statut), `CLAUDE.md`, `ROADMAP.md` (case « Import » cochée pour l'historique et l'état ; parité laissée à faire).

## Laissé au constructeur

Noms des fonctions et du fichier (`internal/quotas/reprise.go` proposé), forme exacte du texte du journal et de la ligne Statut.
