# CrowPanel Advanced 10.1" (ESP32-P4, 1024×600)

L'écran de bureau d'Agent Beacon : plusieurs sessions à la fois, les demandes avec **Autoriser** / **Refuser**, les quotas des deux fournisseurs ensemble. Son code vit dans [`displays/crowpanel-p4/`](../../displays/crowpanel-p4/) ; ce qu'il partage avec l'écran rond (protocole, liaison, comptes à rebours) est dans [`displays/common/`](commun.md).

État : **simulateur prêt, mise en page à venir** (S21–S22). La page montrée aujourd'hui est provisoire (état de la liaison, liste brute des sessions). Le passage sur la carte (pilotes de l'[essai](../essais/crowpanel-p4.md), tactile, son, démarrage) vient en S23, avec le matériel, la compilation et le flashage dans ce document.

## Organisation

| Chemin | Rôle |
| --- | --- |
| `lv_conf.h` | réglages de LVGL 9.5, communs à la carte et au simulateur (RGB565 comme la dalle) ; ceux du poste (mémoire, SDL, PNG) sous `BEACON_SIM` |
| `ui/` | la mise en page (`screen.h`, `screen.cpp`) : LVGL et la liaison de `displays/common` seulement, ni pilote, ni SDL, ni port — le même code sur la carte et dans le simulateur |
| `ui/fonts/` | polices Montserrat Medium avec les accents (ASCII, Latin-1, ’ – — … • →) et les symboles `LV_SYMBOL_*` de LVGL, générées : une taille par ligne de `tailles` |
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
