# CrowPanel 10.1" sur la carte (S23) — conception

## Intention

Faire tourner sur la vraie carte (Elecrow CrowPanel Advanced 10.1" ESP32-P4, **V1.3**) la mise en page faite au simulateur en S21–S22, pour que le critère de l'étape 5 tienne : **sur la carte, on voit ses sessions en direct et on autorise ou refuse une vraie commande d'un agent**. S23 ajoute ce que le simulateur ne pouvait pas avoir : les pilotes (écran DSI, tactile), le haut-parleur, un écran de démarrage, le rétroéclairage, et l'outillage pour compiler et reflasher pendant que le service tourne.

## Buts

- Firmware ESP-IDF 6.1.1 qui compile **le même code** que le simulateur fenêtre : `displays/crowpanel-p4/ui/` et `displays/common/`, sans copie ni `#ifdef` de plateforme dans la mise en page.
- Liaison série par le pont CH340K (UART0, 115 200 bauds) avec `Link`, `hello` identifiant l'unité de façon stable.
- Tactile GT911 comme pointeur LVGL : onglets, glissements, détail, Autoriser / Refuser.
- **Son** : un petit carillon de 2–3 notes par sorte de notification, généré dans le code, joué sur le haut-parleur sans bloquer l'écran.
- **Écran de démarrage** (version du firmware, identifiant, « En attente du serveur… ») jusqu'au premier instantané ; « Déconnecté » ensuite à chaque perte (déjà fait par `Screen`).
- **Rétroéclairage** baissé pendant l'économiseur, plein sinon.
- `./dev.sh firmware crowpanel-p4` (compiler), `./dev.sh flash crowpanel-p4` (compiler, libérer le port du serveur, flasher, rendre le port), `./dev.sh monitor crowpanel-p4` (journal série, même libération).
- Côté serveur : libérer / reprendre **un port** par une route à jeton et la sous-commande `agent-beacon afficheur liberer|reprendre <port>`.
- Doc de la carte dans `docs/afficheurs/crowpanel-p4.md` (matériel, compilation, flashage, son, démarrage), captures de l'écran de démarrage.

## Non-buts

- Wi-Fi, BLE, OTA : transport USB série seulement (v1).
- Réglage du volume ou sourdine sur l'écran : volume fixe modéré ; les sortes se coupent déjà côté serveur (`notifications.*`) et l'écran annonce `sounds` dans son `hello`.
- Son dans le simulateur (il garde « ♪ son : … » sur sa sortie).
- Fichiers audio, carte SD, microphone.
- Gestion d'autres révisions de la carte (V2.0 : codec ES8311, autres broches audio). La V1.3 seulement ; la V2.0 sera une suite si on en a une.
- Rond (S24–S26), même si le code reste réutilisable par lui.

## Anti-buts (échec même si « ça marche »)

- Une autorisation partie sans un appui relâché sur Autoriser (glissement, appui fantôme du GT911, rebond) : jamais d'autorisation implicite. Les règles du détail (`detail_state`, appui relâché seulement) ne changent pas.
- Une ligne du protocole coupée ou mêlée à une ligne de journal sur l'UART : le serveur la jetterait, et une décision serait perdue en silence.
- Le son ou l'I2S qui fige l'écran ou retarde la liaison.
- Un flash raté qui laisse le port libéré pour toujours : le serveur ne reprendrait plus l'écran.
- Une règle d'affichage recopiée dans le firmware (le serveur décide, l'afficheur dessine).

## Contraintes

