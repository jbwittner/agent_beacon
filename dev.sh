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
  host-test          tests du programme du PC (Go)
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
  (cd host && go build -o "../$GO_BIN/$1" "./cmd/$1")
}

# Convertit les .bmp d'un dossier en .png (sips est fourni avec macOS).
bmp_to_png() {
  for bmp in "$1"/*.bmp; do
    [ -e "$bmp" ] || continue
    sips -s format png "$bmp" --out "${bmp%.bmp}.png" >/dev/null
    rm "$bmp"
  done
}

cmd="${1:-}"
[ $# -gt 0 ] && shift

case "$cmd" in
  build)   pio run -e waveshare_21 "$@" ;;
  upload)  pio run -e waveshare_21 -t upload "$@" ;;
  monitor) pio device monitor -e waveshare_21 "$@" ;;
  flash)   pio run -e waveshare_21 -t upload -t monitor "$@" ;;
  send)
    build_go beacon-send
    exec "$GO_BIN/beacon-send" "$@"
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
    exec "$GO_BIN/beacon-host" "$@"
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
