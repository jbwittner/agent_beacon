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

namespace beacon::crowpanel {

std::string clock_text(int64_t s) {
  if (s < 0) s = 0;
  return std::to_string(s / 60) + ":" + (s % 60 < 10 ? "0" : "") + std::to_string(s % 60);
}

const Request* request_for(const Snapshot& s, std::string_view session_id) {
  const Request* question = nullptr;
  for (const auto& r : s.requests) {
    if (session_id.empty() || r.session_id != session_id) continue;
    if (r.kind == "permission") return &r;
    if (!question) question = &r;
  }
  return question;
}

void Countdowns::add(lv_obj_t* label, lv_obj_t* bar, std::string prefix, const Request& r) {
  if (r.remaining_s < 0) return;
  items_.push_back(Item{label, bar, std::move(prefix), r.id});
}

void Countdowns::tick(const Link& link, uint64_t now_ms) {
  for (const auto& it : items_) {
    const Request* r = link.snapshot().request(it.request_id);
    if (!r || r->remaining_s < 0) continue;  // partie : la page sera redessinée
    int64_t left = link.countdown(r->remaining_s, now_ms);
    int64_t total = (r->since_s > 0 ? r->since_s : 0) + r->remaining_s;
    std::string text = it.prefix + clock_text(left);
    if (text != lv_label_get_text(it.label)) lv_label_set_text(it.label, text.c_str());
    if (it.bar && total > 0) {
      int32_t v = int32_t(left * 1000 / total);
      if (v != lv_bar_get_value(it.bar)) lv_bar_set_value(it.bar, v, LV_ANIM_OFF);
    }
  }
}

lv_obj_t* thin_bar(lv_obj_t* parent, int width, lv_color_t color) {
  lv_obj_t* bar = lv_bar_create(parent);
  lv_obj_remove_flag(bar, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_size(bar, width, 3);
  lv_bar_set_range(bar, 0, 1000);
  lv_bar_set_value(bar, 1000, LV_ANIM_OFF);
  lv_obj_set_style_radius(bar, 2, 0);
  lv_obj_set_style_radius(bar, 2, LV_PART_INDICATOR);
  lv_obj_set_style_bg_color(bar, lv_color_hex(0x2A3242), 0);
  lv_obj_set_style_bg_color(bar, color, LV_PART_INDICATOR);
  return bar;
}

}  // namespace beacon::crowpanel
