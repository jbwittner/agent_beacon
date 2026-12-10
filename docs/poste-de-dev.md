# Poste de dev

Tout ce qu'il faut pour compiler le serveur et les firmwares, et flasher les deux afficheurs, sur un Mac neuf. Rien ne s'installe tout seul : `./dev.sh doctor` vérifie le poste et donne, pour chaque manque, la commande à lancer. Aucune carte n'a besoin d'être branchée.

```bash
./dev.sh doctor
```

Ce document est mis à jour à chaque outil ajouté au projet.

## Versions épinglées

| Outil | Version | Pour |
| --- | --- | --- |
| Go | 1.27 ou plus | serveur, outils de dev |
| Compilateur C++17, make | clang et make des outils en ligne de commande Xcode | tests de `displays/common`, simulateurs |
| ESP-IDF | **6.1.1** exactement | firmwares des deux écrans |
| Cibles IDF | `esp32s3`, `esp32p4` | écran rond, CrowPanel |
| cmake, ninja | ceux d'IDF (4.0.3, 1.12.1 pour IDF 6.1.1) | compilation des firmwares |
| SDL2 | version de Homebrew | simulateurs des écrans |
| Node (`npx`) | version de Homebrew | génération des polices (`./dev.sh fonts`, `lv_font_conv` 1.5.3) |
| Pilote WCH CH34x | 2.1 | port série du CrowPanel |

Les composants des firmwares (LVGL 9.5.0, `esp_lvgl_port`, pilotes d'écran) sont épinglés par chaque firmware (`dependencies.lock`) et téléchargés par `idf.py` à la première compilation. Les simulateurs graphiques prennent la même version de LVGL, téléchargée une fois par `dev.sh` dans `.cache/lvgl/` (archive GitHub du tag, empreinte vérifiée : [afficheurs/crowpanel-p4.md](afficheurs/crowpanel-p4.md#compilation-sur-le-poste)). La police à chasse fixe du CrowPanel (JetBrains Mono 2.304, licence OFL) est téléchargée de la même façon par `./dev.sh fonts crowpanel-p4` dans `.cache/fonts/` (archive de la version publiée, empreinte vérifiée, seules les deux TTF et la licence gardées) ; compiler n'en a pas besoin, les polices générées sont commitées.

## Pas à pas

### 1. Outils de base

```bash
xcode-select --install
```

Les outils en ligne de commande suffisent (pas d'Xcode complet) : ils compilent l'icône de barre des menus (`beacon-menubar`, cgo), les tests C++ de `displays/common`, le simulateur console (`c++`, clang, sans cmake : `./dev.sh test`, `./dev.sh sim`, voir [afficheurs/commun.md](afficheurs/commun.md)) et, avec `make` et SDL2, les simulateurs graphiques (`./dev.sh sim crowpanel-p4`, voir [afficheurs/crowpanel-p4.md](afficheurs/crowpanel-p4.md)), et fournissent `git`. Sa première compilation télécharge son unique dépendance, `fyne.io/systray`, par le proxy Go habituel ; le serveur, lui, n'a aucune dépendance.

Puis [Homebrew](https://brew.sh), et :

```bash
brew install go sdl2 node
```

### 2. ESP-IDF 6.1.1

```bash
git clone -b v6.1.1 --recursive https://github.com/espressif/esp-idf.git ~/esp/esp-idf
```

```bash
~/esp/esp-idf/install.sh esp32s3,esp32p4
```

```bash
python3 ~/esp/esp-idf/tools/idf_tools.py install cmake ninja
```

`install.sh` installe les compilateurs des deux cibles (Xtensa pour l'ESP32-S3, RISC-V pour l'ESP32-P4) et l'environnement Python d'IDF dans `~/.espressif`. Sur macOS, IDF n'installe pas `cmake` ni `ninja` d'office : la troisième commande s'en charge.

Autre dossier : exporter `IDF_PATH` (et `IDF_TOOLS_PATH` à la place de `~/.espressif`) avant `./dev.sh` ; `doctor` et les commandes de compilation les suivent.

Inutile de charger `export.sh` dans son shell : `dev.sh` le fait lui-même avec le bon Python (voir les pièges plus bas).

### 3. Pilote du CrowPanel

Le port USB du CrowPanel passe par un pont WCH CH340K, que macOS ne reconnaît pas sans pilote. Une copie vérifiée est dans [`tools/pilotes/`](../tools/pilotes/README.md), avec la procédure d'installation (glisser l'app dans Applications, cliquer Install, autoriser l'extension de pilote dans Réglages Système).

L'écran rond passe par l'USB natif de l'ESP32-S3 : aucun pilote.

### 4. Vérifier

```bash
./dev.sh doctor
```

```bash
./dev.sh test
```

Puis, une carte branchée :

```bash
./dev.sh devices
```

`devices` liste les ports sans les ouvrir : l'écran rond apparaît en `/dev/cu.usbmodem…` (`303A:1001`), le CrowPanel en `/dev/cu.wchusbserial…` (`1A86:7522`).

## Pièges connus

Relevés pendant les essais ([CrowPanel](essais/crowpanel-p4.md), [rond](essais/rond-s3.md)).

- **Python sans certificats en tête du PATH.** Si le premier `python3` du PATH ne connaît aucun certificat racine (celui de PlatformIO, `~/.platformio/penv`, par exemple), `install.sh` échoue sur `CERTIFICATE_VERIFY_FAILED`. Lancer l'installation avec un Python qui a ses certificats en tête du PATH, ou avec `SSL_CERT_FILE=/etc/ssl/cert.pem`. `doctor` le signale d'une note.
- **L'environnement Python d'IDF porte la version de Python dans son nom** (`idf6.1_py3.14_env`) : `export.sh` doit être chargé avec ce Python-là. `dev.sh` met le `bin/` de cet environnement en tête du PATH avant de charger `export.sh` : le Python du shell n'a plus d'importance pour compiler.
- **Une cible par compilateur.** Un IDF installé pour `esp32p4` seul ne compile pas le rond : `install.sh esp32s3` en plus (ou `esp32s3,esp32p4` d'emblée).
- **Carte qui ne se flashe plus.** Certains réglages de cache et de PSRAM de l'ESP32-S3 bloquent le démarrage au point que l'USB ne répond plus. Maintenir le bouton **BOOT**, débrancher puis rebrancher l'USB, flasher, puis rebrancher sans BOOT (après un flash en mode BOOT, la carte reste en mode programmation tant qu'on ne la rebranche pas).
- **Vitesse de flashage du CrowPanel.** Le CH340K ne suit pas 1 500 000 bauds (« The chip stopped responding ») : 921 600 bauds au plus.
- **Ouvrir un port** ne redémarre pas le CrowPanel (pont WCH), mais l'USB natif du rond peut le faire selon les signaux DTR/RTS : `devices` n'ouvre jamais rien.

## Ancien système

L'ancien firmware Arduino du rond et beacon-host (tag `v1.4.0`) se compilaient avec PlatformIO, qui n'est plus nécessaire. Pour les reconstruire, voir le README de ce tag.
