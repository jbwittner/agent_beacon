# Architecture du firmware

Ce document décrit le firmware du Beacon. Le programme du PC qui l'alimente
(`host/`, en Go) a sa propre documentation : [hote.md](hote.md).

## Vue d'ensemble

Le même code tourne sur trois cibles :

| Environnement PlatformIO | Cible | Compile |
|---|---|---|
| `waveshare_21` | la carte ESP32-S3 | tout sauf `sim/` |
| `sim` | le simulateur SDL2 sur le Mac | `core/`, `app/`, `ui/`, `sim/` |
| `test` | les tests unitaires sur le Mac | `core/` + `test/` |

Le code est découpé en couches. Chacune ne dépend que de celles du dessous ;
la compilation de l'environnement `test` garantit que `core/` reste pur (pas
de LVGL, pas d'Arduino).

```mermaid
flowchart TD
  board["board/main.cpp<br/>carte : millis, Serial, buzzer"]
  sim["sim/main_sim.cpp<br/>simulateur : SDL2, stdin, horloge virtuelle"]
  drivers["board/drivers/<br/>pilotes Waveshare, inchangés"]
  app["app/<br/>colle : octets reçus, état, écran"]
  ui["ui/<br/>LVGL : placement, polices, couleurs"]
  core["core/<br/>logique pure, testée<br/>ArduinoJson seulement"]
  test["test/<br/>tests Unity"]
  board --> drivers
  board --> app
  sim --> app
  app --> ui
  app --> core
  ui -->|"lit les ScreenView"| core
  test --> core
```

`app/platform.h` déclare les services que chaque plateforme fournit à
l'application (`board/main.cpp` sur la carte, `sim/main_sim.cpp` dans le
simulateur) :

| Service | Carte | Simulateur |
|---|---|---|
| `platform_now_ms()` | `millis()` | horloge SDL, ou virtuelle en `--headless` |
| `platform_send_line()` | `Serial.println` | sortie standard |
| `platform_chime()` | file vers la tâche `Buzzer_Loop` | « [bip] … » sur la sortie d'erreur |

## Arborescence

```
firmware/
├── include/lv_conf.h        configuration LVGL 8
└── src/
    ├── core/                logique pure (C++, ArduinoJson), testée
    │   ├── model.h            types : fournisseur, fenêtre, instantané
    │   ├── protocol.*         lignes série → Message (docs/protocole.md)
    │   ├── beacon_state.*     liaison, quotas, agents, notifications, message de l'hôte ; temps en paramètre
    │   ├── chime.*            son d'une notification (motif de bips par sorte)
    │   └── view_model.*       état → ce que l'écran doit montrer (textes, gris, vue)
    ├── app/                 colle
    │   ├── app.*              boucle : octets → état → rendu, appui, glissement, écran de démarrage
    │   └── platform.h         services à fournir par chaque plateforme
    ├── ui/                  LVGL
    │   ├── screen.*           objets de l'écran et rendu d'une ScreenView
    │   ├── claude_logo.*      logo Claude animé (la mascotte de Claude Code)
    │   ├── copilot_logo.*     logo Copilot animé
    │   ├── theme.h            couleurs et géométrie des anneaux
    │   └── fonts/             polices avec accents (générées)
    ├── board/               carte Waveshare
    │   ├── main.cpp           setup()/loop(), tâches du cœur 0, services de plateforme
    │   └── drivers/           pilotes de la démo Waveshare, inchangés
    └── sim/                 simulateur SDL2
        └── main_sim.cpp       fenêtre, --passif ou --headless ; services de plateforme
scenarios/                   scénarios rejouables, simulateur ou carte (captures, parcours, démonstration)
test/                        tests Unity de core/ (pio test -e test)
tools/
├── gen_fonts.sh             régénère ui/fonts/
└── version_flag.sh          BEACON_VERSION (git describe --tags) pour le build
host/                        outils du PC en Go : docs/hote.md
├── cmd/beacon-host/           alimente le Beacon (quotas, agents, notifications)
├── cmd/beacon-send/           rejoue un scénario sur la carte (./dev.sh send)
├── cmd/sim-port/              simulateur derrière un port série virtuel (./dev.sh sim-port)
├── internal/                  paquets de beacon-host
└── bruno/                     collection Bruno de l'API de test
docs/                        protocole, écran, décisions, architecture, hôte ; captures/
```

