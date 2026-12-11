#include "detail.h"

#include <algorithm>

#include "fonts/fonts.h"
#include "tui.h"
#include "tui_text.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

namespace {

// Objets du cadre en coordonnées d'écran : le cadre a une bordure de 1 px et
// pas de marge.
constexpr int kOriginX = kBoxX + 1;
constexpr int kOriginY = kBoxY + 1;
constexpr int kLeft = 52;                 // marge gauche du texte (écran)
constexpr int kTextW = 920;               // largeur du texte
constexpr int kHeadW = kCloseX - 16 - kLeft;
constexpr int kCommandY = 112;
constexpr int kCommandH = 104;            // deux lignes de 20 px et la description
constexpr int kSessionY = 236;
constexpr int kCountdownY = 404;
constexpr int kBarCells = 100;            // barre du délai : 800 px
constexpr int kDimHeight = 568;           // fond du détail : tout sauf la barre d'état (y 572)
// Transcript (S36), sous la session (titre 112, méta 133, via 154) : une
// rangée d'onglets, puis la page choisie, toute la largeur.
constexpr int kPromptY = 178;             // raison quand le détail n'est pas disponible
constexpr int kTabsY = 172;               // onglets « fil », « tâches · 3/7 »…
constexpr int kTabH = 34;
constexpr int kTabPad = 12;
constexpr int kTabGap = 10;
constexpr int kPageY = 220;               // première rangée d'une page
constexpr int kPageRows = 11;             // jusqu'à 451 (Acquitter en 464)
constexpr int kSaidY = kPageY + (kPageRows - 1) * tui::kLine;  // dernière phrase, en bas de la page « fil »
constexpr int kTimeW = 84;                // durée ou +/- à droite d'une rangée (10 caractères)
constexpr uint64_t kFocusWaitMs = 3000;  // focus demandé sans réponse : « chargement… » ce temps-là
constexpr int kHintX = kAllowX + kButtonW + 12;
constexpr int kHintW = kDenyX - 12 - kHintX;

void add(std::string& d, const std::string& v) {
  d += v;
  d += '\x1f';
}

// ascii_minus : « − » (U+2212, que la police à chasse fixe n'a pas) en « - ».
std::string ascii_minus(std::string s) {
  const std::string minus = "\xE2\x88\x92";
  for (size_t i = s.find(minus); i != std::string::npos; i = s.find(minus, i + 1)) s.replace(i, minus.size(), "-");
  return s;
}

// place : pose obj en (x, y) d'écran dans le cadre.
void place(lv_obj_t* obj, int x, int y) { lv_obj_set_pos(obj, x - kOriginX, y - kOriginY); }

// tapped : un vrai appui sur le bouton : ni glissement, ni doigt relâché
// ailleurs (LVGL envoie CLICKED au relâcher où qu'il soit, l'objet appuyé
// restant verrouillé). Jamais de décision sur un glissement qui part d'un
// bouton.
bool tapped(lv_event_t* e) {
  lv_indev_t* indev = lv_indev_active();
  if (!indev) return false;
  if (lv_indev_get_gesture_dir(indev) != LV_DIR_NONE) return false;
  lv_point_t p;
  lv_indev_get_point(indev, &p);
  lv_area_t a;
  lv_obj_get_coords(static_cast<lv_obj_t*>(lv_event_get_current_target(e)), &a);
  return p.x >= a.x1 && p.x <= a.x2 && p.y >= a.y1 && p.y <= a.y2;
}

}  // namespace

