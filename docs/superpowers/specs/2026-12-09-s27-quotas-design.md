# S27 — Quotas mesurés, historique et graphes

Conception de la session S27 de la [feuille de route](../../../ROADMAP.md) (étape 7), fonctionnalités F21–F26 de la [conception de la refonte](2026-12-07-refonte-agent-beacon-design.md).

## Intention

Depuis la suppression de beacon-host (S5), personne ne mesure les quotas : la page, l'icône et l'instantané des afficheurs ne voient que les données de test de `-demo`. S27 rebranche les **vraies mesures** de Claude (fenêtres 5 h et 7 jours) et de Copilot (crédits du mois), garde un **historique** sur le disque et le montre en **graphes SVG** dans un nouvel onglet **Quotas** de la page. Le modèle `core.Quota`, les règles d'affichage (`internal/display`), l'alerte de l'icône (`quota_alert`) et l'instantané du protocole existent déjà : ils reçoivent maintenant des mesures réelles ; seul le seuil « périmé », jusqu’ici fixe (20 min), devient réglable et voyage avec chaque quota.

## Objectifs

- Mesures réelles Claude et Copilot, publiées dans le cœur par `core.SetQuota`.
- Intervalle de mesure **réglable pour chacun**, fournisseur **désactivable**, le tout **à chaud** depuis l'onglet Réglages.
- Mêmes règles que `v1.4.0` (référence, pas code recopié) : jeton en lecture seule, jamais rafraîchi, jamais écrit ni journalisé ; échéance en heure murale ; 429 respectés ; état gardé pour qu'un redémarrage ne coûte aucune requête.
- Historique de 35 jours dans le cache, graphes générés en Go (Claude 7 jours, Copilot 30 jours).
- Onglet **Quotas** détaillé ; l'onglet **En cours** garde ses cartes de quotas simples.

## Non-objectifs

- Reprendre l'état et l'historique de beacon-host : **S28** (les anciens fichiers restent à la racine du cache, intacts).
- Bouton « Mesurer maintenant » : écarté, c'est le chemin le plus court vers les 429 de Claude.
- Nouvelles sources ou fenêtres (forfait Max…) : F27, plus tard.
- Changement des afficheurs ou du protocole : l'instantané porte déjà les quotas.

## Anti-objectifs (échec même si « ça marche »)

- Des **429 persistants** chez Anthropic (ce qui avait imposé 10 min en `v1.4.0`).
- Un jeton qui apparaît dans un log, un fichier, un message d'erreur, une page ou une réponse JSON.
- **Une seule requête**, ou une seule lecture d'identifiants, pour un fournisseur désactivé — ou en `-demo`.
- Une donnée de test dans l'historique sur disque.
- Une fenêtre absente montrée à 0 %.

## Approches

| | Approche | Pour | Contre |
| --- | --- | --- | --- |
| A | Recopier `v1.4.0` presque tel quel + adaptateur vers `core.Quota` | le plus rapide, tests repris tels quels | deux modèles de quota ; la config à chaud se greffe mal |
| B | **Tout réécrire** dans `internal/quotas`, sur `core.Quota` seul, nouveau format de fichiers | code le plus propre, un seul modèle, conçu pour le réglage à chaud | on réécrit aussi la partie risquée (trousseau, endpoints, 429) ; S28 traduira les anciens fichiers |
| C | Hybride : endpoints et identifiants repris, colle réécrite | risque faible | deux styles dans le même paquet |

**Retenue : B**, choisie par l'auteur. Le risque de B est tenu par des tests qui reprennent **tous les cas** des tests de `v1.4.0` (`claude/*_test.go`, `copilot/copilot_test.go`, `poll/poll_test.go`, `history/history_test.go`, `dashboard/charts_test.go`) : `git show v1.4.0:host/internal/…` sert de cahier des charges.

## Ce que l'auteur a décidé

