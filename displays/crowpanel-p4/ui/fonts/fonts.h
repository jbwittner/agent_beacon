// fonts.h — polices de la mise en page : Montserrat Medium avec les accents
// (ASCII, Latin-1, ’ – — … • →) et les symboles LV_SYMBOL_* de LVGL. Les .c
// sont générés par ./dev.sh fonts crowpanel-p4, une taille par ligne de
// « tailles » : ne pas les modifier à la main.
#pragma once

#include <lvgl.h>

LV_FONT_DECLARE(beacon_font_16)  // sous-lignes, légendes
LV_FONT_DECLARE(beacon_font_20)  // textes courants, titres de session, onglets
LV_FONT_DECLARE(beacon_font_24)  // pourcentages de la page Tout
LV_FONT_DECLARE(beacon_font_28)  // pourcentages des pages d'outil, titres plein écran
