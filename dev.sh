#!/usr/bin/env bash
# Raccourcis de développement d'Agent Beacon : une commande par geste.
# Voir docs/serveur.md (serveur, service) et docs/poste-de-dev.md (outils).
set -euo pipefail
cd "$(dirname "$0")"

BUILD=.build                       # programmes compilés (ignoré par git)
SERVER_BIN="$BUILD/agent-beacon"
MENUBAR_BIN="$BUILD/beacon-menubar"   # icône de barre des menus (cgo), à côté du serveur
HOOK_BIN="$BUILD/beacon-hook"         # hook de Claude Code, à côté du serveur
CONSOLE_BIN="$BUILD/sim-console"       # simulateur d'afficheur en mode texte (displays/console)
COMMON_TESTS="$BUILD/tests-common"     # tests de displays/common

# Versions épinglées des outils (docs/poste-de-dev.md).
GO_MIN=1.27
IDF_VERSION=6.1.1
IDF_PATH="${IDF_PATH:-$HOME/esp/esp-idf}"
IDF_TOOLS_PATH="${IDF_TOOLS_PATH:-$HOME/.espressif}"

# Service (LaunchAgent macOS) : ./dev.sh install.
NAME=agent-beacon
SERVICE_LABEL=tech.wittner.agent-beacon
SERVICE_DIR="$HOME/Library/Application Support/$NAME"   # aussi le dossier de config.json
SERVICE_BIN="$SERVICE_DIR/agent-beacon"
SERVICE_MENUBAR="$SERVICE_DIR/beacon-menubar"
SERVICE_HOOK="$SERVICE_DIR/beacon-hook"
SERVICE_PLIST="$HOME/Library/LaunchAgents/$SERVICE_LABEL.plist"
LOG_DIR="$HOME/Library/Logs/$NAME"
LOG_FILE="$LOG_DIR/agent-beacon.log"    # journal plafonné, écrit par le serveur
LAUNCHD_LOG="$LOG_DIR/launchd.log"      # sortie brute : plantages seulement
SERVICE_DOMAIN="gui/$(id -u)"

# Ancien service beacon-host (supprimé du dépôt, tag v1.4.0) : retiré par
# ./dev.sh install. Son cache (~/Library/Caches/agent-beacon) reste pour
# l'import des quotas (étape 7).
OLD_LABEL=tech.wittner.agent-beacon.host
OLD_PLIST="$HOME/Library/LaunchAgents/$OLD_LABEL.plist"
OLD_BIN="$SERVICE_DIR/beacon-host"

usage() {
  cat <<'EOF'
Usage : ./dev.sh <commande> [arguments...]

  build              compile le serveur (.build/agent-beacon), le hook de Claude Code
                     (.build/beacon-hook) et, sur macOS, l'icône de barre des menus
                     (.build/beacon-menubar)
  test               go vet et tests du serveur et de l'icône (arguments en plus :
                     go test, ex. -race), puis tests C++ de displays/common
  test-common        tests C++ de displays/common seuls (compilateur C++ du système)
  run [options]      compile et lance le serveur au premier plan (Ctrl-C arrête) ;
                     -demo ajoute une source de démonstration
  check [options]    vérifie la configuration (config.json) et les outils suivis
  devices            liste les afficheurs branchés (port, VID/PID) et les simulateurs en
                     marche, sans ouvrir leur port
  sim [console|<écran>] [options]
                     compile et lance un simulateur d'afficheur derrière un pty : le serveur
                     en marche (service ou run) l'ouvre comme une carte. console (défaut) :
                     en mode texte, on répond au clavier (a N, r N, x N) ; crowpanel-p4,
                     round-s3 : la mise en page de l'écran dans une fenêtre SDL2 (LVGL
                     téléchargé et vérifié au premier besoin)
  captures <écran> [-o dossier] [scénario]
                     rejoue un scénario (défaut : displays/scenarios/visite.txt) dans le
                     simulateur de l'écran, sans fenêtre : un PNG par @shot (défaut :
                     .build/captures/<écran>)
  fonts <écran>      régénère les polices de displays/<écran>/ui/fonts (npx lv_font_conv)
  scenario [-port p | -sim nom] fichier
                     rejoue un scénario (displays/scenarios/) vers un afficheur, à la place
                     du serveur : le simulateur en marche par défaut, une carte avec -port
  decide [-m msg] <demande> <allow|deny>
                     décide une demande du serveur en marche (jeton local), comme les
                     boutons de la page ; <demande> : identifiant montré par la page
  dismiss <notification>
                     acquitte une notification du serveur en marche (jeton local) ; une
                     permission acquittée reste en attente, rien n'est refusé
  pause on|off       met le serveur en marche en pause (aucune décision acceptée, la
                     surveillance continue) ou la lève, comme la page et l'icône
  hooks [install|uninstall|status]
                     seul : affiche le bloc « hooks » de settings.json qui branche Claude
                     Code, pour un essai dans un projet ; install / uninstall / status :
                     pose, retire ou vérifie ces hooks dans ~/.claude/settings.json (autres
                     hooks intacts, sauvegarde avant écriture) ; beacon-hook du service
                     s'il est installé, sinon celui de .build
  e2e claude [args]  tests de bout en bout avec le vrai Claude Code (haiku) piloté dans un
                     terminal virtuel, contre un serveur de test à part ; demande un Claude
                     connecté, ~1 min, un peu de tokens (c'est celui de la CI)
  e2e opencode [args]
                     tests de bout en bout avec le vrai service opencode du poste (lancer
                     opencode Desktop ou la TUI avant : en échec sinon) ; quelques
                     secondes, un peu de crédits du modèle (docs/sources.md)
  e2e sim [args]     le simulateur console relié par pty à un serveur de test avec la
                     démo : instantanés reçus, décision et acquittement renvoyés (~30 s)
                     [args] : passés à go test, par exemple -run 'TestE2E/refusée'
  firmware <écran>   compile le firmware d'un écran (crowpanel-p4, round-s3) avec ESP-IDF, dans
                     .build/firmware-<écran> ; BEACON_PERF=1 devant (firmware, flash) : mesure
                     des performances de LVGL dans le journal série (CrowPanel)
  flash <écran> [-port p]
                     compile et flashe la carte (port trouvé par son VID:PID, sinon -port) ;
                     le serveur en marche libère le port avant et le reprend après
  monitor <écran> [-port p]
                     journal série de la carte (idf.py monitor, Ctrl-] pour quitter), port
                     libéré du serveur de même
  doctor             vérifie le poste de dev (outils pour compiler et flasher), n'installe rien
  version            version du dépôt (celle injectée dans le serveur)

  install            installe le serveur comme service (macOS) : lancé à l'ouverture de
                     session, relancé s'il plante ; relancer pour mettre à jour.
                     Retire l'ancien service beacon-host s'il est encore là
  restart            relance le service (après une modification de config.json, vérifiée avant)
  status             état du service et dernières lignes du journal
  logs               suit le journal du service (Ctrl-C pour quitter)
  uninstall          arrête et retire le service et ses hooks de Claude Code (journal et
                     config.json restent)
                     install, restart, status, logs, uninstall : macOS seulement

  clean              supprime les fichiers de compilation