- Intervalle réglable pour les deux fournisseurs.
- Onglet **Quotas** à part pour le détail et les graphes ; **En cours** garde des quotas simples.
- Tout réécrire (B).
- Fichiers dans le **cache** du serveur (`internal/paths`), sous-dossier `quotas/`.
- Intervalle plafonné à 15 min, et seuil « périmé » réglable lui aussi (`quotas.stale_min`, au moins 20 min) : une mesure saine n’est jamais montrée périmée entre deux mesures, et l’alerte de quota ne s’éteint pas pour autant.

## Conception

### Vue d'ensemble

```mermaid
flowchart LR
    KC["Trousseau macOS<br/>Claude Code-credentials"] --> CM["Mesureur Claude"]
    AJ["auth.json d'opencode"] --> GM["Mesureur Copilot"]
    CM --> P1["Planificateur claude"]
    GM --> P2["Planificateur copilot"]
    P1 & P2 -->|SetQuota| CORE["Cœur"]
    P1 & P2 --> ST["quotas/claude.json<br/>quotas/copilot.json"]
    P1 & P2 --> H["quotas/historique.jsonl"]
    CORE --> WEB["Page (En cours, Quotas, Statut)"]
    CORE --> PROTO["Instantané afficheurs"]
    CORE --> MB["Icône (quota_alert)"]
    H --> WEB
```

Les quotas ne sont **pas** des `core.Source` (celles-ci portent sessions et demandes) : un paquet à part, `internal/quotas`, lancé par `cmd/agent-beacon` à côté de `core.Run`.

### Paquet `internal/quotas`

- **Mesureur** (une interface, deux implémentations) : `Measure(ctx) (Result, error)` où `Result` porte les fenêtres (`[]core.QuotaWindow`), l'heure de mesure (heure murale, `Round(0)`), les avertissements, et `Requested` (une requête est-elle partie chez le fournisseur ?). Erreurs typées :
  - `*Unavailable{Status core.QuotaStatus, Err}` : il faut une action de l'utilisateur (`token_expired`, `auth_refused`, `no_credentials`) ;
  - `*RateLimited{RetryAfter}` : 429 (ou 403 limité chez GitHub).
