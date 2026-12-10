# CrowPanel 10.1" en style terminal — conception

10 décembre 2026 · après S29 · maquettes discutées en séance dans un canevas privé ([CrowPanel en style TUI — maquettes](https://claude.ai/artifact/NwCRae6mhjs1UN6BbxRusA) : planches A, page outil, C, D, F ; B et E écartées ou reportées).

## Intention

L'auteur n'aime finalement pas l'allure du CrowPanel faite en S21–S22 (cartes arrondies, Montserrat 16 à 28) : **trop gros**, et pas à son goût. Il aime l'esthétique de **Claude Code dans le terminal** : police à chasse fixe, fond presque noir, cadres fins, peu de couleurs. Cette conception refait l'**allure** du CrowPanel dans ce style, plus dense, sans changer ce que l'écran sait faire (onglets, détail, Autoriser / Refuser, sons, économiseur, démarrage, Déconnecté).

Le rond n'est pas concerné.

## Objectifs, non-objectifs, anti-objectifs

**Objectifs**

- Une allure « terminal » : police à chasse fixe **14 px** pour le corps, cadres arrondis de 1 px avec leur nom dans la bordure, palette **Sobre** (gris, couleur = fournisseur ou alerte).
- Plus dense : la page Tout tient sans défiler une dizaine d'agents en cours et cinq ou six notifications.
- Ce qui attend se voit en levant les yeux, **par la couleur** (ambre, ligne surlignée, compte à rebours en gras), pas par la taille du texte.
- Les sessions au repos ne prennent plus de place au-delà de 10 min.
- Autoriser ou Refuser **ferme le détail aussitôt**.
- Performances sur la carte au moins égales à aujourd'hui, mesurées.

**Non-objectifs (ici)**

- Le détail d'une session façon transcript (dernières actions `⏺ Bash(…)` / `⎿ ✓ 0,2 s`, planche E) : **plus tard**, ligne ajoutée dans « Plus tard » de la feuille de route. Il demandera un champ de protocole et du travail serveur.
- Répondre à une question ou approuver un plan depuis l'écran (F13, plus tard).
- Le rond, la page web, la barre des menus.
- Un thème clair, un choix de palette sur l'écran ou dans les réglages.

**Anti-objectifs** (échec même si ça « marche »)

- Une règle recopiée dans le firmware : niveaux, seuils, regroupements, textes français restent calculés par le serveur ; l'écran choisit seulement comment les dessiner (couleur d'un niveau, glyphe d'une sorte).
- Une autorisation implicite, ou Autoriser / Refuser rapprochés (F33, D72 : plus de 400 px l'un de l'autre).
- Un appui qui semble parti alors que rien n'est parti : si le geste ne part pas, le détail reste ouvert avec la raison.
- Un écran qui change de page tout seul pendant qu'on le regarde (inchangé depuis la mise en page S21).
- Des courbes sur l'écran (elles restent sur la page web du Mac).

## Contraintes

- Dalle 1024×600 RGB565, 0,217 mm par pixel ; tactile GT911 ; ESP32-P4 ; LVGL 9.5 ; rendu par zones modifiées dans deux tampons plein écran en PSRAM 80 MHz (`firmware/main/board.cpp`).
- Même code de mise en page sur la carte et dans le simulateur (`displays/crowpanel-p4/ui/`, LVGL + `displays/common`).
- Instantané ≤ 32 Kio ; principe du protocole « le serveur décide, l'afficheur dessine ».
- Polices générées par `./dev.sh fonts`, fichiers `.c` commités ; pas d'emoji.
- Zones tactiles d'au moins 40 px de haut (onglets, lignes, boutons).
- `displays/common/ui/palette.h` est partagé avec le rond : ses couleurs ne changent pas.
- Validation au simulateur et par captures (`./dev.sh captures crowpanel-p4`), puis sur la carte.

## Approches considérées

| Approche | Pour | Contre | Retenue |
| --- | --- | --- | --- |
| **1 — LVGL gardé, police à chasse fixe et cadres façon terminal** | garde lien, pages, détail, comptes à rebours, mascottes, économiseur ; seule `ui/` du CrowPanel est réécrite ; les maquettes sont déjà faites ainsi | quelques primitives à écrire (cadre à légende, ligne multicolore, barre en caractères) | **oui** |
| 2 — vraie grille de caractères (121 × 30) dessinée case par case | alignement parfait de terminal | tout réécrire (mise en page en cases, toucher → case, rafraîchissement) ; mascottes et comptes à rebours en exceptions par-dessus ; pas plus rapide (LVGL suit déjà les zones modifiées) | non |
| Mélange des deux | — | cumule les inconvénients | non |

Pistes d'écran (choix de l'auteur sur maquettes) :

| Piste | Retenue |
| --- | --- |
| **A — même structure qu'aujourd'hui (onglets Tout / outils), dense** | **oui** |
| B — une seule page façon transcript, sans onglets, dernière action de chaque session | non (l'idée du transcript revient plus tard dans le détail, planche E) |

## Ce que l'auteur a décidé

### Style

- Police à **chasse fixe**, corps **14 px**, interligne 20 px (grille d'environ 121 × 30 caractères). Gras pour les titres de ligne et ce qui attend.
- **Cadres** : rectangles arrondis (rayon 8), 1 px, couleur des cadres, le nom en petit dans la bordure en haut à gauche (« quotas », « agents en cours · 4 », « notifications · 3 ») — dessinés par LVGL, pas avec des caractères `─│`.
- **Barres** en caractères blocs : 20 cases `█`, la dernière en huitièmes (`▏▎▍▌▋▊▉`), le reste `░`. Couleur = niveau du quota (voir palette).
- **Symboles** : `●` en cours (couleur du fournisseur), `◆` attend (ambre, gras), `○` au repos, `✓` terminé, `✗` échec, `?` question, `⎿` sous-ligne, `❯` choix, `▰▱` reste du compte à rebours, `✻` dans la barre d'état.
- **Mascottes** : les sprites actuels au pixel près, animés, avec leurs réactions (D70) — pas de caractères blocs.

### Palette Sobre

Le texte est gris ; la couleur ne sert qu'au **fournisseur** et à **ce qui demande l'attention**.

| Rôle | Couleur |
| --- | --- |
| Fond | `#0C0C0C` |
| Ligne qui attend (fond) | `#1F1A10` |
| Cadres, séparateurs | `#2E2E2E` |
| Texte | `#D6D6D6` |
| Texte secondaire (méta, durées, compteurs) | `#858585` |
| Neutre (barres au niveau normal, `✓ terminé`) | `#A8A8A8` |
| Ambre : attend, permission, niveau `warning` | `#E9B44C` |
| Rouge : échec, niveau `critical` | `#F0727A` |
| Bleu : question | `#9DB0F0` |
| Claude, Copilot, autres fournisseurs | `palette::kClaude` `#D85A30`, Copilot `#C875D1`, `kOtherProvider` (couleurs communes, celles des mascottes et du rond) |
| Bouton Autoriser (bordure), Refuser (bordure) | vert `#4EBA65`, rouge `#F0727A` — seuls endroits où une couleur porte une action |

Niveaux `stale` et `absent` : barre et valeur en texte secondaire. Sur le CrowPanel, « terminé » est gris neutre et non plus vert (adaptation de D40 ; le rond garde D40).

Les maquettes utilisent l'orange de Claude Code (`#D97757`) : la conception garde celui de la mascotte et du rond (`#D85A30`) pour que tous les écrans aient la même couleur par fournisseur (mon choix, annoncé à l'auteur).

### Structure (piste A)

```
[ Tout ◆1 ] [ Claude Code ●2 ◆1 ] [ opencode ●1 ]              ● relié · 10:00:01 •
╭ quotas ───────────────────────────────────────────────────────────────────────╮
│ [mascotte] claude   5 h  ████████████▍░░░░░░░  62 %   reset 1 h 30   [Copilot]│
│                     7 j  ████████████████▋░░░  83 %   reset 3 j 4 h            │
│            copilot  mois ████████░░░░░░░░░░░░  40 %   412 / 1000 crédits       │
╰───────────────────────────────────────────────────────────────────────────────╯
╭ agents en cours · 4 ──────────────────────╮ ╭ notifications · 4 ───────────────╮
│ ◆ Protocole des afficheurs    3:24 ▰▰▰▰▱  │ │ ◆ Autorisation demandée  depuis 1 min │
│   claude · Desktop · agent_beacon · opus… │ │   Protocole des afficheurs        │
│ ● Revue nocturne                   2 min  │ │ ✓ Terminé              il y a 25 min │
│   claude · Autonome · agent_beacon · …    │ │   Ranger les brouillons           │
╰───────────────────────────────────────────╯ ╰──────────────────────────────────╯
✻ 3 en cours · 1 attend · 2 au repos                toucher : détail · glisser : pages
```

- **Onglets** en haut, 40 px de haut, toujours visibles (nom, `●N` en cours, `◆N` attend). Heure HH:MM:SS et point de vie à droite. Toucher un onglet ou glisser change de page ; retour à Tout après inactivité (inchangé).
- **Tout** : cadre **quotas** (mascotte Claude à gauche, Copilot à droite ; une ligne par fenêtre : nom, barre, %, texte de reset ; crédits Copilot avec le compteur) ; cadre **agents en cours** (3/5 de la largeur, chaque agent sur deux lignes, qui attend d'abord, « +N » si ça déborde) ; cadre **notifications** (2/5, deux lignes chacune, la plus urgente d'abord, « +N ») ; **barre d'état** d'une ligne en bas.
- **Page d'outil** (Claude Code, opencode) : cadre de l'abonnement (mascotte, une barre par fenêtre avec reset, âge de la mesure), puis cadre **sessions en cours** de l'outil, trois lignes chacune : état et titre (`◆` + « attend 3:24 ▰▰▰▰▱ » ou « en cours ») ; projet · branche · origine · modèle, durée à droite ; contexte en barre de 20 cases + % et, pour une demande, `⎿ autorisation <texte de la demande>`. « via Copilot » quand le fournisseur n'est pas celui que l'outil évoque (inchangé).
- **Barre d'état** (toutes les pages) : compteurs en cours / attend / au repos à gauche, aide à droite ; c'est aussi là que s'affichent le résultat d'une décision (3 s) et le message du serveur.
- Les textes viennent du serveur tels quels (titres et temps des notifications, textes de reset, libellés, « via Copilot ») ; l'écran n'ajoute que des glyphes et la mise en forme.

### Sessions au repos

- Les listes (agents en cours sur Tout, sessions de la page d'outil) montrent les sessions **en cours** et **en attente**, puis, en gris en bas de liste, les sessions au repos **récentes** : fin de leur dernier tour il y a **moins de 10 min** (`○ titre · Au repos`, ou `✗ titre · En échec` en rouge). Elles partent de la liste au bout de 10 min. Décision de l'auteur : une session autonome (`claude -p`, SDK), un tour interrompu ou une sorte de notification coupée ne produisent pas de notification de fin ; sans ce délai elles disparaîtraient sans trace.
- Une session qui finit se voit aussi par sa **notification** « terminé » / « échec », qui reste jusqu'à son acquittement (12 h au plus, règle du serveur inchangée).
- Les sessions au repos plus anciennes sont seulement **comptées** dans la barre d'état (« 2 au repos »).
- **Le serveur décide** de « récente » : nouveau champ `recent` (booléen) des sessions, vrai pour une session `done` / `failed` dont la dernière activité (`core.Session.Activity`) date de moins de 10 min, faux sinon ; constante de `internal/display` (valeur fixe, pas de réglage) ; champ ignoré par les écrans qui ne le lisent pas (lecture tolérante, protocole toujours v1). L'écran ne dessine pas les sessions au repos non récentes.
- Le compte « au repos » = les sessions au repos non récentes **présentes** dans l'instantané ; quand `sessions_more` > 0, il s'affiche « N+ au repos » (`sessions_more` ne dit pas l'état des sessions retirées : l'écran ne devine rien ; mon choix).
- La page web garde « Sessions au repos ».

### Détail et décision

- Toucher une ligne d'agent, une carte de session ou une notification ouvre le **détail**, restylé façon boîte de permission de Claude Code (planche C) : cadre bleu-gris, en tête le `title` de la demande (« Autorisation demandée ») et son `label` (« Claude · Desktop ») — le protocole ne porte pas de nom d'outil et l'écran n'en devine pas (mon choix ; le `Bash command` de la maquette est écarté) —, commande en grand (20 px) sur fond légèrement plus clair, texte de la demande, session (titre, projet · branche · modèle · contexte · depuis), compte à rebours « rendue à l'outil sans décision dans 3:24 » avec sa barre, puis **❯ 1. Autoriser** à gauche et **2. Refuser** à droite (64 px de haut, plus de 400 px l'un de l'autre), « esc » en haut à droite pour fermer.
- Sans demande : la session seule. Question : son texte, sans bouton de réponse (F13 plus tard). Ouvert depuis une notification **terminé / échec** : bouton **Acquitter** (comme aujourd'hui, à la place de Refuser) ; depuis une notification de permission ou de question : la demande, comme depuis la ligne d'agent, sans Acquitter (mon choix : pas de troisième bouton près d'Autoriser / Refuser).
- **Un appui qui part** (Autoriser, Refuser, Acquitter réellement écrit sur la liaison) **ferme le détail tout de suite** et ramène à la page d'où il a été ouvert. La barre d'état montre « ⎿ envoi… · <titre> » jusqu'au `result`, puis le résultat **3 s** : « ⎿ ✓ Autorisée · <titre> », « ⎿ ✗ Refusée · <titre> », « ⎿ Acquittée » — jamais « Autorisée » avant que le serveur l'ait confirmé (mon choix).
- **Un geste à la fois** (D72 gardé) : tant que le précédent attend son `result` (10 s au plus), un nouveau détail montre ses boutons grisés avec « décision précédente en cours » et rien ne part. Aujourd'hui `DetailState::decide` rend `Sent` pendant l'attente sans rien envoyer (`detail_state.h:54-55`) : avec la fermeture immédiate, il doit rendre une raison à part, sinon le détail se fermerait sur un appui jamais parti.
- **Un appui qui ne part pas** (lien coupé, demande disparue, autre demande à sa place) laisse le détail ouvert avec la raison (`gesture_text`), comme aujourd'hui.
- **Un refus du serveur** arrivé après coup (`result` en erreur : pause, déjà décidée, délai) s'affiche en rouge dans la barre d'état ; la demande reste `◆` dans la liste, on peut rouvrir et réessayer.
- Pas de réponse en 10 s : « Pas de réponse » dans la barre d'état.

Aujourd'hui `DetailState` (`displays/common/detail_state.*`, utilisé par le seul CrowPanel) garde le panneau ouvert et oublie le geste à la fermeture : le geste envoyé doit survivre à la fermeture pour que son `result` atteigne la barre d'état.

### Écrans secondaires

Même style ; pas de voile semi-transparent plein écran (coûteux en PSRAM) : un cadre opaque centré sur fond uni.

- **Démarrage** : mascottes, `agent-beacon crowpanel-p4 · firmware <v> · <id>`, `✻ en attente du serveur…`, jusqu'au premier instantané (D71).
- **Déconnecté** et **refus** (`error`) : cadre rouge centré, « ✗ Déconnecté » ou la raison du refus.
- **Pause** : bandeau ambre en haut du contenu « ⏸ en pause : aucune décision acceptée » (texte du serveur s'il en donne un), boutons du détail grisés.
- **Message du serveur** (200 caractères au plus) : une bande ambre juste au-dessus de la barre d'état, sur une ou deux lignes (coupé par « … » au-delà), tant qu'il est présent ; elle ne cache ni la barre d'état ni le résultat d'une décision (mon choix).
- **Arrivée d'une demande jamais vue** : le contour ambre pulsé 6 s est gardé (sauf au premier instantané), sur le cadre agents ou la carte de session.
- **Économiseur** (5 min sans agent actif ni toucher, inchangé) : heure HH:MM en grand dans la police à chasse fixe (48 px, chiffres et `:` seulement), mascottes qui marchent, une ligne de quotas ; rétroéclairage 15 % (inchangé) ; le toucher qui réveille est absorbé.
- Le point de vie (pulsation chaque seconde) reste en haut à droite, au-dessus de tout.

### Sons

Inchangés (carillons S23, `sound` de l'instantané).

### Courbes

Plus de courbe 24 h sur le CrowPanel : les graphiques sous les barres de la page d'outil disparaissent et le `hello` du CrowPanel n'annonce plus `quota_history`. Le serveur garde la rubrique pour qui la demande ; la page web garde ses courbes.

### Performances

- Attendu : pas plus lourd qu'aujourd'hui. Caractères plus nombreux mais plus petits (≈ 8 × 20 px contre 11 × 28) ; en continu, seules de petites zones sont redessinées (mascottes, point de vie, secondes, comptes à rebours mis à jour sur place) ; une page entière seulement quand son contenu change (empreinte, comme aujourd'hui).
- **Mesuré sur la carte en début de chantier** (le simulateur ne dit rien des performances réelles) : moniteur de performances LVGL activé pour l'occasion, page la plus chargée (écran plein, deux mascottes, compte à rebours). Critères : reconstruction d'une page **< 100 ms**, processeur **< 20 %** en régime établi.
- Si les critères ne tiennent pas : PSRAM plus rapide, accélérateur 2D de l'ESP32-P4, moins d'objets par ligne — à trancher sur mesure.

## Ce qui change, par endroit

- `displays/crowpanel-p4/ui/` : `page_all.*`, `page_tool.*`, `detail.*`, `saver_view.*`, `screen.*` réécrits ; nouvelles primitives de style terminal (cadre à légende, ligne multicolore, barre en caractères) et palette Sobre propres au CrowPanel, ou dans `displays/common/ui/` si elles n'imposent rien au rond.
- `displays/crowpanel-p4/ui/fonts/` : police à chasse fixe régulière et grasse en 14 px, 20 px pour la commande du détail, 48 px pour l'heure de l'économiseur ; `./dev.sh fonts crowpanel-p4` sait produire une police à chasse fixe en plus de Montserrat.
- `displays/crowpanel-p4/ui/hello.h` : sans `quota_history`.
- `displays/common/detail_state.*` : fermeture au geste envoyé, résultat gardé pour la barre d'état ; tests C++ adaptés.
- `displays/scenarios/crowpanel*.txt` : coordonnées `@touch` / `@drag` mises à jour (onglets, boutons à leurs nouvelles places) ; captures régénérées dans `docs/afficheurs/crowpanel-p4/`.
- `protocol/examples/hello-crowpanel-p4.json` sans `quota_history`, puis `snapshot-crowpanel-p4.json` régénéré (`go test ./internal/protocol -update`, il est construit depuis ce hello) ; `protocol/README.md` (passages qui lient `quota_history` au CrowPanel) ; les tests C++ comparent `ui/hello.h` aux exemples.
- Serveur : champ `recent` des sessions (`internal/protocol` : `Session.Recent`, rempli par `internal/display` avec la règle des 10 min, testé en table ; exemples d'instantané régénérés ; `protocol/README.md`, tableau des sessions). Rien d'autre.
- `displays/common/protocol.*` : lecture de `recent` (absent = faux), tests C++ avec les exemples.
- Doc : `docs/afficheurs/crowpanel-p4.md`, `docs/decisions.md`, `ROADMAP.md`, `CLAUDE.md` (description de `displays/crowpanel-p4`), la conception de mise en page S21 marquée remplacée pour l'allure.

## Décisions à ajouter (`docs/decisions.md`, à partir de D76 : D75 a été pris entre-temps par le jeton de Claude expiré)

- CrowPanel en style terminal : chasse fixe 14 px, cadres fins, palette Sobre (remplace l'allure de la conception S21 ; la structure par onglets est gardée).
- Sessions au repos sur le CrowPanel : listées en gris 10 min après la fin de leur dernier tour (champ `recent` calculé par le serveur), puis seulement comptées ; leur notification de fin reste jusqu'à l'acquittement.
- Le détail se ferme dès qu'un geste part ; résultat dans la barre d'état.
- Pas de courbes sur le CrowPanel.
- « Terminé » en gris neutre sur le CrowPanel (adaptation de D40).

## Découpage proposé (feuille de route, nouvelle étape « 8 · CrowPanel en style terminal »)

| Session | Contenu | Terminé quand |
| --- | --- | --- |
| S31 | Police à chasse fixe (source épinglée, glyphes vérifiés), palette Sobre, primitives ; onglets, barre d'état et page Tout (la plus chargée : mesurée telle quelle, sans page de test jetable) ; mesure des performances sur la carte | critères de performance tenus sur la carte, ou alternative tranchée avec l'auteur |
| S32 | Champ `recent` côté serveur ; page d'outil, sessions au repos récentes, détail façon C avec fermeture immédiate | scénarios rejoués au simulateur, captures relues par l'auteur |
| S33 | Écrans secondaires (démarrage, Déconnecté, refus, pause, message, économiseur), sur la carte, doc et décisions | sur la carte : on voit ses agents, on autorise une vraie commande et le détail se ferme ; doc à jour |

## Laissé au constructeur

- Le choix exact de la police à chasse fixe (JetBrains Mono, sous licence OFL, a servi aux maquettes) et la façon de couvrir les glyphes qui lui manqueraient (deuxième police fusionnée par `lv_font_conv`, symbole de remplacement).
- La façon de télécharger et vérifier la source de la police (sur le modèle de l'archive LVGL : somme sha256 épinglée, cache dans `.cache/`), dans la règle « rien n'installe d'outil ».
- Le découpage des primitives, le nombre d'objets LVGL par ligne (un texte par couleur, ou recoloration), les positions exactes au pixel, tant que les zones tactiles font au moins 40 px et que les boutons du détail restent à plus de 400 px l'un de l'autre.
- Le nombre de lignes affichées avant « +N » selon la place.
- Où vit la palette (CrowPanel seul, ou commun sans changer le rond).
