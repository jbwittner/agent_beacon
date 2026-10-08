# Décisions et points ouverts

Choix faits pendant l'implémentation de
[#12](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/12),
[#13](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/13) et
[#14](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/14) (lots 1 à 3
de [#4](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/4)), puis de Copilot
([#5](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/5), [#6](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/6)). Les tickets
laissent plusieurs points « à affiner » : le code a dû trancher pour
fonctionner, mais **ce ne sont pas des décisions produit**. Chaque choix est
isolé dans le code pour pouvoir changer sans effet de bord ; la colonne « Où »
indique l'endroit.

## Décisions de JB appliquées

| Sujet | Règle | Où |
|---|---|---|
| Couleur du cercle selon la consommation (#12, décision du ticket) | Par fenêtre, indépendamment : jaune à partir de 80 % utilisés, rouge à partir de 95 % ; gris si la donnée manque. Approuvé pour les premiers essais. | `core/view_model.h` `kWarningPercent`, `kCriticalPercent` ; couleurs dans `ui/theme.h` |
| Délai de perte de liaison (#11) | 30 s sans ligne valide ; l'hôte émet au moins toutes les 10 s. | `core/beacon_state.h` `kLinkTimeoutMs` ; `host/internal/link` `Defaults.Heartbeat` |
| Programme du PC (#13) | En Go, lancé à la main par une commande (`./dev.sh host`). | `host/`, `dev.sh` |
| Installation (approuvé par JB le 2026-10-08) | macOS seulement pour l'instant : LaunchAgent utilisateur (accès au trousseau) par `./dev.sh install`, programme copié hors du dépôt, logs datés dans `~/Library/Logs/agent-beacon/`, relance sur erreur ; les commandes qui ouvrent le port mettent le service en pause. Ailleurs, `install`, `uninstall`, `status` et `logs` s'arrêtent sur une erreur. Linux (systemd utilisateur), Windows et paquet (`.pkg`, Homebrew) : plus tard. | `dev.sh` (`service_*`), `docs/hote.md` |
| Entrée des essais (#13) | Une API de test plutôt qu'un fichier, fermée par défaut, avec une collection Bruno. | `host/internal/api`, `host/bruno/` |
| Source des quotas réels (#14, décision du ticket) | `GET https://api.anthropic.com/api/oauth/usage` (en-tête `anthropic-beta: oauth-2025-04-20`), endpoint non documenté. `utilization` / 100 → `used`, `resets_at` → heure absolue du reset. Cadence : voir « Cadence » ci-dessous. | `host/internal/claude` `usage.go` |
| Jeton OAuth (#14, décision du ticket) | Lu en lecture seule là où Claude Code le range (trousseau macOS par `security`, `~/.claude/.credentials.json` ailleurs), en mémoire seulement ; jamais de refresh token ni d'écriture. Expire dans moins de 60 s → relire ; relu expiré → pas de requête, « En veille / Ouvre Claude Code » ; 401 → relire puis un seul nouvel essai. Redirections refusées. | `host/internal/claude` `credentials.go`, `source.go` `measure` |
| Quotas illisibles à l'écran (#14, proposé à l'implémentation, approuvé par JB le 2026-10-08) | Champ `status` dans `quota` (protocole v3) ; l'état remplace **les quotas seulement** (pas d'alertes à effacer pour l'instant). Écrans distincts : jeton expiré « En veille », 401 persistant ou 403 « Accès Claude refusé », identifiants absents ou illisibles « Claude Code introuvable ». | `host/internal/feed`, `core/protocol.cpp` `parse_status`, `core/view_model.cpp` `unavailable_texts` |
| Erreurs passagères et péremption (#14, #7, approuvé par JB le 2026-10-08, revu le même jour) | Réseau, délai, 5xx, 429 : la dernière mesure est gardée, sans être rajeunie, et part avec son âge (`age_s`) ; le Beacon la grise au-delà de 20 min (D28). | `host/internal/claude` `source.go` `Poll`, `host/internal/protocol` |
| Cadence (approuvé par JB le 2026-10-08, après des 429 persistants à une requête par minute, problème connu de l'endpoint) | **10 min** par défaut (`-interval`, 1 min au moins), ±10 % de jitter. Après un 429 : `Retry-After` s'il est non nul (0 est ignoré), sinon 20 puis 30 min (plafond). Jeton expiré ou introuvable : stockage relu chaque minute, sans requête. Échéance, backoff et dernière mesure gardés sur disque : un redémarrage ne fait pas de requête avant l'échéance. Requête bornée à 10 s. Pas de User-Agent `claude-code/…` pour obtenir une limite plus large : ce serait se faire passer pour Claude Code. | `host/internal/claude` `source.go` `Poll`, `state.go` |
| Minuteur à l'écran (proposé par JB le 2026-10-08, libellé raccourci par JB) | En bas de la vue quotas : « Maj : 7 min », « Maj : en cours » ; pour une mesure ancienne « il y a 25 min · Maj : 4 min ». Rien si l'hôte ne donne pas l'information. | `core/view_model.cpp` `build_refresh`, `ui/screen.cpp` |
| Windows (#14, approuvé par JB le 2026-10-08) | Lecture du fichier `%USERPROFILE%\.claude\.credentials.json`, sans recette Windows (le port série et les essais se font sur macOS et Linux). | `host/internal/claude` `DefaultStore` |
| Copilot à l'écran (#5, #6, décision JB du 2026-10-08) | Même affichage que Claude, nommé « Copilot », avec son logo, **un seul anneau** (crédits premium du mois), le pourcentage **utilisé** (mêmes seuils 80 / 95 %) et le **compte des crédits** « 2 371 / 6 000 ». Passage de Claude à Copilot par un **appui sur l'écran** ; le choix reste jusqu'au prochain appui. | `core/view_model.cpp` `build_view`, `next_provider` ; `ui/screen.cpp`, `ui/copilot_logo.*` ; `app/app.cpp` `on_touch` |
| Nommage des logos (demandé par JB le 2026-10-08) | `ui/claude_logo.*` (`ClaudeLogo`, ex-`Mascot`) et `ui/copilot_logo.*` (`CopilotLogo`) ; couleurs `theme::kClaudeLogo`, `kCopilotHead`/`kCopilotGoggles`/`kCopilotEyes` ; `ScreenView::logoActive`. | `ui/` |

## Choix à valider par le PO

| # | Sujet (ticket) | Choix retenu | Pourquoi | Où |
|---|---|---|---|---|
| D1 | Granularité du gris (#12, #4) | **Par fenêtre** : chaque fenêtre est grisée indépendamment ; l'autre reste affichée. | Le plus d'information utile sans jamais montrer une valeur absente. | `core/view_model.cpp` `build_window` |
| D2 | Disparition d'un indicateur dans une mise à jour partielle (#4) | **Instantané complet** : un message `quota` remplace tout ; une fenêtre absente devient grisée. | Garder l'ancienne valeur la ferait passer pour actuelle. | `core/beacon_state.cpp` `on_message` |
| D3 | Unité de la valeur (#12) | **Part utilisée**, 0 à 1, affichée en pour-cent avec « utilisé ». Pas de plafond (108 % possible). | Sens explicite à l'écran ; l'unité réelle reste à confirmer au lot 3 (#14). | `docs/protocole.md`, `core/view_model.cpp` |
| D4 | Décompte du reset (#12) | L'hôte envoie `reset_in_s` (relatif) ; le Beacon décompte à la minute. | Pas besoin de synchroniser l'horloge du Beacon (sa RTC n'est pas réglée). | `core/beacon_state.cpp` `WindowState` |
| D5 | Reset passé sans nouveau message | Fenêtre grisée, « reset atteint ». | La valeur décrit une période terminée. | `core/view_model.cpp` `build_window` |
| D6 | Identification des fixtures (#12) | Champ `test` ; un `test` mal formé compte comme vrai ; bandeau « données de test ». | Une fixture ne doit jamais passer pour du réel. | `core/protocol.cpp` `parse_quota` |
| D7 | Délai de détection de perte de liaison (#11) | **30 s** sans ligne valide ; l'hôte émet au moins toutes les 10 s. | Décision JB : 60 s était trop long à constater. | `core/beacon_state.h` `kLinkTimeoutMs` |
| D8 | Premier démarrage (#11) | Même écran que la perte de liaison : « Déconnecté — Aucune information reçue ». | Pas de différence utile pour l'utilisateur. | `core/view_model.cpp` `build_view` |
| D9 | Ancien format `q5h`/`qweek`/`reset` | Ignoré et signalé dans les logs ; pas de compatibilité. | Le lot 2 (#13) émettra le nouveau format ; deux formats doubleraient le code et les tests. | `core/protocol.cpp` `parse_message` |
| D10 | Couleur normale sous 80 % (#12 : « à définir ») | Couleur de la fenêtre : vert pour 5 h, bleu pour 7 jours. | Couleurs déjà en place ; elles distinguent les deux anneaux. | `ui/theme.h` `kFiveHour`, `kSevenDay` |
| D11 | Valeur comparée aux seuils | Le pourcentage **affiché**, arrondi (0,795 → « 80 % » → jaune). | Le chiffre lu et la couleur ne se contredisent jamais. | `core/view_model.cpp` `build_window` |
| D12 | Ce qui change de couleur | **L'anneau seulement** ; la légende garde la couleur de sa fenêtre. | La décision parle du cercle ; la légende sert à relier texte et anneau. | `ui/screen.cpp` `arc_color` |
| D13 | Couleur du bandeau « données de test » | Gris clair (il était orange). | Ne pas ressembler au jaune du seuil 80 %. | `ui/theme.h` `kTestBadge` |
| D14 | Entrée PC du lot 2 (#13 : « entrée PC » à affiner) | Pas de source réelle avant #14. Des quotas **d'essai** s'injectent par une **API de test** HTTP locale (`PUT /v1/quota`), **fermée par défaut** (`-test-api`), avec une collection Bruno. | Choix JB : une API plutôt qu'un fichier. Fermée par défaut pour que rien ne s'expose sans le vouloir. | `host/internal/api`, `host/bruno/` ; `docs/hote.md` |
| D15 | Datation des mesures (#13 : retransmission ≠ fraîcheur) | Heures **absolues** dans l'instantané (`acquired_at`, `resets_at`) ; sans `acquired_at`, mesure datée de la réception ; `reset_in_s` recalculé à chaque émission. | Sans date de mesure, impossible de savoir si une valeur est ancienne. | `host/internal/quota/parse.go`, `host/internal/protocol` |
| D16 | Mesure trop ancienne côté hôte (#13, #7 ; revu pour le protocole v4) | Au-delà de **24 h** (`-max-age`), message `quota` avec les deux fenêtres à `null`. En deçà, la mesure part avec son âge. | Avant v4, l'âge n'était pas transmis et la limite était de 5 min ; avec des requêtes espacées de 10 à 30 min, elle vidait l'écran à chaque ralentissement. 24 h évite seulement d'afficher une valeur de plusieurs jours. | `host/cmd/beacon-host` `DefaultMaxAge`, `host/internal/protocol` `Message` |
| D17 | Cadence d'émission (#13) | Le message complet (`quota`, ou `{}` sans donnée) **toutes les 10 s**, plus un envoi immédiat (dans la seconde) sur nouvel instantané, passage à périmé ou `# pret` de la carte. | Chaque émission recalcule le reset et rattrape une ligne perdue ; `# pret` évite d'attendre 10 s après un redémarrage de la carte. | `host/internal/link` |
| D18 | Essais distingués du réel (#13) | Tout ce qui passe par l'API de test part avec `test: true`, quoi que dise la requête. | Un essai ne doit jamais passer pour le parcours réel. | `host/internal/quota/parse.go` `ParseTest` |
| D19 | Qui va chercher la donnée | Le **PC pousse** par USB ; la carte ne va rien chercher (ni par Wi-Fi, ni en interrogeant le PC). | Pas de secret Claude sur la carte (#14), liaison USB actée (#3), les alertes (#8, #9) viennent du PC ; le `# pret` de la carte suffit à demander un renvoi. | `docs/protocole.md` |
| D20 | Exposition de l'API de test | Boucle locale uniquement (adresse refusée sinon), en-tête `Host` vérifié, `PUT` seul pour déposer, corps ≤ 4 Ko. | Aucun autre ordinateur ni page web ne doit pouvoir changer ce qu'affiche le Beacon. | `host/internal/api` `localOnly`, `host/cmd/beacon-host` `serve` |
| D21 | Une source à la fois (#14) | `-test-api` **remplace** la source réelle au lieu de s'y ajouter. | Un essai et une mesure réelle ne se mélangent jamais à l'écran ; aucune requête chez Anthropic pendant les essais. | `host/cmd/beacon-host` `run` |
| D22 | Mesure identique (#14) | Une mesure réelle aux mêmes valeurs que la précédente n'est pas envoyée tout de suite : elle rajeunit l'instantané et part au battement suivant (≤ 10 s). | Évite une émission par mesure sans changement visible. Elle est tout de même journalisée (« mesure inchangée », demandé par JB le 2026-10-08) : sans cela, le log semblait bloqué. | `host/internal/poll` `sameValues`, `host/internal/feed` `Refresh` |
| D23 | Version du protocole (#14) | `status` fait passer le protocole en **v3**. Un firmware v2 l'ignore et grise les deux fenêtres ; `beacon-host` signale une carte qui n'annonce pas `protocole 3`. | Ajout compatible, mais le contrat a changé : la version le dit. | `docs/protocole.md`, `host/internal/link` |
| D24 | `status` inconnu du firmware | Écran générique « Quotas indisponibles — Voir beacon-host sur le PC ». | Un hôte plus récent peut ajouter un motif : mieux vaut un état explicite que deux fenêtres vides. | `core/protocol.cpp` `parse_status` |
| D25 | Unité de `expiresAt` (#14 : schéma à vérifier) | Millisecondes (format observé de Claude Code) ; une valeur sous 10^12 est lue en secondes. Absente ou illisible : expiration inconnue, le jeton est essayé et un 401 déclenche la relecture. | Le schéma n'est pas documenté : ne pas bloquer sur une unité inattendue. | `host/internal/claude` `parseCredentials` |
| D26 | Veille de l'ordinateur | Âge d'une mesure compté en **heure murale** ; échéance de la mesure suivante en heure murale aussi, vérifiée toutes les 5 s : après une veille, une mesure due part dans les 5 s du réveil, et jamais avant son échéance. | Les minuteurs et l'horloge monotone de Go s'arrêtent pendant la veille : une mesure d'avant la veille passait pour récente, et la suivante attendait la fin de l'intervalle en temps éveillé. | `host/internal/quota` `Age`, `host/internal/claude` `Run` |
| D27 | Une seule instance | Verrou `flock` par utilisateur (dans le dossier de cache) pris au démarrage, après `-check` ; une seconde instance s'arrête en erreur. `./dev.sh install` refuse si un `beacon-host` lancé à la main tourne ; `./dev.sh host` met le service en pause. Pas de verrou sous Windows. | Deux instances se disputeraient le port série et doubleraient les requêtes chez Anthropic. | `host/internal/single`, `dev.sh` `manual_instances` |
| D28 | Mesure ancienne à l'écran | Au-delà de **20 min** (deux mesures prévues manquées), valeurs gardées mais grisées, arc compris, sans couleur de seuil ; âge affiché en bas. Jusqu'au reset de chaque fenêtre (« reset atteint » ensuite). | Une valeur de 20 min reste utile (ces pourcentages bougent lentement) ; la couleur de seuil d'une valeur ancienne pourrait alarmer à tort. | `core/view_model.h` `kStaleAfterS`, `Tone::Stale` |
| D29 | Version du protocole v4 | `age_s` et `next_in_s` font passer le protocole en **v4**. Un firmware v3 les ignore et affiche la valeur comme actuelle : reflasher la carte. | Le sens de l'affichage change : la version le dit. | `docs/protocole.md`, `host/internal/link` |
| D30 | Rebranchement sans mesure | Le host repousse sa dernière mesure dès le `# pret` (déjà le cas) ; quand il n'en a aucune, son battement porte `next_in_s` à la racine et la carte affiche « En attente de données — Mesure dans 14 min ». La carte ne garde rien en flash. Protocole **inchangé (v4)** : un firmware plus ancien ignore la clé. | Rebrancher pendant un backoff (429) laissait « En attente de données » sans explication pendant jusqu'à 30 min. La carte ne connaît pas l'heure : seul le host sait dater une mesure. | `host/internal/protocol` `Message`, `core/beacon_state.h` `PendingMeasure` |
| D31 | Source des crédits Copilot (#5) | `GET https://api.github.com/copilot_internal/user` (endpoint non documenté des extensions Copilot), jeton `github-copilot.refresh` lu en lecture seule dans `~/.local/share/opencode/auth.json` (le seul chemin fourni par JB). User-Agent propre à `beacon-host` (accepté par GitHub, vérifié le 2026-10-08) : pas d'imitation de l'extension. Une mesure toutes les **2 min** (`-copilot-interval`, décision JB du 2026-10-08 ; ±10 %, backoff comme Claude) et état sur disque (`copilot-state.json`). | Mêmes règles de sécurité que le jeton de Claude Code. VS Code et `gh` rangent leurs jetons ailleurs : non pris en charge. | `host/internal/copilot`, `host/internal/poll` |
| D32 | Valeur Copilot retenue | `quota_snapshots.premium_interactions` seul (complétions et chat illimités en Business). Crédits consommés = `entitlement − quota_remaining + overage_count` (décimales gardées ; `remaining` à défaut), arrondis vers le bas à l'affichage comme `credits_used`, part = consommés / `entitlement` ; reset `quota_reset_date_utc`, sinon `quota_reset_date` à minuit UTC. Illimité ou absent : fenêtre absente. | `credits_used` vaut la même chose sur le compte de JB, mais le calcul tient aussi en dépassement. | `host/internal/copilot` `ParseUser` |
| D33 | Protocole v5 | Fournisseur `copilot`, fenêtre `month`, `count`/`limit`, `provider` à la racine d'un battement (absent : Claude) ; durées jusqu'à **32 jours** (30 avant : un mois en compte 31). Une ligne par fournisseur à chaque émission. | Un firmware v4 ignore Copilot mais appliquerait à Claude l'échéance d'un battement Copilot : la version le dit. | `docs/protocole.md`, `core/protocol.cpp`, `host/internal/protocol` |
| D34 | Écran d'un fournisseur sans données | « En attente de données » et les états `status` portent le **logo et le nom** du fournisseur affiché, avec ses textes (OpenCode pour Copilot) ; « Déconnecté » montre le logo du choix courant, gris, sans nom. Les quotas d'un fournisseur ne sont jamais montrés sur l'écran de l'autre. | Avec deux fournisseurs, un état sans nom serait ambigu. | `core/view_model.cpp` `build_view` |
| D35 | Couleurs et logo Copilot | Anneau et légende violets (`kMonth` `#A371F7`). Logo : la mascotte de Copilot CLI redessinée pixel pour pixel (22 × 18, pixels de 3 px), dans ses couleurs (tête `#C875D1`, lunettes `#5AB6D7`, yeux `#63CF91`), modèle choisi par JB le 2026-10-08 ; animation plus vive que celle de Claude (images de 100 ms, coup d'œil toutes les 4 s, clignement toutes les 2,5 s), à la demande de JB. | Distincts du vert/bleu de Claude et du jaune/rouge des seuils. | `ui/theme.h` |

## Retiré pour l'instant

- **Alertes de session** (`alert`, `clear`, `{"t":"ack"}`) : hors du périmètre
  actuel. Le firmware ignore ces clés. Elles reviendront avec les US d'alertes
  (#8, #9, #10).
- **Autres outils et fournisseurs** : Claude et Copilot seulement. Ajouter un
  fournisseur : voir [architecture.md](architecture.md#ajouter-un-fournisseur).

## Pas encore traité

- **Quota temporairement indisponible (#7)** : le protocole ne dit pas encore
  « la récupération a échoué, voici l'âge de la dernière valeur ». En
  attendant, une mesure trop ancienne part avec ses fenêtres absentes (D16) ;
  seuls les blocages qui demandent une action (jeton expiré…) ont un état
  dédié (`status`). Le Beacon garde la date de réception
  de chaque instantané (`WindowState::receivedAtMs`), ce qui permettra
  d'afficher l'âge de la dernière valeur réussie.
- **Service hors macOS** : service systemd utilisateur (Linux), Windows : non
  faits, `beacon-host` s'y lance à la main.
- **Recette réelle (#14)** : parcours Claude → PC → USB → Beacon à vérifier sur
  la carte, et schéma des identifiants (nom de l'élément du trousseau, unité
  de `expiresAt`) à confirmer sur la machine de JB.
- **`CLAUDE_CONFIG_DIR` sous macOS** : Claude Code range alors son jeton sous un
  autre nom d'élément du trousseau ; non pris en charge.