## Flux de données

```mermaid
flowchart LR
  rx["port série<br/>ou stdin du simulateur"] -->|"app_feed() par octet"| asm["LineAssembler"]
  asm -->|"ligne complète"| parse["parse_message()"]
  parse -->|"Message"| state["BeaconState"]
  state -->|"revision() change<br/>ou chaque seconde"| view["build_view()"]
  view -->|"ScreenView"| render["BeaconScreen::render()"]
  state -->|"take_chime()"| chime["chime_for()<br/>platform_chime()"]
  touch["appui<br/>LV_EVENT_CLICKED"] -->|"on_touch()"| state
  swipe["glissement<br/>LV_EVENT_GESTURE"] -->|"on_swipe()"| view
|"on_touch()"| state
```

1. La plateforme lit le port série et passe chaque octet à `app_feed()`.
2. `LineAssembler` reconstitue les lignes ; `parse_message()` en fait un
   `Message` typé, sans rien décider. La carte répond `# ok`, ou
   `# ligne ignoree : …` / `# partiellement ignore : …` avec le diagnostic.
3. `BeaconState::on_message()` applique le message : instantané de quotas,
   battement, agents en cours, notifications ajoutées ou levées, message de
   l'hôte, liaison vivante. `BeaconState::tick()` détecte la perte de liaison.
   Un `show` change tout de suite le fournisseur choisi (`gSelected` dans
   `app/`), comme un glissement.
4. À chaque tour, `app_tick()` redessine si l'état a changé (`revision()`) ou
   au moins une fois par seconde pour les comptes à rebours.
5. `build_view()` traduit l'état en `ScreenView` : vue à afficher, textes,
   valeurs grisées. **Toutes les décisions d'affichage sont là**, et donc
   testées. L'ordre de priorité des vues : liaison perdue
   (`Screen::Status`), puis message de l'hôte (`Screen::Message`), puis la
   notification la plus prioritaire de la file (`Screen::Notification`),
   puis le fournisseur choisi : quotas Claude (`Screen::Quotas`), crédits
   Copilot (`Screen::Monthly`) ou état plein écran (`Screen::Status` :
   attente de données, quotas illisibles côté PC). Le détail de chaque état
   est dans [ecran.md](ecran.md).
6. `BeaconScreen::render()` ne touche que les objets LVGL qui changent ;
   avec `full_refresh`, toute invalidation redessine l'écran entier.
7. Un appui sur l'écran (`LV_EVENT_CLICKED` sur l'objet écran, le seul
   cliquable) appelle `on_touch()` dans `app/`, qui retire dans l'ordre :
   l'écran de démarrage s'il est affiché ; sinon le message de l'hôte
   (`shown_host_message`, `dismiss_host_message`) ; sinon la notification
   affichée (`shown_notice`, puis `dismiss_notice` par son numéro), la
   suivante apparaît ; sur les quotas, rien. Un glissement horizontal
   (`LV_EVENT_GESTURE` sur le même objet) appelle `on_swipe()` : le
   fournisseur choisi passe au suivant (vers la gauche, `next_provider`) ou
   au précédent (`previous_provider`), seulement si la vue montre les points
   de page (`ScreenView::pages`, calculé par `build_view`). L'appui qui
   glisse est abandonné (`lv_indev_wait_release`) : il ne finit pas en appui
   bref. L'écran est redessiné tout de suite.
8. Une notification qui entre en file sonne : `handle_line` prend
   `take_chime()` (la plus urgente de la ligne) et passe son motif
   (`chime_for`) à `platform_chime()`. Sur la carte, la tâche `Buzzer_Loop`
   du cœur 0 joue les bips sur EXIO8 sans retenir le rendu ; le simulateur
   écrit « [bip] … » sur sa sortie d'erreur.