EOF
}

repo_version() {
  git describe --tags --always --dirty 2>/dev/null || echo inconnue
}

need_go() {
  command -v go >/dev/null || {
    echo "Go introuvable ($GO_MIN ou plus) : ./dev.sh doctor" >&2
    exit 1
  }
}

build_server() {
  need_go
  mkdir -p "$BUILD"
  (cd server && go build -ldflags "-X main.version=$(repo_version)" -o "../$SERVER_BIN" ./cmd/agent-beacon)
  (cd server && go build -o "../$HOOK_BIN" ./cmd/beacon-hook)
  build_menubar
}

# Icône de barre des menus : cgo (AppKit), donc macOS et les outils en ligne
# de commande Xcode. Sans eux, le serveur tourne sans icône.
build_menubar() {
  [ "$(uname -s)" = Darwin ] || return 0
  if ! xcode-select -p >/dev/null 2>&1; then
    echo "Icône non compilée : outils en ligne de commande Xcode absents (./dev.sh doctor)." >&2
    return 0
  fi
  (cd menubar && CGO_ENABLED=1 go build -o "../$MENUBAR_BIN" ./cmd/beacon-menubar)
}


# --- displays/common (C++, compilé sur le poste) ------------------------------
# Le compilateur C++ du système (clang des outils en ligne de commande Xcode,
# g++ ou clang sous Linux), sans cmake : quelques fichiers, aucune dépendance.
CXXFLAGS_COMMON=(-std=c++17 -O1 -Wall -Wextra -Werror -Idisplays/common)
COMMON_SRC=(displays/common/json.cpp displays/common/protocol.cpp displays/common/link.cpp displays/common/pager.cpp displays/common/mascot_pose.cpp displays/common/owl_pose.cpp displays/common/saver.cpp displays/common/detail_state.cpp displays/common/chime.cpp displays/common/line_out.cpp displays/common/clock.cpp displays/common/beeps.cpp displays/common/tui_text.cpp displays/common/alert.cpp)

need_cxx() {
  command -v "${CXX:-c++}" >/dev/null || {
    echo "compilateur C++ introuvable (${CXX:-c++}) : ./dev.sh doctor" >&2
    exit 1
  }
}

