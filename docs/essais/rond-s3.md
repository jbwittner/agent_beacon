# Essai : écran rond en ESP-IDF (ESP32-S3)

8 décembre 2026 · session S4 de la [feuille de route](../../ROADMAP.md)

## Verdict

**Le rond Waveshare ESP32-S3-Touch-LCD-2.1 marche en ESP-IDF 6.1.1 + LVGL 9.5, avec les pilotes de l'exemple Arduino Waveshare portés à la main.** Écran ST7701 480×480, tactile CST820, extenseur TCA9554, buzzer et liaison série dans les deux sens marchent. Les mêmes versions et le même outil (`idf.py`) que pour le [CrowPanel](crowpanel-p4.md) suffisent : un seul ESP-IDF pour les deux firmwares.

Deux pièges, tous deux réglés :

- **l'image saute pendant les redessins** tant que LVGL ne tourne pas sur le même cœur que l'interruption de l'écran (voir plus bas) ;
- **certains réglages de cache et de PSRAM bloquent le démarrage**, au point de ne plus pouvoir reflasher par l'USB sans le bouton BOOT.

Le code de l'essai est gardé dans [`essais/rond-s3/`](../../essais/rond-s3/) : ses pilotes servent de point de départ à S26.

| Critère | Résultat |
| --- | --- |
| Puce | ESP32-S3 **révision v0.2**, flash 16 Mo en QIO, PSRAM octale 8 Mo à 80 MHz |
| Écran | ST7701 initialisé en SPI 3 fils, puis RGB 16 bits à 16 MHz, deux tampons plein écran en PSRAM, bounce buffer de 10 lignes ; couleurs justes sans inversion d'octets |
| Rétroéclairage | GPIO6 en MLI (LEDC 20 kHz, 10 bits) |
| Tactile | CST820 en I2C à 0x15 (identifiant de puce 0xB7) ; coordonnées brutes = écran, aucun axe à inverser ni échanger (gauche x=59, droite x=441, haut y=74, bas y=451, centre (262, 261)) |
| Extenseur | TCA9554 à 0x20 : EXIO1 reset écran, EXIO2 reset tactile, EXIO3 CS écran, EXIO4 CS carte SD, EXIO8 buzzer |
| Buzzer | actif, marche/arrêt seulement ; durée tenue par une minuterie `esp_timer` |
| Série Mac → carte | ligne de 1 433 octets reçue intacte (tampon de réception de 8 Ko) |
| Série carte → Mac | `printf` sur la console USB Serial/JTAG |
| USB | **USB natif** de l'ESP32-S3 (Serial/JTAG), VID `0x303A`, PID `0x1001`, port `/dev/cu.usbmodem101` sous macOS |
| Ouverture du port | **redémarre la carte** si DTR/RTS bougent (`cat`, pyserial) ; beacon-host, qui les tient bas, ne la redémarre pas |
| Flashage | `idf.py flash` : 607 Ko en 1,8 s, 4,4 s en tout, reset automatique par l'USB natif |
| Mémoire libre en marche | ~252 Ko de RAM interne, ~7,1 Mo de PSRAM (avec deux tampons plein écran) |

Versions : ESP-IDF 6.1.1 (`~/esp/esp-idf`, Python 3.14), `esp_lvgl_port` 2.9.3, LVGL 9.5.0, macOS 27.0.1. Aucun composant pour le ST7701, le CST820 ou le TCA9554 : les trois pilotes tiennent en une centaine de lignes dans `main.c`.

## Montage de l'essai

Un seul fichier, [`main.c`](../../essais/rond-s3/main/main.c), qui reprend les pilotes de l'exemple Arduino Waveshare (`firmware/src/board/drivers/`). Dans l'ordre :

