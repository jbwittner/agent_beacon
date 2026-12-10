# Le hibou, mascotte d'Agent Beacon — design

## Intention

Agent Beacon n'a pas de figure à lui : les écrans montrent les mascottes des
fournisseurs (Claude, Copilot), la barre des menus un gyrophare. Le projet
prend une mascotte : un **hibou en pixel art**, le veilleur qui garde l'œil
ouvert pendant que les agents travaillent. Il apparaît **partout où le
projet se présente lui-même** : écrans d'attente des deux afficheurs,
économiseur, page web, barre des menus, README.

Choisi par l'auteur parmi un renard, un suricate, une luciole, un phare, un
poulpe et un robot gyrophare (croquis animés montrés en conversation).

## Objectifs

- Un seul dessin du hibou, le même partout, reconnaissable de 18 pt (barre
  des menus) à 11 px le pixel (écran).
- Le hibou remplace les mascottes des fournisseurs là où elles ne disent
  rien d'un fournisseur : démarrage, « Déconnecté », refus, et sur le
  rond le message du serveur (le CrowPanel n'a pas de mascotte dans sa
  bande de message, il n'en gagne pas).
- Il dort sur l'économiseur des deux écrans.
- Il devient le favicon et le logo d'en-tête de la page de suivi.
- Il remplace le gyrophare dans la barre des menus, en gabarit et dans les
  couleurs d'alerte de quota.
- Il ouvre le README.

## Non-objectifs

- Le hibou n'est pas un fournisseur : pas de `MascotKind`, pas d'humeur liée
  aux quotas (critique, gris périmé), pas d'entrée dans le protocole.
- Les mascottes Claude et Copilot restent là où elles portent une
  information : pages de quota, page Tout, pages d'outil, notifications du
  rond, ronde de l'économiseur.
- Pas d'animation du hibou dans la barre des menus (icône fixe, comme
  aujourd'hui).

## Anti-objectifs (échec même si « ça marche »)

- Un hibou qui se lit mal à 18 pt ou qui ressemble à une tache.
- Trois copies du dessin qui divergent entre C++, serveur et barre des menus.
- Une dépendance ajoutée, du cgo dans le serveur, du Python, du JavaScript
  pour dessiner le logo.
- Un écran d'attente qui a l'air vivant alors que le lien est perdu
  (« Déconnecté » doit rester visiblement à l'arrêt).

## Le dessin

13 × 14 pixels carrés. Une lettre par pixel, `.` = transparent :

```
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
```

Palette (le hibou garde ses couleurs sur fond sombre `0C0C0C`) :

| Lettre | Rôle | Couleur |
|---|---|---|
| `D` | aigrettes, bord des ailes | `5E3A1A` |
| `B` | corps | `8B5A2B` |
| `F` | disque facial | `C9A06A` |
| `L` | ventre | `E3C79A` |
| `Y` | œil | `F2C14E` |
| `K` | pupille | `1A1A1A` |
| `O` | bec, pattes | `E8762C` |

Version grise (« Déconnecté ») : `D 4A4A4A`, `B 6E6E6E`, `F 9A9A9A`,
`L B5B5B5`, `Y C8C8C8`, `K 1A1A1A`, `O 858585`.

### Poses

Variantes de lignes, le reste de la grille inchangé :

| Pose | Lignes changées |
|---|---|
| ouvert | grille ci-dessus |
| cligne / dort (yeux fermés) | 4 `BFFFFFBFFFFFB`, 5 `BFKKKFOFKKKFB`, 6 `BFFFFFOFFFFFB` |
| regarde à gauche | 5 `BFKYYFOFKYYFB` |
| regarde à droite | 5 `BFYYKFOFYYKFB` |

Trois humeurs du hibou (pas celles des fournisseurs) :

- **veille** : cycle de 40 images à 150 ms — clignement 2 images (38–39, yeux ouverts dès l’apparition),
  regard à gauche (14–19), à droite (26–31), ouvert ailleurs ;
- **dort** : yeux fermés en permanence, et un petit « z » au-dessus de
  l'aigrette droite qui grandit d'une taille toutes les 5 images (trois
  tailles, boucle de 15 images, même minuteur de 150 ms). Couleur du « z » :
  `tui::kBlue` `9DB0F0`. *(Choix du rédacteur.)*
- **endormi gris** (« Déconnecté ») : yeux fermés, palette grise, **pas de
  « z », aucune animation** — le minuteur ne tourne pas. Comme `Mood::Grey`
  des fournisseurs (« grise et immobile ») : l'écran perdu ne doit pas avoir
  l'air vivant. *(Choix du rédacteur, tiré de l'anti-objectif.)*

### Source unique

Le dessin vit dans un fichier texte, **`displays/common/hibou.txt`** : la
grille, puis une ligne par couleur (`B 8B5A2B`), puis les variantes de
lignes par pose. C'est la référence. Chaque langue en garde une copie
compilée (le firmware ne lit pas de fichier, `go:embed` ne sort pas du
module) et **un test par copie vérifie qu'elle est égale au fichier** :
test C++ dans `displays/common/tests`, test Go dans `server/` et dans
`menubar/` (comme les tests qui lisent déjà `protocol/examples`).

## Où il apparaît

### Afficheurs (`displays/common`, rond, CrowPanel)

- **Code commun** : `owl_pose.*` (sans LVGL, testé : `owl_frame(OwlMood,
  step)` → grille de la pose, `z` présent ou non et sa taille) et
  `ui/owl.*` (LVGL : un objet par pixel ou par bande comme `Mascot`,
  minuteur LVGL arrêté quand le parent est détruit, `set_mood`,
  `set_grey`, taille de pixel en paramètre). Ajoutés à `sim.mk` et aux
  `CMakeLists.txt` des firmwares (glob déjà en place pour `common/ui`).
- **Rond** (`round-s3/ui/screen.cpp`, `cover.*`) : démarrage = hibou
  **veille** à la place des deux mascottes ; « Déconnecté » = hibou **endormi
  gris** (immobile) à la place de la mascotte grise du dernier fournisseur (la variable
  `provider_` et son suivi disparaissent s'ils ne servent plus qu'à ça) ;
  refus = hibou **veille** (le texte et les anneaux disent le refus) ;
  message du serveur = hibou **veille**. Économiseur : le hibou **dort**
  sous l'heure, Claude et Copilot continuent leur tour.
- **CrowPanel** (`crowpanel-p4/ui/screen.cpp` `full_screen`,
  `saver_view.*`) : mêmes règles — démarrage veille, « Déconnecté » endormi
  gris, refus veille ; économiseur : hibou qui dort à côté de l'heure
  `beacon_mono_48`, les deux mascottes continuent de marcher.
- Taille de pixel : 4 px sur le rond (52 × 56), 5 px sur le CrowPanel
  (65 × 70) dans les cadres d'attente, à ajuster à l'œil sur les captures.
- Captures régénérées (`./dev.sh captures round-s3` et `crowpanel-p4` sur
  les scénarios de démarrage, d'états, de repos) et remplacées dans
  `docs/afficheurs/`.

### Page de suivi (`server/internal/web`)

- `GET /favicon.svg` : le hibou en SVG, un `<rect>` par bande de pixels de
  même couleur, `shape-rendering="crispEdges"`, généré en Go au démarrage
  depuis la copie Go du dessin (comme `internal/charts`, sans JS). Pas de
  `/favicon.ico` : `<link rel="icon" type="image/svg+xml"
  href="/favicon.svg">` dans la page suffit aux navigateurs visés.
- Logo d'en-tête : le même SVG en ligne, à gauche du titre, 2 px par pixel
  (26 × 28), `aria-hidden`.
- CSP inchangée (`default-src 'self'` couvre l'image) ; `Host` vérifié comme
  les autres routes ; GET/HEAD seulement.

### Barre des menus (`menubar/internal/icon`)

- 44 × 44 px (22 pt en @2x), inchangé. Le hibou à **3 px par pixel**
  (39 × 42), centré, sans anticrénelage (pixel art net).
- **Gabarit** : silhouette noire opaque, les pixels `Y` (œil) transparents,
  les `K` (pupille) opaques — un œil en anneau, ce qui garde le hibou
  lisible en une seule teinte ; bec et ventre fondus dans la silhouette.
- **Alerte** (`Colored`) : même masque rempli en orange `E8890C` ou rouge
  `E5484D`, comme aujourd'hui.
- Le gyrophare disparaît (code et tests de forme).

### README et doc

- `docs/hibou.svg` : le SVG du favicon, versionné, en tête du README ; un
  test serveur vérifie qu'il est égal à ce que sert `/favicon.svg` (mise à
  jour par `-update`, comme les exemples du protocole).
- Docs mises à jour : `docs/afficheurs/commun.md`, `round-s3.md`,
  `crowpanel-p4.md`, `docs/interface.md` (favicon, logo), `docs/serveur.md`
  (route), README, CLAUDE.md (la ligne « gyrophare, chosen by the author »
  devient le hibou).
- `docs/decisions.md` : **D83** — le hibou est la mascotte du projet ; il
  remplace le gyrophare de la barre des menus et les mascottes des
  fournisseurs sur les écrans qui ne parlent d'aucun fournisseur ; pourquoi
  (une identité, et une image qui ne ment pas sur un fournisseur quand
  aucune donnée n'est arrivée).
- `ROADMAP.md` : une ligne pour ce travail.

## Approches considérées

1. **Écrans d'attente seulement** — petit, mais le projet n'a toujours pas
   d'identité hors des afficheurs.
2. **Écrans d'attente + économiseur + favicon** — recommandé en conversation :
   identité sans toucher à l'icône choisie auparavant.
3. **Partout, barre des menus comprise** — **choisi par l'auteur.** Coût : le
   gyrophare, choisi auparavant, disparaît ; le hibou doit tenir en gabarit
   monochrome 18 pt, d'où l'œil en anneau.

## Laissé au constructeur

- Découpage de `ui/owl.*` en objets LVGL (par pixel, par bande, ou canvas),
  du moment que le coût de rendu reste du même ordre que `Mascot`.
- Position exacte du hibou dans les cadres et l'économiseur, réglée sur les
  captures.
- Format exact de `hibou.txt` (sections, commentaires) tant qu'il reste
  lisible à la main et lu par les trois tests.
- Découpage en commits.
