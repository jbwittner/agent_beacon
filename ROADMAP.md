# Feuille de route — refonte d'Agent Beacon

Suivi de la refonte décrite dans [la conception](docs/superpowers/specs/2026-12-07-refonte-agent-beacon-design.md) : un **serveur** local qui capte Claude Code et opencode (CLI et Desktop) et les quotas, et des **afficheurs** qui s'y branchent (écran rond S3, CrowPanel P4 10.1", interface web htmx). Les repères `F…` renvoient à la liste des fonctionnalités de la conception.

Règles pour toutes les étapes :

- **Fonctionnalité terminée = code + tests + doc à jour** dans le même changement.
- L'ancien système (beacon-host, firmware Arduino du rond) est **supprimé du dépôt au début du socle** : son dernier état est le tag `v1.4.0`, référence pour la parité et pour reprendre le code éprouvé (`git show v1.4.0:host/…`). Plus aucune cohabitation à gérer : depuis S27 le serveur mesure les quotas (et S28 a repris l'état et l'historique de beacon-host), et le rond, resté sur l'ancien firmware, affiche « Déconnecté » jusqu'à son nouveau firmware (S26).
- Rien n'est écrit sur un port série avant un `hello` reconnu, et les ports exclus dans la config ne sont jamais ouverts (d'autres cartes ESP32 peuvent être branchées).
- Validation au simulateur avant la carte ; captures d'écran pour la doc.
- **La page de suivi grandit avec le serveur** : dès S7, chaque session qui ajoute une information (source, notification, quota, afficheur, instantané) la montre aussi sur la page, pour voir l'avancée sur le PC avant les écrans.

Légende : `[ ]` à faire · `[~]` en cours · `[x]` fait. L'avancement se coche dans les listes des étapes ; le tableau des sessions sert au découpage et ne se coche pas.

```mermaid
flowchart LR
    E0["0 · Essais"] --> E1["1 · Socle"]
    E1 --> E2["2 · Sources agents"]
    E1 --> E4["4 · Liaison afficheurs"]
    E2 --> E3["3 · Interface web"]
    E2 --> E5
    E4 --> E5["5 · CrowPanel 10.1"]
    E4 --> E6["6 · Écran rond"]
    E3 --> E7["7 · Quotas et parité"]
    E5 --> E7
    E6 --> E7
```

## Découpage en sessions

