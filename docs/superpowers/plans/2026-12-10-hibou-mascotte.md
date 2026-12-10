# Le hibou, mascotte d'Agent Beacon — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Le hibou en pixel art devient la figure d'Agent Beacon : écrans d'attente et économiseur des deux afficheurs, favicon et logo de la page, icône de la barre des menus, README.

**Architecture:** Un fichier texte de référence (`displays/common/hibou.txt`) ; une copie compilée par langue (C++ commun, paquet Go `server/internal/owl`, `menubar/internal/icon`), chacune vérifiée égale au fichier par un test. Côté afficheurs, une logique de pose sans LVGL (`owl_pose.*`, testée) et un widget LVGL commun (`ui/owl.*`) branché dans les pleins écrans et les économiseurs. Côté serveur, un SVG généré en Go servi en `/favicon.svg`.

**Tech Stack:** C++17 + LVGL 9.5 (afficheurs, simulateurs SDL2), Go ≥ 1.27 sans dépendance (serveur), Go + cgo/systray (barre des menus).

**Spec:** `docs/superpowers/specs/2026-12-10-hibou-mascotte-design.md`

## Global Constraints

- Commentaires, textes et docs en français ; journaux série en ASCII.
- Aucune dépendance ajoutée, pas de cgo dans `server/`, pas de Python, pas de JavaScript pour dessiner.
- Dessin : 13 × 14 pixels carrés ; palette `D 5E3A1A`, `B 8B5A2B`, `F C9A06A`, `L E3C79A`, `Y F2C14E`, `K 1A1A1A`, `O E8762C` ; gris `D 4A4A4A`, `B 6E6E6E`, `F 9A9A9A`, `L B5B5B5`, `Y C8C8C8`, `K 1A1A1A`, `O 858585`.
- Image : 150 ms. Veille : boucle de 40 images. Dort : « z » `9DB0F0`, une taille de plus toutes les 5 images, boucle de 15. Endormi gris : immobile, sans « z », sans minuteur.
- Les mascottes Claude et Copilot restent partout où elles portent une information (pages, notifications, ronde de l'économiseur).
- Chaque fonctionnalité = code + tests + docs dans le même changement (docs regroupées dans la tâche 7, qui ferme la série).
- `CLAUDE.md`, `ROADMAP.md` et `docs/decisions.md` peuvent avoir des modifications d'une autre session dans l'arbre de travail : ne commiter que ses propres morceaux. Si un fichier à commiter contient déjà des modifications étrangères, s'arrêter et demander (pas de `git add -p` interactif).
- Après un changement dans `server/` ou `menubar/` : `./dev.sh test`. Dans `displays/` : `./dev.sh test-common`.

## Review Focus

1. **« Déconnecté » qui bouge** : le hibou gris ne doit lancer aucun minuteur. Le test `hibou_endormi_gris_immobile` (tâche 1) le fixe côté logique, et le relecteur vérifie dans `ui/owl.cpp` qu'aucun `lv_timer` n'est créé pour `OwlMood::Off`.
2. **Hibou détruit avec son parent** (`lv_obj_clean` d'un plein écran qui change, ou de l'économiseur qui se cache) pendant que son minuteur tourne : plantage. `Owl` suit le motif de `Mascot` (`LV_EVENT_DELETE` arrête le minuteur). La séquence est rejouée par `rond-etats.txt` et `crowpanel-demarrage.txt` (démarrage → relié → Déconnecté) dans les captures des tâches 2 et 3.
3. **Rendu de l'économiseur sur la carte** : à chaque image, seul le « z » (ou les trois lignes des yeux) doit être touché, jamais tout le hibou. Le relecteur le vérifie dans `Owl::apply`.
4. **`hibou.txt` retouché à la main** (fin de ligne CRLF, espaces en fin de ligne, ligne vide en plus) : les trois lecteurs de test ignorent `\r`, les espaces de fin et les lignes vides. C'est couvert par les tests d'égalité des tâches 1, 4 et 6, qui doivent passer sur un fichier en CRLF (un cas dans chaque lecteur).
5. **Icône de la barre des menus en gabarit** : macOS ne garde que l'alpha. Un alpha intermédiaire donnerait un hibou flou. Le test `TestTemplateBinaire` (tâche 6) exige un alpha de 0 ou 255 seulement.

---

### Task 1: Dessin de référence et poses (C++ commun, sans LVGL)

**Files:**
- Create: `displays/common/hibou.txt`, `displays/common/owl_pose.h`, `displays/common/owl_pose.cpp`, `displays/common/tests/test_owl_pose.cpp`
- Modify: `dev.sh:154` (`COMMON_SRC` + `displays/common/owl_pose.cpp`), `dev.sh:168` (ajouter `-DHIBOU_FILE="\"$PWD/displays/common/hibou.txt\""`), `displays/sim.mk:33` (+ `$(COMMUN)/owl_pose.cpp`)

**Interfaces:**
- Produces (namespace `beacon`) :
  - `enum class OwlMood { Awake, Asleep, Off };` — veille, dort, endormi gris
  - `enum class OwlEyes { Open, Closed, Left, Right };`
  - `constexpr int kOwlCols = 13, kOwlRows = 14; constexpr uint32_t kOwlFrameMs = 150;`
  - `struct OwlColor { char key; uint32_t rgb; };` ; `extern const OwlColor kOwlColors[7]; extern const OwlColor kOwlGreyColors[7];`
  - `struct OwlPose { OwlEyes eyes = OwlEyes::Open; int z = 0; /* 0 sans, 1..3 taille */ };`
  - `OwlPose owl_pose(uint32_t step, OwlMood mood);`
  - `bool owl_animated(OwlMood mood);` — false pour `Off`
  - `bool owl_grey(OwlMood mood);` — true pour `Off`
  - `std::array<std::string_view, kOwlRows> owl_rows(OwlEyes eyes);` — grille de la pose

- [ ] **Step 1: Écrire `displays/common/hibou.txt`**

Format : `#` = commentaire, lignes vides ignorées, sections entre crochets. Contenu exact :

```
# hibou.txt — la mascotte d'Agent Beacon (13 × 14), référence unique.
# Copies vérifiées par test : displays/common/owl_pose.cpp,
# server/internal/owl/owl.go, menubar/internal/icon/icon.go.
[grille]
D...........D
DD.........DD
BDBBBBBBBBBDB
BBFFFFBFFFFBB
BFYYYFBFYYYFB
BFYKYFOFYKYFB
BFYYYFOFYYYFB
BBFFFBBBFFFBB
DBLLLLLLLLLBD
DBLBLBLBLBLBD
DBLLLLLLLLLBD
.DBLBLBLBLBD.
..DBBBBBBBD..
...OO...OO...
[couleurs]
D 5E3A1A
B 8B5A2B
F C9A06A
L E3C79A
Y F2C14E
K 1A1A1A
O E8762C
[gris]
D 4A4A4A
B 6E6E6E
F 9A9A9A
L B5B5B5
Y C8C8C8
K 1A1A1A
O 858585
[ferme]
4 BFFFFFBFFFFFB
5 BFKKKFOFKKKFB
6 BFFFFFOFFFFFB
[gauche]
5 BFKYYFOFKYYFB
[droite]
5 BFYYKFOFYYKFB
```

- [ ] **Step 2: Écrire les tests qui échouent** dans `test_owl_pose.cpp` (style `TEST(...)`/`CHECK(...)` de `check.h`)

```cpp
TEST(hibou_veille_cycle) {
  using beacon::OwlEyes; using beacon::OwlMood;
  CHECK(beacon::owl_pose(0, OwlMood::Awake).eyes == OwlEyes::Closed);
  CHECK(beacon::owl_pose(1, OwlMood::Awake).eyes == OwlEyes::Closed);
  CHECK(beacon::owl_pose(2, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(13, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(14, OwlMood::Awake).eyes == OwlEyes::Left);
  CHECK(beacon::owl_pose(19, OwlMood::Awake).eyes == OwlEyes::Left);
  CHECK(beacon::owl_pose(20, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(26, OwlMood::Awake).eyes == OwlEyes::Right);
  CHECK(beacon::owl_pose(31, OwlMood::Awake).eyes == OwlEyes::Right);
  CHECK(beacon::owl_pose(32, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(40, OwlMood::Awake).eyes == OwlEyes::Closed);  // boucle
  CHECK(beacon::owl_pose(14, OwlMood::Awake).z == 0);
}
TEST(hibou_dort_z) {
  // yeux fermés partout ; z 1 (0–4), 2 (5–9), 3 (10–14), 1 à 15
  for (uint32_t s : {0u, 4u, 5u, 9u, 10u, 14u, 15u}) CHECK(beacon::owl_pose(s, beacon::OwlMood::Asleep).eyes == beacon::OwlEyes::Closed);
  CHECK(beacon::owl_pose(0, beacon::OwlMood::Asleep).z == 1);
  CHECK(beacon::owl_pose(4, beacon::OwlMood::Asleep).z == 1);
  CHECK(beacon::owl_pose(5, beacon::OwlMood::Asleep).z == 2);
  CHECK(beacon::owl_pose(10, beacon::OwlMood::Asleep).z == 3);
  CHECK(beacon::owl_pose(15, beacon::OwlMood::Asleep).z == 1);
}
TEST(hibou_endormi_gris_immobile) {
  for (uint32_t s : {0u, 7u, 26u, 1000u}) {
    CHECK(beacon::owl_pose(s, beacon::OwlMood::Off).eyes == beacon::OwlEyes::Closed);
    CHECK(beacon::owl_pose(s, beacon::OwlMood::Off).z == 0);
  }
  CHECK(!beacon::owl_animated(beacon::OwlMood::Off));
  CHECK(beacon::owl_animated(beacon::OwlMood::Awake));
  CHECK(beacon::owl_animated(beacon::OwlMood::Asleep));
  CHECK(beacon::owl_grey(beacon::OwlMood::Off));
  CHECK(!beacon::owl_grey(beacon::OwlMood::Asleep));
}
TEST(hibou_lignes_des_poses) {
  CHECK(beacon::owl_rows(beacon::OwlEyes::Closed)[5] == "BFKKKFOFKKKFB");
  CHECK(beacon::owl_rows(beacon::OwlEyes::Left)[5] == "BFKYYFOFKYYFB");
  CHECK(beacon::owl_rows(beacon::OwlEyes::Right)[4] == "BFYYYFBFYYYFB");  // seule la ligne 5 change
  CHECK(beacon::owl_rows(beacon::OwlEyes::Open)[13] == "...OO...OO...");
}
TEST(hibou_egal_au_fichier) {
  // lit HIBOU_FILE (#error s'il n'est pas défini, comme EXAMPLES_DIR) ;
  // lecteur : ignore '#', lignes vides, '\r' et espaces de fin ; sections
  // [grille] [couleurs] [gris] [ferme] [gauche] [droite].
  // CHECK : owl_rows(Open) == [grille] ligne à ligne ; kOwlColors == [couleurs] ;
  // kOwlGreyColors == [gris] ; owl_rows(Closed)[4..6], owl_rows(Left)[5],
  // owl_rows(Right)[5] == les sections de pose.
}
TEST(hibou_lecteur_crlf) {
  // le même lecteur, appelé sur le contenu du fichier avec "\r\n" partout
  // et deux lignes vides de plus, donne les mêmes sections.
}
```

- [ ] **Step 3: Lancer, constater l'échec**

Run: `./dev.sh test-common`
Expected: échec de compilation, `owl_pose.h` introuvable.

- [ ] **Step 4: Implémenter `owl_pose.h/.cpp`** avec les interfaces ci-dessus. Commentaire d'en-tête en français, à la manière de `mascot_pose.h`. La grille et les variantes sont des tableaux `constexpr` de `std::string_view`.

- [ ] **Step 5: Lancer, constater le succès**

Run: `./dev.sh test-common`
Expected: tous les tests passent (les existants et les 6 nouveaux).

- [ ] **Step 6: Commit**

```bash
git add displays/common/hibou.txt displays/common/owl_pose.h displays/common/owl_pose.cpp displays/common/tests/test_owl_pose.cpp dev.sh displays/sim.mk
git commit -m "feat(afficheurs): dessin et poses du hibou, mascotte d'Agent Beacon"
```

### Task 2: Widget LVGL commun `ui/owl.*` et le rond

Le widget n'a pas de test unitaire (le code LVGL n'entre jamais dans les tests C++). Il est vérifié par le premier écran qui l'utilise, le rond, et ses captures.