## Règles à respecter

- **Pas de logique dans `ui/`.** Si un choix dépend de l'état (texte, gris ou
  pas, quelle vue), il va dans `core/view_model.cpp` avec un test.
- **Le temps est un paramètre.** `core/` ne lit jamais l'horloge : on lui
  passe `nowMs`. Les durées se calculent par soustraction non signée, ce qui
  rend le passage à zéro de `millis()` (49 jours) sans effet.
- **Une donnée absente n'est pas zéro.** Chaque valeur porte son drapeau
  `known` / `resetKnown` ; pas de valeur sentinelle.
- **LVGL sur une seule tâche.** Sur la carte, tout ce qui touche LVGL
  s'exécute dans `loop()` (cœur 1). Les tâches du cœur 0 ne touchent jamais
  LVGL (voir [Fils d'exécution de la carte](#fils-dexécution-de-la-carte)).
- **Pilotes Waveshare inchangés.** `board/drivers/` est la démo du fabricant ;
  on l'appelle, on ne la modifie pas.
- **Français** pour les commentaires et les textes affichés. Les logs série
  restent en ASCII (sans accents) pour tous les terminaux.

## Fils d'exécution de la carte

```mermaid
flowchart LR
  subgraph c1["Cœur 1 : loop(), toutes les 5 ms"]
    direction TB
    serial["Serial.read()<br/>app_feed()"] --> tick["app_tick()"]
    tick --> lvgl["Lvgl_Loop()<br/>rendu LVGL, lecture du tactile"]
  end
  subgraph c0["Cœur 0"]
    direction TB
    drv["Driver_Loop<br/>IMU, RTC, batterie, toutes les 100 ms"]
    buz["Buzzer_Loop<br/>bips sur EXIO8"]
  end
  timer["esp_timer lvgl_tick<br/>lv_tick_inc() toutes les 2 ms"]
  serial -.->|"platform_chime()<br/>file de 4 motifs"| buz
  timer -.->|"horloge LVGL"| lvgl
```

- `loop()` (cœur 1) lit tout ce qui est arrivé sur le port série, fait
  tourner l'application puis LVGL (`lv_timer_handler`, qui lit aussi le
  tactile CST820). Tout appel LVGL doit rester sur cette tâche.
- `Driver_Loop` (cœur 0), héritée de la démo, interroge IMU, RTC et batterie.
- `Buzzer_Loop` (cœur 0) attend les motifs dans une file FreeRTOS (4 au plus,
  les suivants sont ignorés) : la durée des bips ne dépend pas du rendu. Elle
  est seule à écrire sur l'extension d'E/S après le démarrage ; `Wire`
  sérialise les échanges I2C des deux cœurs.
- Le tick LVGL vient d'un `esp_timer`, indépendant des tâches.

## Démarrage de la carte

L'ordre de `setup()` compte :

```mermaid
flowchart TD
  s0["Serial.setRxBufferSize(8192)<br/>puis Serial.begin(115200)"] --> s1
  s1["Driver_Init()<br/>I2C, extension d'E/S TCA9554PWR, buzzer éteint,<br/>RTC, IMU, tâches Driver_Loop et Buzzer_Loop"] --> s2
  s2["LCD_Init()<br/>dalle ST7701, tactile, rétroéclairage"] --> s3
  s3["SD_Init()<br/>après l'écran"] --> s4
  s4["Lvgl_Init()<br/>tampons, tactile, tick esp_timer"] --> s5
  s5["app_init()<br/>construit l'écran, écran de démarrage"] --> s6
  s6["announce_ready()<br/>ligne pret, avec l'empreinte du firmware"]
```

1. Tampon de réception USB porté à 8 Ko **avant** `Serial.begin` : l'hôte
   envoie une ligne par fournisseur d'un coup (jusqu'à 1 535 octets chacune)
   pendant que `loop()` dessine ; avec les 256 octets par défaut, les lignes
   arrivaient tronquées.
