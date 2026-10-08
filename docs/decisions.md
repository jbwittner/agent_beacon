# Décisions et points ouverts

Ce fichier garde les choix faits pour Agent Beacon : la règle retenue, la
raison, et l'endroit du code où elle vit (colonne « Où » ; chemins sous
`firmware/src/` pour le firmware, `host/` pour le programme du PC). Chaque
choix y est isolé pour pouvoir changer sans effet de bord. Le premier tableau
donne les règles d'ensemble, le second le détail numéroté D1 à D50 : ces
numéros sont cités ailleurs et ne changent jamais, un choix retiré garde le
sien (D45). Suivent ce qui est retiré pour l'instant et ce qui n'est pas
encore traité.

Les choix numérotés, par domaine :

```mermaid
flowchart LR
  R["Choix D1 à D50"]
  R --> L["Liaison et protocole : D7 D8 D9 D17 D19 D23 D29 D30 D33"]
  R --> Q["Quotas à l'écran : D1 à D6, D10 à D13, D24 D28 D34"]
  R --> H["Hôte et mesures : D14 D15 D16 D18 D20 D21 D22 D25 D26 D27 D37"]
  R --> C["Copilot : D31 D32 D35"]
  R --> A["Agents en cours : D36"]
  R --> N["Notifications d'agents : D38 à D44, D46"]
  R --> M["Démonstration et démarrage : D47 D48 D49"]
  R --> G["Gestes : D50"]
  R -.-> X["Retiré : D45"]
```

Quel écran le Beacon affiche, du plus prioritaire au moins prioritaire
(`core/view_model.cpp` `build_view`, `app/app.cpp` pour le démarrage) :

```mermaid
flowchart TD
  S["Démarrage, 4 s ou jusqu'à un appui (D49)"] --> L{"Ligne valide reçue depuis moins de 30 s"}
  L -->|non| D["Déconnecté (D7, D8)"]
  L -->|oui| M{"Message de l'hôte"}
  M -->|oui| MM["Message plein écran (D48)"]
  M -->|non| N{"Notification dans la file"}
  N -->|oui| NN["La plus urgente, tous fournisseurs (D39, D40)"]
  N -->|non| P{"Quotas reçus pour le fournisseur choisi"}
  P -->|non| W["En attente de données (D30, D34)"]
  P -->|oui| ST{"Champ status présent"}
  ST -->|oui| SS["État du fournisseur, En veille par exemple (D24, D34)"]
  ST -->|non| QQ["Quotas : deux anneaux Claude, un anneau Copilot (D28, D34)"]
```

## Règles d'ensemble

