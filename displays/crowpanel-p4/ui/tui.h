// tui.h — style terminal du CrowPanel : palette Sobre (texte gris, couleur
// réservée au fournisseur et à ce qui demande l'attention) et primitives
// LVGL : cadre arrondi avec son nom dans la bordure, ligne de texte à chasse
// fixe en plusieurs couleurs. Propre au CrowPanel : ui/palette.h (commun avec
// le rond) ne change pas. Conception :
// docs/superpowers/specs/2026-12-10-crowpanel-tui-design.md.
#pragma once

#include <lvgl.h>

#include <string>
#include <string_view>
#include <vector>

namespace beacon::crowpanel::tui {

inline const lv_color_t kBg = lv_color_hex(0x0C0C0C);       // fond
inline const lv_color_t kWaitBg = lv_color_hex(0x1F1A10);   // ligne qui attend
inline const lv_color_t kFrame = lv_color_hex(0x2E2E2E);    // cadres, séparateurs
inline const lv_color_t kText = lv_color_hex(0xD6D6D6);     // texte
inline const lv_color_t kDim = lv_color_hex(0x858585);      // secondaire : méta, durées
inline const lv_color_t kNeutral = lv_color_hex(0xA8A8A8);  // barres au niveau normal, terminé
inline const lv_color_t kAmber = lv_color_hex(0xE9B44C);    // attend, permission, warning
inline const lv_color_t kRed = lv_color_hex(0xF0727A);      // échec, critical
inline const lv_color_t kBlue = lv_color_hex(0x9DB0F0);     // question
inline const lv_color_t kAllow = lv_color_hex(0x4EBA65);    // bordure d'Autoriser

// kLine : hauteur d'une ligne de texte, celle de la police 14 px (21 px :
// une rangée plus basse rognerait les jambages).
constexpr int kLine = 21;
constexpr int kPad = 14;  // marge d'écran à gauche et à droite

// level_color : couleur d'un niveau de quota (calculé par le serveur).
lv_color_t level_color(std::string_view level);
// notice_color : couleur d'une sorte de notification.
lv_color_t notice_color(std::string_view kind);

// frame : cadre (bordure 1 px, rayon 8, sans fond : celui de l'écran) en (x, y) de parent, avec
// legend posée sur sa bordure haute (une étiquette sœur dessinée par-dessus :
// enfant du cadre, LVGL la rognerait) ; on y met les lignes (disposition au
// choix de l'appelant). Prévoir kLine / 2 px au-dessus de y pour la légende.
lv_obj_t* frame(lv_obj_t* parent, const std::string& legend, int x, int y);

// Run : un morceau de ligne. fill : prend la place restante, coupé par
// « … » (au plus un par ligne) ; les autres gardent leur largeur.
struct Run {
  std::string text;
  lv_color_t color;
  bool bold = false;
  bool fill = false;
};

// line : rangée de kLine px de haut et width px de large (LV_SIZE_CONTENT :
// la largeur des morceaux), un texte à chasse fixe par morceau, sans écart,
// placés par colonnes (pas de mise en page flex).
lv_obj_t* line(lv_obj_t* parent, const std::vector<Run>& runs, int width);

// chars : nombre de caractères (UTF-8) d'un texte, pour aligner les
// colonnes à chasse fixe.
size_t chars(const std::string& s);

}  // namespace beacon::crowpanel::tui
