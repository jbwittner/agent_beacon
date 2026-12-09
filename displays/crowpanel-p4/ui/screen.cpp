#include "screen.h"

#include <string>

#include "fonts/fonts.h"

namespace beacon::crowpanel {

namespace {

// Couleurs (RGB565 sur la dalle : choisies pour y rester lisibles).
const lv_color_t kBackground = lv_color_hex(0x10141C);
const lv_color_t kPanel = lv_color_hex(0x1B2230);
const lv_color_t kText = lv_color_hex(0xE8ECF2);
const lv_color_t kMuted = lv_color_hex(0x8A94A6);
const lv_color_t kAccent = lv_color_hex(0xF5A623);

lv_obj_t* label(lv_obj_t* parent, const lv_font_t* font, lv_color_t color, const std::string& text) {
  lv_obj_t* l = lv_label_create(parent);
  lv_obj_set_style_text_font(l, font, 0);
  lv_obj_set_style_text_color(l, color, 0);
  lv_label_set_text(l, text.c_str());
  return l;
}

void join(std::string& out, const std::string& part) {
  if (part.empty()) return;
  if (!out.empty()) out += " · ";
  out += part;
}

}  // namespace

Screen::Screen() {
  lv_obj_t* scr = lv_screen_active();
  lv_obj_set_style_bg_color(scr, kBackground, 0);
  lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
  lv_obj_remove_flag(scr, LV_OBJ_FLAG_SCROLLABLE);

  lv_obj_t* title = label(scr, &beacon_font_28, kText, "Agent Beacon");
  lv_obj_set_pos(title, 24, 16);
  status_ = label(scr, &beacon_font_20, kMuted, "");
  lv_obj_align(status_, LV_ALIGN_TOP_RIGHT, -24, 22);

  list_ = lv_obj_create(scr);
  lv_obj_set_size(list_, kWidth - 48, kHeight - 120);
  lv_obj_set_pos(list_, 24, 64);
  lv_obj_set_style_bg_color(list_, kPanel, 0);
  lv_obj_set_style_border_width(list_, 0, 0);
  lv_obj_set_style_radius(list_, 12, 0);
  lv_obj_set_style_pad_all(list_, 16, 0);
  lv_obj_set_style_pad_row(list_, 10, 0);
  lv_obj_set_flex_flow(list_, LV_FLEX_FLOW_COLUMN);

  footer_ = label(scr, &beacon_font_20, kMuted, "");
  lv_obj_align(footer_, LV_ALIGN_BOTTOM_LEFT, 24, -16);

  // Plein écran par-dessus tout : « Déconnecté », refus du serveur.
  overlay_ = lv_obj_create(lv_layer_top());
  lv_obj_set_size(overlay_, kWidth, kHeight);
  lv_obj_set_style_bg_color(overlay_, kBackground, 0);
  lv_obj_set_style_bg_opa(overlay_, LV_OPA_COVER, 0);
  lv_obj_set_style_border_width(overlay_, 0, 0);
  lv_obj_set_style_radius(overlay_, 0, 0);
  lv_obj_set_flex_flow(overlay_, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(overlay_, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_row(overlay_, 16, 0);
  overlay_title_ = label(overlay_, &beacon_font_28, kText, "");
  overlay_text_ = label(overlay_, &beacon_font_20, kMuted, "");
  lv_obj_set_width(overlay_text_, kWidth - 160);
  lv_label_set_long_mode(overlay_text_, LV_LABEL_LONG_WRAP);
  lv_obj_set_style_text_align(overlay_text_, LV_TEXT_ALIGN_CENTER, 0);
}

void Screen::show(const Link& link) {
  if (drawn_ && link.revision() == revision_) return;
  drawn_ = true;
  revision_ = link.revision();
  draw(link);
}

void Screen::draw(const Link& link) {
  switch (link.state()) {
    case Link::State::Disconnected:
      lv_label_set_text(overlay_title_, "Déconnecté");
      lv_label_set_text(overlay_text_, "En attente du serveur Agent Beacon sur le port USB.");
      lv_obj_remove_flag(overlay_, LV_OBJ_FLAG_HIDDEN);
      return;
    case Link::State::Refused:
      lv_label_set_text(overlay_title_, "Refusé par le serveur");
      lv_label_set_text(overlay_text_, link.refusal().c_str());
      lv_obj_remove_flag(overlay_, LV_OBJ_FLAG_HIDDEN);
      return;
    case Link::State::Linked:
      lv_obj_add_flag(overlay_, LV_OBJ_FLAG_HIDDEN);
      break;
  }

  const Snapshot& s = link.snapshot();
  std::string status = "Relié · serveur " + s.server;
  if (s.paused) status = "EN PAUSE · " + status;
  lv_label_set_text(status_, status.c_str());
  lv_obj_set_style_text_color(status_, s.paused ? kAccent : kMuted, 0);

  lv_obj_clean(list_);
  if (s.sessions.empty()) {
    label(list_, &beacon_font_20, kMuted, "Aucune session suivie.");
  }
  for (const Session& x : s.sessions) {
    std::string head;
    join(head, x.label);
    join(head, x.name.empty() ? x.id : x.name);
    std::string detail;
    join(detail, x.state_label);
    join(detail, x.model);
    join(detail, x.context);
    join(detail, x.duration);
    lv_obj_t* h = label(list_, &beacon_font_20, kText, head);
    lv_obj_set_width(h, LV_PCT(100));
    lv_label_set_long_mode(h, LV_LABEL_LONG_DOT);
    lv_obj_t* d = label(list_, &beacon_font_20, kMuted, detail);
    lv_obj_set_width(d, LV_PCT(100));
    lv_label_set_long_mode(d, LV_LABEL_LONG_DOT);
  }
  if (s.sessions_more) {
    label(list_, &beacon_font_20, kMuted, "+" + std::to_string(s.sessions_more) + " sessions non transmises");
  }

  std::string footer = "Page provisoire";
  footer += " · " + std::to_string(s.requests.size() + size_t(s.requests_more)) + " demande(s)";
  footer += " · " + std::to_string(s.notifications.size() + size_t(s.notifications_more)) + " notification(s)";
  if (!s.message.empty()) footer += " · " + s.message;
  lv_label_set_text(footer_, footer.c_str());
}

}  // namespace beacon::crowpanel
