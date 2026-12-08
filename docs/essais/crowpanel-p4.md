# Essai : allumage du CrowPanel Advanced 10.1" (ESP32-P4)

8 décembre 2026 · session S3 de la [feuille de route](../../ROADMAP.md)

## Verdict

**La carte s'allume en ESP-IDF + LVGL 9 avec les pilotes des exemples Elecrow, à une correction près.** Écran MIPI-DSI EK79007 1024×600, tactile GT911 et liaison série dans les deux sens marchent du premier coup ; les couleurs, elles, sortent fausses tant qu'on garde le `swap_bytes = true` des exemples (voir plus bas). Le code de l'essai est gardé dans [`essais/crowpanel-p4/`](../../essais/crowpanel-p4/) : ses pilotes servent de point de départ à S23.

**Outil de compilation : `idf.py` direct, enveloppé par `dev.sh`.** PlatformIO compile l'essai, mais seulement en IDF 5.5.4 et après trois contournements, et il a cassé au passage le build du rond (détails plus bas). Le test en ESP-IDF 6.1.1 avec `idf.py` reste à faire : la version d'IDF des firmwares sera fixée après.

**Détection USB : le port passe par un pont WCH CH340K** (VID `0x1A86`, PID `0x7522`), pas par l'USB natif du P4. Ce VID/PID est celui d'une puce générique qu'on trouve sur beaucoup d'autres montages : il ne suffit pas à reconnaître le CrowPanel, seul le `hello` le fait. Sur macOS il faut un pilote (copie vérifiée dans [`tools/pilotes/`](../../tools/pilotes/README.md)).

