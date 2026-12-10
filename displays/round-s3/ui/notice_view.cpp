#include "notice_view.h"

#include <utility>

#include "fonts/fonts.h"
#include "layout.h"
#include "mascot_pose.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::round_s3 {

namespace {

// Ordonnées des centres ; sans anneau intérieur, le disque libre a un rayon
// de ~220 px (l'anneau du compte à rebours est au bord).
constexpr int kPillY = -128;
constexpr int kTitleY = -66;
constexpr int kSessionY = -28;
constexpr int kCommandY = 8;
constexpr int kSinceY = 42;
constexpr int kMoreY = 100;
constexpr int kHintY = 150;
constexpr int kTextWidth = 340;
constexpr int kRingWidth = 14;
constexpr lv_opa_t kMutedInk = 170;  // encre pâle : commande, temps, indication

// La couleur d'une sorte : se voit de loin. Textes en encre sombre dessus.
lv_color_t kind_color(std::string_view kind) {
  if (kind == "permission") return palette::kAmber;
  if (kind == "question") return palette::kBlue;
  if (kind == "failed") return palette::kRed;
  if (kind == "done") return palette::kGreen;
  return palette::kMuted;
}

lv_obj_t* ink(lv_obj_t* parent, const lv_font_t* font, int y, lv_opa_t opa = LV_OPA_COVER) {
  lv_obj_t* l = centered(parent, font, palette::kBackground, "", y, kTextWidth);
  lv_obj_set_style_text_opa(l, opa, 0);
  return l;
}

void set_text(lv_obj_t* l, const std::string& text) {
  if (text != lv_label_get_text(l)) lv_label_set_text(l, text.c_str());
}

void visible(lv_obj_t* o, bool on) {
  if (on == lv_obj_has_flag(o, LV_OBJ_FLAG_HIDDEN)) {
    if (on) lv_obj_remove_flag(o, LV_OBJ_FLAG_HIDDEN);
    else lv_obj_add_flag(o, LV_OBJ_FLAG_HIDDEN);
  }
}

}  // namespace

