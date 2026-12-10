#include "detail.h"

#include "fonts/fonts.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

namespace {

constexpr int kInner = kPanelW - 2 * kPanelPad;  // 852
constexpr int kCommandH = 112;                   // 4 lignes en 20 px

lv_color_t kind_color(const std::string& kind) {
  if (kind == "permission") return palette::kAmber;
  if (kind == "question") return palette::kBlue;
  if (kind == "failed") return palette::kRed;
  if (kind == "done") return palette::kGreen;
  return palette::kMuted;
}

void add(std::string& d, const std::string& v) {
  d += v;
  d += '\x1f';
}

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
  dim_ = box(layer);
  lv_obj_set_size(dim_, LV_PCT(100), LV_PCT(100));
  lv_obj_set_style_bg_color(dim_, lv_color_black(), 0);
  lv_obj_set_style_bg_opa(dim_, LV_OPA_60, 0);
  lv_obj_add_flag(dim_, LV_OBJ_FLAG_CLICKABLE);  // toucher hors du panneau : fermer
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
                          &v.request->label, &v.request->session}) {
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

// update : compte à rebours, barre et texte de retour, sans redessiner.
void DetailView::update(const DetailState::View& v) {
  if (countdown_ && v.request) {
    int64_t left = link_->countdown(v.request->remaining_s, now_);
    std::string text = (v.request->kind == "permission" ? "Rendue à l'outil sans décision dans " : "Rendue à l'outil dans ") + clock_text(left);
    if (text != lv_label_get_text(countdown_)) lv_label_set_text(countdown_, text.c_str());
    if (bar_ && total_s_ > 0) lv_bar_set_value(bar_, int32_t(left * 1000 / total_s_), LV_ANIM_OFF);
  }
  if (feedback_) {
    std::string text = state_->feedback(now_, subject_);
    if (text != lv_label_get_text(feedback_)) lv_label_set_text(feedback_, text.c_str());
    if (hint_) {
      bool quiet = text.empty();
      if (quiet == lv_obj_has_flag(hint_, LV_OBJ_FLAG_HIDDEN)) {
        if (quiet) lv_obj_remove_flag(hint_, LV_OBJ_FLAG_HIDDEN);
        else lv_obj_add_flag(hint_, LV_OBJ_FLAG_HIDDEN);
      }
    }
  }
}

lv_obj_t* DetailView::button(const char* text, lv_color_t color, int x, lv_event_cb_t cb, bool enabled) {
  lv_obj_t* b = box(panel_);
  lv_obj_set_pos(b, x - kPanelX - kPanelPad, kButtonY - kPanelY - kPanelPad);
  lv_obj_set_size(b, kButtonW, kButtonH);
  lv_obj_set_style_radius(b, 12, 0);
  lv_obj_set_style_bg_opa(b, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(b, color, 0);
  lv_obj_t* l = label(b, &beacon_font_24, palette::kText, text);
  lv_obj_center(l);
  if (enabled) {
    lv_obj_add_flag(b, LV_OBJ_FLAG_CLICKABLE);
    lv_obj_add_event_cb(b, cb, LV_EVENT_CLICKED, this);
  } else {
    lv_obj_set_style_opa(b, LV_OPA_40, 0);
  }
  return b;
}

void DetailView::build(const DetailState::View& v, const Snapshot& s, bool busy) {
  if (v.request && state_->decided(*v.request)) busy = true;  // décidée : boutons grisés
  if (panel_) lv_obj_delete(panel_);
  countdown_ = bar_ = feedback_ = hint_ = nullptr;
  total_s_ = 0;
  subject_ = v.request ? v.request->id : (v.notice ? v.notice->id : "");

  panel_ = box(dim_);
  lv_obj_add_flag(panel_, LV_OBJ_FLAG_CLICKABLE);  // un toucher dans le panneau ne ferme pas
  lv_obj_set_pos(panel_, kPanelX, kPanelY);
  lv_obj_set_size(panel_, kPanelW, kPanelH);
  lv_obj_set_style_radius(panel_, 14, 0);
  lv_obj_set_style_bg_opa(panel_, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(panel_, palette::kPanel, 0);
  lv_obj_set_style_border_width(panel_, 2, 0);
  lv_obj_set_style_border_color(panel_, lv_color_hex(0x2A3242), 0);
  lv_obj_set_style_pad_all(panel_, kPanelPad, 0);

  lv_obj_t* close = box(panel_);
  lv_obj_set_pos(close, kCloseX - kPanelX - kPanelPad, kCloseY - kPanelY - kPanelPad);
  lv_obj_set_size(close, kCloseSize, kCloseSize);
  lv_obj_set_style_radius(close, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_bg_opa(close, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(close, palette::kRow, 0);
  lv_obj_add_flag(close, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_add_event_cb(close, on_close, LV_EVENT_CLICKED, this);
  lv_obj_center(label(close, &beacon_font_24, palette::kText, LV_SYMBOL_CLOSE));

  // La session (ou, pour une fin dont la session n'est plus suivie, la
  // notification).
  int y = 0;
  const int head_w = kInner - kCloseSize - 16;
  if (v.session) {
    const Session& x = *v.session;
    std::string state = x.state_label;
    if (x.state == "waiting") state = std::string(LV_SYMBOL_BELL " ") + state;
    if (x.state == "running") state = "• " + state;
    lv_obj_t* head = label(panel_, &beacon_font_16, state_color(x.state), join({state, x.label}), head_w);
    lv_obj_set_pos(head, 0, y);
    lv_obj_t* title = label(panel_, &beacon_font_28, palette::kText, session_title(x), head_w);
    lv_obj_set_pos(title, 0, y + 26);
    lv_obj_t* where = label(panel_, &beacon_font_20, palette::kMuted, join({x.project, x.branch}), kInner);
    lv_obj_set_pos(where, 0, y + 66);
    lv_obj_t* model = label(panel_, &beacon_font_20, palette::kMuted, join({x.model, x.context, x.via}), kInner);
    lv_obj_set_pos(model, 0, y + 94);
    if (!x.duration.empty()) {
      lv_obj_t* dur = label(panel_, &beacon_font_20, palette::kMuted, "Depuis " + x.duration, kInner);
      lv_obj_set_pos(dur, 0, y + 122);
    }
  } else if (v.notice) {
    lv_obj_t* head = label(panel_, &beacon_font_16, palette::kMuted, v.notice->label, head_w);
    lv_obj_set_pos(head, 0, y);
    lv_obj_t* title = label(panel_, &beacon_font_28, palette::kText, v.notice->session, head_w);
    lv_obj_set_pos(title, 0, y + 26);
  }

  lv_obj_t* line = box(panel_);
  lv_obj_set_pos(line, 0, 156);
  lv_obj_set_size(line, kInner, 1);
  lv_obj_set_style_bg_opa(line, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(line, lv_color_hex(0x2A3242), 0);

  // Rangée des boutons : retour (au centre, entre les boutons) et indice.
  const int row_y = kButtonY - kPanelY - kPanelPad;
  auto row_text = [&](const lv_font_t* font, lv_color_t color) {
    lv_obj_t* l = label(panel_, font, color, "");
    lv_obj_set_width(l, kDenyX - kAllowX - kButtonW - 24);
    lv_label_set_long_mode(l, LV_LABEL_LONG_WRAP);
    lv_obj_set_style_text_align(l, LV_TEXT_ALIGN_CENTER, 0);
    lv_obj_set_pos(l, kButtonW + 12, row_y + 8);
    return l;
  };

  const Request* r = v.request;
  if (r) {
    lv_obj_t* kind = label(panel_, &beacon_font_24, kind_color(r->kind), r->title, kInner - 200);
    lv_obj_set_pos(kind, 0, 170);
    lv_obj_t* since = label(panel_, &beacon_font_16, palette::kMuted, r->since_text);
    lv_obj_align(since, LV_ALIGN_TOP_RIGHT, 0, 176);
    if (!r->description.empty()) {
      lv_obj_t* desc = label(panel_, &beacon_font_16, palette::kMuted, r->description, kInner);
      lv_obj_set_pos(desc, 0, 204);
    }
    lv_obj_t* cmd = box(panel_);
    lv_obj_set_pos(cmd, 0, 228);
    lv_obj_set_size(cmd, kInner, kCommandH);
    lv_obj_set_style_radius(cmd, 8, 0);
    lv_obj_set_style_bg_opa(cmd, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(cmd, palette::kRow, 0);
    lv_obj_set_style_pad_all(cmd, 8, 0);
    lv_obj_t* text = label(cmd, &beacon_font_20, palette::kText, r->text);
    lv_obj_set_size(text, kInner - 16, kCommandH - 16);
    lv_label_set_long_mode(text, LV_LABEL_LONG_DOT);

    if (r->remaining_s >= 0) {
      countdown_ = label(panel_, &beacon_font_16, palette::kMuted, "");
      lv_obj_set_pos(countdown_, 0, 352);
      bar_ = lv_bar_create(panel_);
      lv_obj_remove_flag(bar_, LV_OBJ_FLAG_CLICKABLE);
      lv_obj_set_pos(bar_, 0, 378);
      lv_obj_set_size(bar_, kInner, 8);
      lv_bar_set_range(bar_, 0, 1000);
      lv_obj_set_style_bg_color(bar_, lv_color_hex(0x2A3242), 0);
      lv_obj_set_style_bg_color(bar_, kind_color(r->kind), LV_PART_INDICATOR);
      total_s_ = (r->since_s > 0 ? r->since_s : 0) + r->remaining_s;
    }

    bool allow = r->offers(kAllowOnce), deny = r->offers(kDeny);
    // En pause, les boutons sont grisés mais restent actifs : le serveur dit
    // pourquoi il refuse.
    lv_color_t green = s.paused ? palette::kInactive : palette::kGreen;
    lv_color_t red = s.paused ? palette::kInactive : palette::kRed;
    if (allow) button("Autoriser", green, kAllowX, on_allow, !busy);
    if (deny) button("Refuser", red, kDenyX, on_deny, !busy);
    hint_ = row_text(&beacon_font_16, palette::kMuted);
    if (!allow && !deny) {
      lv_label_set_text(hint_, r->kind == "question" ? "Réponse dans l'outil." : "Décision dans l'outil.");
    } else if (s.paused) {
      lv_label_set_text(hint_, "En pause : le serveur refusera.");
    }
  } else if (v.notice && (v.notice->kind == "done" || v.notice->kind == "failed")) {
    lv_obj_t* kind = label(panel_, &beacon_font_24, kind_color(v.notice->kind), v.notice->title, kInner - 200);
    lv_obj_set_pos(kind, 0, 170);
    lv_obj_t* since = label(panel_, &beacon_font_16, palette::kMuted, v.notice->since_text);
    lv_obj_align(since, LV_ALIGN_TOP_RIGHT, 0, 176);
    button("Acquitter", palette::kBlue, kAckX, on_ack, !busy);
    hint_ = row_text(&beacon_font_16, palette::kMuted);
  } else {
    lv_obj_t* none = label(panel_, &beacon_font_20, palette::kMuted, "Rien en attente pour cette session.");
    lv_obj_set_pos(none, 0, 176);
  }
  feedback_ = row_text(&beacon_font_20, palette::kText);
}

void DetailView::on_dim(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (lv_event_get_target(e) != self->dim_ || !self->state_) return;  // pas un toucher dans le panneau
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
  if (self->state_ && self->link_ && tapped(e)) self->state_->decide(*self->link_, kAllowOnce, self->now_, self->subject_);
}

void DetailView::on_deny(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (self->state_ && self->link_ && tapped(e)) self->state_->decide(*self->link_, kDeny, self->now_, self->subject_);
}

void DetailView::on_ack(lv_event_t* e) {
  auto* self = static_cast<DetailView*>(lv_event_get_user_data(e));
  if (self->state_ && self->link_ && tapped(e)) self->state_->dismiss(*self->link_, self->now_, self->subject_);
}

}  // namespace beacon::crowpanel
