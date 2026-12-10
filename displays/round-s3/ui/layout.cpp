#include "layout.h"

#include "fonts/fonts.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::round_s3 {

lv_obj_t* centered(lv_obj_t* parent, const lv_font_t* font, lv_color_t color, const std::string& text, int y, int width) {
  lv_obj_t* l = label(parent, font, color, text, width);
  lv_obj_set_style_text_align(l, LV_TEXT_ALIGN_CENTER, 0);
  lv_obj_align(l, LV_ALIGN_CENTER, 0, y);
  return l;
}

lv_obj_t* dot(lv_obj_t* parent, lv_color_t color, int size) {
  lv_obj_t* d = box(parent);
  lv_obj_set_size(d, size, size);
  lv_obj_set_style_radius(d, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_bg_opa(d, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(d, color, 0);
  return d;
}

lv_obj_t* hrow(lv_obj_t* parent, int gap) {
  lv_obj_t* r = box(parent);
  lv_obj_set_size(r, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(r, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(r, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(r, gap, 0);
  return r;
}

void status_row(lv_obj_t* parent, int64_t running, int64_t waiting, bool paused) {
  lv_obj_t* row = hrow(parent, 22);
  lv_obj_align(row, LV_ALIGN_CENTER, 0, kStatusY);
  if (paused) label(row, &beacon_font_20, palette::kAmber, "EN PAUSE");
  if (running > 0) {
    lv_obj_t* r = hrow(row, 8);
    dot(r, palette::kGreen, kStatusDotSize);
    label(r, &beacon_font_20, palette::kGreen, std::to_string(running) + (paused ? "" : " en cours"));
  }
  if (waiting > 0) {
    label(row, &beacon_font_20, palette::kAmber,
          LV_SYMBOL_BELL " " + std::to_string(waiting) + (paused ? "" : " attend"));
  }
}

}  // namespace beacon::round_s3
