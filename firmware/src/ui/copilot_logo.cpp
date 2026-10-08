#include "ui/copilot_logo.h"

#include "ui/theme.h"

namespace beacon {

namespace {

// Dessin, en pixels : les lunettes (lignes 0 à 3, verres évidés), puis la
// tête autour du masque (lignes 4 à 9, masque évidé). Segments :
// {ligne, première colonne, dernière colonne incluse}.
constexpr uint8_t kHead[][3] = {
    {0, 2, 6}, {0, 9, 13},
    {1, 1, 2}, {1, 6, 9}, {1, 13, 14},
    {2, 1, 2}, {2, 6, 9}, {2, 13, 14},
    {3, 1, 14},
    {4, 0, 2}, {4, 13, 15},
    {5, 0, 1}, {5, 14, 15},
    {6, 0, 1}, {6, 14, 15},
    {7, 0, 1}, {7, 14, 15},
    {8, 1, 3}, {8, 12, 14},
    {9, 2, 13},
};
constexpr uint8_t kEyeColumns[2] = {5, 10};  // yeux dans le masque, 1 × 2 pixels
constexpr int kEyeRow = 5;
constexpr int kColumns = 16;
constexpr int kRows = 10;

constexpr uint32_t kFrameMs = 150;    // même cadence que le logo Claude
constexpr uint32_t kBlinkEvery = 20;  // un clignement toutes les N images (~3 s)
// Coup d'œil toutes les N images (~10 s) : à gauche, puis à droite.
constexpr uint32_t kGlanceEvery = 64;
constexpr uint32_t kGlanceFrames = 8;

}  // namespace

void CopilotLogo::create(lv_obj_t *parent, uint8_t pixelSize) {
  pixelSize_ = pixelSize;

  lv_style_init(&style_);
  lv_style_set_bg_opa(&style_, LV_OPA_COVER);
  lv_style_set_bg_color(&style_, lv_color_hex(theme::kCopilotLogo));

  root_ = lv_obj_create(parent);
  lv_obj_remove_style_all(root_);
  lv_obj_set_size(root_, kColumns * pixelSize, kRows * pixelSize);
  lv_obj_clear_flag(root_, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);

  for (const auto &segment : kHead) {
    make_pixel(segment[1], segment[0], segment[2] - segment[1] + 1, 1);
  }
  for (int i = 0; i < 2; i++) {
    eyes_[i] = make_pixel(kEyeColumns[i], kEyeRow, 1, 2);
  }

  timer_ = lv_timer_create(on_timer, kFrameMs, this);
  active_ = true;
  set_active(false);
}

void CopilotLogo::set_active(bool active) {
  if (active == active_) return;
  active_ = active;

  lv_style_set_bg_color(&style_, lv_color_hex(active ? theme::kCopilotLogo : theme::kUnavailable));
  lv_obj_report_style_change(&style_);

  if (active) {
    lv_timer_resume(timer_);
  } else {
    lv_timer_pause(timer_);
    step_ = 0;
    draw_frame(0);  // immobile, regard droit
  }
}

void CopilotLogo::on_timer(lv_timer_t *timer) {
  CopilotLogo *self = static_cast<CopilotLogo *>(timer->user_data);
  self->draw_frame(++self->step_);
}

lv_obj_t *CopilotLogo::make_pixel(int col, int row, int cols, int rows) {
  lv_obj_t *px = lv_obj_create(root_);
  lv_obj_remove_style_all(px);
  lv_obj_add_style(px, &style_, 0);
  lv_obj_clear_flag(px, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_pos(px, col * pixelSize_, row * pixelSize_);
  lv_obj_set_size(px, cols * pixelSize_, rows * pixelSize_);
  return px;
}

// Les yeux glissent d'un pixel pour regarder de côté, et disparaissent le
// temps d'une image pour cligner. Seuls les changements touchent LVGL.
void CopilotLogo::draw_frame(uint32_t step) {
  const uint32_t glance = step % kGlanceEvery;
  int shift = 0;
  if (glance >= kGlanceEvery - 2 * kGlanceFrames) {
    shift = glance < kGlanceEvery - kGlanceFrames ? -1 : 1;
  }
  const bool blink = step % kBlinkEvery == kBlinkEvery - 1;
  const bool moved = shift != shift_;
  shift_ = shift;
  for (int i = 0; i < 2; i++) {
    if (moved) lv_obj_set_x(eyes_[i], (kEyeColumns[i] + shift) * pixelSize_);
    if (blink != lv_obj_has_flag(eyes_[i], LV_OBJ_FLAG_HIDDEN)) {
      if (blink) {
        lv_obj_add_flag(eyes_[i], LV_OBJ_FLAG_HIDDEN);
      } else {
        lv_obj_clear_flag(eyes_[i], LV_OBJ_FLAG_HIDDEN);
      }
    }
  }
}

}  // namespace beacon
