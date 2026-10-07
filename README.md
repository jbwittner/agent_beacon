# Agent Beacon

Firmware pour l'écran rond **Waveshare ESP32-S3-Touch-LCD-2.1** (480 × 480,
tactile). Il affiche les quotas Claude (fenêtres 5 h et 7 jours, part utilisée,
temps avant reset), envoyés par l'ordinateur hôte sur le port série USB.

<img src="docs/captures/03-quotas.png" width="280" alt="Vue des quotas Claude">

## Prérequis

Développement sur macOS. Ces outils ne sont **pas** fournis par le dépôt : à
installer soi-même.

| Outil | Sert à | Commandes concernées | Installation |
|---|---|---|---|
| [PlatformIO](https://platformio.org/) Core (`pio`) | tout compiler | toutes | extension VS Code pioarduino, ou `brew install platformio` |
| Outils en ligne de commande Xcode (`clang`) | compiler pour le Mac | `test`, `sim`, `scenario`, `shots` | `xcode-select --install` |
| SDL2 (`sdl2-config`) | fenêtre et rendu du simulateur | `sim`, `scenario`, `shots` | `brew install sdl2` |
| Node.js (`npx`) | régénérer les polices | `tools/gen_fonts.sh` | `brew install node` |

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
- par `npx`, à la régénération des polices : `lv_font_conv@1.5.2` (figée).

Déjà présents sans rien installer : pyserial, dans le Python de PlatformIO
(`./dev.sh send`) ; `sips` (captures en PNG) et `shasum` (`./dev.sh version`),
fournis avec macOS.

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

Envoyer des quotas à la carte (ou au simulateur), une ligne JSON par message :

```json
{"quota":{"provider":"claude","five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}}}
```

## Documentation

| Document | Contenu |
|---|---|
| [docs/protocole.md](docs/protocole.md) | protocole série v2 : contrat avec l'hôte |
| [docs/ecran.md](docs/ecran.md) | chaque état de l'écran, avec captures |
| [docs/architecture.md](docs/architecture.md) | organisation du code, règles, recettes de modification |
| [docs/decisions.md](docs/decisions.md) | choix faits pour #12 et points à valider |
