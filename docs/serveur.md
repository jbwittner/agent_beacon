# Le serveur

`agent-beacon` est le programme du poste (Go, sans cgo, sous [`server/`](../server/)). À terme, il reçoit les événements de Claude Code et d'opencode, tient les sessions et les demandes de permission, calcule ce que chaque afficheur doit montrer et le pousse aux écrans par USB série et à l'interface web. Pour l'instant, c'est son **socle** et son **cœur** : il démarre, lit sa configuration, prend son verrou, ouvre son journal, vérifie les outils suivis, lance le cœur et ses sources, [Claude Code](sources.md#claude-code) (hooks relayés par `beacon-hook`) et [opencode](sources.md#opencode) (service local), les [quotas](sources.md#quotas-claude-et-copilot) de Claude et de Copilot, la [page de suivi](interface.md), qui sait agir, et l'[icône de barre des menus](interface.md#icône-de-barre-des-menus), puis attend l'arrêt.

Ce document décrit chaque module au fur et à mesure qu'il est écrit.

## Commandes

| Commande | Effet |
| --- | --- |
| `agent-beacon` (ou `agent-beacon serve`) | Lance le serveur ; Ctrl-C ou SIGTERM l'arrête. `-config <fichier>` pour un autre fichier de configuration. `-demo` ajoute la [source de démonstration](interface.md#démonstration). |
| `agent-beacon check` | Vérifie la configuration (fichier lu, valeurs effectives) et les outils suivis, puis s'arrête. Ne prend pas le verrou : utilisable pendant que le service tourne. Configuration refusée : code de sortie 1. |
| `agent-beacon devices` | Liste les ports série USB avec le VID/PID et le modèle probable, puis les [simulateurs d'afficheur](afficheurs/commun.md#simulateur-console) en marche (port `pty`), **sans ouvrir aucun port**. |
| `agent-beacon scenario [-port /dev/cu.… \| -sim nom] [-pause 3s] <fichier>` | Rejoue un [scénario](afficheurs/commun.md#scénarios) vers un afficheur, à la place du serveur : le seul simulateur en marche par défaut, un autre par `-sim`, une carte par `-port`. Rien écrit avant un `hello` valide ; le port pris en exclusivité (tenu par le serveur : « Libérer » l'écran dans la page). |
| `agent-beacon decide [-m message] <demande> <allow|deny>` | Décide une demande du serveur en marche (adresse et jeton lus dans `acces.json`), depuis un terminal ou un script (la page a ses boutons) : `allow` (une fois) ou `deny`, `-m` joint un message au refus. Erreur (demande inconnue, question, pause…) : code de sortie 1. |
| `agent-beacon dismiss <notification>` | Acquitte une notification du serveur en marche (jeton local) : une fin disparaît, une permission ou une question n'est plus montrée aux afficheurs mais reste en attente. Inconnue : code de sortie 1. |
| `agent-beacon pause on\|off` | Met le serveur en marche en pause (aucune décision acceptée, d'où qu'elle vienne ; la surveillance continue) ou la lève, avec le jeton local, comme la page et l'icône. |
| `agent-beacon afficheur liberer\|reprendre <port>` | Libère un port d'afficheur du serveur en marche (ce qui le tient est fermé, écran relié ou attente du `hello`, et il n'est plus rouvert avant la reprise ou un rebranchement) pour qu'esptool puisse flasher, puis le lui rend ; `/dev/tty.X` vaut `/dev/cu.X`. C'est ce que fait `./dev.sh flash`. Code de sortie **3** quand aucun serveur ne répond (pas d'`acces.json`, ou rien n'écoute à son adresse), comme pour `decide`, `dismiss` et `pause` ; 1 pour toute autre erreur. |
| `agent-beacon afficheur attendu <modèle> <version>` | Note la version du firmware que `./dev.sh firmware` vient de compiler pour ce modèle (`round-s3`, `crowpanel-p4`), dans `firmwares-compiles.json` du cache ; sans serveur en marche. Voir [Firmware attendu](#firmware-attendu). |
| `agent-beacon hooks [-hook chemin]` | Affiche le bloc `hooks` de `settings.json` qui branche Claude Code sur le serveur (`beacon-hook` à côté de ce programme par défaut), pour un essai dans un projet. |
| `agent-beacon hooks install\|uninstall\|status [-hook chemin] [-settings fichier]` | Pose, retire ou vérifie ces hooks dans `~/.claude/settings.json` (ou `$CLAUDE_CONFIG_DIR`, ou `-settings`) : autres hooks et réglages intacts, aucun doublon, sauvegarde dans le cache avant chaque écriture ([docs/sources.md](sources.md#installer-les-hooks)). |
| `agent-beacon version` | Version du dépôt à la compilation (`git describe`). |

`./dev.sh run`, `check`, `devices`, `decide`, `dismiss`, `pause` et `scenario` compilent puis lancent ces commandes ; `./dev.sh sim` compile et lance le simulateur console ; `./dev.sh hooks` (avec `install`, `uninstall`, `status`) utilise le programme du service s'il est installé ; `./dev.sh install` installe le service (plus bas), `./dev.sh uninstall` retire aussi les hooks.

## Démarrage

```mermaid
flowchart TD
    A["Lecture de config.json<br/>refusé : arrêt, code 1"] --> B["Verrou agent-beacon.lock<br/>déjà pris : arrêt, code 1"]
    B --> C["Ouverture du journal plafonné"]
    C --> D["Lignes de démarrage :<br/>version, configuration, journal"]
    D --> E["Vérification des outils<br/>une ligne par outil, jamais bloquante"]
    E --> E2["État des hooks de Claude Code<br/>dans settings.json, journalisé"]
    E2 --> Q["Quotas : historique relu,<br/>une ligne par fournisseur<br/>(identifiants présents ou non, sans les lire)"]
    Q --> G["Port de la page sur 127.0.0.1<br/>pris : journalisé, non bloquant,<br/>source Claude Code en erreur"]
    G --> J["acces.json : adresse et jeton<br/>(seulement si le port est à nous)"]
    J --> F["Lancement du cœur et de ses sources<br/>et des planificateurs de quotas activés"]
    F --> K["Page de suivi et point d'écoute des hooks"]
    K --> I["Icône beacon-menubar (macOS)<br/>absente : journalisé, non bloquant"]
    I --> H["Attente de Ctrl-C / SIGTERM<br/>puis arrêt des sources, des quotas, de la page et de l'icône,<br/>acces.json retiré"]
```

## Fichiers

Tous les dossiers portent le nom `agent-beacon` (module `paths`). La variable `AGENT_BEACON_HOME` (chemin absolu) les remplace par `<home>/config`, `<home>/cache` et `<home>/logs` : c'est ainsi que `./dev.sh e2e claude` et `./dev.sh e2e opencode` font tourner un serveur de test à côté du service, sans rien partager (verrou, fichier d'accès, journal).

| Quoi | macOS | Ailleurs |
| --- | --- | --- |
| Configuration (`config.json`), fiches des écrans (`afficheurs.json`, voir [Fiches des afficheurs](#fiches-des-afficheurs)), programmes du service (`agent-beacon`, `beacon-menubar`, `beacon-hook`) | `~/Library/Application Support/agent-beacon/` | `~/.config/agent-beacon/` |
| Verrou (`agent-beacon.lock`), fichier d'accès (`acces.json` : adresse et jeton local, 0600, [interface](interface.md#sécurité)), sauvegardes de `~/.claude/settings.json` avant chaque pose ou retrait des hooks (`sauvegardes-settings-claude/`, 10 gardées), firmwares compilés sur ce poste (`firmwares-compiles.json`, [Firmware attendu](#firmware-attendu)), état persistant des sources, quotas (`quotas/` : `claude.json` et `copilot.json`, état de chaque planificateur, `historique.jsonl`, 35 jours de mesures ; dossier 0700, fichiers 0600, aucun secret) | `~/Library/Caches/agent-beacon/` | `~/.cache/agent-beacon/` |
| Journal (`agent-beacon.log`, `.1`…) | `~/Library/Logs/agent-beacon/` | `~/.cache/agent-beacon/logs/` |

L'ancien beacon-host (tag `v1.4.0`) utilisait les mêmes dossiers. Ce qu'il a laissé dans le cache (`claude-state.json`, `copilot-state.json`, `history.jsonl`, `beacon-host.lock`) n'est jamais modifié ni supprimé par le serveur : au premier démarrage, l'historique et le dernier état des quotas y sont lus une seule fois et repris (voir [Quotas](#quotas)) ; son journal `beacon-host.log` reste dans le dossier des logs.

## Modules

| Paquet | Rôle |
| --- | --- |
| `cmd/agent-beacon` | Point d'entrée : sous-commandes, ordre du démarrage, arrêt sur signal. |
| `cmd/beacon-hook` | Hook `command` de Claude Code : relaie l'événement au serveur, recopie sa réponse, silencieux sans serveur ([docs/sources.md](sources.md#beacon-hook)). |
| `e2e` | Tests de bout en bout avec le vrai Claude Code piloté dans un terminal virtuel, et avec le vrai service opencode du poste (étiquette `e2e`, `./dev.sh e2e claude` et `./dev.sh e2e opencode`, [docs/sources.md](sources.md#tests-de-bout-en-bout-devsh-e2e)) ; `./dev.sh e2e sim` : le simulateur console relié par pty à un serveur de test avec la démo ([docs/afficheurs/commun.md](afficheurs/commun.md#simulateur-console)). |
| `internal/scenario` | Lecture d'un scénario (`displays/scenarios/*.txt`) et `Player`, qui joue le serveur devant un afficheur : rien avant un `hello`, `seq` renuméroté, battement de 10 s (le `sound` seulement au premier envoi), reprise au `hello` suivant, silence après un `error`, gestes de l'écran affichés ([docs/afficheurs/commun.md](afficheurs/commun.md#scénarios)). |
| `internal/sims` | Simulateurs d'afficheur en marche : fichiers `<nom>.pty` du dossier `simulateurs` du cache, retenus seulement s'ils sont **verrouillés** par leur simulateur et désignent un pty ; rendus comme des ports (`usb.Port.Sim`, `SimFile`), ajoutés au relevé USB ([plus bas](#ports-usb)) ; `Alive` revérifié à l'ouverture du pty, avant de le régler. |
| `internal/access` | Jeton local et fichier d'accès `acces.json` (écriture atomique 0600, lecture refusée si trop ouvert, vérification du jeton en temps constant). |
| `internal/paths` | Dossiers de configuration, de cache et de logs. `AGENT_BEACON_HOME` (chemin absolu) les regroupe dans `<home>/config`, `cache` et `logs` : serveur de test à côté du service. |
| `internal/config` | Lecture et validation de `config.json` ; description de chaque clé (aide, bornes, à chaud ou non), lecture du formulaire de la page, écriture d'un coup avec les seules clés qui diffèrent du défaut ([docs/configuration.md](configuration.md)). |
| `internal/single` | Verrou : un seul serveur par utilisateur. |
| `internal/logfile` | Journal plafonné avec rotation (plafond changeable en marche) ; dernières lignes gardées en mémoire pour l'onglet Journal. |
| `internal/presence` | Vérification des outils au démarrage. |
| `internal/usb` | Liste des ports série USB et de leur VID/PID, sans les ouvrir ; relevé toutes les 10 s pour la page (afficheurs branchés). |
| `internal/displays` | Fiches des afficheurs dans `afficheurs.json` (dossier de configuration) : une fiche par identifiant d'écran (nom, modèle, firmware, rubriques cochées, son coupé, dernière vue), créée au premier `hello`, plus `ports_exclus` (jamais ouverts) et `usb_en_plus` (VID:PID essayés en plus). Écriture d'un coup sous verrou comme `config.Save`, version = empreinte du contenu éditable (`absent` si manquant) : action sur une version périmée = `ErrChanged`. `Reload` adopte une édition à la main valide ; fichier invalide (clé inconnue comprise) = état cassé, toute écriture refusée, fichier jamais réécrit. La version de la page ignore `modele`, `firmware` et `vu` (réécrits à chaque `hello`) : seule une édition à la main la périme. Une rubrique nouvellement proposée par un écran connu (mise à jour du firmware) reste décochée jusqu'à ce qu'on la coche dans la page. `Settings` = rubriques cochées ∩ annoncées ; sons si le `hello` les annonce et que la fiche n'a pas `muet`. `New(id)` : fiche créée par un hello depuis le démarrage et pas encore enregistrée depuis la page (« Nouvel écran », en mémoire seulement). `ReadExpected` / `RecordExpected` : firmwares compilés sur ce poste par modèle ([Firmware attendu](#firmware-attendu)). |
| `internal/serial` | Port série brut d'un écran, sans dépendance ni cgo : `/dev/cu.*` seulement (`OpenPTY` : le pty d'un simulateur), ouvert en exclusivité, DTR et RTS baissés, `HUPCL` retiré, écriture bornée à 2 s plus le temps de passer les octets, fermeture à 2 s (voir [Port série](#port-série)). |
| `internal/link` | Liaisons USB avec les afficheurs : une par port (poignée de main, instantanés, gestes contrôlés, battement, délais, carte figée) et le gestionnaire des ports (candidats, exclusions, libérer / reprendre / réessayer, plusieurs écrans, identifiant en double refusé) — voir [Liaison USB](#liaison-usb). `Status` garde le dernier `hello` de chaque écran (rubriques proposées, aperçu de la page). |
| `internal/pty` | Terminal virtuel en Go pur (`/dev/ptmx`, macOS et Linux), pour piloter Claude Code dans les tests de bout en bout ; `Pair` donne une paire sans programme (faux port série des tests). |
| `internal/core` | Cœur : modèle commun (session, demande, décision, notification, quota), interface des sources, cycle des demandes, file de notifications, détail d'une session à la demande (`SessionDetail`, capacité `Detailer`, `Detail`). |
| `internal/display` | Règles d'affichage : textes français, durées, niveaux de quota, compteur d'agents, libellés ; paquet pur testé en tableaux. |
| `internal/protocol` | Protocole serveur ↔ afficheurs : messages, limites, lecture tolérante, catalogue des rubriques, instantané limité aux rubriques d'une fiche et à la taille maximale d'un écran ([protocol/README.md](../protocol/README.md), voir [Protocole](#protocole)). |
| `internal/sources/fake` | Source factice, pilotée par les tests du cœur. |
| `internal/sources/demo` | Source de démonstration (`-demo`) : scénario inventé joué en boucle, et quotas de test qui passent par tous les niveaux. |
| `internal/sources/claude` | Source Claude Code : hooks reçus sur `POST /hook/claude`, sessions, permissions bloquantes, questions ; transcript lu par morceaux (titre, modèle, branche, origine, contexte, début, plus un résumé borné de l'activité pour le détail de session, rendu par `Detail` sans relecture) ; relevé de `~/.claude/sessions/<pid>.json` toutes les 5 s (amorçage, sessions mortes fermées) ; installation des hooks dans `settings.json` ([docs/sources.md](sources.md#claude-code)). |
| `internal/sources/opencode` | Source opencode : service local lu dans `service.json`, flux SSE filtré, état relu à chaque connexion, sous-agents rattachés à leur racine, décisions `once` / `reject` (jamais `always`), reconnexion ([docs/sources.md](sources.md#opencode)). |
| `internal/quotas` | Quotas Claude (fenêtres 5 h et 7 jours) et Copilot (crédits du mois) : identifiants lus en lecture seule, requêtes, un planificateur par fournisseur (heure murale, 429 respectés, état gardé), historique sur disque, gestionnaire réglable à chaud, historique de test de `-demo` ([plus bas](#quotas), [docs/sources.md](sources.md#quotas-claude-et-copilot)). |
| `internal/web` | Page de suivi avec ses boutons (autoriser, refuser, acquitter, pause, hooks, réglages, fiches et ports des afficheurs, derrière le jeton de la page et l'origine vérifiée), onglets Afficheurs (fiches des écrans, ports et leur sort, aperçus, `/api/instantane?ecran=`), Journal et Réglages, état en JSON (`/api/…`, alerte de quota comprise), routes à jeton local (`/hook/claude`, `/api/decision`, `/api/dismiss`, `/api/pause`, `/api/afficheur`) ([docs/interface.md](interface.md)). |
| `internal/menubar` | Lancement et surveillance de l'icône de barre des menus (lancée ou arrêtée en marche selon `menubar.enabled`) (`beacon-menubar`, compilée à part dans [`menubar/`](../menubar/)). |
| `internal/owl` | Le hibou, mascotte d'Agent Beacon (D83), en SVG net (un `rect` par suite de pixels de même couleur) : servi par la page en `GET /favicon.svg` (favicon et logo de l'en-tête) et versionné dans `docs/hibou.svg` pour le README (`go test ./internal/owl -update` le réécrit). Le dessin est une copie de `displays/common/hibou.txt`, vérifiée par test. |
| `internal/ressources` | Consommation du serveur et de l'icône (processeur, mémoire), moyenne sur 5 min, montrée par la page de suivi. |

### Verrou

Un seul serveur tourne par utilisateur : deux instances (le service et un `./dev.sh run`, par exemple) se disputeraient plus tard les ports série, les hooks et les requêtes de quotas. Le verrou est un `flock` sur `agent-beacon.lock` dans le dossier de cache, libéré par le système à la fin du processus, même après un plantage. Le fichier garde le pid du détenteur, cité dans l'erreur de la seconde instance. Il n'est jamais supprimé : le supprimer laisserait une instance verrouiller un fichier orphelin pendant qu'une autre en crée un nouveau.

### Journal

Le serveur écrit lui-même son journal dans `agent-beacon.log`, et le recopie sur la sortie d'erreur quand elle est un terminal (`./dev.sh run`). Quand une écriture ferait dépasser `logs.max_size_mb`, le fichier courant devient `.1`, `.1` devient `.2`, et ainsi de suite jusqu'à `logs.keep` ; le plus vieux est supprimé. Une ligne n'est jamais coupée entre deux fichiers. Le journal occupe donc au plus (`keep` + 1) × `max_size_mb`.

La sortie brute que launchd redirige (`launchd.log`, même dossier) ne reçoit plus que ce qui échappe au journal : un plantage. `./dev.sh install` la décale en `.1` au-delà de 1 Mo.

Les **300 dernières lignes** sont aussi gardées en mémoire (`logfile.Recent`, à côté du fichier dans le même `io.MultiWriter` : le fichier n'est jamais relu), pour l'onglet [Journal](interface.md#ce-quelle-montre) de la page, qui les reçoit à chaque nouvelle ligne. Une ligne de plus de 2 000 octets y est coupée. `logs.max_size_mb` et `logs.keep` changés depuis les Réglages valent tout de suite : nouveau plafond à la prochaine écriture, anciens fichiers en trop supprimés.

### Vérification des outils

Au démarrage (et dans `check`), une ligne par outil suivi dit s'il est installé et, sinon, que faire. Rien n'est bloquant : la source d'un outil absent reste inactive. Aucune requête réseau, aucun secret lu : seule l'existence d'un chemin compte.

| Outil | Reconnu à |
| --- | --- |
| Claude Code | `$CLAUDE_CONFIG_DIR`, sinon `~/.claude` |
| opencode | `$XDG_STATE_HOME/opencode/service.json`, sinon `~/.local/state/opencode/service.json` (fichier du service d'arrière-plan d'opencode 2.x) |
| Claude Desktop (macOS, facultatif) | `/Applications/Claude.app`, sinon `~/Applications/Claude.app` |
| opencode Desktop (macOS, facultatif) | `/Applications/OpenCode.app`, sinon `~/Applications/OpenCode.app` |

Les apps Desktop sont **facultatives** : leur absence est dite (« absent, facultatif ») sans alarme, le CLI suffit. Chacune partage les données de son CLI : Claude Desktop le dossier `~/.claude`, opencode Desktop le même service local. Les programmes en ligne de commande (`claude`, `opencode`) ne sont pas cherchés dans le `PATH` : sous launchd, le service n'a que `/usr/bin:/bin:/usr/sbin:/sbin`, et ces programmes s'installent ailleurs (Homebrew, nix, `~/.local/bin`…) ; le verdict serait faux.

Suivent une ligne par fournisseur de [quotas](#quotas) : « quotas Claude : identifiants présents (trousseau macOS (« Claude Code-credentials »)) », « quotas Copilot : identifiants absents (fichier …/auth.json) » (facultatif), « quotas Claude : désactivés (quotas.claude.enabled = false) », ou « identifiants illisibles (…) » (à revoir). Le secret n'est pas lu (`security` sans `-w`, entrée `github-copilot` cherchée sans être décodée), rien n'est demandé, et rien du tout n'est consulté pour un fournisseur désactivé. Ces lignes vont au journal seulement (figées au démarrage, elles contrediraient l'onglet Statut après un changement à chaud : les lignes des planificateurs y suivent l'état) ; `-demo` n'en a pas (aucun mesureur).

### Ports USB

`devices` lit le registre IOKit avec `ioreg` (fourni avec macOS) : chaque port `/dev/cu.*` est rattaché à l'appareil USB qui le porte, avec son VID/PID et son nom. Aucun port n'est ouvert : ouvrir un port peut redémarrer une carte, et un moniteur série ou un flashage en cours ne doit pas être dérangé. Les VID/PID connus viennent des essais :

| VID:PID | Modèle probable |
| --- | --- |
| `303A:1001` | écran rond ESP32-S3 (USB natif d'Espressif : toute carte ESP32-S3 a le même) |
| `1A86:7522` | CrowPanel 10.1" ESP32-P4 (pont WCH CH340K, courant sur d'autres montages) |

Le VID/PID ne prouve donc pas le modèle : seul le `hello` de l'afficheur le fera, une fois la liaison écrite (étape 4).

Pendant que le serveur tourne (page ouverte), `usb.Watcher` relit cette liste toutes les 10 s et fait renvoyer la page quand elle change : l'onglet Afficheurs et la ligne « Afficheur » du Statut disent si un modèle probable est branché, ou pourquoi aucun ne l'est. Toujours sans ouvrir de port.

**Simulateurs.** Le relevé ajoute aux ports USB les simulateurs d'afficheur en marche (`internal/sims`, [docs/afficheurs/commun.md](afficheurs/commun.md#simulateur-console)) : chaque simulateur déclare le côté esclave de son pty dans `<cache>/simulateurs/<nom>.pty` et garde ce fichier verrouillé (`flock`) tant qu'il tourne. Seuls les fichiers verrouillés comptent (le pty d'un simulateur arrêté a pu passer à un vrai terminal), le chemin doit être un pty (`/dev/ttysNNN` sous macOS, `/dev/pts/N` sous Linux) et un périphérique caractère, et le fichier lui-même n'est jamais suivi s'il est un lien. Ces ports n'ont pas de VID/PID (`usb.Port.Sim` = nom du simulateur, VID:PID montré « pty », modèle probable « simulateur »). Le relevé USB en erreur reste une erreur (les liaisons gardent leurs ports) ; sur un système dont les ports USB ne sont pas lus (Linux, `usb.ErrUnsupported`), seuls les simulateurs sont relevés. Le dossier vit dans le cache : avec `AGENT_BEACON_HOME`, un serveur de test ne voit que les simulateurs lancés avec la même variable.

### Port série

`internal/serial` ouvre le port USB d'un écran en Go pur, sans dépendance ni cgo (appels `termios` / `ioctl` du paquet `syscall`, macOS et Linux ; ailleurs, `Open` renvoie une erreur). La liaison avec les écrans s'en sert ; rien n'y est écrit avant un `hello` valide (règle de la liaison, pas du port).

- **Seulement `/dev/cu.*`** sous macOS : un autre chemin (dont le jumeau `/dev/tty.*`, qui attend la porteuse) est refusé sans être ouvert. `OpenPTY` ouvre, avec les mêmes réglages, le côté esclave du pty d'un simulateur (`IsPTY` : `/dev/ttysNNN`, `/dev/pts/N`, rien d'autre) ; sa fonction `alive` (pour la liaison et `scenario` : `sims.Alive`) est appelée une fois le pty tenu, avant tout réglage, et son erreur le referme intact (le simulateur a pu s'arrêter depuis le relevé, et son pty passer à un vrai terminal).
- **Ouverture** non bloquante et **exclusive** (`flock` `LOCK_EX|LOCK_NB` puis `TIOCEXCL` : esptool, `idf.py monitor` ou un second serveur échouent franchement ; un port déjà tenu donne `ErrBusy`, « port occupé (flashage ?) », montré dans l'état « ouverture impossible, nouvel essai à … »), puis **DTR et RTS baissés** aussitôt (`TIOCMBIC` : les lever redémarre les cartes ou les met en téléchargement), puis mode brut 8N1 à 115 200 bauds, sans contrôle de flux (ni RTS/CTS, ni DTR/DSR sous macOS : `CDTR_IFLOW`, `CDSR_OFLOW`), lignes locales, **`HUPCL` retiré** pour que la fermeture ne relève pas DTR et RTS. Un port sans lignes de contrôle (pseudo-terminal des tests : `ENOTTY`) est ouvert sans régler DTR et RTS ; un pilote qui refuse le réglage (`EINVAL`, `ENODEV`) aussi, mais le port le signale (`LinesUnset`) et la liaison journalise « lignes de contrôle non réglées » ; toute autre erreur refuse le port. Limite connue : sous macOS, `open()` lève brièvement DTR et RTS avant qu'on puisse les baisser (comme en `v1.4.0`, sans redémarrer l'USB natif du rond ; le pont CH340 du CrowPanel sera vérifié sur la carte).
- **Lecture** bloquante, dans une goroutine, débloquée par la fermeture.
- **Écriture** : chaque `Write` de n octets a `WriteTimeoutFor(n)` pour passer, 2 s plus n × 10 bits à 115 200 bauds (64 Kio : près de 7,7 s, le temps de traverser le pont CH340 du CrowPanel ; `os.ErrDeadlineExceeded` sinon : carte figée qui ne lit plus) ; un délai posé par `SetWriteDeadline` le remplace, le temps zéro rend celui par défaut.
- **Fermeture** : exclusivité levée (`TIOCNXCL` : le simulateur garde son côté du pty ouvert, et sous Linux le port resterait fermé à toute réouverture ; macOS n'applique pas `TIOCEXCL` à un pty, `flock` y suffit), fin d'envoi attendue (`TIOCDRAIN`, `tcdrain` sous Linux) puis descripteur fermé, l'un et l'autre dans une goroutine, abandonnée après 2 s avec une erreur. **Jamais de vidage de la file de sortie ni de fermeture avec des octets en attente** : le pilote du pont CH340K du CrowPanel (macOS) reste alors coincé jusqu'au rebranchement, plus rien ne passe dans aucun sens (reproduit à coup sûr sur la carte en S23 en fermant pendant une écriture, vidage ou non ; corrigé par l'attente de fin d'envoi : 10 libérations en plein envoi sans gel). Sans contrôle de flux, la file part au débit de la ligne même si la carte ne lit plus ; une écriture coupée laisse une ligne incomplète que la carte jette ; un second `Close` rend la même erreur.

Les tests ouvrent le côté esclave d'un pseudo-terminal (`pty.Pair`), jamais un vrai port.

### Fiches des afficheurs

`afficheurs.json`, dans le dossier de configuration à côté de `config.json` (`<home>/config` avec `AGENT_BEACON_HOME`), géré par `internal/displays` :

```json
{
  "ecrans": {
    "rond-3c84a1f0": {
      "nom": "Rond du bureau",
      "modele": "round-s3",
      "firmware": "2.0.0",
      "rubriques": { "quotas": true, "agents": true, "notifications": true, "session_details": true },
      "muet": true,
      "vu": "2026-12-09T15:40:00+01:00"
    }
  },
  "ports_exclus": ["/dev/cu.usbmodem2101"],
  "usb_en_plus": ["10C4:EA60"]
}
```

- Une fiche par identifiant d'écran (annoncé dans son `hello`), **créée au premier `hello`** : nom = modèle et 4 derniers caractères de l'identifiant (caractères de contrôle retirés, coupé à 64), toutes les rubriques proposées cochées (`session_details` compris). `modele`, `firmware` et `vu` sont réécrits à chaque `hello` ; `nom`, `rubriques` et `muet` seulement depuis l'onglet Afficheurs ([docs/interface.md](interface.md#onglet-afficheurs)) ou à la main.
- `muet` (absent = faux) : son coupé pour cet écran (case « Son » de la page) ; sa liaison n'envoie plus de `sound`, rien d'autre ne change ; écrit seulement quand il est vrai. Le CrowPanel et le rond avertissent encore à l'œil (bord pulsé jusqu'au toucher, notification plein écran). Une notification apparue pendant la coupure ne sonne pas quand on rend le son.
- `ports_exclus` : ports jamais ouverts (« Ne jamais ouvrir » / « Autoriser » dans la page) ; `usb_en_plus` : VID:PID ouverts en plus des deux connus (« Essayer ce port »).
- Écrit d'un coup (temporaire puis renommage, droits et lien symbolique gardés, comme `config.json`), sous verrou, après avoir relu le fichier ; relu toutes les 10 s avec le relevé des ports : une édition à la main valide est adoptée. La page détient une **version** (empreinte du contenu modifiable à la main, `modele`/`firmware`/`vu` exclus) : une action sur une version périmée (édition à la main, ou nouvel écran dont le premier hello a créé la fiche) répond 409, rien n'est écrasé.
- Fichier absent : aucune fiche, aucune exclusion. Fichier **invalide** (vide ou fait seulement d'espaces — un fichier tronqué ne doit pas lever une exclusion —, JSON, clé inconnue, identifiant, rubrique ou VID:PID faux, nom de plus de 64 caractères ou avec un caractère de contrôle) : une ligne de journal, aucun port ouvert et les liaisons fermées, actions de la page refusées ; corrigé, tout reprend dans les 10 s.

### Liaison USB

`internal/link` relie le serveur aux afficheurs branchés en USB série ; le transport s'appuie sur [Port série](#port-série), les messages sur [Protocole](#protocole). Le `Manager` tient une liaison par port, chacune dans sa goroutine : une carte figée ne bloque ni le serveur, ni la page, ni les autres écrans.

**Ports candidats.** À chaque relevé (`Manager.Ports`, appelé par `usb.Watcher` à chaque changement et toutes les 10 s), `afficheurs.json` est relu (`Store.Reload` : une édition à la main valide est adoptée — exclusion, nom, rubriques —, un fichier invalide ferme tout). Un port est ouvert seulement s'il est un `/dev/cu.*` d'un VID:PID connu (`303A:1001`, `1A86:7522`) ou de `usb_en_plus`, ou le pty d'un simulateur en marche (ouvert par `serial.OpenPTY`), absent de `ports_exclus` (le jumeau `/dev/tty.X` exclu à la main exclut aussi `/dev/cu.X`), avec `afficheurs.json` valide et l'affichage activé (`SetEnabled`, clé `displays.enabled`). Sinon il n'est **jamais ouvert** (et sa liaison est fermée s'il en avait une). Quand le refus est levé (affichage réactivé, fichier corrigé, exclusion retirée), un port bloqué ou en attente remontre son état d'avant (« aucun afficheur (pas de hello) », « libéré », « figé, nouvel essai à … ») et donc son bouton dans la page, sans être rouvert. Relevé USB en erreur (`ioreg` illisible) ou pas encore fait : `Manager.Reload` relit seulement `afficheurs.json` ; les ports, leurs liaisons et leurs blocages restent (une liste vide fermerait tout et oublierait un écran libéré pour être flashé). Chaque changement d'état d'un port appelle `Manager.OnChange` (depuis `Run`, hors verrou) : la page et l'icône sont prévenues aussitôt.

**Une liaison** :

```mermaid
stateDiagram-v2
    [*] --> ouverture : candidat
    ouverture --> attente : port ouvert (lecture seule)
    ouverture --> bloquée : 5 s sans retour du pilote
    bloquée --> attente : port enfin ouvert
    bloquée --> [*] : débranché (rebrancher la carte)
    attente --> relié : hello valide
    attente --> aucun_hello : 45 s sans hello
    attente --> refusé : protocole différent / id déjà relié (error envoyé)
    relié --> relié : changement du cœur, battement 10 s, decision, dismiss, focus, nouveau hello (seq 1)
    relié --> perdu : 30 s sans message valide, lecture en erreur
    relié --> figé : écriture bloquée (2 s + temps de la ligne)
    relié --> libéré : Release, ReleasePort
    attente --> libéré : ReleasePort
    aucun_hello --> [*] : rouvert au rebranchement ou Retry
    refusé --> [*] : rouvert au rebranchement ou Retry
    perdu --> [*] : rouvert au relevé suivant s'il est encore là
    figé --> [*] : nouvel essai après 30 s
    libéré --> [*] : Resume, ResumePort ou rebranchement
```

- **Ouverture** : un port candidat est « ouverture du port » jusqu'au retour de l'ouverture, puis « attente du hello ». Une ouverture qui ne rend pas la main en 5 s (`OpenStuckAfter`) est montrée « ouverture bloquée » avec la consigne « débrancher et rebrancher la carte », et le journal le dit : un pilote USB-série coincé ne se débloque qu'au rebranchement (vu avec le CH340K du CrowPanel sous macOS, plus rien ne passait dans aucun sens et l'ouverture attendait indéfiniment).
- **Rien n'est écrit avant un `hello` valide** : la liaison lit seulement ; les lignes de plus de 1 Kio et les messages d'un type inconnu sont ignorés.
- **Journal de la carte** (`journal.go`) : ce que la carte écrit hors protocole, avant comme après le `hello` (lignes `# …` de son firmware, dont `# pret (…, redemarrage : plantage)` au démarrage avec la cause du dernier redémarrage, journal de démarrage de la puce, texte d'un plantage), va dans le journal du serveur : `afficheur <port> : carte : <texte>`, sans le `#`, caractères de contrôle et séquences d'échappement retirés, coupé à 200 caractères ; au plus 60 lignes par minute, le surplus compté puis signalé d'une ligne (« N lignes de journal sautées ») à la minute suivante. Un `hello` isolé précédé d'une ligne `pret` dit que la carte a redémarré, et pourquoi, sans moniteur série. Un `hello` à l'`id` invalide est ignoré comme tout message invalide.
- `hello` accepté : fiche enregistrée (`Store.Hello` : créée au premier, modèle, firmware et dernière vue mis à jour), réglages tirés de la fiche (`Store.Settings`), `protocol.Stream` neuf, instantané `seq` 1 aussitôt (rien ne sonne), puis à chaque changement du cœur et toutes les 10 s. Un nouveau `hello` recommence la liaison. Deux ports qui annoncent le même `id` : le second reçoit `error` (« Identifiant déjà relié par un autre port : … ») et est fermé ; si la liaison qui tient l'`id` est déjà en fermeture (écran passé d'un port à l'autre, carte figée rouverte), le `hello` est seulement ignoré et le suivant relie.
- **Qui peut décider** : une `decision` n'est transmise au cœur que si l'écran a annoncé `can_reply`, reçoit la rubrique `requests`, et que la demande figurait avec cette réponse dans le **dernier instantané envoyé à cet écran** ; sinon `result` refusé (« Cet écran ne peut pas répondre à cette demande »), rien n'est décidé. Le cœur applique ensuite ses propres règles (pause, première décision gagne) ; l'origine dans le journal est « afficheur <nom> ». La décision s'exécute hors de la boucle de la liaison (qui continue de lire et de battre) ; l'instantané qu'elle provoque part après le `result`. Un `dismiss` n'est accepté que pour une notification du dernier instantané (« Cette notification n'est pas sur cet écran » sinon).
- `Settings(id)` (fiche modifiée dans la page) : nom, rubriques et son relus, instantané aussitôt, `seq` continue (`Stream.SetSettings`).
- **Focus** (S35, D82) : un message `focus` (après le `hello`, rubrique `session_focus` envoyée, `Manager.Detail` branché sur `core.Detail`) pose la session ouverte par l'écran ; un instantané part aussitôt avec « chargement… ». Le détail est calculé **hors de la boucle** de la liaison (un calcul à la fois, 1 s au plus, `FocusTimeout`), relancé à chaque changement du cœur et toutes les 2 s (`FocusEvery`) tant que le focus est posé ; un résultat d'un focus passé est jeté. Un instantané part avec le **dernier détail connu** sans jamais l'attendre ; un détail qui change n'en fait partir un de plus qu'au plus toutes les 2 s (le premier détail d'un nouveau focus part tout de suite), un détail inchangé aucun, et rien pendant qu'une décision de l'écran attend son `result` (l'instantané suit le result) ; un instantané parti pour une autre raison porte déjà le dernier détail. Focus oublié au `focus` vide (toujours accepté), quand la rubrique est décochée dans la fiche, à chaque `hello` (l'écran le renvoie) et à la perte de liaison.
- **Délais** (horloge `Manager.Now`, vérifiés chaque seconde) : `hello` 45 s (le firmware recommence ses `hello` dès 12 s sans message du serveur), battement 10 s, perte 30 s ; écriture : 2 s plus le temps de passer la ligne à 115 200 bauds (`serial.WriteTimeoutFor`, horloge réelle, délai du port) ; fermeture du port bornée à 2 s par `internal/serial` ; une fermeture demandée (arrêt du serveur, débranchement, Libérer) coupe aussitôt une écriture bloquée, et une liaison dont la fermeture est demandée avant l'ouverture n'ouvre pas son port ; ouverture impossible ou carte figée : nouvel essai après 30 s.
- `Release(id)` ferme la liaison et garde le port fermé jusqu'à `Resume(id)` ou un rebranchement (flasher sans arrêter le serveur) ; `ReleasePort(port)` fait de même par le nom du port (ou son jumeau `/dev/tty.X`), que le port tienne un écran relié, attende son `hello` ou soit seulement vu, raison « libéré pour flasher » (`ReasonFlash`), et `ResumePort(port)` le rouvre (même si la liaison libérée se ferme encore : sa fin ne rebloque pas le port) (`ErrUnknownPort` : port absent du relevé ; `ErrNotReleased` : pas libéré, par exemple rebranché pendant le flash, ce qui a déjà levé le blocage) ; `Retry(port)` lève un refus, une absence de `hello` ou une attente.
- `Status()` : par port du dernier relevé, l'état en français (« relié », « attente du hello », « aucun afficheur (pas de hello) », « refusé (protocole) », « refusé (identifiant déjà relié) », « libéré », « exclu », « figé, nouvel essai à 10:42:30 », « ouverture impossible, nouvel essai à … », « perdu, rouvert à la prochaine détection », « inconnu (pas un afficheur connu) », « désactivé (displays.enabled) », « afficheurs.json à corriger »), depuis quand, la raison, l'écran (id, nom, modèle, firmware), la taille du dernier instantané, le maximum et le nombre d'éléments retirés, et `Expected` : le firmware attendu quand l'écran en tourne un autre ([Firmware attendu](#firmware-attendu)).

Les tests relient la liaison à un faux écran par `net.Pipe`, avec un ouvreur factice qui compte ses appels (un port exclu, inconnu ou `/dev/tty.*` n'est jamais ouvert), une horloge factice et le vrai cœur avec la source factice.

### Firmware attendu

Une carte restée sur un ancien firmware fait chercher longtemps un bug qui n'existe pas (décision [D54](decisions.md#liaison-et-protocole), reprise de v1.4.0, fonction F45). `./dev.sh firmware <écran>` (et donc `./dev.sh flash`) note, une fois la compilation réussie, la version qu'il vient de compiler pour ce modèle : `agent-beacon afficheur attendu <modèle> <version>` écrit `firmwares-compiles.json` dans le cache (écriture atomique, 0600, modèle au format des identifiants d'écran, version de 1 à 64 caractères imprimables) :

```json
{
  "round-s3": "v1.4.0-106-gd82adcb",
  "crowpanel-p4": "v1.4.0-100-gfefbb88"
}
```

Le serveur relit ce fichier à chaque comparaison (`link.Manager.Expected`) : pas besoin de réinstaller le service après un flash. Un écran relié dont le `hello` annonce une autre version que celle de son modèle est signalé, jamais bloqué :

- dans le journal, au `hello` : `afficheur <port> : attention : <nom> tourne le firmware <annoncé>, celui compilé sur ce poste est <attendu> (./dev.sh flash <modèle>)` ;
- sur sa carte de l'onglet Afficheurs, en orange, avec la commande pour reflasher ([interface](interface.md#onglet-afficheurs)) ;
- `link.Status.Expected`, calculé à chaque `Status()` : l'avertissement apparaît dès qu'un firmware plus récent est compilé, et disparaît quand la carte reflashée l'annonce (vérifié sur le rond en S28).

Pas de comparaison pour un simulateur, pour un modèle jamais compilé sur ce poste, ni avec un fichier absent ou illisible. La version est le `git describe` du dépôt au moment de la compilation : deux compilations sur un même arbre modifié (`…-dirty`) ont la même version, l'écart entre elles n'est pas vu (v1.4.0 comparait l'empreinte de l'ELF, que les simulateurs n'ont pas).

### Cœur

Le cœur (`internal/core`) tient les sessions d'agents et les demandes qui attendent l'utilisateur, et route les décisions des afficheurs vers l'outil concerné. Il ne connaît **aucun outil** : tout passe par des **sources** (Claude Code, opencode, à l'étape 2), qui traduisent leur outil en notions communes.

| Notion | Contenu |
| --- | --- |
| Session | identifiant, source, outil (pour le logo), origine (« Terminal », « Desktop »…), fournisseur du modèle, autonome (personne devant : `claude -p`, SDK), interrompue (dernier tour arrêté sans finir), projet, titre, modèle, branche, état (`running`, `waiting`, `done`, `failed`), tokens de contexte, taille de la fenêtre de contexte quand l'outil la donne (opencode ; sinon la table `context.windows` de la config), début, dernière activité dans l'outil (donnée par la source, zéro si inconnue), dernier changement vu par le cœur. Une session fermée disparaît. |
| Demande | identifiant, session, sorte (`permission` ou `question`), texte principal (commande exacte ou question), description, réponses possibles, apparition, échéance, décision en cours. |
| Décision | demande visée, réponse (`allow_once` ou `deny`, rien d'autre), message joint à un refus (1 000 caractères au plus), qui décide. |
| Source | nom, capacités (`reply_permission` : sait exécuter une décision), santé (`starting`, `ok`, `error` avec sa raison, `stopped`). |
| Notification | identifiant, numéro croissant, sorte (`permission`, `question`, `failed`, `done`), session, demande (pour les deux premières), apparition, acquittée ([plus bas](#notifications)). |
| Quota | fournisseur, statut (`ok`, `token_expired`, `auth_refused`, `no_credentials`, `keychain_denied`, `unavailable`, `disabled`), fenêtres (5 h, 7 jours, mois : fraction consommée, réinitialisation, compteur), moment de la mesure, prochaine mesure, seuil « périmé » (`stale_after_s`, tiré de `quotas.stale_min`), données de test. Tenus par le cœur, un par fournisseur (`SetQuota`, `ClearQuota`), dans l'état (`quotas`) : publiés par les [planificateurs de quotas](#quotas), ou les données de test de `-demo`. |

Les identifiants sont préfixés par le nom de la source (`claude-code/abc`) : deux outils ne peuvent pas se marcher dessus. Les textes, niveaux et priorités montrés sont calculés à part, par les [règles d'affichage](#règles-daffichage).

#### Sources

Une source démarre et s'arrête avec le serveur, publie l'état complet de chaque session à chaque changement, ouvre et retire ses demandes, signale sa santé, exécute les décisions qu'on lui confie et rend la main sans décision quand le cœur le lui demande. Le contrat complet est en tête de [`source.go`](../server/internal/core/source.go).

- Un outil absent ou arrêté n'arrête pas la source : elle passe en `error` avec sa raison et réessaie.
- Si la source s'arrête quand même (erreur, panique), le cœur oublie ses sessions et ses demandes, la marque en `error` et la relance après 1 s, puis 2, 4… jusqu'à 1 min. À chaque lancement, la source republie tout ce qu'elle suit. Ce que publierait encore un lancement terminé est ignoré.
- Une publication invalide est refusée (identifiant vide ou déjà pris, sorte ou état inconnu, texte vide, demande d'une session non publiée) : la source rend alors la main à son outil sans décision.
- Une source peut être **désactivée** et réactivée en marche (`SetEnabled`, utilisé pour `opencode.enabled`) : son lancement en cours est arrêté (sessions et demandes oubliées, aucune décision), elle n'est plus relancée et reste dans la liste, `stopped` avec sa raison (« désactivée (opencode.enabled = false) ») ; réactivée, elle repart tout de suite. Une source désactivée dès le démarrage n'est jamais lancée.
- Le délai des demandes (`SetTimeout`) et les sortes de notifications désactivées (`SetDisabledNotices`) se changent aussi en marche (Réglages) ; une demande déjà ouverte garde son délai.
- **Détail d'une session** (S34) : une source qui l'annonce (`Capabilities.Detail`) implémente `Detailer` ; `core.Detail(ctx, "<source>/<id>")` route l'appel vers elle hors du verrou du cœur, comme une décision. Le cœur ne garde rien : session inconnue ou fermée → `ErrUnknownSession`, source sans détail → `ErrNoDetail`. Appelé seulement quand une vue a ouvert la session.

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

Les afficheurs s'abonnent aux changements (`Subscribe`) et relisent une copie de l'état (`Snapshot` : pause, sources, sessions par début, demandes par apparition, notifications par priorité). Les textes d'affichage sont calculés par les [règles d'affichage](#règles-daffichage).

Le journal note l'ouverture, les changements d'état et la fermeture des sessions, l'ouverture et le sort de chaque demande (décision et qui l'a prise, délai, retrait), la santé des sources. Jamais le texte d'une demande : une commande peut contenir un secret.

#### Notifications

La **file de notifications vit dans le cœur** (et non plus sur la carte, comme avec l'ancien rond) : elle survit à un message perdu, au redémarrage d'un afficheur, et un acquittement fait sur un afficheur disparaît partout. Le cœur la tient sous le même verrou que les sessions et les demandes, ce qui lui fait voir chaque changement d'état, même rapide (un abonné aux instantanés regroupés pourrait manquer un `running` → `done` → `running`).

| Sorte | Apparaît | Disparaît |
| --- | --- | --- |
| `permission`, `question` | une par demande ouverte, du **même identifiant** que la demande (`claude-code/r3`), à son apparition | avec la demande (décision, délai, réponse ailleurs, session fermée, source arrêtée) |
| `failed` | une session qui travaillait (`running`) passe en `failed` | la session reprend (`running`, `waiting`) ou se ferme, acquittement, **12 h**, source arrêtée |
| `done` | une session qui travaillait (`running`) passe en `done`, **sauf** session autonome (`claude -p`, SDK : personne devant l'écran) ou tour interrompu (`interrupted` : arrêté par l'utilisateur ou par l'outil, opencode le dit) | comme `failed` |

- Une seule fin par session : une nouvelle fin remplace la précédente. Une session vue pour la première fois au repos (amorçage, relance d'une source) ne produit rien, ni une fin après une attente (`waiting` → `done` : l'utilisateur était là, il vient de refuser ou d'interrompre).
- **Ordre** (F16) : `permission` > `question` > `failed` > `done`, puis la plus ancienne, puis le numéro. Les afficheurs montrent la première et « +N » pour les autres.
- **Acquitter** (`Dismiss`, F17 ; `./dev.sh dismiss <id>` en attendant les boutons, appui sur un afficheur plus tard) : une fin disparaît ; une permission ou une question n'est **plus montrée aux afficheurs mais reste en attente**, décidable sur la page et dans Claude. Acquitter ne refuse jamais rien.
- **Numéro** (`seq`) : croissant, jamais réutilisé, parti de l'heure Unix pour le rester d'un lancement à l'autre ; un afficheur sonne une fois pour ceux qu'il n'a pas encore vus (F19, détaillé avec le protocole en S11).
- **Sortes désactivables** (F20, [`notifications.*`](configuration.md#notifications--sortes-de-notifications)) : une sorte désactivée n'entre pas dans la file ; les demandes restent ouvertes et décidables.

Le journal note chaque fin (`notification claude-code/<session>#<n> : done`), sa levée et chaque acquittement.

#### Source factice

`internal/sources/fake` est une source pilotée par les tests : elle publie ce que le test lui dit, note les décisions et les retours de main, peut faire échouer ou retenir une décision et simuler un arrêt. Les tests du cœur font vivre avec elle sessions et demandes de bout en bout.

### Règles d'affichage

`internal/display` calcule les **conclusions** que montrent les afficheurs et la page : un seul endroit, testé en tableaux (chaque seuil, chaque règle), repris du `view_model` de l'ancien firmware (`git show v1.4.0:firmware/src/core/view_model.cpp`). Paquet pur : il ne lit que l'instantané du cœur et l'heure qu'on lui passe. Les écrans ne recopient aucune règle : ils placent les textes et choisissent leurs couleurs selon les niveaux.

| Règle | Résultat |
| --- | --- |
| Durées | « 3 j 4 h », « 2 j », « 1 h 05 », « 12 min », « < 1 min » ; arrondi à l'inférieur (on n'annonce jamais un reset plus tard qu'en réalité). Accompagnées de leur valeur en secondes (`reset_in_s`, `age_s`, `next_in_s`, `since_s`) que l'afficheur décompte seul |
| Pourcentages, compteurs | « 62 % » (arrondi au plus proche, sans plafond à 100), « 2 371 / 6 000 » (milliers séparés par une espace) |
| Niveau d'une fenêtre de quota | dans cet ordre : `absent` (donnée manquante, jamais 0 %), `expired` (réinitialisation passée), `stale` (mesure plus vieille que son seuil, `quotas.stale_min`, 20 min par défaut : valeur gardée, grisée), puis sur le pourcentage **arrondi** : `critical` ≥ 95 %, `warning` ≥ 80 %, sinon `normal` (un « 80 % » affiché est toujours `warning`) |
| Fenêtre de quota | légende (« Session 5 h », « 7 jours », « Crédits du mois »), valeur ou « -- », anneau 0 à 100, « reset dans 1 h 30 » / « reset inconnu » / « reset atteint » / « donnée absente » |
| Statut des quotas | message qui remplace les valeurs, propre au fournisseur : « Jeton expiré / Lance claude dans un terminal » (sans mesure ; avec une mesure, `KeepsValues` la garde et `Detail` seul porte « Jeton expiré · lance claude », `Refresh` l'âge : le jeton de Claude expire chaque jour quand seul Claude Desktop travaille), « Accès Copilot refusé / Reconnecte opencode », « Trousseau refusé / Autorise agent-beacon sur le Mac », « Désactivé / Voir Agent Beacon sur le PC »… ; sans mesure : « En attente de données » |
| Bas d'écran des quotas | « Maj : 7 min », « Maj : en cours », et pour une mesure ancienne « il y a 25 min · Maj : 3 min » ou « mesuré il y a 25 min » |
| Alerte de quota | la fenêtre la plus haute au niveau `warning` ou `critical` (une mesure ancienne, absente, à la période finie ou au statut illisible n'alerte pas) : niveau, « Claude · 7 jours : 96 % », données de test ou non. Donnée telle quelle à l'icône (`quota_alert` de `/api/etat`) et à la barre de la page |
| Notifications | titre (« Autorisation demandée », « Question posée », « Échec », « Terminé »), session, outil, « à l'instant » sous une minute puis « depuis 3 min » (ce qui attend) ou « il y a 5 min » (une fin) ; « +N » ; les acquittées à part |
| Compteur d'agents | par fournisseur, les sessions qui **travaillent ou attendent une réponse** (`running`, `waiting`) : Claude Desktop garde un processus par session ouverte, même inactive depuis des heures, qu'on ne compte pas (même choix que l'ancien rond, qui comptait les sessions `busy`). Pastille vide à zéro, « 99+ » au-delà de 99 |
| Sessions, demandes | « Claude · Desktop », « opencode » ; « projet · titre » ; état « Travaille », « Attend une réponse », « Au repos », « En échec » ; « 84 846 tokens · 42 % » ; durée depuis le début |
| Session récente | au repos (`done`, `failed`) depuis moins de 10 min (`RecentRest`), d'après sa dernière activité, sinon sa dernière mise à jour (`Recent`) : `sessions[].recent`, le CrowPanel la liste encore en gris |
| Contexte en % | tokens de contexte ÷ taille de la fenêtre, arrondi au plus proche : la taille donnée par l'outil (opencode) passe avant la table `context.windows` de la config (le plus long préfixe qui commence le nom du modèle) ; aucun token, aucune taille ou un calcul au-dessus de 100 % : pas de pourcentage (-1) |
| Courbe 24 h d'un quota | 20 cases de 72 min finissant maintenant, la plus ancienne d'abord : dans chaque case la dernière mesure de la fenêtre en % arrondi, -1 sans mesure (historique des quotas, `quotas.Manager.Samples`) |
| Heure | secondes depuis minuit à l'heure locale du serveur (`clock_s` des afficheurs : l'écran décompte entre deux instantanés) |

### Quotas

`internal/quotas` mesure les vrais quotas des abonnements ; les points d'accès, ce qui est lu et ce qui ne sort jamais sont dans [docs/sources.md](sources.md#quotas-claude-et-copilot).

| Pièce | Rôle |
| --- | --- |
| Mesureurs (`ClaudeMeter`, `CopilotMeter`, interface `Meter`) | `Measure` (identifiants relus si besoin, requête, lecture), `Present` (identifiants là, sans lire le secret), `Describe` (où ils sont lus). Construire un mesureur ne lit rien. |
| Planificateur (`Poller`) | un par fournisseur, dans sa goroutine : échéance en heure murale vérifiée toutes les 5 s, ±10 %, attente après 429, réessai 1 min sans requête (30 min au moins après un trousseau macOS refusé ou sans réponse, qui redemanderait sinon l'autorisation), échéance bornée à chaque tour à 1,1 × la plus longue attente (horloge reculée) ; publie chaque résultat dans le cœur, garde chaque mesure réussie dans l'historique et son état dans `<cache>/quotas/<fournisseur>.json` (écriture atomique). `Details` : origine des identifiants, intervalle, prochaine mesure, dernier statut, attente après 429, dernier incident. |
| Historique (`History`) | `<cache>/quotas/historique.jsonl`, une ligne par mesure réelle, 35 jours ; ajout en fin de fichier, réécriture complète au plus une fois par jour (quand la plus ancienne ligne a 36 jours, coupée alors à 35) ; relu au démarrage (ligne illisible ou de plus de 64 Kio : sautée, comptée, fichier réécrit ; fichier illisible : journalisé, le serveur tourne sans courbes), `Since` pour les graphes. |
| Gestionnaire (`Manager`) | lancé par `serve` sur la vie du serveur (`Run`) : lance les planificateurs des fournisseurs activés, publie `disabled` (sans fenêtres) pour les autres. `Apply` (onglet Réglages, clés `quotas.*`) : désactivé, le planificateur est arrêté **et attendu** avant de publier `disabled` (aucune publication en retard ne peut l'écraser) ; réactivé, le quota publié est oublié (« en attente de données ») puis le planificateur relancé, état relu ; intervalle et seuil « périmé » passent à chaque planificateur (republication si l'échéance ou le seuil change). `Details` (Claude puis Copilot, désactivés compris avec leur raison) ne bloque jamais sur un arrêt en cours. `Startup` / `StartupLines` : les lignes de démarrage et de `check`. |
| Démo (`Demo`) | avec `-demo`, aucun gestionnaire ni mesureur : un historique de test en mémoire (7 jours de Claude, 30 jours de Copilot, un point toutes les 10 min, jamais écrit), origine « données de test ». |

À l'arrêt, `serve` attend la fin des planificateurs (une mesure en cours est abandonnée sans rien changer). **Reprise de beacon-host (S28)** : au démarrage, après l'ouverture de l'historique et avant les planificateurs (jamais avec `-demo`, même si les deux fournisseurs sont désactivés), `quotas.ReprendreBeaconHost` lit `history.jsonl`, `claude-state.json` et `copilot-state.json` à la racine du cache, sans jamais les modifier, renommer ni supprimer, sans aucune requête. L'historique est fusionné dans le nouveau (35 jours, fournisseurs `claude` et `copilot`, sans doublon : même fournisseur et même seconde, un point déjà présent l'emporte ; ligne illisible, trop longue ou sans date ni fournisseur : comptée à part) ; l'état de chaque fournisseur est traduit dans `<cache>/quotas/<fournisseur>.json` seulement si celui-ci n'existe pas (prochaine mesure et attente après 429 gardées, donc pas de requête en trop au premier démarrage). Puis le témoin `<cache>/quotas/reprise-beacon-host.json` (date, décomptes, état de chaque fournisseur : repris, déjà présent, absent, illisible) est écrit : présent, la reprise n'est jamais refaite. Rien de beacon-host à reprendre : aucun fichier créé, rien dans le journal. Erreur (par exemple historique non ouvert) : une ligne de journal, pas de témoin, réessai au prochain démarrage sans doublon, jamais bloquant. Une ligne de journal « reprise de beacon-host : … » donne les décomptes ; l'onglet Statut montre le bilan.

### Protocole

`internal/protocol` porte le protocole des afficheurs matériels ; la spécification complète, avec ses exemples, est [protocol/README.md](../protocol/README.md) (elle suffit pour écrire un afficheur), le placement dans l'ensemble est dans [docs/architecture.md](architecture.md).

- `Stream.SetSettings` change les réglages d'une liaison sans la recommencer (`seq` continue) : fiche modifiée dans la page. `ValidID` contrôle l'identifiant d'un écran (aussi pour `afficheurs.json`).
- **Messages** : `Hello`, `Decision`, `Dismiss`, `Ping` (afficheur → serveur), `Snapshot`, `Result`, `Error` (serveur → afficheur), une ligne JSON chacun. `Decode` lit un message d'afficheur avec tolérance (champs inconnus ignorés, type inconnu signalé sans couper) et refuse un champ obligatoire absent ou faux (`hello` : `id` de 1 à 64 caractères `[A-Za-z0-9._-]`, rubriques inconnues et `session_details` retirées, `max_bytes` ramenée entre 4 096 et 262 144, 16 384 si absente) ; `Encode` écrit sans échappement HTML et refuse plus de 256 Kio.
- **Rubriques** : `Catalog` (`quotas`, `quota_history`, `agents`, `tools`, `notifications`, `requests`, `sessions`, `session_details`) ; `Offered` donne celles qu'une fiche peut cocher pour un `hello` (les annoncées connues, plus `session_details` dès que `sessions`, `requests` ou `notifications` est annoncée).
- **Instantané** : `Stream` construit les instantanés successifs d'une liaison à partir de l'état du cœur et des règles d'affichage (paquet `display`), selon ses réglages `Settings` (rubriques envoyées, taille maximale, réponses seulement si l'écran sait répondre, sons) : une rubrique non envoyée garde ses listes vides et ses compteurs à 0 ; textes en UTF-8 bornés en longueur ; au-delà de la taille maximale, retrait des sessions au repos, puis actives (les plus anciennes d'abord), des demandes (les plus anciennes d'abord), des notifications (les moins prioritaires d'abord), le moins possible (dichotomie : quelques encodages pour une centaine de sessions), comptées dans `…_more` ; quotas, agents et première notification gardés ; cas pathologique : textes raccourcis, puis derniers quotas et agents retirés — jamais plus que la taille maximale. La sorte à faire sonner n'est jamais au premier instantané d'une liaison. `Last` garde le dernier instantané envoyé (contrôle des gestes d'un écran). `Preview` donne l'instantané d'une liaison neuve ; `AllSettings` la fiche fictive « tout coché, 16 Kio » de l'onglet Afficheurs et de `/api/instantane`.
- **Exemples** : `protocol/examples/*.json` sont vérifiés par les tests (lecture stricte, réencodage à l'identique) ; les exemples d'instantanés sont exactement ce que construit le serveur depuis un état fixe (`go test ./internal/protocol -update` les réécrit, à relire). Chaque exemple doit être cité dans la spécification (testé).
- La liaison USB qui porte ces messages est dans `internal/link` ([Liaison USB](#liaison-usb)).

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
