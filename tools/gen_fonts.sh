#!/usr/bin/env bash
# Régénère les polices de l'interface (firmware/src/ui/fonts/).
#
# Pourquoi : les Montserrat intégrées à LVGL 8 ne couvrent que l'ASCII ; sans
# ces polices, « Déconnecté » ou « données » s'afficheraient avec des trous.
#
# Source : Montserrat-Medium.ttf livrée avec LVGL (même dessin que les polices
# intégrées). Prérequis : Node.js (npx) et une première compilation (`pio run`)
# pour que LVGL soit téléchargé dans .pio/libdeps.
#
# Usage : ./tools/gen_fonts.sh
set -euo pipefail
cd "$(dirname "$0")/.."

LV_FONT_CONV="lv_font_conv@1.5.2"   # version figée : sortie reproductible
OUT=firmware/src/ui/fonts
TTF=$(find .pio/libdeps -path '*lvgl/scripts/built_in_font/Montserrat-Medium.ttf' | head -n 1)
[ -n "$TTF" ] || { echo "Montserrat introuvable : lancer d'abord 'pio run'" >&2; exit 1; }

# ASCII imprimable + Latin-1 (accents français, « », °, ·)
TEXT_RANGE="0x20-0x7E,0xA0-0xFF"
# En 48 px, seulement les pourcentages : on économise la flash
DIGITS_RANGE="0x20,0x25,0x2D,0x30-0x39"

gen() {  # gen <taille> <plage>
  local size=$1 range=$2 name="beacon_font_$1"
  npx --yes "$LV_FONT_CONV" --no-compress --no-prefilter --bpp 4 --size "$size" \
    --font "$TTF" --range "$range" --format lvgl --lv-include lvgl.h \
    -o "$OUT/$name.c"
  # L'en-tête généré cite le chemin du .ttf, qui dépend de l'environnement pio
  # trouvé en premier : on le normalise pour que deux générations soient identiques.
  sed -i.bak "s|--font [^ ]*|--font Montserrat-Medium.ttf|" "$OUT/$name.c" && rm "$OUT/$name.c.bak"
  echo "$OUT/$name.c"
}

mkdir -p "$OUT"
gen 20 "$TEXT_RANGE"
gen 28 "$TEXT_RANGE"
gen 48 "$DIGITS_RANGE"
