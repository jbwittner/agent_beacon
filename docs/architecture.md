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

```
 board/main.cpp     sim/main_sim.cpp        plateformes : matériel, horloge, port série
        │                  │
        └──────┬───────────┘
               ▼
            app/            colle : relie les octets reçus, l'état et l'écran
           │     │
           ▼     ▼
         ui/    core/       ui/ : LVGL (placement, polices, couleurs)
           │     ▲          core/ : logique pure, testée
           └─────┘          (ui/ lit les vues calculées par core/)
```

## Arborescence

```
firmware/
├── include/lv_conf.h        configuration LVGL 8
└── src/
    ├── core/                logique pure (C++, ArduinoJson) — testée
    │   ├── model.h            types : fournisseur, fenêtre, instantané
    │   ├── protocol.*         lignes série → Message (docs/protocole.md)
    │   ├── beacon_state.*     liaison + derniers quotas, agents et notifications, temps en paramètre
    │   ├── chime.*            son d'une notification (motif de bips par sorte)
    │   └── view_model.*       état → ce que l'écran doit montrer (textes, gris)
    ├── app/                 colle
    │   ├── app.*              boucle : octets → état → rendu
    │   └── platform.h         services à fournir par chaque plateforme
    ├── ui/                  LVGL
    │   ├── screen.*           objets de l'écran et rendu d'une ScreenView
    │   ├── claude_logo.*      logo Claude animé (la mascotte de Claude Code)
    │   ├── copilot_logo.*     logo Copilot animé
    │   ├── theme.h            couleurs et géométrie
    │   └── fonts/             polices avec accents (générées)
    ├── board/               carte Waveshare
    │   ├── main.cpp           setup()/loop(), services de plateforme
    │   └── drivers/           pilotes de la démo Waveshare, inchangés
    └── sim/                 simulateur SDL2
        └── main_sim.cpp       fenêtre ou mode --headless, services de plateforme
scenarios/                   scénarios rejouables, simulateur ou carte (captures, parcours)
test/                        tests Unity de core/ (pio test -e test)
tools/gen_fonts.sh           régénère ui/fonts/
host/                        outils du PC en Go : docs/hote.md
  cmd/beacon-host/             alimente le Beacon (protocole v5, quotas Claude et Copilot ou API de test, agents en cours et leurs notifications)
  cmd/beacon-send/             rejoue un scénario sur la carte (./dev.sh send)
  cmd/sim-port/                simulateur derrière un port série virtuel (./dev.sh sim-port)
docs/                        protocole, écran, décisions, architecture, hôte
```

## Flux de données

1. La plateforme lit le port série et passe chaque octet à `app_feed()`.
2. `LineAssembler` reconstitue les lignes ; `parse_message()` en fait un
   `Message` typé, sans rien décider.
3. `BeaconState::on_message()` applique le message (instantané de quotas,
   liaison vivante). `BeaconState::tick()` détecte la perte de liaison.
4. À chaque tour, `app_tick()` redessine si l'état a changé (`revision()`) ou
   au moins une fois par seconde pour les comptes à rebours.
5. `build_view()` traduit l'état en `ScreenView` : vue à afficher, textes,
   valeurs grisées. **Toutes les décisions d'affichage sont là**, et donc
   testées.
6. Un appui sur l'écran (`LV_EVENT_CLICKED` sur l'écran, aucun objet n'est
   cliquable) appelle `on_touch()` dans `app/` : si une notification est
   affichée (`shown_notice`), celle-là seule est retirée de la file par son
   numéro (`dismiss_notice`) et la suivante s'affiche ; sinon le fournisseur
   choisi passe au suivant (`next_provider`). L'écran est redessiné tout de
   suite. Tant que la file n'est pas vide, sa notification la plus
   prioritaire passe avant tout le reste dans `build_view`
   (`Screen::Notification`).
   Un message de l'hôte (`message`) passe encore devant (`Screen::Message`) ;
   l'appui le retire en premier (`shown_host_message`).
7. Une notification qui entre en file sonne : `handle_line` prend
   `take_chime()` (la plus urgente de la ligne) et passe son motif
   (`chime_for`) à `platform_chime()`. Sur la carte, une tâche du cœur 0
   (`Buzzer_Loop`) joue les bips sur EXIO8, sans retenir le rendu ; le
   simulateur écrit « [bip] … » sur sa sortie d'erreur.

## Règles à respecter

- **Pas de logique dans `ui/`.** Si un choix dépend de l'état (texte, gris ou
  pas, quelle vue), il va dans `core/view_model.cpp` avec un test.
- **Le temps est un paramètre.** `core/` ne lit jamais l'horloge : on lui
  passe `nowMs`. Les durées se calculent par soustraction non signée, ce qui
  rend le passage à zéro de `millis()` (49 jours) sans effet.
- **Une donnée absente n'est pas zéro.** Chaque valeur porte son drapeau
  `known` / `resetKnown` ; pas de valeur sentinelle.