NoticeView::NoticeView(lv_obj_t* parent) {
  root_ = box(parent);
  lv_obj_set_size(root_, kSize, kSize);
  lv_obj_set_style_bg_opa(root_, LV_OPA_COVER, 0);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_CLICKABLE);  // un appui : la suivante ; un glissement : rien
  lv_obj_add_event_cb(root_, on_click, LV_EVENT_CLICKED, this);

  ring_ = lv_arc_create(root_);
  lv_obj_set_size(ring_, kOuterRingSize, kOuterRingSize);
  lv_obj_center(ring_);
  lv_arc_set_rotation(ring_, 270);
  lv_arc_set_bg_angles(ring_, 0, 360);
  lv_arc_set_range(ring_, 0, 1000);
  lv_obj_remove_style(ring_, nullptr, LV_PART_KNOB);
  lv_obj_remove_flag(ring_, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_style_arc_width(ring_, kRingWidth, LV_PART_MAIN);
  lv_obj_set_style_arc_width(ring_, kRingWidth, LV_PART_INDICATOR);
  lv_obj_set_style_arc_color(ring_, palette::kBackground, LV_PART_MAIN);
  lv_obj_set_style_arc_opa(ring_, LV_OPA_20, LV_PART_MAIN);
  lv_obj_set_style_arc_color(ring_, palette::kBackground, LV_PART_INDICATOR);
  lv_obj_set_style_arc_opa(ring_, kMutedInk, LV_PART_INDICATOR);

  pill_ = hrow(root_, 12);
  lv_obj_set_style_bg_color(pill_, palette::kBackground, 0);
  lv_obj_set_style_bg_opa(pill_, LV_OPA_COVER, 0);
  lv_obj_set_style_radius(pill_, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_pad_hor(pill_, 20, 0);
  lv_obj_set_style_pad_ver(pill_, 8, 0);
  lv_obj_align(pill_, LV_ALIGN_CENTER, 0, kPillY);
  origin_ = label(pill_, &beacon_font_20, palette::kText, "");

  title_ = ink(root_, &beacon_font_28, kTitleY);
  session_ = ink(root_, &beacon_font_20, kSessionY);
  command_ = ink(root_, &beacon_font_20, kCommandY, kMutedInk);
  since_ = ink(root_, &beacon_font_20, kSinceY, kMutedInk);
  more_ = label(root_, &beacon_font_20, palette::kText, "");
  lv_obj_set_style_bg_color(more_, palette::kBackground, 0);
  lv_obj_set_style_bg_opa(more_, LV_OPA_COVER, 0);
  lv_obj_set_style_radius(more_, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_pad_hor(more_, 12, 0);
  lv_obj_set_style_pad_ver(more_, 2, 0);
  lv_obj_align(more_, LV_ALIGN_CENTER, 0, kMoreY);
  hint_ = ink(root_, &beacon_font_16, kHintY, kMutedInk);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
}

bool NoticeView::show(Link& link, uint64_t now_ms) {
  if (link.state() != Link::State::Linked) {
    hidden_.clear();
    seen_.clear();
    watching_ = false;
    tapped_.clear();
    hide();
    return false;
  }
  const Snapshot& s = link.snapshot();
  if (!tapped_.empty()) {
    // Envoyé, ou déjà retiré par le serveur : on passe à la suivante. Pas
    // parti (port) : elle reste, un autre appui réessaiera.
    Link::Gesture g = link.dismiss(tapped_);
    if (g == Link::Gesture::Sent || g == Link::Gesture::Unknown) hidden_.insert(tapped_);
    tapped_.clear();
  }
  if (link.revision() != revision_) {
    revision_ = link.revision();
    std::set<std::string> still;
    for (const auto& id : hidden_) {
      if (s.notification(id)) still.insert(id);
    }
    hidden_ = std::move(still);
    watch(s, now_ms);
  }
  if (pulse_until_ && now_ms >= pulse_until_) {
    pulse_until_ = 0;
    lv_anim_delete(root_, nullptr);
    lv_obj_set_style_bg_opa(root_, LV_OPA_COVER, 0);
  }

  size_t count = 0;
  const Notification* n = current(s, count);
  if (!n) {
    hide();
    return false;
  }
  draw(s, *n, count);

  // Anneau : le temps qui reste avant que le serveur rende la main à l'outil.
  const Request* r = n->request_id.empty() ? nullptr : s.request(n->request_id);
  bool counting = r && r->remaining_s >= 0;
  visible(ring_, counting);
  if (counting) {
    int64_t left = link.countdown(r->remaining_s, now_ms);
    int64_t total = (r->since_s > 0 ? r->since_s : 0) + r->remaining_s;
    int32_t v = total > 0 ? int32_t(left * 1000 / total) : 0;
    if (v != lv_arc_get_value(ring_)) lv_arc_set_value(ring_, v);
  }
  visible(root_, true);
  return true;
}

// current : la première notification de la file qui n'a pas été acquittée
// ici ; count : combien il y en a (avec celles que le serveur a retirées pour
// tenir dans la taille).
const Notification* NoticeView::current(const Snapshot& s, size_t& count) const {
  const Notification* first = nullptr;
  count = size_t(s.notifications_more > 0 ? s.notifications_more : 0);
  for (const auto& n : s.notifications) {
    if (hidden_.count(n.id)) continue;
    if (!first) first = &n;
    ++count;
  }
  return first;
}

void NoticeView::draw(const Snapshot& s, const Notification& n, size_t count) {
  const Request* r = n.request_id.empty() ? nullptr : s.request(n.request_id);
  const std::string command = r ? r->text : "";
  size_t behind = count > 0 ? count - 1 : 0;
  std::string key = n.id;
  for (const std::string* v : {&n.kind, &n.title, &n.session, &n.label, &n.provider, &n.since_text, &command}) {
    key += '\x1f';
    key += *v;
  }
  key += '\x1f' + std::to_string(behind);
  if (key == key_) return;
  key_ = std::move(key);

  lv_obj_set_style_bg_color(root_, kind_color(n.kind), 0);
  // Mascotte du fournisseur : « ! » (Claude) pour ce qui attend une réponse.
  bool waits = n.kind == "permission" || n.kind == "question";
  std::string mk = n.provider + (waits ? "!" : "");
  if (mk != mascot_key_) {
    mascot_key_ = mk;
    mascot_.reset();
    MascotKind kind = mascot_kind(n.provider);
    mascot_ = std::make_unique<Mascot>(pill_, kind, kind == MascotKind::Copilot ? 2 : 3, 6);
    mascot_->set_mood(waits ? Mood::Waiting : Mood::Still);
    lv_obj_move_to_index(mascot_->obj(), 0);
  }
  set_text(origin_, !n.label.empty() ? n.label : n.provider);
  set_text(title_, n.title);
  set_text(session_, n.session);
  set_text(command_, command);
  set_text(since_, n.since_text);
  lv_obj_align(since_, LV_ALIGN_CENTER, 0, command.empty() ? kCommandY : kSinceY);  // pas de trou sans commande
  visible(more_, behind > 0);
  set_text(more_, "+" + std::to_string(behind));
  set_text(hint_, behind > 0 ? "toucher : suivante" : "toucher : masquer");
  shown_ = n.id;
}

// watch : une notification jamais vue sur cette liaison fait pulser le
// fond kNoticePulseMs ; pas au premier instantané (rien de neuf à la
// connexion).
void NoticeView::watch(const Snapshot& s, uint64_t now_ms) {
  std::set<std::string> now_seen;
  bool fresh = false;
  for (const auto& n : s.notifications) {
    now_seen.insert(n.id);
    if (!seen_.count(n.id) && !hidden_.count(n.id)) fresh = true;
  }
  if (fresh && watching_) {
    pulse_until_ = now_ms + kNoticePulseMs;
    lv_anim_t a;
    lv_anim_init(&a);
    lv_anim_set_var(&a, root_);
    lv_anim_set_exec_cb(&a, [](void* obj, int32_t v) { lv_obj_set_style_bg_opa(static_cast<lv_obj_t*>(obj), lv_opa_t(v), 0); });
    lv_anim_set_values(&a, LV_OPA_COVER, LV_OPA_50);
    lv_anim_set_duration(&a, 500);
    lv_anim_set_reverse_duration(&a, 500);
    lv_anim_set_repeat_count(&a, LV_ANIM_REPEAT_INFINITE);
    lv_anim_start(&a);
  }
  seen_ = std::move(now_seen);
  watching_ = true;
}

void NoticeView::hide() {
  if (lv_obj_has_flag(root_, LV_OBJ_FLAG_HIDDEN)) return;
  lv_obj_add_flag(root_, LV_OBJ_FLAG_HIDDEN);
  mascot_.reset();  // plus de minuteur pour une vue cachée
  mascot_key_.clear();
  key_.clear();
  shown_.clear();
}

void NoticeView::on_click(lv_event_t* e) {
  auto* self = static_cast<NoticeView*>(lv_event_get_user_data(e));
  if (lv_indev_get_gesture_dir(lv_indev_active()) != LV_DIR_NONE) return;  // fin d'un glissement
  if (!self->shown_.empty()) self->tapped_ = self->shown_;
}

}  // namespace beacon::round_s3
