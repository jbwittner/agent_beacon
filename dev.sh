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
  sim [options]      compile et lance le simulateur d'afficheur en mode texte
                     (displays/console) derrière un pty : le serveur en marche (service ou
                     run) l'ouvre comme une carte ; on répond au clavier (a N, r N, x N)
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
COMMON_SRC=(displays/common/json.cpp displays/common/protocol.cpp displays/common/link.cpp)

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
    -o "$COMMON_TESTS" "${COMMON_SRC[@]}" displays/common/tests/*.cpp
  "$COMMON_TESTS"
}

# build_console : le simulateur en mode texte (version du dépôt annoncée dans son hello).
build_console() {
  need_cxx
  mkdir -p "$BUILD"
  "${CXX:-c++}" "${CXXFLAGS_COMMON[@]}" -DBEACON_VERSION="\"$(repo_version)\"" \
    -o "$CONSOLE_BIN" "${COMMON_SRC[@]}" displays/common/host/pty_port.cpp displays/console/main.cpp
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
  sim)     build_console; exec "$CONSOLE_BIN" "$@" ;;
  scenario) build_server; exec "$SERVER_BIN" scenario "$@" ;;
  run)     build_server; exec "$SERVER_BIN" serve "$@" ;;
  check)   build_server; "$SERVER_BIN" check "$@" ;;
  devices) build_server; "$SERVER_BIN" devices ;;
  decide)  build_server; "$SERVER_BIN" decide "$@" ;;
  dismiss) build_server; "$SERVER_BIN" dismiss "$@" ;;
  pause)   build_server; "$SERVER_BIN" pause "$@" ;;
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
