// fonts.h — polices de la mise en page : Montserrat Medium avec les accents
// (ASCII, Latin-1, ’ – — … • →) et les symboles LV_SYMBOL_* de LVGL. Les .c
// sont générés par ./dev.sh fonts crowpanel-p4, une taille par ligne de
// « tailles » : ne pas les modifier à la main.
#pragma once

#include <lvgl.h>

LV_FONT_DECLARE(beacon_font_20)  // commande d'une demande dans le détail (la seule taille gardée depuis S33)

// Chasse fixe (JetBrains Mono, OFL), pages en style terminal : générées depuis
// la liste « mono ». Symboles en plus du texte : █ et huitièmes ▏…▉, ░, ● ○ ◆,
// ✓ ✗, ❯, └ (remplace ⎿), ‖ (remplace ⏸) ; ✻ absent de la police : « * ».
LV_FONT_DECLARE(beacon_mono_14)       // corps des pages en style terminal
LV_FONT_DECLARE(beacon_mono_14_bold)  // titres de ligne, ce qui attend
LV_FONT_DECLARE(beacon_mono_48)       // heure de l'économiseur : chiffres, « : » et espace seulement
LV_FONT_DECLARE(beacon_mono_24_bold)  // pourcentages des quotas de la page Tout : chiffres, espace, % , . - / — seulement
