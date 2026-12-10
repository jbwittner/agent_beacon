#include "tui.h"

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
  lv_obj_set_style_bg_opa(f, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(f, kBg, 0);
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

lv_obj_t* line(lv_obj_t* parent, const std::vector<Run>& runs, int width) {
  lv_obj_t* row = box(parent);
  lv_obj_set_size(row, width, kLine);
  lv_obj_set_flex_flow(row, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(row, LV_FLEX_ALIGN_START, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  for (const auto& r : runs) {
    lv_obj_t* l = label(row, r.bold ? &beacon_mono_14_bold : &beacon_mono_14, r.color, r.text);
    if (r.fill) {
      lv_obj_set_width(l, 1);  // part de rien : la croissance flex lui donne le reste
      lv_obj_set_flex_grow(l, 1);
      lv_obj_set_height(l, kLine);
      lv_label_set_long_mode(l, LV_LABEL_LONG_DOT);
    }
  }
  return row;
}

}  // namespace beacon::crowpanel::tui
