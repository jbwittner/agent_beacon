#include "widgets.h"

#include "ui/palette.h"

namespace beacon::crowpanel {

lv_obj_t* box(lv_obj_t* parent) {
  lv_obj_t* b = lv_obj_create(parent);
  lv_obj_remove_style_all(b);
  lv_obj_remove_flag(b, LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_remove_flag(b, LV_OBJ_FLAG_CLICKABLE);
  return b;
}

lv_obj_t* label(lv_obj_t* parent, const lv_font_t* font, lv_color_t color, const std::string& text, int width) {
  lv_obj_t* l = lv_label_create(parent);
  lv_obj_set_style_text_font(l, font, 0);
  lv_obj_set_style_text_color(l, color, 0);
  lv_label_set_text(l, text.c_str());
  if (width > 0) {
    lv_obj_set_size(l, width, lv_font_get_line_height(font));  // une seule ligne
    lv_label_set_long_mode(l, LV_LABEL_LONG_DOT);
  }
  return l;
}

std::string join(std::initializer_list<std::string_view> parts) {
  std::string out;
  for (std::string_view p : parts) {
    if (p.empty()) continue;
    if (!out.empty()) out += " · ";
    out += p;
  }
  return out;
}

const Quota* quota_for(const Snapshot& s, std::string_view provider) {
  for (const auto& q : s.quotas) {
    if (q.provider == provider) return &q;
  }
  return nullptr;
}

const Agent* agent_for(const Snapshot& s, std::string_view provider) {
  for (const auto& a : s.agents) {
    if (a.provider == provider) return &a;
  }
  return nullptr;
}

Mood mood_for(const Snapshot& s, std::string_view provider) {
  return mood_of(agent_for(s, provider), quota_for(s, provider));
}

const std::string& session_title(const Session& x) {
  if (!x.title.empty()) return x.title;
  if (!x.name.empty()) return x.name;
  return x.id;
}

lv_color_t state_color(std::string_view state) {
  if (state == "waiting") return palette::kAmber;
  if (state == "running") return palette::kGreen;
  if (state == "failed") return palette::kRed;
  return palette::kMuted;
}

void Targets::attach(lv_obj_t* obj, std::string session_id, std::string notice_id) {
  items_.push_back(std::make_unique<Item>(Item{this, std::move(session_id), std::move(notice_id)}));
  lv_obj_add_flag(obj, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_add_event_cb(obj, on_click, LV_EVENT_CLICKED, items_.back().get());
}

void Targets::on_click(lv_event_t* e) {
  auto* item = static_cast<Item*>(lv_event_get_user_data(e));
  if (lv_indev_get_gesture_dir(lv_indev_active()) != LV_DIR_NONE) return;  // fin d'un glissement
  if (item->owner->open_) item->owner->open_(item->session, item->notice);
}

}  // namespace beacon::crowpanel