# test_common : compile et lance les tests de displays/common (exemples du
# protocole lus dans protocol/examples).
test_common() {
  need_cxx
  mkdir -p "$BUILD"
  "${CXX:-c++}" "${CXXFLAGS_COMMON[@]}" -DEXAMPLES_DIR="\"$PWD/protocol/examples\"" \
    -DSCENARIOS_DIR="\"$PWD/displays/scenarios\"" -DHIBOU_FILE="\"$PWD/displays/common/hibou.txt\"" \
    -o "$COMMON_TESTS" "${COMMON_SRC[@]}" displays/common/host/scenario.cpp displays/common/tests/*.cpp
  "$COMMON_TESTS"
}

# build_console : le simulateur en mode texte (version du dépôt annoncée dans son hello).
build_console() {
  need_cxx
  mkdir -p "$BUILD"
  "${CXX:-c++}" "${CXXFLAGS_COMMON[@]}" -DBEACON_VERSION="\"$(repo_version)\"" \
    -o "$CONSOLE_BIN" "${COMMON_SRC[@]}" displays/common/host/pty_port.cpp displays/console/main.cpp
}

# --- Simulateurs graphiques (LVGL + SDL2, displays/<écran>/sim) ---------------
# Même mise en page que la carte (displays/<écran>/ui), dans une fenêtre SDL
# branchée au serveur par un pty, ou sans fenêtre pour les captures. LVGL est
# téléchargé une fois (archive GitHub du tag, empreinte vérifiée) dans .cache/,
# que ./dev.sh clean garde ; la compilation passe par make (displays/sim.mk),
# sans cmake. Version : celle du firmware (idf_component.yml de l'écran).
LVGL_VERSION=9.5.0
LVGL_SHA256=34a955cdf3a2d005507b704e87357af669a114523b6d3f77b5344fdc68717bc6
LVGL_CACHE=.cache/lvgl
LVGL_DIR="$LVGL_CACHE/lvgl-$LVGL_VERSION"
LV_FONT_CONV="lv_font_conv@1.5.3"   # version figée : polices reproductibles
# Police à chasse fixe des pages en style terminal (CrowPanel) : JetBrains
# Mono (licence OFL), archive de la version publiée, empreinte vérifiée,
# seules les deux TTF et la licence gardées dans .cache/.
MONO_VERSION=2.304
MONO_SHA256=6f6376c6ed2960ea8a963cd7387ec9d76e3f629125bc33d1fdcd7eb7012f7bbf
MONO_DIR=".cache/fonts/jetbrains-mono-$MONO_VERSION"
SCREENS=(crowpanel-p4 round-s3)     # écrans qui ont un simulateur graphique

need_sdl2() {
  command -v sdl2-config >/dev/null || {
    echo "SDL2 introuvable (simulateurs des écrans) : ./dev.sh doctor" >&2
    exit 1
  }
}

need_screen() {
  local s
  for s in "${SCREENS[@]}"; do [ "$1" = "$s" ] && return 0; done
  echo "écran inconnu : $1 (écrans : ${SCREENS[*]})" >&2
  exit 1
}

# lvgl_sources : sources de LVGL dans $LVGL_DIR (src/, lvgl.h, polices de
# scripts/built_in_font), téléchargées et vérifiées au premier besoin.
lvgl_sources() {
  [ -f "$LVGL_DIR/.verifie" ] && return 0
  local archive="$LVGL_CACHE/lvgl-$LVGL_VERSION.tar.gz" sum top="lvgl-$LVGL_VERSION"
  mkdir -p "$LVGL_CACHE"
  echo "Téléchargement de LVGL $LVGL_VERSION (archive GitHub, ~97 Mo, une seule fois)..." >&2
  curl -fL# --proto '=https' --retry 2 -o "$archive.part" \
    "https://github.com/lvgl/lvgl/archive/refs/tags/v$LVGL_VERSION.tar.gz"
  sum="$(shasum -a 256 "$archive.part" | cut -d' ' -f1)"
  if [ "$sum" != "$LVGL_SHA256" ]; then
    rm -f "$archive.part"
    echo "empreinte de l'archive LVGL inattendue : $sum (attendue $LVGL_SHA256) ; rien gardé" >&2
    exit 1
  fi
  rm -rf "$LVGL_DIR"
  tar -xzf "$archive.part" -C "$LVGL_CACHE" "$top/src" "$top/lvgl.h" "$top/lvgl_private.h" "$top/lv_version.h" \
    "$top/LICENCE.txt" "$top/scripts/built_in_font"
  rm -f "$archive.part"   # 97 Mo : les sources extraites suffisent
  echo "$LVGL_SHA256" >"$LVGL_DIR/.verifie"
}

# build_sim <écran> : compile .build/sim-<écran> ; écrit son chemin dans SIM_BIN.
build_sim() {
  local screen=$1 out="$BUILD/sim-$1" version
  need_screen "$screen"
  need_sdl2
  need_cxx
  lvgl_sources
  mkdir -p "$out"
  version="#define BEACON_VERSION \"$(repo_version)\""
  [ "$(cat "$out/version.h" 2>/dev/null)" = "$version" ] || echo "$version" >"$out/version.h"
  # macOS : cible = version du système, comme la SDL2 de Homebrew (sinon ld
  # avertit) ; remplace un MACOSX_DEPLOYMENT_TARGET plus ancien de l'environnement.
  [ "$(uname -s)" = Darwin ] && export MACOSX_DEPLOYMENT_TARGET="$(sw_vers -productVersion | cut -d. -f1).0"
  SIM_BIN="$out/sim-$screen"
  make -s -f displays/sim.mk -j "$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)" \
    ECRAN="displays/$screen" LVGL="$LVGL_DIR" SORTIE="$out" PROGRAMME="$SIM_BIN" \
    CC="${CC:-cc}" CXX="${CXX:-c++}" SDL_CFLAGS="$(sdl2-config --cflags)" SDL_LIBS="$(sdl2-config --libs)"
}

# sim [console|<écran>] [options] : le simulateur console par défaut.
sim() {
  if [ $# -eq 0 ] || [ "${1#-}" != "$1" ]; then set -- console "$@"; fi
  local which=$1
  shift
  if [ "$which" = console ]; then
    build_console
    exec "$CONSOLE_BIN" "$@"
  fi
  build_sim "$which"
  exec "$SIM_BIN" "$@"
}

# captures <écran> [-o dossier] [scénario] : rejoue le scénario sans fenêtre
# (horloge virtuelle) et écrit un PNG par @shot.
captures() {
  [ $# -ge 1 ] || { echo "Usage : ./dev.sh captures <écran> [-o dossier] [scénario]" >&2; exit 2; }
  local screen=$1 dir scenario=displays/scenarios/visite.txt
  shift
  dir="$BUILD/captures/$screen"
  while [ $# -gt 0 ]; do
    case "$1" in
      -o) [ $# -ge 2 ] || { echo "-o attend un dossier" >&2; exit 2; }; dir=$2; shift 2 ;;
      *) scenario=$1; shift ;;
    esac
  done
  build_sim "$screen"
  mkdir -p "$dir"
  "$SIM_BIN" -captures "$dir" "$scenario"
}

# mono_sources : JetBrains Mono Regular et Bold dans $MONO_DIR, téléchargées
# et vérifiées au premier besoin.
mono_sources() {
  [ -f "$MONO_DIR/.verifie" ] && return 0
  local archive=".cache/fonts/jetbrains-mono-$MONO_VERSION.zip" sum
  mkdir -p ".cache/fonts"
  echo "Téléchargement de JetBrains Mono $MONO_VERSION (~5 Mo, une seule fois)..." >&2
  curl -fL# --proto '=https' --retry 2 -o "$archive.part" \
    "https://github.com/JetBrains/JetBrainsMono/releases/download/v$MONO_VERSION/JetBrainsMono-$MONO_VERSION.zip"
  sum="$(shasum -a 256 "$archive.part" | cut -d' ' -f1)"
  if [ "$sum" != "$MONO_SHA256" ]; then
    rm -f "$archive.part"
    echo "empreinte de l'archive JetBrains Mono inattendue : $sum (attendue $MONO_SHA256) ; rien gardé" >&2
    exit 1
  fi
  rm -rf "$MONO_DIR"
  mkdir -p "$MONO_DIR"
  unzip -q -j "$archive.part" fonts/ttf/JetBrainsMono-Regular.ttf fonts/ttf/JetBrainsMono-Bold.ttf OFL.txt -d "$MONO_DIR"
  rm -f "$archive.part"
  echo "$MONO_SHA256" >"$MONO_DIR/.verifie"
}

# Symboles des pages en style terminal, en plus du texte : blocs pleins et
# huitièmes (barres), ombre légère, ● ○ ◆, ✓ ✗, et ❯ ⎿ ✻ ⏸ avec leurs
# remplaçants └ ‖. Les requis manquants font échouer la génération ; un
# facultatif manquant est seulement signalé (l'écran prend son remplaçant).
MONO_SYMS="0x2588-0x258F,0x2591,0x25CF,0x25CB,0x25C6,0x2713,0x2717,0x276F,0x23BF,0x273B,0x23F8,0x2514,0x2016"
MONO_REQUIRED="2588 2589 258A 258B 258C 258D 258E 258F 2591 25CF 25CB 25C6 2713 2717"
MONO_OPTIONAL="276F 23BF 273B 23F8 2514 2016"

# mono_font <ttf> <taille> <nom> <sortie> <plage texte> : lv_font_conv refuse
# une plage sans aucun glyphe ; un symbole facultatif absent de la police est
# retiré de la liste et la génération relancée, un requis absent arrête tout.
mono_font() {
  local syms="$MONO_SYMS" err cp
  while :; do
    if err="$(npx --yes "$LV_FONT_CONV" --no-compress --no-prefilter --bpp 4 --size "$2" \
      --font "$1" --range "$5,$syms" \
      --format lvgl --lv-include lvgl.h --lv-font-name "$3" --force-fast-kern-format -o "$4" 2>&1 >/dev/null)"; then
      return 0
    fi
    cp="$(printf '%s' "$err" | sed -n 's/.*in range 0x\([0-9a-fA-F]*\)-0x.*/\1/p' | head -1 | tr 'a-f' 'A-F')"
    case " $MONO_OPTIONAL " in
      *" $cp "*) syms="$(printf '%s' ",$syms," | sed "s/,0x$cp,/,/; s/^,//; s/,$//")" ;;
      *) echo "$err" >&2; return 1 ;;
    esac
  done
}