Une session = quelques heures de travail (Claude code, l'auteur relit et teste), qui se termine par quelque chose de **vérifiable** et sa doc, commité. Estimation au jugé : environ **30 sessions**, dont ~21 pour le serveur et l'interface et ~9 pour les firmwares (les firmwares sont les plus incertains). Deux points de recalage : après l'étape 1 (si le socle (S5, S6, S10, S11) dépasse 5 sessions, revoir l'ensemble à la hausse) et après les essais S3–S4 (les firmwares : réécriture du rond d'Arduino / LVGL 8 vers ESP-IDF / LVGL 9 et création du CrowPanel tiennent-ils en ~9 sessions ?).

| | Étape | Contenu | Fin de session : on vérifie que… |
| --- | --- | --- | --- |
| S1 | 0 | Essai hooks HTTP Claude Code (CLI et Desktop) | la note `docs/essais/hooks-claude.md` tranche : hooks HTTP ou plan B binaire Go (le plan B prendrait sur la marge S30) |
| S2 | 0 | Essai barre des menus Go depuis un LaunchAgent | une icône tourne en service ; note `docs/essais/barre-menus.md` |
| S3 | 0 | Essai allumage CrowPanel (ESP-IDF 5.4.2, LVGL 9, tactile, USB série : USB natif ou pont, VID/PID relevés) ; choix de l'outil de compilation des firmwares | un écran LVGL réagit au toucher et écrit sur le port série ; note de constats avec le VID/PID et le choix `idf.py` / PlatformIO |
| S4 | 0 | Essai rond en ESP-IDF (ST7701, CST820, TCA9554, buzzer) | même chose sur le rond ; note de constats ; recalage des sessions firmware |
| S5 | 1 | Suppression de l'ancien système (tag `v1.4.0`), `server/`, `dev.sh` réécrit de zéro, squelette du serveur : config, verrou, logs plafonnés, version, vérification des outils ; vérification du poste de dev (`./dev.sh doctor` : tout ce qu'il faut pour builder et flasher les afficheurs, sans rien installer ; `./dev.sh devices` : afficheurs branchés) ; noms définitifs `agent-beacon` (service, dossiers de config, de cache et de logs) | `./dev.sh install` installe le serveur en service et retire l'ancien beacon-host (plist et binaire ; son cache reste pour l'import de S28) ; `./dev.sh doctor` dit ce qui manque et comment l'installer, `docs/poste-de-dev.md` permet de monter un poste de zéro ; `README.md`, `CLAUDE.md`, début de `docs/serveur.md` et `docs/configuration.md` (clés existantes) à jour |
| S6 | 1 | Cœur : modèle commun, interface de source, source factice, cycle des demandes (routage, première décision gagne, délai, pause) | les tests font vivre sessions et demandes de bout en bout ; aucune autorisation implicite possible |
| S7 | 3 | **Page de suivi** en lecture seule, avancée avant les sources : serveur HTTP `127.0.0.1:7342` (`Host` vérifié, rien vers un CDN), état du cœur en direct par SSE (santé des sources, sessions, demandes et leurs délais, pause), version ; source démo (`./dev.sh run -demo`) qui joue un scénario ; **icône de barre des menus** (`beacon-menubar`, cgo, module à part) lancée et relancée par le serveur, qui lit `/api/events` : compteur, sessions, sources, Ouvrir la page, Quitter | avec la démo, la page et l'icône bougent sans rafraîchir ; un `Host` étranger est refusé ; `docs/interface.md` commencé |
| S8 | 2 | Claude Code : binaire `beacon-hook` (hook `command`, silencieux sans serveur) et point d'écoute local, `PermissionRequest` bloquant, événements, classement permission / question, filtrage `mcp__ccd_*` ; commande de dev pour décider à la main (`dev.sh`, avec le jeton) | une vraie session Claude (CLI et Desktop) apparaît sur la page, une permission est autorisée/refusée par la commande de dev |
| S9 | 2 | Claude Code : demande répondue ailleurs, transcript (dont durée et origine, sessions autonomes `claude -p` sans « terminé »), amorçage `sessions/<pid>.json`, installation des hooks | une demande répondue dans le terminal disparaît de la page ; titre, modèle, branche, contexte, durée corrects ; installer deux fois = aucun doublon ; `rtk` intact |
| S10 | 1 | File de notifications et règles d'affichage (niveaux, textes, durées, compteur d'agents), reprises du `view_model` actuel ; la page montre la file et les textes calculés au lieu de l'état brut | tests en tableau sur chaque seuil et chaque règle |
| S11 | 1 | Protocole : `protocol/README.md`, exemples, types Go, construction de l'instantané ; la page montre l'instantané qu'un afficheur recevrait | les exemples servent de tests ; `docs/architecture.md` écrit |
| S12 | 2 | opencode : découverte du service, flux SSE, reconnexion, état initial | sessions opencode (CLI et Desktop) suivies sur la page, y compris après redémarrage du service |
| S13 | 2 | opencode : réponses ; essai de bout en bout sur les quatre outils | autoriser et refuser marchent sur Claude CLI, Claude Desktop, opencode CLI, opencode Desktop ; `docs/sources.md` |
| S14 | 3 | Interface : actions (`hx-post`) et sécurité (jeton local, `Origin`) | on répond à une permission depuis la page ; tests : un site tiers ne peut rien déclencher |
| S15 | 3 | Interface : afficheur branché et sa version, journal, mise en page soignée | une source arrêtée et un afficheur absent se voient avec leur raison ; `docs/interface.md` avec captures |
| S16 | 3 | Interface : configuration (formulaires, validation, écriture atomique, à chaud) | changer un réglage depuis la page s'applique sans redémarrer ; `docs/configuration.md` |
| S17 | 3 | Barre des menus, suite : Pause (action à jeton), alerte de quota (icône colorée) ; l'icône de base est arrivée en S7 | Pause depuis l'icône bloque les décisions ; l'alerte suit le niveau des quotas (données de test) |
| S18 | 3 | Marge : finitions de l'interface selon les retours | l'auteur valide l'aspect de la page |
| S19 | 4 | Liaison côté serveur : USB (VID/PID de la config, ports exclus, rien écrit avant un `hello` reconnu), `hello`, instantanés, `decision` / `dismiss`, libérer le port, version de firmware | tests `net.Pipe` / pty : poignée de main, débranchement, carte figée, libération, port exclu jamais ouvert |
| S20 | 4 | `displays/common/` (C++ testé sur Mac) et outils de dev (scénario, simulateur derrière un pty) | le simulateur branché par pty reçoit les instantanés et renvoie décisions et acquittements |
| S21 | 5 | CrowPanel : simulateur 1024×600 ; onglets Tout / un par outil, page Tout, pages d'outil avec cartes, mascottes animées ; rubrique `tools` et activité des agents côté serveur | captures des cartes validées |
| S22 | 5 | CrowPanel : détail d'une carte avec Autoriser / Refuser, compte à rebours, alerte pulsée, bandeau de pause, notifications et Acquitter, réactions des mascottes, économiseur ; contexte en % et historique 24 h côté serveur | captures de chaque état ; décision renvoyée au serveur dans le simulateur |
| S23 | 5 | CrowPanel : sur la carte (pilotes de l'essai S3, tactile, son, démarrage, « Déconnecté ») | sur la carte, on autorise une vraie commande d'agent ; `docs/afficheurs/crowpanel-p4.md` |
| S24 | 6 | Rond refondu ([conception](docs/superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md#et-lécran-rond)) : simulateur 480×480, anneaux colorés par niveau, glissement, points de page, page Agents, mascottes | captures comparées aux actuelles |
| S25 | 6 | Rond : notifications en file, appui = suivante, sons, démarrage, message, « Déconnecté » | scénarios rejoués à l'identique de l'ancien rond |
| S26 | 6 | Rond : sur la carte (pilotes de l'essai S4) | le rond fait tout ce que faisait `v1.4.0` (quotas en données de test jusqu'à S27) ; `docs/afficheurs/round-s3.md` |
| S27 | 7 | Quotas branchés (repris de `v1.4.0`), historique, graphes SVG dans l'interface | tests repris au vert ; aucune requête quota tant que c'est désactivé |
| S28 | 7 | Import de l'état et de l'historique laissés par beacon-host dans le cache, vérification de la parité avec `v1.4.0` | premier démarrage après import sans requête en trop ; la liste de parité est cochée |
| S29 | 7 | Doc finale (`decisions-v1.md` repris dans `decisions.md` puis supprimé, `installation.md`) | doc complète, `CLAUDE.md` à jour |
| S30 | — | Marge générale (imprévus des essais, API opencode, firmwares) | — |

S3–S4 peuvent attendre juste avant l'étape 4 si l'on veut d'abord un serveur utilisable avec l'interface seule (S5–S18).

Depuis la suppression de l'ancien système (S5), le rond n'a plus d'hôte : flasher son nouveau firmware (S26) ne fait rien perdre, il montre des quotas de test jusqu'à S27. Pour retrouver l'ancien comportement en attendant : `git worktree add ../beacon-v1 v1.4.0`, puis son `dev.sh upload` et `dev.sh install`, sans jamais faire tourner les deux serveurs ensemble (ils partagent les dossiers `agent-beacon`).

## 0 · Essais : lever les risques

Code jetable ; chaque essai laisse une note de constats dans `docs/essais/`.

- [x] **Hooks HTTP de Claude Code** (→ plan B, [note](docs/essais/hooks-claude.md)) : blocage fiable de `PermissionRequest` (CLI et Desktop), délai maximal, format allow / deny / sans décision, comportement serveur arrêté (erreurs visibles ? latence ?), événements `PermissionDenied` / `PostToolUseFailure` / `StopFailure`, arrivée de `ExitPlanMode` / `AskUserQuestion`, jeton en en-tête. Sinon : plan B binaire Go en hook commande.
- [x] **CrowPanel 10.1"** (→ marche en IDF 6.1.1 + LVGL 9.5 avec `swap_bytes = false`, tactile 5 doigts, pont WCH CH340K `1A86:7522`, [note](docs/essais/crowpanel-p4.md), code dans `essais/crowpanel-p4/`) : allumage ESP-IDF ≥ 5.4.2 + LVGL 9 (écran, tactile, révision de la carte, ordre des lignes de données), USB série vers le Mac (USB natif du P4 ou pont USB-série : relever VID/PID, la détection de l'étape 4 en dépend). Carte V1.3.
- [x] **Écran rond en ESP-IDF** (→ marche en IDF 6.1.1 + LVGL 9.5 ; LVGL sur le cœur qui crée le panneau, sinon l'image saute ; USB natif `303A:1001`, [note](docs/essais/rond-s3.md), code dans `essais/rond-s3/`) : portage des pilotes de l'exemple Arduino Waveshare (ST7701, CST820, extenseur TCA9554, buzzer EXIO8), LVGL 9.
- [x] **Barre des menus en Go** (→ `fyne.io/systray` dans un binaire `beacon-menubar` à part, [note](docs/essais/barre-menus.md)) : icône (cgo) lancée depuis un LaunchAgent, menu, mise à jour du compteur.
- [x] **Outil de compilation des firmwares** (→ `idf.py` direct, ESP-IDF 6.1.1 + LVGL 9.5, [note](docs/essais/crowpanel-p4.md#platformio-contre-idfpy)) : `idf.py` direct ou PlatformIO s'il suit ESP-IDF 5.4.2 sur le P4 ; tranché pendant l'essai CrowPanel, choix enveloppé par `dev.sh`.

## 1 · Socle

- [x] Ancien système supprimé du dépôt (tag `v1.4.0`) ; `server/` ; `dev.sh` réécrit de zéro (une commande par geste : build, test, install, logs… ; sim, captures et flash s'y ajoutent avec les afficheurs). `protocol/` et `displays/…` naissent quand ils servent (S8, S20).
- [x] **Protocole** v1 spécifié dans `protocol/README.md` : `hello`, instantané, `decision`, `dismiss`, battement, perte de liaison, limites, exemples servant de tests (F45). Fait en S11 : paquet `internal/protocol` (messages, lecture tolérante, instantané coupé aux capacités, Latin-1 pour le rond, 16 Kio au plus, sorte à faire sonner une fois, rien à la connexion) ; 12 exemples dans `protocol/examples/` vérifiés par les tests, ceux des instantanés construits par le serveur lui-même ; onglet Afficheurs de la page et `/api/instantane` ; `docs/architecture.md`.
- [x] **Cœur** : modèle commun (session, demande, décision, quota, notification), interface de source avec capacités et santé (F1–F5). Fait en S6 : session, demande, décision, interface de source (capacités, santé, relance), source factice ; notification et quota (modèle) en S10.
- [x] **Cycle des demandes** : demandes ouvertes, routage des décisions, première décision gagne, délai → sans décision, jamais d'autorisation implicite, pause (F10–F12).
- [x] **File de notifications** dans le serveur : priorités, « +N », acquittement (une permission acquittée reste en attente), levée automatique, sortes désactivables, drapeau « nouveau » pour les sons (F15–F20). Fait en S10, dans le cœur : une notification par demande ouverte (même identifiant), une fin par session (tour qui travaillait, pas de « terminé » pour une session autonome), levée à la reprise, à la fermeture, à l'acquittement ou à 12 h, `notifications.*` dans la config, numéro croissant pour les sons ; `./dev.sh dismiss` en attendant les boutons. Le son lui-même vient avec le protocole (S11) et les écrans.
- [x] **Règles d'affichage** (conclusions) : niveaux de quota, textes français formatés, durées relatives, compteur d'agents par fournisseur, libellés d'origine (F22, F23, F29). Fait en S10 : paquet `internal/display`, testé en tableaux, repris du `view_model` de `v1.4.0` ; compteur = sessions qui travaillent ou attendent (pas celles au repos) ; la page montre ces textes. Reste le pourcentage de contexte, qui attend une clé de configuration par modèle.
- [x] **Configuration** : fichier, valeurs par défaut, exemple complet testé, validation (F39). Modification depuis la page, à chaud, en S16.
- [x] **Exploitation** : verrou une instance, logs plafonnés avec rotation, version injectée, vérification des outils au démarrage ; noms définitifs `agent-beacon` (service LaunchAgent, dossiers de config, de cache et de logs), `./dev.sh install` retire l'ancien service beacon-host et garde son cache pour l'import (F46).
- [x] **Poste de dev** : `./dev.sh doctor` vérifie sans rien installer tout ce qu'il faut pour builder et flasher (Go, ESP-IDF 6.1.1 et ses outils pour `esp32s3` et `esp32p4`, `cmake` / `ninja`, environnement Python d'IDF chargeable avec ses certificats, SDL2 pour les simulateurs, `npx` pour les polices, pilote WCH du CrowPanel ; aucune carte branchée nécessaire) ; pour chaque manque, la commande à lancer. `./dev.sh devices` (commande à part) liste les afficheurs branchés : port, VID/PID et modèle probable (le VID/PID seul ne prouve pas le modèle, seul le `hello` le fait), sans ouvrir le port (pas de redémarrage de carte, aucun conflit avec un moniteur série ouvert). `docs/poste-de-dev.md` : installation pas à pas sur un Mac neuf, versions épinglées, pièges relevés aux essais (Python sans certificats en tête du PATH, `install.sh` par cible, bouton BOOT si une carte ne se flashe plus) ; mis à jour à chaque outil ajouté.
- [x] **Tests de bout en bout** avec le vrai Claude Code (`./dev.sh e2e claude`, S8 ; `./dev.sh e2e opencode` à part, hors CI) : ils ont révélé que Claude ne coupe pas le hook d'une permission accordée dans son dialogue. En CI (GitHub Actions, un job `ci`) : chaque jour, tests unitaires du serveur puis e2e contre la dernière version de Claude Code (pas encore à chaque push ; l'icône, sous macOS, plus tard).
- [~] Doc : `README.md`, `docs/poste-de-dev.md`, `docs/architecture.md` (S11), `protocol/README.md` (S11), `docs/serveur.md`, `docs/configuration.md`, `CLAUDE.md` ; `docs/serveur.md` et `docs/configuration.md` commencés dès S5 et complétés à chaque module ou clé ajoutés.

**Terminé quand** : l'ancien système est supprimé, un serveur vide s'installe en service, une source factice fait vivre sessions, demandes et notifications de bout en bout dans les tests.

## 2 · Sources agents

- [~] **Claude Code — réception des hooks** : binaire `beacon-hook` en hook `command` (jeton lu dans un fichier, toute erreur = rien écrit), point d'écoute local à jeton, `PermissionRequest` bloquant, événements d'état (`StopFailure` = échec de session), classement permission d'outil / question (`AskUserQuestion`, `ExitPlanMode`), filtrage `mcp__ccd_*`, demande répondue ailleurs retirée (connexion coupée ; questions et plans à l'activité suivante) ; commande de dev pour décider à la main en attendant l'interface (F1, F3, F5, F7, F10). Fait en S8 (`beacon-hook`, `/hook/claude`, `agent-beacon decide`, jeton dans `acces.json`), vérifié par `./dev.sh e2e claude` (vrai Claude Code interactif piloté dans un terminal virtuel : décision du serveur, réponse dans le dialogue, délai, question, serveur arrêté) ; reste Desktop, à essayer à la main.
- [x] **Claude Code — enrichissement** : lecture tolérante et incrémentale du transcript (titre, modèle, branche, origine CLI / Desktop / autonome, contexte, durée ; sessions autonomes `claude -p` sans notification « terminé »), amorçage depuis `~/.claude/sessions/<pid>.json` (F1, F4, F6). Fait en S9 : transcript relu par morceaux après chaque événement et toutes les 5 s, relevé de `sessions/<pid>.json` (amorçage, sessions mortes ou passées à une autre par `/clear` fermées), sessions marquées `autonomous` (la règle « pas de terminé » s'appliquera avec les notifications, S10) ; essayé sur les 15 sessions ouvertes du poste de l'auteur, vérifié par `./dev.sh e2e claude` (cas « transcript lu »).
- [x] **Claude Code — installation des hooks** : commande install / retrait / état, sauvegarde, entrées des autres intactes, silencieux serveur arrêté (F8). Fait en S9 : `./dev.sh hooks install | uninstall | status`, retrait par `./dev.sh uninstall`, état dans l'onglet Statut ; installer deux fois = aucune écriture, `rtk` intact, aller-retour identique à l'octet sur le `settings.json` de l'auteur (sur une copie). Le bouton de l'interface vient avec les actions (S14).
- [x] **opencode — découverte et flux** : `service.json`, SSE `/api/event`, reconnexion, état relu à chaque connexion, sous-agents, fournisseur du modèle (F2–F6). Fait en S12 : source `opencode` (désactivable, `opencode.enabled`) sur le service local commun à la TUI et à Desktop, flux filtré, sessions suivies tant qu'elles travaillent, attendent ou ont bougé depuis moins de 12 h, tour interrompu sans « terminé », demandes retirées à la perte du service, sessions après une minute ; essayé sur le service 2.4.6 d'opencode Desktop du poste de l'auteur (sessions du jour, branches, contexte), demande en attente relue après un redémarrage du serveur.
- [x] **opencode — réponses** : `once` / `reject` + message, jamais `always` ; vérifier le refus vers opencode Desktop (F10, F12). Fait en S13 : refus avec message (recopié par l'agent) et autorisation unique sur le vrai service, aucune règle « toujours » enregistrée ; figé dans `./dev.sh e2e opencode` (exige le service lancé). Reste à l'œil : le dialogue de Desktop et de la TUI qui se ferme quand la réponse vient du serveur.
- [x] Doc : `docs/sources.md` (Claude Code en S8–S9, opencode en S12–S13).

**Terminé quand** : les sessions Claude Code (CLI, Desktop) et opencode (CLI, Desktop) apparaissent dans les logs du serveur, et une décision envoyée par un outil de test autorise ou refuse réellement une commande des quatre outils.

## 3 · Interface web et barre des menus

- [x] **Page de suivi** en lecture seule (S7, avant les sources) : serveur HTTP `127.0.0.1`, `html/template`, direct par SSE, `Host` vérifié, tout embarqué (`go:embed`, pas de CDN) ; source démo.
- [x] htmx embarqué (2.0.11 et htmx-ext-sse 2.2.4, versions figées, empreintes vérifiées), utilisé dès la page de suivi (S7).
- [x] Consommation du serveur et de l'icône (processeur, mémoire, moyenne sur 5 min) dans l'onglet Statut et `/api/etat` (S7).

- [x] **Lecture en direct** : sessions, demandes, notifications, santé (sources, afficheur, version), journal (F36, F37, F40). Fait en S15 : état des sources en clair avec sa raison (une source désactivée reste listée, « arrêtée », raison `désactivée (opencode.enabled = false)`), afficheurs branchés (ports USB relevés toutes les 10 s sans en ouvrir, modèle probable, raison de l'absence ; modèle prouvé et version du firmware au `hello`, étape 4), onglet Journal (300 dernières lignes en mémoire, poussées à chaque ligne), quotas et alerte de quota (S17), mise en page reprise (en-tête et onglets collés en haut, retours d'action toujours visibles, tableaux qui défilent sur écran étroit).
- [x] **Actions et sécurité** : autoriser / refuser (+ message), acquitter, pause, hooks, libérer le port ; `Host` / `Origin` vérifiés, jeton local sur chaque action (F38, F41, F8). Fait en S14 : boutons htmx (`hx-post`) derrière `Origin` exacte, `Sec-Fetch-Site`, jeton de la page (distinct d'`acces.json`, écrit seulement dans la page) et corps de formulaire ; un test par façon de tenter une action depuis un autre site ; morceaux SSE renvoyés seulement s'ils changent et délai décompté dans la page (un bouton remplacé sous le pointeur perdait le clic) ; essayé dans le navigateur sur une vraie permission opencode. « Libérer le port » fait en S19 (onglet Afficheurs, avec Reprendre, Oublier, Ne jamais ouvrir, Autoriser, Essayer ce port, Réessayer).
- [x] **Configuration** depuis la page : formulaires validés côté serveur, écriture atomique, application à chaud (F39). Fait en S16 : onglet Réglages généré depuis la description de chaque clé (aide, bornes, à chaud ou non, testée complète), mêmes vérifications que le fichier, rien écrit si une valeur est refusée ou si le fichier a changé à la main depuis l'ouverture de la page, écriture d'un coup avec les seules clés qui diffèrent du défaut ; tout s'applique à chaud (journal, délai des demandes, notifications, icône, source opencode arrêtée ou relancée) sauf `web.port`.
- [x] **Icône de barre des menus** (binaire `beacon-menubar` enfant du serveur, voir l'[essai](docs/essais/barre-menus.md) ; lecture seule, Ouvrir et Quitter dès S7) : demandes en attente, état de l'afficheur, alerte quota ; Ouvrir, Pause, Quitter (F42). Pause et alerte faites en S17 : Pause / Reprendre par `POST /api/pause` avec le jeton d'`acces.json` (aussi `agent-beacon pause on|off`), gyrophare orange ou rouge selon l'alerte calculée par le serveur (`quota_alert`), ligne du quota dans le menu ; quotas de test publiés par `-demo`. État des afficheurs fait en S19 : ligne « Afficheur : Rond du bureau relié », « Afficheurs : 2 reliés (A, B) » ou « Aucun afficheur relié », lue dans `displays` de `/api/etat`.
- [~] **Finitions selon les retours** (S18) : tableaux triables (clic sur l'en-tête, clé de tri donnée par le serveur, choix gardé pour l'onglet) et filtrables (tous les mots, sans accents), dates avec le jour (« hier 22:31 », « lun. 22:31 », date complète au survol), dernière activité des sessions donnée par l'outil (transcript et hooks de Claude Code, `time.updated` d'opencode, sous-agents compris) au lieu du dernier changement vu par le serveur. À suivre selon les retours.
- [x] Doc : `docs/interface.md` avec captures (commencé en S7 ; En cours avec quotas, Afficheurs, Journal, Réglages en S15–S17 ; Afficheurs refait en S19 avec les fiches des écrans).

**Terminé quand** : on répond à une permission Claude Code ou opencode depuis la page, et un site tiers ouvert dans le navigateur ne peut déclencher aucune action.

## 4 · Liaison afficheurs

- [x] **Transport USB série** : détection (VID/PID réglables, 303A par défaut, celui du CrowPanel relevé à l'essai), ports exclus dans la config, rien écrit avant un `hello` reconnu, rebranchement, un afficheur à la fois, carte figée, libération du port (F44, F41). Fait en S19 : port série brut sans dépendance ni cgo (`internal/serial` : `/dev/cu.*` seulement, DTR et RTS baissés dès l'ouverture, `HUPCL` retiré, écriture et fermeture bornées à 2 s) ; gestionnaire des ports (`internal/link`) : candidats d'un VID:PID connu (`303A:1001`, `1A86:7522`) ou de `usb_en_plus`, `ports_exclus` jamais ouverts, `afficheurs.json` invalide ou `displays.enabled` faux = aucun port ouvert, **plusieurs écrans à la fois** (un par port, identifiant en double refusé), pas de `hello` en 15 s = pas rouvert avant rebranchement ou « Réessayer », carte figée réessayée après 30 s, débranchement, Libérer / Reprendre depuis la page ; testé avec `net.Pipe` et un pty (`pty.Pair`). Reste à vérifier sur les cartes : DTR/RTS du pont CH340 du CrowPanel (S23) et l'USB natif du rond (S26).
- [x] **Échange** : `hello` (identifiant, modèle, firmware, rubriques, taille maximale), instantané limité aux rubriques de la fiche de l'écran et à sa taille maximale (protocole revu en S19), réception `decision` / `dismiss`, écart de version de firmware signalé (F45, F41). Fait en S19 : protocole v1 revu (`hello` avec `id`, `sections`, `max_bytes` ; rubriques cochées ∩ annoncées, réduction par priorité sans jamais dépasser la taille de l'écran) ; **fiche par écran** dans `afficheurs.json` (créée au premier `hello`, nom et rubriques réglés à chaud depuis l'onglet Afficheurs, oubliable, édition à la main adoptée, 409 sur version périmée) ; `decision` acceptée seulement si l'écran l'a reçue dans son dernier instantané avec cette réponse, `dismiss` de même ; firmware annoncé montré sur la carte de l'écran (la comparaison avec une version attendue attend les firmwares). Essai sur carte avec les firmwares (S23, S26).
- [x] **`displays/common/`** (C++, testé sur Mac) : lecture du protocole, état, comptes à rebours, perte de liaison 30 s. Fait en S20 : C++17 sans dépendance (ESP-IDF 6.1 n'embarque plus cJSON : petit lecteur JSON strict), `decode` tolérant et `encode_*`, liaison `Link` sans matériel ni fil (hello toutes les 2 s puis reprise à 12 s, ping 10 s, Déconnecté et tout oublié à 30 s, refus affiché, gestes envoyés seulement pour ce que le dernier instantané propose, son une fois, comptes à rebours) ; 30 tests sur les exemples du protocole et une horloge virtuelle (un champ d'instantané non lu par le C++ les fait échouer), compilés par `c++` sans cmake (`./dev.sh test`, `./dev.sh test-common`, CI sous Linux).
- [x] **Outils de dev** : rejouer un scénario vers un afficheur, simulateur derrière un pty (F48). Fait en S20 : simulateur console (`./dev.sh sim`, `displays/console`) qui tient un pty et le déclare, verrouillé, dans `<cache>/simulateurs/` ; le serveur (service ou `run`) l'ouvre comme une carte (`internal/sims`, `serial.OpenPTY`, onglet Afficheurs, `devices`) ; on y autorise, refuse, acquitte au clavier. Rejoueur `./dev.sh scenario` (`internal/scenario`) qui joue le serveur devant un simulateur ou une carte, scénarios `displays/scenarios/visite.txt` et `refus.txt`. Vérifié de bout en bout par `./dev.sh e2e sim` (démo, décision et acquittement acceptés, ~15 s, aussi en CI).
- [x] Doc : mise à jour de `protocol/README.md` et `docs/serveur.md`. Faite en S19 pour le serveur (protocole réécrit, fiches, liaison, onglet Afficheurs dans `docs/interface.md`) ; en S20, `docs/afficheurs/commun.md` (code commun, simulateur, scénarios), « Côté afficheur » du protocole, simulateurs dans `docs/serveur.md` et `docs/interface.md`.


**Terminé quand** : le simulateur, branché par pty, reçoit les instantanés du serveur et renvoie décisions et acquittements.

## 5 · CrowPanel 10.1"

- [x] Simulateur SDL de la mise en page 1024×600 et scénarios de captures. Fait en S21 : `./dev.sh sim crowpanel-p4` (fenêtre SDL2 reliée au serveur par un pty, comme le simulateur console) et `./dev.sh captures crowpanel-p4` (scénario rejoué sans fenêtre sur une horloge virtuelle, un PNG par `@shot`) ; même mise en page que la carte (`displays/crowpanel-p4/ui/`, LVGL et `displays/common` seulement) ; LVGL 9.5.0 téléchargé une fois et vérifié (sha256) par `dev.sh`, compilé par `make` sans cmake ; polices avec accents générées (`./dev.sh fonts`) ; page provisoire en attendant la mise en page ([doc](docs/afficheurs/crowpanel-p4.md)).
- [x] Cartes de session simultanées (projet, titre, origine, état, modèle, contexte) (F32). Fait en S21 ([conception](docs/superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md)) : onglets Tout / un par outil (rubrique `tools` calculée par le serveur), page Tout (quotas en %, tous les agents, notifications), pages d'outil (quotas en barres, cartes de session, « +N »), retour à Tout après une minute sans toucher, mascottes de Claude et Copilot reprises de v1.4.0 et animées selon l'activité des agents (`agents[].activity`) ; captures `displays/scenarios/crowpanel.txt` dans [la doc](docs/afficheurs/crowpanel-p4.md#mise-en-page).
- [x] Demandes en attente avec boutons Autoriser / Refuser bien séparés (F33). Fait en S22 dans le simulateur (sur la carte en S23) : toucher une ligne, une carte ou une notification ouvre le détail de la session ; permission avec sa commande, un compte à rebours et Autoriser / Refuser à plus de 400 px l'un de l'autre, un seul geste à la fois jusqu'au `result` (`displays/common/detail_state`), grisés mais actifs en pause ; question « réponse dans l'outil » ; comptes à rebours sur les lignes et cartes, bord pulsé à l'arrivée d'une demande, bandeau de pause, message du serveur, heure, courbes des 24 h, économiseur ; côté serveur : table `context.windows` (config) et taille donnée par opencode pour le contexte en %, rubrique `quota_history`, `clock_s`, `notifications[].session_id` ; captures `crowpanel-detail.txt`, `crowpanel-alertes.txt`, `crowpanel-repos.txt` dans [la doc](docs/afficheurs/crowpanel-p4.md#détail-dune-session). Le simulateur fenêtre relié au serveur de test reçoit tout cela ; le clic sur Autoriser dans la fenêtre n'a pas été essayé (le geste est vérifié par les tests de `detail_state` et les captures, son acceptation par le serveur par `./dev.sh e2e sim`).
- [ ] Quotas des deux fournisseurs ensemble (données de test jusqu'à l'étape 7) (F34).
- [ ] Notifications terminé / échec, son, écran de démarrage, « Déconnecté » (F35). En S22 dans le simulateur : fin ouverte depuis sa notification et Acquitter, son demandé à l'arrivée d'une notification ; restent le haut-parleur et l'écran de démarrage sur la carte (S23).
- [ ] Doc : `docs/afficheurs/crowpanel-p4.md` (matériel, compilation, flashage, chaque état avec captures).

**Terminé quand** : sur la carte, on voit ses sessions en direct et on autorise ou refuse une commande d'un agent.

## 6 · Écran rond

- [ ] Simulateur SDL 480×480 et scénarios de captures.
- [ ] Quotas du fournisseur choisi, glissement, points de page, badge d'agents (F28, F29).
- [ ] Notifications plein écran en file, appui = suivante, retour aux quotas, sons (F30, F19).
- [ ] Écran de démarrage avec version, « Déconnecté », message plein écran du serveur (F31).
- [ ] Doc : `docs/afficheurs/round-s3.md`.

Le passage sur la carte (S26) peut se faire dès que le simulateur est validé : le rond n'a plus d'hôte depuis S5.

**Terminé quand** : le rond fait tout ce qu'il fait aujourd'hui, piloté par le nouveau serveur (scénarios), captures comparées aux actuelles.

## 7 · Quotas et parité

- [x] **Sources de quotas** reprises de `v1.4.0` (Claude, Copilot, ordonnanceur, 429, état persistant, statuts d'erreur), réglables par fournisseur dans la config (F21, F24, F25). Fait en S27 : paquet `internal/quotas` (mesureurs, planificateur par fournisseur, état dans `<cache>/quotas/`, gestionnaire réglable à chaud par `quotas.*`).
- [x] **Historique** et graphes SVG générés en Go dans l'interface (F26). Fait en S27 : historique de 35 jours sur disque, `internal/charts`, onglet Quotas (période des graphes au choix, 35 j à 1 h, 7 j par défaut).
- [x] **Import** de ce que beacon-host a laissé dans `~/Library/Caches/agent-beacon` : prochaine mesure, attente après 429, 35 jours d'historique (F47). Fait en S28 : `quotas.ReprendreBeaconHost`, une seule fois au démarrage (témoin `reprise-beacon-host.json`, anciens fichiers jamais touchés), ligne de journal et bloc « Reprise de beacon-host » dans Statut ; aucune config à traduire (beacon-host n'en avait plus à reprendre).
- [ ] Vérification de la **parité** avec `v1.4.0` (liste dans la conception) : attend les afficheurs (après S26).
- [ ] Doc : décisions encore valables de `docs/decisions-v1.md` reprises dans le nouveau `docs/decisions.md` (puis l'archive supprimée), `docs/installation.md` final.

**Terminé quand** : aucune requête de quota en trop au premier démarrage après import, les deux écrans et l'interface couvrent tout ce que faisait `v1.4.0`.

## Plus tard

- [ ] Autre outil d'agent par une nouvelle source (F9)
- [ ] Source **Hermes Agent** (F52), précédée d'un essai : hook shell `pre_tool_call` → binaire Go (le même que le plan B Claude) qui attend la décision du serveur, webhooks pour les états ; vérifier où tourne Hermes (local seulement, sinon liaison réseau sécurisée) et la cohabitation avec sa validation intégrée
- [ ] Approuver un plan, répondre à une question depuis un afficheur (F13)
- [ ] Message libre ou réponse vocale vers une session opencode (F14)
- [ ] Nouvelles sources de quotas, fenêtres du forfait Max (F27)
- [ ] Fenêtre d'application native (F43)
- [ ] Wi-Fi / BLE avec appairage, plusieurs afficheurs simultanés (F49)
- [ ] CI GitHub Actions, firmwares en Release, page de flashage GitHub Pages (F50)
- [ ] Linux (F51)
