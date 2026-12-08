# Le serveur

`agent-beacon` est le programme du poste (Go, sans cgo, sous [`server/`](../server/)). À terme, il reçoit les événements de Claude Code et d'opencode, tient les sessions et les demandes de permission, calcule ce que chaque afficheur doit montrer et le pousse aux écrans par USB série et à l'interface web. Pour l'instant, c'est son **socle** : il démarre, lit sa configuration, prend son verrou, ouvre son journal, vérifie les outils suivis, puis attend l'arrêt.

Ce document décrit chaque module au fur et à mesure qu'il est écrit.

## Commandes

| Commande | Effet |
| --- | --- |
| `agent-beacon` (ou `agent-beacon serve`) | Lance le serveur ; Ctrl-C ou SIGTERM l'arrête. `-config <fichier>` pour un autre fichier de configuration. |
| `agent-beacon check` | Vérifie la configuration (fichier lu, valeurs effectives) et les outils suivis, puis s'arrête. Ne prend pas le verrou : utilisable pendant que le service tourne. Configuration refusée : code de sortie 1. |
| `agent-beacon devices` | Liste les ports série USB avec le VID/PID et le modèle probable, **sans ouvrir aucun port**. |
| `agent-beacon version` | Version du dépôt à la compilation (`git describe`). |

`./dev.sh run`, `check` et `devices` compilent puis lancent ces commandes ; `./dev.sh install` installe le service (plus bas).

## Démarrage

```mermaid
flowchart TD
    A["Lecture de config.json<br/>refusé : arrêt, code 1"] --> B["Verrou agent-beacon.lock<br/>déjà pris : arrêt, code 1"]
    B --> C["Ouverture du journal plafonné"]
    C --> D["Lignes de démarrage :<br/>version, configuration, journal"]
    D --> E["Vérification des outils<br/>une ligne par outil, jamais bloquante"]
    E --> F["Attente de Ctrl-C / SIGTERM"]
```

## Fichiers

Tous les dossiers portent le nom `agent-beacon` (module `paths`).

| Quoi | macOS | Ailleurs |
| --- | --- | --- |
| Configuration (`config.json`), programme du service | `~/Library/Application Support/agent-beacon/` | `~/.config/agent-beacon/` |
| Verrou (`agent-beacon.lock`), état persistant des sources | `~/Library/Caches/agent-beacon/` | `~/.cache/agent-beacon/` |
| Journal (`agent-beacon.log`, `.1`…) | `~/Library/Logs/agent-beacon/` | `~/.cache/agent-beacon/logs/` |

L'ancien beacon-host (tag `v1.4.0`) utilisait les mêmes dossiers. Ce qu'il a laissé dans le cache (`claude-state.json`, `copilot-state.json`, `history.jsonl`, `beacon-host.lock`) est gardé pour l'import des quotas (étape 7) ; son journal `beacon-host.log` reste dans le dossier des logs.

## Modules

| Paquet | Rôle |
| --- | --- |
| `cmd/agent-beacon` | Point d'entrée : sous-commandes, ordre du démarrage, arrêt sur signal. |
| `internal/paths` | Dossiers de configuration, de cache et de logs. |
| `internal/config` | Lecture et validation de `config.json` ([docs/configuration.md](configuration.md)). |
| `internal/single` | Verrou : un seul serveur par utilisateur. |
| `internal/logfile` | Journal plafonné avec rotation. |
| `internal/presence` | Vérification des outils au démarrage. |
| `internal/usb` | Liste des ports série USB et de leur VID/PID, sans les ouvrir. |

### Verrou

Un seul serveur tourne par utilisateur : deux instances (le service et un `./dev.sh run`, par exemple) se disputeraient plus tard les ports série, les hooks et les requêtes de quotas. Le verrou est un `flock` sur `agent-beacon.lock` dans le dossier de cache, libéré par le système à la fin du processus, même après un plantage. Le fichier garde le pid du détenteur, cité dans l'erreur de la seconde instance. Il n'est jamais supprimé : le supprimer laisserait une instance verrouiller un fichier orphelin pendant qu'une autre en crée un nouveau.