# mono_check <fichier.c> : chaque code point requis a son glyphe (lv_font_conv
# écrit /* U+XXXX "…" */ devant chacun).
mono_check() {
  local c missing="" absent=""
  for c in $MONO_REQUIRED; do grep -q "U+$c " "$1" || missing="$missing U+$c"; done
  for c in $MONO_OPTIONAL; do grep -q "U+$c " "$1" || absent="$absent U+$c"; done
  [ -z "$absent" ] || echo "$1 : glyphes facultatifs absents (remplaçants utilisés) :$absent" >&2
  [ -z "$missing" ] || { echo "$1 : glyphes requis absents :$missing" >&2; return 1; }
}

# fonts <écran> : régénère les polices de displays/<écran>/ui/fonts (Montserrat
# Medium de LVGL, ASCII + Latin-1 + ponctuation française, et les symboles
# intégrés de LVGL) par lv_font_conv (npx, Node.js), puis, si le fichier
# « mono » existe, les polices à chasse fixe qu'il liste (« 14 Regular »,
# « 14 Bold », « 48 Regular chiffres » : chiffres, « : » et espace, « 24 Bold
# valeurs » : chiffres, espace, % , . - / —) :
# beacon_mono_14, beacon_mono_14_bold, beacon_mono_48, beacon_mono_24_bold.
# Les .c générés sont
# commités : compiler n'a pas besoin de Node.
fonts() {
  [ $# -eq 1 ] || { echo "Usage : ./dev.sh fonts <écran>" >&2; exit 2; }
  need_screen "$1"
  command -v npx >/dev/null || { echo "npx introuvable (Node.js) : ./dev.sh doctor" >&2; exit 1; }
  lvgl_sources
  local out="displays/$1/ui/fonts" ttf="$LVGL_DIR/scripts/built_in_font/Montserrat-Medium.ttf"
  local woff="$LVGL_DIR/scripts/built_in_font/FontAwesome5-Solid+Brands+Regular.woff"
  # ASCII, Latin-1 (accents, « », °, ·), Œ œ Ÿ, ‘ ’ “ ” – — … • € → ; symboles
  # LV_SYMBOL_* de LVGL.
  local text="0x20-0x7E,0xA0-0xFF,0x152,0x153,0x178,0x2013,0x2014,0x2018,0x2019,0x201C,0x201D,0x2022,0x2026,0x20AC,0x2192"
  local syms="61441,61448,61451,61452,61453,61457,61459,61461,61465,61468,61473,61478,61479,61480,61502,61507,61512,61515,61516,61517,61521,61522,61523,61524,61543,61544,61550,61552,61553,61556,61559,61560,61561,61563,61587,61589,61636,61637,61639,61641,61664,61671,61674,61683,61724,61732,61787,61931,62016,62017,62018,62019,62020,62087,62099,62212,62189,62810,63426,63650"
  local size name
  mkdir -p "$out"
  for size in $(cat "$out/tailles"); do
    name="beacon_font_$size"
    npx --yes "$LV_FONT_CONV" --no-compress --no-prefilter --bpp 4 --size "$size" \
      --font "$ttf" --range "$text" --font "$woff" --range "$syms" \
      --format lvgl --lv-include lvgl.h --lv-font-name "$name" --force-fast-kern-format -o "$out/$name.c"
    # L'en-tête généré cite les chemins des polices : normalisés, pour que
    # deux générations soient identiques d'un poste à l'autre.
    sed -i.bak -e "s|--font [^ ]*/Montserrat-Medium.ttf|--font Montserrat-Medium.ttf|" \
      -e "s|--font [^ ]*/FontAwesome5|--font FontAwesome5|" -e "s| -o [^ ]*$||" "$out/$name.c"
    rm -f "$out/$name.c.bak"
    echo "$out/$name.c"
  done
  [ -f "$out/mono" ] || return 0
  mono_sources
  local weight subset file range
  while read -r size weight subset; do
    [ -n "$size" ] || continue
    case "$weight" in
      Regular) name="beacon_mono_$size" ;;
      Bold) name="beacon_mono_${size}_bold" ;;
      *) echo "$out/mono : graisse inconnue « $weight » (Regular ou Bold)" >&2; exit 1 ;;
    esac
    file="$MONO_DIR/JetBrainsMono-$weight.ttf"
    # Sous-ensembles d'une grande taille (tout le texte prendrait beaucoup de
    # place) : chiffres = chiffres, « : » et espace (heure de l'économiseur) ;
    # valeurs = chiffres, espace, insécable, % , . - / et — (pourcentages des
    # quotas de la page Tout).
    case "$subset" in
      chiffres) range="0x20,0x30-0x3A" ;;
      valeurs) range="0x20,0x25,0x2C-0x39,0xA0,0x2014" ;;
      "") range="" ;;
      *) echo "$out/mono : sous-ensemble inconnu « $subset » (chiffres ou valeurs)" >&2; exit 1 ;;
    esac
    if [ -n "$range" ]; then
      npx --yes "$LV_FONT_CONV" --no-compress --no-prefilter --bpp 4 --size "$size" --font "$file" --range "$range" \
        --format lvgl --lv-include lvgl.h --lv-font-name "$name" --force-fast-kern-format -o "$out/$name.c" >/dev/null
    else
      mono_font "$file" "$size" "$name" "$out/$name.c" "$text"
    fi
    sed -i.bak -e "s|--font [^ ]*/JetBrainsMono-|--font JetBrainsMono-|" -e "s| -o [^ ]*$||" "$out/$name.c"
    rm -f "$out/$name.c.bak"
    [ -n "$range" ] || mono_check "$out/$name.c" || exit 1
    echo "$out/$name.c"
  done <"$out/mono"
}

# --- ESP-IDF -----------------------------------------------------------------
# L'environnement Python d'IDF porte la version de Python dans son nom
# (idf6.1_py3.14_env) : export.sh doit tourner avec ce Python-là. Mettre son
# bin/ en tête du PATH évite le premier python3 venu (celui de PlatformIO, sans
# certificats, par exemple), sans rien supposer de la machine.

