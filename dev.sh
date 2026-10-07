#!/usr/bin/env bash
# Raccourcis de développement : compiler, téléverser, surveiller, simuler.
# Les arguments en trop sont passés à pio (ex. --upload-port /dev/cu.usbmodem1101).
set -euo pipefail
cd "$(dirname "$0")"

usage() {
  cat <<'EOF'
Usage : ./dev.sh <commande> [arguments pio...]

  build      compile le firmware de la carte
  upload     compile et téléverse sur la carte
  monitor    moniteur série (115200)
  flash      téléverse puis ouvre le moniteur
  sim        compile et lance le simulateur (SDL2) ; le JSON sur stdin lui est transmis
  all        compile la carte et le simulateur
  clean      supprime les fichiers de compilation
EOF
}

need_sdl2() {
  command -v sdl2-config >/dev/null || {
    echo "SDL2 introuvable : brew install sdl2" >&2
    exit 1
  }
}

cmd="${1:-}"
[ $# -gt 0 ] && shift

case "$cmd" in
  build)   pio run -e waveshare_21 "$@" ;;
  upload)  pio run -e waveshare_21 -t upload "$@" ;;
  monitor) pio device monitor -e waveshare_21 "$@" ;;
  flash)   pio run -e waveshare_21 -t upload -t monitor "$@" ;;
  sim)
    need_sdl2
    pio run -e sim "$@"
    exec .pio/build/sim/program
    ;;
  all)
    need_sdl2
    pio run -e waveshare_21 -e sim "$@"
    ;;
  clean)   pio run -e waveshare_21 -e sim -t clean "$@" ;;
  -h|--help|help|"") usage ;;
  *)
    echo "Commande inconnue : $cmd" >&2
    usage >&2
    exit 1
    ;;
esac
