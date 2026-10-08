#include "ui/claude_logo.h"

#include "ui/theme.h"

namespace beacon {

namespace {

// Dessin, en pixels du terminal. Le corps occupe les lignes 0 à 3, les
// pattes la ligne 4. Segments du corps : {ligne, première colonne, dernière
// colonne incluse}.
constexpr uint8_t kBody[][3] = {
    {0, 2, 13},
    {1, 2, 3}, {1, 5, 10}, {1, 12, 13},
    {2, 0, 15},
    {3, 2, 13},
};
constexpr uint8_t kEyeColumns[2] = {4, 11};         // trous de la ligne 1
constexpr uint8_t kLegColumns[4] = {3, 5, 10, 12};  // ligne 4
constexpr int kColumns = 16;
constexpr int kRows = 5;

constexpr uint32_t kFrameMs = 150;   // une image ; 4 images par pas de marche
constexpr uint32_t kBlinkEvery = 20; // un clignement toutes les N images (~3 s)

}  // namespace

void ClaudeLogo::create(lv_obj_t *parent, uint8_t pixelWidth, uint8_t pixelHeight) {
  pixelWidth_ = pixelWidth;
  pixelHeight_ = pixelHeight;

  lv_style_init(&style_);
  lv_style_set_bg_opa(&style_, LV_OPA_COVER);
  lv_style_set_bg_color(&style_, lv_color_hex(theme::kClaudeLogo));

  root_ = lv_obj_create(parent);
  lv_obj_remove_style_all(root_);
  lv_obj_set_size(root_, kColumns * pixelWidth, kRows * pixelHeight);
  lv_obj_clear_flag(root_, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_flag(root_, LV_OBJ_FLAG_OVERFLOW_VISIBLE);  // le corps dépasse en haut quand il monte

  body_ = lv_obj_create(root_);
  lv_obj_remove_style_all(body_);
  lv_obj_set_size(body_, kColumns * pixelWidth, (kRows - 1) * pixelHeight);
  lv_obj_clear_flag(body_, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);

  for (const auto &segment : kBody) {
    make_pixel(body_, segment[1], segment[0], segment[2] - segment[1] + 1);
  }
  for (int i = 0; i < 2; i++) {
    lids_[i] = make_pixel(body_, kEyeColumns[i], 1, 1);  // paupières : bouchent les yeux
  }
  for (int i = 0; i < 4; i++) {
    legs_[i] = make_pixel(root_, kLegColumns[i], kRows - 1, 1);
  }

  timer_ = lv_timer_create(on_timer, kFrameMs, this);
  active_ = true;
  set_active(false);
}

void ClaudeLogo::set_active(bool active) {
  if (active == active_) return;
  active_ = active;

  lv_style_set_bg_color(&style_, lv_color_hex(active ? theme::kClaudeLogo : theme::kUnavailable));
  lv_obj_report_style_change(&style_);

  if (active) {
    lv_timer_resume(timer_);
  } else {
    lv_timer_pause(timer_);
    step_ = 0;
    draw_frame(0);  // immobile, pattes au sol
  }
}

void ClaudeLogo::on_timer(lv_timer_t *timer) {
  ClaudeLogo *self = static_cast<ClaudeLogo *>(timer->user_data);
  self->draw_frame(++self->step_);
}

lv_obj_t *ClaudeLogo::make_pixel(lv_obj_t *parent, int col, int row, int cols) {
  lv_obj_t *px = lv_obj_create(parent);
  lv_obj_remove_style_all(px);
  lv_obj_add_style(px, &style_, 0);
  lv_obj_clear_flag(px, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_pos(px, col * pixelWidth_, row * pixelHeight_);
  lv_obj_set_size(px, cols * pixelWidth_, pixelHeight_);
  return px;
}

// Cycle de marche en 4 images : 0 et 2 pattes au sol, 1 pattes 1 et 3
// levées, 3 pattes 2 et 4 levées. Quand une patte se lève, le corps monte
// un peu et les pattes au sol s'allongent pour rester posées.
void ClaudeLogo::draw_frame(uint32_t step) {
  const uint8_t phase = step % 4;
  const bool walking = phase == 1 || phase == 3;
  const int bob = pixelHeight_ / 5;
  const int bodyY = walking ? -bob : 0;

  lv_obj_set_y(body_, bodyY);
  for (int i = 0; i < 4; i++) {
    const bool lifted = walking && (i % 2) == (phase == 1 ? 0 : 1);
    lv_obj_set_y(legs_[i], (kRows - 1) * pixelHeight_ + bodyY);
    lv_obj_set_height(legs_[i], (lifted ? pixelHeight_ / 2 : pixelHeight_) - bodyY);
  }

  const bool blink = step % kBlinkEvery == kBlinkEvery - 1;
  for (lv_obj_t *lid : lids_) {
    if (blink) {
      lv_obj_clear_flag(lid, LV_OBJ_FLAG_HIDDEN);
    } else {
      lv_obj_add_flag(lid, LV_OBJ_FLAG_HIDDEN);
    }
  }
}

}  // namespace beacon
