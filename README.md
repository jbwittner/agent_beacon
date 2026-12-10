| [docs/afficheurs/crowpanel-p4.md](docs/afficheurs/crowpanel-p4.md) | Le CrowPanel 10.1" : mise en page, simulateur, firmware |
| [docs/afficheurs/round-s3.md](docs/afficheurs/round-s3.md) | L'écran rond : mise en page, simulateur, firmware, comparaison avec `v1.4.0` |
# Agent Beacon

<img src="docs/hibou.svg" width="104" alt="Le hibou d'Agent Beacon">

Un **serveur** local qui suit les agents de code (Claude Code et opencode, en CLI comme en Desktop) et les quotas (Claude, Copilot), et des **afficheurs** qui s'y branchent pour montrer d'un coup d'œil ce qui se passe et répondre aux demandes de permission sans revenir au terminal :

- un **écran rond** Waveshare ESP32-S3-Touch-LCD-2.1 (480×480) : quotas, compteur d'agents, notifications plein écran ;
- un **CrowPanel Advanced 10.1"** ESP32-P4 (1024×600) : cartes de session, boutons Autoriser / Refuser, quotas ;
- une **interface web** locale (`127.0.0.1`) et une icône dans la barre des menus.

```mermaid
flowchart LR
    CC["Claude Code<br/>CLI · Desktop"] --> S
    OC["opencode<br/>CLI · Desktop"] --> S
    Q["Quotas<br/>Claude · Copilot"] --> S
    S["Serveur agent-beacon<br/>(service macOS)"] <-->|USB série| R["Écran rond"]
    S <-->|USB série| P["CrowPanel 10.1"]
    S <-->|HTTP local| W["Interface web<br/>barre des menus"]
```

## Où en est le projet