idf_env_dir() {
  local minor="${IDF_VERSION%.*}" dir=""
  for d in "$IDF_TOOLS_PATH"/python_env/idf"${minor}"_py*_env; do
    [ -x "$d/bin/python" ] && dir="$d"
  done
  printf '%s' "$dir"
}

# load_idf : charge ESP-IDF dans le shell courant (à appeler dans un sous-shell).
load_idf() {
  local env_dir
  env_dir="$(idf_env_dir)"
  [ -n "$env_dir" ] || return 1
  export IDF_PATH IDF_TOOLS_PATH
  export PATH="$env_dir/bin:$PATH"
  # shellcheck disable=SC1091
  . "$IDF_PATH/export.sh" >/dev/null 2>&1
}

# --- Firmwares (ESP-IDF, displays/<écran>/firmware) ------------------------------
# Construits hors de l'arbre (dossier de build et sdkconfig dans
# .build/firmware-<écran>) ; managed_components/ reste dans le projet (ignoré
# par git), dependencies.lock est commité. Flasher libère d'abord le port du
# serveur en marche (agent-beacon afficheur liberer) et le lui rend ensuite,
# même sur échec ou Ctrl-C.

FIRMWARE_SCREENS="crowpanel-p4 round-s3"

need_firmware() {
  case " $FIRMWARE_SCREENS " in
    *" ${1:-?} "*) ;;
    *) echo "firmware inconnu : ${1:-?} (écrans : $FIRMWARE_SCREENS)" >&2; exit 1 ;;
  esac
}

# idf <écran> <arguments idf.py…> : idf.py sur le projet du firmware, IDF
# chargé dans un sous-shell (export.sh ne supporte pas set -u).
idf() {
  local screen=$1
  shift
  ( set +u
    load_idf || { echo "ESP-IDF $IDF_VERSION introuvable : ./dev.sh doctor" >&2; exit 1; }
    idf.py -C "displays/$screen/firmware" -B "$BUILD/firmware-$screen" \
      -D SDKCONFIG="$PWD/$BUILD/firmware-$screen/sdkconfig" "$@" )
}

# build_firmware <écran> : version du dépôt dans main/version.h (réécrit
# seulement s'il change), puis idf.py build ; une fois compilé, la version est
# notée comme firmware attendu de ce modèle (agent-beacon afficheur attendu,
# dans le cache du serveur) : le serveur signale un écran qui en tourne une
# autre.
build_firmware() {
  local screen=$1 version header v
  need_firmware "$screen"
  header="displays/$screen/firmware/main/version.h"
  v="$(repo_version)"
  version="#define BEACON_VERSION \"$v\""
  [ "$(cat "$header" 2>/dev/null)" = "$version" ] || echo "$version" >"$header"
  mkdir -p "$BUILD/firmware-$screen"
  # main/CMakeLists.txt relève les sources par file(GLOB), figé au premier
  # passage de cmake (IDF refuse CONFIGURE_DEPENDS) : une source ajoutée ou
  # retirée le fait toucher, cmake se relance.
  local list="$BUILD/firmware-$screen/sources.txt" now
  now="$(ls displays/"$screen"/ui/*.cpp displays/"$screen"/ui/fonts/*.c displays/common/*.cpp displays/common/ui/*.cpp)"
  if [ "$(cat "$list" 2>/dev/null)" != "$now" ]; then
    touch "displays/$screen/firmware/main/CMakeLists.txt"
    printf '%s\n' "$now" >"$list"
  fi
  idf "$screen" -D BEACON_PERF="${BEACON_PERF:-0}" build
  build_server
  "$SERVER_BIN" afficheur attendu "$screen" "$v"
}

# firmware_port <écran> [port] : le port donné, sinon l'unique port USB de la
# carte (son VID:PID dans agent-beacon devices), sinon une erreur.
firmware_port() {
  local vidpid ports n
  case "$1" in
    crowpanel-p4) vidpid="1A86:7522" ;;  # pont CH340K
    round-s3) vidpid="303A:1001" ;;      # USB natif de l'ESP32-S3 (Serial/JTAG)
  esac
  if [ -n "${2:-}" ]; then echo "$2"; return 0; fi
  ports="$("$SERVER_BIN" devices | awk -v v="$vidpid" '$2 == v { print $1 }')"
  n="$(printf '%s\n' "$ports" | grep -c . || true)"
  case "$n" in
    1) echo "$ports" ;;
    0) echo "aucun port $vidpid branché ($1) : ./dev.sh devices, ou -port /dev/cu.…" >&2; return 1 ;;
    *) echo "plusieurs ports $vidpid branchés : choisir avec -port parmi :" >&2
       printf '  %s\n' $ports >&2
       return 1 ;;
  esac
}

# port_free <port> : attend (5 s au plus) que plus personne ne tienne le port
# (le serveur ferme sa liaison en arrière-plan).
port_free() {
  local i
  for i in $(seq 1 50); do
    lsof "$1" >/dev/null 2>&1 || return 0
    sleep 0.1
  done
  echo "$1 encore ouvert par : $(lsof -t "$1" 2>/dev/null | tr '\n' ' ')" >&2
  return 1
}

RELEASED_PORT=""
# resume_port : rend au serveur le port libéré (une seule fois).
resume_port() {
  [ -n "$RELEASED_PORT" ] || return 0
  local port=$RELEASED_PORT
  RELEASED_PORT=""
  "$SERVER_BIN" afficheur reprendre "$port" ||
    echo "port non repris (rebranché pendant l'opération ?) : le serveur le rouvrira seul" >&2
}

# with_port_released <port> <commande…> : libère le port du serveur en marche,
# lance la commande, puis rend toujours le port. Serveur injoignable (code 3) :
# personne ne tient le port, la commande part directement. Serveur qui refuse :
# rien n'est lancé (flasher pendant que le serveur rouvre le port casserait le
# flash).
with_port_released() {
  local port=$1 rc=0
  shift
  "$SERVER_BIN" afficheur liberer "$port" || rc=$?
  case "$rc" in
    0) RELEASED_PORT=$port
       trap resume_port EXIT
       port_free "$port" || { resume_port; return 1; } ;;
    3) echo "aucun serveur en marche : $port est libre" ;;
    *) echo "le serveur refuse de libérer $port : rien n'est lancé." >&2
       echo "  port pas encore vu (relevé toutes les 10 s) : réessayer dans quelques secondes, ou rebrancher" >&2
       echo "  service plus ancien que cette commande : ./dev.sh install" >&2
       return 1 ;;
  esac
  rc=0
  "$@" || rc=$?
  resume_port
  trap - EXIT
  return "$rc"
}

