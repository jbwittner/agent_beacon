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
// Hibou du plein écran : colonne de gauche du cadre, le texte à sa droite.
constexpr int kOwlPixel = 5;
constexpr int kOwlTop = 20;
constexpr int kOwlTextX = 110;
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
    num(x.recent);  // une session qui n'est plus récente quitte la liste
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

  // Zone des pages, nue : chaque page dessine ses cadres.
  content_ = box(scr);
  lv_obj_set_pos(content_, tui::kPad, kContentTop);
  lv_obj_set_size(content_, kWidth - 2 * tui::kPad, kContentHeight);
  lv_obj_add_flag(content_, LV_OBJ_FLAG_GESTURE_BUBBLE);

  // « ● relié · HH:MM:SS », à droite des onglets ; seule l'heure change.
  // L'heure a toujours 8 caractères à chasse fixe : « relié » se pose à sa
  // gauche une fois pour toutes.
  clock_ = label(scr, &beacon_mono_14, tui::kText, "00:00:00");
  lv_obj_align(clock_, LV_ALIGN_TOP_RIGHT, -tui::kPad - 8, kTabTop + (kTabHeight - tui::kLine) / 2);
  lv_obj_update_layout(clock_);
  linked_ = tui::line(scr, {{"● ", tui::kNeutral}, {"relié · ", tui::kDim}}, LV_SIZE_CONTENT);
  lv_obj_align_to(linked_, clock_, LV_ALIGN_OUT_LEFT_MID, 0, 0);
  lv_obj_add_flag(linked_, LV_OBJ_FLAG_HIDDEN);  // montré seulement relié (draw_clock)
  lv_label_set_text(clock_, "");

  // Barre d'état, en bas : compteurs à gauche, aide à droite.
  status_ = box(scr);
  lv_obj_set_pos(status_, tui::kPad, kStatusTop);
  lv_obj_set_size(status_, kWidth - 2 * tui::kPad, tui::kLine);
  lv_obj_add_flag(status_, LV_OBJ_FLAG_HIDDEN);

  // Pause : « ‖ EN PAUSE » dans la rangée des onglets, après le dernier
  // (placé par draw_banners), non cliquable : on ouvre encore le détail, le
  // serveur dira non.
  pause_ = box(scr);
  lv_obj_set_size(pause_, 150, kTabHeight);
  lv_obj_set_style_radius(pause_, 8, 0);
  lv_obj_set_style_border_width(pause_, 1, 0);
  lv_obj_set_style_border_color(pause_, tui::kAmber, 0);
  lv_obj_center(label(pause_, &beacon_mono_14_bold, tui::kAmber, "‖ EN PAUSE"));
  lv_obj_add_flag(pause_, LV_OBJ_FLAG_HIDDEN);

  // Message du serveur : bande au-dessus de la barre d'état (qu'elle ne cache
  // pas), deux lignes au plus coupées par « … ».
  message_ = box(scr);
  lv_obj_set_pos(message_, tui::kPad, kStatusTop - 4 - 52);
  lv_obj_set_size(message_, kWidth - 2 * tui::kPad, 52);
  lv_obj_set_style_radius(message_, 8, 0);
  lv_obj_set_style_border_width(message_, 1, 0);
  lv_obj_set_style_border_color(message_, tui::kAmber, 0);
  lv_obj_set_style_bg_opa(message_, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(message_, tui::kBg, 0);
  message_text_ = label(message_, &beacon_mono_14, tui::kAmber, "");
  lv_obj_set_pos(message_text_, 14, 4);
  lv_obj_set_size(message_text_, kWidth - 2 * tui::kPad - 30, 2 * tui::kLine);
  lv_label_set_long_mode(message_text_, LV_LABEL_LONG_DOT);
  lv_obj_add_flag(message_, LV_OBJ_FLAG_HIDDEN);

  // Qui est en cause dans l'alerte : bande de la couleur de sa sorte, à la
  // place du message (au-dessus quand il y en a un), sur toutes les pages,
  // tant que l'alerte n'est pas vue. La toucher ouvre le détail : à l'appui,
  // car le toucher marque aussi l'alerte vue et cache la bande avant le
  // relâcher.
  alert_band_ = box(scr);
  lv_obj_set_size(alert_band_, kWidth - 2 * tui::kPad, 52);
  lv_obj_set_style_radius(alert_band_, 8, 0);
  lv_obj_set_style_border_width(alert_band_, 1, 0);
  lv_obj_set_style_bg_opa(alert_band_, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(alert_band_, tui::kBg, 0);
  lv_obj_add_flag(alert_band_, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_add_event_cb(alert_band_, on_alert, LV_EVENT_PRESSED, this);
  lv_obj_add_flag(alert_band_, LV_OBJ_FLAG_HIDDEN);

  // Détail d'une session, par-dessus la page, sous le plein écran.
  detail_view_ = std::make_unique<DetailView>(lv_layer_top());

  // Économiseur, par-dessus le détail.
  saver_view_ = std::make_unique<SaverView>(lv_layer_top());

  // Bord pulsé de l'alerte (demande ou notification nouvelle, couleur de
  // sa sorte, jusqu'au toucher), par-dessus le détail :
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

  // Plein écran par-dessus tout (démarrage, « Déconnecté », refus) : un cadre
  // centré, refait par full_screen, sur un fond uni opaque qui absorbe les
  // touchers (rien ne change dessous). Opaque : un remplissage au changement
  // d'état, pas le mélange coûteux d'un voile ; et la page, périmée dès la
  // liaison perdue, ne doit pas avoir l'air de montrer des demandes en cours.
  overlay_ = box(lv_layer_top());
  lv_obj_add_flag(overlay_, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_size(overlay_, kWidth, kHeight);
  lv_obj_set_style_bg_color(overlay_, tui::kBg, 0);
  lv_obj_add_flag(overlay_, LV_OBJ_FLAG_HIDDEN);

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
    alert_.touch();  // vu : le bord s'arrête
  }
  if (linked && detail_.is_open() && detail_.holds_request(link.snapshot())) pager_.touch(now_ms);
  size_t before = pager_.index();
  pager_.tick(now_ms);
  if (pager_.index() != before) dirty_ = true;
  watch_alert(link, now_ms);
  draw_alert(link);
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
    // Transcript demandé tant qu'il est montré, pas sous l'économiseur
    // (personne ne regarde : plus aucune requête à l'outil).
    std::string target = saver_on() ? std::string() : detail_.focus_target(link.snapshot());
    if (focus_.sync(link, target) && !target.empty()) detail_view_->requested(now_ms);
    refresh_status(now_ms);
  } else {
    detail_.reset();  // liaison perdue : le geste en cours et son retour sont oubliés
    focus_.sync(link, "");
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
      full_screen(Cover::Disconnected, "✗ Déconnecté", "en attente du serveur Agent Beacon sur le port USB");
      return;
    case Link::State::Refused:
      full_screen(Cover::Refused, "✗ Refusé par le serveur", link.refusal());
      return;
    case Link::State::Linked:
      if (!lv_obj_has_flag(overlay_, LV_OBJ_FLAG_HIDDEN)) {
        overlay_owl_.reset();
        lv_obj_clean(overlay_);
        overlay_key_.clear();
        lv_obj_add_flag(overlay_, LV_OBJ_FLAG_HIDDEN);
      }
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
  full_screen(Cover::Boot, "agent-beacon", h.model + " · firmware " + h.firmware, h.id);
}

// full_screen : un cadre centré par-dessus tout (720 × 200) ; refait
// seulement quand ce qu'il montre change (sinon LVGL redessinerait à chaque
// tour de boucle). Le hibou à gauche : il veille au démarrage et sur le
// refus, il dort gris et immobile sur « Déconnecté ». Démarrage : le modèle
// et la version, l'identifiant, « * en attente du serveur… », sur fond opaque
// (pas encore de page). Déconnecté, refus : cadre rouge, la raison, sur le
// même fond uni (la page derrière est périmée).
void Screen::full_screen(Cover kind, const std::string& title, const std::string& text, const std::string& detail) {
  dirty_ = false;
  std::string key = std::to_string(int(kind)) + '\x1f' + title + '\x1f' + text + '\x1f' + detail;
  if (key == overlay_key_ && !lv_obj_has_flag(overlay_, LV_OBJ_FLAG_HIDDEN)) return;
  overlay_key_ = key;
  overlay_owl_.reset();
  lv_obj_clean(overlay_);
  bool boot = kind == Cover::Boot;
  lv_obj_set_style_bg_opa(overlay_, LV_OPA_COVER, 0);  // fond uni : rien de la page périmée ne reste visible
  lv_obj_remove_flag(overlay_, LV_OBJ_FLAG_HIDDEN);

  constexpr int kW = 720, kH = 200;
  const int x = (kWidth - kW) / 2, y = (kHeight - kH) / 2;
  lv_obj_t* f = tui::frame(overlay_, boot ? "agent-beacon" : "liaison", x, y);
  lv_obj_set_size(f, kW, kH);
  lv_obj_set_style_bg_opa(f, LV_OPA_COVER, 0);  // opaque : la page ne transparaît pas sous le texte
  lv_obj_set_style_bg_color(f, tui::kBg, 0);
  lv_obj_set_style_border_color(f, boot ? tui::kBlue : tui::kRed, 0);
  overlay_owl_ = std::make_unique<Owl>(f, kind == Cover::Disconnected ? OwlMood::Off : OwlMood::Awake, kOwlPixel);
  lv_obj_set_pos(overlay_owl_->obj(), 0, kOwlTop);
  const int inner = kW - 30 - kOwlTextX;
  int ty = 20;
  auto at = [](lv_obj_t* o, int y) { lv_obj_set_pos(o, kOwlTextX, y); };
  if (boot) {
    at(tui::line(f, {{title, tui::kText, true}}, inner), ty);
    at(tui::line(f, {{text, tui::kDim, false, true}}, inner), ty + tui::kLine);
    at(tui::line(f, {{detail, tui::kDim, false, true}}, inner), ty + 2 * tui::kLine);
    at(tui::line(f, {{"* ", palette::kClaude}, {"en attente du serveur… (agent-beacon ouvre ce port tout seul)", tui::kDim, false, true}}, inner),
       ty + 4 * tui::kLine);
    return;
  }
  at(tui::line(f, {{title, tui::kRed, true}}, inner), ty);
  lv_obj_t* body = label(f, &beacon_mono_14, tui::kDim, text);
  lv_obj_set_pos(body, kOwlTextX, ty + 2 * tui::kLine);
  lv_obj_set_size(body, inner, 5 * tui::kLine);
  lv_label_set_long_mode(body, LV_LABEL_LONG_DOT);  // retour à la ligne, coupé par « … » au-delà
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
  // En pause, l'aide cède la place à ce que la pause veut dire.
  lv_obj_t* help = s.paused ? label(status_, &beacon_mono_14, tui::kAmber, "pause : aucune décision acceptée")
                            : label(status_, &beacon_mono_14, tui::kDim, "toucher : détail · glisser : pages");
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
  if (pager_.index() == 0) {
    all_.build(content_, s, [this](const std::string& sid, const std::string& nid) { open(sid, nid); });
    return;
  }
  tool_.build(content_, s, s.tools[pager_.index() - 1], [this](const std::string& sid, const std::string& nid) { open(sid, nid); });
}

// pulse_color : couleur du bord pour la sorte à voir. « Terminé » en vert :
// le gris des listes ne se verrait pas sur le bord.
static lv_color_t pulse_color(const std::string& kind) {
  if (kind == "done") return tui::kAllow;
  return tui::notice_color(kind);
}

// watch_alert : une demande ou une notification jamais vue sur cette liaison
// (pas au premier instantané) fait pulser le bord, dans la couleur de la plus
// urgente, jusqu'à ce qu'on touche l'écran ou qu'elle disparaisse ; tant
// qu'elle est à voir, l'économiseur reste éteint. Le son coupé, c'est ce qui
// avertit.
void Screen::watch_alert(const Link& link, uint64_t now_ms) {
  if (link.state() != Link::State::Linked) {
    alert_.lost();
  } else if (link.revision() != watched_revision_) {
    watched_revision_ = link.revision();
    alert_.seen(link.snapshot());
  }
  std::string kind = alert_.kind();
  if (!kind.empty()) saver_.touch(now_ms);
  if (kind == pulse_kind_) return;
  if (kind.empty()) {
    lv_anim_delete(pulse_, nullptr);
    lv_obj_add_flag(pulse_, LV_OBJ_FLAG_HIDDEN);
  } else {
    for (uint32_t i = 0; i < lv_obj_get_child_count(pulse_); ++i) {
      lv_obj_set_style_bg_color(lv_obj_get_child(pulse_, int32_t(i)), pulse_color(kind), 0);
    }
    if (pulse_kind_.empty()) {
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
  }
  pulse_kind_ = kind;
}

// draw_alert : le bandeau de l'alerte, refait seulement quand ce qu'il dit
// change. Ligne 1 : sorte, titre, depuis, « +N à voir » ; ligne 2 : la
// session.
void Screen::draw_alert(const Link& link) {
  AlertItem it;
  bool on = link.state() == Link::State::Linked && alert_.top(link.snapshot(), it);
  bool message = on && !link.snapshot().message.empty();
  std::string key;
  if (on) {
    key = it.kind + '\n' + it.title + '\n' + it.session + '\n' + it.since_text + '\n' + std::to_string(it.more) + (message ? "\nm" : "");
  }
  if (key == alert_key_) return;
  alert_key_ = key;
  alert_item_ = it;
  if (!on) {
    lv_obj_add_flag(alert_band_, LV_OBJ_FLAG_HIDDEN);
    return;
  }
  lv_obj_clean(alert_band_);
  lv_color_t color = pulse_color(it.kind);
  lv_obj_set_style_border_color(alert_band_, color, 0);
  lv_obj_set_pos(alert_band_, tui::kPad, kStatusTop - 4 - 52 - (message ? 56 : 0));
  int inner = kWidth - 2 * tui::kPad - 28;
  std::vector<tui::Run> first = {{std::string(notice_glyph(it.kind)) + " " + it.title, color, true},
                                 {"  " + it.since_text, tui::kDim, false, true}};
  if (it.more > 0) first.push_back({"  +" + std::to_string(it.more) + " à voir", color});
  lv_obj_set_pos(tui::line(alert_band_, first, inner), 14, 4);
  lv_obj_set_pos(tui::line(alert_band_, {{"  " + it.session, tui::kText, false, true}, {"  toucher : détail", tui::kDim}}, inner), 14,
                 4 + tui::kLine);
  lv_obj_remove_flag(alert_band_, LV_OBJ_FLAG_HIDDEN);
}

void Screen::on_alert(lv_event_t* e) {
  auto* self = static_cast<Screen*>(lv_event_get_user_data(e));
  if (self->alert_item_.session_id.empty() && self->alert_item_.notice_id.empty()) return;
  self->open(self->alert_item_.session_id, self->alert_item_.notice_id);
}

// draw_banners : pause (dans la rangée des onglets) et message du serveur.
void Screen::draw_banners(const Snapshot& s) {
  auto show = [](lv_obj_t* o, bool on) {
    if (on == lv_obj_has_flag(o, LV_OBJ_FLAG_HIDDEN)) {
      if (on) lv_obj_remove_flag(o, LV_OBJ_FLAG_HIDDEN);
      else lv_obj_add_flag(o, LV_OBJ_FLAG_HIDDEN);
    }
  };
  // « ‖ EN PAUSE » juste après le dernier onglet.
  lv_obj_set_pos(pause_, kTabLeft + int(pager_.pages().size()) * (kTabWidth + kTabGap), kTabTop);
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
  bool linked = link.state() == Link::State::Linked;
  if (linked == lv_obj_has_flag(linked_, LV_OBJ_FLAG_HIDDEN)) {
    if (linked) lv_obj_remove_flag(linked_, LV_OBJ_FLAG_HIDDEN);
    else lv_obj_add_flag(linked_, LV_OBJ_FLAG_HIDDEN);
  }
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
