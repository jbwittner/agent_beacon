# CrowPanel Advanced 10.1" (ESP32-P4, 1024×600)

L'écran de bureau d'Agent Beacon : plusieurs sessions à la fois, les demandes avec **Autoriser** / **Refuser**, les quotas des deux fournisseurs ensemble. Son code vit dans [`displays/crowpanel-p4/`](../../displays/crowpanel-p4/) ; ce qu'il partage avec l'écran rond (protocole, liaison, comptes à rebours) est dans [`displays/common/`](commun.md).

État : **sur la carte** (S23) : la mise en page faite au simulateur (onglets, pages, détail avec Autoriser / Refuser, alertes, économiseur : S21–S22, [conception](../superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md)) tourne sur la V1.3 avec son firmware ESP-IDF ([conception de S23](../superpowers/specs/2026-12-10-crowpanel-carte-design.md)) ; on y autorise et refuse de vraies commandes de Claude Code.

## Organisation

| Chemin | Rôle |
| --- | --- |
| `lv_conf.h` | réglages de LVGL 9.5, communs à la carte et au simulateur (RGB565 comme la dalle) ; ceux du poste (mémoire, SDL, PNG) sous `BEACON_SIM`, le tas de LVGL de la carte (4 Mio en PSRAM) dans son `#else` |
| `ui/` | la mise en page : `screen.*` (onglets, pages, glissement, retour à l'accueil, plein écran : démarrage, Déconnecté, refus), `hello.h` (le `hello` de la carte et du simulateur : rubriques, 32 768 octets, réponses, sons), `page_all.*` (page Tout), `page_tool.*` (page d'un outil), `detail.*` (panneau de détail d'une session, Autoriser / Refuser / Acquitter ; sa logique est dans `displays/common/detail_state.*`), `saver_view.*` (économiseur ; quand l'allumer : `displays/common/saver.*`), et les outils communs aux écrans de `displays/common/ui/` (`widgets.*`, `mascot.*`, `palette.h`) ; LVGL et la liaison de `displays/common` seulement, ni pilote, ni SDL, ni port — le même code sur la carte et dans le simulateur |
| `ui/fonts/` | polices générées : JetBrains Mono à chasse fixe (liste `mono` : 14 px normal et gras, 48 px chiffres seulement pour l'heure de l'économiseur) et Montserrat Medium 20 px (liste `tailles`, la commande d'une demande dans le détail) |
| `sim/main.cpp` | le simulateur : branche `ui/` (1024×600, son `hello`) au simulateur commun `displays/common/host/lvgl_sim.*`, fenêtre SDL2 ou captures sans fenêtre |
| `firmware/` | le firmware de la carte (projet ESP-IDF) : `main/board.*` (alimentations, écran DSI, rétroéclairage, tactile, LVGL), `main/serial.*` (UART0 vers le Mac, journal et protocole par lignes entières), `main/main.cpp` (la boucle) ; il compile `ui/` et `displays/common/` tels quels |

```mermaid
flowchart LR
    subgraph Commun["displays/common"]
        L["Link<br/>protocole, liaison"]
    end
    U["ui/<br/>mise en page LVGL"] --> L
    S["sim/main.cpp<br/>SDL2 + pty, ou captures"] --> U
    F["firmware/<br/>pilotes EK79007, GT911"] --> U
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

**Polices.** `./dev.sh fonts crowpanel-p4` régénère `ui/fonts/beacon_font_<taille>.c` pour chaque taille de `ui/fonts/tailles`, par `lv_font_conv` 1.5.3 (`npx`, Node.js) depuis la Montserrat Medium et les symboles FontAwesome livrés avec LVGL. Les `.c` sont commités : compiler n'a besoin ni de Node ni du réseau (hors LVGL). Les polices à chasse fixe viennent de la liste `ui/fonts/mono` (« 14 Regular », « 14 Bold », « 48 Regular chiffres », « 24 Bold valeurs » : chiffres, espace, % , . - / — pour les pourcentages de la page Tout) et de JetBrains Mono téléchargée une fois. Après avoir ajouté une taille, la déclarer dans `ui/fonts/fonts.h`. Les emoji des titres (« 🍔 ») n'y sont pas : un carré à leur place.

## Mise en page

**Style terminal** (S31, [conception](../superpowers/specs/2026-12-10-crowpanel-tui-design.md)) : police à chasse fixe JetBrains Mono 14 px (`ui/fonts/beacon_mono_14*.c`, liste `ui/fonts/mono`, `./dev.sh fonts crowpanel-p4` ; absents de la police et remplacés : `⎿` par `└`, `✻` par `*`, `⏸` par `‖`), cadres fins arrondis avec leur nom dans la bordure, palette Sobre : texte gris, couleur seulement pour le fournisseur et ce qui demande l'attention (ambre : attend, permission, quota à 80 % ; rouge : échec, quota à 95 % ; bleu : question). Palette et primitives (`tui::frame`, `tui::line` placée par colonnes) dans `ui/tui.*`, propres au CrowPanel ; textes sans LVGL dans `displays/common/tui_text.*`. En place : onglets, horloge, barre d'état, page Tout (S31), page d'outil et détail (S32) ; écrans secondaires (S33). Plus rien de l'allure de S21.

Trois sortes de pages, choisies par des **onglets** en haut : **Tout** (l'accueil) puis un onglet par outil de la rubrique `tools` du [protocole](../../protocol/README.md) (Claude Code, opencode ; un outil désactivé n'en a pas, un outil futur en aura un sans changer le firmware). Chaque onglet montre ses agents qui travaillent (`●2`, couleur du premier fournisseur de l'outil) et ceux qui attendent (`◆1`, ambre) ; celui de Tout additionne ceux qui attendent. On change de page en touchant un onglet ou en glissant horizontalement ; l'écran revient sur **Tout** après une minute sans être touché (`displays/common/pager.*`). Les onglets ont une place fixe (200 × 40 px, à x = 14 + i × 208, y = 10 ; centres (114, 30), (322, 30), (530, 30)) : les scénarios de captures les touchent par `@touch`. À droite, « ● relié · HH:MM:SS ». En bas, sur toutes les pages, la **barre d'état** : « * 3 en cours · 1 attend · 2 au repos » (« 2+ au repos » quand l'instantané a retiré des sessions faute de place) et l'aide.

| Page Tout | Page d'un outil |
| --- | --- |
| ![Page Tout](crowpanel-p4/tout.png) | ![Page Claude Code](crowpanel-p4/claude-code.png) |

- **Tout** : cadre **quotas** sur une seule ligne, à droite du hibou d'Agent Beacon qui veille (D83, 2 px par pixel du dessin) : chaque fournisseur (dans sa couleur), puis pour chaque fenêtre sa légende, une jauge de 10 cases (`text_bar(percent, 10)`) et le pourcentage en JetBrains Mono 24 px gras (`beacon_mono_24_bold`, chiffres, espace, % , . - / — seulement), alignés sur la même ligne de base — jauge dans la couleur du niveau calculé par le serveur (gris neutre, ambre, rouge ; gris foncé pour une mesure périmée ou absente), pourcentage blanc au niveau normal, sinon de la même couleur —, « ! » quand la dernière mesure est gardée, le titre du serveur pour un quota illisible ; ce qui ne tient plus est remplacé par « … ». Remises à zéro et crédits sont sur la page de l'outil. Cadre **agents en cours** (à gauche) : les sessions qui travaillent ou attendent, puis celles au repos depuis moins de 10 min (`sessions[].recent`, règle du serveur : en gris, l'échec en rouge, état à droite), dans l'ordre du serveur (qui attend d'abord, fond ambre sombre, ◆, compte à rebours et fine barre), deux lignes par agent (titre et durée ; « origine · projet · modèle · contexte » et « via … »), autant que la place permet puis « +N » ; les autres sessions au repos ne sont que comptées dans la barre d'état et se voient par leur notification de fin. Cadre **notifications** (à droite) : glyphe et titre dans la couleur de la sorte (◆ permission ambre, ? question bleue, ✗ échec rouge, ✓ terminé gris), depuis quand, session ; « +N ». Une page sans rien à montrer dit « Aucun agent en cours. » et « Rien à signaler. ».

| Page chargée (scénario de charge) | Rien à montrer, quota illisible | Quota dépassé |
| --- | --- | --- |
| ![Charge](crowpanel-p4/charge.png) | ![Vide](crowpanel-p4/vide.png) | ![Critique](crowpanel-p4/critique.png) |

Scénario `displays/scenarios/crowpanel-charge.txt` : 10 agents dont deux qui attendent, un titre de 90 caractères (coupé par « … »), un emoji (carré : pas d'emoji dans les polices), 9 notifications, puis une page vide, puis Claude à 108 % ; il sert aussi à la [mesure des performances](#performances).

- **Page d'un outil** (S32, style terminal) : cadre « abonnement <nom> » (« abonnements » s'il y en a plusieurs) — grande mascotte, une ligne par fenêtre (légende, barre de 40 caractères, valeur, compteur et reset), l'âge de la mesure (« Maj : 7 min »), l'avertissement du serveur en ambre (jeton expiré) ; un fournisseur sans quota mesuré est nommé (« OpenAI : pas de quota suivi ») ; puis cadre « sessions en cours · N » : trois lignes par session (état, titre et « attend 3:24 » ou l'état ; « projet · branche · origine · modèle », « via … », durée ; contexte en barre et en %, et la demande en attente en ambre « └ Autorisation demandée · go test … »), les sessions actives puis celles au repos depuis moins de 10 min (en gris, l'échec en rouge), « +N ». Plus de courbes : elles restent sur la page web du Mac.
- **Mascottes** (`displays/common/ui/mascot.*`) : celles de l'ancien rond, au pixel près. Elles bougent quand un agent de leur fournisseur travaille, restent immobiles sinon, passent en gris quand la mesure du quota est périmée ou absente ; Claude s'arrête et fait clignoter un « ! » quand un de ses agents attend (visible ci-dessus), Copilot plisse les yeux en rouge quand une fenêtre est critique. Un fournisseur sans mascotte est une pastille grise.
- **Plein écran** (S33) : un cadre centré par-dessus tout. L'**écran de démarrage** tant que la liaison n'a jamais reçu d'instantané, sur fond opaque : à gauche le hibou d'Agent Beacon qui veille (D83), à droite `modèle · firmware <version>`, l'identifiant (de quoi reconnaître la carte dans l'onglet Afficheurs), « * en attente du serveur… (agent-beacon ouvre ce port tout seul) ». Ensuite « ✗ Déconnecté » après 30 s sans message du serveur, ou « ✗ Refusé par le serveur » et sa raison, dans un cadre rouge (le hibou endormi gris et immobile sur « Déconnecté », qui veille sur le refus), sur le même fond uni opaque (la page derrière est périmée dès la liaison perdue : elle ne doit pas avoir l'air de montrer des demandes en cours ; un remplissage au changement d'état, pas un voile semi-transparent coûteux en PSRAM) ; le fond absorbe les touchers. « ● relié · » n'est affiché que relié.

| Pages pleines | Outil avec un autre fournisseur |
| --- | --- |
| ![Claude Code, 8 sessions](crowpanel-p4/claude-code-plein.png) | ![opencode par OpenAI](crowpanel-p4/opencode-openai.png) |

Ces captures sont produites par `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel.txt` (exemple du protocole, pages pleines, six notifications, refus du serveur touché, retour à Tout après une minute). Les textes trop longs sont coupés par « … » sur une ligne ; les emoji des titres (« 🍔 ») s'affichent en carré, faute de glyphe.

| Démarrage | Déconnecté |
| --- | --- |
| ![Démarrage](crowpanel-p4/demarrage.png) | ![Déconnecté](crowpanel-p4/deconnecte.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-demarrage.txt` (démarrage, relié, puis le serveur se tait par `@silence` : « Déconnecté » 30 s plus tard). En mode captures, le simulateur annonce le firmware « 2.0.0 » pour que l'image ne change pas à chaque commit.

### Détail d'une session

Toucher une ligne d'agent ou une notification (page Tout), ou une session (page d'un outil), ouvre le **détail**, plein écran par-dessus la page, façon boîte de permission de Claude Code (S32) : en tête la demande et son origine (« Autorisation demandée · Claude · Desktop · depuis 1 min » ; le protocole ne porte pas le nom de l'outil), la commande en grand (deux lignes au plus) et sa description, la session (titre ; projet · branche · modèle · contexte · depuis), « esc » pour fermer (ou un toucher hors du cadre).

- **Permission** : « Autoriser ?  rendue à l'outil sans décision dans 3:25 » et une barre de caractères qui se vide (`remaining_s` décompté par l'écran), puis **❯ 1. Autoriser** à gauche et **2. Refuser** à droite, à plus de 400 px l'un de l'autre, aux mêmes places qu'avant (centres (196, 500) et (828, 500) : les scénarios les touchent).
- **Un appui qui part ferme le détail aussitôt** et ramène à la page ; la barre d'état montre « └ envoi… · titre », puis 3 s « └ ✓ Autorisée · titre » (ou « ✗ Refusée », « ✓ Acquittée »), en rouge si le serveur refuse (pause, déjà décidée) ou sans réponse en 10 s (`DetailState::status`, `displays/common/detail_state.*`). Un appui qui ne part pas (lien coupé, demande déjà traitée) laisse le détail ouvert avec sa raison en rouge entre les boutons. Un seul geste à la fois : pendant l'attente du résultat, un autre détail a ses boutons grisés et « Décision précédente en cours. ». Le détail s'arrête au-dessus de la barre d'état : le résultat d'un geste précédent y reste visible même détail ouvert.
- **Question** : son texte et « Réponse dans l'outil. » : le CrowPanel ne répond pas aux questions.
- **Fin** (terminé, échec) ouverte depuis sa notification : **Acquitter** (`dismiss`). Les permissions et questions ne s'acquittent pas ici : elles partent quand la demande est traitée.
- **Pause** : Autoriser et Refuser sont grisés mais restent actifs ; un appui part, le détail se ferme, la barre d'état montre le refus du serveur en rouge.

