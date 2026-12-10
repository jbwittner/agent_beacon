// fonts.h — polices de la mise en page du rond : Montserrat Medium avec les
// accents (ASCII, Latin-1, ’ – — … • →) et les symboles LV_SYMBOL_* de LVGL.
// Les .c sont générés par ./dev.sh fonts round-s3, une taille par ligne de
// « tailles » : ne pas les modifier à la main. Le grand pourcentage utilise
// la Montserrat 48 de LVGL (lv_font_montserrat_48, ASCII seul : chiffres,
// espace, %).
#pragma once

#include <lvgl.h>

LV_FONT_DECLARE(beacon_font_16)  // minuteur, bandeau de test, pastilles
LV_FONT_DECLARE(beacon_font_20)  // légendes, resets, lignes de la page Agents
LV_FONT_DECLARE(beacon_font_28)  // nom du fournisseur, second pourcentage, titres