- **LVGL sur une seule tâche.** Sur la carte, tout ce qui touche LVGL
  s'exécute dans `loop()` (cœur 1). `Driver_Loop` (cœur 0) ne fait qu'interroger
  IMU, RTC et batterie.
- **Pilotes Waveshare inchangés.** `board/drivers/` est la démo du fabricant ;
  on l'appelle, on ne la modifie pas.
- **Français** pour les commentaires et les textes affichés. Les logs série
  restent en ASCII (sans accents) pour tous les terminaux.

## Démarrage de la carte

L'ordre de `setup()` compte :

1. `Driver_Init()` : I2C, puis l'extension d'E/S TCA9554PWR. Les lignes de
   contrôle de l'écran, du tactile, de la carte SD et le buzzer passent par
   elle : elle doit être prête avant eux.
2. `LCD_Init()`, puis `SD_Init()` (la carte SD doit être initialisée après
   l'écran, et réinitialisée si l'écran l'est).
3. `Lvgl_Init()` : les deux tampons de la dalle RGB en PSRAM servent de
   tampons LVGL, avec `full_refresh`.
4. `app_init()` : construit l'écran (et retire le label de démo de `Lvgl_Init`),
   puis montre l'écran de démarrage (`build_splash_view` : nom et
   `BEACON_VERSION`, le `git describe --tags` du build, fourni par
   `tools/version_flag.sh`) pendant `kSplashMs` (4 s) ou jusqu'au premier appui.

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
   `unavailable_texts`, sa vue (`Screen`) dans `build_view`. `next_provider`
   l'ajoute d'office à l'alternance au toucher.
4. `ui/` : son logo (`ui/<fournisseur>_logo.*`, sur le modèle de
   `claude_logo` et `copilot_logo`), sa couleur dans `theme.h`, sa vue dans
   `screen.cpp`.
5. Hôte : voir [hote.md](hote.md#ajouter-une-source-de-quotas).

## Tests et validation

| Commande | Vérifie |
|---|---|
| `./dev.sh test` | protocole, état, vue : toutes les règles de #4, #11, #12, et de Copilot (#5, #6) |
| `./dev.sh scenario scenarios/parcours.txt` | parcours complet dans le simulateur ; captures dans `.pio/captures/` |
| `./dev.sh shots` | régénère les captures de `docs/captures/` |
| `./dev.sh build` | la carte compile |
| `./dev.sh send scenarios/parcours.txt` | même parcours sur la vraie carte, en temps réel |
| `./dev.sh host-test` | programme du PC : lecture des quotas, protocole, liaison, API ([hote.md](hote.md#tests)) |
| `./dev.sh api-test` | collection Bruno contre un `beacon-host -test-api` lancé |
| `./dev.sh sim-port` + `./dev.sh host -test-api` | chaîne complète PC → simulateur par un port série virtuel |

Les scénarios (`scenarios/`) sont des fichiers texte : une ligne JSON par
message, plus des commandes `@wait`, `@shot`, `@touch` et `@quit` (détail
dans l'en-tête de `sim/main_sim.cpp`). Ils servent aux deux cibles :

- **simulateur** (`./dev.sh scenario`, `./dev.sh shots`) : horloge virtuelle,
  une minute de scénario se rejoue en une fraction de seconde, de façon
  déterministe ; `@shot` produit une capture ;
- **carte** (`./dev.sh send`) : temps réel ; `@shot` devient une pause pour
  regarder l'écran, `@touch` est ignoré.

### Tester sur la carte

```bash
./dev.sh send scenarios/demo.txt        # démonstration : quotas, Copilot, notifications et leurs bips (~1 min 15)
./dev.sh send scenarios/captures.txt    # visite de tous les états (~1 min)
./dev.sh send scenarios/parcours.txt    # parcours #11/#12 : seuils, reset, perte de liaison (~3 min)
./dev.sh send                           # interactif : taper des lignes JSON
```

Avant de tester, vérifier que la carte tourne bien le dernier firmware : son
message de démarrage `# pret (protocole 5, firmware xxxxxxxx)` doit porter la
même empreinte que `./dev.sh version` (sinon : `./dev.sh upload`). Le
simulateur, lui, annonce simplement `# pret (protocole 5)`.

Le port est détecté par son identifiant USB (Espressif, VID `303A`) ;
`-port` pour le forcer, `-shot-pause 4s` pour changer la pause sur chaque
`@shot` (2 s par défaut). Le moniteur série (`./dev.sh monitor`), `send` et `beacon-host` ne
peuvent pas ouvrir le port en même temps : chacun affiche lui-même les logs de
la carte.

Sans carte, `./dev.sh sim-port` donne un port virtuel relié au simulateur :
`./dev.sh send -port /dev/ttys… scenarios/parcours.txt` y rejoue le scénario
en temps réel.
