# Feuille de route — refonte d'Agent Beacon

Suivi de la refonte décrite dans [la conception](docs/superpowers/specs/2026-12-07-refonte-agent-beacon-design.md) : un **serveur** local qui capte Claude Code et opencode (CLI et Desktop) et les quotas, et des **afficheurs** qui s'y branchent (écran rond S3, CrowPanel P4 10.1", interface web htmx). Les repères `F…` renvoient à la liste des fonctionnalités de la conception.

Règles pour toutes les étapes :

- **Fonctionnalité terminée = code + tests + doc à jour** dans le même changement.
- Jamais deux programmes qui mesurent les quotas en même temps : l'ancien beacon-host reste seul à le faire jusqu'à la bascule (étape 7).
- Validation au simulateur avant la carte ; captures d'écran pour la doc.

Légende : `[ ]` à faire · `[~]` en cours · `[x]` fait.

```mermaid
flowchart LR
    E0["0 · Essais"] --> E1["1 · Socle"]
    E1 --> E2["2 · Sources agents"]
    E1 --> E4["4 · Liaison afficheurs"]
    E2 --> E3["3 · Interface web"]
    E4 --> E5["5 · CrowPanel 10.1"]
    E4 --> E6["6 · Écran rond"]
    E3 --> E7["7 · Quotas et bascule"]
    E5 --> E7
    E6 --> E7
```

## 0 · Essais : lever les risques

Code jetable ; chaque essai laisse une note de constats dans `docs/essais/`.

- [ ] **Hooks HTTP de Claude Code** : blocage fiable de `PermissionRequest` (CLI et Desktop), délai maximal, format allow / deny / sans décision, comportement serveur arrêté (erreurs visibles ? latence ?), événements `PermissionDenied` / `PostToolUseFailure` / `StopFailure`, arrivée de `ExitPlanMode` / `AskUserQuestion`, jeton en en-tête. Sinon : plan B binaire Go en hook commande.
- [ ] **CrowPanel 10.1"** : allumage ESP-IDF ≥ 5.4.2 + LVGL 9 (écran, tactile, révision de la carte, ordre des lignes de données), USB série vers le Mac.
- [ ] **Écran rond en ESP-IDF** : portage des pilotes de l'exemple Arduino Waveshare (ST7701, CST820, extenseur TCA9554, buzzer EXIO8), LVGL 9.
- [ ] **Barre des menus en Go** : icône (cgo) lancée depuis un LaunchAgent, menu, mise à jour du compteur.
- [ ] **Outil de compilation des firmwares** : `idf.py` direct ou PlatformIO s'il suit ESP-IDF 5.4.2 sur le P4 ; choix enveloppé par `dev.sh`.

## 1 · Socle

- [ ] Nouvelle arborescence `protocol/`, `server/`, `displays/common/`, `displays/round-s3/`, `displays/crowpanel-p4/` ; `dev.sh` réécrit (build, test, sim, captures, flash, install, logs…).
- [ ] **Protocole** v1 spécifié dans `protocol/README.md` : `hello`, instantané, `decision`, `dismiss`, battement, perte de liaison, limites, exemples servant de tests (F45).
- [ ] **Cœur** : modèle commun (session, demande, décision, quota, notification), interface de source avec capacités et santé (F1–F5).
- [ ] **Cycle des demandes** : demandes ouvertes, routage des décisions, première décision gagne, délai → sans décision, jamais d'autorisation implicite, pause (F10–F12).
- [ ] **File de notifications** dans le serveur : priorités, « +N », acquittement (une permission acquittée reste en attente), levée automatique, sortes désactivables, drapeau « nouveau » pour les sons (F15–F20).
- [ ] **Règles d'affichage** (conclusions) : niveaux de quota, textes français formatés, durées relatives, compteur d'agents par fournisseur, libellés d'origine (F22, F23, F29).
- [ ] **Configuration** : fichier, valeurs par défaut, exemple complet testé, validation (F39).
- [ ] **Exploitation** : verrou une instance, logs plafonnés avec rotation, version injectée, service LaunchAgent sous un **nom distinct** de beacon-host, vérification des outils au démarrage (F46).
- [ ] Doc : `README.md`, `docs/architecture.md`, `protocol/README.md`, `docs/serveur.md`, `docs/configuration.md`, `CLAUDE.md`.

**Terminé quand** : un serveur vide s'installe à côté de beacon-host, une source factice fait vivre sessions, demandes et notifications de bout en bout dans les tests.

## 2 · Sources agents

- [ ] **Claude Code — réception des hooks** : point d'écoute local à jeton, `PermissionRequest` bloquant, événements d'état, classement permission d'outil / question, filtrage `mcp__ccd_*`, demande répondue ailleurs retirée (F1, F3, F5, F7, F10).
- [ ] **Claude Code — enrichissement** : lecture tolérante et incrémentale du transcript (titre, modèle, branche, origine, contexte), amorçage depuis `~/.claude/sessions/<pid>.json` (F4, F6).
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
- [ ] **Icône de barre des menus** : demandes en attente, état de l'afficheur, alerte quota ; Ouvrir, Pause, Quitter (F42).
- [ ] Doc : `docs/interface.md` avec captures.

**Terminé quand** : on répond à une permission Claude Code ou opencode depuis la page, et un site tiers ouvert dans le navigateur ne peut déclencher aucune action.

## 4 · Liaison afficheurs

- [ ] **Transport USB série** : détection (VID 303A), rebranchement, un afficheur à la fois, carte figée, libération du port (F44, F41).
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
