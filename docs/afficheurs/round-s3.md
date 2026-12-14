# Écran rond Waveshare 2,1" (ESP32-S3, 480×480)

Le petit écran d'Agent Beacon : les quotas d'un fournisseur à la fois en anneaux, ses agents, et (S25) les notifications en plein écran. Il ne répond pas aux permissions (`can_reply` faux). Son code vit dans [`displays/round-s3/`](../../displays/round-s3/) ; ce qu'il partage avec le CrowPanel (protocole, liaison, pages, mascottes, simulateur) est dans [`displays/common/`](commun.md).

État : **sur la carte** (S26), après le simulateur (S24–S25). La refonte montrée sur maquettes et validée ([conception](../superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md#et-lécran-rond)) est faite : une page par fournisseur avec ses anneaux colorés par niveau, points de page, glissement, page Agents, mascottes, pause (S24) ; notifications plein écran en file, un appui = la suivante, sons, message du serveur, écran de démarrage, « Déconnecté » et refus (S25). Le firmware ESP-IDF (S26) compile la même mise en page et la fait tourner sur la carte.

## Organisation

| Chemin | Rôle |
| --- | --- |
| `lv_conf.h` | réglages de LVGL 9.5, ceux du CrowPanel (RGB565, Montserrat 48 de LVGL) ; ceux du poste sous `BEACON_SIM`, le tas de LVGL de la carte (2 Mio en PSRAM, comme le CrowPanel) dans son `#else` ; le firmware (S26) le lit aussi |
| `ui/` | la mise en page : `screen.*` (pages, points de page, glissement, anneau de pause, ce qui passe devant les pages), `notice_view.*` (notifications plein écran), `cover.*` (plein écran à mascottes : démarrage, message, Déconnecté, refus), `saver_view.*` (économiseur), `page_quota.*` (page d'un fournisseur), `page_agents.*` (page Agents), `layout.*` (géométrie, pastilles, rangée « en cours / attend »), `hello.h` (le `hello` de la carte et du simulateur) ; LVGL et `displays/common` seulement, ni pilote, ni SDL, ni port |
| `ui/fonts/` | polices Montserrat Medium 16, 20, 28 avec les accents et les symboles `LV_SYMBOL_*` (`./dev.sh fonts round-s3`, une taille par ligne de `tailles`) ; le grand pourcentage est la Montserrat 48 de LVGL (ASCII : chiffres, espace, %) |
| `sim/main.cpp` | le simulateur : branche `ui/` (480×480, cadran rond, son `hello`) au simulateur commun `displays/common/host/lvgl_sim.*` |
| `firmware/` | le firmware de la carte (projet ESP-IDF) : `main/board.*` (extenseur, écran, rétroéclairage, tactile, buzzer, LVGL), `main/serial.*` (USB natif vers le Mac, journal et protocole par lignes entières), `main/main.cpp` (la boucle) ; il compile `ui/` et `displays/common/` tels quels |

Le `hello` ([`ui/hello.h`](../../displays/round-s3/ui/hello.h), vérifié contre [`protocol/examples/hello-round-s3.json`](../../protocol/examples/hello-round-s3.json) par les tests C++) annonce `quotas`, `agents`, `notifications`, `requests` (comptes à rebours des demandes) et `sessions` (page Agents), 16 384 octets, sons, pas de réponse.

## Simulateur

```bash
./dev.sh sim round-s3                        # fenêtre 480×480 reliée au serveur en marche
./dev.sh captures round-s3 -o docs/afficheurs/round-s3 displays/scenarios/rond.txt
./dev.sh captures round-s3 -o docs/afficheurs/round-s3 displays/scenarios/rond-etats.txt
```

Même simulateur que le CrowPanel ([fenêtre, captures, options](crowpanel-p4.md#simulateur)), avec ces défauts : identifiant `sim-round-s3`, modèle `round-s3`, 16 384 octets, sans réponse. La souris fait le doigt : glisser bouton enfoncé change de page. Dans les captures, les coins hors du cadran sont transparents (la dalle ne les montre pas), ce qui vérifie au passage que rien ne déborde du disque. Compilation : comme le [CrowPanel](crowpanel-p4.md#compilation-sur-le-poste) (`.build/sim-round-s3/`, même LVGL, même `displays/sim.mk`).

## Mise en page

```mermaid
flowchart LR
    C["Claude<br/>(5 h, 7 jours)"] -- "glisser à gauche" --> P["Copilot<br/>(mois)"]
    P -- "glisser à gauche" --> A["Agents"]
    A -- "glisser à droite" --> P
    P -- "glisser à droite" --> C
```

- **Une page par fournisseur** de la rubrique `quotas`, dans l'ordre du serveur (Claude, Copilot, puis les autres), puis la page **Agents**. Les **points de page** en haut disent où l'on est (aucun avec une seule page). Un **glissement** horizontal passe à la voisine, sans boucler (comme les onglets du CrowPanel, `displays/common/pager.*`).
- La page choisie **reste** jusqu'au glissement suivant, même d'un instantané à l'autre, comme sur l'ancien rond ; elle ne revient à la première que si elle disparaît de l'instantané.
- La page n'est reconstruite que si ce qu'elle montre change (la mascotte ne repart pas de zéro à chaque instantané) ; les comptes à rebours de la page Agents avancent sur place.

### Page d'un fournisseur

| | |
| --- | --- |
| <img src="round-s3/rond-claude.png" width="240" alt="Claude"> | **Claude.** Anneau extérieur épais : la fenêtre 5 h ; intérieur fin : 7 jours. Longueur = `arc` du serveur, **couleur = niveau** (`normal` vert, `warning` orange, `critical` rouge, gris sinon). Mascotte et nom, puis les agents de ce fournisseur : pastille verte « 1 en cours », cloche orange « 1 attend ». Au centre, la valeur, la légende du serveur suivie de « utilisé » (dans la couleur du niveau, comme son anneau), le reset ; en bas le minuteur de la prochaine mesure et le bandeau « données de test » s'il y a lieu. |
| <img src="round-s3/rond-copilot.png" width="240" alt="Copilot"> | **Copilot.** Un seul anneau, le mois : valeur, légende, compteur de crédits, reset. |
| <img src="round-s3/rond-seuils.png" width="240" alt="Niveaux"> | **Niveaux.** 5 h à 85 % : orange ; 7 jours à 96 % : rouge. Le seuil est celui du serveur (pourcentage arrondi) : l'écran ne recalcule rien. La valeur reste écrite, la couleur n'est jamais seule à porter le signal. |
| <img src="round-s3/rond-copilot-critique.png" width="240" alt="Copilot critique"> | **Critique.** Copilot en dépassement (108 %, anneau plein) : rouge, mascotte aux yeux fâchés. |
| <img src="round-s3/rond-perime.png" width="240" alt="Mesure ancienne"> | **Mesure ancienne** (plus de 20 min, niveau `stale`) : anneaux et légendes gris, valeurs gardées, mascotte grise et immobile ; le minuteur dit l'âge. |
| <img src="round-s3/rond-jeton-expire.png" width="240" alt="Jeton expiré"> | **Jeton de Claude expiré** (`detail` sans `title`) : la dernière mesure reste, avec ses niveaux ; l'avertissement en orange à la place du minuteur, l'âge de la mesure dessous. Lancer `claude` dans un terminal le renouvelle. |
| <img src="round-s3/rond-illisible.png" width="240" alt="Quota illisible"> | **Quota illisible** : le message du serveur (`title`, `detail`) à la place des valeurs, anneaux vides. |
| <img src="round-s3/rond-attente.png" width="240" alt="Rien de mesuré"> | **Rien encore mesuré** : « En attente de données », mascotte grise. |
| <img src="round-s3/rond-pause.png" width="240" alt="Pause"> | **Pause** : points orange au bord du cadran et « EN PAUSE » sous le nom, sur toutes les pages (les nombres seuls à côté, faute de place). |

La mascotte suit la règle commune ([CrowPanel](crowpanel-p4.md#mise-en-page)) : elle bouge quand un agent de son fournisseur travaille, montre « ! » quand l'un attend, se fâche (Copilot) sur un quota critique, grise sur une mesure ancienne ou absente, immobile sinon.

### Page Agents

| | |
| --- | --- |
| <img src="round-s3/rond-agents.png" width="240" alt="Agents"> | **Agents en cours**, dans l'ordre du serveur (qui attend d'abord) : pastille du fournisseur, titre de la session (sans les détails de session : l'outil et son origine), et à droite la durée ou, pour qui attend, le compte à rebours de sa demande (cloche orange). En bas, ce qui n'a pas de ligne : « +N au repos ». |
| <img src="round-s3/rond-agents-plein.png" width="240" alt="Agents, page pleine"> | **Page pleine** : cinq lignes, puis « +3 en cours · +1 au repos » (et « +N autres » pour les sessions retirées par le serveur pour tenir dans la taille). |
| <img src="round-s3/rond-agents-compteurs.png" width="240" alt="Sans la rubrique sessions"> | **Rubrique `sessions` décochée** dans la fiche de l'écran : une ligne par fournisseur avec ses compteurs. |
| <img src="round-s3/rond-agents-vide.png" width="240" alt="Aucun agent"> | **Aucun agent en cours.** |

### Notifications

Quand une notification est dans la file (rubrique `notifications`), elle passe devant les pages, quelle que soit la page choisie : la plus urgente d'abord, dans l'ordre du serveur (permission, question, échec, fin, puis la plus ancienne). Tout l'écran prend la couleur de sa sorte, textes en encre sombre, pour se voir de loin.

| | |
| --- | --- |
| <img src="round-s3/rond-notif-permission.png" width="240" alt="Autorisation demandée"> | **Autorisation demandée** dans Claude Code alors que Copilot est choisi. Sur la pastille sombre : la mascotte du fournisseur (« ! » pour ce qui attend) et l'origine. Puis le titre, la session, le début de la commande, « depuis 1 min » ; l'anneau au bord se vide jusqu'à ce que le serveur rende la main à l'outil (`remaining_s` de la demande). « +2 » : deux autres attendent derrière. |
| <img src="round-s3/rond-notif-question.png" width="240" alt="Question posée"> | **Après un appui** : la permission est acquittée (`dismiss`), la question d'opencode s'affiche aussitôt, sans attendre l'instantané suivant. |
| <img src="round-s3/rond-notif-termine.png" width="240" alt="Terminé"> | **Terminé**, vert, « il y a 25 min », sans anneau (pas de demande). Dernière de la file : « toucher : masquer ». |
| <img src="round-s3/rond-notif-masquee.png" width="240" alt="Retour aux pages"> | **Après le dernier appui** : retour à la page choisie (Copilot). |
| <img src="round-s3/rond-notif-echec.png" width="240" alt="Échec"> | **Échec**, rouge ; le titre trop long finit par « … ». |

- **Un appui** n'importe où acquitte la notification affichée et montre la suivante ; un glissement ne fait rien (rien n'est retiré par erreur). L'écran garde cachées celles qu'il a acquittées tant qu'elles restent dans l'instantané ; si l'acquittement n'a pas pu partir (port), elle reste affichée. Acquitter une permission ne la refuse pas : elle reste en attente dans l'outil et sur les autres écrans.
- **À son arrivée**, elle s'affiche directement, sans clignoter : un fond qui pulse se lisait moins bien (essayé sur la carte en S26, retiré).
- **Son** : le serveur donne dans `sound` la sorte la plus urgente apparue, une fois. Le buzzer de la carte ne fait que marche / arrêt : la sorte se reconnaît aux bips, ceux de l'ancien rond (`displays/common/beeps.*`) : permission deux bips courts (80 ms), question un bip court, échec un bip long (400 ms), fin un bip très court (40 ms). Le simulateur écrit « ♪ son : permission » sur sa sortie ; la carte les joue sur son buzzer.

### Message, démarrage, Déconnecté

| | |
| --- | --- |
| <img src="round-s3/rond-message.png" width="240" alt="Message du serveur"> | **Message du serveur** (`message`) : devant tout, notifications comprises, avec le hibou qui veille. Un appui le masque ; il revient si le serveur en envoie un autre. |
| <img src="round-s3/rond-demarrage.png" width="240" alt="Démarrage"> | **Démarrage** : le hibou qui veille (D83), la version du firmware, le modèle et l'identifiant (celui de la fiche dans l'onglet Afficheurs du serveur), jusqu'au premier instantané. |
| <img src="round-s3/rond-deconnecte.png" width="240" alt="Déconnecté"> | **Déconnecté** : 30 s sans message du serveur ; tout ce qui avait été reçu est oublié. Fonds des anneaux, le hibou endormi gris, immobile : l'écran perdu n'a pas l'air vivant. |
| <img src="round-s3/rond-refus.png" width="240" alt="Refusé"> | **Refusé** : le hibou qui veille et le texte de l'`error` du serveur (protocole, identifiant déjà relié), jusqu'au prochain instantané. |

Démarrage, Déconnecté et refus absorbent les touchers : rien ne change dessous.

### Économiseur

| | |
| --- | --- |
| <img src="round-s3/rond-economiseur.png" width="240" alt="Économiseur"> | **Au repos** : après 5 min sans agent qui travaille ou attend et sans toucher (`displays/common/saver.*`, le même délai que le CrowPanel), cadran sombre, heure du serveur au centre (`clock_s`, avancée par l'écran entre deux instantanés), première fenêtre de chaque fournisseur en discret, les deux mascottes qui font le tour du cadran en une minute, l'une en face de l'autre, et le hibou qui dort sous les quotas (son « z » grandit, d'une taille toutes les 5 images). Sur la carte, rétroéclairage à 15 %. |
| <img src="round-s3/rond-reveil.png" width="240" alt="Réveil au toucher"> | **Un toucher** le réveille : la page d'avant revient, et ce toucher ne fait rien d'autre (il n'acquitte ni ne change de page). Un agent qui se remet au travail le réveille aussi. |
| <img src="round-s3/rond-reveil-notification.png" width="240" alt="Réveil par une notification"> | **Une notification** passe devant lui et le tient éveillé tant qu'elle est affichée ; après le dernier appui, la page revient et le délai repart. |

Captures : `./dev.sh captures round-s3 -o docs/afficheurs/round-s3 displays/scenarios/rond-repos.txt`. L'heure y reste à 10:00 : le scénario renvoie toutes les 10 s le même instantané, et donc la même heure.

## Sur la carte

### Matériel

Waveshare **ESP32-S3-Touch-LCD-2.1** : ESP32-S3 révision v0.2, flash 16 Mo en QIO, PSRAM octale 8 Mo à 80 MHz. Pilotes de l'[essai S4](../essais/rond-s3.md), portés en C++ dans `firmware/main/board.*`.

| Fonction | Puce | Broches |
| --- | --- | --- |
| Écran 480×480 | ST7701, initialisé en SPI 3 fils (9 bits, 40 MHz) puis RGB 16 bits à 16 MHz ; deux tampons plein écran en PSRAM, bounce buffer de 10 lignes ; couleurs justes sans inversion d'octets | SPI : MOSI 1, CLK 2, CS par l'extenseur ; RGB : HSYNC 38, VSYNC 39, DE 40, PCLK 41, données 5 45 48 47 21 14 13 12 11 10 9 46 3 8 18 17 |
| Rétroéclairage | LEDC 20 kHz, 10 bits, 80 % | GPIO 6 |
| Tactile | CST820, I2C 400 kHz à 0x15, mise en veille coupée ; coordonnées brutes = écran | SDA 15, SCL 7, reset par l'extenseur |
| Extenseur | TCA9554 à 0x20 : EXIO1 reset écran, EXIO2 reset tactile, EXIO3 CS écran, EXIO4 CS carte SD, EXIO8 buzzer | même bus I2C |
| Buzzer | actif, marche / arrêt seulement | EXIO8 |
| Série vers le Mac | **USB natif** de l'ESP32-S3 (Serial/JTAG) `303A:1001`, sans pont ni pilote | port `/dev/cu.usbmodem…` |

Le serveur, qui tient DTR et RTS bas, ne redémarre pas la carte en ouvrant le port ; esptool la redémarre par l'USB natif.

### Compilation et flashage

```bash
./dev.sh firmware round-s3
```

```bash
./dev.sh flash round-s3
```

```bash
./dev.sh monitor round-s3
```

Comme pour le [CrowPanel](crowpanel-p4.md#compilation-et-flashage) : version du dépôt dans `firmware/main/version.h`, build et `sdkconfig` dans `.build/firmware-round-s3`, composants épinglés par `firmware/dependencies.lock` (`esp_lvgl_port` 2.9.3, `lvgl/lvgl` 9.5.0, ceux de l'essai), LVGL lisant `lv_conf.h` comme le simulateur. `flash` trouve l'unique port `303A:1001` de `./dev.sh devices` (sinon `-port /dev/cu.…`), fait libérer le port au serveur en marche, flashe (850 Ko en moins de 3 s), puis lui rend le port : la carte redémarre et se relie seule en 2 s. `monitor` montre le journal (Ctrl-] pour quitter), port libéré de même. Une compilation réussie note sa version comme firmware attendu du rond : une carte qui en tourne une autre est signalée dans l'onglet Afficheurs (« Reflasher : `./dev.sh flash round-s3` ») et dans le journal ([firmware attendu](../serveur.md#firmware-attendu) ; vérifié en S28 : avertissement après une compilation, disparu après le flash).

Les réglages de l'essai sont gardés dans `firmware/sdkconfig.defaults`, avec un avertissement : `CONFIG_SPIRAM_XIP_FROM_PSRAM` et `CONFIG_ESP32S3_DATA_CACHE_LINE_64B` empêchent la carte de démarrer, et elle ne se reflashe alors plus qu'avec le bouton BOOT (maintenir BOOT, rebrancher, flasher, rebrancher sans BOOT).

### Ce que fait le firmware

- **Identité** : `rond-` suivi de 8 chiffres hexadécimaux de l'adresse MAC (stable, une fiche par carte) ; modèle `round-s3` ; version `git describe` ; mêmes rubriques et 16 384 octets que le simulateur (`ui/hello.h`). Première carte : `rond-85878b08`.
- **Boucle** (`main.cpp`, celle du simulateur fenêtre) : toutes les 10 ms, octets reçus → `Link::feed`, `Link::tick`, `Screen::show`, sous le verrou de LVGL (la tâche d'`esp_lvgl_port` appelle les rappels des touchers, qui marquent l'acquittement à envoyer), puis l'état du buzzer.
- **LVGL** : sa tâche tourne sur le cœur 0, celui qui crée l'écran et son interruption (sinon l'image saute pendant les redessins : voir l'essai), en `full_refresh` dans les tampons du panneau.
- **Journal** : lignes du firmware en ASCII préfixées `#` (`# pret (agent-beacon round-s3, firmware <version>, id <id>, redemarrage : <cause>)` avec la cause du dernier redémarrage (`esp_reset_reason`), `# liaison : reliee`, `# son : permission`), celles d'ESP-IDF par leur préfixe ; le serveur les recopie dans son journal (`afficheur <port> : carte : …`). Journal et protocole partagent l'USB : tout sort par lignes entières sous un seul verrou (`displays/common/line_out.*`). Une ligne du protocole attend au plus 50 ms de la place dans le tampon d'émission (16 Kio) et part entière ou pas du tout ; le journal n'attend jamais (sans lecteur, il est perdu). Réception : tampon de 32 Kio, un instantané en fait au plus 16.
- **Rétroéclairage** : 80 %, 15 % pendant l'économiseur (`Screen::saver_on()` lu dans la boucle) ; le journal dit « # economiseur : allume / eteint ».
- **Son** : `Screen::on_sound` démarre le motif de `displays/common/beeps.*`, la boucle allume et éteint le buzzer au pas de 10 ms. Vérifié à l'oreille : deux bips courts, un long, un très court. Un raté de l'I2C pour le buzzer est journalisé sans arrêter la carte.

Vérifié sur la carte : relié au service en 2 s après le flash, notifications « Terminé » de vraies sessions affichées et acquittées une à une (`notification … : acquittée` dans le journal du serveur, une permission « la demande reste ouverte »), glissement entre Claude, Copilot et Agents sans saut d'image, mascottes animées, buzzer.

## Comparaison avec v1.4.0

| v1.4.0 | Refonte |
| --- | --- |
| <img src="round-s3/v1.4.0/03-quotas.png" width="200" alt="v1.4.0 Claude"> | <img src="round-s3/rond-claude.png" width="200" alt="Claude"> |
| <img src="round-s3/v1.4.0/07-seuils.png" width="200" alt="v1.4.0 seuils"> | <img src="round-s3/rond-seuils.png" width="200" alt="Niveaux"> |
| <img src="round-s3/v1.4.0/17-copilot.png" width="200" alt="v1.4.0 Copilot"> | <img src="round-s3/rond-copilot.png" width="200" alt="Copilot"> |
| <img src="round-s3/v1.4.0/14-mesure-ancienne.png" width="200" alt="v1.4.0 mesure ancienne"> | <img src="round-s3/rond-perime.png" width="200" alt="Mesure ancienne"> |
| <img src="round-s3/v1.4.0/12-claude-code-introuvable.png" width="200" alt="v1.4.0 quota illisible"> | <img src="round-s3/rond-illisible.png" width="200" alt="Quota illisible"> |
| <img src="round-s3/v1.4.0/22-notif-autorisation.png" width="200" alt="v1.4.0 autorisation"> | <img src="round-s3/rond-notif-permission.png" width="200" alt="Autorisation demandée"> |
| <img src="round-s3/v1.4.0/25-notif-echec.png" width="200" alt="v1.4.0 échec"> | <img src="round-s3/rond-notif-echec.png" width="200" alt="Échec"> |
| <img src="round-s3/v1.4.0/26-notif-suivante.png" width="200" alt="v1.4.0 notification suivante"> | <img src="round-s3/rond-notif-termine.png" width="200" alt="Terminé"> |
| <img src="round-s3/v1.4.0/29-message.png" width="200" alt="v1.4.0 message"> | <img src="round-s3/rond-message.png" width="200" alt="Message du serveur"> |
| <img src="round-s3/v1.4.0/01-deconnecte.png" width="200" alt="v1.4.0 Déconnecté"> | <img src="round-s3/rond-deconnecte.png" width="200" alt="Déconnecté"> |

Captures v1.4.0 tirées du tag (`docs/captures/` de `v1.4.0`). Gardé : géométrie des anneaux (464 et 412 px), points de page, mascottes au pixel près, une page par fournisseur, glissement, la page reste choisie, grand pourcentage, reset, minuteur, bandeau de test, message à la place des valeurs illisibles ; notifications plein écran dans la couleur de leur sorte, la plus urgente d'abord, « +N », un appui = la suivante puis retour aux quotas, un glissement n'y fait rien, un son par arrivée (mêmes bips), message plein écran devant tout et masqué par un appui. Le scénario `rond-notifications.txt` rejoue la séquence des captures 22 à 29 et 01 de l'ancien rond. Changé, comme validé sur maquettes :

- **Couleur des anneaux = niveau** (vert, orange, rouge, gris) au lieu d'une couleur par fenêtre qui ne passait au jaune puis au rouge qu'aux seuils ; les légendes prennent la couleur de leur anneau.
- La **pastille du nombre d'agents** devient « ● N en cours » et « 🔔 N attend » sous le nom.
- **Page Agents** en plus, dernier point de page.
- Le **hibou** d'Agent Beacon (D83) remplace les mascottes sur le démarrage, le message du serveur, le refus et « Déconnecté » (endormi gris, au lieu de la mascotte grise du fournisseur choisi), et dort sur l'économiseur.
- La **mascotte** bouge quand un agent travaille (elle bougeait dès que la mesure était à jour), et réagit : « ! » quand un agent attend, Copilot fâché sur un quota critique.
- Légendes et textes viennent du serveur (« Session 5 h · utilisé » au lieu de « 5 h · utilisé ») ; l'écran ne calcule ni seuil ni durée.
- **Pause** visible (anneau de points orange) : l'ancien hôte n'en avait pas.
- **Notification** : la commande en attente et un anneau qui décompte le temps avant que le serveur rende la main à l'outil ; « toucher : suivante » ; l'origine (« Claude · Desktop ») au lieu du nom du fournisseur et de son compteur.
- **Démarrage** jusqu'au premier instantané, avec l'identifiant de l'écran, au lieu de 4 s fixes ; le simulateur des captures n'a plus besoin de s'en passer.
- **Message** : titre « Message du serveur » (l'ancien hôte donnait un titre et un texte), « toucher : masquer ».
- Plus de fournisseur **désactivé** dans le protocole : un fournisseur absent de `quotas` n'a simplement pas de page.
