#include "tui.h"

#include <algorithm>

#include "fonts/fonts.h"
#include "ui/widgets.h"

namespace beacon::crowpanel::tui {

lv_color_t level_color(std::string_view level) {
  if (level == "critical") return kRed;
  if (level == "warning") return kAmber;
  if (level == "normal") return kNeutral;
  return kDim;  // stale, expired, absent
}

lv_color_t notice_color(std::string_view kind) {
  if (kind == "permission") return kAmber;
  if (kind == "question") return kBlue;
  if (kind == "failed") return kRed;
  if (kind == "done") return kNeutral;
  return kDim;
}

lv_obj_t* frame(lv_obj_t* parent, const std::string& legend, int x, int y) {
  lv_obj_t* f = box(parent);
  lv_obj_set_pos(f, x, y);
  // Pas de fond : l'écran est déjà de cette couleur, et le repeindre doublait
  // le remplissage (mesuré sur la carte, PSRAM à 80 MHz).
  lv_obj_set_style_border_width(f, 1, 0);
  lv_obj_set_style_border_color(f, kFrame, 0);
  lv_obj_set_style_radius(f, 8, 0);
  lv_obj_set_style_pad_top(f, 12, 0);
  lv_obj_set_style_pad_bottom(f, 10, 0);
  lv_obj_set_style_pad_left(f, 14, 0);
  lv_obj_set_style_pad_right(f, 14, 0);
  if (!legend.empty()) {
    // Sœur du cadre, créée après lui : dessinée par-dessus sa bordure, à
    // 10 px de son bord gauche, centrée sur la bordure haute.
    lv_obj_t* l = label(parent, &beacon_mono_14, kDim, legend);
    lv_obj_set_style_bg_opa(l, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(l, kBg, 0);
    lv_obj_set_style_pad_hor(l, 6, 0);
    lv_obj_set_pos(l, x + 10, y - kLine / 2);
  }
  return f;
}

size_t chars(const std::string& s) {
  size_t n = 0;
  for (unsigned char c : s) n += (c & 0xC0) != 0x80;
  return n;
}

int char_width() {
  // Chasse fixe : même avance pour tous les caractères, et pour le gras
  // (JetBrains Mono garde la largeur d'une graisse à l'autre).
  static const int w = int(lv_font_get_glyph_width(&beacon_mono_14, 'M', 0));
  return w;
}

lv_obj_t* line(lv_obj_t* parent, const std::vector<Run>& runs, int width) {
  // Placement direct par colonnes, sans flex : chaque morceau est à
  // « caractères avant lui × largeur d'un caractère » ; le morceau fill prend
  // ce qui reste. Une mise en page flex recalculait les textes coupés à chaque
  // passe (mesuré sur la carte).
  const int cw = char_width();
  int fixed = 0;
  for (const auto& r : runs) {
    if (!r.fill) fixed += int(chars(r.text)) * cw;
  }
  int total = width > 0 && width != LV_SIZE_CONTENT ? width : fixed;
  int fill = std::max(0, total - fixed);
  lv_obj_t* row = box(parent);
  lv_obj_set_size(row, total, kLine);
  int x = 0;
  for (const auto& r : runs) {
    lv_obj_t* l = label(row, r.bold ? &beacon_mono_14_bold : &beacon_mono_14, r.color, r.text, r.fill ? std::max(1, fill) : 0);
    lv_obj_set_pos(l, x, 0);
    x += r.fill ? fill : int(chars(r.text)) * cw;
  }
  return row;
}

}  // namespace beacon::crowpanel::tui
