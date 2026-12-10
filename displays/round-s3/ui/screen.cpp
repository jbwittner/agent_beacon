#include "screen.h"

#include <cmath>
#include <string>
#include <vector>

#include "fonts/fonts.h"
#include "layout.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::round_s3 {

namespace {

const char* const kAgents = "agents";
constexpr int kPageDotSize = 8;
constexpr int kPageDotGap = 10;
constexpr int kOverlayTextWidth = 340;

// Le contenu d'une page, sans ce qui change à chaque instantané sans rien
// montrer de neuf (seq, heure) : la page n'est reconstruite (et la mascotte
// ne repart de zéro) que s'il change.
class Digest {
 public:
  void add(const std::string& v) {
    d_ += v;
    d_ += '\x1f';
  }
  void num(int64_t v) { add(std::to_string(v)); }
  std::string take() { return std::move(d_); }

 private:
  std::string d_;
};

std::string quota_digest(const Snapshot& s, const Quota& q) {
  Digest d;
  d.num(s.paused);
  for (const auto* v : {&q.provider, &q.name, &q.title, &q.detail, &q.refresh}) d.add(*v);
  d.num(q.stale);
  d.num(q.test);
  for (const auto& w : q.windows) {
    for (const auto* v : {&w.caption, &w.level, &w.value, &w.reset, &w.count}) d.add(*v);
    d.num(w.arc);
  }
  if (const Agent* a = agent_for(s, q.provider)) {
    d.num(a->running);
    d.num(a->waiting);
  }
  d.num(int64_t(mood_for(s, q.provider)));
  return d.take();
}

std::string agents_digest(const Snapshot& s) {
  Digest d;
  d.num(s.paused);
  for (const auto& a : s.agents) {
    d.add(a.provider);
    d.add(a.name);
    d.num(a.running);
    d.num(a.waiting);
  }
  for (const auto& x : s.sessions) {
    for (const auto* v : {&x.id, &x.provider, &x.name, &x.label, &x.state, &x.duration}) d.add(*v);
  }
  d.num(s.sessions_more);
  // Une demande qui arrive ou part change l'état affiché (compte à rebours).
  for (const auto& r : s.requests) {
    d.add(r.id);
    d.add(r.session_id);
  }
  return d.take();
}

}  // namespace