DetailView::DetailView(lv_obj_t* layer) {
  // Fond opaque (pas de voile semi-transparent : le mélange plein écran coûte
  // cher en PSRAM) sur tout l'écran sauf la barre d'état : le résultat d'un
  // geste précédent y reste visible même détail ouvert. Un toucher hors du
  // cadre ferme.
  dim_ = box(layer);
  lv_obj_set_size(dim_, LV_PCT(100), kDimHeight);
  lv_obj_set_style_bg_color(dim_, tui::kBg, 0);
  lv_obj_set_style_bg_opa(dim_, LV_OPA_COVER, 0);
  lv_obj_add_flag(dim_, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_add_event_cb(dim_, on_dim, LV_EVENT_CLICKED, this);
  lv_obj_add_flag(dim_, LV_OBJ_FLAG_HIDDEN);
}

void DetailView::hide() {
  if (!lv_obj_has_flag(dim_, LV_OBJ_FLAG_HIDDEN)) lv_obj_add_flag(dim_, LV_OBJ_FLAG_HIDDEN);
  digest_.clear();
}

void DetailView::show(DetailState& state, Link& link, uint64_t now_ms) {
  state_ = &state;
  link_ = &link;
  now_ = now_ms;
  DetailState::View v;
  if (!state.resolve(link.snapshot(), v)) {
    hide();
    return;
  }
  const Snapshot& s = link.snapshot();
  std::string d;
  if (v.session) {
    for (const auto* x : {&v.session->id, &v.session->label, &v.session->title, &v.session->name, &v.session->project,
                          &v.session->branch, &v.session->model, &v.session->context, &v.session->via,
                          &v.session->state, &v.session->state_label, &v.session->duration}) {
      add(d, *x);
    }
  }
  if (v.request) {
    for (const auto* x : {&v.request->id, &v.request->kind, &v.request->title, &v.request->text, &v.request->description,
                          &v.request->label, &v.request->session, &v.request->since_text}) {
      add(d, *x);
    }
    for (const auto& a : v.request->answers) add(d, a);
  }
  if (v.notice) {
    for (const auto* x : {&v.notice->id, &v.notice->kind, &v.notice->title, &v.notice->session, &v.notice->label,
                          &v.notice->since_text}) {
      add(d, *x);
    }
  }
  // Le détail de la session (champ focus), sans les secondes qui courent
  // (avancées sur place par update).
  // Le détail n'entre dans l'empreinte que s'il est montré (pas sous la boîte d'une
  // demande) : sinon la boîte serait redessinée pour rien.
  bool shown = s.has_focus && !v.request;
  add(d, shown ? "focus:" + s.focus.session_id : "");
  if (shown) {
    const Focus& f = s.focus;
    for (const auto* x : {&f.reason, &f.mode, &f.prompt, &f.said, &f.tasks_progress}) add(d, *x);
    add(d, f.available ? "1" : "0");
    add(d, f.mode_alert ? "1" : "0");
    for (const auto& a : f.actions) {
      add(d, a.tool + "(" + a.arg + ")" + a.status + a.duration + (a.since_s >= 0 ? "~" : ""));
    }
    for (const auto& t : f.tasks) add(d, t.status + t.text);
    add(d, std::to_string(f.tasks_more));
    for (const auto& a : f.agents) add(d, a.description + a.kind);
    add(d, std::to_string(f.files_count));
    for (const auto& x : f.files) add(d, x.path + x.change);
  }
  waiting_ = v.session && !s.has_focus && requested_at_ != 0 && now_ms - requested_at_ < kFocusWaitMs;
  add(d, waiting_ ? "wait" : "");
  std::string session_id = v.session ? v.session->id : "";
  if (session_id != page_session_) {
    page_session_ = session_id;
    page_ = "fil";  // une autre session : retour au fil
  }
  add(d, page_);
  add(d, s.paused ? "pause" : "");
  add(d, state.busy() ? "busy" : "");
  add(d, v.request && state.decided(*v.request) ? "decided" : "");
  if (d != digest_ || lv_obj_has_flag(dim_, LV_OBJ_FLAG_HIDDEN)) {
    digest_ = d;
    build(v, s, state.busy());
    lv_obj_remove_flag(dim_, LV_OBJ_FLAG_HIDDEN);
  }
  update(v);
}

// update : compte à rebours, barre et raison, sans redessiner.
void DetailView::update(const DetailState::View& v) {
  if (countdown_ && v.request) {
    int64_t left = link_->countdown(v.request->remaining_s, now_);
    std::string text = (v.request->kind == "permission" ? "rendue à l'outil sans décision dans " : "rendue à l'outil dans ") + clock_text(left);
    if (text != lv_label_get_text(countdown_)) lv_label_set_text(countdown_, text.c_str());
    if (bar_ && total_s_ > 0) {
      std::string bar = text_bar(left * 100 / total_s_, kBarCells);
      if (bar != lv_label_get_text(bar_)) lv_label_set_text(bar_, bar.c_str());
    }
  }
  // since_s relu dans l'instantané courant : count_up compte depuis sa
  // réception (le dessin peut dater d'un instantané plus ancien).
  const Snapshot& s = link_->snapshot();
  for (const auto& r : running_) {
    if (!s.has_focus) break;
    int64_t since = -1;
    if (r.agent && r.index < s.focus.agents.size()) since = s.focus.agents[r.index].since_s;
    if (!r.agent && r.index < s.focus.actions.size()) since = s.focus.actions[r.index].since_s;
    if (since < 0) continue;
    std::string text = clock_text(link_->count_up(since, now_));
    if (text != lv_label_get_text(r.label)) lv_label_set_text(r.label, text.c_str());
  }
  if (feedback_) {
    std::string reason = state_->feedback(now_, subject_);
    const std::string& text = reason.empty() ? hint_ : reason;
    if (text != lv_label_get_text(feedback_)) lv_label_set_text(feedback_, text.c_str());
    lv_obj_set_style_text_color(feedback_, reason.empty() ? tui::kDim : tui::kRed, 0);
  }
}

// button : « ❯ 1. Autoriser », bordure de la couleur du choix ; grisé et
// inactif sans enabled.
lv_obj_t* DetailView::button(const std::string& number, const std::string& text, lv_color_t color, int x, lv_event_cb_t cb,
                             bool enabled) {
  lv_obj_t* b = box(panel_);
  place(b, x, kButtonY);
  lv_obj_set_size(b, kButtonW, kButtonH);
  lv_obj_set_style_radius(b, 8, 0);
  lv_obj_set_style_border_width(b, 1, 0);
  lv_obj_set_style_border_color(b, color, 0);
  lv_obj_t* l = tui::line(b, {{number, color, true}, {text, tui::kText}}, LV_SIZE_CONTENT);
  lv_obj_align(l, LV_ALIGN_LEFT_MID, 18, 0);
  if (enabled) {
    lv_obj_add_flag(b, LV_OBJ_FLAG_CLICKABLE);
    lv_obj_add_event_cb(b, cb, LV_EVENT_CLICKED, this);
  } else {
    lv_obj_set_style_opa(b, LV_OPA_40, 0);
  }
  return b;
}

void DetailView::build(const DetailState::View& v, const Snapshot& s, bool busy) {
  bool decided = v.request && state_->decided(*v.request);
  if (panel_) lv_obj_delete(panel_);
  countdown_ = bar_ = feedback_ = nullptr;
  running_.clear();
  hint_.clear();
  total_s_ = 0;
  subject_ = v.request ? v.request->id : (v.notice ? v.notice->id : "");

  const Request* r = v.request;
  const Notification* n = !r ? v.notice : nullptr;
  lv_color_t accent = r ? tui::notice_color(r->kind) : n ? tui::notice_color(n->kind) : tui::kBlue;

  panel_ = box(dim_);
  lv_obj_add_flag(panel_, LV_OBJ_FLAG_CLICKABLE);  // un toucher dans le cadre ne ferme pas
  // Glisser : page du transcript. Sans chaîne de défilement, LVGL ne remonte
  // pas jusqu'à lv_layer_top (défilant) et le geste arrive au cadre.
  lv_obj_remove_flag(panel_, LV_OBJ_FLAG_SCROLL_CHAIN);
  lv_obj_remove_flag(panel_, LV_OBJ_FLAG_GESTURE_BUBBLE);  // le geste s'arrête au cadre
  lv_obj_add_event_cb(panel_, on_gesture, LV_EVENT_GESTURE, this);
  lv_obj_set_pos(panel_, kBoxX, kBoxY);
  lv_obj_set_size(panel_, kBoxW, kBoxH);
  lv_obj_set_style_radius(panel_, 10, 0);
  lv_obj_set_style_border_width(panel_, 1, 0);
  lv_obj_set_style_border_color(panel_, tui::kBlue, 0);

  // « esc » en haut à droite.
  lv_obj_t* close = box(panel_);
  place(close, kCloseX, kCloseY);
  lv_obj_set_size(close, kCloseSize, kCloseSize);
  lv_obj_set_style_radius(close, 8, 0);
  lv_obj_set_style_border_width(close, 1, 0);
  lv_obj_set_style_border_color(close, tui::kFrame, 0);
  lv_obj_add_flag(close, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_add_event_cb(close, on_close, LV_EVENT_CLICKED, this);
  lv_obj_center(label(close, &beacon_mono_14, tui::kDim, "esc"));

  // En tête : la demande (ou la notification, ou l'état de la session), son
  // origine, depuis quand.
  std::vector<tui::Run> head;
  if (r) {
    head = {{r->title, accent, true}, {"  · " + join({r->label, r->since_text}), tui::kDim, false, true}};
  } else if (n) {
    head = {{std::string(notice_glyph(n->kind)) + " " + n->title, accent, true},
            {"  · " + join({n->label, n->since_text}), tui::kDim, false, true}};
  } else if (v.session) {
    head = {{std::string(state_glyph(v.session->state)) + " " + v.session->state_label, tui::kText, true},
            {"  · " + v.session->label, tui::kDim, false, true}};
  }
  // Mode de permission de la session (transcript) : avant l'origine, en ambre
  // quand l'outil ne demande plus rien.
  if (!r && v.session && !head.empty() && s.has_focus && s.focus.session_id == v.session->id && s.focus.available &&
      !s.focus.mode.empty()) {
    head.insert(head.end() - 1, {"  · mode " + s.focus.mode, s.focus.mode_alert ? tui::kAmber : tui::kDim});
  }
  if (!head.empty()) place(tui::line(panel_, head, kHeadW), kLeft, 66);

  // La commande en grand (deux lignes au plus), puis sa description.
  if (r) {
    lv_obj_t* cmd = box(panel_);
    place(cmd, kLeft - 12, kCommandY);
    lv_obj_set_size(cmd, kTextW + 24, kCommandH);
    lv_obj_set_style_radius(cmd, 6, 0);
    lv_obj_set_style_bg_opa(cmd, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(cmd, lv_color_hex(0x161616), 0);
    lv_obj_t* text = label(cmd, &beacon_font_20, tui::kText, r->text);
    lv_obj_set_pos(text, 12, 10);
    lv_obj_set_size(text, kTextW, 56);
    lv_label_set_long_mode(text, LV_LABEL_LONG_DOT);
    if (!r->description.empty()) lv_obj_set_pos(tui::line(cmd, {{r->description, tui::kDim, false, true}}, kTextW), 12, 72);
  }

  // La session.
  int sy = r ? kSessionY : 112;
  if (v.session) {
    const Session& x = *v.session;
    place(tui::line(panel_, {{session_title(x), tui::kText, true, true}}, kTextW), kLeft, sy);
    std::string since = x.duration.empty() ? "" : "depuis " + x.duration;
    place(tui::line(panel_, {{join({x.project, x.branch, x.model, x.context, since}), tui::kDim, false, true}}, kTextW), kLeft,
          sy + tui::kLine);
    if (!x.via.empty()) place(tui::line(panel_, {{x.via, palette::provider_color(x.provider)}}, kTextW), kLeft, sy + 2 * tui::kLine);
  } else if (n) {
    place(tui::line(panel_, {{n->session, tui::kText, true, true}}, kTextW), kLeft, sy);
  }

  if (r) {
    bool allow = r->offers(kAllowOnce), deny = r->offers(kDeny);
    if (r->remaining_s >= 0) {
      lv_obj_t* row = tui::line(panel_, {{allow || deny ? "Autoriser ?  " : "", tui::kDim}}, LV_SIZE_CONTENT);
      place(row, kLeft, kCountdownY);
      countdown_ = label(panel_, &beacon_mono_14, accent, "");
      place(countdown_, kLeft + int(lv_obj_get_style_width(row, LV_PART_MAIN)), kCountdownY);
      bar_ = label(panel_, &beacon_mono_14, accent, "");
      place(bar_, kLeft, kCountdownY + tui::kLine);
      total_s_ = (r->since_s > 0 ? r->since_s : 0) + r->remaining_s;
    }
    // En pause, les boutons sont grisés mais restent actifs : le serveur dit
    // pourquoi il refuse. Pendant l'attente d'un autre geste, ou une fois
    // décidée, ils sont inactifs.
    bool active = !busy && !decided;
    if (allow) button("❯ 1.", " Autoriser", s.paused ? tui::kDim : tui::kAllow, kAllowX, on_allow, active);
    if (deny) button("  2.", " Refuser", s.paused ? tui::kDim : tui::kRed, kDenyX, on_deny, active);
    if (!allow && !deny) {
      hint_ = r->kind == "question" ? "Réponse dans l'outil." : "Décision dans l'outil.";
    } else if (busy) {
      hint_ = "Décision précédente en cours.";
    } else if (s.paused) {
      hint_ = "En pause : le serveur refusera.";
    }
  } else {
    // Sans demande : le transcript de la session (champ focus, S36) ; focus
    // d'une autre session ou pas encore reçu : « chargement… » ; pas de focus
    // du tout (serveur ancien, rubrique non cochée) : comme avant.
    bool ended = n && (n->kind == "done" || n->kind == "failed");
    if (v.session && s.has_focus && s.focus.session_id == v.session->id) {
      transcript(s.focus);
    } else if (v.session && (s.has_focus || waiting_)) {
      place(tui::line(panel_, {{"* chargement…", tui::kDim}}, kTextW), kLeft, kPromptY);
    } else if (!ended) {
      place(tui::line(panel_, {{"Rien en attente pour cette session.", tui::kDim}}, kTextW), kLeft, 300);
    }
    if (ended) {
      button("", "Acquitter", tui::kNeutral, kAckX, on_ack, !busy);
      if (busy) hint_ = "Décision précédente en cours.";
    }
  }

  // Rangée des boutons : raison d'un geste qui n'est pas parti, sinon indice.
  feedback_ = label(panel_, &beacon_mono_14, tui::kDim, "");
  place(feedback_, kHintX, kButtonY + 14);
  lv_obj_set_width(feedback_, kHintW);
  lv_label_set_long_mode(feedback_, LV_LABEL_LONG_WRAP);
  lv_obj_set_style_text_align(feedback_, LV_TEXT_ALIGN_CENTER, 0);
}

// pages : les pages du transcript qui ont du contenu, « fil » d'abord.
std::vector<std::string> DetailView::pages(const Focus& f) {
  std::vector<std::string> out = {"fil"};
  if (f.tasks_listed && !f.tasks.empty()) out.push_back("taches");
  if (!f.agents.empty()) out.push_back("agents");
  if (f.files_count > 0) out.push_back("fichiers");
  return out;
}

// transcript : une rangée d'onglets (une page par bloc qui a du contenu),
// puis la page choisie, toute la largeur : « fil » (prompt, actions,
// dernière phrase), « tâches », « sous-agents », « fichiers ». On change de
// page en touchant un onglet ou en glissant. available faux : la raison seule.
void DetailView::transcript(const Focus& f) {
  if (!f.available) {
    place(tui::line(panel_, {{"* " + f.reason, tui::kDim, false, true}}, kTextW), kLeft, kPromptY);
    return;
  }
  tab_keys_ = pages(f);
  if (std::find(tab_keys_.begin(), tab_keys_.end(), page_) == tab_keys_.end()) page_ = "fil";

  // Onglets.
  int x = kLeft;
  for (size_t i = 0; i < tab_keys_.size(); ++i) {
    const std::string& k = tab_keys_[i];
    std::string text = k == "fil"      ? "fil"
                       : k == "taches" ? (f.tasks_progress.empty() ? "tâches" : "tâches · " + f.tasks_progress)
                       : k == "agents" ? "sous-agents · " + std::to_string(f.agents.size())
                                       : "fichiers · " + std::to_string(f.files_count);
    bool on = k == page_;
    lv_obj_t* tab = box(panel_);
    int w = int(tui::chars(text)) * int(lv_font_get_glyph_width(&beacon_mono_14, 'M', 0)) + 2 * kTabPad;
    place(tab, x, kTabsY);
    lv_obj_set_size(tab, w, kTabH);
    lv_obj_set_style_radius(tab, 6, 0);
    lv_obj_set_style_border_width(tab, 1, 0);
    lv_obj_set_style_border_color(tab, on ? tui::kBlue : tui::kFrame, 0);
    lv_obj_t* l = tui::line(tab, {{text, on ? tui::kText : tui::kDim, on}}, LV_SIZE_CONTENT);
    lv_obj_align(l, LV_ALIGN_LEFT_MID, kTabPad, 0);
    lv_obj_add_flag(tab, LV_OBJ_FLAG_CLICKABLE);
    lv_obj_set_user_data(tab, reinterpret_cast<void*>(static_cast<intptr_t>(i)));
    lv_obj_add_event_cb(tab, on_tab, LV_EVENT_CLICKED, this);
    x += w + kTabGap;
  }

  // right : texte à droite d'une rangée (durée, +/-), gardé pour update s'il court.
  auto right = [&](int y, const std::string& text, int64_t since_s, bool agent = false, size_t index = 0) {
    lv_obj_t* t = label(panel_, &beacon_mono_14, tui::kDim, since_s >= 0 ? clock_text(since_s) : ascii_minus(text));
    place(t, kLeft + kTextW - kTimeW, y);
    lv_obj_set_width(t, kTimeW);
    lv_label_set_long_mode(t, LV_LABEL_LONG_CLIP);
    lv_obj_set_style_text_align(t, LV_TEXT_ALIGN_RIGHT, 0);
    if (since_s >= 0) running_.push_back({t, agent, index});
  };
  constexpr int kRowW = kTextW - kTimeW - 8;
  int y = kPageY;

  if (page_ == "fil") {
    if (f.prompt.empty() && f.actions.empty() && f.said.empty()) {
      place(tui::line(panel_, {{"Rien à montrer pour l'instant.", tui::kDim}}, kTextW), kLeft, y);
    }
    if (!f.prompt.empty()) {
      lv_obj_t* p = label(panel_, &beacon_mono_14, tui::kText, "❯ " + f.prompt);
      place(p, kLeft, y);
      lv_obj_set_size(p, kTextW, 2 * tui::kLine);
      lv_label_set_long_mode(p, LV_LABEL_LONG_DOT);
      y += 2 * tui::kLine + 6;
    }
    size_t room = size_t((kSaidY - y) / tui::kLine);
    size_t first = f.actions.size() > room ? f.actions.size() - room : 0;
    for (size_t i = first; i < f.actions.size(); ++i, y += tui::kLine) {
      const FocusAction& a = f.actions[i];
      std::string mark = a.status == "ok" ? "✓ " : a.status == "error" ? "✗ " : a.status == "unknown" ? "? " : "● ";
      lv_color_t color = a.status == "ok" ? tui::kAllow : a.status == "error" ? tui::kRed : a.status == "unknown" ? tui::kDim : tui::kAmber;
      std::string call = a.arg.empty() ? a.tool : a.tool + "(" + a.arg + ")";
      place(tui::line(panel_, {{mark, color}, {call, tui::kText, false, true}}, kRowW), kLeft, y);
      right(y, a.status == "unknown" ? "inachevée" : a.duration, a.status == "running" ? a.since_s : -1, false, i);
    }
    if (!f.said.empty()) place(tui::line(panel_, {{"● ", tui::kText}, {f.said, tui::kText, false, true}}, kTextW), kLeft, kSaidY);
  } else if (page_ == "taches") {
    size_t rows = size_t(kPageRows);
    size_t shown = std::min(f.tasks.size(), rows);
    int64_t more = f.tasks_more + int64_t(f.tasks.size() - shown);
    if (more > 0 && shown == rows) {
      --shown;  // la dernière rangée dit « +N »
      ++more;
    }
    for (size_t i = 0; i < shown; ++i, y += tui::kLine) {
      const FocusTask& t = f.tasks[i];
      bool done = t.status == "done", active = t.status == "active";
      place(tui::line(panel_, {{done ? "✓ " : active ? "● " : "○ ", done ? tui::kAllow : active ? tui::kAmber : tui::kDim},
                               {t.text, done ? tui::kDim : tui::kText, false, true}},
                      kTextW),
            kLeft, y);
    }
    if (more > 0) place(tui::line(panel_, {{"+" + std::to_string(more), tui::kDim}}, kTextW), kLeft, y);
  } else if (page_ == "agents") {
    for (size_t i = 0; i < f.agents.size() && i < size_t(kPageRows); ++i, y += tui::kLine) {
      const FocusAgent& a = f.agents[i];
      std::string text = a.kind.empty() ? a.description : a.description + " · " + a.kind;
      place(tui::line(panel_, {{"● ", tui::kAmber}, {text, tui::kText, false, true}}, kRowW), kLeft, y);
      right(y, "", a.since_s, true, i);
    }
  } else {
    size_t rows = size_t(kPageRows);
    size_t shown = std::min(f.files.size(), rows);
    int64_t more = f.files_count - int64_t(shown);
    if (more > 0 && shown == rows) {
      --shown;
      ++more;
    }
    for (size_t i = 0; i < shown; ++i, y += tui::kLine) {
      const FocusFile& x2 = f.files[i];
      place(tui::line(panel_, {{x2.path, tui::kText, false, true}}, kRowW), kLeft, y);
      right(y, x2.change, -1);
    }
    if (more > 0) place(tui::line(panel_, {{"+" + std::to_string(more), tui::kDim}}, kTextW), kLeft, y);
  }
}

// go : affiche la page de rang i (onglet touché ou glissement) ; le détail
// est redessiné au tour suivant.
void DetailView::go(int i) {
  if (i < 0 || i >= int(tab_keys_.size()) || tab_keys_[size_t(i)] == page_) return;
  page_ = tab_keys_[size_t(i)];
  digest_.clear();
}

void DetailView::on_tab(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (!tapped(e)) return;
  auto* tab = static_cast<lv_obj_t*>(lv_event_get_current_target(e));
  self->go(int(reinterpret_cast<intptr_t>(lv_obj_get_user_data(tab))));
}

// on_gesture : glisser vers la gauche montre la page suivante, vers la
// droite la précédente, sans boucler.
void DetailView::on_gesture(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  lv_indev_t* indev = lv_indev_active();
  if (!indev || self->tab_keys_.empty()) return;
  lv_dir_t dir = lv_indev_get_gesture_dir(indev);
  auto it = std::find(self->tab_keys_.begin(), self->tab_keys_.end(), self->page_);
  int i = it == self->tab_keys_.end() ? 0 : int(it - self->tab_keys_.begin());
  if (dir == LV_DIR_LEFT) self->go(i + 1);
  if (dir == LV_DIR_RIGHT) self->go(i - 1);
}

// sent : un geste parti ferme le détail (le résultat va dans la barre
// d'état) ; sinon le détail reste, avec sa raison.
void DetailView::sent(Link::Gesture g) {
  if (g != Link::Gesture::Sent || !state_) return;
  state_->close();
  hide();
}

void DetailView::on_dim(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (lv_event_get_target(e) != self->dim_ || !self->state_) return;  // pas un toucher dans le cadre
  self->state_->close();
  self->hide();
}

void DetailView::on_close(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (!self->state_) return;
  self->state_->close();
  self->hide();
}

void DetailView::on_allow(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (self->state_ && self->link_ && tapped(e)) self->sent(self->state_->decide(*self->link_, kAllowOnce, self->now_, self->subject_));
}

void DetailView::on_deny(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (self->state_ && self->link_ && tapped(e)) self->sent(self->state_->decide(*self->link_, kDeny, self->now_, self->subject_));
}

void DetailView::on_ack(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (self->state_ && self->link_ && tapped(e)) self->sent(self->state_->dismiss(*self->link_, self->now_, self->subject_));
}

}  // namespace beacon::crowpanel