- **Claude** — identifiants : trousseau macOS par `/usr/bin/security find-generic-password -s "Claude Code-credentials" -w` (délai 30 s : macOS peut demander l'autorisation la première fois), fichier `$CLAUDE_CONFIG_DIR/.credentials.json` ou `~/.claude/.credentials.json` ailleurs (Linux, CI) ; seuls `claudeAiOauth.accessToken` et `expiresAt` (ms Unix, ou s par prudence) sont décodés, jamais le refresh token ; erreurs de décodage à texte fixe (un message JSON pourrait citer le secret) ; sortie de `security` effacée (`clear`) après usage ; fichier lisible par d'autres = avertissement. Requête : `GET https://api.anthropic.com/api/oauth/usage`, en-têtes `Authorization: Bearer`, `anthropic-beta: oauth-2025-04-20`, `Accept: application/json`, `User-Agent: agent-beacon/<version>` ; délai 10 s ; redirections refusées ; corps ≤ 64 Kio. Cycle du jeton : relu s'il manque ou expire dans moins de 60 s ; jamais de requête avec un jeton expiré (`token_expired`) ; après un 401, une seule relecture et un seul nouvel essai, puis `auth_refused` ; 403 = `auth_refused`. Lecture : `five_hour` et `seven_day`, `utilization` en pour cent (÷ 100), fenêtre absente / `null` / invalide = absente (jamais 0 %), reset absent ou illisible = inconnu sans perdre la valeur ; seul un corps qui n'est pas un objet JSON est une erreur.
- **Copilot** — identifiants : `$XDG_DATA_HOME/opencode/auth.json` ou `~/.local/share/opencode/auth.json`, entrée `github-copilot.refresh` (jeton GitHub durable ; `access` jamais copié). Lu une fois, relu après un 401 ou tant qu'il manque. Requête : `GET https://api.github.com/copilot_internal/user`, `Authorization: token …`, mêmes protections ; 401 → relecture + un essai puis `auth_refused` ; 403 sans signe de limite et 404 (pas de Copilot) = `auth_refused` ; 429, ou 403 avec `Retry-After` ou `X-RateLimit-Remaining: 0` = limité (`Retry-After` en secondes, sinon `X-RateLimit-Reset`). Lecture : `quota_snapshots.premium_interactions` ; `quota_remaining` préféré à `remaining` ; consommés = inclus − restants + dépassement, compte entier arrondi vers le bas, part = consommés / inclus (peut dépasser 1) ; sinon `percent_remaining` seul, sans compte ; illimité ou absent = fenêtre absente ; reset `quota_reset_date_utc` sinon `quota_reset_date` (minuit UTC).
- **Planificateur** (un par fournisseur, une goroutine) : échéance en heure murale comparée toutes les 5 s (une mesure due part dans les 5 s d'un réveil de veille, aucune si elle n'est pas due). Attente après une mesure :
  - requête réussie ou erreur après connexion : l'intervalle ± 10 % ;
  - limité : `Retry-After` s'il est non nul (jamais moins que l'intervalle), sinon attente doublée à chaque 429, de 2 × l'intervalle jusqu'à 30 min, et jamais moins que l'intervalle ; ± 10 % ; remise à zéro à la première réussite ;
  - pas de requête (identifiants absents, expirés) ou requête restée sur le PC (erreur `dial`) ou identifiants manquants constatés après un 401 : 1 min (aucune requête chez le fournisseur, réessayer vite ne risque pas de 429) ; `auth_refused` attend l'intervalle (chaque essai est une requête) ;
  - mesure coupée par l'arrêt : rien ne change, l'échéance gardée reste celle d'avant.
