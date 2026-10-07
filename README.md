# Agent Beacon

Firmware pour l'écran rond **Waveshare ESP32-S3-Touch-LCD-2.1** (480 × 480,
tactile). Il affiche les quotas Claude (fenêtres 5 h et 7 jours, part utilisée,
temps avant reset), envoyés par l'ordinateur hôte sur le port série USB.

<img src="docs/captures/03-quotas.png" width="280" alt="Vue des quotas Claude">

## Prérequis

- [PlatformIO](https://platformio.org/) (ou l'extension VS Code pioarduino).
  Si seule l'extension est installée, ajouter `pio` au `PATH` :

  ```bash
  echo 'export PATH="$HOME/.platformio/penv/bin:$PATH"' >> ~/.zshrc
  ```

- Pour le simulateur : SDL2 (`brew install sdl2`).
- Pour régénérer les polices : Node.js (`npx`).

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
