#!/usr/bin/env bash
# Raccourcis de développement : compiler, téléverser, tester, simuler,
# alimenter le Beacon depuis le PC.
# Les arguments en trop sont passés à pio (ex. --upload-port /dev/cu.usbmodem1101).
set -euo pipefail
cd "$(dirname "$0")"

SIM=.pio/build/sim/program
GO_BIN=.pio/host  # programmes Go du PC (host/cmd/*)
BRUNO_CLI="@usebruno/cli@4.2.1"  # version figée, récupérée par npx
CAPTURES=docs/captures

# Service beacon-host (LaunchAgent macOS) : ./dev.sh install, voir docs/hote.md.
SERVICE_LABEL=tech.wittner.agent-beacon.host
SERVICE_DIR="$HOME/Library/Application Support/agent-beacon"
SERVICE_BIN="$SERVICE_DIR/beacon-host"
SERVICE_PLIST="$HOME/Library/LaunchAgents/$SERVICE_LABEL.plist"
SERVICE_LOG_DIR="$HOME/Library/Logs/agent-beacon"
SERVICE_LOG="$SERVICE_LOG_DIR/beacon-host.log"
SERVICE_DOMAIN="gui/$(id -u)"

# Configuration de beacon-host (lue au démarrage) : même dossier que le service
# sous macOS (os.UserConfigDir), ~/.config ailleurs.
if [ "$(uname -s)" = Darwin ]; then
  CONFIG_FILE="$SERVICE_DIR/config.json"
else
  CONFIG_FILE="${XDG_CONFIG_HOME:-$HOME/.config}/agent-beacon/config.json"
fi

