# Refonte d'Agent Beacon — conception

7 décembre 2026

## Intention

Agent Beacon devient deux choses séparées :

1. **Un serveur local** qui capte tout ce que font les agents de code (Claude Code et opencode, en CLI comme en Desktop), les quotas des fournisseurs (Claude, Copilot), applique les règles d'affichage et exécute les décisions (autoriser, refuser) qui lui reviennent.
2. **Des afficheurs** qui s'y branchent et ne font que de la mise en page : l'écran rond Waveshare 2.1" (ESP32-S3), l'Elecrow CrowPanel Advanced 10.1" (ESP32-P4, 1024×600 paysage), et l'interface du serveur elle-même.

Pourquoi : le projet actuel est taillé pour un seul écran rond qui porte sa propre logique, n'observe les agents que par polling et ne peut pas répondre. Le second écran (10.1") et la possibilité, prouvée par les essais du 7 décembre (`Écran agents - interfaces Claude Code et opencode.md`), de répondre aux permissions depuis l'extérieur demandent une autre architecture : un cœur qui ne connaît aucun outil, un protocole public, des afficheurs interchangeables.

La v1 sert d'abord à son auteur, sur son Mac, avec ses deux écrans. Elle est construite pour que quelqu'un qui clone le dépôt et possède l'un des écrans puisse s'en servir plus tard, sans refonte.

## Objectifs (v1)

