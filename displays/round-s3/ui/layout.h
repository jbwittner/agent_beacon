// layout.h — géométrie et couleurs propres au rond (480×480), communes à ses
// pages. Le texte doit rester dans le disque libre au centre des anneaux
// (rayon ~190 px avec l'anneau intérieur, ~210 px sans) : vérifier tout
// changement sur les captures (./dev.sh captures round-s3), dont les coins
// hors du cadran sont transparents.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <string>

namespace beacon::round_s3 {

constexpr int kSize = 480;

// Anneaux : l'extérieur (épais) pour la première fenêtre (5 h, ou le mois
// pour Copilot), l'intérieur (fin) pour la suivante (7 jours).
constexpr int kOuterRingSize = 464;
constexpr int kOuterRingWidth = 20;
constexpr int kInnerRingSize = 412;
constexpr int kInnerRingWidth = 16;

// Pause : anneau de points orange tout au bord, hors des anneaux.
constexpr int kPauseRadius = 236;
constexpr int kPauseDots = 48;
constexpr int kPauseDotSize = 6;

// Ordonnées des centres, par rapport au centre de l'écran.
constexpr int kDotsY = -174;    // points de page
constexpr int kHeaderY = -134;  // mascotte + nom, titre de la page Agents
constexpr int kStatusY = -94;   // pastilles « en cours », « attend », « EN PAUSE »
constexpr int kStatusDotSize = 10;  // pastille « en cours »

const lv_color_t kTrack = lv_color_hex(0x262C38);       // fond des anneaux
const lv_color_t kWaitingRow = lv_color_hex(0x2A2212);  // ligne d'un agent qui attend

// centered : étiquette centrée horizontalement à l'ordonnée y ; width > 0 :
// une seule ligne de cette largeur, coupée par « … ».
lv_obj_t* centered(lv_obj_t* parent, const lv_font_t* font, lv_color_t color, const std::string& text, int y,
                   int width = 0);

// dot : pastille ronde pleine (fournisseur, « en cours ») : le « • » de la
// police est trop petit à cette taille.
lv_obj_t* dot(lv_obj_t* parent, lv_color_t color, int size);

// hrow : rangée flex qui prend la taille de son contenu, centré.
lv_obj_t* hrow(lv_obj_t* parent, int gap);

// status_row : à kStatusY, « EN PAUSE » (orange), puis une pastille verte
// et « N en cours » et « N attend » avec une cloche (orange), ceux qui ne sont pas à
// zéro ; en pause, les nombres seuls (la place manque). Rien : rangée vide.
void status_row(lv_obj_t* parent, int64_t running, int64_t waiting, bool paused);

}  // namespace beacon::round_s3