| Sujet | Règle | Où |
|---|---|---|
| Couleur du cercle selon la consommation | Par fenêtre, indépendamment : jaune à partir de 80 % utilisés, rouge à partir de 95 % ; gris si la donnée manque. | `core/view_model.h` `kWarningPercent`, `kCriticalPercent` ; couleurs dans `ui/theme.h` |
| Délai de perte de liaison | 30 s sans ligne valide ; l'hôte émet au moins toutes les 10 s. | `core/beacon_state.h` `kLinkTimeoutMs` ; `host/internal/link` `Defaults.Heartbeat` |
| Programme du PC | En Go (`beacon-host`), lancé à la main (`./dev.sh host`) ou installé en service sous macOS (ligne suivante). | `host/`, `dev.sh` |
| Installation | macOS seulement pour l'instant : LaunchAgent utilisateur (accès au trousseau) par `./dev.sh install`, programme copié hors du dépôt, logs datés dans `~/Library/Logs/agent-beacon/`, relance sur erreur ; les commandes qui ouvrent le port mettent le service en pause. Ailleurs, `install`, `uninstall`, `status` et `logs` s'arrêtent sur une erreur. Linux (systemd utilisateur), Windows et paquet (`.pkg`, Homebrew) : plus tard. | `dev.sh` (`service_*`), `docs/hote.md` |
| Entrée des essais | Une API de test plutôt qu'un fichier, fermée par défaut, avec une collection Bruno. | `host/internal/api`, `host/bruno/` |
| Source des quotas Claude réels | `GET https://api.anthropic.com/api/oauth/usage` (en-tête `anthropic-beta: oauth-2025-04-20`), endpoint non documenté. `utilization` / 100 → `used`, `resets_at` → heure absolue du reset. Cadence : voir « Cadence » ci-dessous. | `host/internal/claude` `usage.go` |
| Jeton OAuth de Claude | Lu en lecture seule là où Claude Code le range (trousseau macOS par `security`, `~/.claude/.credentials.json` ailleurs), en mémoire seulement ; jamais de refresh token ni d'écriture. Expire dans moins de 60 s → relire ; relu expiré → pas de requête, « En veille / Ouvre Claude Code » ; 401 → relire puis un seul nouvel essai. Redirections refusées. | `host/internal/claude` `credentials.go`, `meter.go` `Measure` |
| Quotas illisibles à l'écran | Champ `status` dans `quota` (protocole v3) ; l'état remplace l'écran des quotas du fournisseur (une notification reste devant). Écrans distincts : jeton expiré « En veille », 401 persistant ou 403 « Accès Claude refusé », identifiants absents ou illisibles « Claude Code introuvable » ; textes propres à Copilot (D34). | `host/internal/feed`, `core/protocol.cpp` `parse_status`, `core/view_model.cpp` `unavailable_texts` |
| Erreurs passagères et péremption | Réseau, délai, 5xx, 429 : la dernière mesure est gardée, sans être rajeunie, et part avec son âge (`age_s`) ; le Beacon la grise au-delà de 20 min (D28). | `host/internal/poll` `Poll`, `host/internal/protocol` |
| Cadence | Claude : **10 min** par défaut (`-interval`, 1 min au moins), ±10 % de jitter : une requête par minute recevait des 429 persistants (problème connu de l'endpoint). Après un 429 : `Retry-After` s'il est non nul (0 est ignoré ; jamais moins que l'intervalle), sinon le double de l'attente précédente (20 puis 30 min), plafonné à 30 min. Jeton expiré ou introuvable, ou réseau injoignable (DNS, connexion refusée) : nouvel essai chaque minute, sans requête au fournisseur. Échéance, backoff et dernière mesure gardés sur disque : un redémarrage ne fait pas de requête avant l'échéance. Requête bornée à 10 s. Pas de User-Agent `claude-code/…` pour obtenir une limite plus large : ce serait se faire passer pour Claude Code. Copilot : voir D31. | `host/internal/poll` `Poll`, `state.go` |
| Minuteur à l'écran | En bas de la vue quotas : « Maj : 7 min », « Maj : en cours » ; pour une mesure ancienne « il y a 25 min · Maj : 4 min ». Rien si l'hôte ne donne pas l'information. | `core/view_model.cpp` `build_refresh`, `ui/screen.cpp` |
| Windows | Lecture du fichier `%USERPROFILE%\.claude\.credentials.json`, sans recette Windows (le port série et les essais se font sur macOS et Linux). | `host/internal/claude` `DefaultStore` |
| Copilot à l'écran | Même affichage que Claude, nommé « Copilot », avec son logo, **un seul anneau** (crédits premium du mois), le pourcentage **utilisé** (mêmes seuils 80 / 95 %) et le **compte des crédits** « 2 371 / 6 000 ». Claude au démarrage ; passage à l'autre fournisseur par un **glissement sur l'écran** (D50), le choix reste jusqu'au prochain glissement. | `core/view_model.cpp` `build_view`, `next_provider` ; `ui/screen.cpp`, `ui/copilot_logo.*` ; `app/app.cpp` `on_swipe` |
| Nommage des logos | `ui/claude_logo.*` (`ClaudeLogo`, ex-`Mascot`) et `ui/copilot_logo.*` (`CopilotLogo`) ; couleurs `theme::kClaudeLogo`, `kCopilotHead`/`kCopilotGoggles`/`kCopilotEyes` ; `ScreenView::logoActive`. | `ui/` |
| Agents en cours | Nombre d'agents qui travaillent, par outil : Claude Code (fichiers `~/.claude/sessions/<pid>.json`, `status: busy`) sur l'écran Claude, OpenCode sur l'écran du fournisseur de son modèle (`github-copilot` → Copilot, autres non comptés, sous-agents exclus). OpenCode : **API du service local** (`GET /api/session/active` puis `/api/session/<id>`, mot de passe lu en lecture seule dans `~/.local/state/opencode/service.json`, en mémoire, boucle locale seulement) plutôt qu'un plugin : l'API de plugins d'OpenCode 2.x (bêta) n'expose pas les événements de session. | `host/internal/agents` |
| Notifications d'agents | Écran plein **devant les quotas** quand une session attend l'utilisateur ou vient de finir : autorisation demandée, question posée, terminé, échec. Montre la sorte, le projet, le nom ou titre de la session et le temps écoulé ; pas l'outil ni la commande. Claude Code : fichiers de session seulement, **pas de hook**. Autorisation et question durent tant que l'attente dure ; terminé et échec jusqu'à la reprise ou la fermeture de la session (12 h au plus). Un appui retire la notification affichée, la suivante apparaît (D39). Un bip selon la sorte à l'arrivée (D46). | `host/internal/agents` `notices.go`, `core/view_model.cpp` `build_notification`, `ui/screen.cpp`, `app/app.cpp` `on_touch` |

## Choix détaillés

| # | Sujet | Choix retenu | Pourquoi | Où |
|---|---|---|---|---|
| D1 | Granularité du gris | **Par fenêtre** : chaque fenêtre est grisée indépendamment ; l'autre reste affichée. | Le plus d'information utile sans jamais montrer une valeur absente. | `core/view_model.cpp` `build_window` |
| D2 | Disparition d'un indicateur dans une mise à jour partielle | **Instantané complet** : un message `quota` remplace tout ; une fenêtre absente devient grisée. | Garder l'ancienne valeur la ferait passer pour actuelle. | `core/beacon_state.cpp` `on_message` |
| D3 | Unité de la valeur | **Part utilisée**, 0 à 1, affichée en pour-cent avec « utilisé ». Pas de plafond (108 % possible). | Sens explicite à l'écran. L'endpoint de Claude donne `utilization` en pour-cent, divisé par 100 par l'hôte. | `docs/protocole.md`, `core/view_model.cpp` |
| D4 | Décompte du reset | L'hôte envoie `reset_in_s` (relatif) ; le Beacon décompte à la minute. | Pas besoin de synchroniser l'horloge du Beacon (sa RTC n'est pas réglée). | `core/beacon_state.cpp` `WindowState` |
| D5 | Reset passé sans nouveau message | Fenêtre grisée, « reset atteint ». | La valeur décrit une période terminée. | `core/view_model.cpp` `build_window` |
| D6 | Identification des fixtures | Champ `test` ; un `test` mal formé compte comme vrai ; bandeau « données de test ». | Une fixture ne doit jamais passer pour du réel. | `core/protocol.cpp` `parse_quota` |
| D7 | Délai de détection de perte de liaison | **30 s** sans ligne valide ; l'hôte émet au moins toutes les 10 s. | 60 s était trop long à constater. | `core/beacon_state.h` `kLinkTimeoutMs` |
| D8 | Premier démarrage | Même écran que la perte de liaison : « Déconnecté — Aucune information reçue ». | Pas de différence utile pour l'utilisateur. | `core/view_model.cpp` `build_view` |
| D9 | Ancien format `q5h`/`qweek`/`reset` | Ignoré et signalé dans les logs ; pas de compatibilité. | `beacon-host` émet le nouveau format ; deux formats doubleraient le code et les tests. | `core/protocol.cpp` `parse_message` |
| D10 | Couleur normale sous 80 % | Couleur de la fenêtre : vert pour 5 h, bleu pour 7 jours (violet pour le mois de Copilot, D35). | Couleurs déjà en place ; elles distinguent les deux anneaux. | `ui/theme.h` `kFiveHour`, `kSevenDay` |
| D11 | Valeur comparée aux seuils | Le pourcentage **affiché**, arrondi (0,795 → « 80 % » → jaune). | Le chiffre lu et la couleur ne se contredisent jamais. | `core/view_model.cpp` `build_window` |
| D12 | Ce qui change de couleur | **L'anneau seulement** ; la légende garde la couleur de sa fenêtre. | La règle parle du cercle ; la légende sert à relier texte et anneau. | `ui/screen.cpp` `arc_color` |
| D13 | Couleur du bandeau « données de test » | Gris clair (il était orange). | Ne pas ressembler au jaune du seuil 80 %. | `ui/theme.h` `kTestBadge` |
| D14 | Entrée des essais | Des quotas **d'essai** s'injectent par une **API de test** HTTP locale (`PUT /v1/quota`), **fermée par défaut** (`-test-api`), avec une collection Bruno ; ouverte, elle remplace la source réelle (D21). | Une API plutôt qu'un fichier : rejouable, scriptable (Bruno). Fermée par défaut pour que rien ne s'expose sans le vouloir. | `host/internal/api`, `host/bruno/` ; `docs/hote.md` |
| D15 | Datation des mesures (retransmission ≠ fraîcheur) | Heures **absolues** dans l'instantané (`acquired_at`, `resets_at`) ; sans `acquired_at`, mesure datée de la réception ; `reset_in_s` recalculé à chaque émission. | Sans date de mesure, impossible de savoir si une valeur est ancienne. | `host/internal/quota/parse.go`, `host/internal/protocol` |
| D16 | Mesure trop ancienne côté hôte (revu pour le protocole v4) | Au-delà de **24 h** (`-max-age`), message `quota` avec les fenêtres à `null`. En deçà, la mesure part avec son âge. | Avant v4, l'âge n'était pas transmis et la limite était de 5 min ; avec des requêtes espacées de 10 à 30 min, elle vidait l'écran à chaque ralentissement. 24 h évite seulement d'afficher une valeur de plusieurs jours. | `host/cmd/beacon-host` `DefaultMaxAge`, `host/internal/protocol` `Message` |
| D17 | Cadence d'émission | Une ligne complète par fournisseur (`quota`, ou battement `{"provider":…}` sans donnée) **toutes les 10 s**, plus un envoi immédiat (dans la seconde) sur nouvel instantané, passage à périmé ou `# pret` de la carte. | Chaque émission recalcule le reset et rattrape une ligne perdue ; `# pret` évite d'attendre 10 s après un redémarrage de la carte. | `host/internal/link`, `host/internal/feed` `Group` |
| D18 | Essais distingués du réel | Tout ce qui passe par l'API de test part avec `test: true`, quoi que dise la requête. | Un essai ne doit jamais passer pour le parcours réel. | `host/internal/quota/parse.go` `ParseTest` |
| D19 | Qui va chercher la donnée | Le **PC pousse** par USB ; la carte ne va rien chercher (ni par Wi-Fi, ni en interrogeant le PC). | Pas de jeton Claude ou GitHub sur la carte ; liaison USB retenue ; les agents et leurs notifications ne se voient que sur le PC ; le `# pret` de la carte suffit à demander un renvoi. | `docs/protocole.md` |
| D20 | Exposition de l'API de test | Boucle locale uniquement (adresse refusée sinon), en-tête `Host` vérifié, `PUT` seul pour déposer, corps ≤ 4 Ko. | Aucun autre ordinateur ni page web ne doit pouvoir changer ce qu'affiche le Beacon. | `host/internal/api` `LocalOnly`, `host/cmd/beacon-host` `checkLoopback` |
| D21 | Une source à la fois | `-test-api` **remplace** les sources réelles au lieu de s'y ajouter. | Un essai et une mesure réelle ne se mélangent jamais à l'écran ; aucune requête chez Anthropic ni GitHub pendant les essais. | `host/cmd/beacon-host` `run` |
| D22 | Mesure identique | Une mesure réelle aux mêmes valeurs que la précédente n'est pas envoyée tout de suite : elle rajeunit l'instantané et part au battement suivant (≤ 10 s). | Évite une émission par mesure sans changement visible. Elle est tout de même journalisée (« mesure inchangée ») : sans cela, le log semblait bloqué. | `host/internal/poll` `sameValues`, `host/internal/feed` `Refresh` |
| D23 | Version du protocole v3 | `status` a fait passer le protocole en **v3**. Un firmware v2 l'ignore et grise les deux fenêtres ; `beacon-host` signale une carte qui n'annonce pas sa version (aujourd'hui `protocole 5`). | Ajout compatible, mais le contrat a changé : la version le dit. | `docs/protocole.md`, `host/internal/link` |
| D24 | `status` inconnu du firmware | Écran générique « Quotas indisponibles — Voir beacon-host sur le PC ». | Un hôte plus récent peut ajouter un motif : mieux vaut un état explicite que deux fenêtres vides. | `core/protocol.cpp` `parse_status` |
| D25 | Unité de `expiresAt` | Millisecondes (format observé de Claude Code) ; une valeur sous 10^12 est lue en secondes. Absente ou illisible : expiration inconnue, le jeton est essayé et un 401 déclenche la relecture. | Le schéma n'est pas documenté : ne pas bloquer sur une unité inattendue. | `host/internal/claude` `parseCredentials` |
| D26 | Veille de l'ordinateur | Âge d'une mesure compté en **heure murale** ; échéance de la mesure suivante en heure murale aussi, vérifiée toutes les 5 s : après une veille, une mesure due part dans les 5 s du réveil, et jamais avant son échéance. | Les minuteurs et l'horloge monotone de Go s'arrêtent pendant la veille : une mesure d'avant la veille passait pour récente, et la suivante attendait la fin de l'intervalle en temps éveillé. | `host/internal/quota` `Age`, `host/internal/poll` `Run` |
| D27 | Une seule instance | Verrou `flock` par utilisateur (dans le dossier de cache) pris au démarrage, après `-check` ; une seconde instance s'arrête en erreur. `./dev.sh install` refuse si un `beacon-host` lancé à la main tourne ; `./dev.sh host` met le service en pause. Pas de verrou sous Windows. | Deux instances se disputeraient le port série et doubleraient les requêtes aux fournisseurs. | `host/internal/single`, `dev.sh` `manual_instances` |
| D28 | Mesure ancienne à l'écran | Au-delà de **20 min** (deux mesures prévues manquées), valeurs gardées mais grisées, arc compris, sans couleur de seuil ; âge affiché en bas. Jusqu'au reset de chaque fenêtre (« reset atteint » ensuite). | Une valeur de 20 min reste utile (ces pourcentages bougent lentement) ; la couleur de seuil d'une valeur ancienne pourrait alarmer à tort. | `core/view_model.h` `kStaleAfterS`, `Tone::Stale` |
| D29 | Version du protocole v4 | `age_s` et `next_in_s` ont fait passer le protocole en **v4**. Un firmware v3 les ignore et affiche la valeur comme actuelle : reflasher la carte. | Le sens de l'affichage change : la version le dit. | `docs/protocole.md`, `host/internal/link` |
| D30 | Rebranchement sans mesure | Le host repousse sa dernière mesure dès le `# pret` ; quand il n'en a aucune, son battement porte `next_in_s` à la racine et la carte affiche « En attente de données — Mesure dans 14 min ». La carte ne garde rien en flash. Protocole **inchangé (v4)** : un firmware plus ancien ignore la clé. | Rebrancher pendant un backoff (429) laissait « En attente de données » sans explication pendant jusqu'à 30 min. La carte ne connaît pas l'heure : seul le host sait dater une mesure. | `host/internal/protocol` `Message`, `core/beacon_state.h` `PendingMeasure` |
| D31 | Source des crédits Copilot | `GET https://api.github.com/copilot_internal/user` (endpoint non documenté des extensions Copilot), jeton `github-copilot.refresh` lu en lecture seule dans `~/.local/share/opencode/auth.json`. User-Agent propre à `beacon-host` (accepté par GitHub, vérifié) : pas d'imitation de l'extension. Une mesure toutes les **2 min** (`-copilot-interval` ; ±10 %, backoff comme Claude) et état sur disque (`copilot-state.json`). | Mêmes règles de sécurité que le jeton de Claude Code. VS Code et `gh` rangent leurs jetons ailleurs : non pris en charge, OpenCode est le seul emplacement lu. | `host/internal/copilot`, `host/internal/poll` |
| D32 | Valeur Copilot retenue | `quota_snapshots.premium_interactions` seul (complétions et chat illimités en Business). Crédits consommés = `entitlement − quota_remaining + overage_count` (décimales gardées ; `remaining` à défaut), arrondis vers le bas à l'affichage comme `credits_used`, part = consommés / `entitlement` ; reset `quota_reset_date_utc`, sinon `quota_reset_date` à minuit UTC. Illimité ou absent : fenêtre absente. | `credits_used` vaut la même chose sur le compte vérifié, mais le calcul tient aussi en dépassement. | `host/internal/copilot` `ParseUser` |
| D33 | Protocole v5 | Fournisseur `copilot`, fenêtre `month`, `count`/`limit`, `provider` à la racine d'un battement (absent : Claude) ; durées jusqu'à **32 jours** (30 avant : un mois en compte 31). Une ligne par fournisseur à chaque émission. | Un firmware v4 ignore Copilot mais appliquerait à Claude l'échéance d'un battement Copilot : la version le dit. | `docs/protocole.md`, `core/protocol.cpp`, `host/internal/protocol` |
| D34 | Écran d'un fournisseur sans données | « En attente de données » et les états `status` portent le **logo et le nom** du fournisseur affiché, avec ses textes (OpenCode pour Copilot) ; « Déconnecté » montre le logo du choix courant, gris, sans nom. Les quotas d'un fournisseur ne sont jamais montrés sur l'écran de l'autre. | Avec deux fournisseurs, un état sans nom serait ambigu. | `core/view_model.cpp` `build_view` |
| D35 | Couleurs et logo Copilot | Anneau et légende violets (`kMonth` `#A371F7`). Logo : la mascotte de Copilot CLI redessinée pixel pour pixel (22 × 18, pixels de 3 px), dans ses couleurs (tête `#C875D1`, lunettes `#5AB6D7`, yeux `#63CF91`) ; animation plus vive que celle de Claude (images de 100 ms, coup d'œil toutes les 4 s, clignement toutes les 2,5 s). | Distincts du vert/bleu de Claude et du jaune/rouge des seuils. | `ui/theme.h`, `ui/copilot_logo.cpp` |
| D36 | Agents à l'écran | Pastille ronde à droite du nom, **nombre seul** (« 2 », « 99+ »), fond clair neutre comme le bandeau de test ; cachée à 0. Clé `agents` à la racine de chaque ligne, `0` compris ; absente : inconnu. Protocole **inchangé (v5)**. Comptés aussi avec `-test-api`. Relevé toutes les 2 s. | Un mot (« 2 actifs ») ferait sortir l'en-tête de Claude du disque libre (rayon 190 px). Une pastille à zéro encombrerait l'écran au repos. Un firmware v5 ignore la clé sans changer de sens : pas de nouvelle version. | `core/view_model.cpp` `build_agents`, `ui/screen.cpp` `kAgentsBadgeSize`, `host/internal/agents` |
| D37 | Suivi sur le PC | Tableau de bord web servi par `beacon-host` sur `127.0.0.1:7342`, **ouvert par défaut**, lecture seule, état actuel seulement (pas d'historique) ; `-ui-addr ""` le ferme. Textes et couleurs calculés côté Go avec les règles de l'écran du Beacon. | Une page plutôt qu'une app de barre des menus : rien à installer, pas de cgo, marche avec le service. Ouvert par défaut : aucune donnée secrète, boucle locale, `Host` vérifié. | `host/internal/dashboard`, `host/internal/feed` `Latest` ; `docs/hote.md` |
| D38 | Notifications en événements | L'hôte **pousse** chaque notification une fois quand elle apparaît (`notif`, 4 au plus par ligne) et une fois quand elle est levée (`notif_clear`, 16 au plus) ; **la carte tient la file**. Aucun renvoi : un événement perdu (ligne ignorée, carte débranchée ou redémarrée) est perdu. Lignes portées à **1 535 octets** (tampon USB de la carte : 8 Ko). Protocole **inchangé (v5)**. | Un événement est poussé une fois, c'est à la carte de l'ajouter à sa liste. La levée garde l'écran juste quand on répond sur le PC. Un firmware v5 plus ancien ignore les clés (mais rejette entière une ligne de plus de 511 octets). | `docs/protocole.md`, `host/internal/agents` `push`/`TakeNotices`, `host/internal/protocol` `notice.go`, `core/protocol.cpp` `parse_notices`/`parse_clears` |
| D39 | File et tap | File de 16 sur la carte, un `seq` en double ignoré, file pleine : la dernière à s'afficher oubliée. Un tap retire **la notification affichée seulement** ; la suivante apparaît aussitôt, les quotas après la dernière (avant, un tap masquait toute la file). File vidée à la perte de liaison. Numéros croissants côté hôte, partis de l'heure Unix (stables après un redémarrage). | Le Beacon ne parle pas à l'hôte (D19) : ce qu'il a retiré ne regarde que lui. | `core/beacon_state.cpp` `add_notice`/`dismiss_notice`, `core/view_model.cpp` `shown_notice`, `host/internal/agents` `nextSeq` |
| D40 | Couleurs et ordre | Autorisation orange `#F2994A`, question bleue `#85B7EB`, échec rouge `#E5484D`, terminé vert `#5DCAA5` : **tout l'écran** dans cette couleur, textes en encre sombre, en-tête (logo, nom, agents) sur une pastille sombre pour garder ses couleurs (l'anneau seul ne se voyait pas assez). Priorité dans cet ordre, puis la plus ancienne, tous fournisseurs confondus ; « +N » compte les autres de la file. | L'urgence se lit de loin ; bleu et vert reprennent les couleurs calmes des fenêtres. | `ui/theme.h`, `core/beacon_state.cpp` `notice_before`, `core/view_model.cpp` `top_notice` |
| D41 | Temps affiché | « depuis 3 min » pour une attente, « il y a 5 min » pour une fin, « à l'instant » sous une minute ; compté localement entre deux lignes. | Une attente dure, une fin date. | `core/view_model.cpp` `build_notification` |
| D42 | Notifications de Claude Code | Terminé = passage de `busy` à `idle` **vu par l'hôte** (rien au démarrage pour une session déjà au repos, rien après une attente) ; sessions interactives seulement ; `waitingFor` inconnu = question. Pas d'échec. | Seule la transition dit qu'un tour vient de finir ; `claude -p` n'attend personne ; une raison nouvelle reste une attente. | `host/internal/agents` `claudeCode`, `tracker.update` |
| D43 | Notifications d'OpenCode | Relevé du service toutes les 2 s (`/permission`, `/form`, `outcome` des sessions qui finissent), pas le flux `GET /api/event`. Interrompu : rien. Demande d'un sous-agent montrée sous sa session racine. Fins oubliées après 12 h. | États relus sans risque et sans logique de reconnexion ; une session OpenCode n'est jamais fermée, ses fins s'accumuleraient. | `host/internal/agents` `opencode.go` `scan`, `noticeRetention` |
| D44 | Textes des notifications | Côté hôte : hors ASCII et Latin-1 → `?`, projet ≤ 40 et session ≤ 60 octets, coupés sans couper un caractère ; ligne trop longue : textes des dernières notifications retirés (session puis projet). Côté Beacon : « ... » au-delà de 340 px. | Les polices du Beacon couvrent le Latin-1 ; un emoji dans un titre de session OpenCode est courant. | `host/internal/protocol` `Displayable`, `fit` ; `ui/screen.cpp` `kNoticeTextWidth` |
| D46 | Son des notifications | Bip à l'**arrivée** d'une notification (ajoutée à la file : pas un doublon, pas une écartée par la file pleine), un seul par ligne reçue, celui de la plus urgente : autorisation 2 × 80 ms, question 80 ms, échec 400 ms, terminé 40 ms (90 ms entre deux bips). Rien pour les quotas, une levée ou un appui. Buzzer actif EXIO8 : une seule note, marche/arrêt. | Reconnaître la sorte sans regarder l'écran. | `core/chime.*`, `BeaconState::take_chime`, `app/app.cpp` `handle_line`, `board/main.cpp` `Buzzer_Loop` |
| D47 | Fournisseur imposé par l'hôte | Clé racine `show` (`claude`, `copilot`) : comme un glissement qui choisirait ce fournisseur ; une notification reste devant. Seule sur sa ligne, battement d'aucun fournisseur (agents et mesure prévue de Claude intacts). Protocole v5 inchangé ; `beacon-host` ne l'envoie pas. | Une démonstration sur la carte sans toucher l'écran (`scenarios/demo.txt`). | `core/protocol.cpp` `parse_message`, `app/app.cpp` `handle_line` |
| D48 | Message plein écran de l'hôte | Clé racine `message` (`title` ≤ 40 octets, `text` ≤ 160), `null` pour le retirer. Devant tout le reste, notifications comprises (hors « Déconnecté ») ; les deux logos animés, sans nom ni anneau. Un nouveau remplace l'ancien ; un appui le retire avant toute notification ; oublié à la perte de liaison. Seul sur sa ligne, battement d'aucun fournisseur. Pas de son. `beacon-host` ne l'envoie pas. | Écrans de titre et de fin des démonstrations et des scénarios. | `core/protocol.cpp` `parse_host_message`, `BeaconState` `host_message`, `core/view_model.cpp` (`Screen::Message`), `ui/screen.cpp` `build_message_view` |
| D49 | Écran de démarrage | 4 s au démarrage (`kSplashMs`) : « Agent Beacon » et « Version <tag> », sur l'écran des messages de l'hôte (deux logos). Version = `git describe --tags --always --dirty` au build (`tools/version_flag.sh` → `BEACON_VERSION`). Un appui le passe ; les lignes reçues pendant ce temps s'appliquent dessous. Pas dans le simulateur sans fenêtre : les captures ne changent pas à chaque commit. | Voir quelle version tourne. | `app/app.cpp` (`gSplash`), `core/view_model.cpp` `build_splash_view`, `platformio.ini` |
| D50 | Glissement et points de page | Un **glissement horizontal** (50 px au moins, détecté par LVGL) change de fournisseur : vers la gauche le suivant, vers la droite le précédent. Un **appui** ne fait plus qu'acquitter (démarrage, message de l'hôte, notification) ; sur les quotas il ne fait rien. **Points de page** au-dessus du logo, un par fournisseur, celui affiché en clair, montrés là où le glissement agit : attente de données, quotas, quotas illisibles. Sur une notification, un message ou « Déconnecté » : ni points ni effet ; sur l'écran de démarrage, il le passe. L'appui qui glisse n'est jamais un appui bref. | Avant, le même appui acquittait ou changeait de fournisseur selon l'écran : une notification arrivée juste avant le geste était retirée sans être lue. Le glissement laisse l'appui long libre pour un écran de détail. | `core/view_model.cpp` `build_view` (`pages`, `page`), `previous_provider` ; `ui/screen.cpp` `on_gesture`, `render_page_dots` ; `app/app.cpp` `on_swipe` ; `sim/main_sim.cpp` `@swipe` |

## Retiré pour l'instant

- **Session au premier plan** (ancien D45) : ne rien pousser pour une session
  dont le terminal est au premier plan. Retiré : l'app au premier plan ne dit
  pas quel onglet ou quel panneau est regardé (VS Code, IntelliJ,
  Terminal.app) ; les notifications s'acquittent à la main sur le Beacon.
- **Anciennes alertes de session** (`alert`, `clear`, `{"t":"ack"}`) :
  remplacées par les notifications d'agents (`notif`, D38) ; le firmware
  ignore ces clés. Pas d'acquittement vers l'hôte : le masquage reste sur la
  carte (D39).
- **Autres outils et fournisseurs** : Claude et Copilot seulement. Ajouter un
  fournisseur : voir [architecture.md](architecture.md#ajouter-un-fournisseur).

## Pas encore traité

- **Cause d'une valeur ancienne sur le Beacon** : une mesure qui n'a pas pu
  être rafraîchie (réseau, 5xx, 429) part avec son âge ; le Beacon la grise
  au-delà de 20 min et affiche « il y a 25 min » (D26, D28), mais ne dit pas
  pourquoi. La cause n'apparaît que dans les logs de `beacon-host` et sur le
  tableau de bord (D37). Seuls les blocages qui demandent une action (jeton
  expiré…) ont un état dédié (`status`).
- **Service hors macOS** : service systemd utilisateur (Linux), Windows : non
  faits, `beacon-host` s'y lance à la main.
- **`CLAUDE_CONFIG_DIR` sous macOS** : Claude Code range alors son jeton sous un
  autre nom d'élément du trousseau ; non pris en charge (le chemin du fichier,
  hors macOS, le suit).