| Critère | Résultat |
| --- | --- |
| Puce | ESP32-P4 **révision v1.3**, quartz 40 MHz, flash 16 Mo, PSRAM hex 32 Mo |
| Écran | EK79007 en MIPI-DSI 2 lignes à 900 Mbit/s, horloge DPI 51 MHz, RGB565, rétroéclairage MLI sur GPIO31 |
| Couleurs | justes avec `swap_bytes = false` ; inversées avec le réglage des exemples Elecrow |
| Tactile | GT911 en I2C (SDA 45, SCL 46, RST 40, INT 42), adresse 0x5d ; coordonnées brutes = écran, de (18, 4) à (1003, 597), aucun axe à inverser ni échanger |
| Série Mac → carte | lignes de 1 447 octets reçues intactes (tampon de réception de 8 Ko) ; un octet parasite en tête à l'ouverture du port |
| Série carte → Mac | `printf` sur la console (UART0 par le CH340K), 115 200 bauds |
| Ouverture du port | **ne redémarre pas la carte** (macOS + pilote WCH) |
| Flashage | 921 600 bauds : 690 Ko en 8 s ; 1 500 000 bauds échoue (« The chip stopped responding ») |
| Reset automatique | oui, par RTS/DTR du pont (esptool) |
| Port sous macOS | `/dev/cu.wchusbserial10` (le numéro suit l'emplacement USB) |
| Mémoire libre en marche | ~473 Ko de RAM interne, ~24 Mo de PSRAM (avec deux tampons plein écran) |

Versions : macOS 27.0.1, PlatformIO Core 6.1.19, pioarduino 55.03.38-1 (ESP-IDF 5.5.4), `esp_lcd_ek79007` 1.0.2, `esp_lcd_touch_gt911` 1.1.3, `esp_lvgl_port` 2.6.0, LVGL 9.1.0, pilote WCH CH34xVCPDriver 2.1.

## Montage de l'essai

Un seul fichier, [`main.c`](../../essais/crowpanel-p4/main/main.c), repris de la leçon 09 des exemples Elecrow V1.2 ([dépôt](https://github.com/Elecrow-RD/CrowPanel-Advanced-10.1inch-ESP32-P4-HMI-AI-Display-1024x600-IPS-Touch-Screen), `example/V1.2/idf-code`), dans l'ordre :

1. LDO internes : canal 3 à 2,5 V (PHY MIPI-DSI), canal 4 à 3,3 V.
2. Bus I2C et GT911 (deux adresses possibles selon la séquence de reset : la seconde est essayée si la première échoue).
3. Bus MIPI-DSI, panneau EK79007.
4. `esp_lvgl_port` : tâche LVGL, écran DSI (deux tampons plein écran en PSRAM), tactile en mode événement (réveil sur l'interruption du GT911).
5. Page de test : titre, versions (IDF, révision de puce, PSRAM, LVGL), dernier toucher, dernière ligne reçue, un bouton compteur et quatre aplats rouge, vert, bleu, blanc.
6. Console : pilote UART installé pour lire l'entrée standard ; chaque ligne reçue est renvoyée (`# recu N octets: …`) et affichée ; un `# tick` toutes les 5 s avec la mémoire libre.

Le même dossier se compile avec PlatformIO (`pio run -e idf55`) ou `idf.py` (`main/`, `CMakeLists.txt`, `sdkconfig.defaults`, `dependencies.lock`).

![Page de test, couleurs justes](crowpanel-p4/ecran-ok.jpg)

## Constats

### Couleurs : octets inversés avec le réglage Elecrow

Les exemples Elecrow V1.2 passent `swap_bytes = true` à `esp_lvgl_port`. Sur cette carte, chaque pixel RGB565 arrive alors avec ses deux octets inversés : le rouge `0xF800` s'affiche `0x00F8` (bleu), le vert `0x07E0` devient `0xE007` (magenta), le bleu `0x001F` devient `0x1F00` (vert), le fond sombre `0x10141C` devient lavande, et le texte est strié par les bits de poids faible. Avec `swap_bytes = false`, tout est juste. L'inversion d'octets sert aux écrans SPI ; un écran DSI en mode vidéo lit le tampon tel quel. C'est vraisemblablement le « problème d'ordre des lignes de données » signalé par un testeur sur une carte V1.1.

![Octets inversés : rouge en bleu, vert en magenta, bleu en vert](crowpanel-p4/octets-inverses.jpg)

### Tactile

Le GT911 répond dès le démarrage (identifiant « 911 », configuration 65). En mode événement, la puce ne signale pas toujours le relâché : un code qui attend « relâché puis appuyé » pour détecter un nouvel appui en rate. LVGL n'est pas gêné (il traite appui, glissé et relâché correctement) ; pour une trace brute, un trou de plus de 150 ms entre deux lectures marque un nouvel appui.

### Liaison série

- Le CH340K est un pont vers l'UART0 du P4 : la console ESP-IDF par défaut (UART) suffit, rien à régler côté USB.
- **Ouvrir le port ne redémarre pas la carte**, comme sur le rond. Conséquence pour le protocole (S8, S19) : quand le serveur ouvre le port, la carte est peut-être démarrée depuis longtemps et a déjà envoyé son `hello` ; elle doit le renvoyer tant que le serveur ne s'est pas manifesté (ou périodiquement), puisque le serveur n'écrit rien avant d'avoir reconnu un `hello`.
- Un octet parasite arrive en tête de la première ligne après l'ouverture : la lecture doit ignorer ce qui précède le premier saut de ligne, ou rejeter une ligne invalide sans conséquence.

### Révision de puce

La puce est en révision v1.3. ESP-IDF 5.5 vise par défaut les puces v3.x : il faut `CONFIG_ESP32P4_SELECTS_REV_LESS_V3=y` (et `CONFIG_ESP32P4_REV_MIN_100=y`), comme dans les exemples Elecrow, sinon l'édition de liens échoue (« memory region `sram_low' not declared », symboles `_bss_start` introuvables). Deux avertissements de l'éditeur de liens sur `sram_low` / `sram_high` restent même avec le bon réglage ; le programme tourne normalement.

### PlatformIO contre `idf.py`

| Problème rencontré avec PlatformIO | |
| --- | --- |
| pioarduino 54.03.21-2 (IDF 5.4.2) | ne compile pas : `No module named 'SCons.Tool.FortranCommon'` ; deux versions de SCons (4.8.1 et 4.11.1) installées l'une sur l'autre dans le même emplacement partagé |
| Carte `esp32-p4-evboard` | vise la puce d'ingénierie, mais le sdkconfig généré choisit la révision v3 : édition de liens cassée sans le réglage ci-dessus |
| IDF 6.x | la plateforme pioarduino 61.04.00 exige PlatformIO Core ≥ 6.2.0 (installé : 6.1.19) |
| Emplacements partagés | `~/.platformio/packages/framework-espidf`, `tool-scons` et la plateforme `espressif32` sont uniques pour tous les projets : installer celle du P4 a remplacé celle du rond, et la « stable » de pioarduino, désormais réservée à Core ≥ 6.2.0, ne se réinstalle plus. Le build du rond est cassé depuis (accepté : le rond est réécrit en S24–S26). |
| Vitesse de flashage | 1 500 000 bauds par défaut, trop pour le CH340K (`upload_speed = 921600` dans l'essai) |

`idf.py` n'a aucun de ces problèmes par construction : une installation d'IDF par version (`~/esp/esp-idf`), choisie à l'appel, composants épinglés par `dependencies.lock`. C'est aussi l'outil des exemples Elecrow et de la documentation d'Espressif. Coût : l'auteur installe ESP-IDF lui-même (deux commandes), et `dev.sh` charge `export.sh` avant de compiler.

### Firmware d'usine

Relevé avant d'être écrasé (aucune sauvegarde faite) : démo `esp_brookesia_demo` 1.0.1 d'Elecrow, compilée en ESP-IDF v5.5, PSRAM à 200 MHz, EK79007 1.0.4, batterie lue par le P4. La radio passe par le coprocesseur ESP32-C6 en SDIO (`esp_hosted`, coprocesseur en 2.12.0) ; on n'y touche pas.

## Reste à faire

- [ ] Compiler et flasher l'essai en **ESP-IDF 6.1.1** avec `idf.py` (installation par l'auteur) : composants Elecrow compatibles ou non, version d'IDF retenue pour les deux firmwares.
- [ ] Relever la révision imprimée sur la carte (V1.0 / V1.1 / V1.2), pour dire à quelles cartes s'applique `swap_bytes = false`.
- [ ] Son (S23) : le P4 a un codec audio en I2S (haut-parleur), pas un buzzer ; non essayé.

## Recalage

L'allumage tient dans une session malgré les détours de PlatformIO : écran, tactile et série du CrowPanel sont acquis pour S21–S23. L'estimation de ~9 sessions firmware tient pour le CrowPanel ; elle sera revue après l'essai du rond (S4), le plus incertain (pilotes Arduino à porter).
