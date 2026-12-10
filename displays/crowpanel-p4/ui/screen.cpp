#include "screen.h"

#include <string>
#include <vector>

#include "fonts/fonts.h"
#include "ui/palette.h"
#include "widgets.h"

namespace beacon::crowpanel {

namespace {

const char* const kHome = "tout";
const lv_color_t kTabIdle = lv_color_hex(0x161C27);

// digest : ce que la page montre, sans ce qui change à chaque instantané
// sans rien montrer de neuf (seq) : on ne reconstruit la page que s'il change.
std::string digest(const Snapshot& s) {
  std::string d;
  auto add = [&d](const std::string& v) {
    d += v;
    d += '\x1f';
  };
  auto num = [&add](int64_t v) { add(std::to_string(v)); };
  add(s.server);
  num(s.paused);
  add(s.message);
  for (const auto& q : s.quotas) {
    add(q.provider);
    add(q.title);
    num(q.stale);
    for (const auto& w : q.windows) {
      add(w.caption);
      add(w.value);
      add(w.level);
      add(w.reset);
      add(w.count);
      num(w.percent);
    }
  }
  for (const auto& a : s.agents) {
    add(a.provider);
    add(a.activity);
  }
  for (const auto& t : s.tools) {
    add(t.tool);
    add(t.name);
    for (const auto& p : t.providers) add(p);
    num(t.running);
    num(t.waiting);
  }
  for (const auto& x : s.sessions) {
    for (const auto* v : {&x.id, &x.tool, &x.label, &x.provider, &x.project, &x.title, &x.name, &x.model, &x.branch,
                          &x.state, &x.state_label, &x.context, &x.duration, &x.via}) {
      add(*v);
    }
  }
  num(s.sessions_more);
  for (const auto& n : s.notifications) {
    for (const auto* v : {&n.id, &n.kind, &n.title, &n.session, &n.label, &n.since_text}) add(*v);
  }
  num(s.notifications_more);
  return d;
}

}  // namespace

Screen::Screen() {
  lv_obj_t* scr = lv_screen_active();
  lv_obj_set_style_bg_color(scr, palette::kBackground, 0);
  lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
  lv_obj_remove_flag(scr, LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_event_cb(scr, on_gesture, LV_EVENT_GESTURE, this);

  tabs_ = box(scr);
  lv_obj_set_size(tabs_, kWidth, kTabTop + kTabHeight);

  content_ = box(scr);
  lv_obj_set_pos(content_, kTabLeft, kTabTop + kTabHeight);
  lv_obj_set_size(content_, kWidth - 2 * kTabLeft, kHeight - kTabTop - kTabHeight - 16);
  lv_obj_set_style_bg_opa(content_, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(content_, palette::kPanel, 0);
  lv_obj_set_style_radius(content_, 10, 0);
  lv_obj_set_style_pad_all(content_, 16, 0);
  lv_obj_add_flag(content_, LV_OBJ_FLAG_GESTURE_BUBBLE);

  // Détail d'une session, par-dessus la page, sous le plein écran.
  detail_view_ = std::make_unique<DetailView>(lv_layer_top());

  // Plein écran par-dessus tout : « Déconnecté », refus du serveur.
  overlay_ = box(lv_layer_top());
  lv_obj_add_flag(overlay_, LV_OBJ_FLAG_CLICKABLE);  // absorbe les touchers : rien ne change dessous
  lv_obj_set_size(overlay_, kWidth, kHeight);
  lv_obj_set_style_bg_color(overlay_, palette::kBackground, 0);
  lv_obj_set_style_bg_opa(overlay_, LV_OPA_COVER, 0);
  lv_obj_set_flex_flow(overlay_, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(overlay_, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_row(overlay_, 16, 0);
  overlay_title_ = label(overlay_, &beacon_font_28, palette::kText, "");
  overlay_text_ = label(overlay_, &beacon_font_20, palette::kMuted, "");
  lv_obj_set_width(overlay_text_, kWidth - 160);
  lv_label_set_long_mode(overlay_text_, LV_LABEL_LONG_WRAP);
  lv_obj_set_style_text_align(overlay_text_, LV_TEXT_ALIGN_CENTER, 0);

  pager_.set_pages({kHome});
}

void Screen::show(Link& link, uint64_t now_ms) {
  now_ = now_ms;
  std::string sound = link.take_sound();
  if (!sound.empty() && on_sound) on_sound(sound);
  Result result;
  if (link.take_result(result)) {
    detail_.on_result(result, now_ms);
    if (on_result) on_result(result);
  }
  detail_.tick(now_ms);
  bool linked = link.state() == Link::State::Linked;
  // Un appui récent (moins de 250 ms) remet à zéro le retour à l'accueil ;
  // un détail ouvert sur une demande en cours le suspend.
  if (lv_display_get_inactive_time(nullptr) < 250) pager_.touch(now_ms);
  if (linked && detail_.is_open() && detail_.holds_request(link.snapshot())) pager_.touch(now_ms);
  size_t before = pager_.index();
  pager_.tick(now_ms);
  if (pager_.index() != before) dirty_ = true;
  if (!drawn_ || link.revision() != revision_ || dirty_) {
    drawn_ = true;
    revision_ = link.revision();
    draw(link);
  }
  if (linked) {
    detail_view_->show(detail_, link, now_ms);
  } else {
    detail_.close();
    detail_view_->hide();
  }
}

void Screen::draw(const Link& link) {
  switch (link.state()) {
    case Link::State::Disconnected:
      full_screen("Déconnecté", "En attente du serveur Agent Beacon sur le port USB.");
      return;
    case Link::State::Refused:
      full_screen("Refusé par le serveur", link.refusal());
      return;
    case Link::State::Linked:
      lv_obj_add_flag(overlay_, LV_OBJ_FLAG_HIDDEN);
      break;
  }

  const Snapshot& s = link.snapshot();
  std::vector<std::string> pages{kHome};
  for (const auto& t : s.tools) pages.push_back(t.tool);
  pager_.set_pages(pages);

  std::string d = digest(s);
  if (!dirty_ && d == digest_ && pager_.current() == page_) return;
  digest_ = std::move(d);
  dirty_ = false;
  draw_tabs(s);
  draw_page(s);
}

// full_screen : plein écran par-dessus tout ; les textes ne sont réécrits que
// s'ils changent (sinon LVGL redessinerait à chaque tour de boucle).
void Screen::full_screen(const char* title, const std::string& text) {
  dirty_ = false;
  if (std::string(lv_label_get_text(overlay_title_)) != title) lv_label_set_text(overlay_title_, title);
  if (text != lv_label_get_text(overlay_text_)) lv_label_set_text(overlay_text_, text.c_str());
  lv_obj_remove_flag(overlay_, LV_OBJ_FLAG_HIDDEN);
}

void Screen::draw_tabs(const Snapshot& s) {
  lv_obj_clean(tabs_);
  int64_t waiting = 0;
  for (const auto& t : s.tools) waiting += t.waiting;
  for (size_t i = 0; i < pager_.pages().size(); ++i) {
    lv_obj_t* tab = box(tabs_);
    lv_obj_add_flag(tab, LV_OBJ_FLAG_CLICKABLE);
    lv_obj_add_event_cb(tab, on_tab, LV_EVENT_CLICKED, this);
    lv_obj_set_user_data(tab, reinterpret_cast<void*>(i));
    lv_obj_set_pos(tab, kTabLeft + int(i) * (kTabWidth + kTabGap), kTabTop);
    lv_obj_set_size(tab, kTabWidth, kTabHeight);
    lv_obj_set_style_radius(tab, 10, 0);
    lv_obj_set_style_bg_opa(tab, LV_OPA_COVER, 0);
    bool on = i == pager_.index();
    lv_obj_set_style_bg_color(tab, on ? palette::kPanel : kTabIdle, 0);
    lv_obj_set_flex_flow(tab, LV_FLEX_FLOW_ROW);
    lv_obj_set_flex_align(tab, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
    lv_obj_set_style_pad_column(tab, 10, 0);

    std::string name = "Tout";
    int64_t running = 0, wait = waiting;
    if (i > 0) {
      const Tool& t = s.tools[i - 1];
      name = t.name;
      running = t.running;
      wait = t.waiting;
    }
    label(tab, &beacon_font_20, on ? palette::kText : palette::kMuted, name);
    if (running > 0) label(tab, &beacon_font_16, palette::kGreen, "• " + std::to_string(running));
    if (wait > 0) label(tab, &beacon_font_16, palette::kAmber, LV_SYMBOL_BELL " " + std::to_string(wait));
  }
}

void Screen::draw_page(const Snapshot& s) {
  all_.clear();
  tool_.clear();
  lv_obj_clean(content_);
  page_ = pager_.current();
  if (pager_.index() == 0) {
    all_.build(content_, s, [this](const std::string& sid, const std::string& nid) { open(sid, nid); });
    return;
  }
  tool_.build(content_, s, s.tools[pager_.index() - 1], [this](const std::string& sid, const std::string& nid) { open(sid, nid); });
}

void Screen::open(const std::string& session_id, const std::string& notice_id) {
  if (notice_id.empty()) {
    detail_.open_session(session_id);
  } else {
    detail_.open_notice(notice_id);
  }
}

void Screen::on_tab(lv_event_t* e) {
  auto* self = static_cast<Screen*>(lv_event_get_user_data(e));
  auto i = reinterpret_cast<size_t>(lv_obj_get_user_data(static_cast<lv_obj_t*>(lv_event_get_current_target(e))));
  if (i >= self->pager_.pages().size() || i == self->pager_.index()) return;
  self->pager_.select(self->pager_.pages()[i], self->now_);
  self->dirty_ = true;
}

void Screen::on_gesture(lv_event_t* e) {
  auto* self = static_cast<Screen*>(lv_event_get_user_data(e));
  lv_dir_t dir = lv_indev_get_gesture_dir(lv_indev_active());
  size_t before = self->pager_.index();
  if (dir == LV_DIR_LEFT) self->pager_.next(self->now_);
  if (dir == LV_DIR_RIGHT) self->pager_.previous(self->now_);
  if (self->pager_.index() != before) self->dirty_ = true;
}

}  // namespace beacon::crowpanel