2. `Driver_Init()` : I2C, puis l'extension d'E/S TCA9554PWR. Les lignes de
   contrôle de l'écran, du tactile, de la carte SD et le buzzer passent par
   elle : elle doit être prête avant eux. Lance aussi `Driver_Loop` et
   `Buzzer_Loop` sur le cœur 0.
3. `LCD_Init()`, puis `SD_Init()` (la carte SD doit être initialisée après
   l'écran, et réinitialisée si l'écran l'est).
4. `Lvgl_Init()` : les deux tampons de la dalle RGB en PSRAM servent de
   tampons LVGL, avec `full_refresh`.
5. `app_init()` : construit l'écran (et retire le label de démo de
   `Lvgl_Init`), puis montre l'écran de démarrage (`build_splash_view` : nom
   et `BEACON_VERSION`, le `git describe --tags` du build, fourni par
   `tools/version_flag.sh`) pendant `kSplashMs` (4 s) ou jusqu'au premier
   appui. Les lignes reçues pendant ce temps s'appliquent dessous. Le
   simulateur `--headless` s'en passe (captures).
6. `announce_ready()` envoie `# pret (protocole 5, firmware xxxxxxxx)` : les
   8 premiers caractères du SHA-256 de l'ELF, à comparer avec
   `./dev.sh version`.

## Recettes

### Modifier un texte affiché

Les textes sont regroupés dans `namespace text` en tête de
`core/view_model.cpp`. Mettre à jour le test correspondant dans
`test/test_view_model`, puis `./dev.sh shots`.

### Changer les seuils de couleur

Les seuils sont `kWarningPercent` et `kCriticalPercent` dans
`core/view_model.h`, les couleurs `kWarning` et `kCritical` dans
`ui/theme.h`. Les tests `test_*_threshold*` / `test_*_from_*_percent` de
`test/test_view_model` fixent le comportement aux bornes.

### Déplacer un élément de l'écran

Les positions sont des constantes en tête de `ui/screen.cpp` (section « Mise
en page ») ; les couleurs et la taille des anneaux sont dans `ui/theme.h`.
Le texte doit rester dans le disque libre au centre (rayon ~190 px). Vérifier
avec `./dev.sh shots`.

### Ajouter un caractère ou une taille de police

Les polices LVGL intégrées ne couvrent que l'ASCII ; l'interface utilise ses
propres polices. Modifier les plages dans `tools/gen_fonts.sh`, lancer le
script, puis déclarer toute nouvelle taille dans `ui/fonts/fonts.h`. La
police 48 px ne contient que `0-9 % -` pour économiser la flash.

### Ajouter un champ au protocole

