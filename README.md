# Agent Beacon

Un petit écran rond posé sur le bureau, qui montre d'un coup d'œil où en sont
les quotas de Claude et de GitHub Copilot, et prévient quand un agent de code
attend une réponse.

Le dépôt contient deux programmes :

- le **firmware** de l'écran **Waveshare ESP32-S3-Touch-LCD-2.1** (C++,
  LVGL 8, sous `firmware/`) ;
- **`beacon-host`**, le programme de l'ordinateur (Go, sous `host/`) qui
  mesure les quotas et surveille les agents, puis pousse le tout à l'écran
  par le port série USB. L'écran ne va jamais chercher les données lui-même.

Ce qu'affiche l'écran :

- **quotas Claude** : fenêtres 5 h et 7 jours, part utilisée, temps avant
  reset ; **crédits premium Copilot** du mois : part utilisée et crédits
  consommés sur inclus. Un glissement passe de l'un à l'autre (Claude au
  démarrage, des points en haut disent lequel) ;
- les anneaux passent au jaune à 80 %, au rouge à 95 % ; une donnée absente
  ou périmée est grisée, jamais affichée comme 0 % ;
- le nombre d'**agents en cours** (sessions Claude Code et OpenCode qui
  travaillent) à côté du nom du fournisseur ;
- les **notifications d'agents**, en plein écran avec un bip : autorisation
  demandée, question, terminé, échec. Un appui retire la notification ;
- au démarrage, le nom et la version du firmware.

<img src="docs/captures/03-quotas.png" width="240" alt="Quotas Claude : deux anneaux, 5 h et 7 jours">
<img src="docs/captures/17-copilot.png" width="240" alt="Crédits Copilot du mois">
<img src="docs/captures/22-notif-autorisation.png" width="240" alt="Notification : un agent demande une autorisation">

Tous les états de l'écran sont décrits, avec captures, dans
[docs/ecran.md](docs/ecran.md).

## Vue d'ensemble

```mermaid
flowchart LR
  subgraph pc["Ordinateur"]
    cc["Claude Code<br/>sessions, jeton"]
    oc["OpenCode<br/>service local, jeton Copilot"]
    host["beacon-host"]
    dash["tableau de bord<br/>127.0.0.1:7342"]
  end
  anth["API Anthropic<br/>quotas Claude"]
  gh["API GitHub<br/>crédits Copilot"]
  beacon["Beacon<br/>ESP32-S3, écran rond"]
  cc -->|"lu, jamais modifié"| host
  oc -->|"lu, jamais modifié"| host
  host -->|"toutes les 10 min"| anth
  host -->|"toutes les 2 min"| gh
  host -->|"USB série, lignes JSON"| beacon
  host --> dash
```

`beacon-host` lit les jetons de Claude Code et d'OpenCode sans les modifier,
interroge Anthropic et GitHub, compte les agents en cours sur la machine et
détecte leurs demandes. Il envoie au Beacon une ligne JSON par fournisseur
(protocole v5), au moins toutes les 10 s. Sans ligne valide pendant 30 s,
l'écran se déclare déconnecté et oublie les quotas.

## Matériel

Waveshare ESP32-S3-Touch-LCD-2.1 : ESP32-S3 avec 8 Mo de PSRAM octale et
16 Mo de flash, écran rond 480 × 480 (ST7701, RGB), tactile CST820, buzzer.
Il se branche en USB sur l'ordinateur, qui l'alimente et lui parle par le
même câble.

## Prérequis

Développement sur macOS. Ces outils ne sont **pas** fournis par le dépôt : à
installer soi-même.

