#include "saver_view.h"

#include <cstdio>

#include "fonts/fonts.h"
#include "ui/palette.h"
#include "widgets.h"

namespace beacon::crowpanel {

namespace {

constexpr int kWidth = 1024;
constexpr int kHeight = 600;

// quota_line : « Claude  Session 5 h 62 % · 7 jours 83 %    Copilot  Crédits du mois 40 % ».
std::string quota_line(const Snapshot& s) {
  std::string out;
  for (const auto& q : s.quotas) {
    std::string part = q.name;
    if (!q.title.empty() || q.windows.empty()) {
      part += " " + (q.title.empty() ? std::string("—") : q.title);
    } else {
      std::string windows;
      for (const auto& w : q.windows) windows += (windows.empty() ? "" : " · ") + w.caption + " " + w.value;
      part += "  " + windows;
    }
    out += (out.empty() ? "" : "      ") + part;
  }
  return out;
}

}  // namespace

SaverView::SaverView(lv_obj_t* layer) {
  root_ = box(layer);
  lv_obj_set_size(root_, kWidth, kHeight);
  lv_obj_set_style_bg_color(root_, lv_color_hex(0x05070B), 0);
  lv_obj_set_style_bg_opa(root_, LV_OPA_COVER, 0);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_CLICKABLE);  // absorbe le toucher de réveil
  clock_ = label(root_, &lv_font_montserrat_48, lv_color_hex(0x6B7385), "");
  lv_obj_align(clock_, LV_ALIGN_CENTER, 0, -30);
  quotas_ = label(root_, &beacon_font_20, lv_color_hex(0x4A5163), "");
  lv_obj_align(quotas_, LV_ALIGN_CENTER, 0, 30);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
}

SaverView::~SaverView() { hide(); }

// walker : une mascotte dans un conteneur qui va et vient en travers de
// l'écran (l'animation meurt avec le conteneur).
void SaverView::walker(MascotKind kind, int pw, int ph, int y, uint32_t duration_ms, std::unique_ptr<Mascot>& out) {
  lv_obj_t* mover = box(root_);
  lv_obj_set_size(mover, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_y(mover, y);
  out = std::make_unique<Mascot>(mover, kind, pw, ph);
  out->set_mood(Mood::Moving);
  lv_anim_t a;
  lv_anim_init(&a);
  lv_anim_set_var(&a, mover);
  lv_anim_set_exec_cb(&a, [](void* obj, int32_t v) { lv_obj_set_x(static_cast<lv_obj_t*>(obj), v); });
  lv_anim_set_values(&a, 40, kWidth - 140);
  lv_anim_set_duration(&a, duration_ms);
  lv_anim_set_reverse_duration(&a, duration_ms);
  lv_anim_set_repeat_count(&a, LV_ANIM_REPEAT_INFINITE);
  lv_anim_start(&a);
}

void SaverView::show(const Snapshot& s, int64_t clock_s) {
  if (!shown()) {
    walker(MascotKind::Claude, 4, 8, 120, 24000, claude_);
    walker(MascotKind::Copilot, 3, 3, 430, 31000, copilot_);
    lv_obj_remove_flag(root_, LV_OBJ_FLAG_HIDDEN);
  }
  std::string text;
  if (clock_s >= 0) {
    int64_t m = (clock_s / 60) % 1440;
    char buf[8];
    std::snprintf(buf, sizeof buf, "%02d:%02d", int(m / 60), int(m % 60));
    text = buf;
  }
  if (text != lv_label_get_text(clock_)) lv_label_set_text(clock_, text.c_str());
  std::string q = quota_line(s);
  if (q != lv_label_get_text(quotas_)) lv_label_set_text(quotas_, q.c_str());
}

void SaverView::hide() {
  if (!root_ || !shown()) return;
  claude_.reset();
  copilot_.reset();
  // Les conteneurs des mascottes (et leurs animations) partent ; l'heure et
  // les quotas restent.
  for (int32_t i = int32_t(lv_obj_get_child_count(root_)) - 1; i >= 0; --i) {
    lv_obj_t* child = lv_obj_get_child(root_, i);
    if (child != clock_ && child != quotas_) lv_obj_delete(child);
  }
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
}

}  // namespace beacon::crowpanel