# firmware_cmd <firmware|flash|monitor> <écran> [-port p]
firmware_cmd() {
  local what=$1 screen=${2:-} port_arg="" port
  need_firmware "$screen"
  shift 2
  while [ $# -gt 0 ]; do
    case "$1" in
      -port) port_arg=${2:-}; shift 2 ;;
      *) echo "option inconnue : $1 (seule : -port /dev/cu.…)" >&2; exit 1 ;;
    esac
  done
  case "$what" in
    firmware) build_firmware "$screen"; return ;;
    flash) build_firmware "$screen" ;;
  esac
  build_server
  port="$(firmware_port "$screen" "$port_arg")" || exit 1
  # /dev/tty.X est le jumeau de /dev/cu.X (macOS) : on travaille sur /dev/cu.X,
  # celui que le serveur ouvre (lsof ne voit que le nom ouvert).
  port="${port/#\/dev\/tty./\/dev\/cu.}"
  case "$what" in
    flash) with_port_released "$port" idf "$screen" -D BEACON_PERF="${BEACON_PERF:-0}" -p "$port" -b 921600 flash ;;
    monitor) with_port_released "$port" idf "$screen" -p "$port" monitor ;;
  esac
}

# --- doctor ------------------------------------------------------------------

DOCTOR_MISSING=0
ok()   { printf '  ok      %s\n' "$1"; }
miss() { printf '  MANQUE  %s\n          → %s\n' "$1" "$2"; DOCTOR_MISSING=$((DOCTOR_MISSING + 1)); }
warn() { printf '  note    %s\n          → %s\n' "$1" "$2"; }

# version_ge 1.27.1 1.27 : vrai si $1 >= $2 (majeur.mineur).
version_ge() {
  local a1 a2 b1 b2
  IFS=. read -r a1 a2 _ <<<"$1"
  IFS=. read -r b1 b2 _ <<<"$2"
  [ "${a1:-0}" -gt "${b1:-0}" ] || { [ "${a1:-0}" -eq "${b1:-0}" ] && [ "${a2:-0}" -ge "${b2:-0}" ]; }
}

# has_certs <python> : le Python vérifie les certificats TLS (vérifié sans réseau).
has_certs() {
  "$1" - <<'EOF' 2>/dev/null
import os, ssl, sys
paths = ssl.get_default_verify_paths()
ok = ssl.create_default_context().cert_store_stats()["x509_ca"] > 0 \
    or (paths.cafile and os.path.exists(paths.cafile)) \
    or (paths.capath and os.path.isdir(paths.capath) and os.listdir(paths.capath))
sys.exit(0 if ok else 1)
EOF
}

# e2e claude|opencode|sim [args go test] : tests de bout en bout, un outil à
# la fois. claude : le vrai Claude Code dans un terminal virtuel (celui de la
# CI) ; opencode : le vrai service local d'opencode, exigé (en échec s'il ne
# tourne pas) ; sim : le simulateur console relié par pty à un serveur de
# test avec la démo. Un -run dans les arguments remplace celui de l'outil.
e2e() {
  local target="${1:-}" run
  case "$target" in
    claude)   run='^TestE2E$' ;;
    opencode) run='^TestOpencode$' ;;
    sim)      run='^TestSimulateur$' ;;
    *) echo "usage : ./dev.sh e2e claude|opencode|sim [arguments de go test]" >&2; exit 2 ;;
  esac
  shift
  build_server
  if [ "$target" = sim ]; then build_console; fi
  (cd server && go vet -tags e2e ./e2e/ &&
    BEACON_E2E_BUILD="$PWD/../$BUILD" BEACON_E2E_OPENCODE=$([ "$target" = opencode ] && echo required) \
      go test -tags e2e -count=1 -v -timeout 20m -run "$run" ./e2e/ "$@")
}

