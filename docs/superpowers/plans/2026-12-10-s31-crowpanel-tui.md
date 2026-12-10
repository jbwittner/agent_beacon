# S31 — CrowPanel en style terminal : fondations et page Tout — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** police à chasse fixe, palette Sobre et primitives de style terminal sur le CrowPanel, avec la page Tout, les onglets et la barre d'état refaits dans ce style, puis mesure des performances sur la carte.

**Architecture:** approche 1 de la conception : LVGL gardé. Les textes sans LVGL (barre en caractères, glyphes d'état, compteurs de la barre d'état) vont dans `displays/common/tui_text.*`, testés par `./dev.sh test-common`. La palette et les primitives LVGL (cadre à légende, ligne multicolore) sont propres au CrowPanel (`displays/crowpanel-p4/ui/tui.*`), pour que le rond ne change pas. La page Tout est la plus chargée : la réécrire d'abord donne une vraie page à mesurer sur la carte, sans page de test jetable. Page d'outil, détail et écrans secondaires gardent l'ancienne allure jusqu'à S32–S33.

**Tech Stack:** C++17, LVGL 9.5, ESP-IDF 6.1.1, `lv_font_conv@1.5.3`, JetBrains Mono (OFL), bash (`dev.sh`).

**Spec:** [docs/superpowers/specs/2026-12-10-crowpanel-tui-design.md](../specs/2026-12-10-crowpanel-tui-design.md)

## Global Constraints

