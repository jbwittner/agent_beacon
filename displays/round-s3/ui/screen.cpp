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

  // Par-dessus les pages, dans cet ordre (lv_layer_top) : économiseur,
  // notifications, message du serveur, plein écran hors liaison.
  saver_view_ = std::make_unique<SaverView>(lv_layer_top());
  notices_ = std::make_unique<NoticeView>(lv_layer_top());
  message_ = std::make_unique<Cover>(lv_layer_top());
  message_->on_tap = [this] { message_tapped_ = true; };
  full_ = std::make_unique<Cover>(lv_layer_top());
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
  // Économiseur : un appui récent (moins de 250 ms) ou une notification à
  // l'écran le réveillent et relancent son délai.
  if (lv_display_get_inactive_time(nullptr) < 250) saver_.touch(now_ms);
  if (notices_->show(link, now_ms)) saver_.touch(now_ms);
  saver_.update(linked && any_active(link.snapshot()), now_ms);
  saver_shown_ = linked && saver_.on();
  if (saver_shown_) {
    saver_view_->show(link.snapshot(), link.count_up(link.snapshot().clock_s, now_ms));
  } else {
    saver_view_->hide();
  }
  show_covers(link);
}

// show_covers : les pleins écrans. Hors liaison : démarrage (jamais relié),
// « Déconnecté » ou refus, avec la mascotte grise de la dernière page. Relié :
// le message du serveur, jusqu'à ce qu'un appui le masque (il revient s'il
// change).
void Screen::show_covers(const Link& link) {
  const std::pair<MascotKind, Mood> grey{mascot_kind(provider_), Mood::Grey};
  switch (link.state()) {
    case Link::State::Disconnected:
      if (!ever_linked_) {
        const Hello& h = link.hello();
        full_->show({{{MascotKind::Claude, Mood::Moving}, {MascotKind::Copilot, Mood::Moving}},
                     false,
                     "Agent Beacon",
                     "Firmware " + h.firmware + " · " + h.model + "\n" + h.id + "\n\nEn attente du serveur…",
                     ""});
      } else {
        full_->show({{grey}, true, "Déconnecté", "Aucune information du serveur depuis 30 s.", ""});
      }
      break;
    case Link::State::Refused:
      full_->show({{grey}, true, "Refusé par le serveur", link.refusal(), ""});
      break;
    case Link::State::Linked:
      full_->hide();
      break;
  }
  const std::string& text = link.state() == Link::State::Linked ? link.snapshot().message : std::string();
  if (message_tapped_) {
    message_tapped_ = false;
    message_hidden_ = text;
  }
  if (text.empty() || text == message_hidden_) {
    message_->hide();
    if (text.empty()) message_hidden_.clear();
    return;
  }
  message_->show({{{MascotKind::Claude, Mood::Moving}, {MascotKind::Copilot, Mood::Moving}},
                  false,
                  "Message du serveur",
                  text,
                  "toucher : masquer"});
}

void Screen::draw(const Link& link) {
  if (link.state() != Link::State::Linked) {
    digest_.clear();  // la page sera redessinée à la reconnexion
    dirty_ = false;
    return;
  }

  const Snapshot& s = link.snapshot();
  std::vector<std::string> pages;
  for (const auto& q : s.quotas) pages.push_back(q.provider);
  pages.push_back(kAgents);
  pager_.set_pages(pages);
  // Fournisseur de la page (la première si c'est Agents) : sa mascotte grise sur « Déconnecté ».
  if (pager_.current() != kAgents) provider_ = pager_.current();
  else if (!s.quotas.empty()) provider_ = s.quotas.front().provider;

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


void Screen::on_gesture(lv_event_t* e) {
  auto* self = static_cast<Screen*>(lv_event_get_user_data(e));
  lv_dir_t dir = lv_indev_get_gesture_dir(lv_indev_active());
  size_t before = self->pager_.index();
  if (dir == LV_DIR_LEFT) self->pager_.next(self->now_);
  if (dir == LV_DIR_RIGHT) self->pager_.previous(self->now_);
  if (self->pager_.index() != before) self->dirty_ = true;
}

}  // namespace beacon::round_s3
