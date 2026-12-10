#include "screen.h"

#include <cstdio>
#include <string>
#include <vector>

#include "clock.h"
#include "fonts/fonts.h"
#include "perf.h"
#include "tui.h"
#include "tui_text.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

namespace {

const char* const kHome = "tout";
const lv_color_t kTabOn = lv_color_hex(0x1C1410);  // fond de l'onglet choisi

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
    add(q.detail);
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
  lv_obj_set_style_bg_color(scr, tui::kBg, 0);
  lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
  lv_obj_remove_flag(scr, LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_event_cb(scr, on_gesture, LV_EVENT_GESTURE, this);

  tabs_ = box(scr);
  lv_obj_set_size(tabs_, kWidth, kTabTop + kTabHeight);

  // Zone des pages : nue pour la page Tout (ses cadres), panneau arrondi pour
  // les pages d'outil (ancienne allure jusqu'à leur refonte), voir draw_page.
  content_ = box(scr);
  lv_obj_set_pos(content_, tui::kPad, kContentTop);
  lv_obj_set_size(content_, kWidth - 2 * tui::kPad, kContentHeight);
  lv_obj_set_style_bg_color(content_, palette::kPanel, 0);
  lv_obj_set_style_radius(content_, 10, 0);
  lv_obj_add_flag(content_, LV_OBJ_FLAG_GESTURE_BUBBLE);

  // « ● relié · HH:MM:SS », à droite des onglets ; seule l'heure change.
  // L'heure a toujours 8 caractères à chasse fixe : « relié » se pose à sa
  // gauche une fois pour toutes.
  clock_ = label(scr, &beacon_mono_14, tui::kText, "00:00:00");
  lv_obj_align(clock_, LV_ALIGN_TOP_RIGHT, -tui::kPad - 8, kTabTop + (kTabHeight - tui::kLine) / 2);
  lv_obj_update_layout(clock_);
  lv_obj_t* linked = tui::line(scr, {{"● ", tui::kNeutral}, {"relié · ", tui::kDim}}, LV_SIZE_CONTENT);
  lv_obj_align_to(linked, clock_, LV_ALIGN_OUT_LEFT_MID, 0, 0);
  lv_label_set_text(clock_, "");

  // Barre d'état, en bas : compteurs à gauche, aide à droite.
  status_ = box(scr);
  lv_obj_set_pos(status_, tui::kPad, kStatusTop);
  lv_obj_set_size(status_, kWidth - 2 * tui::kPad, tui::kLine);
  lv_obj_add_flag(status_, LV_OBJ_FLAG_HIDDEN);

  // Pause : voile sur le contenu et bandeau en travers, non cliquables (les
  // touchers passent : on ouvre encore le détail, le serveur dira non).
  veil_ = box(scr);
  lv_obj_set_pos(veil_, tui::kPad, kContentTop);
  lv_obj_set_size(veil_, kWidth - 2 * tui::kPad, kContentHeight);
  lv_obj_set_style_radius(veil_, 10, 0);
  lv_obj_set_style_bg_color(veil_, lv_color_black(), 0);
  lv_obj_set_style_bg_opa(veil_, LV_OPA_50, 0);
  lv_obj_add_flag(veil_, LV_OBJ_FLAG_HIDDEN);
  pause_ = box(scr);
  lv_obj_set_size(pause_, kWidth, 72);
  lv_obj_align(pause_, LV_ALIGN_CENTER, 0, 30);
  lv_obj_set_style_bg_color(pause_, palette::kAmber, 0);
  lv_obj_set_style_bg_opa(pause_, LV_OPA_90, 0);
  lv_obj_center(label(pause_, &beacon_font_28, palette::kBackground, "EN PAUSE — aucune décision acceptée"));
  lv_obj_add_flag(pause_, LV_OBJ_FLAG_HIDDEN);

  // Message du serveur : bandeau en bas du contenu.
  message_ = box(scr);
  // Juste au-dessus de la barre d'état, qu'il ne doit pas cacher.
  lv_obj_set_pos(message_, tui::kPad, kStatusTop - 4 - 56);
  lv_obj_set_size(message_, kWidth - 2 * tui::kPad, 56);
  lv_obj_set_style_radius(message_, 10, 0);
  lv_obj_set_style_bg_color(message_, palette::kBlue, 0);
  lv_obj_set_style_bg_opa(message_, LV_OPA_90, 0);
  message_text_ = label(message_, &beacon_font_20, palette::kBackground, "", kWidth - 2 * tui::kPad - 32);
  lv_obj_center(message_text_);
  lv_obj_add_flag(message_, LV_OBJ_FLAG_HIDDEN);

  // Détail d'une session, par-dessus la page, sous le plein écran.
  detail_view_ = std::make_unique<DetailView>(lv_layer_top());

  // Économiseur, par-dessus le détail.
  saver_view_ = std::make_unique<SaverView>(lv_layer_top());

  // Bord orange pulsé à l'arrivée d'une demande, par-dessus le détail :
  // quatre bandes de 10 px, chacune animée seule. Un seul objet plein écran
  // ferait redessiner tout l'écran à chaque image (mesuré sur la carte en
  // S31 : 150 ms par image, processeur à 100 % pendant les 6 s).
  pulse_ = box(lv_layer_top());
  lv_obj_set_size(pulse_, kWidth, kHeight);
  const int edges[4][4] = {{0, 0, kWidth, 10}, {0, kHeight - 10, kWidth, 10}, {0, 10, 10, kHeight - 20}, {kWidth - 10, 10, 10, kHeight - 20}};
  for (const auto& e : edges) {
    lv_obj_t* edge = box(pulse_);
    lv_obj_set_pos(edge, e[0], e[1]);
    lv_obj_set_size(edge, e[2], e[3]);
    lv_obj_set_style_bg_color(edge, palette::kAmber, 0);
    lv_obj_set_style_bg_opa(edge, LV_OPA_COVER, 0);
  }
  lv_obj_add_flag(pulse_, LV_OBJ_FLAG_HIDDEN);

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

  // Témoin de vie, par-dessus tout (plein écran compris) : un point qui pulse
  // chaque seconde, animé par LVGL. Avec les secondes de l'heure (avancées
  // par la boucle), on voit tout de suite si l'écran est figé.
  heartbeat_ = box(lv_layer_top());
  lv_obj_set_size(heartbeat_, kHeartbeatSize, kHeartbeatSize);
  lv_obj_set_pos(heartbeat_, kWidth - kHeartbeatSize - 4, 4);
  lv_obj_set_style_radius(heartbeat_, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_bg_color(heartbeat_, palette::kGreen, 0);
  lv_obj_set_style_bg_opa(heartbeat_, LV_OPA_COVER, 0);
  lv_anim_t a;
  lv_anim_init(&a);
  lv_anim_set_var(&a, heartbeat_);
  lv_anim_set_exec_cb(&a, [](void* obj, int32_t v) { lv_obj_set_style_bg_opa(static_cast<lv_obj_t*>(obj), lv_opa_t(v), 0); });
  lv_anim_set_values(&a, LV_OPA_COVER, LV_OPA_10);
  lv_anim_set_duration(&a, 500);
  lv_anim_set_reverse_duration(&a, 500);
  lv_anim_set_repeat_count(&a, LV_ANIM_REPEAT_INFINITE);
  lv_anim_start(&a);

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
  if (linked) ever_linked_ = true;
  // Un appui récent (moins de 250 ms) remet à zéro le retour à l'accueil ;
  // un détail ouvert sur une demande en cours le suspend.
  if (lv_display_get_inactive_time(nullptr) < 250) {
    pager_.touch(now_ms);
    saver_.touch(now_ms);
  }
  if (linked && detail_.is_open() && detail_.holds_request(link.snapshot())) pager_.touch(now_ms);
  size_t before = pager_.index();
  pager_.tick(now_ms);
  if (pager_.index() != before) dirty_ = true;
  watch_requests(link, now_ms);
  if (!drawn_ || link.revision() != revision_ || dirty_) {
    drawn_ = true;
    revision_ = link.revision();
    draw(link);
  }
  draw_clock(link, now_ms);
  saver_.update(linked && any_active(link.snapshot()), now_ms);
  saver_shown_ = linked && saver_.on();
  if (saver_shown_) {
    saver_view_->show(link.snapshot(), link.count_up(link.snapshot().clock_s, now_ms));
  } else {
    saver_view_->hide();
  }
  if (linked) {
    if (pager_.index() == 0) all_.tick(link, now_ms);
    else tool_.tick(link, now_ms);
  }
  if (linked) {
    detail_view_->show(detail_, link, now_ms);
    refresh_status(now_ms);
  } else {
    detail_.reset();  // liaison perdue : le geste en cours et son retour sont oubliés
    detail_view_->hide();
  }
}

void Screen::draw(const Link& link) {
  switch (link.state()) {
    case Link::State::Disconnected:
      if (!ever_linked_) {
        boot_screen(link.hello());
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
  std::vector<std::string> pages{kHome};
  for (const auto& t : s.tools) pages.push_back(t.tool);
  pager_.set_pages(pages);

  std::string d = digest(s);
  if (!dirty_ && d == digest_ && pager_.current() == page_) return;
#ifdef BEACON_PERF
  if (perf::log) {
    std::string why = std::string(dirty_ ? "geste " : "") + (d != digest_ ? "contenu " : "") + (pager_.current() != page_ ? "page " : "") + pager_.current();
    perf::log(why.c_str(), 1000);
  }
#endif
  digest_ = std::move(d);
  dirty_ = false;
  PERF_SPAN("dessin total");
  {
    PERF_SPAN("onglets");
    draw_tabs(s);
  }
  draw_page(s);
  {
    PERF_SPAN("barre");
    draw_status(s);
  }
  draw_banners(s);
}

// boot_screen : écran de démarrage, jusqu'au premier instantané : de quoi
// reconnaître la carte et sa version dans l'onglet Afficheurs du serveur.
void Screen::boot_screen(const Hello& h) {
  full_screen("Agent Beacon", h.model + " · firmware " + h.firmware + "\n" + h.id +
                                  "\n\nEn attente du serveur…\nLe serveur agent-beacon ouvre ce port tout seul.");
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
    lv_obj_set_style_radius(tab, 8, 0);
    lv_obj_set_style_border_width(tab, 1, 0);
    bool on = i == pager_.index();
    lv_obj_set_style_border_color(tab, on ? palette::kClaude : tui::kFrame, 0);
    if (on) {
      lv_obj_set_style_bg_opa(tab, LV_OPA_COVER, 0);
      lv_obj_set_style_bg_color(tab, kTabOn, 0);
    }
    lv_obj_set_flex_flow(tab, LV_FLEX_FLOW_ROW);
    lv_obj_set_flex_align(tab, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
    lv_obj_set_style_pad_column(tab, 8, 0);

    // Nom de l'outil, ●N qui travaillent (couleur du premier fournisseur de
    // sa page), ◆N qui attendent ; « Tout » : seulement ce qui attend.
    std::string name = "Tout";
    int64_t running = 0, wait = waiting;
    lv_color_t provider = tui::kNeutral;
    if (i > 0) {
      const Tool& t = s.tools[i - 1];
      name = t.name;
      running = t.running;
      wait = t.waiting;
      if (!t.providers.empty()) provider = palette::provider_color(t.providers.front());
    }
    label(tab, &beacon_mono_14, on ? tui::kText : tui::kDim, name);
    if (running > 0) label(tab, &beacon_mono_14, provider, "●" + std::to_string(running));
    if (wait > 0) label(tab, &beacon_mono_14_bold, tui::kAmber, "◆" + std::to_string(wait));
  }
}

// draw_status : barre d'état, sur toutes les pages : à gauche les compteurs de
// sessions (états du serveur) ou le geste du détail (refresh_status), à
// droite l'aide.
void Screen::draw_status(const Snapshot& s) {
  lv_obj_clean(status_);
  status_left_ = nullptr;
  status_shown_.clear();
  status_counts_ = status_text(status_counts(s));
  lv_obj_t* help = label(status_, &beacon_mono_14, tui::kDim, "toucher : détail · glisser : pages");
  lv_obj_align(help, LV_ALIGN_RIGHT_MID, 0, 0);
  lv_obj_remove_flag(status_, LV_OBJ_FLAG_HIDDEN);
  refresh_status(now_);
}

// refresh_status : partie gauche de la barre d'état, refaite seulement quand
// son texte change : le geste envoyé depuis le détail (« └ envoi… · titre »,
// puis son résultat 3 s, rouge s'il est refusé), sinon « * » et les compteurs
// (« * » : la police n'a pas ✻).
void Screen::refresh_status(uint64_t now_ms) {
  std::string gesture = detail_.status(now_ms);
  bool error = detail_.tone(now_ms) == DetailState::Tone::Error;
  std::string key = gesture.empty() ? "* " + status_counts_ : std::string(error ? "!" : " ") + gesture;
  if (key == status_shown_ || lv_obj_has_flag(status_, LV_OBJ_FLAG_HIDDEN)) return;
  status_shown_ = key;
  if (status_left_) lv_obj_delete(status_left_);
  if (gesture.empty()) {
    status_left_ = tui::line(status_, {{"* ", palette::kClaude}, {status_counts_, tui::kDim}}, LV_SIZE_CONTENT);
  } else {
    status_left_ = tui::line(status_, {{"└ ", tui::kDim}, {gesture, error ? tui::kRed : tui::kText}}, LV_SIZE_CONTENT);
  }
  lv_obj_align(status_left_, LV_ALIGN_LEFT_MID, 0, 0);
}

void Screen::draw_page(const Snapshot& s) {
  {
    PERF_SPAN("nettoyage");
    all_.clear();
    tool_.clear();
    lv_obj_clean(content_);
  }
  PERF_SPAN("page");
  page_ = pager_.current();
  bool home = pager_.index() == 0;
  lv_obj_set_style_bg_opa(content_, home ? LV_OPA_TRANSP : LV_OPA_COVER, 0);
  lv_obj_set_style_pad_all(content_, home ? 0 : 16, 0);
  if (home) {
    all_.build(content_, s, [this](const std::string& sid, const std::string& nid) { open(sid, nid); });
    return;
  }
  tool_.build(content_, s, s.tools[pager_.index() - 1], [this](const std::string& sid, const std::string& nid) { open(sid, nid); });
}

// watch_requests : une demande jamais vue sur cette liaison fait pulser le
// bord kPulseMs ; pas au premier instantané (rien de neuf à la connexion).
void Screen::watch_requests(const Link& link, uint64_t now_ms) {
  if (link.state() != Link::State::Linked) {
    watching_ = false;
    seen_.clear();
  } else if (link.revision() != watched_revision_) {
    watched_revision_ = link.revision();
    std::set<std::string> now_seen;
    bool fresh = false;
    for (const auto& r : link.snapshot().requests) {
      now_seen.insert(r.id);
      if (!seen_.count(r.id)) fresh = true;
    }
    if (fresh && watching_) {
      pulse_until_ = now_ms + kPulseMs;
      saver_.touch(now_ms);  // une demande réveille l'écran
      lv_anim_t a;
      lv_anim_init(&a);
      lv_anim_set_var(&a, pulse_);
      lv_anim_set_exec_cb(&a, [](void* obj, int32_t v) {
        auto* pulse = static_cast<lv_obj_t*>(obj);
        for (uint32_t i = 0; i < lv_obj_get_child_count(pulse); ++i) lv_obj_set_style_bg_opa(lv_obj_get_child(pulse, int32_t(i)), lv_opa_t(v), 0);
      });
      lv_anim_set_values(&a, LV_OPA_COVER, LV_OPA_10);
      lv_anim_set_duration(&a, 500);
      lv_anim_set_reverse_duration(&a, 500);
      lv_anim_set_repeat_count(&a, LV_ANIM_REPEAT_INFINITE);
      lv_anim_start(&a);
      lv_obj_remove_flag(pulse_, LV_OBJ_FLAG_HIDDEN);
    }
    seen_ = std::move(now_seen);
    watching_ = true;
  }
  if (pulse_until_ && now_ms >= pulse_until_) {
    pulse_until_ = 0;
    lv_anim_delete(pulse_, nullptr);
    lv_obj_add_flag(pulse_, LV_OBJ_FLAG_HIDDEN);
  }
}

// draw_banners : pause (voile et bandeau) et message du serveur.
void Screen::draw_banners(const Snapshot& s) {
  auto show = [](lv_obj_t* o, bool on) {
    if (on == lv_obj_has_flag(o, LV_OBJ_FLAG_HIDDEN)) {
      if (on) lv_obj_remove_flag(o, LV_OBJ_FLAG_HIDDEN);
      else lv_obj_add_flag(o, LV_OBJ_FLAG_HIDDEN);
    }
  };
  show(veil_, s.paused);
  show(pause_, s.paused);
  show(message_, !s.message.empty());
  if (s.message != lv_label_get_text(message_text_)) lv_label_set_text(message_text_, s.message.c_str());
}

// draw_clock : HH:MM:SS depuis clock_s, avancée par la liaison entre deux
// instantanés ; rien si l'heure est inconnue. Les secondes montrent que la
// boucle tourne.
void Screen::draw_clock(const Link& link, uint64_t now_ms) {
  int64_t s = link.state() == Link::State::Linked ? link.count_up(link.snapshot().clock_s, now_ms) : -1;
  std::string text = clock_hms(s);
  if (text != lv_label_get_text(clock_)) lv_label_set_text(clock_, text.c_str());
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