- Commentaires, textes d'écran et docs en français ; journaux série en ASCII (`# …`).
- Corps **14 px** à chasse fixe, interligne **20 px** ; zones tactiles ≥ **40 px** de haut.
- Palette Sobre : fond `#0C0C0C`, ligne qui attend `#1F1A10`, cadres `#2E2E2E`, texte `#D6D6D6`, secondaire `#858585`, neutre `#A8A8A8`, ambre `#E9B44C`, rouge `#F0727A`, bleu `#9DB0F0`, vert Autoriser `#4EBA65` ; fournisseurs : `palette::provider_color` (inchangé, `#D85A30`, `#C875D1`).
- `displays/common/ui/palette.h` ne change pas (partagé avec le rond).
- Textes du serveur affichés tels quels ; l'écran n'ajoute que glyphes et mise en forme (« le serveur décide, l'afficheur dessine »).
- Pas de voile semi-transparent plein écran.
- Rien n'installe d'outil : un téléchargement de source (police) est épinglé par sha256, comme l'archive LVGL.
- Polices générées commitées, jamais modifiées à la main.
- Même code de mise en page sur la carte et dans le simulateur.
- Après chaque changement dans `displays/` : `./dev.sh test-common` ; captures : `./dev.sh captures crowpanel-p4`.

## Review Focus

1. **Caractère absent de la police** (emoji dans un titre de session, symbole oublié) : un carré, jamais un plantage ni une ligne décalée ; les symboles du style, eux, doivent tous exister (vérifié par `./dev.sh fonts`, tâche 1).
2. **Titre, projet ou modèle très longs** : coupés par « … » sur leur ligne, jamais repliés sur la ligne suivante ni sortis du cadre (scénario de charge, tâche 5).
3. **Quota à 108 %, absent ou illisible** : barre pleine, vide ou remplacée par le titre du serveur, sans débordement (`test_tui_text`, tâche 2 ; scénario, tâche 5).
4. **Plus d'agents ou de notifications que de place**, dont `…_more` > 0 : « +N » juste, cadre jamais dépassé, « N+ au repos » quand `sessions_more` > 0 (tests tâche 2 ; scénario tâche 5).
5. **Rien à montrer** (aucune session, aucune notification, aucun quota) : cadres dessinés avec « Aucun agent en cours. » / « Rien à signaler. », pas de cadre vide sans texte (scénario tâche 5).

---

### Task 1: Police à chasse fixe générée et vérifiée

**Files:**
- Modify: `dev.sh` (fonction `fonts`, nouvelles constantes et `mono_sources` à côté de `lvgl_sources`, aide)
- Create: `displays/crowpanel-p4/ui/fonts/mono` (une police par ligne : `14 Regular`, `14 Bold`)
- Create (généré) : `displays/crowpanel-p4/ui/fonts/beacon_mono_14.c`, `beacon_mono_14_bold.c`
- Modify: `displays/crowpanel-p4/ui/fonts/fonts.h`
- Modify: `docs/poste-de-dev.md` (source de la police, cache), `.gitignore` si `.cache/` n'y est pas déjà

**Interfaces:**
- Produces: `LV_FONT_DECLARE(beacon_mono_14)`, `LV_FONT_DECLARE(beacon_mono_14_bold)` dans `fonts.h` ; `./dev.sh fonts crowpanel-p4` régénère Montserrat (fichier `tailles`) **et** les polices de `mono`.

- [ ] **Step 1: Source épinglée.** Constantes `MONO_VERSION=2.304`, `MONO_URL=https://github.com/JetBrains/JetBrainsMono/releases/download/v2.304/JetBrainsMono-2.304.zip`, `MONO_SHA256=<à mesurer>`, `MONO_DIR=.cache/fonts/jetbrains-mono-2.304`. `mono_sources` : si `$MONO_DIR/.verifie` existe, rien ; sinon `curl -fL --proto '=https'`, vérifier le sha256 (refus = message français, rien gardé), extraire seulement `fonts/ttf/JetBrainsMono-Regular.ttf`, `fonts/ttf/JetBrainsMono-Bold.ttf` et `OFL.txt` (`unzip -j`), supprimer l'archive, écrire `.verifie`. Premier lancement : télécharger une fois à la main, mesurer `shasum -a 256`, coller la valeur dans `MONO_SHA256`.

- [ ] **Step 2: Génération.** Dans `fonts`, si `displays/$1/ui/fonts/mono` existe : `mono_sources`, puis pour chaque ligne `<taille> <graisse>` générer `beacon_mono_<taille>` (Regular) ou `beacon_mono_<taille>_bold` (Bold) avec les mêmes options que Montserrat (`--bpp 4 --no-compress --no-prefilter --force-fast-kern-format --format lvgl --lv-include lvgl.h`), une seule police TTF, plage = la plage texte actuelle de `fonts` + `0x2588-0x258F,0x2591,0x25CF,0x25CB,0x25C6,0x2713,0x2717,0x276F,0x23BF,0x273B,0x23F8,0x2514,0x2016`. Normaliser l'en-tête comme pour Montserrat (chemin de la TTF, pas de `-o`).

- [ ] **Step 3: Vérification des glyphes.** Après chaque génération, chercher dans le `.c` le commentaire `U+XXXX` de chaque code point de la liste ajoutée (lv_font_conv écrit `/* U+2588 "█" */` par glyphe). Requis (absence = `./dev.sh fonts` échoue en les listant) : `2588-258F 2591 25CF 25CB 25C6 2713 2717`. Facultatifs (absence = ligne d'information, le remplaçant sert) : `23BF`→`2514` (└), `273B`→`*`, `23F8`→`2016` (‖), `276F`→`>`. Si un remplaçant manque aussi, l'ASCII entre parenthèses ci-dessus.

- [ ] **Step 4: Lancer.** Run: `./dev.sh fonts crowpanel-p4` — Expected : les 4 Montserrat et les 2 mono écrits, aucune erreur de glyphe requis ; noter dans le message de commit quels facultatifs manquent.

- [ ] **Step 5: `fonts.h`.** Ajouter les deux déclarations avec leur usage (« corps des pages en style terminal », « titres de ligne, ce qui attend »). Run: `./dev.sh sim crowpanel-p4` compile (Ctrl-C ensuite) et `./dev.sh firmware crowpanel-p4` compile.

- [ ] **Step 6: Commit** `feat: police à chasse fixe du CrowPanel (S31)`.

### Task 2: Textes de style terminal, sans LVGL

**Files:**
- Create: `displays/common/tui_text.h`, `displays/common/tui_text.cpp`
- Create: `displays/common/tests/test_tui_text.cpp`
- Modify: `dev.sh` (`COMMON_SRC` += `displays/common/tui_text.cpp`), `displays/sim.mk` (`APP_CXX` += `$(COMMUN)/tui_text.cpp`)

**Interfaces:**
- Consumes: `Snapshot`, `Session`, `Notification` de `protocol.h` ; la liste des remplaçants de glyphes retenue en tâche 1.
- Produces (namespace `beacon`) :
  - `std::string text_bar(int64_t percent, int cells = 20);` — `cells` cases : pleines `█`, la case partielle en huitièmes `▏▎▍▌▋▊▉` (U+258F … U+2589, 1/8 … 7/8), le reste `░` ; `percent` ≤ 0 → tout `░` ; ≥ 100 → tout `█`.
  - `std::string_view state_glyph(std::string_view state);` — `running` `●`, `waiting` `◆`, `done` `○`, `failed` `✗`, autre `·`.
  - `std::string_view notice_glyph(std::string_view kind);` — `permission` `◆`, `question` `?`, `failed` `✗`, `done` `✓`, autre `·`.
  - `bool is_active(const Session& x);` — `running` ou `waiting`.
  - `struct StatusCounts { int64_t running = 0, waiting = 0, resting = 0; bool resting_more = false; };`
  - `StatusCounts status_counts(const Snapshot& s);` — compte sur `s.sessions` (états du serveur) ; `resting` = `done` + `failed` présents ; `resting_more` = `s.sessions_more > 0`.
  - `std::string status_text(const StatusCounts& c);` — « 3 en cours · 1 attend · 2 au repos », « 2+ au repos » si `resting_more`, parties à 0 omises sauf « 0 en cours » quand tout est à 0.

- [ ] **Step 1: Tests qui échouent** dans `test_tui_text.cpp` (style de `test_clock.cpp`, `TEST`/`CHECK_EQ`) :

```cpp
TEST(tui_barre) {
  CHECK_EQ(text_bar(0, 4), std::string("░░░░"));
  CHECK_EQ(text_bar(-1, 4), std::string("░░░░"));
  CHECK_EQ(text_bar(100, 4), std::string("████"));
  CHECK_EQ(text_bar(108, 4), std::string("████"));
  CHECK_EQ(text_bar(50, 4), std::string("██░░"));
  CHECK_EQ(text_bar(62, 20), std::string("████████████▍░░░░░░░"));  // 12,4 cases
  CHECK_EQ(text_bar(83, 20), std::string("████████████████▌░░░"));  // 16,6 cases : 4/8
}
TEST(tui_glyphes) {
  CHECK_EQ(state_glyph("waiting"), std::string_view("◆"));
  CHECK_EQ(state_glyph("running"), std::string_view("●"));
  CHECK_EQ(notice_glyph("done"), std::string_view("✓"));
  CHECK_EQ(notice_glyph("grille-pain"), std::string_view("·"));
}
TEST(tui_barre_etat) {
  Snapshot s;  // 3 en cours, 1 attend, 1 done, 1 failed
  for (const char* st : {"running", "running", "running", "waiting", "done", "failed"}) { Session x; x.state = st; s.sessions.push_back(x); }
  CHECK_EQ(status_text(status_counts(s)), std::string("3 en cours · 1 attend · 2 au repos"));
  s.sessions_more = 4;
  CHECK_EQ(status_text(status_counts(s)), std::string("3 en cours · 1 attend · 2+ au repos"));
  CHECK_EQ(status_text(StatusCounts{}), std::string("0 en cours"));
}
```

Arrondi de la case partielle : huitièmes **tronqués** (62 % de 20 = 12,4 → 12 pleines + 3/8 `▍`).

- [ ] **Step 2:** Run `./dev.sh test-common` — Expected : échec de compilation (`tui_text.h` absent).
- [ ] **Step 3:** Implémenter `tui_text.cpp` (UTF-8 en dur dans les chaînes, pas de dépendance).
- [ ] **Step 4:** Run `./dev.sh test-common` — Expected : tous les tests passent, dont les 3 nouveaux.
- [ ] **Step 5: Commit** `feat: textes de style terminal sans LVGL (S31)`.

### Task 3: Palette Sobre et primitives LVGL

**Files:**
- Create: `displays/crowpanel-p4/ui/tui.h`, `displays/crowpanel-p4/ui/tui.cpp`

**Interfaces:**
- Consumes: `beacon_mono_14`, `beacon_mono_14_bold` (tâche 1) ; `box`, `label` de `ui/widgets.h`.
- Produces (namespace `beacon::crowpanel::tui`) :
  - Couleurs `inline const lv_color_t kBg, kWaitBg, kFrame, kText, kDim, kNeutral, kAmber, kRed, kBlue, kAllow` (valeurs des Global Constraints).
  - `constexpr int kLine = 20;` (interligne), `constexpr int kPad = 14;` (marge d'écran gauche/droite).
  - `lv_color_t level_color(std::string_view level);` — `normal` → `kNeutral`, `warning` → `kAmber`, `critical` → `kRed`, autre → `kDim`.
  - `lv_color_t notice_color(std::string_view kind);` — permission `kAmber`, question `kBlue`, failed `kRed`, done `kNeutral`, autre `kDim`.
  - `lv_obj_t* frame(lv_obj_t* parent, const std::string& legend);` — conteneur (bordure 1 px `kFrame`, rayon 8, fond `kBg`, marges 12 haut / 14 côtés / 10 bas, sans défilement, non cliquable) ; la légende (mono 14, `kDim`, fond `kBg`, 6 px de marge latérale) posée à cheval sur la bordure haute à x = 10, hors mise en page (`LV_OBJ_FLAG_IGNORE_LAYOUT`) ; le cadre ne doit pas rogner la légende (`LV_OBJ_FLAG_OVERFLOW_VISIBLE`). Renvoie le cadre ; on y met les lignes.
  - `struct Run { std::string text; lv_color_t color; bool bold = false; bool fill = false; };`
  - `lv_obj_t* line(lv_obj_t* parent, const std::vector<Run>& runs, int width);` — rangée flex de `kLine` px de haut et `width` px, une étiquette mono 14 (ou gras) par morceau, sans écart ; le morceau `fill` (au plus un) prend la place restante sur une ligne coupée par « … » ; les autres gardent leur largeur naturelle.

- [ ] **Step 1:** Écrire `tui.h` / `tui.cpp`. Pas de test C++ (LVGL) : la tâche 5 les éprouve en captures.
- [ ] **Step 2:** Run `./dev.sh sim crowpanel-p4` compile (le fichier est pris par le joker de `sim.mk`), `./dev.sh firmware crowpanel-p4` compile (`dev.sh` touche `main/CMakeLists.txt` si la liste change).
- [ ] **Step 3: Commit** `feat: palette Sobre et primitives de style terminal (S31)`.

### Task 4: Onglets, horloge et barre d'état

**Files:**
- Modify: `displays/crowpanel-p4/ui/screen.h:30-38` (constantes d'onglets), `displays/crowpanel-p4/ui/screen.cpp` (`draw_tabs`, `draw_clock`, fond, zone de contenu, nouvelle barre d'état)
- Modify: `displays/scenarios/crowpanel.txt`, `crowpanel-alertes.txt`, `crowpanel-repos.txt` (`@touch` des onglets)

**Interfaces:**
- Consumes: `tui::*` (tâche 3), `status_counts`, `status_text` (tâche 2).
- Produces: `constexpr int kTabLeft = 14, kTabTop = 10, kTabWidth = 200, kTabHeight = 40, kTabGap = 8;` ; centre de l'onglet i : x = 114 + 208 × i, y = 30 ; zone de contenu de y = 62 à y = 562, x de 14 à 1010 (996 px) ; barre d'état de y = 572 à 592.

- [ ] **Step 1: Onglets** : `kTabWidth × kTabHeight`, rayon 8, bordure 1 px ; actif : bordure `palette::kClaude`, fond `#1C1410`, texte `kText` ; inactifs : bordure `kFrame`, fond transparent, texte `kDim`. Texte mono 14 : nom de l'outil (serveur), puis `●N` (couleur du fournisseur par défaut de l'outil, `tools[].running`) si N > 0, puis `◆N` ambre gras (`tools[].waiting`) si N > 0 ; « Tout » : seulement `◆N` (somme des attentes). Centré verticalement.
- [ ] **Step 2: Horloge** à droite de la rangée des onglets : `● relié · HH:MM:SS` (point `kNeutral`, « relié » `kDim`, heure `kText`), mono 14 ; le point de vie de `lv_layer_top` ne bouge pas.
- [ ] **Step 3: Barre d'état** (un objet de `Screen`, au-dessus de la page, sous `lv_layer_top`) : à gauche `✻ ` (ou son remplaçant) `kClaude` puis `status_text(status_counts(s))` en `kDim`, avec la partie « N attend » en ambre ; à droite « toucher : détail · glisser : pages » en `kDim`. Redessinée avec la page (même empreinte).
- [ ] **Step 4: Fond** de l'écran actif `tui::kBg` ; le panneau arrondi de l'ancienne page disparaît pour la page Tout (la page d'outil garde le sien jusqu'à S32).
- [ ] **Step 5: Scénarios** : remplacer `@touch 128 38` → `@touch 114 30`, `358 38` → `322 30`, `588 38` → `530 30`, et mettre à jour le commentaire de positions fixes de `crowpanel.txt`.
- [ ] **Step 6:** Run `./dev.sh test-common` (lit tous les scénarios) et `cd server && go test ./internal/scenario` — Expected : PASS. Run `./dev.sh captures crowpanel-p4 displays/scenarios/crowpanel.txt` — Expected : les onglets changent de page comme avant (relire les PNG).
- [ ] **Step 7: Commit** `feat: onglets, horloge et barre d'état en style terminal (S31)`.

### Task 5: Page Tout en style terminal

**Files:**
- Modify: `displays/crowpanel-p4/ui/page_all.h`, `displays/crowpanel-p4/ui/page_all.cpp` (réécrit)
- Modify: `displays/scenarios/crowpanel-detail.txt` (`@touch` qui ouvrent le détail depuis une ligne d'agent : lignes 12, 47, 56)
- Create: `displays/scenarios/crowpanel-charge.txt`
- Modify (régénérées) : `docs/afficheurs/crowpanel-p4/*.png`

**Interfaces:**
- Consumes: `tui::frame`, `tui::line`, `tui::Run`, couleurs (tâche 3) ; `text_bar`, `state_glyph`, `notice_glyph`, `is_active` (tâche 2) ; `Mascot`, `mood_for`, `Targets`, `Countdowns`, `request_for`, `session_title`, `join` (existants).
- Produces: `PageAll::build(lv_obj_t* parent, const Snapshot& s, const Opener& open)` inchangé de signature ; `parent` = zone de contenu de la tâche 4 (996 × 500).

- [ ] **Step 1: Cadre « quotas »** (pleine largeur) : une rangée par fournisseur de `s.quotas`, dans l'ordre du serveur : mascotte (Claude 3 × 6 px, Copilot 2 px, autres : pastille) dans une colonne de 60 px, puis une ligne par fenêtre : nom du fournisseur (gras, sa couleur ; seulement sur la première ligne, colonne de 8 caractères), `w.caption` (`kDim`, colonne à la largeur du plus long libellé du cadre), `text_bar(w.percent)` couleur `tui::level_color(w.level)`, `w.value` (même couleur, gras si `warning`/`critical`), puis `w.reset` ou `w.count` en `kDim`. Quota illisible (`q.title` non vide ou pas de fenêtre) : une ligne `q.title` (sinon `q.name`) en `kDim` ; avertissement gardé (`q.detail` non vide avec fenêtres) : `!` ambre en fin de première ligne. `q.test` : « données de test » en `kDim` à droite de la première ligne.
- [ ] **Step 2: Cadre « agents en cours · N »** (gauche, 590 px de large, sous les quotas à 12 px, jusqu'au bas de la zone) : N = nombre de `is_active` ; seulement les sessions actives, dans l'ordre du serveur (qui attend d'abord). Ligne d'agent = 2 × `kLine` + 6 px de marge (46 px, zone tactile), rayon 6 ; qui attend : fond `kWaitBg`. Ligne 1 : `state_glyph` (attend : ambre gras ; en cours : couleur du fournisseur), titre (`fill`, `kText`, attend : ambre gras), à droite : attend → compte à rebours `clock_text` ambre gras par `Countdowns` (barre fine `thin_bar` ambre en bas de la ligne) ; en cours → `x.duration` en `kDim`. Ligne 2 : deux espaces puis `join({x.label, x.project, x.model, x.context})` en `kDim` (`fill`), puis `x.via` en couleur du fournisseur s'il existe. Autant de lignes que la hauteur permet, puis « +M » (`kDim`) avec M = actives non montrées. Aucune : « Aucun agent en cours. » (`kDim`). Chaque ligne → `Targets::attach(row, x.id)`.
- [ ] **Step 3: Cadre « notifications · N »** (droite, le reste de la largeur moins 14 px d'écart) : N = `notifications.size() + notifications_more`. Élément = 2 lignes : `notice_glyph(kind) + " " + n.title` gras en `tui::notice_color(kind)` (`fill`), `n.since_text` `kDim` à droite ; puis deux espaces + `n.session` (sinon `n.label`) en `kDim`. Autant que la hauteur permet, puis « +M ». Aucune : « Rien à signaler. ». Chaque élément → `Targets::attach(item, n.session_id, n.id)`.
- [ ] **Step 4: Scénario de charge** `crowpanel-charge.txt` (format de `displays/scenarios/`, messages construits sur `protocol/examples/snapshot-crowpanel-p4.json`) : quotas Claude (5 h 62 % normal, 7 j 83 % warning) et Copilot (40 %, compteur) ; 10 sessions actives dont 2 qui attendent avec demande et compte à rebours, une au titre de 90 caractères, une au titre avec emoji ; 3 sessions au repos et `sessions_more` 2 ; 6 notifications et `notifications_more` 3 ; `@shot charge` ; puis un instantané sans session, sans notification et un quota Claude illisible (`title` « Claude Code introuvable »), `@shot vide` ; puis Claude à 108 % critical, `@shot critique`.
- [ ] **Step 5: Scénario du détail** : recalculer les `@touch` des lignes 12, 47, 56 de `crowpanel-detail.txt` au centre de la 1re et 2e ligne d'agent du nouveau cadre (lire la position sur la capture).
- [ ] **Step 6:** Run `./dev.sh test-common`, `cd server && go test ./internal/scenario`, puis pour chaque `displays/scenarios/crowpanel*.txt` : `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 <fichier>` — Expected : PASS ; captures `charge`, `vide`, `critique` conformes aux points 1–5 de Review Focus (relire les PNG : rien ne dépasse d'un cadre, « … » sur le titre long, « +M » justes, carré à la place de l'emoji sans décalage).
- [ ] **Step 7: Commit** `feat: page Tout en style terminal (S31)`.

### Task 6: Mesure des performances sur la carte

**Files:**
- Modify: `displays/crowpanel-p4/lv_conf.h` (bloc `#ifdef BEACON_PERF`)
- Modify: `displays/crowpanel-p4/firmware/CMakeLists.txt` (définition `BEACON_PERF` pour tous les composants quand la variable vaut 1)
- Modify: `displays/crowpanel-p4/firmware/main/main.cpp` (sous `BEACON_PERF` : `lv_log_register_print_cb` vers `serial::log`)
- Modify: `dev.sh` (`idf` passe toujours `-D BEACON_PERF=${BEACON_PERF:-0}`, pour que le cache cmake ne garde pas l'ancien réglage ; aide de `firmware`/`flash`)
- Modify: `docs/afficheurs/crowpanel-p4.md` (section « Performances »)

**Interfaces:**
- Consumes: `serial::log(const char* format, ...)` (`firmware/main/serial.h:26`), scénario `crowpanel-charge.txt` (tâche 5).
- Produces: `BEACON_PERF=1 ./dev.sh flash crowpanel-p4` donne un firmware qui écrit `# sysmon: … FPS …, refr …ms (render …ms | flush …ms), CPU …%` sur la liaison série.

- [ ] **Step 1:** `lv_conf.h`, sous `BEACON_PERF` (et hors `BEACON_SIM`) : `LV_USE_SYSMON 1`, `LV_USE_PERF_MONITOR 1`, `LV_USE_PERF_MONITOR_LOG_MODE 1`, `LV_USE_LOG 1`, `LV_LOG_LEVEL LV_LOG_LEVEL_WARN`, `LV_LOG_PRINTF 0`. Rappel de rappel `print_cb` : une ligne `serial::log("%s", buf)` (ASCII, sans le `\n` final) — jamais `printf`, qui couperait une ligne du protocole.
- [ ] **Step 2:** Run `./dev.sh firmware crowpanel-p4` puis `BEACON_PERF=1 ./dev.sh firmware crowpanel-p4` — Expected : les deux compilent ; un `./dev.sh firmware crowpanel-p4` ensuite n'a plus le moniteur (vérifier l'absence de `LV_USE_SYSMON` actif dans la sortie de build ou de `# sysmon` au démarrage).
- [ ] **Step 3: Mesure** (carte branchée) : `BEACON_PERF=1 ./dev.sh flash crowpanel-p4` ; `.build/agent-beacon afficheur liberer <port>` ; `./dev.sh scenario -port <port> -pause 10s displays/scenarios/crowpanel-charge.txt` dans un terminal et `./dev.sh monitor crowpanel-p4` dans un autre (ou lire les lignes `# sysmon` relayées par `dev.sh scenario` si elles y apparaissent) ; noter `refr` au changement d'instantané (reconstruction de la page) et `CPU` en régime établi sur la page chargée (deux mascottes, comptes à rebours, secondes). Puis `.build/agent-beacon afficheur reprendre <port>` et `./dev.sh flash crowpanel-p4` (firmware normal).
- [ ] **Step 4: Critères** : reconstruction < **100 ms**, CPU < **20 %**. Tenus : les écrire dans `docs/afficheurs/crowpanel-p4.md` (tableau : mesure, valeur, critère, date, firmware). Non tenus : écrire les valeurs et **s'arrêter pour demander à l'auteur** (pistes de la conception : PSRAM plus rapide, accélérateur 2D, moins d'objets par ligne) — ne pas commencer S32.
- [ ] **Step 5: Commit** `feat: mesure des performances du CrowPanel (S31)`.

### Task 7: Doc et feuille de route

**Files:**
- Modify: `ROADMAP.md` (nouvelle étape « 8 · CrowPanel en style terminal » : S31 coché avec ce qui a été fait, S32, S33 ; ligne S31–S33 dans le tableau des sessions ; « Plus tard » : « Détail d'une session façon transcript : dernières actions, nouveau champ de protocole (planche E) »)
- Modify: `docs/decisions.md` (D75 : CrowPanel en style terminal — chasse fixe 14 px, cadres fins, palette Sobre ; règle, pourquoi, où)
- Modify: `docs/afficheurs/crowpanel-p4.md` (allure, polices, `tui.*`, `tui_text.*`, scénario de charge), `docs/afficheurs/commun.md` (`tui_text.*`)
- Modify: `docs/superpowers/specs/2026-12-10-crowpanel-tui-design.md` (tableau du découpage : la page Tout passe en S31)
- Modify: `CLAUDE.md` (description de `displays/common` et `displays/crowpanel-p4` : `tui_text.*`, `ui/tui.*`, fichier `fonts/mono`, `BEACON_PERF`)

- [ ] **Step 1:** Écrire les changements ci-dessus (français, sans numéro de ticket ni attribution).
- [ ] **Step 2:** Run `./dev.sh test` — Expected : PASS (serveur, barre des menus, tests C++).
- [ ] **Step 3: Commit** `docs: CrowPanel en style terminal, S31`.