**Files:**
- Create: `displays/common/ui/owl.h`, `displays/common/ui/owl.cpp`
- Modify: `displays/round-s3/ui/cover.h`, `cover.cpp`, `screen.h`, `screen.cpp:150-212`, `saver_view.h`, `saver_view.cpp`
- Captures : `docs/afficheurs/round-s3/rond-demarrage.png`, `rond-deconnecte.png`, `rond-economiseur.png`, et le refus et le message s'ils ont une capture

**Interfaces:**
- Consumes: tout `owl_pose.h` (tâche 1).
- Produces (namespace `beacon`) :
  - `class Owl { public: Owl(lv_obj_t* parent, OwlMood mood, int pixel); ~Owl(); void set_mood(OwlMood mood); lv_obj_t* obj() const; };` — non copiable
  - Taille de `obj()` : `(kOwlCols + 3) × (kOwlRows + 3)` pixels. La grille est dessinée à (0, 3), et le « z » occupe la bande de 3 × 3 pixels en haut à droite, au-dessus de l'aigrette droite.
  - `round_s3::CoverContent` : le champ `mascots` est remplacé par `OwlMood owl = OwlMood::Awake;`.

- [ ] **Step 1: Implémenter `Owl`**, sur le modèle de `Mascot` (`ui/mascot.cpp`) :
  - un objet LVGL par suite horizontale de pixels de même couleur ;
  - les lignes 4 à 6 (les yeux) sont refaites seulement quand `eyes` change ;
  - le « z » est une petite forme de taille 1 à 3, redimensionnée en place ;
  - le minuteur `kOwlFrameMs` n'est créé que si `owl_animated(mood)`, et il est supprimé par `set_mood(Off)` et par `LV_EVENT_DELETE` ;
  - les couleurs viennent de `owl_grey(mood) ? kOwlGreyColors : kOwlColors`.

  Le dessin du « z » est libre, tant qu'il tient dans 3 × 3 pixels et reste lisible.