- **Publication dans le cœur** après chaque mesure (et au chargement de l'état) : `Status` = celui d'`Unavailable`, sinon `ok` ; fenêtres = dernière mesure réussie (une erreur ne la remplace ni ne la rajeunit, elle devient « périmée » après `quotas.stale_min`) ; `MeasuredAt`, `NextAt`, et `StaleAfter` (nouveau champ de `core.Quota`, `stale_after_s` en JSON, tiré de `quotas.stale_min`). Aucune mesure réussie et erreur passagère = `unavailable`. Désactivé = `Status: disabled`, sans fenêtres.
- **Détail** pour l'onglet Quotas, hors du modèle du cœur : `Details(provider)` rend l'origine des identifiants (« trousseau macOS », « fichier … »), l'intervalle, l'attente après 429 en cours, le dernier incident (heure, texte en français sans secret, prochaine tentative) et l'état du planificateur (`arrêté` + raison quand désactivé). La page le lit par une interface ; un changement de détail arrive toujours avec un `SetQuota`, donc avec un rafraîchissement de la page.
- **Journal** : une ligne au changement de statut, à chaque 429 (avec la prochaine tentative), aux avertissements (une fois tant qu'ils se répètent), aux erreurs d'écriture d'état ou d'historique (une fois, puis « rétablie ») ; jamais le jeton, ni le corps des réponses.

### État gardé — `<cache>/quotas/<fournisseur>.json`

`{"next_at", "backoff_s", "measure": {"measured_at", "windows": [...]}, "incident": {...}}` — aucun secret. Écriture atomique (temporaire puis renommage), fichier 0600, dossier 0700. Au démarrage, ou au réveil d'un fournisseur réactivé : échéance reprise mais ramenée au plus à `maintenant + 1,1 × max(intervalle, attente en cours)` (intervalle raccourci entre-temps) ; mesure reprise et publiée si elle a moins de **24 h** (au-delà, ignorée : fenêtres absentes, comme `max_age` de `v1.4.0`) ; fichier absent ou illisible = mesure immédiate (illisible : un avertissement). Avec `AGENT_BEACON_HOME`, tout va sous `<home>/cache/quotas/`.

### Historique — `<cache>/quotas/historique.jsonl`

Une ligne JSON par mesure **réelle** réussie : `{"at", "provider", "windows": {"five_hour": {"used", "reset_at", "count", "limit"}, …}}` (fenêtre absente = pas de clé). Gardée si plus récente que la dernière du fournisseur et différente d'elle, ou identique mais 10 min plus tard. 35 jours gardés ; réécriture complète (atomique) au plus une fois par jour pour oublier les anciennes, ajout en fin de fichier sinon ; ligne illisible sautée au chargement (comptée dans le journal) ; écriture impossible = gardé en mémoire, journalisé une fois. `Since(provider, from)` pour les graphes. Jamais de donnée de test sur le disque.

### Graphes SVG (Go, côté serveur)

Fonction pure (paquet `internal/charts` ou dans `internal/display`) : points → `<svg>` complet, testée par fichiers de référence (`-update` comme le protocole).

- Claude : 7 derniers jours, courbes « 5 h » et « 7 jours » ; Copilot : 30 derniers jours, courbe « crédits du mois ».
- Axe vertical 0 → max(100 %, plus haut point), lignes de seuil 80 % et 95 % ; graduations du temps à minuit local (« mer. 03 » sur 7 jours, « 03/12 » sur 30) ; deux mesures à plus de 45 min d'écart ne sont pas reliées (PC éteint, serveur arrêté) ; au plus 600 points par courbe, en gardant le plus haut de chaque intervalle (un pic ne disparaît jamais) ; dernière valeur en légende (« 62 % ») ; « aucune mesure sur cette période » sinon.
- Couleurs par classes CSS de la feuille embarquée (pas d'attribut `style` : CSP), lisibles en clair et en sombre ; `<title>` sur la courbe et la légende pour le survol ; textes échappés.
- Bord droit = maintenant arrondi à la minute, pour que le morceau SSE ne change pas à chaque rendu.

### Page

- **Onglet Quotas** (`/quotas`, entre En cours et Statut) : une carte par fournisseur suivi (Claude et Copilot toujours, mêmes règles que les cartes d'En cours) avec statut en clair (« À jour », « Périmé », message qui dit quoi faire : « Jeton expiré : ouvre Claude Code », « Accès refusé : reconnecte Copilot dans opencode », « Désactivé dans les réglages »), heure et âge de la mesure, prochaine mesure, chaque fenêtre (pourcentage, `<progress>`, compte, réinitialisation en durée et en date via `stamp`), origine des identifiants et intervalle, dernier incident, puis le graphe. Le graphe reste visible quand la mesure échoue. Morceau SSE propre, envoyé seulement s'il change, rendu au changement du cœur et toutes les 15 s comme les autres. Données de test : mention « données de test ».
- **En cours** : cartes de quotas inchangées, titre de la section cliquable vers l'onglet Quotas.
- **Statut** : une ligne par planificateur (« mesure toutes les 10 min », « en attente après 429 jusqu'à 22:40 », « arrêtée : désactivée (quotas.copilot.enabled = false) »), comme les sources d'agents.
- `/api/etat` : inchangé (les quotas y sont déjà, avec `quota_alert`).

### Configuration (à chaud)

Le seuil « périmé » : `display.StaleAfter` (constante de 20 min) devient la valeur par défaut ; `display.IsStale` prend `q.StaleAfter` quand il est non nul. Le seuil voyage donc avec chaque quota jusqu’à la page, l’alerte (`QuotaAlert`, `quota_alert` de l’icône) et l’instantané du protocole (qui calcule déjà `stale` côté serveur : aucun changement de firmware ni d’exemple, sauf si un exemple doit montrer le champ). Les quotas de test de `-demo` gardent 20 min.

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `quotas.claude.enabled` | `true` | — | faux : planificateur arrêté, aucune lecture d'identifiants, aucune requête, quota `disabled` |
| `quotas.claude.interval_min` | `10` | 5–15 | intervalle entre deux mesures (au-delà de 15, une mesure saine risquerait de passer pour périmée) |
| `quotas.copilot.enabled` | `true` | — | idem Copilot |
| `quotas.copilot.interval_min` | `2` | 1–15 | idem Copilot |
| `quotas.stale_min` | `20` | 20–120 | âge au-delà duquel une mesure est montrée périmée (grisée, avec son âge) et ne compte plus dans l’alerte de quota ; commun aux deux fournisseurs ; borne basse 20 > 15 × 1,1 : jamais de contradiction avec l’intervalle |

Application à chaud dans `liveConfig` : désactiver arrête la goroutine (contexte annulé, une mesure en cours est abandonnée sans rien changer) et publie `disabled` ; réactiver la relance (état relu, échéance respectée) ; changer `quotas.stale_min` republie les deux quotas avec le nouveau seuil ; changer l’intervalle ramène l'échéance au plus à `maintenant + max(nouvel intervalle, attente après 429 en cours)` — un intervalle raccourci n'écourte jamais une attente après 429 (choix du constructeur, même règle qu'au démarrage). La config du serveur de test e2e désactive les deux fournisseurs : aucune requête réelle en CI. `config.example.json`, `Fields()` (aide, bornes, unité « min ») et `docs/configuration.md` suivent, tests de complétude existants compris.

### Démarrage, `-demo`, `check`

- Ligne de démarrage par fournisseur (`internal/presence` ou équivalent) : identifiants présents ou non **sans lire le secret** (`security find-generic-password` sans `-w` : pas de demande d'autorisation ; entrée `github-copilot` présente dans `auth.json` sans la décoder), ou « désactivé ».
- `-demo` : aucun planificateur lancé ; les quotas de test actuels restent, et un historique de test **en mémoire** (jamais écrit) nourrit les graphes.
- `agent-beacon check` : mêmes lignes de présence, aucune requête.

## Tests (fin de session : « tests repris au vert ; aucune requête quota tant que c'est désactivé »)

- Chaque cas des tests de `v1.4.0` réécrit contre le nouveau code : clients sur `httptest` (en-têtes, 401 + une relecture, 403, 404, 429 avec `Retry-After` en secondes et en date, `X-RateLimit-Reset`, redirection refusée, corps trop gros, erreurs sans jeton ni corps), lectures en tableaux, identifiants (exécutant `security` factice, codes 44 / autre, fichier trop ouvert, JSON cassé sans fuite), planificateur à horloge factice (intervalle ± aléa, doublement et plafond, réessai 1 min, `dial`, arrêt pendant la mesure, état relu, échéance ramenée, mesure de plus de 24 h ignorée), historique (doublons, 10 min, 35 jours, ligne illisible, écriture impossible), graphes (fichiers de référence : trous, seuils, sous-échantillonnage gardant le pic, aucune mesure).
- **Désactivé = zéro requête** : serveurs `httptest` et lecteurs d'identifiants qui comptent leurs appels, testés désactivé dès le départ, désactivé à chaud, et en `-demo`.
- Recherche du jeton factice dans tout ce qui sort (journal, fichiers d'état, historique, page, `/api/etat`) : jamais trouvé.
- Page : onglet Quotas (rendu, SSE, sécurité habituelle), ligne Statut ; config : clés, bornes, à chaud.
- Aucun appel réseau réel dans `./dev.sh test` ni en CI. Vérification manuelle par l'auteur sur son poste (vrais quotas, puis désactivation à chaud).

## Doc (même changement)

`docs/sources.md` (section quotas : points d'accès, ce qui est lu, ce qui ne sort jamais, limites — endpoints non documentés), `docs/serveur.md` (paquet, fichiers du cache), `docs/configuration.md` (5 clés), `docs/interface.md` (onglet Quotas avec capture), `CLAUDE.md`, `README.md` si besoin, `ROADMAP.md` (cases de l'étape 7 cochées pour ce qui est fait).

## Laissé au constructeur

- Noms exacts des types et découpage des fichiers dans `internal/quotas`.
- Place de la fonction des graphes (`internal/charts` ou `internal/display`) et détails du dessin (marges, épaisseurs).
- Forme exacte de l'interface entre la page et le détail des planificateurs.
- Textes français exacts, en suivant ceux de `display.StatusTexts`.

## Ajout : période des graphes au choix

Demandé par l'auteur après la première version de l'onglet : les deux graphes montrent **la même période**, choisie par une rangée de boutons en haut de l'onglet Quotas : **35 j · 7 j · 48 h · 24 h · 3 h · 1 h**, **7 j par défaut** (sélectionné à l'ouverture).

- Chaque bouton est un **lien** `/quotas?periode=<valeur>` (valeurs `35j`, `7j`, `48h`, `24h`, `3h`, `1h`) habillé en bouton ; le bouton de la période affichée est marqué (`aria-current="page"`). Changer de période recharge la page : le serveur ne dessine que la période choisie, l'adresse se garde en favori, aucun JavaScript de plus. Valeur absente ou inconnue : 7 j, sans erreur.
- Le flux SSE de la page porte la période (`/events?periode=24h` sur l'onglet Quotas) pour que le morceau `quotas-detail` reste à la période choisie ; les autres onglets ne changent pas. Le lien « Quotas » de la barre ouvre 7 j.
- Titres : « 35 derniers jours », « 7 derniers jours », « 48 dernières heures », « 24 dernières heures », « 3 dernières heures », « Dernière heure ».
- Graduations adaptées à la période : un pas pris dans une liste fixe (10 min, 15 min, 30 min, 1 h, 3 h, 6 h, 12 h, 1 jour, 2 jours, 7 jours), le plus petit qui laisse au moins 66 px entre deux étiquettes (44 px donnait 15 min sur 3 h et 12 h sur 7 j), aligné sur l'horloge locale ; étiquettes « 14:00 » sous la journée (« mer. 03 » sur un minuit), « mer. 03 » par jour jusqu'à 7 j, « 03/12 » au-delà. Remplace le booléen `Daily`.
- Le reste ne change pas : 600 points au plus, trous au-delà de 45 min, seuils, légende à la dernière mesure. Sur 1 h, Claude n'a qu'environ 6 points (une mesure toutes les 10 min) : c'est attendu.

## Ajout : tous les quotas dans le menu de l'icône

Demandé par l'auteur : le menu de l'icône ne montrait que l'alerte (le quota le plus proche de sa limite, donc parfois Copilot seul). Il montre maintenant **tous les quotas**, chaque fenêtre de chaque fournisseur suivi :

```
Quotas
  Claude · 5 h : 31 %
  Claude · 7 jours : 70 %
  ⚠ Copilot · crédits du mois : 83 % (4 980 / 6 000)
```

- Les textes sont calculés par le serveur (règles `internal/display`, comme la page) et publiés dans `/api/etat` sous `quota_lines` : `[{"provider","text","level"}]`, dans l'ordre Claude, Copilot, puis les autres. L'icône ne recalcule rien.
- Une fenêtre en attention ou critique est précédée de « ⚠ » ; une mesure périmée finit par « (périmé) » ; un fournisseur illisible ou désactivé a une seule ligne avec son message (« Claude : jeton expiré, ouvre Claude Code », « Copilot : désactivé ») ; données de test : « (test) ».
- La ligne d'alerte à part disparaît (elle doublait une des lignes) ; l'alerte garde la couleur de l'icône et la bulle d'aide.
- Le menu a un nombre fixe d'entrées créées au démarrage (systray) : 8 lignes de quota au plus, les autres cachées.