La **refonte** est terminée (S29) : la [feuille de route](ROADMAP.md) en garde l'historique et ce qui vient plus tard, la [conception](docs/superpowers/specs/2026-12-07-refonte-agent-beacon-design.md) dit où l'on va. Pour tout installer : [docs/installation.md](docs/installation.md). Le serveur s'installe en service (configuration, verrou, journal, vérification des outils, cœur qui tient sessions et demandes et route les décisions), suit les sessions Claude Code (hooks `beacon-hook` posés par `./dev.sh hooks install` sans toucher aux autres, transcript pour le titre, le modèle, la branche, le contexte et la durée, sessions déjà ouvertes retrouvées : [docs/sources.md](docs/sources.md#claude-code)) et opencode (TUI et Desktop par leur service local : [docs/sources.md](docs/sources.md#opencode)), tient la file de notifications (permission, question, échec, terminé) et calcule les textes que montreront les écrans, construit l'instantané que reçoit chaque écran selon le [protocole](protocol/README.md) et sa fiche (`afficheurs.json`, rubriques choisies dans la page), **relie les écrans branchés en USB** (plusieurs à la fois, ports exclus jamais ouverts, rien écrit avant leur `hello`), et sert une page de suivi sur `http://127.0.0.1:7342/` d'où l'on **autorise ou refuse** les permissions des deux outils, acquitte les notifications, met en pause, pose les hooks et **modifie la configuration** sans redémarrer, avec le journal récent et les fiches et ports des afficheurs ; il **mesure les vrais quotas** Claude (fenêtres 5 h et 7 jours) et Copilot (crédits du mois), chacun désactivable dans les réglages, garde 35 jours d'historique et les montre en graphes dans l'onglet Quotas ([docs/sources.md](docs/sources.md#quotas-claude-et-copilot)), plus une icône dans la barre des menus qui compte les demandes, s'allume en alerte de quota et met en pause (`./dev.sh run -demo` pour les voir vivre avec un scénario inventé, et des quotas de test à la place des vrais ; `./dev.sh decide`, `./dev.sh dismiss` et `./dev.sh pause` pour le faire depuis un terminal) ; le code commun des écrans ([`displays/common/`](displays/common/), C++ testé sur le Mac) tourne déjà dans un **simulateur console** que le serveur relie par un pty comme une carte (`./dev.sh sim`, on y autorise une demande au clavier), et `./dev.sh scenario` rejoue chaque état devant un écran ([docs/afficheurs/commun.md](docs/afficheurs/commun.md)) ; le CrowPanel a son simulateur graphique, même mise en page que la carte (onglets Tout / Claude Code / opencode, cartes de session, mascottes animées de Claude et Copilot) dans une fenêtre SDL2 reliée au serveur, et ses captures sans fenêtre (`./dev.sh sim crowpanel-p4`, `./dev.sh captures crowpanel-p4` : [docs/afficheurs/crowpanel-p4.md](docs/afficheurs/crowpanel-p4.md)) ; le rond refondu aussi (une page par fournisseur avec ses anneaux colorés par niveau, glissement, page Agents, notifications plein écran qu'un appui acquitte, message du serveur, « Déconnecté » : `./dev.sh sim round-s3` : [docs/afficheurs/round-s3.md](docs/afficheurs/round-s3.md)) ; les deux écrans tournent sur leur carte avec la même mise en page que leur simulateur (`./dev.sh flash crowpanel-p4`, `./dev.sh flash round-s3`) (architecture : [docs/architecture.md](docs/architecture.md)).

L'ancien système (programme `beacon-host` et firmware Arduino du rond, qui affichaient les quotas et les notifications) a été retiré du dépôt au début de la refonte. Son dernier état est le tag **`v1.4.0`** : `git worktree add ../beacon-v1 v1.4.0` pour le reconstruire, jamais en même temps que le nouveau serveur (ils partagent les dossiers `agent-beacon`).

## Démarrage rapide (macOS)

```bash
./dev.sh doctor
```

```bash
./dev.sh test
```

```bash
./dev.sh install
```

`doctor` dit ce qui manque sur le poste et comment l'installer (rien n'est installé à votre place ; pas à pas complet dans [docs/poste-de-dev.md](docs/poste-de-dev.md)). `install` installe le serveur en service (LaunchAgent), lancé à l'ouverture de session ; `./dev.sh status` et `./dev.sh logs` le suivent. `./dev.sh devices` liste les afficheurs branchés. `./dev.sh help` donne toutes les commandes.

## Documentation

| Document | Contenu |
| --- | --- |
| [ROADMAP.md](ROADMAP.md) | Étapes, sessions, avancement |
| [docs/poste-de-dev.md](docs/poste-de-dev.md) | Monter un poste de dev de zéro, pièges connus |
| [docs/serveur.md](docs/serveur.md) | Le serveur : modules, fichiers, service, journal |
| [docs/configuration.md](docs/configuration.md) | Toutes les clés de `config.json` |
| [docs/afficheurs/commun.md](docs/afficheurs/commun.md) | Code commun des écrans (`displays/common/`), simulateur console, scénarios |
| [docs/essais/](docs/essais/) | Notes des essais qui ont levé les risques (hooks Claude, barre des menus, deux écrans en ESP-IDF) |
| [docs/installation.md](docs/installation.md) | Tout installer sur un Mac : serveur, outils d'agents, quotas, écrans ; mise à jour, désinstallation, problèmes courants |
| [docs/decisions.md](docs/decisions.md) | Les décisions : règle, raison, où elle vit (celles de v1 encore valables gardent leur numéro) |

## Matériel

| Afficheur | Puce | Écran | Port USB |
| --- | --- | --- | --- |
| Waveshare ESP32-S3-Touch-LCD-2.1 | ESP32-S3, 8 Mo PSRAM, 16 Mo flash | rond 480×480 ST7701, tactile CST820, buzzer | USB natif `303A:1001`, sans pilote |
| Elecrow CrowPanel Advanced 10.1" (V1.3) | ESP32-P4 | 1024×600 MIPI-DSI EK79007, tactile GT911 | pont WCH CH340K `1A86:7522`, [pilote](tools/pilotes/README.md) |

Les deux firmwares seront écrits en ESP-IDF 6.1.1 + LVGL 9.5, compilés avec `idf.py` par `dev.sh`.
