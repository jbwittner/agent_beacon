# Agent Beacon

Firmware pour l'écran rond **Waveshare ESP32-S3-Touch-LCD-2.1** (480 × 480,
tactile). Il affiche les quotas Claude (fenêtres 5 h et 7 jours, part utilisée,
temps avant reset) et les crédits premium de GitHub Copilot du mois (part
utilisée, crédits consommés sur inclus), envoyés par l'ordinateur hôte sur le
port série USB. Un appui sur l'écran passe de Claude à Copilot.
Le programme de l'ordinateur, `beacon-host` (Go, dans `host/`), est inclus.

<img src="docs/captures/03-quotas.png" width="280" alt="Vue des quotas Claude">
<img src="docs/captures/17-copilot.png" width="280" alt="Vue des crédits Copilot">

## Prérequis

Développement sur macOS. Ces outils ne sont **pas** fournis par le dépôt : à
installer soi-même.

| Outil | Sert à | Commandes concernées | Installation |
|---|---|---|---|
| [PlatformIO](https://platformio.org/) Core (`pio`) | tout compiler | toutes | extension VS Code pioarduino, ou `brew install platformio` |
| Outils en ligne de commande Xcode (`clang`) | compiler pour le Mac | `test`, `sim`, `scenario`, `shots` | `xcode-select --install` |
| SDL2 (`sdl2-config`) | fenêtre et rendu du simulateur | `sim`, `scenario`, `shots` | `brew install sdl2` |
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

Les outils du PC (`beacon-host`, `beacon-send`, `sim-port`) sont tous en Go,
dans `host/cmd/` ; le reste de l'outillage est en shell.

## Utilisation

```bash
./dev.sh build      # compiler le firmware
./dev.sh upload     # compiler et flasher la carte
./dev.sh monitor    # moniteur série (115200)
./dev.sh test       # tests unitaires, sur le Mac
./dev.sh sim        # simulateur : l'écran dans une fenêtre, JSON sur stdin
./dev.sh shots      # régénérer les captures de la documentation
./dev.sh help       # toutes les commandes
```

Alimenter le Beacon depuis l'ordinateur (jusqu'à Ctrl-C ; détail dans
[docs/hote.md](docs/hote.md)). Par défaut, `beacon-host` mesure les quotas
réels de Claude avec le jeton de Claude Code, et les crédits Copilot avec le
jeton Copilot d'OpenCode (lus, jamais modifiés) : Claude Code doit être
installé et connecté, et Copilot connecté dans OpenCode (sinon l'écran
Copilot l'indique). Pour les essais, l'API de test, fermée
par défaut, les remplace par des quotas d'essai :

```bash
./dev.sh host              # quotas réels : Claude toutes les 10 min, Copilot toutes les 2 min
./dev.sh host -test-api    # API de test sur http://127.0.0.1:7341 (collection Bruno : host/bruno)
./dev.sh api-test          # rejoue la collection Bruno contre ce beacon-host
./dev.sh sim-port          # sans carte : simulateur derrière un port virtuel (puis host -port …)
```

Pour qu'il tourne en permanence (macOS pour l'instant) :

```bash
./dev.sh install           # service lancé à l'ouverture de session ; relancer pour mettre à jour
./dev.sh status            # état et dernières lignes de log
./dev.sh logs              # suit les logs
./dev.sh uninstall         # retire le service
```

Ou envoyer des messages à la main (`./dev.sh send`, ou le simulateur), une
ligne JSON par message :

```json
{"quota":{"provider":"claude","five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}}}
```

## Documentation

| Document | Contenu |
|---|---|
| [docs/protocole.md](docs/protocole.md) | protocole série v5 : contrat avec l'hôte |
| [docs/ecran.md](docs/ecran.md) | chaque état de l'écran, avec captures |
| [docs/architecture.md](docs/architecture.md) | organisation du code, règles, recettes de modification |
| [docs/hote.md](docs/hote.md) | programme du PC `beacon-host` : lancement, quotas réels, API de test, émission, tests |
| [docs/decisions.md](docs/decisions.md) | choix faits pour #12, #13 et #14, points à valider |