- [ ] **Step 2: Brancher le rond.**
  - `Cover` dessine un `Owl` (4 px par pixel) à la place de la rangée de mascottes.
  - `show_covers` : démarrage `Awake`, « Déconnecté » `Off`, refus `Awake`, message du serveur `Awake`.
  - Supprimer `provider_` et son suivi dans `draw` (il ne servait qu'à la mascotte grise).
  - `SaverView` : un `Owl` `Asleep` (4 px), centré sous l'heure, créé à `show` et détruit à `hide`, comme les marcheurs. Claude et Copilot gardent leur tour.

- [ ] **Step 3: Construire et capturer**

Run: `./dev.sh captures round-s3 -o docs/afficheurs/round-s3 displays/scenarios/rond-etats.txt`, puis la même chose avec `rond-repos.txt` et `rond-notifications.txt`.
Expected : compilation sans avertissement (`-Werror`), et des PNG où le hibou remplace les mascottes sur le démarrage, « Déconnecté » (gris, yeux fermés, sans « z »), le refus et le message. Sur l'économiseur, le hibou dort sous l'heure et les deux mascottes tournent. Regarder chaque PNG modifié (outil Read) ; ajuster la position si quelque chose déborde du cadran ou chevauche le texte.

- [ ] **Step 4: Tests communs toujours verts**

Run: `./dev.sh test-common`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add displays/common/ui/owl.h displays/common/ui/owl.cpp displays/round-s3/ui docs/afficheurs/round-s3/*.png
git commit -m "feat(rond): le hibou sur les pleins écrans et l'économiseur"
```

### Task 3: CrowPanel

**Files:**
- Modify: `displays/crowpanel-p4/ui/screen.h:89-107`, `screen.cpp:314-360` (`full_screen`), `saver_view.h`, `saver_view.cpp`
- Captures : `docs/afficheurs/crowpanel-p4/demarrage.png`, `deconnecte.png`, `refus.png`, `economiseur.png`, `reveil.png`, `apres-refus.png`

**Interfaces:**
- Consumes: `Owl`, `OwlMood` (tâches 1 et 2).
- Produces : `overlay_mascots_` est remplacé par `std::unique_ptr<Owl> overlay_owl_;`.

- [ ] **Step 1: `full_screen`**
  - Hibou à 5 px par pixel, en colonne gauche du cadre 720 × 200, à (0, 20).
  - Le texte commence à x = 110, avec une largeur intérieure de `kW - 30 - 110`.
  - `Boot` → `Awake`, à la place des deux mascottes ; `Disconnected` → `Off` ; `Refused` → `Awake`.
  - La clé `overlay_key_` reste la même (le hibou suit le `kind`).
  - La bande de message n'est pas touchée.

- [ ] **Step 2: `SaverView`** : un `Owl` `Asleep` (5 px), centré au-dessus de l'heure (`LV_ALIGN_CENTER`, y = -130), créé à `show` et détruit à `hide`. Les deux marcheurs ne changent pas.

- [ ] **Step 3: Construire et capturer**

Run: `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-demarrage.txt`, puis la même chose avec `crowpanel-repos.txt` et `refus.txt`.
Expected : compilation sans avertissement ; le hibou apparaît sur le démarrage, « Déconnecté » (gris, immobile), le refus et l'économiseur. Regarder chaque PNG modifié et ajuster la position si le texte est coupé ou chevauché.

- [ ] **Step 4: Commit**

```bash
git add displays/crowpanel-p4/ui docs/afficheurs/crowpanel-p4/*.png
git commit -m "feat(crowpanel): le hibou sur les pleins écrans et l'économiseur"
```

### Task 4: Paquet Go `server/internal/owl` et `docs/hibou.svg`

**Files:**
- Create: `server/internal/owl/owl.go`, `server/internal/owl/owl_test.go`, `docs/hibou.svg` (produit par `-update`)

**Interfaces:**
- Produces:
  - `var Grid = [14]string{…}` (la grille ouverte) ; `var Colors = map[byte]string{'D': "#5E3A1A", …}` ;
  - `func SVG() []byte` — `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 13 14" width="13" height="14" shape-rendering="crispEdges">`, puis un `<rect x y width="n" height="1" fill="#…"/>` par suite horizontale de même couleur, dans l'ordre des lignes, sans espace superflu ; résultat calculé une fois (`sync.OnceValue`).

- [ ] **Step 1: Écrire les tests qui échouent**
  - `TestEgalAuFichier` : lit `filepath.Join("..", "..", "..", "displays", "common", "hibou.txt")` avec le même lecteur tolérant (`#`, lignes vides, `\r`, espaces de fin). Vérifie que `Grid` est égale à `[grille]` et que `Colors` est égale à `[couleurs]` (« #RRGGBB » en majuscules).
  - `TestLecteurCRLF` : vérifie que le lecteur rend les mêmes sections sur le contenu converti en CRLF, avec des lignes vides en plus.
  - `TestSVG` : vérifie que `SVG()` commence par `<svg ` et contient `viewBox="0 0 13 14"`, que le premier rect est `<rect x="0" y="0" width="1" height="1" fill="#5E3A1A"/>`, et qu'aucun rect ne porte `fill` pour `.`. Il compare aussi l'octet près avec `filepath.Join("..", "..", "..", "docs", "hibou.svg")`, que le drapeau `-update` réécrit (motif de `internal/charts`).

- [ ] **Step 2: Lancer, constater l'échec** — Run: `cd server && go test ./internal/owl` — Expected: FAIL (paquet vide).

- [ ] **Step 3: Implémenter `owl.go`** (commentaire de paquet en français, source = `displays/common/hibou.txt`).

- [ ] **Step 4: Générer la référence, relancer** — Run: `cd server && go test ./internal/owl -update && go test ./internal/owl` — Expected: PASS ; `docs/hibou.svg` créé. L'ouvrir (outil Read) pour vérifier qu'il montre le hibou.

- [ ] **Step 5: Commit**

```bash
git add server/internal/owl docs/hibou.svg
git commit -m "feat(serveur): le hibou en SVG, généré en Go"
```

### Task 5: Favicon et logo de la page de suivi

**Files:**
- Modify: `server/internal/web/web.go:199-211` (route), `server/internal/web/page.html:3-17`, `server/internal/web/static/page.css:36-45`
- Test: `server/internal/web/web_test.go` (ou un nouveau `hibou_test.go` dans le paquet)

**Interfaces:**
- Consumes: `owl.SVG() []byte` (tâche 4).
- Produces : la route `GET /favicon.svg`.

- [ ] **Step 1: Écrire les tests qui échouent**
  - `TestFavicon` : `GET /favicon.svg` avec Host `127.0.0.1:7342` doit répondre 200, `Content-Type: image/svg+xml`, `Cache-Control: max-age=86400`, et le corps doit être égal à `owl.SVG()`.
  - `TestFaviconHost` : le même GET avec Host `evil.example` doit répondre 421.
  - `TestFaviconPost` : `POST /favicon.svg` doit répondre 405.
  - `TestPageHibou` : la page `/` doit contenir `<link rel="icon" type="image/svg+xml" href="/favicon.svg">` et `<img class="hibou" src="/favicon.svg" width="26" height="28" alt="">`.

- [ ] **Step 2: Lancer, constater l'échec** — Run: `cd server && go test ./internal/web -run 'Favicon|PageHibou'` — Expected: FAIL (404, balises absentes).

- [ ] **Step 3: Implémenter.**
  - Ajouter `mux.HandleFunc("GET /favicon.svg", s.serveFavicon)`.
  - Ajouter les deux balises dans le `<head>` et le `<header>` (l'image avant `<h1>`).
  - En CSS : `.hibou { image-rendering: pixelated; }`, avec l'alignement vertical dans `header`.
  - La CSP ne change pas.

- [ ] **Step 4: Lancer, constater le succès** — Run: `./dev.sh test` — Expected: PASS (serveur, barre des menus, C++).

- [ ] **Step 5: Commit**

```bash
git add server/internal/web
git commit -m "feat(web): le hibou en favicon et en logo de la page"
```

### Task 6: Icône de la barre des menus

**Files:**
- Modify: `menubar/internal/icon/icon.go` (gyrophare retiré), `menubar/internal/icon/icon_test.go`

**Interfaces:**
- Produces (inchangées pour `cmd/beacon-menubar`) : `const Size = 44`, `func Template() []byte`, `func Colored(c color.NRGBA) []byte`, `Warning`, `Critical`.
- Interne : `var grid = [14]string{…}` (copie), échelle 3, décalage (2, 1). Un pixel est opaque si sa lettre n'est ni `.` ni `Y`.

- [ ] **Step 1: Réécrire les tests (qui échouent)**
  - `TestEgalAuFichier` : `grid` doit être égale à la section `[grille]` de `filepath.Join("..", "..", "..", "displays", "common", "hibou.txt")`. Le lecteur est tolérant, avec un cas en CRLF.
  - `TestTemplateBinaire` : l'image doit faire 44 × 44 et chaque alpha doit valoir 0 ou 255.
  - `TestTemplateMasque` : alpha 255 en (2, 1) (`D` de la grille (0, 0)) et en (2+3·3, 1+3·5) (pupille `K`) ; alpha 0 en (2+3·2, 1+3·4) (œil `Y`), en (0, 0) et en (43, 43) (hors grille).
  - `TestColored` : même masque, couleur `Critical` aux pixels opaques.

- [ ] **Step 2: Lancer, constater l'échec** — Run: `cd menubar && go test ./internal/icon` — Expected: FAIL.

- [ ] **Step 3: Implémenter** : supprimer le code du gyrophare et l'anticrénelage. Le commentaire de paquet décrit le hibou en gabarit, avec l'œil en anneau.

- [ ] **Step 4: Lancer, constater le succès** — Run: `./dev.sh test` puis `./dev.sh build` — Expected: PASS, et `.build/beacon-menubar` construit.

- [ ] **Step 5: Commit**

```bash
git add menubar/internal/icon
git commit -m "feat(barre des menus): le hibou remplace le gyrophare"
```

### Task 7: Docs, décision, CLAUDE.md, ROADMAP, README, firmwares

**Files:**
- Modify: `README.md` (`![Agent Beacon](docs/hibou.svg)` en tête, en version agrandie : `<img src="docs/hibou.svg" width="104" alt="Le hibou d'Agent Beacon">`), `docs/decisions.md` (**D83**), `CLAUDE.md`, `ROADMAP.md`, `docs/afficheurs/commun.md`, `docs/afficheurs/round-s3.md`, `docs/afficheurs/crowpanel-p4.md`, `docs/interface.md`, `docs/serveur.md`

- [ ] **Step 1: Vérifier l'arbre** — Run: `git status --short CLAUDE.md ROADMAP.md docs/decisions.md` — Si l'un d'eux est modifié par quelqu'un d'autre, s'arrêter et demander à l'auteur avant d'y toucher.

- [ ] **Step 2: Écrire les docs.**
  - **D83** : règle (le hibou est la mascotte du projet ; il remplace le gyrophare et les mascottes des fournisseurs sur les écrans qui ne parlent d'aucun fournisseur), pourquoi (une identité ; ne pas montrer un fournisseur quand aucune donnée n'est arrivée), où (`hibou.txt` et ses trois copies).
  - CLAUDE.md : `displays/common` (`hibou.txt`, `owl_pose.*`, `ui/owl.*`), `server/internal/owl`, la route `/favicon.svg`, l'icône de la barre des menus (la phrase « gyrophare, chosen by the author » devient le hibou, D83), et les pleins écrans et économiseurs des deux écrans.
  - Docs d'écrans : où le hibou apparaît, avec ses trois humeurs.
  - `interface.md` : le favicon et le logo.
  - `serveur.md` : la route et le paquet `owl`.
  - ROADMAP : une ligne « Mascotte : le hibou » avec le lien vers ce plan.

- [ ] **Step 3: Vérification d'ensemble** — Run: `./dev.sh test && ./dev.sh build` — Expected: PASS. Puis, si `./dev.sh doctor` voit ESP-IDF : `./dev.sh firmware round-s3 && ./dev.sh firmware crowpanel-p4` — Expected : les deux firmwares se construisent (le glob de `main/CMakeLists.txt` prend les nouveaux fichiers communs ; dev.sh le touche quand la liste change). Le flashage reste à l'auteur.

- [ ] **Step 4: Commit**

```bash
git add README.md docs/decisions.md CLAUDE.md ROADMAP.md docs/afficheurs/commun.md docs/afficheurs/round-s3.md docs/afficheurs/crowpanel-p4.md docs/interface.md docs/serveur.md
git commit -m "docs: le hibou, mascotte d'Agent Beacon (D83)"
```