1. Console USB Serial/JTAG avec un tampon de réception de 8 Ko, branchée sur l'entrée standard.
2. Bus I2C (SDA 15, SCL 7) et TCA9554 : toutes les sorties à 1 sauf le buzzer.
3. ST7701 : reset par EXIO1, puis la séquence d'initialisation de Waveshare envoyée en SPI 3 fils (SPI2, MOSI 1, CLK 2, CS par EXIO3, 9 bits : 1 bit commande/donnée + 8 bits).
4. Panneau RGB : mêmes réglages que l'exemple Arduino (PCLK 16 MHz, porches, broches, deux tampons en PSRAM, bounce buffer de 10 lignes).
5. CST820 : reset par EXIO2, mise en veille automatique coupée, lecture de l'identifiant ; puis lecture de 6 octets à partir du registre 0x01 à chaque passage de LVGL.
6. `esp_lvgl_port` : tâche LVGL sur le cœur 0, écran RGB en `full_refresh` dans les tampons du panneau (`avoid_tearing`, `bb_mode`), tactile lu à chaque passage.
7. Page de test : titre, versions (IDF, révision de puce, PSRAM, LVGL), dernier toucher, dernière ligne reçue, un bouton « Bip » (80 ms de buzzer et un compteur), quatre aplats rouge, vert, bleu, blanc et une pastille sous le doigt.
8. Console : chaque ligne reçue est renvoyée (`# recu N octets: …`) et affichée ; `bipNNN` fait sonner N ms ; un `# tick` toutes les 5 s avec la mémoire libre.

Compiler et flasher (composants épinglés par `dependencies.lock`) :

```bash
export PATH=/etc/profiles/per-user/$USER/bin:$PATH   # un Python avec ses certificats, voir la note CrowPanel
. ~/esp/esp-idf/export.sh
cd essais/rond-s3 && idf.py set-target esp32s3 && idf.py -p /dev/cu.usbmodem101 build flash
```

Le compilateur Xtensa de l'ESP32-S3 s'installe à part : `~/esp/esp-idf/install.sh esp32s3`.

![Page de test](rond-s3/page-test.jpg)

## Constats

### L'image saute pendant les redessins

Au premier essai, toucher l'écran faisait sauter l'image : d'une image à l'autre, tout le contenu glissait sur le côté ou apparaissait en double, décalé vers le bas. Le tactile n'y était pour rien : chaque toucher déplace la pastille, et LVGL redessine alors tout l'écran.

![Image décalée et doublée pendant un toucher](rond-s3/saut-image.jpg)

L'écran RGB n'a pas de mémoire : l'ESP32-S3 doit lui envoyer chaque image en continu. Avec un bounce buffer, une interruption recopie la PSRAM, quelques lignes à la fois, dans un petit tampon en RAM interne que le DMA envoie à l'écran. Si cette copie prend du retard, le DMA envoie des lignes périmées et l'image se décale.

C'est ce qui se passait. L'interruption de l'écran est installée sur le cœur qui crée le panneau. Ici c'était le cœur 0 (`app_main`), alors que LVGL tournait sur le cœur 1. Pendant un redessin, les deux cœurs se disputaient la PSRAM : LVGL écrit l'image entière pendant que l'interruption la lit, et la copie prend du retard.

Le firmware Arduino ne saute pas, parce que tout y tourne sur le cœur 1 : le panneau est créé dans `setup()`, LVGL tourne dans `loop()`. Quand l'interruption copie, le rendu est suspendu et la PSRAM lui appartient.

**Remède : la tâche LVGL tourne sur le même cœur que celui qui crée le panneau** (`task_affinity = 0` ici). Vérifié sur la carte : plus aucun saut. Le firmware garde aussi `CONFIG_LCD_RGB_RESTART_IN_VSYNC=y`, le réglage du firmware Arduino, qui relance le DMA à chaque image. Seul, il ne suffisait pas. Avec, un décalage éventuel ne dure qu'une image.

Les réglages du sdkconfig liés à l'écran ont été comparés à ceux du firmware Arduino-ESP32 (variante `qio_opi`) : cache de données 32 Ko en lignes de 32 octets, PSRAM octale à 80 MHz, GDMA en IRAM, `RESTART_IN_VSYNC`. Ils sont identiques.

### Démarrage bloqué par les réglages de cache et de PSRAM

Les exemples Espressif pour les écrans RGB conseillent d'exécuter le code depuis la PSRAM (`CONFIG_SPIRAM_XIP_FROM_PSRAM`, ex-`SPIRAM_FETCH_INSTRUCTIONS` / `SPIRAM_RODATA`) et de passer le cache de données en lignes de 64 octets (`CONFIG_ESP32S3_DATA_CACHE_LINE_64B`). Avec les deux, la carte s'arrête juste après « Loaded app » : plus de console, et plus de reflashage par l'USB, puisque l'USB natif dépend du programme.