1. Le décrire dans `docs/protocole.md` (contrat partagé avec l'hôte).
2. L'ajouter à `Message` / `model.h` et le décoder dans `core/protocol.cpp`.
   Un champ absent ou invalide ne doit jamais devenir une valeur par défaut
   affichée.
3. Tester dans `test/test_protocol`.

### Ajouter un fournisseur

Claude et Copilot sont gérés ; un troisième suit le même chemin :

1. `core/model.h` : nouvelle valeur de `Provider`, augmenter `kProviderCount` ;
   ses fenêtres dans `QuotaReport` (et `ProviderQuotas`, `core/beacon_state.*`).
2. `core/protocol.cpp` : nom JSON dans `parse_provider`, ses fenêtres dans
   `parse_quota`.
3. `core/view_model.cpp` : nom dans `provider_name`, textes d'état dans
   `unavailable_texts`, sa vue (`Screen`) dans `build_view`. `next_provider`,
   `previous_provider` et les points de page l'ajoutent d'office au
   glissement.
4. `ui/` : son logo (`ui/<fournisseur>_logo.*`, sur le modèle de
   `claude_logo` et `copilot_logo`), sa couleur dans `theme.h`, sa vue dans
   `screen.cpp`.
5. Hôte : voir [hote.md](hote.md#ajouter-une-source-de-quotas).

## Tests et validation

| Commande | Vérifie |
|---|---|
| `./dev.sh test` | protocole, état, vue : quotas, Copilot et glissement, liaison, données absentes ou périmées, agents, notifications |
| `./dev.sh scenario scenarios/parcours.txt` | parcours complet dans le simulateur ; captures dans `.pio/captures/` |
| `./dev.sh shots` | régénère les captures de `docs/captures/` |
| `./dev.sh build` | la carte compile |
| `./dev.sh send scenarios/parcours.txt` | même parcours sur la vraie carte, en temps réel |
| `./dev.sh host-test` | programme du PC : lecture des quotas, protocole, liaison, API ([hote.md](hote.md#tests)) |
| `./dev.sh api-test` | collection Bruno contre un `beacon-host -test-api` lancé |
| `./dev.sh sim-port` + `./dev.sh host -test-api` | chaîne complète PC → simulateur par un port série virtuel |
| `./dev.sh all` | compile carte, simulateur et `beacon-host`, puis lance tous les tests |

Après une modification de l'interface : `./dev.sh shots` et regarder les
PNG ; d'une règle de `core/` : `./dev.sh test` ; de `host/` :
`./dev.sh host-test`. Valider au simulateur avant la carte.

Les scénarios (`scenarios/`) sont des fichiers texte : une ligne JSON par
message, plus des commandes `@wait`, `@shot`, `@touch`, `@swipe` et `@quit` (détail
dans l'en-tête de `sim/main_sim.cpp`). Ils servent aux deux cibles :

- **simulateur** (`./dev.sh scenario`, `./dev.sh shots`) : horloge virtuelle,
  une minute de scénario se rejoue en une fraction de seconde, de façon
  déterministe ; `@shot` produit une capture ;
- **carte** (`./dev.sh send`) : temps réel ; `@shot` devient une pause pour
  regarder l'écran, `@touch` et `@swipe` sont ignorés (d'où `show` dans les
  scénarios pour changer de fournisseur).

### Tester sur la carte

```bash
./dev.sh send scenarios/demo.txt        # démonstration : quotas, Copilot, notifications et leurs bips (~1 min 15)
./dev.sh send scenarios/captures.txt    # visite de tous les états (~1 min)
./dev.sh send scenarios/parcours.txt    # seuils, reset, données absentes ou périmées, perte de liaison (~3 min)
./dev.sh send                           # interactif : taper des lignes JSON
```

`send` commence toujours par **redémarrer la carte** (impulsion sur RTS,
comme le « hard reset » d'esptool) : la démonstration ou le test part d'une
carte vide, sans quotas, notifications ni fournisseur choisi laissés par
beacon-host ou un scénario précédent. Il attend ensuite son `# pret`, puis les
4 s de son écran de démarrage, avant le premier message. `-reset=false` garde
l'état de la carte ; derrière `sim-port` (pseudo-terminal, sans lignes de
contrôle), le simulateur n'est pas redémarré. Ouvrir le port, lui, ne
redémarre pas la carte.

Avant de tester, vérifier que la carte tourne bien le dernier firmware : son
message de démarrage `# pret (protocole 5, firmware xxxxxxxx)` doit porter la
même empreinte que `./dev.sh version` (sinon : `./dev.sh upload`). Le
simulateur, lui, annonce simplement `# pret (protocole 5)`.

Le port est détecté par son identifiant USB (Espressif, VID `303A`) ;
`-port` pour le forcer, `-shot-pause 4s` pour changer la pause sur chaque
`@shot` (2 s par défaut). Le moniteur série (`./dev.sh monitor`), `send` et
`beacon-host` ne peuvent pas ouvrir le port en même temps : chacun affiche
lui-même les logs de la carte. `upload`, `monitor`, `flash`, `send` et `host`
mettent en pause le service `beacon-host` installé le temps de leur usage.

Sans carte, `./dev.sh sim-port` donne un port virtuel relié au simulateur :
`./dev.sh send -port /dev/ttys… scenarios/parcours.txt` y rejoue le scénario
en temps réel.