Screen::Screen() {
  lv_obj_t* scr = lv_screen_active();
  lv_obj_set_style_bg_color(scr, palette::kBackground, 0);
  lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
  lv_obj_remove_flag(scr, LV_OBJ_FLAG_SCROLLABLE);
  // Aucun objet des pages n'est cliquable : un glissement n'importe où
  // arrive à l'écran.
  lv_obj_add_event_cb(scr, on_gesture, LV_EVENT_GESTURE, this);

  content_ = box(scr);
  lv_obj_set_size(content_, kSize, kSize);
  lv_obj_center(content_);

  dots_ = box(scr);
  lv_obj_set_size(dots_, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(dots_, LV_FLEX_FLOW_ROW);
  lv_obj_set_style_pad_column(dots_, kPageDotGap, 0);
  lv_obj_align(dots_, LV_ALIGN_CENTER, 0, kDotsY);

  // Pause : kPauseDots points orange sur un cercle, tout au bord.
  pause_ = box(scr);
  lv_obj_set_size(pause_, kSize, kSize);
  lv_obj_center(pause_);
  const double kPi = 3.14159265358979323846;
  for (int i = 0; i < kPauseDots; ++i) {
    double angle = 2 * kPi * i / kPauseDots;
    lv_obj_t* dot = box(pause_);
    lv_obj_set_size(dot, kPauseDotSize, kPauseDotSize);
    lv_obj_set_style_radius(dot, LV_RADIUS_CIRCLE, 0);
    lv_obj_set_style_bg_opa(dot, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(dot, palette::kAmber, 0);
    lv_obj_align(dot, LV_ALIGN_CENTER, int32_t(std::lround(kPauseRadius * std::sin(angle))),
                 int32_t(std::lround(-kPauseRadius * std::cos(angle))));
  }
  lv_obj_add_flag(pause_, LV_OBJ_FLAG_HIDDEN);

  // Plein écran par-dessus tout : démarrage, « Déconnecté », refus.
  overlay_ = box(lv_layer_top());
  lv_obj_add_flag(overlay_, LV_OBJ_FLAG_CLICKABLE);  // absorbe les touchers : rien ne change dessous
  lv_obj_set_size(overlay_, kSize, kSize);
  lv_obj_set_style_bg_color(overlay_, palette::kBackground, 0);
  lv_obj_set_style_bg_opa(overlay_, LV_OPA_COVER, 0);
  lv_obj_set_flex_flow(overlay_, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(overlay_, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_row(overlay_, 16, 0);
  overlay_title_ = label(overlay_, &beacon_font_28, palette::kText, "");
  overlay_text_ = label(overlay_, &beacon_font_20, palette::kMuted, "");
  lv_obj_set_width(overlay_text_, kOverlayTextWidth);
  lv_label_set_long_mode(overlay_text_, LV_LABEL_LONG_WRAP);
  lv_obj_set_style_text_align(overlay_text_, LV_TEXT_ALIGN_CENTER, 0);
}

void Screen::show(Link& link, uint64_t now_ms) {
  now_ = now_ms;
  std::string sound = link.take_sound();
  if (!sound.empty() && on_sound) on_sound(sound);
  Result result;
  if (link.take_result(result) && on_result) on_result(result);
  bool linked = link.state() == Link::State::Linked;
  if (linked) ever_linked_ = true;
  if (!drawn_ || link.revision() != revision_ || dirty_) {
    drawn_ = true;
    revision_ = link.revision();
    draw(link);
  }
  if (linked && pager_.current() == kAgents) agents_.tick(link, now_ms);
}

void Screen::draw(const Link& link) {
  switch (link.state()) {
    case Link::State::Disconnected:
      if (!ever_linked_) {
        const Hello& h = link.hello();
        full_screen("Agent Beacon", h.model + " · firmware " + h.firmware + "\n" + h.id + "\n\nEn attente du serveur…");
        return;
      }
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
  std::vector<std::string> pages;
  for (const auto& q : s.quotas) pages.push_back(q.provider);
  pages.push_back(kAgents);
  pager_.set_pages(pages);

  const Quota* q = pager_.current() == kAgents ? nullptr : quota_for(s, pager_.current());
  std::string d = pager_.current() + '\x1e' + std::to_string(pager_.pages().size()) + '\x1e' +
                  (q ? quota_digest(s, *q) : agents_digest(s));
  if (!dirty_ && d == digest_) return;
  digest_ = std::move(d);
  dirty_ = false;

  quota_.clear();
  agents_.clear();
  lv_obj_clean(content_);
  if (q) {
    quota_.build(content_, s, *q);
  } else {
    agents_.build(content_, s);
  }
  draw_dots();
  if (s.paused == lv_obj_has_flag(pause_, LV_OBJ_FLAG_HIDDEN)) {
    if (s.paused) lv_obj_remove_flag(pause_, LV_OBJ_FLAG_HIDDEN);
    else lv_obj_add_flag(pause_, LV_OBJ_FLAG_HIDDEN);
  }
}

// draw_dots : un point par page, le clair est celle à l'écran ; aucun avec
// une seule page (rien vers quoi glisser).
void Screen::draw_dots() {
  lv_obj_clean(dots_);
  if (pager_.pages().size() < 2) return;
  for (size_t i = 0; i < pager_.pages().size(); ++i) {
    lv_obj_t* dot = box(dots_);
    lv_obj_set_size(dot, kPageDotSize, kPageDotSize);
    lv_obj_set_style_radius(dot, LV_RADIUS_CIRCLE, 0);
    lv_obj_set_style_bg_opa(dot, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(dot, i == pager_.index() ? palette::kText : palette::kInactive, 0);
  }
}

// full_screen : plein écran par-dessus tout ; les textes ne sont réécrits que
// s'ils changent (sinon LVGL redessinerait à chaque tour de boucle).
void Screen::full_screen(const char* title, const std::string& text) {
  dirty_ = false;
  digest_.clear();  // la page sera redessinée à la reconnexion
  if (std::string(lv_label_get_text(overlay_title_)) != title) lv_label_set_text(overlay_title_, title);
  if (text != lv_label_get_text(overlay_text_)) lv_label_set_text(overlay_text_, text.c_str());
  lv_obj_remove_flag(overlay_, LV_OBJ_FLAG_HIDDEN);
}

void Screen::on_gesture(lv_event_t* e) {
  auto* self = static_cast<Screen*>(lv_event_get_user_data(e));
  lv_dir_t dir = lv_indev_get_gesture_dir(lv_indev_active());
  size_t before = self->pager_.index();
  if (dir == LV_DIR_LEFT) self->pager_.next(self->now_);
  if (dir == LV_DIR_RIGHT) self->pager_.previous(self->now_);
  if (self->pager_.index() != before) self->dirty_ = true;
}

}  // namespace beacon::round_s3
