#include "ui/mascot.h"

#include "ui/palette.h"

namespace beacon {

namespace {

// Claude : dessin en pixels du terminal, grille de 20 colonnes (le « ! » à
// droite, colonnes 17 et 18) sur 6 lignes (une ligne libre en haut, où le
// corps monte quand il marche). Corps : lignes 0 à 3 du corps, pattes à la
// ligne 4. Segments {ligne, première colonne, dernière colonne incluse}.
constexpr int kClaudeColumns = 20;
constexpr int kClaudeRows = 6;
constexpr int kClaudeBody[][3] = {
    {0, 2, 13}, {1, 2, 3}, {1, 5, 10}, {1, 12, 13}, {2, 0, 15}, {3, 2, 13},
};
constexpr int kClaudeEyes[2] = {4, 11};         // trous de la ligne 1
constexpr int kClaudeLegs[4] = {3, 5, 10, 12};  // ligne 4

// Copilot : 22 × 18 pixels, tête, lunettes, yeux à part (ils bougent).
// Segments {partie, ligne, première colonne, dernière colonne incluse}.
enum Part { kHead, kGoggles };
constexpr int kCopilotColumns = 22;
constexpr int kCopilotRows = 18;
constexpr int kCopilotSegments[][4] = {
    {kHead, 0, 8, 13},     {kHead, 1, 7, 14},
    {kGoggles, 2, 4, 17},  {kGoggles, 3, 3, 4},   {kGoggles, 3, 10, 11}, {kGoggles, 3, 17, 18},
    {kGoggles, 4, 2, 3},   {kGoggles, 4, 10, 11}, {kGoggles, 4, 18, 19}, {kGoggles, 5, 2, 3},
    {kGoggles, 5, 10, 11}, {kGoggles, 5, 18, 19}, {kGoggles, 6, 2, 3},   {kGoggles, 6, 9, 12},
    {kGoggles, 6, 18, 19}, {kGoggles, 7, 2, 4},   {kGoggles, 7, 9, 12},  {kGoggles, 7, 17, 19},
    {kGoggles, 8, 4, 17},  {kGoggles, 9, 4, 9},   {kGoggles, 9, 12, 17},
    {kHead, 8, 3, 3},      {kHead, 8, 18, 18},    {kHead, 9, 1, 3},      {kHead, 9, 18, 20},
    {kHead, 10, 0, 3},     {kHead, 10, 18, 21},   {kHead, 11, 0, 3},     {kHead, 11, 18, 21},
    {kHead, 12, 0, 3},     {kHead, 12, 18, 21},   {kHead, 13, 0, 3},     {kHead, 13, 18, 21},
    {kHead, 14, 0, 3},     {kHead, 14, 18, 21},   {kHead, 15, 1, 4},     {kHead, 15, 17, 20},
    {kHead, 16, 3, 18},    {kHead, 17, 5, 16},
};
constexpr int kCopilotEyes[2] = {9, 12};  // yeux de 1 × 3 pixels
constexpr int kCopilotEyeRow = 11;
constexpr int kCopilotEyeRows = 3;
constexpr int kCopilotBrows[2] = {8, 12};  // sourcils fâchés : 2 pixels, ligne 10

void init_style(lv_style_t* s, lv_color_t color) {
  lv_style_init(s);
  lv_style_set_bg_opa(s, LV_OPA_COVER);
  lv_style_set_bg_color(s, color);
}

void set_color(lv_style_t* s, lv_color_t color) { lv_style_set_bg_color(s, color); }

void show(lv_obj_t* o, bool visible) {
  if (visible) {
    lv_obj_remove_flag(o, LV_OBJ_FLAG_HIDDEN);
  } else {
    lv_obj_add_flag(o, LV_OBJ_FLAG_HIDDEN);
  }
}

}  // namespace

Mascot::Mascot(lv_obj_t* parent, MascotKind kind, int pixel_w, int pixel_h)
    : kind_(kind), pw_(pixel_w), ph_(kind == MascotKind::Claude ? pixel_h : pixel_w) {
  root_ = lv_obj_create(parent);
  lv_obj_remove_style_all(root_);
  lv_obj_remove_flag(root_, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_remove_flag(root_, LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_event_cb(root_, on_delete, LV_EVENT_DELETE, this);
  switch (kind_) {
    case MascotKind::Claude:
      build_claude();
      timer_ = lv_timer_create(on_timer, kClaudeFrameMs, this);
      break;
    case MascotKind::Copilot:
      build_copilot();
      timer_ = lv_timer_create(on_timer, kCopilotFrameMs, this);
      break;
    case MascotKind::Other:
      lv_obj_set_size(root_, 5 * pw_, 5 * pw_);
      lv_obj_set_style_radius(root_, LV_RADIUS_CIRCLE, 0);
      lv_obj_set_style_bg_opa(root_, LV_OPA_COVER, 0);
      lv_obj_set_style_bg_color(root_, palette::kOtherProvider, 0);
      break;
  }
  apply();
}

Mascot::~Mascot() {
  if (root_) lv_obj_delete(root_);  // on_delete arrête le minuteur
  for (lv_style_t* s : {&body_style_, &bang_style_, &head_style_, &goggles_style_, &eyes_style_}) {
    lv_style_reset(s);
  }
}

void Mascot::on_delete(lv_event_t* e) {
  auto* self = static_cast<Mascot*>(lv_event_get_user_data(e));
  if (self->timer_) lv_timer_delete(self->timer_);
  self->timer_ = nullptr;
  self->root_ = nullptr;
}

void Mascot::on_timer(lv_timer_t* timer) {
  auto* self = static_cast<Mascot*>(lv_timer_get_user_data(timer));
  ++self->step_;
  self->apply();
}

lv_obj_t* Mascot::rect(lv_obj_t* parent, lv_style_t* style, int col, int row, int cols, int rows) {
  lv_obj_t* r = lv_obj_create(parent);
  lv_obj_remove_style_all(r);
  lv_obj_add_style(r, style, 0);
  lv_obj_remove_flag(r, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_pos(r, col * pw_, row * ph_);
  lv_obj_set_size(r, cols * pw_, rows * ph_);
  return r;
}

void Mascot::build_claude() {
  init_style(&body_style_, palette::kClaude);
  init_style(&bang_style_, palette::kAmber);
  lv_obj_set_size(root_, kClaudeColumns * pw_, kClaudeRows * ph_);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_OVERFLOW_VISIBLE);

  body_ = lv_obj_create(root_);
  lv_obj_remove_style_all(body_);
  lv_obj_remove_flag(body_, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_remove_flag(body_, LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_set_size(body_, 16 * pw_, 4 * ph_);
  for (const auto& s : kClaudeBody) rect(body_, &body_style_, s[1], s[0], s[2] - s[1] + 1, 1);
  for (int i = 0; i < 2; ++i) lids_[i] = rect(body_, &body_style_, kClaudeEyes[i], 1, 1, 1);
  for (int i = 0; i < 4; ++i) legs_[i] = rect(root_, &body_style_, kClaudeLegs[i], 5, 1, 1);

  // « ! » : barre de 2,6 lignes puis point d'une ligne, colonnes 17 et 18.
  bang_[0] = rect(root_, &bang_style_, 17, 0, 2, 1);
  lv_obj_set_height(bang_[0], ph_ * 26 / 10);
  bang_[1] = rect(root_, &bang_style_, 17, 0, 2, 1);
  lv_obj_set_y(bang_[1], ph_ * 33 / 10);
}

void Mascot::build_copilot() {
  init_style(&head_style_, palette::kCopilotHead);
  init_style(&goggles_style_, palette::kCopilotGoggles);
  init_style(&eyes_style_, palette::kCopilotEyes);
  lv_obj_set_size(root_, kCopilotColumns * pw_, kCopilotRows * ph_);
  for (const auto& s : kCopilotSegments) {
    rect(root_, s[0] == kHead ? &head_style_ : &goggles_style_, s[2], s[1], s[3] - s[2] + 1, 1);
  }
  for (int i = 0; i < 2; ++i) eyes_[i] = rect(root_, &eyes_style_, kCopilotEyes[i], kCopilotEyeRow, 1, kCopilotEyeRows);
  for (int i = 0; i < 2; ++i) brows_[i] = rect(root_, &eyes_style_, kCopilotBrows[i], 10, 2, 1);
}

void Mascot::set_mood(Mood mood) {
  if (mood == mood_) return;
  mood_ = mood;
  step_ = 0;
  has_pose_ = false;
  recolor();
  apply();
}

void Mascot::recolor() {
  bool grey = mood_ == Mood::Grey;
  switch (kind_) {
    case MascotKind::Claude:
      set_color(&body_style_, grey ? palette::kInactive : palette::kClaude);
      lv_obj_report_style_change(&body_style_);
      break;
    case MascotKind::Copilot:
      set_color(&head_style_, grey ? palette::kInactive : palette::kCopilotHead);
      set_color(&goggles_style_, grey ? palette::kInactive : palette::kCopilotGoggles);
      set_color(&eyes_style_, grey                    ? palette::kInactive
                              : mood_ == Mood::Critical ? palette::kRed
                                                        : palette::kCopilotEyes);
      // Un style à la fois : nullptr ferait recalculer le style de tous les
      // objets de l'écran (mesuré sur le CrowPanel : 30 ms par mascotte).
      for (lv_style_t* s : {&head_style_, &goggles_style_, &eyes_style_}) lv_obj_report_style_change(s);
      break;
    case MascotKind::Other:
      break;
  }
}

void Mascot::apply() {
  if (!root_) return;
  if (kind_ == MascotKind::Claude) apply_claude(claude_pose(step_, mood_));
  if (kind_ == MascotKind::Copilot) apply_copilot(copilot_pose(step_, mood_));
}

// Marche en 4 images : 0 et 2 pattes au sol, 1 et 3 une paire levée ; le
// corps monte d'un cinquième de pixel et les pattes au sol s'allongent.
void Mascot::apply_claude(const ClaudePose& p) {
  if (has_pose_ && p.phase == claude_.phase && p.blink == claude_.blink && p.bang == claude_.bang) return;
  bool walking = p.phase == 1 || p.phase == 3;
  int by = walking ? -(ph_ / 5) : 0;
  lv_obj_set_y(body_, ph_ + by);
  for (int i = 0; i < 4; ++i) {
    bool lifted = walking && (i % 2) == (p.phase == 1 ? 0 : 1);
    lv_obj_set_y(legs_[i], 5 * ph_ + by);
    lv_obj_set_height(legs_[i], (lifted ? ph_ / 2 : ph_) - by);
  }
  for (lv_obj_t* lid : lids_) show(lid, p.blink);
  for (lv_obj_t* b : bang_) show(b, p.bang);
  claude_ = p;
  has_pose_ = true;
}

// Les yeux glissent d'un pixel pour regarder de côté, se plissent (une
// ligne, en bas) pour cligner ; fâchés : une ligne plus haut, sourcils.
void Mascot::apply_copilot(const CopilotPose& p) {
  if (has_pose_ && p.shift == copilot_.shift && p.blink == copilot_.blink && p.angry == copilot_.angry) return;
  for (int i = 0; i < 2; ++i) {
    int rows = p.blink || p.angry ? 1 : kCopilotEyeRows;
    int row = p.angry ? 12 : kCopilotEyeRow + kCopilotEyeRows - rows;
    lv_obj_set_pos(eyes_[i], (kCopilotEyes[i] + p.shift) * pw_, row * ph_);
    lv_obj_set_height(eyes_[i], rows * ph_);
    show(brows_[i], p.angry);
  }
  copilot_ = p;
  has_pose_ = true;
}

}  // namespace beacon