usage() {
  cat <<'EOF'
Usage : ./dev.sh <commande> [arguments...]

  build              compile le firmware de la carte
  upload             compile et téléverse sur la carte
  monitor            moniteur série (115200)
  flash              téléverse puis ouvre le moniteur
  send [fichier]     envoie un scénario à la vraie carte (sans fichier : mode interactif)
  version            empreinte du dernier firmware compilé, à comparer au « # pret » de la carte
  test               tests unitaires de la logique (core/), sur le Mac
  sim                compile et lance le simulateur (SDL2) ; le JSON tapé sur stdin lui est transmis
  scenario <fichier> rejoue un scénario sans fenêtre (captures dans .pio/captures/)
  shots              régénère les captures de la documentation (docs/captures/)
  host <options>     compile et lance beacon-host, le programme du PC qui alimente
                     le Beacon ; Ctrl-C arrête. Quotas Claude réels ; -test-api les remplace
                     par l'API de test (fermée par défaut)
  ui                 ouvre le tableau de bord de beacon-host (http://127.0.0.1:7342) dans le navigateur
  host-test          tests du programme du PC (Go)
  install [options]  installe beacon-host comme service (macOS seulement) : lancé à l'ouverture de
                     session, relancé s'il plante ; relancer pour mettre à jour. Les options
                     sont passées à beacon-host (ex. -interval 2m)
  restart            relance le service (après une modification de config.json), vérifiée avant
  config             chemin de config.json de beacon-host et vérification de son contenu
  uninstall          arrête et retire le service (les logs et config.json restent)
  status             état du service et dernières lignes de log
  logs               suit les logs du service (Ctrl-C pour quitter)
                     install, restart, uninstall, status et logs : erreur hors macOS
  api-test           rejoue la collection Bruno (host/bruno) contre un host lancé avec -test-api
  sim-port           simulateur derrière un port série virtuel, pour essayer host sans carte
  all                compile la carte, le simulateur et beacon-host, puis lance tous les tests
  clean              supprime les fichiers de compilation
EOF
}

need_sdl2() {
  command -v sdl2-config >/dev/null || {
    echo "SDL2 introuvable : brew install sdl2" >&2
    exit 1
  }
}

build_sim() {
  need_sdl2
  pio run -e sim -s
}

need_go() {
  command -v go >/dev/null || {
    echo "Go introuvable (1.27 ou plus) : voir README, Prérequis" >&2
    exit 1
  }
}

# Compile un programme de host/cmd/ dans .pio/host/.
build_go() {
  need_go
  mkdir -p "$GO_BIN"
  # Version du dépôt dans le programme (logs, tableau de bord), et empreinte
  # du dernier firmware compilé (comme `./dev.sh version`), que beacon-host
  # compare au « # pret » de la carte. Pas de firmware compilé : vide.
  local version firmware
  version="$(git describe --tags --always --dirty 2>/dev/null || echo inconnue)"
  firmware="$(shasum -a 256 .pio/build/waveshare_21/firmware.elf 2>/dev/null | cut -c1-8)"
  (cd host && go build -ldflags "-X main.version=$version -X main.firmware=$firmware" -o "../$GO_BIN/$1" "./cmd/$1")
}

# Convertit les .bmp d'un dossier en .png (sips est fourni avec macOS).
bmp_to_png() {
  for bmp in "$1"/*.bmp; do
    [ -e "$bmp" ] || continue
    sips -s format png "$bmp" --out "${bmp%.bmp}.png" >/dev/null
    rm "$bmp"
  done
}

# --- Service beacon-host (LaunchAgent macOS) ---------------------------------
# Un LaunchAgent tourne dans la session de l'utilisateur : c'est ce qui lui
# donne accès au trousseau, où Claude Code range son jeton.

# install, uninstall, status et logs : macOS seulement pour l'instant.
need_macos() {
  local os
  os="$(uname -s)"
  [ "$os" = Darwin ] || {
    echo "Erreur : ./dev.sh $cmd n'est disponible que sur macOS pour l'instant (système : $os)." >&2
    echo "Ailleurs, lancer beacon-host à la main : ./dev.sh host" >&2
    exit 1
  }
}

service_loaded() {
  [ "$(uname -s)" = Darwin ] && launchctl print "$SERVICE_DOMAIN/$SERVICE_LABEL" >/dev/null 2>&1
}

# Arrête le service et attend qu'il ait rendu le port série.
service_stop() {
  service_loaded || return 0
  launchctl bootout "$SERVICE_DOMAIN/$SERVICE_LABEL" 2>/dev/null || true
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    service_loaded || return 0
    sleep 0.5
  done
  echo "Le service ne s'arrête pas : launchctl print $SERVICE_DOMAIN/$SERVICE_LABEL" >&2
  exit 1
}

# Sans effet si le service tourne déjà (relancé entre-temps par un install).
service_start() {
  service_loaded || launchctl bootstrap "$SERVICE_DOMAIN" "$SERVICE_PLIST"
}

# Le port série n'a qu'un utilisateur : le service est mis en pause le temps
# d'une commande qui a besoin de la carte, puis relancé, même après Ctrl-C.
pause_service() {
  service_loaded || return 0
  echo "Service beacon-host en pause le temps de la commande" >&2
  service_stop
  trap 'service_start && echo "Service beacon-host relancé" >&2' EXIT
}

# pid des beacon-host qui ne sont pas le service (lancés à la main).
manual_instances() {
  local service_pid=""
  if service_loaded; then
    service_pid="$(launchctl print "$SERVICE_DOMAIN/$SERVICE_LABEL" | awk '$1 == "pid" { print $3 }')"
  fi
  { pgrep -x beacon-host || true; } | { grep -vx "${service_pid:-none}" || true; } | tr '\n' ' ' | sed 's/ *$//'
}

xml_escape() {
  printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g'
}

# Écrit le plist ; les arguments sont passés à beacon-host.
write_plist() {
  {
    cat <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>$SERVICE_LABEL</string>
  <key>ProgramArguments</key>
  <array>
    <string>$(xml_escape "$SERVICE_BIN")</string>
EOF
    for arg in "$@"; do
      printf '    <string>%s</string>\n' "$(xml_escape "$arg")"
    done
    cat <<EOF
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
  <string>$(xml_escape "$SERVICE_LOG")</string>
  <key>StandardErrorPath</key>
  <string>$(xml_escape "$SERVICE_LOG")</string>
</dict>
</plist>
EOF
  } > "$SERVICE_PLIST"
}

service_install() {
  need_macos
  build_go beacon-host
  # Les options sont vérifiées avant d'installer : une option refusée ferait
  # redémarrer le service en boucle.
  "$GO_BIN/beacon-host" -check "$@"

  # Un beacon-host lancé à la main tiendrait le port et le verrou : le service
  # échouerait et redémarrerait toutes les 30 s. Vérifié avant de toucher au
  # service en place.
  local others
  others="$(manual_instances)"
  if [ -n "$others" ]; then
    echo "Erreur : un beacon-host lancé à la main tourne déjà (pid $others) : l'arrêter avant d'installer (Ctrl-C dans son terminal)." >&2
    exit 1
  fi

  service_stop
  mkdir -p "$SERVICE_DIR" "$SERVICE_LOG_DIR" "$(dirname "$SERVICE_PLIST")"
  # Copie hors du dépôt : ./dev.sh clean ne casse pas le service.
  cp "$GO_BIN/beacon-host" "$SERVICE_BIN.new"
  mv "$SERVICE_BIN.new" "$SERVICE_BIN"
  # Rotation simple : au-delà de 1 Mo, l'ancien log devient .1.
  if [ -f "$SERVICE_LOG" ] && [ "$(wc -c < "$SERVICE_LOG")" -gt 1048576 ]; then
    mv "$SERVICE_LOG" "$SERVICE_LOG.1"
  fi
  write_plist "$@"
  service_start
  echo "Service beacon-host installé et lancé."
  echo "  programme : $SERVICE_BIN"
  echo "  logs      : $SERVICE_LOG (./dev.sh logs)"
  echo "  état      : ./dev.sh status"
}

service_uninstall() {
  need_macos
  service_stop
  rm -f "$SERVICE_PLIST" "$SERVICE_BIN"
  rmdir "$SERVICE_DIR" 2>/dev/null || true  # gardé s'il contient config.json
  echo "Service beacon-host retiré. Gardés : logs ($SERVICE_LOG_DIR)$( [ -f "$CONFIG_FILE" ] && echo ", $CONFIG_FILE")"
}

# Relance le service avec ses options d'installation, après avoir vérifié
# config.json : un fichier refusé le ferait redémarrer en boucle.
service_restart() {
  need_macos
  [ -f "$SERVICE_PLIST" ] || { echo "Service non installé (./dev.sh install)" >&2; exit 1; }
  local args=() n i
  n="$(plutil -extract ProgramArguments raw -o - "$SERVICE_PLIST")"
  for ((i = 1; i < n; i++)); do
    args+=("$(plutil -extract "ProgramArguments.$i" raw -o - "$SERVICE_PLIST")")
  done
  "$SERVICE_BIN" -check ${args[@]+"${args[@]}"}
  if service_loaded; then
    launchctl kickstart -k "$SERVICE_DOMAIN/$SERVICE_LABEL"
  else
    service_start
  fi
  echo "Service beacon-host relancé (config : $CONFIG_FILE)."
}

service_status() {
  need_macos
  if service_loaded; then
    launchctl print "$SERVICE_DOMAIN/$SERVICE_LABEL" \
      | grep -E '^\s+(state|pid|last exit code|runs) =' | sed 's/^[[:space:]]*/  /'
  elif [ -f "$SERVICE_PLIST" ]; then
    echo "Service installé mais arrêté (relancer : ./dev.sh install)"
  else
    echo "Service non installé (./dev.sh install)"
  fi
  if [ -f "$SERVICE_LOG" ]; then
    echo "--- $SERVICE_LOG"
    tail -n 10 "$SERVICE_LOG"
  fi
}

cmd="${1:-}"
[ $# -gt 0 ] && shift

case "$cmd" in
  build)   pio run -e waveshare_21 "$@" ;;
  upload)  pause_service; pio run -e waveshare_21 -t upload "$@" ;;
  monitor) pause_service; pio device monitor -e waveshare_21 "$@" ;;
  flash)   pause_service; pio run -e waveshare_21 -t upload -t monitor "$@" ;;
  send)
    build_go beacon-send
    pause_service
    "$GO_BIN/beacon-send" "$@"
    ;;
  version)
    # Mêmes 8 caractères que la carte annonce au démarrage (SHA-256 de l'ELF).
    shasum -a 256 .pio/build/waveshare_21/firmware.elf | cut -c1-8
    ;;
  test)    pio test -e test "$@" ;;
  sim)
    build_sim
    exec "$SIM"
    ;;
  scenario)
    [ $# -ge 1 ] || { echo "Usage : ./dev.sh scenario <fichier>" >&2; exit 1; }
    build_sim
    mkdir -p .pio/captures
    "$SIM" --headless < "$1"
    bmp_to_png .pio/captures
    ;;
  shots)
    build_sim
    mkdir -p "$CAPTURES"
    "$SIM" --headless < scenarios/captures.txt
    bmp_to_png "$CAPTURES"
    echo "Captures à jour dans $CAPTURES/"
    ;;
  host)
    build_go beacon-host
    pause_service  # lancé à la main, il remplace le service le temps de l'essai
    "$GO_BIN/beacon-host" "$@"
    ;;
  ui)
    # Servi par beacon-host (service ou ./dev.sh host) : rien ne répond s'il ne tourne pas.
    curl -s -o /dev/null http://127.0.0.1:7342/v1/state || echo "beacon-host ne répond pas : ./dev.sh status, ou ./dev.sh install pour le mettre à jour" >&2
    open http://127.0.0.1:7342/ 2>/dev/null || xdg-open http://127.0.0.1:7342/
    ;;
  install)   service_install "$@" ;;
  restart)   service_restart ;;
  uninstall) service_uninstall ;;
  status)    service_status ;;
  config)
    build_go beacon-host
    echo "$CONFIG_FILE"
    if [ -f "$CONFIG_FILE" ]; then
      "$GO_BIN/beacon-host" -check && echo "valide (appliqué au prochain démarrage : ./dev.sh restart)"
    else
      echo "absent : valeurs par défaut (exemple : host/config.example.json, voir docs/hote.md)"
    fi
    ;;
  logs)
    need_macos
    [ -f "$SERVICE_LOG" ] || { echo "Pas encore de log : $SERVICE_LOG" >&2; exit 1; }
    exec tail -n 50 -F "$SERVICE_LOG"
    ;;
  host-test)
    need_go
    cd host && go vet ./... && go test "$@" ./...
    ;;
  api-test)
    command -v npx >/dev/null || { echo "npx introuvable : installer Node.js (voir README)" >&2; exit 1; }
    cd host/bruno && exec npx --yes "$BRUNO_CLI" run --env local "$@"
    ;;
  sim-port)
    build_sim
    build_go sim-port
    exec "$GO_BIN/sim-port" -sim "$SIM"
    ;;
  all)
    need_sdl2
    pio run -e waveshare_21 -e sim "$@"
    pio test -e test
    (cd host && go build ./... && go vet ./... && go test ./...)
    ;;
  clean)   pio run -e waveshare_21 -e sim -t clean "$@" ;;
  -h|--help|help|"") usage ;;
  *)
    echo "Commande inconnue : $cmd" >&2
    usage >&2
    exit 1
    ;;
esac
