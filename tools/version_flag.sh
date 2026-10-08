#!/bin/sh
# Version du firmware, pour build_flags de PlatformIO : le tag git le plus
# proche (« v1.1.0 », ou « v1.1.0-6-g3d8910d-dirty » entre deux versions).
# Affichée au démarrage de la carte.
cd "$(dirname "$0")/.." || exit 0
version=$(git describe --tags --always --dirty 2>/dev/null) || version=inconnue
printf '%s\n' "-DBEACON_VERSION=\\\"$version\\\""