### Journal

Le serveur écrit lui-même son journal dans `agent-beacon.log`, et le recopie sur la sortie d'erreur quand elle est un terminal (`./dev.sh run`). Quand une écriture ferait dépasser `logs.max_size_mb`, le fichier courant devient `.1`, `.1` devient `.2`, et ainsi de suite jusqu'à `logs.keep` ; le plus vieux est supprimé. Une ligne n'est jamais coupée entre deux fichiers. Le journal occupe donc au plus (`keep` + 1) × `max_size_mb`.

La sortie brute que launchd redirige (`launchd.log`, même dossier) ne reçoit plus que ce qui échappe au journal : un plantage. `./dev.sh install` la décale en `.1` au-delà de 1 Mo.

### Vérification des outils

Au démarrage (et dans `check`), une ligne par outil suivi dit s'il est installé et, sinon, que faire. Rien n'est bloquant : la source d'un outil absent reste inactive. Aucune requête réseau, aucun secret lu : seule l'existence d'un chemin compte.

| Outil | Reconnu à |
| --- | --- |
| Claude Code | `$CLAUDE_CONFIG_DIR`, sinon `~/.claude` |
| opencode | `$XDG_STATE_HOME/opencode/service.json`, sinon `~/.local/state/opencode/service.json` (fichier du service d'arrière-plan d'opencode 2.x) |

Chaque source ajoutée complète cette liste (jeton de Claude Code pour les quotas, identifiants Copilot…).

### Ports USB

`devices` lit le registre IOKit avec `ioreg` (fourni avec macOS) : chaque port `/dev/cu.*` est rattaché à l'appareil USB qui le porte, avec son VID/PID et son nom. Aucun port n'est ouvert : ouvrir un port peut redémarrer une carte, et un moniteur série ou un flashage en cours ne doit pas être dérangé. Les VID/PID connus viennent des essais :

| VID:PID | Modèle probable |
| --- | --- |
| `303A:1001` | écran rond ESP32-S3 (USB natif d'Espressif : toute carte ESP32-S3 a le même) |
| `1A86:7522` | CrowPanel 10.1" ESP32-P4 (pont WCH CH340K, courant sur d'autres montages) |

Le VID/PID ne prouve donc pas le modèle : seul le `hello` de l'afficheur le fera, une fois la liaison écrite (étape 4).

## Service macOS

`./dev.sh install` installe le serveur en LaunchAgent `tech.wittner.agent-beacon` :

- le programme est copié dans `~/Library/Application Support/agent-beacon/agent-beacon` (`./dev.sh clean` ne casse pas le service) ;
- lancé à l'ouverture de session, dans la session de l'utilisateur (accès au trousseau, à la barre des menus) ; relancé 30 s après un arrêt anormal (`KeepAlive` sur échec) ;
- la configuration est vérifiée avant l'installation (refusée, elle ferait redémarrer le service en boucle), et l'installation refuse de continuer si un serveur lancé à la main tient le verrou ;
- relancer `./dev.sh install` met à jour le programme ;
- l'ancien service `tech.wittner.agent-beacon.host` (beacon-host), s'il est encore là, est arrêté et retiré (plist et binaire) ; son cache et son journal restent.

| Commande | Effet |
| --- | --- |
| `./dev.sh status` | État du service, fin du journal, plantages éventuels |
| `./dev.sh logs` | Suit le journal |
| `./dev.sh restart` | Vérifie `config.json` puis relance le service |
| `./dev.sh uninstall` | Arrête et retire le service ; journal et `config.json` restent |

## Version

`./dev.sh` injecte `git describe --tags --always --dirty` dans le programme (`-X main.version=…`) : première ligne du journal, `agent-beacon version`. Un programme compilé sans `dev.sh` dit `dev`.
