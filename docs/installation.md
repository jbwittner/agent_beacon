# Installation

De rien à tout en marche sur un Mac : le serveur en service, Claude Code et opencode branchés, les quotas mesurés, les écrans flashés et reliés. Chaque étape renvoie à la doc qui la détaille. macOS seulement : ailleurs, le serveur se lance à la main (`./dev.sh run`), sans service ([décisions](decisions.md#pas-encore-traité)).

```mermaid
flowchart LR
    A["1. Outils<br/>./dev.sh doctor"] --> B["2. Serveur<br/>./dev.sh install"]
    B --> C["3. Outils d'agents<br/>./dev.sh hooks install<br/>service opencode"]
    B --> D["4. Quotas<br/>trousseau : Toujours autoriser"]
    B --> E["5. Écrans<br/>./dev.sh flash round-s3<br/>./dev.sh flash crowpanel-p4"]
    E --> F["Onglet Afficheurs<br/>nom, rubriques"]
```

## 1. Outils

```bash
./dev.sh doctor
```

`doctor` dit ce qui manque et la commande pour l'installer ; il n'installe rien. Selon ce qu'on veut :

| Pour | Il faut |
| --- | --- |
| Le serveur, la page, l'icône | outils en ligne de commande Xcode (`xcode-select --install`), Go 1.27 ou plus |
| Flasher les écrans | en plus : ESP-IDF **6.1.1** avec les cibles `esp32s3` et `esp32p4` ; pour le CrowPanel, le pilote WCH CH34x |
| Les simulateurs, les captures, les polices | en plus : SDL2, Node (`npx`) |

Pas à pas complet et pièges connus : [poste-de-dev.md](poste-de-dev.md).

## 2. Le serveur

```bash
./dev.sh install
```

Compile le serveur, le hook de Claude Code et l'icône, vérifie la configuration, puis installe le LaunchAgent `tech.wittner.agent-beacon` : lancé à l'ouverture de session, relancé après un arrêt anormal ([service](serveur.md#service-macos)). Ensuite :

- la page de suivi : <http://127.0.0.1:7342/> (onglets En cours, Quotas, Statut, Afficheurs, Journal, Réglages : [interface](interface.md)) ;
- l'icône (le hibou d'Agent Beacon) dans la barre des menus : demandes en attente, alerte de quota, pause ;
- `./dev.sh status` (état, fin du journal), `./dev.sh logs` (suit le journal).

| Quoi | Où |
| --- | --- |
| Programmes du service (`agent-beacon`, `beacon-hook`, `beacon-menubar`), `config.json`, `afficheurs.json` | `~/Library/Application Support/agent-beacon/` |
| Cache : état et historique des quotas, `acces.json` (jeton local), firmwares compilés, sauvegardes de `settings.json` | `~/Library/Caches/agent-beacon/` |
| Journal | `~/Library/Logs/agent-beacon/agent-beacon.log` |

Aucun `config.json` n'est nécessaire : les valeurs par défaut conviennent. Pour les changer, l'onglet **Réglages** (appliqué sans redémarrer, sauf le port de la page) ou le fichier à la main puis `./dev.sh restart` ; chaque clé : [configuration.md](configuration.md).

## 3. Claude Code et opencode

**Claude Code** (CLI et Desktop) :

```bash
./dev.sh hooks install
```

Ajoute les hooks d'Agent Beacon à `~/.claude/settings.json`, sans toucher aux autres hooks (rtk…), sans doublon, avec une sauvegarde dans le cache ; `./dev.sh hooks status` vérifie, `./dev.sh hooks uninstall` les retire. Les sessions déjà ouvertes apparaissent dans les 5 s ; si les permissions d'une session ouverte avant l'installation ne passent pas par le serveur, la relancer. Serveur arrêté : le hook ne fait rien et Claude demande lui-même. Détails : [sources.md](sources.md#claude-code).

**opencode** (TUI et Desktop) : rien à installer. Le serveur suit le service local d'opencode dès qu'il tourne (`opencode.enabled`, vrai par défaut) ; la ligne « opencode » de l'onglet Statut dit s'il est joint. Détails : [sources.md](sources.md#opencode).

Une permission se décide depuis la page, le CrowPanel ou `./dev.sh decide` ; sans décision avant `requests.timeout_s`, l'outil reprend la main. Jamais d'autorisation implicite ([D57](decisions.md#principes-de-la-refonte)).

## 4. Quotas

Rien à configurer : le serveur lit le jeton de Claude Code dans le trousseau et celui de Copilot dans `auth.json` d'opencode, en lecture seule. À la première lecture du trousseau, macOS demande l'autorisation pour `agent-beacon` : **Toujours autoriser** évite toute nouvelle demande (un refus est respecté, la page dit comment revenir dessus). Un fournisseur sans compte se coupe dans Réglages (`quotas.claude.enabled`, `quotas.copilot.enabled`). Cadence et limites : [sources.md](sources.md#quotas-claude-et-copilot).

## 5. Les écrans

Brancher la carte en USB, puis :

```bash
./dev.sh flash round-s3
```

```bash
./dev.sh flash crowpanel-p4
```

`flash` compile le firmware, trouve le port de la carte, le fait libérer par le service, flashe, puis le lui rend : la carte redémarre et se relie seule en quelques secondes. Elle apparaît dans l'onglet **Afficheurs** (« Nouvel écran ») : lui donner un nom, choisir ses rubriques (décocher « Détails » pour un écran visible par d'autres), Enregistrer.

| Écran | Port | Particularités |
| --- | --- | --- |
| Rond Waveshare 2,1" (ESP32-S3) | USB natif `303A:1001`, sans pilote | voit et acquitte, ne répond pas aux permissions ; [round-s3.md](afficheurs/round-s3.md) |
| CrowPanel 10.1" (ESP32-P4) | pont CH340K `1A86:7522`, pilote WCH ([tools/pilotes](../tools/pilotes/README.md)) | Autoriser / Refuser ; [crowpanel-p4.md](afficheurs/crowpanel-p4.md) |

`./dev.sh devices` liste les cartes branchées sans ouvrir leur port. Après une mise à jour du dépôt, une carte qui tourne un autre firmware que celui compilé sur le poste est signalée en orange sur sa carte de l'onglet Afficheurs ([firmware attendu](serveur.md#firmware-attendu)).

Une **rubrique nouvelle** (par exemple `session_focus`, le détail d'une session touchée sur l'écran, depuis S35) n'est cochée d'office que sur la fiche d'un écran neuf : sur un écran déjà connu, après le flash du firmware qui l'annonce, cocher sa case dans sa carte de l'onglet Afficheurs.

## Mettre à jour

```bash
git pull
```

```bash
./dev.sh install
```

`install` remplace le programme du service et le relance. Les écrans se reflashent par `./dev.sh flash <écran>` quand l'onglet Afficheurs le demande.

## Venir de beacon-host (v1.4.0)

`./dev.sh install` arrête et retire l'ancien service `tech.wittner.agent-beacon.host` (son cache et son journal restent). Au premier démarrage, le serveur reprend une seule fois l'historique, la prochaine mesure et l'attente après 429 laissés par beacon-host : aucune requête en trop ([D66](decisions.md#quotas-mesurés), bloc « Reprise de beacon-host » dans Statut). Le rond resté sur l'ancien firmware affiche « Déconnecté » jusqu'à `./dev.sh flash round-s3`.

## Désinstaller

```bash
./dev.sh uninstall
```

Retire les hooks de Claude Code puis arrête et retire le service ; `config.json`, `afficheurs.json`, le cache et le journal restent (à supprimer à la main pour tout effacer).

## En cas de problème

| Symptôme | Quoi faire |
| --- | --- |
| La page ne s'ouvre pas | `./dev.sh status` : service arrêté, ou port 7342 pris par un autre programme (la ligne de démarrage le dit) ; changer `web.port` puis `./dev.sh restart` |
| Aucune session Claude Code, ou ses permissions ne passent pas par le serveur | `./dev.sh hooks status`, puis relancer la session Claude |
| La ligne opencode de Statut dit qu'il n'est pas joint | lancer opencode (TUI ou Desktop) : son service local démarre avec lui |
| Quotas Claude : « Trousseau refusé » | autoriser `agent-beacon` dans la fenêtre de macOS (« Toujours autoriser »), ou couper `quotas.claude.enabled` |
| Écran : « aucun afficheur (pas de hello) » | carte sur un autre firmware (l'ancien, un essai) : `./dev.sh flash <écran>` ; puis « Réessayer » dans l'onglet Afficheurs |
| CrowPanel : « ouverture bloquée » | débrancher et rebrancher la carte (pilote CH340 coincé) |
| `flash` : « le serveur refuse de libérer » | port pas encore vu (relevé toutes les 10 s) : réessayer ; ou service plus ancien que `dev.sh` : `./dev.sh install` |
| Rond qui ne démarre plus après un changement de `sdkconfig` | maintenir BOOT, rebrancher, flasher, rebrancher sans BOOT ([round-s3.md](afficheurs/round-s3.md#compilation-et-flashage)) |

Le journal (`./dev.sh logs`, onglet Journal) dit presque toujours pourquoi.
