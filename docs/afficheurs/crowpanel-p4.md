# CrowPanel Advanced 10.1" (ESP32-P4, 1024×600)

L'écran de bureau d'Agent Beacon : plusieurs sessions à la fois, les demandes avec **Autoriser** / **Refuser**, les quotas des deux fournisseurs ensemble. Son code vit dans [`displays/crowpanel-p4/`](../../displays/crowpanel-p4/) ; ce qu'il partage avec l'écran rond (protocole, liaison, comptes à rebours) est dans [`displays/common/`](commun.md).

État : **onglets, page Tout et pages d'outil faits au simulateur** (S21, [conception](../superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md)) ; le détail d'une carte avec Autoriser / Refuser, le compte à rebours, l'alerte, la pause, les notifications à acquitter, les réactions des mascottes et l'économiseur viennent en S22. Le passage sur la carte (pilotes de l'[essai](../essais/crowpanel-p4.md), tactile, son, démarrage) vient en S23, avec le matériel, la compilation et le flashage dans ce document.

## Organisation

| Chemin | Rôle |
| --- | --- |
| `lv_conf.h` | réglages de LVGL 9.5, communs à la carte et au simulateur (RGB565 comme la dalle) ; ceux du poste (mémoire, SDL, PNG) sous `BEACON_SIM` |
| `ui/` | la mise en page : `screen.*` (onglets, pages, glissement, retour à l'accueil, plein écran : démarrage, Déconnecté, refus), `hello.h` (le `hello` de la carte et du simulateur : rubriques, 32 768 octets, réponses, sons), `page_all.*` (page Tout), `page_tool.*` (page d'un outil), `detail.*` (panneau de détail d'une session, Autoriser / Refuser / Acquitter ; sa logique est dans `displays/common/detail_state.*`), `saver_view.*` (économiseur ; quand l'allumer : `displays/common/saver.*`), `widgets.*` (conteneurs, étiquettes sur une ligne, recherches dans l'instantané) ; LVGL et la liaison de `displays/common` seulement, ni pilote, ni SDL, ni port — le même code sur la carte et dans le simulateur |
| `ui/fonts/` | polices Montserrat Medium avec les accents (ASCII, Latin-1, Œ œ Ÿ, ‘ ’ “ ” – — … • € →) et les symboles `LV_SYMBOL_*` de LVGL, générées : une taille par ligne de `tailles` |
| `sim/main.cpp` | le simulateur : fenêtre SDL2 ou captures sans fenêtre |

```mermaid
flowchart LR
    subgraph Commun["displays/common"]
        L["Link<br/>protocole, liaison"]
    end
    U["ui/<br/>mise en page LVGL"] --> L
    S["sim/main.cpp<br/>SDL2 + pty, ou captures"] --> U
    F["firmware (S23)<br/>pilotes EK79007, GT911"] --> U
    S -. "pty" .-> SV["agent-beacon"]
    F -. "USB série" .-> SV
```

## Simulateur

```bash
./dev.sh sim crowpanel-p4                       # fenêtre 1024×600 reliée au serveur en marche
./dev.sh captures crowpanel-p4                  # visite.txt rejoué sans fenêtre → .build/captures/crowpanel-p4/*.png
./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/visite.txt
```

**Fenêtre.** Comme le [simulateur console](commun.md#simulateur-console), il tient un pty déclaré, verrouillé, dans `<cache>/simulateurs/<id>.pty` : le serveur en marche (service ou `./dev.sh run`) l'ouvre comme une carte au plus 10 s plus tard et lui envoie ses instantanés, `./dev.sh scenario` peut le piloter à sa place. La souris fait le doigt. Fermer la fenêtre, Cmd-Q ou Ctrl-C l'arrête et retire le fichier `.pty`. Sur la sortie : changements d'état (« == relié », « == Déconnecté », « == refusé : … »), son (« ♪ son : permission »), résultats des gestes ; `-v` montre aussi les lignes envoyées. Options : celles du simulateur console (`-id`, défaut `sim-crowpanel-p4` ; `-modele`, défaut `crowpanel-p4` ; `-max-octets`, défaut 32 768 comme la carte ; `-rubriques`, `-sans-reponse`, `-sans-son`, `-dossier`, `-v`).

**Captures.** `-captures DOSSIER SCÉNARIO` (ce que lance `./dev.sh captures`) rejoue un [scénario](commun.md#scénarios) sans fenêtre ni pty, sur une horloge virtuelle : aussi vite que possible, et le même PNG à chaque fois. Les messages vont droit à la liaison, chaque `@shot <nom>` écrit `DOSSIER/<nom>.png` (1024×600, les couleurs RGB565 de la dalle ramenées en 24 bits), `@wait` fait avancer l'horloge par pas de 100 ms comme la boucle d'un firmware, le dernier instantané est renvoyé toutes les 10 s pendant les attentes (sauf après un `error`), comme le fait le joueur du serveur. Le scénario est lu par `displays/common/host/scenario.*`, avec les mêmes refus que le joueur du serveur. Les noms de capture suivent la règle des identifiants d'écran (`A-Z a-z 0-9 . _ -`).

## Compilation sur le poste

`./dev.sh sim` et `./dev.sh captures` compilent le simulateur dans `.build/sim-crowpanel-p4/` par `make` ([`displays/sim.mk`](../../displays/sim.mk)), sans cmake :

- **LVGL 9.5.0** est téléchargé au premier besoin depuis l'archive GitHub du tag (~97 Mo), dont l'empreinte sha256 est écrite dans `dev.sh` : une archive différente est refusée et rien n'est gardé. Seuls `src/`, les en-têtes, la licence et les polices de `scripts/built_in_font` sont extraits dans `.cache/lvgl/lvgl-9.5.0` (que `./dev.sh clean` garde), l'archive est jetée. C'est la version du firmware (`lvgl/lvgl` 9.5.0 de l'essai) : les deux doivent bouger ensemble.
- LVGL devient une bibliothèque compilée une fois, sans avertissements (ce n'est pas notre code), recompilée si `lv_conf.h` change ; notre code (`ui/`, `sim/`, `displays/common`) l'est avec `-Wall -Wextra -Werror`. Compilation complète : quelques secondes sur un Mac récent (compilation parallèle), ensuite seul ce qui a changé.
- SDL2 vient de Homebrew (`sdl2-config`, vérifié par `./dev.sh doctor`) ; sur macOS la cible de compilation est la version du système, comme cette SDL2 (un `MACOSX_DEPLOYMENT_TARGET` plus ancien de l'environnement est remplacé pour ce programme).
- La version du dépôt (`git describe`) est le firmware annoncé dans le `hello`.

**Polices.** `./dev.sh fonts crowpanel-p4` régénère `ui/fonts/beacon_font_<taille>.c` pour chaque taille de `ui/fonts/tailles`, par `lv_font_conv` 1.5.3 (`npx`, Node.js) depuis la Montserrat Medium et les symboles FontAwesome livrés avec LVGL. Les `.c` sont commités : compiler n'a besoin ni de Node ni du réseau (hors LVGL). Après avoir ajouté une taille, la déclarer dans `ui/fonts/fonts.h`. Les emoji des titres (« 🍔 ») n'y sont pas : un carré à leur place.

## Mise en page

Trois sortes de pages, choisies par des **onglets** en haut : **Tout** (l'accueil) puis un onglet par outil de la rubrique `tools` du [protocole](../../protocol/README.md) (Claude Code, opencode ; un outil désactivé n'en a pas, un outil futur en aura un sans changer le firmware). Chaque onglet montre ses agents qui travaillent (`• 2`, vert) et ceux qui attendent (cloche, orange) ; celui de Tout additionne ceux qui attendent. On change de page en touchant un onglet ou en glissant horizontalement ; l'écran revient sur **Tout** après une minute sans être touché (`displays/common/pager.*`). Les onglets ont une place fixe (220 × 52 px, à x = 18 + i × 230) : les scénarios de captures les touchent par `@touch`.

| Page Tout | Page d'un outil |
| --- | --- |
| ![Page Tout](crowpanel-p4/tout.png) | ![Page Claude Code](crowpanel-p4/claude-code.png) |

- **Tout** : en haut les quotas de chaque fournisseur, sa mascotte puis chaque fenêtre « légende pourcentage », le pourcentage dans la couleur de son niveau (vert, orange à partir de 80 %, rouge à partir de 95 %, calculés par le serveur) ; à gauche **tous les agents** dans l'ordre du serveur (qui attend d'abord, cadre orange), pastille de la couleur du fournisseur (Claude orange, Copilot magenta, un autre gris), titre, « origine · projet · modèle · via … », état ou durée à droite, au plus six puis « +N » ; à droite les **notifications**, bord coloré selon la sorte (permission orange, question bleue, terminé vert, échec rouge), au plus quatre puis « +N ».
- **Page d'un outil** : en tête la mascotte du premier fournisseur de l'outil en grand et les **barres** de ses fenêtres (légende, pourcentage, compteur, reset) ; un fournisseur sans quota mesuré est nommé (« OpenAI : pas de quota suivi ») ; dessous les **cartes** des sessions de l'outil, trois colonnes, au plus six puis « +N » : état, titre, projet · branche, origine · modèle · contexte · via, durée ; qui attend en orange, les sessions au repos estompées.
- **Mascottes** (`displays/common/ui/mascot.*`) : celles de l'ancien rond, au pixel près. Elles bougent quand un agent de leur fournisseur travaille, restent immobiles sinon, passent en gris quand la mesure du quota est périmée ou absente ; Claude s'arrête et fait clignoter un « ! » quand un de ses agents attend (visible ci-dessus), Copilot plisse les yeux en rouge quand une fenêtre est critique. Un fournisseur sans mascotte est une pastille grise.
- **Plein écran** : l'**écran de démarrage** tant que la liaison n'a jamais reçu d'instantané (modèle, version du firmware, identifiant, « En attente du serveur… » : de quoi reconnaître la carte dans l'onglet Afficheurs) ; « Déconnecté » ensuite, après 30 s sans message du serveur ; le refus du serveur ; par-dessus tout, il absorbe les touchers (la page cachée dessous ne change pas).

| Pages pleines | Outil avec un autre fournisseur |
| --- | --- |
| ![Claude Code, 8 sessions](crowpanel-p4/claude-code-plein.png) | ![opencode par OpenAI](crowpanel-p4/opencode-openai.png) |

Ces captures sont produites par `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel.txt` (exemple du protocole, pages pleines, six notifications, refus du serveur touché, retour à Tout après une minute). Les textes trop longs sont coupés par « … » sur une ligne ; les emoji des titres (« 🍔 ») s'affichent en carré, faute de glyphe.

| Démarrage | Déconnecté |
| --- | --- |
| ![Démarrage](crowpanel-p4/demarrage.png) | ![Déconnecté](crowpanel-p4/deconnecte.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-demarrage.txt` (démarrage, relié, puis le serveur se tait par `@silence` : « Déconnecté » 30 s plus tard). En mode captures, le simulateur annonce le firmware « 2.0.0 » pour que l'image ne change pas à chaque commit.

### Détail d'une session

Toucher une ligne d'agent ou une notification (page Tout), ou une carte (page d'un outil), ouvre le **détail** de la session par-dessus la page : état et origine, titre, projet · branche, modèle · contexte · via, durée. Un glissement qui finit sur une ligne n'ouvre rien ; un glissement parti d'Autoriser, Refuser ou Acquitter n'envoie rien non plus (seul un appui relâché sur le bouton compte : capture `detail-glissement`, `@drag`). On le ferme par ✕ ou en touchant hors du panneau ; il se ferme seul quand la session et la notification ont disparu de l'instantané. Tant qu'il montre une demande en cours, l'écran ne revient pas sur Tout.

- **Permission** : sa description, la commande exacte (quatre lignes au plus, puis « … »), « Rendue à l'outil sans décision dans 3:25 » et une barre qui se vide (`remaining_s` décompté par l'écran), puis **Autoriser** (vert, à gauche) et **Refuser** (rouge, à droite), séparés de plus de 400 px. Un bouton n'apparaît que si la demande le propose (`answers`). Après un appui, les deux boutons se grisent et « Envoyé… » attend le `result` du serveur : « Autorisé », « Refusé », ou le refus du serveur tel qu'il l'écrit ; sans réponse en 10 s, « Pas de réponse du serveur. ». Une décision acceptée garde les boutons grisés jusqu'à l'instantané suivant, qui retire la demande. Rien ne part pour une demande absente du dernier instantané, ni pour une autre demande arrivée à sa place dans la même session (« Demande déjà traitée. ») ; le texte de retour ne vaut que pour la demande dont il parle.
- **Question** : son texte et « Réponse dans l'outil. » : le CrowPanel ne répond pas aux questions.
- **Fin** (terminé, échec) ouverte depuis sa notification : **Acquitter** (`dismiss`). Les permissions et questions ne s'acquittent pas ici : elles partent quand la demande est traitée.
- **Pause** : Autoriser et Refuser sont grisés mais restent actifs ; un appui montre le refus du serveur.

| Permission | Envoyé, puis autorisé | Question |
| --- | --- | --- |
| ![Détail d'une permission](crowpanel-p4/detail-permission.png) | ![Autorisé](crowpanel-p4/detail-autorise.png) | ![Question](crowpanel-p4/detail-question.png) |

| Fin, Acquitter | En pause, refus du serveur |
| --- | --- |
| ![Fin](crowpanel-p4/detail-fin.png) | ![Pause](crowpanel-p4/detail-pause-refus.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-detail.txt` ; les lignes envoyées par l'écran (`> {"type":"decision",…}`) s'affichent sur la sortie.

### Alertes, pause, heure

- **Comptes à rebours** : une ligne d'agent ou une carte qui attend une permission montre « 🔔 3:25 », le temps avant que le serveur rende la main à l'outil sans décision, et une fine barre qui se vide. Ils avancent sur place chaque seconde (l'écran décompte `remaining_s` du dernier instantané) sans redessiner la page.
- **Alerte** : une demande jamais vue sur la liaison fait pulser le bord de l'écran en orange pendant 6 s, par-dessus tout sauf « Déconnecté » (pas au premier instantané après la connexion : rien n'est neuf). Le son est demandé en même temps (`sound` ; « ♪ son : permission » sur la sortie du simulateur, haut-parleur de la carte en S23).
- **Pause** (`paused`) : le contenu s'assombrit, un bandeau « EN PAUSE — aucune décision acceptée » le traverse ; on peut encore ouvrir le détail, le serveur refuse les décisions.
- **Message du serveur** (`message`) : bandeau bleu en bas de l'écran.
- **Heure** : à droite des onglets, celle du serveur (`clock_s`) que l'écran fait avancer entre deux instantanés ; rien si elle est inconnue.

| Comptes à rebours | Alerte (bord pulsé) |
| --- | --- |
| ![Comptes à rebours](crowpanel-p4/rebours.png) | ![Alerte](crowpanel-p4/alerte.png) |

| Pause | Message du serveur |
| --- | --- |
| ![Pause](crowpanel-p4/pause.png) | ![Message](crowpanel-p4/message.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-alertes.txt` (les instantanés du scénario gardent le même `remaining_s` : le compte à rebours y repart à chaque instantané, pas avec le vrai serveur).

### Courbes et économiseur

- **Courbes des 24 h** (rubrique `quota_history`) : sous chaque barre d'une page d'outil, la courbe de la fenêtre sur les 24 dernières heures, 20 points de 72 min calculés par le serveur, dans la couleur du niveau ; une case sans mesure laisse un trou, un point isolé reste visible. Rien sans mesure.
- **Économiseur** : après 5 min sans agent qui travaille ou attend et sans toucher (`displays/common/saver.*`), l'écran s'assombrit : l'heure en grand, les quotas en discret, les mascottes de Claude et de Copilot qui traversent l'écran lentement. Un toucher le réveille sans rien ouvrir dessous ; un agent qui se remet au travail ou une nouvelle demande aussi. Sur la carte, le rétroéclairage baissera en plus (S23).

| Courbes | Économiseur |
| --- | --- |
| ![Courbes des 24 h](crowpanel-p4/courbes.png) | ![Économiseur](crowpanel-p4/economiseur.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-repos.txt` (les courbes y sont remplies à la main ; l'exemple du protocole n'a que trois mesures par fenêtre).

**Fiche de l'écran.** Les rubriques `tools` et `quota_history` sont cochées d'office à la création d'une fiche ; une fiche créée avant (simulateur lancé avant cette version : jusqu'à S22 le simulateur fenêtre n'annonçait pas `tools`) ne les reçoit pas tant qu'on ne coche pas « Outils (onglets) » et « Courbes 24 h » dans l'onglet Afficheurs de la page de suivi : l'écran n'a alors que l'onglet Tout et pas de courbes.