- Voir en temps réel, sur chaque afficheur, les sessions d'agents en cours, les demandes qui attendent l'utilisateur (permission, question), les fins de tour et les échecs, et les quotas Claude et Copilot.
- Répondre aux permissions d'outils depuis le 10.1" ou l'interface : **autoriser une fois** ou **refuser**. Le rond garde son rôle actuel (voir, acquitter), sans répondre.
- Un cœur serveur **agnostique** : aucune règle ni aucun afficheur ne fait de cas particulier selon l'outil ; ajouter un outil = écrire une source.
- Un protocole serveur ↔ afficheurs **documenté**, indépendant de la liaison (USB en v1).
- Une interface de pilotage : page web locale + icône dans la barre des menus.
- Consommation de l'ordre de celle de beacon-host aujourd'hui (0,1 % CPU moyen, ~20 Mo de mémoire ; l'icône de barre des menus ajoute ~17 Mo), logs plafonnés.

## Fonctionnalités

Repères `F…` pour le plan. ✅ = v1, ⏳ = plus tard.

### Détection des agents

| | Fonctionnalité | |
| --- | --- | --- |
| F1 | Sessions Claude Code détectées en CLI, Desktop et autonome (`claude -p`), origine affichée | ✅ |
| F2 | Sessions opencode détectées (CLI et Desktop, même service), sous-agents rattachés à leur session | ✅ |
| F3 | États d'une session : en cours, attend, terminée, échec, fermée | ✅ |
| F4 | Infos d'une session : projet, titre, modèle, branche, contexte utilisé (tokens, %), durée | ✅ |
| F5 | Demandes en attente : permission (commande exacte, description) et question | ✅ |
| F6 | Sessions déjà ouvertes au démarrage du serveur retrouvées | ✅ |
| F7 | Demande répondue ailleurs (dialogue Desktop, terminal) retirée automatiquement | ✅ |
| F8 | Installation et retrait des hooks Claude Code (commande + bouton) | ✅ |
| F9 | Autre outil d'agent ajouté par une nouvelle source | ⏳ |
| F52 | Source Hermes Agent (cliente de l'API du serveur Hermes utilisée par la GUI ; repli : hook shell `pre_tool_call`), après un essai | ⏳ |

### Actions sur les agents

| | Fonctionnalité | |
| --- | --- | --- |
| F10 | Autoriser une fois / refuser une permission d'outil, depuis le 10.1" ou l'interface | ✅ |
| F11 | Délai sans réponse → la main revient au dialogue normal, jamais d'autorisation | ✅ |
| F12 | Message joint à un refus (depuis l'interface) | ✅ |
| F13 | Approuver un plan, répondre à une question depuis un afficheur | ⏳ |
| F14 | Message libre ou réponse vocale vers une session (opencode) | ⏳ |

### Notifications

| | Fonctionnalité | |
| --- | --- | --- |
| F15 | Notifications permission, question, terminé, échec, file tenue par le serveur | ✅ |
| F16 | Priorité permission > question > échec > terminé, puis la plus ancienne ; « +N » | ✅ |
| F17 | Acquitter une notification (appui, bouton) ; une permission acquittée reste en attente | ✅ |
| F18 | Levée automatique : session reprise ou fermée, 12 h | ✅ |
| F19 | Son selon la sorte, une fois à l'arrivée | ✅ |
| F20 | Sortes de notifications désactivables dans la config | ✅ |

### Quotas

| | Fonctionnalité | |
| --- | --- | --- |
| F21 | Quotas Claude (5 h, 7 jours) et crédits Copilot (mois, compteur), mesure reprise de beacon-host | ✅ |
| F22 | Niveaux normal / attention ≥ 80 % / critique ≥ 95 % / périmé / absent / réinitialisation passée | ✅ |
| F23 | Comptes à rebours (réinitialisation, prochaine mesure), âge de la mesure | ✅ |
| F24 | Statuts d'erreur lisibles (jeton expiré, accès refusé, identifiants absents) | ✅ |
| F25 | Fournisseur désactivable | ✅ |
| F26 | Historique et graphes (Claude 7 jours, Copilot 30 jours) | ✅ |
| F27 | Nouvelles sources de quotas (forfait Max…) | ⏳ |

### Écran rond (S3, 480×480)

| | Fonctionnalité | |
| --- | --- | --- |
| F28 | Quotas du fournisseur choisi, glissement pour changer, points de page | ✅ |
| F29 | Badge du nombre d'agents par fournisseur | ✅ |
| F30 | Notifications plein écran, appui = suivante, retour aux quotas à la fin | ✅ |
| F31 | Écran de démarrage avec version, « Déconnecté », message plein écran du serveur | ✅ |

### CrowPanel 10.1" (P4, 1024×600)

| | Fonctionnalité | |
| --- | --- | --- |
| F32 | Cartes de session simultanées (projet, titre, origine, état, modèle, contexte) | ✅ |
| F33 | Demandes en attente avec boutons Autoriser / Refuser | ✅ |
| F34 | Quotas des deux fournisseurs visibles ensemble | ✅ |
| F35 | Notifications terminé / échec, son, démarrage, « Déconnecté » | ✅ |

### Interface web et barre des menus

| | Fonctionnalité | |
| --- | --- | --- |
| F36 | Tableau de bord en direct : sessions, demandes, quotas, historique | ✅ |
| F37 | Santé : sources branchées ou en erreur, afficheur connecté (modèle, firmware), version du serveur | ✅ |
| F38 | Actions : autoriser / refuser, acquitter | ✅ |
| F39 | Configuration complète, validée, appliquée sans redémarrage si possible | ✅ |
| F40 | Journal récent | ✅ |
| F41 | « Libérer le port » pour flasher, écart de version de firmware signalé | ✅ |
| F42 | Icône barre des menus : demandes en attente, état de l'afficheur, alerte quota ; Ouvrir, Pause, Quitter | ✅ |
| F43 | Fenêtre d'application native | ⏳ |

### Liaison, installation, distribution

| | Fonctionnalité | |
| --- | --- | --- |
| F44 | Liaison USB série, détection et rebranchement automatiques, un afficheur à la fois | ✅ |
| F45 | Protocole documenté avec exemples, indépendant de la liaison | ✅ |
| F46 | Installation macOS en service (LaunchAgent), une instance, vérification des outils, logs plafonnés | ✅ |
| F47 | Reprise de l'état et de l'historique laissés par beacon-host | ✅ |
| F48 | Simulateurs des deux écrans, scénarios et captures pour la doc | ✅ |
| F49 | Wi-Fi / BLE avec appairage, plusieurs afficheurs simultanés | ⏳ |
| F50 | CI, firmwares en Release, page de flashage GitHub Pages | ⏳ |
| F51 | Linux | ⏳ |

## Hors périmètre v1 (prévu plus tard)

- Liaison sans fil (Wi-Fi pour le grand écran de préférence, BLE si un petit écran l'exige), avec appairage sécurisé.
- CI GitHub Actions, firmwares publiés en Release, page de flashage GitHub Pages (ESP Web Tools).
- Linux. Windows n'est pas envisagé.
- Message libre ou réponse vocale vers une session (possible seulement côté opencode).
- Source **Hermes Agent** : Hermes tourne sur un serveur du réseau perso de l'auteur, piloté surtout par Hermes Desktop (GUI) qui s'y connecte, parfois par Discord (passerelle) ; les sessions sont partagées entre les modes. Voie envisagée : agent-beacon client de la même API que la GUI, comme pour opencode — connexion sortante du Mac, rien installé sur le serveur Hermes, l'écoute d'agent-beacon reste sur `127.0.0.1` ; sessions GUI et Discord suivies au même endroit ; décisions envoyées par la voie de la GUI si l'API le permet (première réponse gagnante, demande retirée quand Hermes la dit réglée ailleurs ; sans réponse de notre part Hermes attend : jamais d'autorisation implicite). Première source vers une machine distante : clés `hermes.enabled` / `hermes.url`, secret hors `config.json` (trousseau macOS ou fichier 0600, jamais journalisé), HTTP en clair sur le réseau perso à accepter ou non par l'auteur. À établir par un essai : protocole, authentification, flux d'événements, forme des validations et moyen d'y répondre (l'ancienne note « pas d'API documentée pour répondre à sa validation » est à revérifier contre l'API de la GUI), visibilité des sessions Discord, origine GUI / Discord. Repli si l'API ne suffit pas : hook shell `pre_tool_call` appelant un binaire Go qui attend la décision (sans réponse : aucune décision), avec une liaison serveur Hermes → Mac à sécuriser (tunnel SSH inversé ou Tailscale, jeton propre à Hermes) et la double validation avec celle de Hermes à régler.
- Réponse aux **questions** depuis un afficheur (elles sont montrées, on y répond sur le PC).
- Nouvelle source de quotas (fenêtres Claude Max, etc.) au-delà de ce que mesure déjà beacon-host.
- Fenêtre d'application native (Wails ou autre) : l'interface web le permettra sans réécriture.

## Anti-objectifs

- Un « framework » d'afficheurs qui retarde le moment où les deux écrans de l'auteur servent.
- Toute autorisation par défaut : un délai expiré, une liaison perdue, un serveur arrêté ne valent **jamais** autorisation.
- « Toujours autoriser » depuis un afficheur ou l'interface.
- Des règles d'affichage recopiées dans chaque afficheur (seuils, priorités, textes) : elles vivent dans le serveur.
- Un jeton, un mot de passe ou le contenu d'une session qui sort de la machine.
- Une régression de la mesure des quotas qui provoque à nouveau des 429 persistants.

## Contraintes

- Outils côté PC en **Go** (shell accepté), pas de Python. Go ≥ 1.27, comme aujourd'hui.
- macOS d'abord ; rien de propre à la machine de l'auteur dans le code (pas de chemin en dur, pas de supposition sur `rtk` ou des alias) : tout se règle dans la config, avec des valeurs par défaut.
- Commentaires, textes d'interface et docs en **français** ; logs série en ASCII.
- L'auteur installe lui-même les chaînes d'outils (ESP-IDF, etc.) : la doc dit quoi installer, rien ne l'installe à sa place.
- Validation au simulateur avant la carte ; captures d'écran pour la doc.
- **Tout est documenté** (voir « Documentation ») : une fonctionnalité n'est terminée que lorsque sa doc l'est.
- CrowPanel P4 : ESP-IDF **5.4.2 minimum** (exigence Elecrow) ; la puce ESP32-C6 (radio) est programmée en usine et n'est pas touchée.
- Écran rond : 480×480, tactile CST820, buzzer actif sur EXIO8 via l'extenseur TCA9554, 8 Mo PSRAM.

## Approches envisagées

1. **Faire évoluer l'existant** (beacon-host devient le serveur, protocole C à côté du v5, rond resté en Arduino/LVGL 8). Écartée : l'ancien découpage (logique dans le firmware, paquet `agents` lié à chaque outil, protocole lié à la série) freine tout et laisse deux piles techniques.
2. **Nouvelle base dans ce dépôt, reprise sélective du code éprouvé.** **Retenue** : architecture propre et une seule pile firmware, sans perdre la mesure des quotas, la liaison série robuste ni l'historique git. Coût : le firmware du rond est réécrit, la parité arrive plus tard.
3. **Nouveau dépôt, tout réécrire.** Écartée : perd du code testé et l'historique sans rien gagner par rapport à 2.

Sur qui décide de l'affichage, trois options ont été pesées : état brut (chaque afficheur refait les règles), écran prêt à afficher (le serveur connaît chaque mise en page), **état + conclusions** (retenue : le serveur calcule priorités, niveaux et textes ; l'afficheur fait la mise en page).

Sur la forme de l'interface : page web seule, **icône de barre des menus + page web** (retenue), fenêtre native (plus tard si besoin, même code web).

Sur la technique de la page : **htmx + `html/template`** (retenue) : le serveur rend des morceaux de HTML, pas de chaîne de build JS, tout embarqué dans le binaire. `templ` écarté (outil de génération en plus) ; une application JS (framework + build) écartée (seconde pile, règles d'affichage tentées d'être recopiées côté navigateur).

Sur le flashage : par le serveur, par l'utilisateur via une page GitHub Pages (retenue pour plus tard), par la chaîne de compilation locale. En v1, l'auteur flashe avec les outils de dev.

## Architecture

```mermaid
flowchart LR
    subgraph Sources
        CC["Source Claude Code<br/>hooks (binaire beacon-hook) + transcript<br/>CLI · Desktop · autonome"]
        OC["Source opencode<br/>SSE + REST du service local<br/>CLI · Desktop"]
        QC["Quotas Claude"]
        QG["Quotas Copilot"]
    end
    CORE["Cœur<br/>sessions · demandes · décisions · quotas<br/>règles d'affichage (priorités, niveaux, textes)"]
    subgraph Afficheurs
        R["Écran rond S3<br/>USB"]
        P["CrowPanel P4 10.1<br/>USB"]
        W["Interface web<br/>127.0.0.1"]
    end
    M["Icône barre des menus"]
    CC <--> CORE
    OC <--> CORE
    QC --> CORE
    QG --> CORE
    CORE <-->|protocole| R
    CORE <-->|protocole| P
    CORE <-->|même état, HTTP| W
    CORE --> M
```

### Arborescence

```
protocol/              spécification du protocole + exemples de messages (servent de tests des deux côtés)
server/                Go : cœur, sources, liaison afficheurs, interface web, barre des menus
displays/common/       C++ commun aux écrans : lecture du protocole, état, comptes à rebours, perte de liaison (testé sur Mac)
displays/round-s3/     pilotes + mise en page de l'écran rond
displays/crowpanel-p4/ pilotes + mise en page du 10.1"
```

`firmware/` et `host/` sont supprimés au début du socle ; leur dernier état est le tag `v1.4.0` (référence de la parité, code éprouvé à reprendre). `dev.sh` est réécrit pour la nouvelle arborescence et garde le même esprit (une commande par geste : build, flash, test, sim, captures, install, logs…).

### Le cœur

Ne connaît que des notions communes :

- **Session** : identifiant, outil et origine (libellés, ex. « Claude · Desktop », « opencode »), projet (dernier dossier du chemin), titre, modèle, branche, état (en cours, attend, terminée, échec), contexte utilisé (tokens, et % si la taille de fenêtre du modèle est connue par la config), horodatages.
- **Demande** : identifiant, session, sorte (permission ou question), texte principal (commande exacte ou question), description, réponses possibles, moment d'apparition.
- **Décision** : demande visée, réponse (`allow_once` ou `deny`), message optionnel, d'où elle vient (quel afficheur).
- **Quota** : fournisseur, fenêtres (Claude : 5 h et 7 jours ; Copilot : mois + compteur de crédits), réinitialisation, âge de la mesure, prochaine mesure, statut d'erreur.

Il garde les demandes ouvertes, route une décision vers la source concernée (la première décision gagne, les suivantes sont refusées proprement), et calcule les **conclusions** envoyées aux afficheurs :

- ordre des demandes et notifications : permission > question > échec > terminé, puis la plus ancienne d'abord ;
- niveau de chaque valeur de quota à partir du pourcentage arrondi : `normal`, `warning` (≥ 80 %), `critical` (≥ 95 %), `stale` (mesure de plus de 20 min), `absent` (donnée manquante, jamais 0 %), `expired` (réinitialisation passée) ;
- textes français déjà formatés (« Session 5 h », « Maj : 7 min », « 2 371 / 6 000 », libellés de statut comme « En veille / Ouvre Claude Code ») ;
- durées relatives en secondes (`reset_in_s`, `age_s`, `next_in_s`) que l'afficheur décompte seul.

Ces règles reprennent celles du `view_model` actuel ; elles sont testées dans le serveur, à un seul endroit.

**La file de notifications vit dans le serveur** (plus sur la carte) : elle survit à un message perdu ou au redémarrage d'un afficheur.

Les notifications « terminé » et « échec » restent jusqu'à ce que la session reprenne ou se ferme, qu'on les acquitte (appui sur un afficheur, bouton de l'interface), ou 12 h. Acquitter une permission ou une question la retire des afficheurs **sans jamais la refuser** : elle reste en attente dans l'interface jusqu'à sa réponse (sur le PC ou dans l'interface) ou son expiration.

**Un seul afficheur matériel à la fois en v1** (celui qui est branché), plus l'interface web. Plusieurs afficheurs simultanés : plus tard, sans changer le protocole.

**Rattachement des sessions** : toutes les sessions apparaissent dans l'interface et sur le 10.1". Leurs notifications vont à tous les afficheurs, avec le logo de l'outil (Claude Code ou opencode). Le compteur d'agents par fournisseur (pages Claude / Copilot du rond) compte les sessions dont le modèle correspond au fournisseur ; les autres ne se voient sur le rond que par leurs notifications. Sessions autonomes (`claude -p`, `entrypoint: sdk-cli`) : leurs permissions sont montrées, pas de notification « terminé ».

### Interface d'une source

Chaque source (agents ou quotas) : démarre et s'arrête avec le serveur, publie des événements normalisés vers le cœur, déclare ses capacités (`reply_permission`, plus tard `send_message`), exécute une décision qu'on lui confie, et expose un état de santé (branchée, en erreur et pourquoi) pour l'interface. Un outil absent ou arrêté n'est jamais bloquant : la source le signale et réessaie.

### Source Claude Code

- **Hooks `command` vers un petit binaire Go, `beacon-hook`** (choisi par l'essai du 8 décembre, `docs/essais/hooks-claude.md` : les hooks HTTP ne sont pas silencieux serveur arrêté et ne reçoivent pas `SessionStart`), déclarés dans `~/.claude/settings.json`. Le binaire transmet l'événement au serveur en boucle locale avec le jeton (lu dans un fichier), recopie la réponse et sort sans rien dire si le serveur ne répond pas. Les hooks existants de l'utilisateur sont conservés.
  - `PermissionRequest` **synchrone** : le serveur garde la requête ouverte jusqu'à une décision ou le délai (5 min par défaut, réglable). Décision → réponse JSON `hookSpecificOutput.decision` (`allow` / `deny` + `message`). Délai ou serveur sans décision → réponse sans décision : le dialogue normal de Claude reste seul juge.
  - `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `Notification`, `Stop`, `StopFailure`, `PermissionDenied`, `SessionEnd` : asynchrones, pour les états.
  - Le délai du hook côté Claude est supérieur au délai du serveur, pour que ce soit toujours le serveur qui rende la main.
- **Fermeture d'une demande répondue ailleurs** (dialogue Desktop ou terminal) : Claude tue le hook en attente, le serveur voit la connexion coupée et retire la demande. Les questions et plans, dont le hook n'est pas coupé, sont retirés à la première activité suivante de leur session (`PostToolUse`, `PreToolUse`, `Stop`, `UserPromptSubmit`, `SessionEnd`). `PermissionDenied` ne vient que des refus du mode auto.
- **Filtrage** des outils internes de Claude Desktop (`mcp__ccd_*`).
- **Enrichissement** par lecture tolérante du transcript (`transcript_path`) : titre (`custom-title`), modèle, branche, `entrypoint` (`claude-desktop` → Desktop, `cli` → Terminal, `sdk-cli` → Autonome), contexte (`input_tokens + cache_read_input_tokens + cache_creation_input_tokens` de la dernière réponse). Types inconnus ignorés, champ manquant → « ? ».
- **Sessions ouvertes avant le démarrage du serveur** : amorcées depuis `~/.claude/sessions/<pid>.json` (pid vivant), comme aujourd'hui, puis mises à jour par les hooks.
- **Ce qui est autorisable depuis l'extérieur** : uniquement les permissions d'outils (shell, écriture de fichier, accès web, outils MCP). L'approbation d'un plan (`ExitPlanMode`), les questions (`AskUserQuestion`) et les demandes de saisie MCP sont des **questions** : montrées, jamais décidées par le serveur (réponse sans décision au hook).
- **Installation des hooks** : une commande du serveur et un bouton de l'interface ajoutent ou retirent les entrées du serveur dans `settings.json` (sauvegarde avant écriture, entrées des autres laissées intactes), et l'interface montre si elles sont en place. Les hooks restent installés quand le serveur est arrêté : ils doivent alors être **silencieux** (aucune erreur affichée dans Claude, aucun ralentissement notable) ; la désinstallation du serveur les retire.

### Source opencode

- Adresse et mot de passe du service lus à chaque (re)connexion, en lecture seule, dans `$XDG_STATE_HOME/opencode/service.json` (sinon `~/.local/state/opencode/service.json` — le chemin `~/.config/...` du compte rendu d'essais est faux), boucle locale seulement, mot de passe en mémoire uniquement.
- Flux `GET /api/event` (SSE, Basic `opencode`) : `permission.asked` / `.replied`, `session.*` (statut, exécution, renommage, modèle, usage, création, suppression, archivage), `vcs.branch.updated`. Reconnexion avec attente croissante ; à chaque connexion, état initial relu (`GET /api/session/active`, demandes en attente par dossier).
- Décision → `POST /api/session/{id}/permission/{requestID}/reply?location[directory]=…` avec `once` ou `reject` (+ `message`). Jamais `always`.
- Sous-agents (`parentID`) rattachés à leur session racine.
- Modèle → fournisseur affiché selon `model.providerID` (`github-copilot` → Copilot), comme aujourd'hui.

### Sources de quotas

Reprises de `host/internal/claude`, `copilot`, `poll`, `quota` : mêmes points d'accès, mêmes règles de jeton (lecture seule, jamais de refresh, jamais logué), même ordonnancement en temps réel (intervalle ± gigue, 429 → Retry-After sinon 20 puis 30 min, réseau absent → réessai sans requête), même état persisté dans le cache pour qu'un redémarrage ne coûte aucune requête. Fournisseur désactivable par la config.

### Protocole serveur ↔ afficheurs

Spécifié dans `protocol/`, avec des exemples qui servent de tests au serveur et à `displays/common/`.

- **Messages** : un objet JSON par message. La liaison (USB série en v1 : une ligne par message) est une couche séparée ; le Wi-Fi ou le BLE n'ajouteront qu'un transport.
- **Afficheur → serveur**
  - `hello` à la connexion : modèle, version du firmware, version du protocole, capacités (`can_reply`, nombre maximal de demandes et de sessions qu'il affiche, sons).
  - `decision` : identifiant de demande + `allow_once` / `deny`.
  - `dismiss` : identifiant de notification (acquittement, voir les règles du cœur).
- **Serveur → afficheur** : un **instantané complet** de ce que l'afficheur doit montrer (quotas, sessions, demandes et notifications triées et tronquées à ses capacités, conclusions incluses), envoyé à chaque changement et en battement régulier. L'afficheur ne garde pas d'historique : un message perdu est réparé par le suivant, un retrait fait ailleurs disparaît partout. Un champ indique ce qui est **nouveau** depuis l'instantané précédent pour que l'afficheur sonne une fois.
- **Perte de liaison** : sans message valide pendant 30 s, l'afficheur affiche « Déconnecté » et oublie tout.
- Pas de rétrocompatibilité avec le protocole v5.

### Afficheurs

Une seule pile pour les deux écrans : **ESP-IDF (≥ 5.4.2) + LVGL 9**. `displays/common/` contient tout ce qui n'est pas pilote ni mise en page, testé sur le Mac. Chaque écran a un **simulateur SDL** de sa mise en page et des scénarios rejouables qui produisent les captures de la doc, comme aujourd'hui.

- **Écran rond** : **même comportement qu'aujourd'hui**, harmonisé avec le nouveau protocole. Quotas du fournisseur choisi (glissement horizontal pour changer, points de page), badge du nombre d'agents. Notifications en plein écran par-dessus tout, la plus urgente d'abord avec « +N » ; un appui retire celle qui est affichée (envoie `dismiss`), la suivante apparaît, les quotas reviennent quand il n'y a plus rien. Il ne répond pas aux permissions (`can_reply: false`). Sons selon la sorte, comme aujourd'hui.
- **CrowPanel 10.1"** : plusieurs cartes de session à la fois (projet, titre, origine, état, modèle, contexte), demandes en attente avec boutons **Autoriser** / **Refuser** bien séparés, quotas des deux fournisseurs visibles ensemble.

### Interface de pilotage

**Technique** : **htmx** et `html/template` (bibliothèque standard Go).

- Le serveur rend des **morceaux de HTML** à partir de l'état et des conclusions du cœur : mêmes niveaux, mêmes textes que les afficheurs, aucune règle recopiée dans le navigateur.
- **Direct** par l'extension SSE de htmx : le serveur pousse le morceau qui a changé (carte de session, demande, quota, santé).
- **Actions** par `hx-post` ; jeton local dans un en-tête (`hx-headers`).
- **Graphes** d'historique en **SVG généré en Go** côté serveur, pas de bibliothèque de graphes JS.
- Formulaires de config validés côté serveur, erreurs renvoyées dans le morceau de formulaire.
- htmx, son extension SSE, CSS et templates **embarqués** (`go:embed`), versions figées, aucun CDN : fonctionne hors ligne.
- L'interface ne parle pas le protocole des afficheurs : elle a ses routes HTML, sur le même état du cœur.
- La page de suivi en lecture seule est avancée en S7, avant les sources, pour voir l'avancée sur le PC , déjà en htmx et son extension SSE (lecture seule) ; les actions `hx-post` arrivent en S14. L'icône de barre des menus arrive aussi en S7, en lecture seule (compteur, Ouvrir, Quitter par signal au serveur parent) ; Pause et alerte avec les actions à jeton.

**Page web** servie par le serveur sur `127.0.0.1` uniquement :

- surveillance : sessions et demandes en direct, état de chaque source (branchée, erreur), afficheurs connectés avec modèle et version de firmware, journal récent ;
- quotas et historique (graphes, comme le tableau de bord actuel) ;
- actions : autoriser une fois / refuser une permission, retirer une notification ;
- configuration : tous les réglages, validés, appliqués sans redémarrage quand c'est possible ;
- bouton « libérer le port » d'un afficheur (pour le flasher), et installation/retrait des hooks Claude.

Sécurité : `Host` et `Origin` vérifiés sur chaque requête, **jeton local** exigé sur chaque action (créé à l'installation, fourni à la page à l'ouverture, jamais à une autre origine). Un site ouvert dans le navigateur ne peut rien déclencher.

**Icône dans la barre des menus** : nombre de demandes en attente, état des afficheurs, alerte de quota ; menu « Ouvrir le tableau de bord », « Pause » (plus de décisions ni de sons, la surveillance continue), « Quitter ».

### Configuration, installation, exploitation

- Un fichier de config dans le dossier de config utilisateur, édité par l'interface ; valeurs par défaut documentées dans un exemple complet ; clé inconnue ou valeur invalide refusée.
- Installation macOS en LaunchAgent comme aujourd'hui (binaire copié, logs dans `~/Library/Logs/...`), une seule instance par utilisateur (verrou), vérification des outils au démarrage sans jamais bloquer.
- Logs plafonnés en taille (rotation).
- Rien ne sort de la machine : jetons Claude/GitHub seulement vers leurs API, mot de passe opencode seulement vers le service local.

## Documentation

Tout est documenté, en français, et tenu à jour dans le même changement que le code (une fonctionnalité sans sa doc n'est pas terminée).

| Document | Contenu |
| --- | --- |
| `README.md` | Ce qu'est le projet, écrans supportés, démarrage rapide (installer, brancher, flasher, ouvrir l'interface) |
| `docs/architecture.md` | Vue d'ensemble (schémas Mermaid), rôle de chaque partie, flux d'une demande de bout en bout, règles de dépendance entre paquets, recettes (« ajouter une source », « ajouter un afficheur ») |
| `protocol/README.md` | Le protocole complet : messages, champs, limites, séquences (Mermaid), exemples — suffisant pour écrire un afficheur sans lire le code |
| `docs/serveur.md` | Chaque module du serveur : responsabilités, configuration, comportements d'erreur, ce qui est persisté et où |
| `docs/sources.md` | Chaque source (Claude Code, opencode, quotas) : points d'accès, événements traduits, ce qui est lu, ce qui ne sort jamais de la machine, limites connues |
| `docs/interface.md` | L'interface web et la barre des menus : écrans (captures), actions, sécurité (jeton, Origin) |
| `docs/afficheurs/<écran>.md` | Par écran : matériel, pilotes, compilation et flashage, chaque état d'écran avec captures du simulateur |
| `docs/configuration.md` | Toutes les clés, valeurs par défaut, exemples (généré ou vérifié par un test contre l'exemple complet) |
| `docs/installation.md` | Prérequis à installer soi-même, installation du service, hooks, mise à jour, désinstallation, dépannage |
| `docs/decisions.md` | Choix de conception numérotés, avec le pourquoi et où ils vivent dans le code ; points retirés et ouverts |
| `CLAUDE.md` | Guide pour les agents qui travaillent dans le dépôt, mis à jour avec l'arborescence et les commandes |

Dans le code : commentaire de doc sur chaque paquet Go et chaque type ou fonction exportés, en-tête de chaque module C++. Les essais (spikes) laissent une note de constats dans `docs/essais/`. L'ancienne doc est supprimée avec l'ancien code (lisible dans `v1.4.0`) ; ses décisions, archivées dans `docs/decisions-v1.md`, sont reprises au fil de l'eau dans le nouveau `decisions.md`.

## Transition

- **Pas de cohabitation** : l'ancien système est supprimé du dépôt au début du socle (tag `v1.4.0`) et son service retiré par `./dev.sh install`. Le nouveau serveur prend directement les noms définitifs (`agent-beacon`).
- Jusqu'à l'étape 7, personne ne mesure les quotas, et le rond (ancien firmware) reste « Déconnecté » jusqu'à son nouveau firmware. Pour retrouver l'ancien comportement en attendant : reconstruire `v1.4.0` dans un `git worktree`, jamais en même temps que le nouveau serveur.
- À l'étape 7, le nouveau serveur **reprend** ce que beacon-host a laissé dans son cache (prochaine mesure, attente après 429, 35 jours d'historique) : aucune requête en trop, pas de 429 au premier démarrage.

## Parité avec l'ancien système

La refonte est terminée quand le nouvel ensemble fait au moins ce que faisait `v1.4.0` : quotas Claude et Copilot sur le rond (anneaux, seuils, périmé, statuts d'erreur, comptes à rebours), changement de fournisseur par glissement, compteur d'agents, notifications permission/question/terminé/échec avec sons, écran de démarrage avec version, message plein écran de l'hôte, « Déconnecté », historique et graphes dans l'interface, installation en LaunchAgent, vérification de la version de firmware.

## Risques connus

| Risque | Ce qu'on fait |
| --- | --- |
| Hooks de Claude Code : essayés le 8 décembre (`docs/essais/hooks-claude.md`), hooks HTTP écartés au profit du binaire `beacon-hook` | Réessayer aux mises à jour de Claude Code |
| Pilotes de l'écran rond à porter de l'exemple Arduino Waveshare vers ESP-IDF | Essai d'allumage tôt (écran, tactile, extenseur, buzzer) |
| CrowPanel : problème d'ordre des lignes de données signalé sur une V1.1 | Vérifier la révision de la carte à l'allumage |
| API opencode partiellement expérimentale, transcript Claude non documenté | Lecture tolérante, tests sur des captures réelles, à revalider aux mises à jour |
| Barre des menus en Go : cgo nécessaire sur macOS | Accepté ; l'icône vit dans un binaire à part, `beacon-menubar`, lancé par le serveur ; le serveur reste sans cgo et utilisable sans l'icône ([essai](../../essais/barre-menus.md)) |
| Écriture dans `~/.claude/settings.json` | Sauvegarde avant écriture, n'ajoute/retire que les entrées du serveur |

## Laissé au constructeur

- Découpage interne des paquets Go et des modules C++, noms précis des messages et champs du protocole (dans le respect de ce qui précède).
- Outil de compilation des firmwares (`idf.py` direct ou PlatformIO s'il suit ESP-IDF 5.4.2 sur le P4), tant que `dev.sh` l'enveloppe.
- Bibliothèque de barre des menus, style et organisation des templates htmx.
- Mise en page détaillée des deux écrans (en passant par des captures validées par l'auteur).
- Format de transport du jeton local vers la page, mécanisme de rotation des logs.
- Ordre des étapes, en commençant par les essais qui lèvent les risques ci-dessus.
