# ai_screen_watcher

Firmware pour l'écran rond **Waveshare ESP32-S3-Touch-LCD-2.1**. Il affiche les quotas Claude Code / opencode et les alertes de session, envoyés par une app Mac via USB.

## Prérequis

- [PlatformIO](https://platformio.org/) (ou l'extension VS Code pioarduino)
- Si l'extension est installée, ajouter `pio` au `PATH` :

  ```bash
  echo 'export PATH="$HOME/.platformio/penv/bin:$PATH"' >> ~/.zshrc
  ```

## Utilisation

```bash
pio run                       # compiler
pio run -t upload             # flasher la carte
pio device monitor            # moniteur série (115200)
```

## Protocole série

Une ligne JSON par message :

```json
{"q5h":0.62,"qweek":0.35,"reset":"14:30"}
{"alert":{"tool":"cc","session":"api-gateway"}}
{"clear":true}
```

La carte répond `{"t":"ack"}` quand on touche l'alerte. Les lignes qui commencent par `#` sont des logs.