doctor() {
  echo "Poste de dev (rien n'est installé ; docs/poste-de-dev.md pour le pas à pas) :"
  echo
  echo "Base"
  if [ "$(uname -s)" != Darwin ]; then
    warn "système $(uname -s)" "seul macOS est pris en charge pour l'instant (service, pilotes, ioreg)"
  fi
  if xcode-select -p >/dev/null 2>&1; then
    ok "outils en ligne de commande Xcode ($(xcode-select -p))"
  else
    miss "outils en ligne de commande Xcode" "xcode-select --install"
  fi
  if command -v git >/dev/null; then ok "git"; else miss "git" "xcode-select --install"; fi
  if command -v "${CXX:-c++}" >/dev/null; then
    ok "compilateur C++ ${CXX:-c++} (tests de displays/common, simulateur console)"
  else
    miss "compilateur C++ (${CXX:-c++})" "xcode-select --install"
  fi
  if command -v go >/dev/null; then
    local gov
    gov="$(go env GOVERSION)"; gov="${gov#go}"
    if version_ge "$gov" "$GO_MIN"; then ok "Go $gov"; else miss "Go $gov (il faut $GO_MIN ou plus)" "brew upgrade go, ou https://go.dev/dl/"; fi
  else
    miss "Go $GO_MIN ou plus" "brew install go, ou https://go.dev/dl/"
  fi

  echo
  echo "Firmwares (ESP-IDF $IDF_VERSION, cibles esp32s3 et esp32p4)"
  local idf_ok=0
  if [ -f "$IDF_PATH/tools/cmake/version.cmake" ]; then
    local v
    v="$(awk -F'[ )]' '/^set\(IDF_VERSION_(MAJOR|MINOR|PATCH) / { printf "%s%s", sep, $2; sep="." }' "$IDF_PATH/tools/cmake/version.cmake")"
    if [ "$v" = "$IDF_VERSION" ]; then
      ok "ESP-IDF $v ($IDF_PATH)"; idf_ok=1
    else
      miss "ESP-IDF $v dans $IDF_PATH, il faut $IDF_VERSION" "cd $IDF_PATH && git fetch --tags && git checkout v$IDF_VERSION && git submodule update --init --recursive && ./install.sh esp32s3,esp32p4"
    fi
  else
    miss "ESP-IDF $IDF_VERSION ($IDF_PATH absent ; IDF_PATH pour un autre dossier)" "git clone -b v$IDF_VERSION --recursive https://github.com/espressif/esp-idf.git $IDF_PATH"
  fi

  local env_dir
  env_dir="$(idf_env_dir)"
  if [ "$idf_ok" = 1 ]; then
    if [ -z "$env_dir" ]; then
      miss "environnement Python d'IDF (rien dans $IDF_TOOLS_PATH/python_env)" "$IDF_PATH/install.sh esp32s3,esp32p4   (avec un Python qui a ses certificats en tête du PATH)"
    elif has_certs "$env_dir/bin/python"; then
      ok "environnement Python d'IDF ($(basename "$env_dir")), certificats TLS présents"
    else
      miss "environnement Python d'IDF sans certificats TLS ($(basename "$env_dir")) : les composants d'IDF ne se téléchargeront pas" "réinstaller : rm -rf $env_dir && SSL_CERT_FILE=/etc/ssl/cert.pem $IDF_PATH/install.sh esp32s3,esp32p4"
    fi
  fi

  if [ "$idf_ok" = 1 ] && [ -n "$env_dir" ]; then
    # Un sous-shell charge IDF et dit ce qu'il trouve.
    local found
    found="$( (load_idf || exit 0
               for c in idf.py xtensa-esp32s3-elf-gcc riscv32-esp-elf-gcc cmake ninja; do
                 command -v "$c" >/dev/null && echo "$c"
               done) )"
    has() { grep -qx "$1" <<<"$found"; }
    if has idf.py; then ok "idf.py chargeable (export.sh)"; else miss "export.sh d'IDF ne se charge pas" "$IDF_PATH/install.sh esp32s3,esp32p4, puis ./dev.sh doctor"; fi
    if has xtensa-esp32s3-elf-gcc; then ok "compilateur esp32s3 (écran rond)"; else miss "compilateur esp32s3 (écran rond)" "$IDF_PATH/install.sh esp32s3"; fi
    if has riscv32-esp-elf-gcc; then ok "compilateur esp32p4 (CrowPanel)"; else miss "compilateur esp32p4 (CrowPanel)" "$IDF_PATH/install.sh esp32p4"; fi
    if has cmake && has ninja; then ok "cmake et ninja (outils d'IDF)"; else miss "cmake ou ninja" "$env_dir/bin/python $IDF_PATH/tools/idf_tools.py install cmake ninja"; fi
  fi

  local first_py
  first_py="$(command -v python3 || true)"
  if [ -n "$first_py" ] && ! has_certs "$first_py"; then
    warn "le premier python3 du PATH ($first_py) n'a pas de certificats TLS" "sans effet sur dev.sh (il charge le Python d'IDF), mais install.sh d'IDF échouera avec lui : le lancer avec SSL_CERT_FILE=/etc/ssl/cert.pem"
  fi

  echo
  echo "Simulateurs et polices"
  if command -v sdl2-config >/dev/null; then ok "SDL2 $(sdl2-config --version)"; else miss "SDL2 (simulateurs des écrans)" "brew install sdl2"; fi
  if command -v npx >/dev/null; then ok "npx (génération des polices)"; else miss "npx (génération des polices)" "brew install node"; fi

  echo
  echo "Pilotes"
  if [ "$(uname -s)" = Darwin ]; then
    if systemextensionsctl list 2>/dev/null | grep -q 'cn.wch.CH34xVCPDriver.*activated enabled'; then
      ok "pilote WCH CH34x (port série du CrowPanel)"
    else
      miss "pilote WCH CH34x (port série du CrowPanel)" "installer tools/pilotes/CH34xVCPDriver.dmg (tools/pilotes/README.md)"
    fi
  fi
  ok "écran rond : USB natif, aucun pilote"

  echo
  if [ "$DOCTOR_MISSING" -eq 0 ]; then
    echo "Tout y est."
  else
    echo "$DOCTOR_MISSING élément(s) manquant(s)."
    return 1
  fi
}

# --- Service (LaunchAgent macOS) --------------------------------------------
# Un LaunchAgent tourne dans la session de l'utilisateur : accès au trousseau
# (jeton de Claude Code, plus tard) et à la barre des menus.

need_macos() {
  local os
  os="$(uname -s)"
  [ "$os" = Darwin ] || {
    echo "Erreur : ./dev.sh $cmd n'est disponible que sur macOS pour l'instant (système : $os)." >&2
    echo "Ailleurs, lancer le serveur à la main : ./dev.sh run" >&2
    exit 1
  }
}

loaded() {
  launchctl print "$SERVICE_DOMAIN/$1" >/dev/null 2>&1
}

# stop_label <label> : arrête un service chargé et attend qu'il soit parti.
stop_label() {
  loaded "$1" || return 0
  launchctl bootout "$SERVICE_DOMAIN/$1" 2>/dev/null || true
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    loaded "$1" || return 0
    sleep 0.5
  done
  echo "Le service $1 ne s'arrête pas : launchctl print $SERVICE_DOMAIN/$1" >&2
  exit 1
}

# Serveurs lancés à la main (./dev.sh run) : ils tiennent le verrou.
manual_instances() {
  local service_pid=""
  if loaded "$SERVICE_LABEL"; then
    service_pid="$(launchctl print "$SERVICE_DOMAIN/$SERVICE_LABEL" | awk '$1 == "pid" { print $3 }')"
  fi
  { pgrep -x agent-beacon || true; } | { grep -vx "${service_pid:-none}" || true; } | tr '\n' ' ' | sed 's/ *$//'
}

xml_escape() {
  printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g'
}

write_plist() {
  cat > "$SERVICE_PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>$SERVICE_LABEL</string>
  <key>ProgramArguments</key>
  <array>
    <string>$(xml_escape "$SERVICE_BIN")</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>ThrottleInterval</key>
  <integer>30</integer>
  <key>ProcessType</key>
  <string>Background</string>
  <key>StandardOutPath</key>
  <string>$(xml_escape "$LAUNCHD_LOG")</string>
  <key>StandardErrorPath</key>
  <string>$(xml_escape "$LAUNCHD_LOG")</string>
</dict>
</plist>
EOF
}

# Retire l'ancien beacon-host (plist et binaire) ; son cache et ses logs restent.
retire_old_service() {
  [ -f "$OLD_PLIST" ] || [ -f "$OLD_BIN" ] || loaded "$OLD_LABEL" || return 0
  stop_label "$OLD_LABEL"
  rm -f "$OLD_PLIST" "$OLD_BIN"
  echo "Ancien service beacon-host retiré (son cache ~/Library/Caches/agent-beacon et son log restent)."
}