| Outil | Sert à | Commandes concernées | Installation |
|---|---|---|---|
| [PlatformIO](https://platformio.org/) Core (`pio`) | tout compiler | toutes | extension VS Code pioarduino, ou `brew install platformio` |
| Outils en ligne de commande Xcode (`clang`) | compiler pour le Mac | `test`, `sim`, `scenario`, `shots` | `xcode-select --install` |
| SDL2 (`sdl2-config`) | fenêtre et rendu du simulateur | `sim`, `scenario`, `shots`, `sim-port` | `brew install sdl2` |
| Node.js (`npx`) | régénérer les polices, rejouer la collection Bruno | `tools/gen_fonts.sh`, `api-test` | `brew install node` |
| [Go](https://go.dev/) 1.27 ou plus | outils du PC (`beacon-host`, `beacon-send`, `sim-port`) | `host`, `send`, `sim-port`, `host-test`, `all` | `brew install go` |

Si seule l'extension VS Code est installée, ajouter `pio` au `PATH` :

```bash
echo 'export PATH="$HOME/.platformio/penv/bin:$PATH"' >> ~/.zshrc
```

SDL2 est une bibliothèque système : si un `brew autoremove` l'enlève, le
simulateur ne compile plus (`SDL2 introuvable`) et un simulateur déjà compilé
ne démarre plus. La réinstaller suffit.

Le reste est **téléchargé automatiquement** au premier usage :

- par PlatformIO, selon `platformio.ini` : `lvgl@8.3.10` et `ArduinoJson@7.4.2`
  (versions figées), Unity pour les tests, et la plateforme ESP32 pioarduino
  (Arduino-ESP32 3.x) avec sa chaîne de compilation — celle-ci suit la
  dernière version `stable`, elle n'est pas figée ;
- par `npx` : `lv_font_conv@1.5.2` à la régénération des polices, et
  `@usebruno/cli@4.2.1` pour `./dev.sh api-test` (versions figées) ;
- par Go, selon `host/go.mod` (versions figées, sommes dans `host/go.sum`) :
  `go.bug.st/serial` (port série), `github.com/creack/pty` et
  `golang.org/x/term` (port virtuel du simulateur), `golang.org/x/sys`.

Déjà présents sans rien installer : `sips` (captures en PNG) et `shasum`
(`./dev.sh version`), fournis avec macOS.

## Démarrage rapide

Toutes les commandes passent par `./dev.sh` (`./dev.sh help` les liste).

**1. Flasher la carte**, branchée en USB :

```bash
./dev.sh upload     # compile et téléverse le firmware
./dev.sh flash      # pareil, puis ouvre le moniteur série (115200)
./dev.sh version    # empreinte du firmware compilé, à comparer au « # pret » de la carte
```

**2. Lancer `beacon-host`** pour alimenter l'écran (jusqu'à Ctrl-C). Il faut
Claude Code installé et connecté, et Copilot connecté dans OpenCode (sinon
l'écran Copilot l'indique) :

```bash
./dev.sh host              # quotas réels : Claude toutes les 10 min, Copilot toutes les 2 min
./dev.sh ui                # ouvre le tableau de bord local (http://127.0.0.1:7342)
```

**3. L'installer comme service** pour qu'il tourne en permanence (macOS) :

```bash
./dev.sh install           # lancé à l'ouverture de session ; relancer pour mettre à jour
./dev.sh status            # état et dernières lignes de log
./dev.sh logs              # suit les logs
./dev.sh uninstall         # retire le service (config.json reste)
```

Réglages durables (intervalles, fournisseur à couper, notifications…) : le
fichier `config.json` donné par `./dev.sh config`, puis `./dev.sh restart`.
Détail dans [docs/hote.md](docs/hote.md#configuration).

`upload`, `monitor`, `flash`, `send` et `host` mettent le service en pause le
temps de leur usage : un seul programme peut ouvrir le port série.

### Développer sans toucher aux vrais quotas

```bash
./dev.sh test              # tests unitaires de la logique du firmware, sur le Mac
./dev.sh sim               # simulateur : l'écran dans une fenêtre, JSON sur stdin
./dev.sh shots             # régénère les captures de la documentation
./dev.sh host -test-api    # quotas d'essai par l'API de test (http://127.0.0.1:7341)
./dev.sh api-test          # rejoue la collection Bruno (host/bruno) contre ce beacon-host
./dev.sh sim-port          # sans carte : simulateur derrière un port virtuel (puis host -port …)
./dev.sh send scenarios/demo.txt   # démonstration sur la carte (~1 min 15)
./dev.sh host-test         # tests du programme du PC
```

On peut aussi taper des messages à la main (`./dev.sh send`, ou dans le
simulateur), une ligne JSON par message :

```json
{"quota":{"provider":"claude","five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}}}
```

## Documentation

| Document | Contenu |
|---|---|
| [docs/protocole.md](docs/protocole.md) | protocole série v5 : contrat entre l'hôte et le Beacon |
| [docs/ecran.md](docs/ecran.md) | chaque état de l'écran, avec captures |
| [docs/architecture.md](docs/architecture.md) | firmware : couches, flux de données, démarrage de la carte, règles, recettes, tests |
| [docs/hote.md](docs/hote.md) | `beacon-host` : lancement, service, quotas réels, agents, notifications, API de test, tests |
| [docs/decisions.md](docs/decisions.md) | choix de conception, points à valider |