- Matériel V1.3 relevé à l'essai et dans le dépôt Elecrow ([essai](../../essais/crowpanel-p4.md), dépôt `Elecrow-RD/CrowPanel-Advanced-10.1inch-ESP32-P4-HMI-AI-Display-1024x600-IPS-Touch-Screen`, exemples `example/V1.2/idf-code/` — la V1.3 est une V1.2 avec sérigraphie de certification) :
  - écran MIPI-DSI EK79007 1024×600, `swap_bytes = false` ; rétroéclairage PWM GPIO 31 (LEDC, 30 kHz, code de l'essai) ;
  - tactile GT911 sur I2C SDA 45 / SCL 46, reset 40, interruption 42, deux adresses possibles (code de l'essai) ;
  - **audio : ampli I2S NS4168, sans codec** ; LRCK/WS GPIO 21, BCLK GPIO 22, DOUT GPIO 23, pas de MCLK ; commande de l'ampli GPIO 30, **active à l'état bas** d'après `bsp_audio.c` (à confirmer sur la carte) ; LDO4 (3,3 V) et LDO3 (2,5 V) pris par `esp_ldo_acquire_channel` avant l'I2S (exemple `Lesson12`) ; l'exemple joue en I2S1 maître, mode standard, 16 kHz, 16 bits stéréo (mono recopié sur les deux voies) ;
  - pont CH340K `1A86:7522` ; ouvrir le port ne redémarre pas la carte ; flash à 921 600 bauds (1 500 000 échoue), reset automatique par RTS/DTR.
- ESP-IDF 6.1.1, composants épinglés par `dependencies.lock` (versions de l'essai : `esp_lcd_ek79007` 2.0.2, `esp_lcd_touch_gt911` 1.2.2, `esp_lvgl_port` 2.9.3, `lvgl/lvgl` 9.5.0 — la version que télécharge `dev.sh` pour le simulateur ; les deux bougent ensemble).
- **Une seule configuration de LVGL** : `displays/crowpanel-p4/lv_conf.h`, partagé avec le simulateur (Kconfig de LVGL contourné ; les réglages du poste restent sous `BEACON_SIM`).
- `displays/common/` reste sans cmake ni dépendance, compilé et testé sur le Mac par `./dev.sh test-common`.
- Commentaires, textes et docs en français ; journaux série en ASCII ; outils du poste en Go ou shell, pas de Python à nous (esptool / `idf.py` sont ceux d'IDF) ; `dev.sh` n'installe rien.
- Protocole v1 inchangé : le firmware n'ajoute aucun champ ; `max_bytes` 32 768 comme le simulateur fenêtre.
- Chaque fonctionnalité : code + tests + doc dans le même changement.

## Approches retenues

### Où vit le firmware

| Approche | Pour | Contre |
|---|---|---|
| **A — projet IDF `displays/crowpanel-p4/firmware/`, composant `main` qui compile les sources de `../ui`, `../../common` et des polices par chemins relatifs** (retenue) | `displays/common` inchangé, sans cmake ; un seul endroit qui dit ce que la carte compile | une liste de sources de plus à tenir (à côté de `sim.mk`) |
| B — `displays/common` et `ui/` en composants IDF | idiomatique IDF | du cmake dans du code qui n'en a jamais eu ; rien que A n'offre au rond |
| PlatformIO | — | écarté par l'essai (IDF 6 non suivi, contournements) |

### Reflasher pendant que le service tourne

Une fois le firmware installé, il envoie son `hello` et le serveur garde le port tant que la carte vit : esptool ne peut plus l'ouvrir (`serial` ouvre en exclusif).

| Approche | Pour | Contre |
|---|---|---|
| **A — route à jeton « libérer / reprendre un port », sous-commande `agent-beacon afficheur`, utilisée par `./dev.sh flash` et `monitor`** (retenue) | un seul geste ; le port est rendu même si le flash échoue | une route et une sous-commande de plus |
| B — « Libérer » dans l'onglet Afficheurs à chaque fois | rien à coder | geste oublié = flash refusé « port occupé » |
| C — arrêter le service pendant le flash | aucun code serveur | sessions et demandes en cours perdues |

### Son

Choix de l'auteur : **un carillon de 2–3 notes par sorte, généré dans le code** (plutôt que les bips de `v1.4.0` ou des WAV embarqués). Même ordre d'urgence que les motifs de `v1.4.0` : la permission est la plus marquée, la question un cran en dessous, l'échec grave (descendant), la fin brève et discrète.

## Ce qui est décidé

### Firmware (`displays/crowpanel-p4/firmware/`)

- Projet IDF : `CMakeLists.txt`, `sdkconfig.defaults` (ceux de l'essai, sans les réglages LVGL du Kconfig), `main/idf_component.yml` et `dependencies.lock` (versions de l'essai), `main/` avec le code propre à la carte :
  - `board.*` : alimentation, écran DSI, rétroéclairage, tactile (pilotes de l'essai, en C++ propre et commenté) ;
  - `audio.*` : LDO, I2S, ampli, tâche de lecture ;
  - `serial.*` : UART0 en lecture non bloquante, **écriture par lignes entières sous un verrou**, journal IDF redirigé vers le même écrivain ;
  - `main.cpp` : la boucle.
- **Boucle** (même forme que le simulateur fenêtre) : lire l'UART → `link.feed`, `link.tick` (au moins toutes les 100 ms), `screen.show(link, now)`, `lv_timer_handler`. Une seule tâche possède LVGL, `Link` et `Screen` (règle de l'essai du rond : LVGL sur le cœur qui crée le panneau). Si `esp_lvgl_port` garde sa propre tâche, tout appel LVGL de la boucle passe sous `lvgl_port_lock`.
- **Identité** : `id` = `crowpanel-` + 8 chiffres hexadécimaux tirés de l'adresse MAC (même forme que l'exemple du protocole `rond-3c84a1f0`), `model` `crowpanel-p4`, `firmware` = `git describe` (comme le serveur et le simulateur : en-tête de version écrit par `dev.sh` seulement quand il change), `can_reply` vrai, `sounds` vrai, `sections` celles du simulateur fenêtre, `max_bytes` 32 768.
- Au démarrage, une ligne de journal ASCII `# pret (agent-beacon crowpanel-p4, firmware <version>, id <id>)`, pour vérifier sur la carte que la version flashée est celle de `./dev.sh version`.
- **Journal et protocole** sur le même UART : le serveur ignore toute ligne qu'il ne sait pas lire, mais une ligne de journal glissée au milieu d'une ligne du protocole les rendrait illisibles toutes les deux. Tout passe donc par un écrivain qui sort des lignes entières sous un verrou ; les lignes de journal commencent par `#` ou par le préfixe IDF (`I (…)`), jamais par `{`.
- Réception : tampon du pilote UART dimensionné pour qu'un instantané de 32 Kio (≈ 2,8 s à 115 200 bauds) ne déborde pas entre deux tours de boucle ; une ligne trop longue est déjà jetée entière par `Link`.

### Son

- **`displays/common/chime.*`** (C++17, testé sur le Mac, sans matériel) : le carillon de chaque sorte (`permission`, `question`, `failed`, `done`) en notes (fréquence, durée, silence), et un générateur d'échantillons 16 bits mono (sinus avec attaque et extinction courtes, pour ne pas claquer) qui remplit un tampon par morceaux. Sorte inconnue : aucun son.
- Firmware : `screen.on_sound` dépose la sorte dans une file courte d'une tâche audio (au-delà, ignorée, comme le buzzer de `v1.4.0`) ; la tâche allume l'ampli, écrit les échantillons en I2S, l'éteint après le dernier. Jamais d'attente dans la boucle de l'écran.
- Le carillon de chaque sorte est fixé à l'oreille sur la carte et décrit dans la doc ; volume fixe modéré (amplitude réglée en constante).

### Écran de démarrage et « Déconnecté »

- Dans `ui/` (donc aussi dans le simulateur et les captures) : tant que la liaison n'a jamais reçu d'instantané, `Screen` montre l'écran de démarrage : « Agent Beacon », le modèle, la version du firmware, l'identifiant, « En attente du serveur… » et une ligne d'aide (« Le serveur agent-beacon ouvre ce port tout seul » ou équivalent) ; après une première liaison, la perte montre « Déconnecté » comme aujourd'hui ; un refus du serveur s'affiche comme aujourd'hui.
- `Screen` reçoit l'identité à la construction ou par un réglage (identifiant, modèle, version) ; le simulateur passe la sienne.
- Capture `demarrage` ajoutée aux scénarios du simulateur.

### Rétroéclairage

- `Screen` dit si l'économiseur est allumé (lecture ou rappel `on_saver(bool)`). Le firmware met le rétroéclairage à un niveau bas pendant l'économiseur et au plein sinon ; le niveau bas est une constante réglée à l'œil sur la carte.

### Serveur : libérer un port

- `link.Manager.ReleasePort(path)` : ferme ce qui tient ce port (écran relié, ou attente du `hello`) et le bloque comme « libéré » jusqu'à reprise ou rebranchement — un port vu mais pas encore ouvert est aussi bloqué, pour que le serveur ne s'en empare pas pendant le flash. `ResumePort(path)` lève ce blocage (le port est rouvert à la prochaine réconciliation). `/dev/tty.X` et `/dev/cu.X` désignent le même port, comme pour `ports_exclus`.
- Route à jeton `POST /api/afficheur` `{"op":"liberer"|"reprendre","port":"/dev/cu.…"}` : mêmes règles que `/api/pause` (Bearer d'`acces.json`, tout en-tête `Origin` refusé, JSON seulement) ; port inconnu = 404.
- Sous-commande `agent-beacon afficheur liberer|reprendre <port>` (même lecture d'`acces.json` que `decide`, `dismiss`, `pause`).
- L'onglet Afficheurs montre le port libéré avec sa raison (« libéré pour flasher »), et son bouton « Reprendre » marche comme pour une libération depuis la page.

### `dev.sh`

- `./dev.sh firmware crowpanel-p4` : écrit l'en-tête de version, charge IDF (`load_idf`), `idf.py build` dans `displays/crowpanel-p4/firmware/`.
- `./dev.sh flash crowpanel-p4 [-port p]` : compile ; choisit le port (`-port`, sinon l'unique port `1A86:7522` de `agent-beacon devices`, sinon erreur qui liste les candidats) ; si un serveur tourne (`acces.json` présent et joignable) : `agent-beacon afficheur liberer <port>` ; `idf.py -p <port> -b 921600 flash` ; puis **toujours** `agent-beacon afficheur reprendre <port>` (y compris sur échec et Ctrl-C, par `trap`). Sans serveur : flash direct.
- **Serveur qui tourne mais refuse de libérer** (port pas encore vu par le guetteur USB, 10 s au plus ; service installé plus ancien que la route) : `flash` **refuse**, sans flasher, en affichant la réponse du serveur et la piste (« attendre quelques secondes ou rebrancher », « service plus ancien : `./dev.sh install` »). Flasher quand même serait risqué : esptool n'ouvre pas le port en exclusif, le serveur pourrait l'ouvrir en plein flash (DTR/RTS baissés, octets du chargeur lus) et le casser. La route garde « port inconnu = 404 », avec un corps qui nomme le port ; une route absente (service ancien) répond aussi 404, d'où les deux pistes dans le message. (Mon choix.)
- `./dev.sh monitor crowpanel-p4 [-port p]` : même libération, `idf.py monitor`, reprise à la sortie.
- `./dev.sh doctor` ne change pas (il vérifie déjà IDF, le compilateur esp32p4 et le pilote WCH).

### Vérification

- Tests : `displays/common` (carillons et générateur : notes de chaque sorte, sorte inconnue, pas de saut d'amplitude en début et fin) ; serveur (`ReleasePort` / `ResumePort` sur `net.Pipe` / pty, route `/api/afficheur` avec les refus des autres routes à jeton, sous-commande) ; `./dev.sh test`, `./dev.sh test-common`, `./dev.sh e2e sim`.
- Simulateur : captures de l'écran de démarrage ; les captures existantes inchangées.
- Sur la carte, de bout en bout : flash par `./dev.sh flash crowpanel-p4` avec le service lancé ; ligne `# pret` à la version de `./dev.sh version` ; carte reliée dans l'onglet Afficheurs ; sessions réelles visibles ; une vraie commande d'un agent Claude Code autorisée depuis l'écran, et une autre refusée ; son entendu à l'arrivée de la demande ; débrancher le service → « Déconnecté », relancer → relié ; économiseur → rétroéclairage baissé ; reflash avec le service lancé → port repris sans geste.
- Point matériel à confirmer pendant la session : polarité du GPIO 30 (ampli) ; noté dans la doc de la carte et dans la note d'essai (case « Son (S23) »).
- **La carte est branchée sur le Mac de dev et l'auteur est là** : le plan a des points d'arrêt sur la carte entre les étapes (flash, puis l'auteur regarde, touche, écoute et dit ce qu'il voit) ; rien n'est déclaré fini sur la foi du simulateur seul. Polarité du GPIO 30 : essayée à l'oreille au premier son, puis figée en constante (pas de réglage à l'exécution).
- **Débit** : un instantané de 32 Kio prend ≈ 2,8 s à 115 200 bauds, mais un instantané réel pèse bien moins (quelques Kio). Le plan mesure sur la carte la taille réelle des instantanés et le délai entre un appui sur Autoriser et le `result` affiché. Si ce délai gêne, le repli de S23 est de baisser `max_bytes` (constante du firmware) ; changer la vitesse du lien (le CH340K tient 921 600 au flash, mais `internal/serial` et le protocole fixent 115 200) ou regrouper les instantanés côté serveur sort de S23 et irait en S30. (Mon choix.)

### Doc

- `docs/afficheurs/crowpanel-p4.md` : sections carte (matériel et broches, compilation, flashage et libération du port, journal série, son et carillons, démarrage, rétroéclairage, pièges), captures de démarrage.
- `docs/serveur.md` (route, sous-commande, `ReleasePort`), `docs/interface.md` (liste des routes à jeton, état « libéré pour flasher »), `CLAUDE.md` (commandes `firmware`, `flash`, `monitor`, `afficheur`), `docs/afficheurs/commun.md` (`chime`), `docs/essais/crowpanel-p4.md` (case son cochée, polarité relevée), `ROADMAP.md` (S23).

## Laissé au constructeur

- Découpage exact des fichiers de `main/`, et si `esp_lvgl_port` garde sa tâche (avec verrou) ou si la boucle appelle `lv_timer_handler` elle-même, tant qu'une seule tâche touche LVGL à la fois.
- Moyen de contourner le Kconfig de LVGL pour lire `lv_conf.h` (option du composant, chemin d'inclusion).
- Notes et durées des carillons, amplitude, niveau bas du rétroéclairage (réglés sur la carte, écrits dans la doc).
- Taille du tampon UART, de la file audio, de la pile des tâches.
- Forme de l'API de `Screen` pour l'identité et l'économiseur.
