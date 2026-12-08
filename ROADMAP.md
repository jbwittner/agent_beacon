# Feuille de route — refonte d'Agent Beacon

Suivi de la refonte décrite dans [la conception](docs/superpowers/specs/2026-12-07-refonte-agent-beacon-design.md) : un **serveur** local qui capte Claude Code et opencode (CLI et Desktop) et les quotas, et des **afficheurs** qui s'y branchent (écran rond S3, CrowPanel P4 10.1", interface web htmx). Les repères `F…` renvoient à la liste des fonctionnalités de la conception.

Règles pour toutes les étapes :

- **Fonctionnalité terminée = code + tests + doc à jour** dans le même changement.
- Jamais deux programmes qui mesurent les quotas en même temps : l'ancien beacon-host reste seul à le faire jusqu'à la bascule (étape 7).
- Jamais deux programmes sur le même port série : tant que beacon-host tourne, le nouveau serveur n'ouvre pas le port du rond (ports exclus dans la config, rien écrit avant un `hello` reconnu).
- Validation au simulateur avant la carte ; captures d'écran pour la doc.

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
    E3 --> E7["7 · Quotas et bascule"]
    E5 --> E7
    E6 --> E7
```

## Découpage en sessions

Une session = quelques heures de travail (Claude code, l'auteur relit et teste), qui se termine par quelque chose de **vérifiable** et sa doc, commité. Estimation au jugé : environ **30 sessions**, dont ~21 pour le serveur et l'interface et ~9 pour les firmwares (les firmwares sont les plus incertains). Deux points de recalage : après l'étape 1 (si le socle S5–S8 dépasse 5 sessions, revoir l'ensemble à la hausse) et après les essais S3–S4 (les firmwares : réécriture du rond d'Arduino / LVGL 8 vers ESP-IDF / LVGL 9 et création du CrowPanel tiennent-ils en ~9 sessions ?).

| | Étape | Contenu | Fin de session : on vérifie que… |
| --- | --- | --- | --- |
| S1 | 0 | Essai hooks HTTP Claude Code (CLI et Desktop) | la note `docs/essais/hooks-claude.md` tranche : hooks HTTP ou plan B binaire Go (le plan B prendrait sur la marge S30) |
| S2 | 0 | Essai barre des menus Go depuis un LaunchAgent | une icône tourne en service ; note `docs/essais/barre-menus.md` |
| S3 | 0 | Essai allumage CrowPanel (ESP-IDF 5.4.2, LVGL 9, tactile, USB série : USB natif ou pont, VID/PID relevés) ; choix de l'outil de compilation des firmwares | un écran LVGL réagit au toucher et écrit sur le port série ; note de constats avec le VID/PID et le choix `idf.py` / PlatformIO |
| S4 | 0 | Essai rond en ESP-IDF (ST7701, CST820, TCA9554, buzzer) | même chose sur le rond ; note de constats ; recalage des sessions firmware |
| S5 | 1 | Arborescence, `dev.sh`, squelette du serveur : config, verrou, logs plafonnés, version, vérification des outils ; vérification du poste de dev (`./dev.sh doctor` : tout ce qu'il faut pour builder et flasher les afficheurs, sans rien installer ; `./dev.sh devices` : afficheurs branchés) ; tout sous des noms distincts de beacon-host (service LaunchAgent, verrou, port de l'interface, dossiers de config et de cache) | `./dev.sh install` installe le nouveau serveur à côté de beacon-host sans rien partager avec lui ; `./dev.sh doctor` dit ce qui manque et comment l'installer, `docs/poste-de-dev.md` permet de monter un poste de zéro ; `README.md`, `CLAUDE.md`, début de `docs/serveur.md` et `docs/configuration.md` (clés existantes) à jour |
| S6 | 1 | Cœur : modèle commun, interface de source, source factice, cycle des demandes (routage, première décision gagne, délai, pause) | les tests font vivre sessions et demandes de bout en bout ; aucune autorisation implicite possible |
| S7 | 1 | File de notifications et règles d'affichage (niveaux, textes, durées, compteur d'agents), reprises du `view_model` actuel | tests en tableau sur chaque seuil et chaque règle |
| S8 | 1 | Protocole : `protocol/README.md`, exemples, types Go, construction de l'instantané | les exemples servent de tests ; `docs/architecture.md` écrit |
| S9 | 2 | Claude Code : binaire `beacon-hook` (hook `command`, silencieux sans serveur) et point d'écoute local, `PermissionRequest` bloquant, événements, classement permission / question, filtrage `mcp__ccd_*` ; commande de dev pour décider à la main (`dev.sh`, avec le jeton) | une vraie session Claude (CLI et Desktop) apparaît, une permission est autorisée/refusée par la commande de dev |
| S10 | 2 | Claude Code : demande répondue ailleurs, transcript (dont durée et origine, sessions autonomes `claude -p` sans « terminé »), amorçage `sessions/<pid>.json`, installation des hooks | une demande répondue dans le terminal disparaît ; titre, modèle, branche, contexte, durée corrects ; installer deux fois = aucun doublon ; `rtk` intact |
| S11 | 2 | opencode : découverte du service, flux SSE, reconnexion, état initial | sessions opencode (CLI et Desktop) suivies, y compris après redémarrage du service |
| S12 | 2 | opencode : réponses ; essai de bout en bout sur les quatre outils | autoriser et refuser marchent sur Claude CLI, Claude Desktop, opencode CLI, opencode Desktop ; `docs/sources.md` |
| S13 | 3 | Interface : serveur HTTP, htmx embarqué, mise en page, sessions et demandes en direct (SSE) | la page suit les agents en direct sans rafraîchir |
| S14 | 3 | Interface : actions et sécurité (jeton local, `Host`, `Origin`) | on répond à une permission depuis la page ; tests : un site tiers ne peut rien déclencher |
| S15 | 3 | Interface : santé (sources, afficheur, version), journal | une source arrêtée se voit avec sa raison ; `docs/interface.md` avec captures |
| S16 | 3 | Interface : configuration (formulaires, validation, écriture atomique, à chaud) | changer un réglage depuis la page s'applique sans redémarrer ; `docs/configuration.md` |
| S17 | 3 | Barre des menus : binaire `beacon-menubar` (cgo) lancé et relancé par le serveur, client de l'API locale à jeton (compteur, état, alerte, Ouvrir / Pause / Quitter) ; serveur sans cgo | l'icône suit les demandes en attente ; Pause bloque les décisions |
| S18 | 3 | Marge : finitions de l'interface selon les retours | l'auteur valide l'aspect de la page |
| S19 | 4 | Liaison côté serveur : USB (VID/PID de la config, ports exclus, rien écrit avant un `hello` reconnu), `hello`, instantanés, `decision` / `dismiss`, libérer le port, version de firmware | tests `net.Pipe` / pty : poignée de main, débranchement, carte figée, libération, port exclu jamais ouvert ; le rond tenu par beacon-host n'est pas touché |
| S20 | 4 | `displays/common/` (C++ testé sur Mac) et outils de dev (scénario, simulateur derrière un pty) | le simulateur branché par pty reçoit les instantanés et renvoie décisions et acquittements |
| S21 | 5 | CrowPanel : simulateur 1024×600, cartes de session | captures des cartes validées |
| S22 | 5 | CrowPanel : demandes avec Autoriser / Refuser, quotas (données de test), notifications | captures de chaque état ; décision renvoyée au serveur dans le simulateur |
| S23 | 5 | CrowPanel : sur la carte (pilotes de l'essai S3, tactile, son, démarrage, « Déconnecté ») | sur la carte, on autorise une vraie commande d'agent ; `docs/afficheurs/crowpanel-p4.md` |
| S24 | 6 | Rond : simulateur 480×480, quotas, glissement, points de page, badge | captures comparées aux actuelles |
| S25 | 6 | Rond : notifications en file, appui = suivante, sons, démarrage, message, « Déconnecté » | scénarios rejoués à l'identique de l'ancien rond |
| S26 | 6 | Rond : sur la carte (pilotes de l'essai S4), **juste avant S28** | le rond fait tout ce qu'il fait aujourd'hui ; `docs/afficheurs/round-s3.md` |
| S27 | 7 | Quotas branchés (désactivés par défaut), historique, graphes SVG dans l'interface | tests repris au vert ; aucune requête quota tant que c'est désactivé |
| S28 | 7 | Import depuis beacon-host, bascule, vérification de la parité | premier démarrage après import sans requête en trop ; ancien service désinstallé |
| S29 | 7 | Suppression de `host/` et `firmware/`, doc finale (ancienne doc remplacée, `decisions.md`, `installation.md`) | un seul programme, doc complète, `CLAUDE.md` à jour |
| S30 | — | Marge générale (imprévus des essais, API opencode, firmwares) | — |

S3–S4 peuvent attendre juste avant l'étape 4 si l'on veut d'abord un serveur utilisable avec l'interface seule (S5–S18).

S26 se fait juste avant la bascule (après S27) : une fois flashé avec le nouveau firmware, le rond ne parle plus à beacon-host (pas de compatibilité v5), et le nouveau serveur ne mesure pas les quotas avant S28. Faire S26 plus tôt, c'est un rond sans quotas réels, ou reflasher l'ancien firmware en attendant.

## 0 · Essais : lever les risques

Code jetable ; chaque essai laisse une note de constats dans `docs/essais/`.

- [x] **Hooks HTTP de Claude Code** (→ plan B, [note](docs/essais/hooks-claude.md)) : blocage fiable de `PermissionRequest` (CLI et Desktop), délai maximal, format allow / deny / sans décision, comportement serveur arrêté (erreurs visibles ? latence ?), événements `PermissionDenied` / `PostToolUseFailure` / `StopFailure`, arrivée de `ExitPlanMode` / `AskUserQuestion`, jeton en en-tête. Sinon : plan B binaire Go en hook commande.
- [x] **CrowPanel 10.1"** (→ marche en IDF 6.1.1 + LVGL 9.5 avec `swap_bytes = false`, tactile 5 doigts, pont WCH CH340K `1A86:7522`, [note](docs/essais/crowpanel-p4.md), code dans `essais/crowpanel-p4/`) : allumage ESP-IDF ≥ 5.4.2 + LVGL 9 (écran, tactile, révision de la carte, ordre des lignes de données), USB série vers le Mac (USB natif du P4 ou pont USB-série : relever VID/PID, la détection de l'étape 4 en dépend). Carte V1.3.
- [x] **Écran rond en ESP-IDF** (→ marche en IDF 6.1.1 + LVGL 9.5 ; LVGL sur le cœur qui crée le panneau, sinon l'image saute ; USB natif `303A:1001`, [note](docs/essais/rond-s3.md), code dans `essais/rond-s3/`) : portage des pilotes de l'exemple Arduino Waveshare (ST7701, CST820, extenseur TCA9554, buzzer EXIO8), LVGL 9.
- [x] **Barre des menus en Go** (→ `fyne.io/systray` dans un binaire `beacon-menubar` à part, [note](docs/essais/barre-menus.md)) : icône (cgo) lancée depuis un LaunchAgent, menu, mise à jour du compteur.
- [x] **Outil de compilation des firmwares** (→ `idf.py` direct, ESP-IDF 6.1.1 + LVGL 9.5, [note](docs/essais/crowpanel-p4.md#platformio-contre-idfpy)) : `idf.py` direct ou PlatformIO s'il suit ESP-IDF 5.4.2 sur le P4 ; tranché pendant l'essai CrowPanel, choix enveloppé par `dev.sh`.

## 1 · Socle

- [ ] Nouvelle arborescence `protocol/`, `server/`, `displays/common/`, `displays/round-s3/`, `displays/crowpanel-p4/` ; `dev.sh` réécrit (build, test, sim, captures, flash, install, logs…).
- [ ] **Protocole** v1 spécifié dans `protocol/README.md` : `hello`, instantané, `decision`, `dismiss`, battement, perte de liaison, limites, exemples servant de tests (F45).
- [ ] **Cœur** : modèle commun (session, demande, décision, quota, notification), interface de source avec capacités et santé (F1–F5).
- [ ] **Cycle des demandes** : demandes ouvertes, routage des décisions, première décision gagne, délai → sans décision, jamais d'autorisation implicite, pause (F10–F12).
- [ ] **File de notifications** dans le serveur : priorités, « +N », acquittement (une permission acquittée reste en attente), levée automatique, sortes désactivables, drapeau « nouveau » pour les sons (F15–F20).
- [ ] **Règles d'affichage** (conclusions) : niveaux de quota, textes français formatés, durées relatives, compteur d'agents par fournisseur, libellés d'origine (F22, F23, F29).
- [ ] **Configuration** : fichier, valeurs par défaut, exemple complet testé, validation (F39).
- [ ] **Exploitation** : verrou une instance, logs plafonnés avec rotation, version injectée, vérification des outils au démarrage ; **rien de partagé** avec beacon-host : nom du service LaunchAgent, verrou, port de l'interface, dossiers de config et de cache (F46).
- [ ] **Poste de dev** : `./dev.sh doctor` vérifie sans rien installer tout ce qu'il faut pour builder et flasher (Go, ESP-IDF 6.1.1 et ses outils pour `esp32s3` et `esp32p4`, `cmake` / `ninja`, environnement Python d'IDF chargeable avec ses certificats, SDL2 pour les simulateurs, `npx` pour les polices, pilote WCH du CrowPanel ; aucune carte branchée nécessaire) ; pour chaque manque, la commande à lancer. `./dev.sh devices` (commande à part) liste les afficheurs branchés : port, VID/PID et modèle probable (le VID/PID seul ne prouve pas le modèle, seul le `hello` le fait), sans ouvrir le port (pas de redémarrage de carte, aucun conflit avec beacon-host). `docs/poste-de-dev.md` : installation pas à pas sur un Mac neuf, versions épinglées, pièges relevés aux essais (Python sans certificats en tête du PATH, `install.sh` par cible, bouton BOOT si une carte ne se flashe plus) ; mis à jour à chaque outil ajouté.
- [ ] Doc : `README.md`, `docs/poste-de-dev.md`, `docs/architecture.md`, `protocol/README.md`, `docs/serveur.md`, `docs/configuration.md`, `CLAUDE.md` ; `docs/serveur.md` et `docs/configuration.md` commencés dès S5 et complétés à chaque module ou clé ajoutés.

**Terminé quand** : un serveur vide s'installe à côté de beacon-host, une source factice fait vivre sessions, demandes et notifications de bout en bout dans les tests.

## 2 · Sources agents

- [ ] **Claude Code — réception des hooks** : binaire `beacon-hook` en hook `command` (jeton lu dans un fichier, toute erreur = rien écrit), point d'écoute local à jeton, `PermissionRequest` bloquant, événements d'état (`StopFailure` = échec de session), classement permission d'outil / question (`AskUserQuestion`, `ExitPlanMode`), filtrage `mcp__ccd_*`, demande répondue ailleurs retirée (connexion coupée ; questions et plans à l'activité suivante) ; commande de dev pour décider à la main en attendant l'interface (F1, F3, F5, F7, F10).
- [ ] **Claude Code — enrichissement** : lecture tolérante et incrémentale du transcript (titre, modèle, branche, origine CLI / Desktop / autonome, contexte, durée ; sessions autonomes `claude -p` sans notification « terminé »), amorçage depuis `~/.claude/sessions/<pid>.json` (F1, F4, F6).
- [ ] **Claude Code — installation des hooks** : commande install / retrait / état, sauvegarde, entrées des autres intactes, silencieux serveur arrêté (F8).
- [ ] **opencode — découverte et flux** : `service.json`, SSE `/api/event`, reconnexion, état relu à chaque connexion, sous-agents, fournisseur du modèle (F2–F6).
- [ ] **opencode — réponses** : `once` / `reject` + message, jamais `always` ; vérifier le refus vers opencode Desktop (F10, F12).
- [ ] Doc : `docs/sources.md`.

**Terminé quand** : les sessions Claude Code (CLI, Desktop) et opencode (CLI, Desktop) apparaissent dans les logs du serveur, et une décision envoyée par un outil de test autorise ou refuse réellement une commande des quatre outils.

## 3 · Interface web et barre des menus

- [ ] Serveur HTTP `127.0.0.1`, htmx + `html/template` + extension SSE embarqués (`go:embed`, versions figées, pas de CDN).
- [ ] **Lecture en direct** : sessions, demandes, notifications, santé (sources, afficheur, version), journal (F36, F37, F40).
- [ ] **Actions et sécurité** : autoriser / refuser (+ message), acquitter, pause, hooks, libérer le port ; `Host` / `Origin` vérifiés, jeton local sur chaque action (F38, F41, F8).
- [ ] **Configuration** depuis la page : formulaires validés côté serveur, écriture atomique, application à chaud (F39).
- [ ] **Icône de barre des menus** (binaire `beacon-menubar` enfant du serveur, voir l'[essai](docs/essais/barre-menus.md)) : demandes en attente, état de l'afficheur, alerte quota ; Ouvrir, Pause, Quitter (F42).
- [ ] Doc : `docs/interface.md` avec captures.

**Terminé quand** : on répond à une permission Claude Code ou opencode depuis la page, et un site tiers ouvert dans le navigateur ne peut déclencher aucune action.

## 4 · Liaison afficheurs

- [ ] **Transport USB série** : détection (VID/PID réglables, 303A par défaut, celui du CrowPanel relevé à l'essai), ports exclus dans la config (le rond tant que beacon-host le tient), rien écrit avant un `hello` reconnu, rebranchement, un afficheur à la fois, carte figée, libération du port (F44, F41).
- [ ] **Échange** : `hello` (modèle, firmware, capacités), instantané adapté aux capacités, réception `decision` / `dismiss`, écart de version de firmware signalé (F45, F41).
- [ ] **`displays/common/`** (C++, testé sur Mac) : lecture du protocole, état, comptes à rebours, perte de liaison 30 s.
- [ ] **Outils de dev** : rejouer un scénario vers un afficheur, simulateur derrière un pty (F48).
- [ ] Doc : mise à jour de `protocol/README.md` et `docs/serveur.md`.

**Terminé quand** : le simulateur, branché par pty, reçoit les instantanés du serveur et renvoie décisions et acquittements.

## 5 · CrowPanel 10.1"

- [ ] Simulateur SDL de la mise en page 1024×600 et scénarios de captures.
- [ ] Cartes de session simultanées (projet, titre, origine, état, modèle, contexte) (F32).
- [ ] Demandes en attente avec boutons Autoriser / Refuser bien séparés (F33).
- [ ] Quotas des deux fournisseurs ensemble (données de test en attendant la bascule) (F34).
- [ ] Notifications terminé / échec, son, écran de démarrage, « Déconnecté » (F35).
- [ ] Doc : `docs/afficheurs/crowpanel-p4.md` (matériel, compilation, flashage, chaque état avec captures).

**Terminé quand** : sur la carte, on voit ses sessions en direct et on autorise ou refuse une commande d'un agent.

## 6 · Écran rond

- [ ] Simulateur SDL 480×480 et scénarios de captures.
- [ ] Quotas du fournisseur choisi, glissement, points de page, badge d'agents (F28, F29).
- [ ] Notifications plein écran en file, appui = suivante, retour aux quotas, sons (F30, F19).
- [ ] Écran de démarrage avec version, « Déconnecté », message plein écran du serveur (F31).
- [ ] Doc : `docs/afficheurs/round-s3.md`.

Le passage sur la carte (S26) se fait juste avant la bascule : flashé, le rond ne parle plus à beacon-host.

**Terminé quand** : le rond fait tout ce qu'il fait aujourd'hui, piloté par le nouveau serveur (scénarios), captures comparées aux actuelles.

## 7 · Quotas et bascule

- [ ] **Sources de quotas** reprises de beacon-host (Claude, Copilot, ordonnanceur, 429, état persistant, statuts d'erreur), **désactivées par défaut** jusqu'à la bascule (F21, F24, F25).
- [ ] **Historique** et graphes SVG générés en Go dans l'interface (F26).
- [ ] **Import** depuis beacon-host : état des quotas, 35 jours d'historique, config (F47).
- [ ] **Bascule** : arrêt et désinstallation de beacon-host, activation des quotas dans le nouveau serveur, service sous son nom définitif.
- [ ] Vérification de la **parité** (liste dans la conception), puis suppression de `host/` et `firmware/`.
- [ ] Doc : ancienne doc (`docs/protocole.md`, `hote.md`, `ecran.md`, `architecture.md`) remplacée, décisions encore valables reprises dans le nouveau `docs/decisions.md`, `docs/installation.md` final.

**Terminé quand** : un seul programme tourne, aucune requête de quota en trop au premier démarrage, les deux écrans et l'interface couvrent tout ce que faisait l'ancien système.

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
