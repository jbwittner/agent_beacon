# Le serveur

`agent-beacon` est le programme du poste (Go, sans cgo, sous [`server/`](../server/)). À terme, il reçoit les événements de Claude Code et d'opencode, tient les sessions et les demandes de permission, calcule ce que chaque afficheur doit montrer et le pousse aux écrans par USB série et à l'interface web. Pour l'instant, c'est son **socle** et son **cœur** : il démarre, lit sa configuration, prend son verrou, ouvre son journal, vérifie les outils suivis, lance le cœur et sa première vraie source, [Claude Code](sources.md#claude-code) (hooks relayés par `beacon-hook` ; opencode suivra), la [page de suivi](interface.md) et l'[icône de barre des menus](interface.md#icône-de-barre-des-menus), puis attend l'arrêt.

Ce document décrit chaque module au fur et à mesure qu'il est écrit.

## Commandes

| Commande | Effet |
| --- | --- |
| `agent-beacon` (ou `agent-beacon serve`) | Lance le serveur ; Ctrl-C ou SIGTERM l'arrête. `-config <fichier>` pour un autre fichier de configuration. `-demo` ajoute la [source de démonstration](interface.md#démonstration). |
| `agent-beacon check` | Vérifie la configuration (fichier lu, valeurs effectives) et les outils suivis, puis s'arrête. Ne prend pas le verrou : utilisable pendant que le service tourne. Configuration refusée : code de sortie 1. |
| `agent-beacon devices` | Liste les ports série USB avec le VID/PID et le modèle probable, **sans ouvrir aucun port**. |
| `agent-beacon decide [-m message] <demande> <allow|deny>` | Décide une demande du serveur en marche (adresse et jeton lus dans `acces.json`), en attendant les boutons de la page : `allow` (une fois) ou `deny`, `-m` joint un message au refus. Erreur (demande inconnue, question, pause…) : code de sortie 1. |
| `agent-beacon hooks [-hook chemin]` | Affiche le bloc `hooks` de `settings.json` qui branche Claude Code sur le serveur (`beacon-hook` à côté de ce programme par défaut), pour un essai dans un projet. |
| `agent-beacon hooks install\|uninstall\|status [-hook chemin] [-settings fichier]` | Pose, retire ou vérifie ces hooks dans `~/.claude/settings.json` (ou `$CLAUDE_CONFIG_DIR`, ou `-settings`) : autres hooks et réglages intacts, aucun doublon, sauvegarde dans le cache avant chaque écriture ([docs/sources.md](sources.md#installer-les-hooks)). |
| `agent-beacon version` | Version du dépôt à la compilation (`git describe`). |

`./dev.sh run`, `check`, `devices` et `decide` compilent puis lancent ces commandes ; `./dev.sh hooks` (avec `install`, `uninstall`, `status`) utilise le programme du service s'il est installé ; `./dev.sh install` installe le service (plus bas), `./dev.sh uninstall` retire aussi les hooks.

## Démarrage

```mermaid
flowchart TD
    A["Lecture de config.json<br/>refusé : arrêt, code 1"] --> B["Verrou agent-beacon.lock<br/>déjà pris : arrêt, code 1"]
    B --> C["Ouverture du journal plafonné"]
    C --> D["Lignes de démarrage :<br/>version, configuration, journal"]
    D --> E["Vérification des outils<br/>une ligne par outil, jamais bloquante"]
    E --> E2["État des hooks de Claude Code<br/>dans settings.json, journalisé"]
    E2 --> G["Port de la page sur 127.0.0.1<br/>pris : journalisé, non bloquant,<br/>source Claude Code en erreur"]
    G --> J["acces.json : adresse et jeton<br/>(seulement si le port est à nous)"]
    J --> F["Lancement du cœur et de ses sources"]
    F --> K["Page de suivi et point d'écoute des hooks"]
    K --> I["Icône beacon-menubar (macOS)<br/>absente : journalisé, non bloquant"]
    I --> H["Attente de Ctrl-C / SIGTERM<br/>puis arrêt des sources, de la page et de l'icône,<br/>acces.json retiré"]
```

## Fichiers

Tous les dossiers portent le nom `agent-beacon` (module `paths`). La variable `AGENT_BEACON_HOME` (chemin absolu) les remplace par `<home>/config`, `<home>/cache` et `<home>/logs` : c'est ainsi que `./dev.sh e2e` fait tourner un serveur de test à côté du service, sans rien partager (verrou, fichier d'accès, journal).

| Quoi | macOS | Ailleurs |
| --- | --- | --- |
| Configuration (`config.json`), programmes du service (`agent-beacon`, `beacon-menubar`, `beacon-hook`) | `~/Library/Application Support/agent-beacon/` | `~/.config/agent-beacon/` |
| Verrou (`agent-beacon.lock`), fichier d'accès (`acces.json` : adresse et jeton local, 0600, [interface](interface.md#sécurité)), sauvegardes de `~/.claude/settings.json` avant chaque pose ou retrait des hooks (`sauvegardes-settings-claude/`, 10 gardées), état persistant des sources | `~/Library/Caches/agent-beacon/` | `~/.cache/agent-beacon/` |
| Journal (`agent-beacon.log`, `.1`…) | `~/Library/Logs/agent-beacon/` | `~/.cache/agent-beacon/logs/` |

L'ancien beacon-host (tag `v1.4.0`) utilisait les mêmes dossiers. Ce qu'il a laissé dans le cache (`claude-state.json`, `copilot-state.json`, `history.jsonl`, `beacon-host.lock`) est gardé pour l'import des quotas (étape 7) ; son journal `beacon-host.log` reste dans le dossier des logs.

## Modules

| Paquet | Rôle |
| --- | --- |
| `cmd/agent-beacon` | Point d'entrée : sous-commandes, ordre du démarrage, arrêt sur signal. |
| `cmd/beacon-hook` | Hook `command` de Claude Code : relaie l'événement au serveur, recopie sa réponse, silencieux sans serveur ([docs/sources.md](sources.md#beacon-hook)). |
| `e2e` | Tests de bout en bout avec le vrai Claude Code piloté dans un terminal virtuel (étiquette `e2e`, `./dev.sh e2e`, [docs/sources.md](sources.md#tests-de-bout-en-bout-devsh-e2e)). |
| `internal/access` | Jeton local et fichier d'accès `acces.json` (écriture atomique 0600, lecture refusée si trop ouvert, vérification du jeton en temps constant). |
| `internal/paths` | Dossiers de configuration, de cache et de logs.  `AGENT_BEACON_HOME` (chemin absolu) les regroupe dans `<home>/config`, `cache` et `logs` : serveur de test à côté du service. |
| `internal/config` | Lecture et validation de `config.json` ([docs/configuration.md](configuration.md)). |
| `internal/single` | Verrou : un seul serveur par utilisateur. |
| `internal/logfile` | Journal plafonné avec rotation. |
| `internal/presence` | Vérification des outils au démarrage. |
| `internal/usb` | Liste des ports série USB et de leur VID/PID, sans les ouvrir. |
| `internal/pty` | Terminal virtuel en Go pur (`/dev/ptmx`, macOS et Linux), pour piloter Claude Code dans les tests de bout en bout. |
| `internal/core` | Cœur : modèle commun (session, demande, décision), interface des sources, cycle des demandes. |
| `internal/sources/fake` | Source factice, pilotée par les tests du cœur. |
| `internal/sources/demo` | Source de démonstration (`-demo`) : scénario inventé joué en boucle. |
| `internal/sources/claude` | Source Claude Code : hooks reçus sur `POST /hook/claude`, sessions, permissions bloquantes, questions ; transcript lu par morceaux (titre, modèle, branche, origine, contexte, début) ; relevé de `~/.claude/sessions/<pid>.json` toutes les 5 s (amorçage, sessions mortes fermées) ; installation des hooks dans `settings.json` ([docs/sources.md](sources.md#claude-code)). |
| `internal/web` | Page de suivi en lecture seule, état en JSON (`/api/…`), routes à jeton (`/hook/claude`, `/api/decision`) ([docs/interface.md](interface.md)). |
| `internal/menubar` | Lancement et surveillance de l'icône de barre des menus (`beacon-menubar`, compilée à part dans [`menubar/`](../menubar/)). |
| `internal/ressources` | Consommation du serveur et de l'icône (processeur, mémoire), moyenne sur 5 min, montrée par la page de suivi. |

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
| Claude Desktop (macOS, facultatif) | `/Applications/Claude.app`, sinon `~/Applications/Claude.app` |
| opencode Desktop (macOS, facultatif) | `/Applications/OpenCode.app`, sinon `~/Applications/OpenCode.app` |

Les apps Desktop sont **facultatives** : leur absence est dite (« absent, facultatif ») sans alarme, le CLI suffit. Chacune partage les données de son CLI : Claude Desktop le dossier `~/.claude`, opencode Desktop le même service local. Les programmes en ligne de commande (`claude`, `opencode`) ne sont pas cherchés dans le `PATH` : sous launchd, le service n'a que `/usr/bin:/bin:/usr/sbin:/sbin`, et ces programmes s'installent ailleurs (Homebrew, nix, `~/.local/bin`…) ; le verdict serait faux.

Chaque source ajoutée complète cette liste (jeton de Claude Code pour les quotas, identifiants Copilot…).

### Ports USB

`devices` lit le registre IOKit avec `ioreg` (fourni avec macOS) : chaque port `/dev/cu.*` est rattaché à l'appareil USB qui le porte, avec son VID/PID et son nom. Aucun port n'est ouvert : ouvrir un port peut redémarrer une carte, et un moniteur série ou un flashage en cours ne doit pas être dérangé. Les VID/PID connus viennent des essais :

| VID:PID | Modèle probable |
| --- | --- |
| `303A:1001` | écran rond ESP32-S3 (USB natif d'Espressif : toute carte ESP32-S3 a le même) |
| `1A86:7522` | CrowPanel 10.1" ESP32-P4 (pont WCH CH340K, courant sur d'autres montages) |

Le VID/PID ne prouve donc pas le modèle : seul le `hello` de l'afficheur le fera, une fois la liaison écrite (étape 4).

### Cœur

Le cœur (`internal/core`) tient les sessions d'agents et les demandes qui attendent l'utilisateur, et route les décisions des afficheurs vers l'outil concerné. Il ne connaît **aucun outil** : tout passe par des **sources** (Claude Code, opencode, à l'étape 2), qui traduisent leur outil en notions communes.

| Notion | Contenu |
| --- | --- |
| Session | identifiant, source, outil (pour le logo), origine (« Terminal », « Desktop »…), fournisseur du modèle, autonome (personne devant : `claude -p`, SDK), projet, titre, modèle, branche, état (`running`, `waiting`, `done`, `failed`), tokens de contexte, début, dernier changement. Une session fermée disparaît. |
| Demande | identifiant, session, sorte (`permission` ou `question`), texte principal (commande exacte ou question), description, réponses possibles, apparition, échéance, décision en cours. |
| Décision | demande visée, réponse (`allow_once` ou `deny`, rien d'autre), message joint à un refus (1 000 caractères au plus), qui décide. |
| Source | nom, capacités (`reply_permission` : sait exécuter une décision), santé (`starting`, `ok`, `error` avec sa raison, `stopped`). |

Les identifiants sont préfixés par le nom de la source (`claude-code/abc`) : deux outils ne peuvent pas se marcher dessus. Quotas et notifications rejoignent le modèle avec les règles d'affichage (S10).

#### Sources

Une source démarre et s'arrête avec le serveur, publie l'état complet de chaque session à chaque changement, ouvre et retire ses demandes, signale sa santé, exécute les décisions qu'on lui confie et rend la main sans décision quand le cœur le lui demande. Le contrat complet est en tête de [`source.go`](../server/internal/core/source.go).

- Un outil absent ou arrêté n'arrête pas la source : elle passe en `error` avec sa raison et réessaie.
- Si la source s'arrête quand même (erreur, panique), le cœur oublie ses sessions et ses demandes, la marque en `error` et la relance après 1 s, puis 2, 4… jusqu'à 1 min. À chaque lancement, la source republie tout ce qu'elle suit. Ce que publierait encore un lancement terminé est ignoré.
- Une publication invalide est refusée (identifiant vide ou déjà pris, sorte ou état inconnu, texte vide, demande d'une session non publiée) : la source rend alors la main à son outil sans décision.

#### Cycle des demandes

```mermaid
stateDiagram-v2
    [*] --> Ouverte : la source publie
    Ouverte --> EnCours : décision valide d'un afficheur
    EnCours --> [*] : la source l'a exécutée
    EnCours --> Ouverte : la source a échoué
    Ouverte --> [*] : délai dépassé → la source rend la main sans décision
    Ouverte --> [*] : répondue ailleurs, session fermée, source arrêtée
```

- **Décidable** : seule une permission dont la source sait répondre propose `allow_once` et `deny`. Une question (question de l'agent, plan à approuver, saisie) est montrée, jamais décidée.
- **La première décision gagne** : pendant que la source exécute une décision, les suivantes sont refusées ; réussie, la demande disparaît ; en échec, elle reste ouverte et l'erreur revient à l'afficheur. La source a 30 s pour l'exécuter ; au-delà, la décision est abandonnée comme un échec.
- **Délai** (`requests.timeout_s`, 5 min par défaut, [configuration](configuration.md#requests--demandes-en-attente)) : vérifié chaque seconde ; la demande disparaît et la source rend la main sans décision. Une décision en cours d'exécution n'est pas interrompue.
- **Pause** : aucune décision acceptée ; la surveillance continue et les délais courent. Elle ne dure que le temps du processus (l'icône de barre des menus et l'interface la commanderont).
- **Jamais d'autorisation implicite** : seule une décision `allow_once` explicite d'un afficheur atteint la source comme autorisation. Délai, pause, erreur, réponse inconnue, source arrêtée ou relancée ne produisent jamais d'autorisation ; un test rejoue tous ces chemins.

```mermaid
sequenceDiagram
    participant S as Source
    participant C as Cœur
    participant A as Afficheur
    S->>C: Session (état complet)
    S->>C: Request (permission)
    C-->>A: changement (Subscribe, puis Snapshot)
    A->>C: Decide(allow_once ou deny)
    C->>S: Decide (identifiant de la source)
    S-->>C: exécutée
    C-->>A: demande retirée
```

Les afficheurs s'abonnent aux changements (`Subscribe`) et relisent une copie de l'état (`Snapshot` : pause, sources, sessions par début, demandes par apparition). L'ordre de priorité et les textes d'affichage sont des conclusions calculées plus loin (S10).

Le journal note l'ouverture, les changements d'état et la fermeture des sessions, l'ouverture et le sort de chaque demande (décision et qui l'a prise, délai, retrait), la santé des sources. Jamais le texte d'une demande : une commande peut contenir un secret.

#### Source factice

`internal/sources/fake` est une source pilotée par les tests : elle publie ce que le test lui dit, note les décisions et les retours de main, peut faire échouer ou retenir une décision et simuler un arrêt. Les tests du cœur font vivre avec elle sessions et demandes de bout en bout.

### Ressources

Le serveur mesure ce que consomment ses processus, lui-même et l'icône `beacon-menubar`, pour la [page de suivi](interface.md) (onglet Statut, et `resources` dans `/api/etat`). Les agents suivis (Claude Code, opencode) ne sont pas mesurés : ce ne sont pas ses processus.

- Toutes les 10 s, un seul appel `ps -o pid=,time=,rss= -p <serveur>,<icône>` relève le temps processeur cumulé et la mémoire résidente (même code sous macOS, où le temps s'écrit `821:03.66`, et sous Linux, `1-02:03:04`). `ps` sort avec le code 1 quand aucun pid n'existe : relevé vide, pas une erreur.
- Les relevés de la dernière fenêtre de 5 min sont gardés en mémoire (31 au plus par processus). Processeur moyen = temps CPU consommé entre le premier et le dernier relevé ÷ temps écoulé (100 % = un cœur) ; il faut deux relevés. Mémoire : dernier relevé, moyenne et pic.
- Une icône relancée (nouveau pid) ou disparue repart de zéro ; un relevé raté garde les précédents et s'affiche sur la page.
- Fenêtre et pas sont fixes (pas de clé de configuration). Les relevés ne tournent que si la page de suivi est ouverte (`web.port` non nul).

## Service macOS

`./dev.sh install` installe le serveur en LaunchAgent `tech.wittner.agent-beacon` :

- le programme est copié dans `~/Library/Application Support/agent-beacon/agent-beacon` (`./dev.sh clean` ne casse pas le service) ; l'icône `beacon-menubar` à côté, lancée par le serveur ;
- lancé à l'ouverture de session, dans la session de l'utilisateur (accès au trousseau, à la barre des menus) ; relancé 30 s après un arrêt anormal (`KeepAlive` sur échec) ;
- la configuration est vérifiée avant l'installation (refusée, elle ferait redémarrer le service en boucle), et l'installation refuse de continuer si un serveur lancé à la main tient le verrou ;
- relancer `./dev.sh install` met à jour le programme ; il affiche l'état des hooks de Claude Code, qu'il ne pose pas lui-même : `./dev.sh hooks install` ([docs/sources.md](sources.md#installer-les-hooks)) ;
- l'ancien service `tech.wittner.agent-beacon.host` (beacon-host), s'il est encore là, est arrêté et retiré (plist et binaire) ; son cache et son journal restent.

| Commande | Effet |
| --- | --- |
| `./dev.sh status` | État du service, fin du journal, plantages éventuels |
| `./dev.sh logs` | Suit le journal |
| `./dev.sh restart` | Vérifie `config.json` puis relance le service |
| `./dev.sh uninstall` | Retire les hooks de Claude Code de `~/.claude/settings.json`, puis arrête et retire le service ; journal et `config.json` restent |

## Version

`./dev.sh` injecte `git describe --tags --always --dirty` dans le programme (`-X main.version=…`) : première ligne du journal, `agent-beacon version`. Un programme compilé sans `dev.sh` dit `dev`.
