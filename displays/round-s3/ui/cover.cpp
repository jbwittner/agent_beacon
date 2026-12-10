#include "cover.h"

#include "fonts/fonts.h"
#include "layout.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::round_s3 {

namespace {

constexpr int kOwlY = -110;        // centre du hibou
constexpr int kOwlPixel = 4;       // comme les mascottes des pages
constexpr int kTextY = 40;         // centre du bloc titre + texte
constexpr int kTextWidth = 340;    // le texte passe à la ligne au-delà
constexpr int kHintY = 170;

void track(lv_obj_t* arc, int size, int width) {
  lv_obj_set_size(arc, size, size);
  lv_obj_center(arc);
  lv_arc_set_bg_angles(arc, 0, 360);
  lv_obj_remove_style(arc, nullptr, LV_PART_KNOB);
  lv_obj_remove_flag(arc, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_style_arc_width(arc, width, LV_PART_MAIN);
  lv_obj_set_style_arc_color(arc, kTrack, LV_PART_MAIN);
  lv_obj_set_style_arc_opa(arc, LV_OPA_TRANSP, LV_PART_INDICATOR);
}

}  // namespace

Cover::Cover(lv_obj_t* parent) {
  root_ = box(parent);
  lv_obj_set_size(root_, kSize, kSize);
  lv_obj_set_style_bg_color(root_, palette::kBackground, 0);
  lv_obj_set_style_bg_opa(root_, LV_OPA_COVER, 0);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_add_event_cb(root_, on_click, LV_EVENT_CLICKED, this);
  rings_[0] = lv_arc_create(root_);
  track(rings_[0], kOuterRingSize, kOuterRingWidth);
  rings_[1] = lv_arc_create(root_);
  track(rings_[1], kInnerRingSize, kInnerRingWidth);

  lv_obj_t* col = box(root_);
  lv_obj_set_size(col, kTextWidth, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(col, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(col, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_row(col, 14, 0);
  lv_obj_align(col, LV_ALIGN_CENTER, 0, kTextY);
  title_ = label(col, &beacon_font_28, palette::kText, "");
  text_ = label(col, &beacon_font_20, palette::kMuted, "");
  for (lv_obj_t* l : {title_, text_}) {
    lv_obj_set_width(l, kTextWidth);
    lv_label_set_long_mode(l, LV_LABEL_LONG_WRAP);
    lv_obj_set_style_text_align(l, LV_TEXT_ALIGN_CENTER, 0);
  }
  hint_ = centered(root_, &beacon_font_16, palette::kMuted, "", kHintY);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
}

void Cover::show(const CoverContent& c) {
  std::string key = std::to_string(c.rings) + '\x1f' + c.title + '\x1f' + c.text + '\x1f' + c.hint;
  key += '\x1f' + std::to_string(int(c.owl));
  if (key != key_) {
    key_ = std::move(key);
    if (!owl_) {
      owl_ = std::make_unique<Owl>(root_, c.owl, kOwlPixel);
      lv_obj_align(owl_->obj(), LV_ALIGN_CENTER, 0, kOwlY);
    }
    owl_->set_mood(c.owl);
    for (lv_obj_t* r : rings_) {
      if (c.rings) lv_obj_remove_flag(r, LV_OBJ_FLAG_HIDDEN);
      else lv_obj_add_flag(r, LV_OBJ_FLAG_HIDDEN);
    }
    lv_label_set_text(title_, c.title.c_str());
    lv_label_set_text(text_, c.text.c_str());
    lv_label_set_text(hint_, c.hint.c_str());
    if (c.text.empty()) lv_obj_add_flag(text_, LV_OBJ_FLAG_HIDDEN);
    else lv_obj_remove_flag(text_, LV_OBJ_FLAG_HIDDEN);
  }
  if (!shown()) lv_obj_remove_flag(root_, LV_OBJ_FLAG_HIDDEN);
}

void Cover::hide() {
  if (!shown()) return;
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
  owl_.reset();  // plus de minuteur pour un écran caché
  key_.clear();
}

void Cover::on_click(lv_event_t* e) {
  auto* self = static_cast<Cover*>(lv_event_get_user_data(e));
  if (lv_indev_get_gesture_dir(lv_indev_active()) != LV_DIR_NONE) return;  // fin d'un glissement
  if (self->on_tap) self->on_tap();
}

}  // namespace beacon::round_s3
