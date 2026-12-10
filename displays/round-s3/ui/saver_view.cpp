#include "saver_view.h"

#include <cmath>

#include "clock.h"
#include "fonts/fonts.h"
#include "layout.h"
#include "ui/widgets.h"

namespace beacon::round_s3 {

namespace {

const lv_color_t kSaverBackground = lv_color_hex(0x05070B);
const lv_color_t kSaverClock = lv_color_hex(0x6B7385);
const lv_color_t kSaverQuotas = lv_color_hex(0x4A5163);
constexpr int kSaverOwlPixel = 4;  // le hibou qui dort, sous les quotas
constexpr int kSaverOwlY = 110;

// place : la mascotte (son conteneur) sur le cercle, à l'angle deg10
// (dixièmes de degré, 0 en haut, sens horaire) plus son départ.
void place(void* obj, int32_t deg10) {
  auto* mover = static_cast<lv_obj_t*>(obj);
  int32_t start = int32_t(reinterpret_cast<intptr_t>(lv_obj_get_user_data(mover)));
  double a = double(deg10 + start) * 3.14159265358979323846 / 1800.0;
  int32_t w = lv_obj_get_width(mover), h = lv_obj_get_height(mover);
  lv_obj_set_pos(mover, kSize / 2 + int32_t(std::lround(kSaverRadius * std::sin(a))) - w / 2,
                 kSize / 2 - int32_t(std::lround(kSaverRadius * std::cos(a))) - h / 2);
}

}  // namespace

std::string saver_quotas(const Snapshot& s) {
  std::string out;
  for (const auto& q : s.quotas) {
    bool readable = q.title.empty() && !q.windows.empty();
    out += (out.empty() ? "" : " · ") + (q.name.empty() ? q.provider : q.name) + " " +
           (readable ? q.windows.front().value : std::string("—"));
  }
  return out;
}

SaverView::SaverView(lv_obj_t* layer) {
  root_ = box(layer);
  lv_obj_set_size(root_, kSize, kSize);
  lv_obj_set_style_bg_color(root_, kSaverBackground, 0);
  lv_obj_set_style_bg_opa(root_, LV_OPA_COVER, 0);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_CLICKABLE);  // absorbe le toucher de réveil
  clock_ = centered(root_, &lv_font_montserrat_48, kSaverClock, "", -14);
  quotas_ = centered(root_, &beacon_font_20, kSaverQuotas, "", 40, 300);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
}

SaverView::~SaverView() { hide(); }

// walker : une mascotte dans un conteneur qui fait le tour du cadran
// (l'animation meurt avec le conteneur).
void SaverView::walker(MascotKind kind, int pw, int ph, int32_t start_deg10, std::unique_ptr<Mascot>& out) {
  lv_obj_t* mover = box(root_);
  lv_obj_set_size(mover, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_user_data(mover, reinterpret_cast<void*>(intptr_t(start_deg10)));
  out = std::make_unique<Mascot>(mover, kind, pw, ph);
  out->set_mood(Mood::Moving);
  lv_obj_update_layout(mover);  // sa taille, pour la centrer sur le cercle
  place(mover, 0);
  lv_anim_t a;
  lv_anim_init(&a);
  lv_anim_set_var(&a, mover);
  lv_anim_set_exec_cb(&a, place);
  lv_anim_set_values(&a, 0, 3600);
  lv_anim_set_duration(&a, kSaverLapMs);
  lv_anim_set_repeat_count(&a, LV_ANIM_REPEAT_INFINITE);
  lv_anim_start(&a);
}

void SaverView::show(const Snapshot& s, int64_t clock_s) {
  if (!shown()) {
    walker(MascotKind::Claude, 3, 6, 0, claude_);
    walker(MascotKind::Copilot, 2, 2, 1800, copilot_);
    owl_ = std::make_unique<Owl>(root_, OwlMood::Asleep, kSaverOwlPixel);
    lv_obj_align(owl_->obj(), LV_ALIGN_CENTER, 0, kSaverOwlY);
    lv_obj_remove_flag(root_, LV_OBJ_FLAG_HIDDEN);
  }
  std::string text = clock_hm(clock_s);
  if (text != lv_label_get_text(clock_)) lv_label_set_text(clock_, text.c_str());
  std::string q = saver_quotas(s);
  if (q != lv_label_get_text(quotas_)) lv_label_set_text(quotas_, q.c_str());
}

void SaverView::hide() {
  if (!root_ || !shown()) return;
  claude_.reset();
  copilot_.reset();
  owl_.reset();
  // Les conteneurs des mascottes (et leurs animations) partent ; l'heure et
  // les quotas restent.
  for (int32_t i = int32_t(lv_obj_get_child_count(root_)) - 1; i >= 0; --i) {
    lv_obj_t* child = lv_obj_get_child(root_, i);
    if (child != clock_ && child != quotas_) lv_obj_delete(child);
  }
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
}

}  // namespace beacon::round_s3