service_install() {
  need_macos
  build_server
  # Configuration vérifiée avant d'installer : refusée, elle ferait
  # redémarrer le service en boucle.
  "$SERVER_BIN" check >/dev/null

  local others
  others="$(manual_instances)"
  if [ -n "$others" ]; then
    echo "Erreur : un serveur lancé à la main tourne déjà (pid $others) : l'arrêter avant d'installer (Ctrl-C dans son terminal)." >&2
    exit 1
  fi

  retire_old_service
  stop_label "$SERVICE_LABEL"
  mkdir -p "$SERVICE_DIR" "$LOG_DIR" "$(dirname "$SERVICE_PLIST")"
  # Copie hors du dépôt : ./dev.sh clean ne casse pas le service.
  cp "$SERVER_BIN" "$SERVICE_BIN.new"
  mv "$SERVICE_BIN.new" "$SERVICE_BIN"
  # L'icône, lancée par le serveur, vit à côté de lui.
  if [ -x "$MENUBAR_BIN" ]; then
    cp "$MENUBAR_BIN" "$SERVICE_MENUBAR.new"
    mv "$SERVICE_MENUBAR.new" "$SERVICE_MENUBAR"
  fi
  # Le hook de Claude Code aussi : settings.json le désigne par ce chemin.
  cp "$HOOK_BIN" "$SERVICE_HOOK.new"
  mv "$SERVICE_HOOK.new" "$SERVICE_HOOK"
  # La sortie brute de launchd n'a que les plantages ; plafonnée à chaque install.
  if [ -f "$LAUNCHD_LOG" ] && [ "$(wc -c < "$LAUNCHD_LOG")" -gt 1048576 ]; then
    mv "$LAUNCHD_LOG" "$LAUNCHD_LOG.1"
  fi
  write_plist
  launchctl bootstrap "$SERVICE_DOMAIN" "$SERVICE_PLIST"
  echo "Service agent-beacon $(repo_version) installé et lancé."
  echo "  programme : $SERVICE_BIN"
  echo "  journal   : $LOG_FILE (./dev.sh logs)"
  echo "  état      : ./dev.sh status"
  echo "  hooks     : $("$SERVICE_BIN" hooks status 2>&1 | head -n 1)"
  echo "              (./dev.sh hooks install pour brancher Claude Code)"
}

service_restart() {
  need_macos
  [ -f "$SERVICE_PLIST" ] || { echo "Service non installé (./dev.sh install)" >&2; exit 1; }
  "$SERVICE_BIN" check >/dev/null
  if loaded "$SERVICE_LABEL"; then
    launchctl kickstart -k "$SERVICE_DOMAIN/$SERVICE_LABEL"
  else
    launchctl bootstrap "$SERVICE_DOMAIN" "$SERVICE_PLIST"
  fi
  echo "Service agent-beacon relancé."
}

service_status() {
  need_macos
  if loaded "$SERVICE_LABEL"; then
    launchctl print "$SERVICE_DOMAIN/$SERVICE_LABEL" \
      | grep -E '^\s+(state|pid|last exit code|runs) =' | sed 's/^[[:space:]]*/  /' | awk '!seen[$1]++'
  elif [ -f "$SERVICE_PLIST" ]; then
    echo "Service installé mais arrêté (relancer : ./dev.sh install)"
  else
    echo "Service non installé (./dev.sh install)"
  fi
  if [ -f "$LOG_FILE" ]; then
    echo "--- $LOG_FILE"
    tail -n 10 "$LOG_FILE"
  fi
  if [ -s "$LAUNCHD_LOG" ]; then
    echo "--- $LAUNCHD_LOG (plantages)"
    tail -n 5 "$LAUNCHD_LOG"
  fi
}

service_uninstall() {
  need_macos
  if [ -x "$SERVICE_BIN" ]; then
    "$SERVICE_BIN" hooks uninstall || echo "hooks de Claude Code non retirés : ./dev.sh hooks status" >&2
  fi
  stop_label "$SERVICE_LABEL"
  rm -f "$SERVICE_PLIST" "$SERVICE_BIN" "$SERVICE_MENUBAR" "$SERVICE_HOOK"
  rmdir "$SERVICE_DIR" 2>/dev/null || true  # gardé s'il contient config.json
  echo "Service agent-beacon retiré. Gardés : journal ($LOG_DIR)$( [ -f "$SERVICE_DIR/config.json" ] && echo ", $SERVICE_DIR/config.json")."
}

# --- Commandes -----------------------------------------------------------------

cmd="${1:-help}"
shift || true

case "$cmd" in
  build)   build_server; echo "$SERVER_BIN ($(repo_version))"; echo "$HOOK_BIN"; [ -x "$MENUBAR_BIN" ] && echo "$MENUBAR_BIN" || true ;;
  test)    need_go; (cd server && go vet ./... && go test ./... "$@") && (cd menubar && go vet ./... && go test ./... "$@") && test_common ;;
  test-common) test_common ;;
  sim)     sim "$@" ;;
  captures) captures "$@" ;;
  fonts)   fonts "$@" ;;
  scenario) build_server; exec "$SERVER_BIN" scenario "$@" ;;
  run)     build_server; exec "$SERVER_BIN" serve "$@" ;;
  check)   build_server; "$SERVER_BIN" check "$@" ;;
  devices) build_server; "$SERVER_BIN" devices ;;
  decide)  build_server; "$SERVER_BIN" decide "$@" ;;
  dismiss) build_server; "$SERVER_BIN" dismiss "$@" ;;
  pause)   build_server; "$SERVER_BIN" pause "$@" ;;
  firmware|flash|monitor) firmware_cmd "$cmd" "$@" ;;
  e2e)     e2e "$@" ;;
  hooks)   if [ -x "$SERVICE_BIN" ]; then "$SERVICE_BIN" hooks "$@"; else build_server; "$SERVER_BIN" hooks "$@"; fi ;;
  doctor)  doctor ;;
  version) repo_version ;;
  install)   service_install ;;
  restart)   service_restart ;;
  status)    service_status ;;
  logs)      need_macos; touch "$LOG_FILE" 2>/dev/null || true; tail -n 50 -F "$LOG_FILE" ;;
  uninstall) service_uninstall ;;
  clean)   rm -rf "$BUILD" ;;
  help|-h|--help) usage ;;
  *) echo "Commande inconnue : $cmd" >&2; usage >&2; exit 1 ;;
esac