| Permission | Appui parti : envoi… | Puis autorisé |
| --- | --- | --- |
| ![Détail d'une permission](crowpanel-p4/detail-permission.png) | ![Envoi](crowpanel-p4/detail-envoye.png) | ![Autorisé](crowpanel-p4/detail-autorise.png) |

| Question | Fin, Acquitter | En pause, refus du serveur |
| --- | --- | --- |
| ![Question](crowpanel-p4/detail-question.png) | ![Fin](crowpanel-p4/detail-fin.png) | ![Pause](crowpanel-p4/detail-pause-refus.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-detail.txt` ; les lignes envoyées par l'écran (`> {"type":"decision",…}`) s'affichent sur la sortie.

#### Transcript de la session (S36)

Sans demande en attente, le détail montre **où en est la session** : l'écran envoie `focus` avec l'id de la session ouverte (`DetailState::focus_target` : session ouverte, aucune permission ni question montrée ; `FocusSync` ne l'envoie que quand cette cible change, et le retire à la fermeture), et dessine le champ `focus` des instantanés suivants ([protocole](../../protocol/README.md)). La boîte de permission, elle, ne change pas : une demande qui apparaît reprend la place et le focus est retiré.

- **En-tête** : état · **mode** (« mode plan », « mode auto », « mode sans permission » en ambre) · origine.
- **Pages** (choix de l'auteur, après une grille à deux colonnes qui laissait des trous quand un bloc manquait, par exemple les tâches côté opencode) : une rangée d'onglets sous la session, un par bloc qui a du contenu — **fil**, **tâches · 3/7**, **sous-agents · N**, **fichiers · N** —, puis la page choisie, toute la largeur. On change de page en **touchant un onglet** ou en **glissant** (gauche : suivante, droite : précédente, sans boucler) ; une autre session revient au fil. Un seul redessin par changement de page (un défilement au doigt aurait redessiné à chaque mouvement, ~150 ms par image sur la carte).
- **fil** : **❯ dernier prompt** (deux lignes, « … »), les dernières actions (8 au plus : ✓ réussie, ✗ en échec, ● en cours, ? inachevée ; la durée d'une action en cours avance sur place à partir de `since_s`), et **● la dernière phrase** en bas de la page ; ni prompt, ni action, ni phrase : « Rien à montrer pour l'instant. ». **tâches** : ✓ ● ○, 10 au plus puis « +N ». **sous-agents** : description · sorte et depuis quand (avance sur place). **fichiers** : 10 au plus, « +12 -3 » (le « − » du serveur, absent de la police à chasse fixe, s'affiche « - »), puis « +N ».
- « * chargement… » dès que le focus part et tant que celui de cette session n'est pas arrivé ; « * détail indisponible », « * session fermée »… quand le serveur le dit (`available: false`). Si aucun champ `focus` n'arrive dans les 3 s (serveur ancien, rubrique `session_focus` non cochée), « Rien en attente pour cette session. » comme avant. Les durées en cours relisent `since_s` dans chaque instantané (capture `transcript-avance` : 8 s plus tard, 1:29 et non 1:21).
- Sous l'**économiseur**, le focus est retiré (plus aucune requête à l'outil quand personne ne regarde) et redemandé au réveil.
- **Fin** ouverte depuis sa notification : le transcript et **Acquitter**.
- Le firmware annonce `session_focus` ; sur une fiche déjà connue, cocher la case une fois dans l'onglet Afficheurs ([installation](../installation.md)).

| Fil | Tâches | Sous-agents |
| --- | --- | --- |
| ![Page fil](crowpanel-p4/transcript.png) | ![Page tâches](crowpanel-p4/transcript-taches.png) | ![Page sous-agents](crowpanel-p4/transcript-agents.png) |

| Fichiers | Plein (textes longs, emoji) | Fin, Acquitter |
| --- | --- | --- |
| ![Page fichiers](crowpanel-p4/transcript-fichiers.png) | ![Transcript plein](crowpanel-p4/transcript-plein.png) | ![Fin avec transcript](crowpanel-p4/transcript-termine.png) |

| Chargement | Listes vides | Indisponible |
| --- | --- | --- |
| ![Chargement](crowpanel-p4/transcript-chargement.png) | ![Vide](crowpanel-p4/transcript-vide.png) | ![Indisponible](crowpanel-p4/transcript-indisponible.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-transcript.txt` (instantanés des exemples avec un champ `focus`). Les emoji restent des carrés (police sans emoji).

### Alertes, pause, heure

- **Comptes à rebours** : une ligne d'agent ou une session qui attend une permission montre « ◆ … 3:25 » (« attend 3:25 » sur la page d'outil), le temps avant que le serveur rende la main à l'outil sans décision, et une fine barre qui se vide. Ils avancent sur place chaque seconde (l'écran décompte `remaining_s` du dernier instantané) sans redessiner la page.
- **Alerte** : une demande ou une notification jamais vue sur la liaison (`displays/common/alert.*`) fait pulser le bord de l'écran dans la couleur de la plus urgente — ambre pour une permission, bleu pour une question, rouge pour un échec, vert quand un agent a terminé —, par-dessus tout sauf « Déconnecté », **jusqu'à ce qu'on touche l'écran** ou que la notification disparaisse (acquittée ailleurs, session reprise) ; pas au premier instantané après la connexion (rien n'est neuf). Pendant ce temps, un **bandeau** de la même couleur, juste au-dessus de la barre d'état (au-dessus du message du serveur s'il y en a un), sur toutes les pages, dit qui est en cause : « ✓ Terminé · à l'instant · +2 à voir » puis la session (« agent_beacon · Corriger les tests e2e ») ; il montre la plus urgente, la même que la couleur du bord. Le toucher ouvre le détail de cette notification (à l'appui : le toucher marque aussi l'alerte vue) ; toucher ailleurs la marque vue sans rien ouvrir. Tant qu'elle est à voir, l'économiseur reste éteint. Elle ne dépend pas du son : un écran muet (case « Son » décochée dans sa fiche) avertit quand même. Le son est demandé en même temps quand il n'est pas coupé (`sound` ; « ♪ son : permission » sur la sortie du simulateur, haut-parleur de la carte en S23).
- **Pause** (`paused`, S33) : « ‖ EN PAUSE » ambre dans la rangée des onglets, après le dernier, et « pause : aucune décision acceptée » à la place de l'aide dans la barre d'état ; on peut encore ouvrir le détail, le serveur refuse les décisions.
- **Message du serveur** (`message`, S33) : bande ambre de deux lignes au plus (coupée par « … ») juste au-dessus de la barre d'état, qu'elle ne cache pas.
- **Heure** : à droite des onglets, celle du serveur (`clock_s`) que l'écran fait avancer entre deux instantanés ; rien si elle est inconnue.
- **Jeton de Claude expiré** (`detail` sans `title`) : la dernière mesure reste ; sur Tout un ⚠ orange après les fenêtres, sur la page de l'outil « ⚠ Jeton expiré / lance claude » à côté des barres.

| Comptes à rebours | Alerte : demande | Alerte : agent terminé |
| --- | --- | --- |
| ![Comptes à rebours](crowpanel-p4/rebours.png) | ![Alerte, demande](crowpanel-p4/alerte.png) | ![Alerte, agent terminé](crowpanel-p4/alerte-fin.png) |

| Bandeau touché : détail de la fin | Plusieurs à voir : la plus urgente |
| --- | --- |
| ![Détail ouvert depuis le bandeau](crowpanel-p4/alerte-detail.png) | ![Échec montré avant les fins, +2 à voir](crowpanel-p4/tout-notifications.png) |

| Pause | Message du serveur |
| --- | --- |
| ![Pause](crowpanel-p4/pause.png) | ![Message](crowpanel-p4/message.png) |

| Jeton expiré (Tout) | Jeton expiré (outil) |
| --- | --- |
| ![Jeton expiré, Tout](crowpanel-p4/jeton-expire.png) | ![Jeton expiré, outil](crowpanel-p4/jeton-expire-outil.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-alertes.txt` (les instantanés du scénario gardent le même `remaining_s` : le compte à rebours y repart à chaque instantané, pas avec le vrai serveur).

### Économiseur

Plus de courbes des 24 h sur le CrowPanel depuis S32 : son hello n'annonce plus `quota_history`, les courbes restent sur la page web du Mac (onglet Quotas).

- **Économiseur** : après 5 min sans agent qui travaille ou attend et sans toucher (`displays/common/saver.*`), l'écran passe à l'économiseur (S33, style terminal) : l'heure HH:MM en chasse fixe 48 px, « Claude 62 % · Copilot 40 % » en discret (la première fenêtre de chaque fournisseur), le hibou qui dort à gauche de l'heure (son « z » grandit), les mascottes de Claude et de Copilot qui traversent l'écran lentement. Un toucher le réveille sans rien ouvrir dessous ; un agent qui se remet au travail, une nouvelle demande ou une nouvelle notification aussi (il ne revient pas tant que l'alerte n'a pas été vue). Sur la carte, le rétroéclairage baisse à 15 %.

| Économiseur | Réveil |
| --- | --- |
| ![Économiseur](crowpanel-p4/economiseur.png) | ![Réveil](crowpanel-p4/reveil.png) |

Captures : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-repos.txt`.

**Fiche de l'écran.** Les rubriques `tools` et `quota_history` (cette dernière n'est plus annoncée par le CrowPanel depuis S32) sont cochées d'office à la création d'une fiche ; une fiche créée avant (simulateur lancé avant cette version : jusqu'à S22 le simulateur fenêtre n'annonçait pas `tools`) ne les reçoit pas tant qu'on ne coche pas « Outils (onglets) » et « Courbes 24 h » dans l'onglet Afficheurs de la page de suivi : l'écran n'a alors que l'onglet Tout et pas de courbes.

## Sur la carte

### Matériel

Elecrow CrowPanel Advanced 10.1" **V1.3** (sérigraphie « ESP32 P4-Advance HMI Display 10.1 V1.3 ») : ESP32-P4 révision v1.3, flash 16 Mo, PSRAM 32 Mo. La V1.3 est une V1.2 avec une sérigraphie de certification, sans changement de circuit : les exemples Elecrow V1.2 s'appliquent. La V2.0 change l'audio (codec ES8311) : non prise en charge.

| Fonction | Puce | Broches |
| --- | --- | --- |
| Écran 1024×600 | EK79007, MIPI-DSI 2 voies 900 Mb/s, DPI 51 MHz, RGB565 | `swap_bytes = false` (avec `true`, couleurs fausses) |
| Rétroéclairage | LEDC 30 kHz, 11 bits | GPIO 31 |
| Tactile 5 doigts | GT911, I2C 400 kHz (deux adresses possibles) | SDA 45, SCL 46, reset 40, interruption 42 |
| Alimentations | LDO3 2,5 V (PHY DSI), LDO4 3,3 V (analogique) | — |
| Haut-parleur | ampli I2S NS4168, sans codec ; I2S1 maître, standard, 16 kHz, 16 bits stéréo | LRCK 21, BCLK 22, DOUT 23, pas de MCLK ; ampli GPIO 30, **actif à l'état bas** (vérifié à l'oreille) |
| Série vers le Mac | pont WCH CH340K `1A86:7522`, UART0 115 200 bauds | pilote macOS : [`tools/pilotes/`](../../tools/pilotes/README.md) |

Ouvrir le port ne redémarre pas la carte ; esptool la redémarre par RTS/DTR.

### Compilation et flashage

```bash
./dev.sh firmware crowpanel-p4
```

```bash
./dev.sh flash crowpanel-p4
```

```bash
./dev.sh monitor crowpanel-p4
```

- `firmware` écrit la version du dépôt (`git describe`) dans `firmware/main/version.h` (ignoré par git, réécrit seulement s'il change), charge ESP-IDF 6.1.1 (`./dev.sh doctor` dit quoi installer) et lance `idf.py build`. Le dossier de build et le `sdkconfig` sont dans `.build/firmware-crowpanel-p4` ; les composants (`esp_lcd_ek79007` 2.0.2, `esp_lcd_touch_gt911` 1.2.2, `esp_lvgl_port` 2.9.3, `lvgl/lvgl` 9.5.0) sont épinglés par `firmware/dependencies.lock` et téléchargés dans `firmware/managed_components/` (ignoré). LVGL lit `lv_conf.h`, comme le simulateur (`LV_CONF_PATH`, `CONFIG_LV_CONF_SKIP=n`).
- `flash` compile, trouve le port (l'unique `1A86:7522` de `./dev.sh devices`, sinon `-port /dev/cu.…`), demande au **serveur en marche de libérer le port** (`agent-beacon afficheur liberer`), flashe à 921 600 bauds (1 500 000 échoue avec le CH340K), puis **rend toujours le port** au serveur, même sur échec ou Ctrl-C ; la carte redémarre et se relie seule. Sans serveur en marche, le flash part directement. Si le serveur refuse (port pas encore vu par le relevé de 10 s, ou service installé plus ancien que la commande), rien n'est flashé : esptool n'ouvre pas le port en exclusif, et le serveur pourrait le rouvrir en plein flash.
- `monitor` montre le journal série (`idf.py monitor`, Ctrl-] pour quitter ; il redémarre la carte), port libéré de même.

```mermaid
sequenceDiagram
    participant D as ./dev.sh flash
    participant S as agent-beacon (service)
    participant C as carte
    D->>S: afficheur liberer /dev/cu.…
    S-->>C: liaison fermée, port bloqué « libéré pour flasher »
    D->>C: esptool, 921 600 bauds, reset par RTS
    D->>S: afficheur reprendre /dev/cu.…
    S->>C: port rouvert, attente du hello
    C->>S: hello (id crowpanel-xxxxxxxx)
    S->>C: instantané
```

### Ce que fait le firmware

- **Identité** : `crowpanel-` suivi de 8 chiffres hexadécimaux de l'adresse MAC (stable, une fiche par carte dans `afficheurs.json`) ; modèle `crowpanel-p4` ; version `git describe` ; mêmes rubriques et 32 768 octets que le simulateur (`ui/hello.h`).
- **Boucle** (`main.cpp`, celle du simulateur fenêtre) : toutes les 10 ms, octets reçus → `Link::feed`, `Link::tick`, `Screen::show`. La tâche d'`esp_lvgl_port` dessine et appelle les rappels des boutons, qui touchent la liaison (Autoriser, Refuser, Acquitter) : la boucle tient le verrou de LVGL pendant tout ce qui touche `Link` et `Screen`.
- **Journal série** : en ASCII, les lignes du firmware commencent par `#` (`# pret (agent-beacon crowpanel-p4, firmware <version>, id <id>, redemarrage : <cause>)` au démarrage — cause du dernier redémarrage d'après `esp_reset_reason` : mise sous tension, plantage, chien de garde des taches, baisse de tension… —, `# liaison : reliee`, `# son : permission`, `# resultat decision <id> : ok`), celles d'ESP-IDF par leur préfixe (`I (…)`). Journal et protocole partagent l'UART0 : tout sort par lignes entières sous un seul verrou (`displays/common/line_out.*`), une ligne du protocole n'est jamais coupée par une ligne du journal. Le serveur recopie ces lignes dans son journal (`afficheur <port> : carte : …`, 60 par minute au plus), plantage et redémarrage compris : pas besoin de moniteur série pour savoir pourquoi la carte a redémarré.
- **Orientation** : image tournée de 180° (carte montée dans l'autre sens), dans `board.cpp` par `lv_display_set_rotation` ; l'EK79007 en DPI ne sait pas se retourner, `esp_lvgl_port` tourne donc chaque zone dessinée en logiciel (`sw_rotate`, tampon de rotation plein écran en PSRAM) ; LVGL tourne aussi les points du tactile. Le simulateur et les captures ne sont pas tournés : l'interface garde les mêmes coordonnées.
- **Rétroéclairage** : plein (100 %) ; 15 % pendant l'économiseur (5 min sans agent qui travaille ou attend et sans toucher), réglé par `Screen::saver_on()` dans la boucle ; le journal dit « # economiseur : allume / eteint (memoire lvgl : … Kio utilises, max …, libre …, frag … %) » (tas de LVGL relevé à chaque bascule : un plancher qui monte d'une fois sur l'autre trahirait une fuite). Vérifié sur la carte avec l'instantané « plus rien ne travaille » de `crowpanel-repos.txt`.
- **Mémoire de LVGL** : son allocateur à lui (`lv_mem_monitor` reste disponible), sur un tas de 4 Mio pris en PSRAM au démarrage (`LV_MEM_POOL_ALLOC` dans `lv_conf.h`). Les 64 Kio par défaut, en RAM interne, ne tenaient pas une page chargée plus l'économiseur (le hibou et les mascottes : un objet par rectangle) : `lv_realloc` rendait NULL, la carte plantait (« Store access fault » dans `lv_obj_class_create_obj`, panic décodé avec l'ELF du build) et redémarrait. Un pic, pas une fuite : rejoué dans le simulateur avec l'allocateur de LVGL (essai jetable), le tas reste à ≈ 60 Ko sur une page et ≈ 76 Ko avec l'économiseur (pointeurs 64 bits) sur douze cycles, sans plancher qui monte. Le simulateur prend sinon le `malloc` du poste : il ne pouvait pas le voir.
- **Débit** : à 115 200 bauds, un instantané réel de la carte pèse 11 746 octets (23 sessions suivies), soit ≈ 1 s sur la ligne ; une réponse du serveur à un geste (Autoriser, Refuser) attend au pire la fin de l'instantané en cours, ≈ 1 s. `max_bytes` reste à 32 768 (≈ 2,8 s pour un instantané plein, réduit par le serveur au-delà).
- **Vérifier la version flashée** : la carte de l'écran dans l'onglet Afficheurs (« firmware … ») ou la ligne `# pret` de `./dev.sh monitor` doit donner `./dev.sh version`. Depuis S28, le serveur le dit lui-même : `./dev.sh firmware` note la version compilée, et une carte qui en tourne une autre est signalée en orange sur sa carte et dans le journal ([firmware attendu](../serveur.md#firmware-attendu)).

### Son

Chaque notification neuve (`sound` de l'instantané) joue son carillon ([`displays/common/chime.*`](commun.md#carillons) : permission, trois notes montantes ; question, deux montantes ; échec, deux descendantes ; fin, une note brève), à volume fixe modéré (`kAmplitude`, réglée à l'oreille). Une tâche à part (`main/audio.*`) allume l'ampli, écrit les échantillons en I2S, pousse un peu de silence pour vider les tampons DMA et l'éteint : la boucle de l'écran n'attend jamais. File de deux sons : au-delà, ignorés (« # son : … (file pleine, ignore) » dans le journal) ; à 115 200 bauds, les instantanés arrivent trop lentement pour la remplir (essai : quatre sons à 100 ms d'intervalle dans le scénario, tous joués à la suite). Le serveur coupe une sorte par `notifications.*` ; l'écran annonce `sounds` dans son `hello`.

### Témoin de vie

Un point vert pulse chaque seconde en haut à droite, par-dessus tout (plein écran compris), animé par LVGL ; l'heure des pages a ses secondes (`displays/common/clock.*`), avancées par la boucle. Point immobile : le dessin est figé ; secondes arrêtées : la boucle est figée. Avec quatre onglets d'outil, l'heure touche le dernier onglet (rare : un par outil suivi).

### Performances

`BEACON_PERF=1 ./dev.sh flash crowpanel-p4` compile un firmware de mesure, qui écrit sur la liaison (lignes `#`) :

- le moniteur de LVGL en mode journal (`lv_conf.h`) : `sysmon: … FPS …, refr …ms (render …ms | flush …ms), CPU …%` chaque seconde — moyennes de la seconde, qui noient un rendu plein écran parmi les petites images ;
- chaque mise à jour de l'écran de plus de 5 ms, suivie d'un rendu forcé (`lv_refr_now`) : `mise a jour de l'ecran : objets ms + rendu ms = total ms` ;
- la raison d'une reconstruction (`chrono contenu|geste|page <page>`) et les chronomètres de la mise en page (`PERF_SPAN` de `ui/perf.h` : onglets, quotas, mascotte, agents et notifications, barre).

Mesure : libérer le port (`.build/agent-beacon afficheur liberer <port>`), rejouer `displays/scenarios/crowpanel-charge.txt` avec `.build/agent-beacon scenario -port <port> -pause 10s`, lire les lignes `#`, reprendre le port (`afficheur reprendre`), reflasher le firmware normal (`./dev.sh flash crowpanel-p4`).

Mesures de S31 (10 décembre 2026, scénario de charge, PSRAM 80 MHz), même instrumentation sur l'ancienne mise en page :

| Reconstruction (objets + rendu) | Avant S31 | Style terminal |
| --- | --- | --- |
| Page Tout chargée (10 agents, 9 notifications) | 112 + 159 = 271 ms | 82 + 136 = 218 ms |
| Page Tout vide (un quota illisible) | 12 + 94 = 107 ms | 21 + 81 = 102 ms |
| Quota dépassé (3 agents, contour pulsé) | 90 + 143 = 234 ms | 65 + 122 = 187 ms |

| Autre mesure | Style terminal |
| --- | --- |
| Processeur en régime établi (mascottes, compte à rebours, secondes) | 0 à 4 % |
| Contour ambre pulsé (6 s à l'arrivée d'une demande) | 5 ms par image, 15 % (avant : 150 ms et 100 %, un objet plein écran) |

Ce qui a compté : la mascotte Copilot signalait un changement de tous les styles de l'écran (`lv_obj_report_style_change(nullptr)`, 30 ms par mascotte) ; les lignes en flex faisaient recalculer les textes coupés (placement par colonnes, la police étant à chasse fixe) ; les cadres repeignaient le fond de l'écran (transparents). Le reste est le rendu plein écran lui-même, 80 ms au moins en PSRAM à 80 MHz : le critère de 100 ms proposé par la conception n'est pas atteignable ainsi ; pistes si besoin, PSRAM à 200 MHz ou ne reconstruire que ce qui change.

### Pièges

- Le port suit la prise USB : `/dev/cu.wchusbserial10` pendant l'essai, `/dev/cu.wchusbserial14140` sur un hub ; `./dev.sh flash` le trouve seul.
- Au branchement d'une carte encore sans `hello` (firmware d'essai), le serveur tient le port 45 s puis le ferme jusqu'au rebranchement ; avec le firmware, il le tient tant que la carte est reliée : passer par `./dev.sh flash`, jamais `idf.py flash` directement.
- La macro `ESP_LCD_TOUCH_IO_I2C_GT911_CONFIG` du composant n'initialise pas tous les champs : avertissement changé en erreur par IDF en C++, désactivé pour `board.cpp` seulement.
- **Pont USB-série coincé** : fermer le port pendant qu'il reste des octets à envoyer (libération en plein envoi d'un instantané, que la file soit vidée ou non) coince le pilote du CH340K sous macOS jusqu'au rebranchement : plus rien ne passe dans aucun sens, le serveur gèle sa liaison (« écriture bloquée »), puis l'ouverture du port ne rend plus la main, alors que la carte tourne (« Déconnecté »). Reproduit à coup sûr par un essai, corrigé dans `internal/serial` : la fermeture attend la fin de l'envoi (10 libérations en plein envoi, aucun gel). Si cela revenait (autre cause), l'onglet Afficheurs montre « ouverture bloquée : débrancher et rebrancher la carte » et rebrancher le câble débloque tout.
- Au premier branchement, la carte peut se relier deux fois à 2 s d'intervalle : elle renvoie son `hello` toutes les 2 s tant qu'aucun instantané n'est arrivé, et un gros instantané met plus de 2 s à passer à 115 200 bauds. Sans conséquence (le serveur renvoie l'instantané, `seq` repart à 1).