Pour sortir de là : maintenir le bouton BOOT, débrancher puis rebrancher l'USB, flasher, puis rebrancher sans BOOT. Après un flash fait en mode BOOT, la carte reste en mode programmation tant qu'on ne la rebranche pas.

Le firmware Arduino n'utilise aucun des deux réglages, et l'essai s'en passe. On ne sait pas lequel des deux bloque. À ne pas réactiver sans le bouton BOOT sous la main.

### Liaison série

- L'USB natif sert à la fois au flashage (reset automatique) et à la console : rien à câbler, pas de pilote sur macOS. Le VID `0x303A` est celui d'Espressif. Comme pour le pont du CrowPanel, il ne suffit pas à reconnaître le rond : seul le `hello` le fait.
- Ouvrir le port avec un outil qui fait bouger DTR/RTS (`cat`, pyserial) redémarre la carte. beacon-host, qui les tient bas, ne la redémarre pas : la carte est alors peut-être démarrée depuis longtemps. La conséquence pour le protocole est la même que sur le CrowPanel : renvoyer le `hello` tant que le serveur ne s'est pas manifesté.
- Pour suivre la console pendant un essai, garder une seule écoute ouverte du début à la fin : chaque ouverture redémarre la carte et perd ce qui précède.

### Portage des pilotes Arduino

- **ST7701** : la séquence d'initialisation est recopiée telle quelle. Le SPI 3 fils passe par le pilote SPI d'IDF en mode 9 bits (1 bit de commande, 8 bits d'adresse, aucune donnée pour une commande seule). Le CS est une sortie de l'extenseur : il est tenu à la main autour de la séquence.
- **CST820** : une lecture I2C de 6 octets suffit (geste, nombre de points, X et Y sur 12 bits). Le relâché est bien signalé, contrairement au GT911 du CrowPanel.
- **TCA9554** : on garde une copie de l'état des sorties en mémoire, ce qui évite de relire le registre avant chaque écriture.
- **Buzzer** : il est derrière l'extenseur, donc sur l'I2C. On l'arrête depuis une minuterie `esp_timer`, sans tâche dédiée. Dans S26, la minuterie et LVGL devront partager le bus I2C proprement (verrou du pilote `i2c_master`).
- **LVGL 9 / `esp_lvgl_port`** : `lvgl_port_add_disp_rgb` avec `avoid_tearing` dessine directement dans les tampons du panneau, comme le firmware actuel (`esp_lcd_rgb_panel_get_frame_buffer`). En IDF 6, `esp_lvgl_port` 2.9.3 utilise l'évènement `on_frame_buf_complete` en mode bounce buffer. Le tactile est créé à la main (`lv_indev_create`) : pas de composant `esp_lcd_touch` pour le CST820.

## Reste à faire

- [ ] Carte SD (EXIO4) : non essayée, inutile au firmware actuel.
- [ ] IMU, RTC et batterie (tâche `Driver_Loop` du firmware actuel) : non portés ; le firmware actuel ne les affiche pas.
- [ ] Mesurer le temps de rendu d'une image LVGL 9 en `full_refresh` : l'essai n'a montré aucune lenteur, sans chiffre.

## Recalage

Le portage tient en une session. Les trois pilotes sont petits, et les seules surprises ont été des réglages : les cœurs, le cache et la PSRAM. Avec le CrowPanel ([S3](crowpanel-p4.md)), tout le matériel des deux firmwares est acquis en ESP-IDF 6.1.1 + LVGL 9.5 avec `idf.py`.

L'estimation de ~9 sessions firmware tient. Le gros du travail restant est l'interface (S21–S22, S24–S25), qui se fait au simulateur, et non les pilotes. Le risque principal sur le rond reste la bande passante de la PSRAM. Toute tâche lourde ajoutée sur le cœur 1, ou un rendu plus coûteux, doit être vérifié sur la carte, et pas seulement au simulateur.
