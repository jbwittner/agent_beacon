#include "ui/copilot_logo.h"

#include "ui/theme.h"

namespace beacon {

namespace {

// Dessin de la mascotte de Copilot CLI, 22 × 18 pixels, en trois couleurs :
// tête et oreilles (magenta), lunettes (cyan), yeux (vert, dessinés à part
// pour bouger). Segments : {couleur, ligne, première colonne, dernière
// colonne incluse}.
enum Part : uint8_t { kHeadPart, kGogglesPart, kEyesPart };
constexpr uint8_t kSegments[][4] = {
    // Haut de la tête, au-dessus des lunettes.
    {kHeadPart, 0, 8, 13},
    {kHeadPart, 1, 7, 14},
    // Lunettes : deux verres reliés au milieu.
    {kGogglesPart, 2, 4, 17},
    {kGogglesPart, 3, 3, 4}, {kGogglesPart, 3, 10, 11}, {kGogglesPart, 3, 17, 18},
    {kGogglesPart, 4, 2, 3}, {kGogglesPart, 4, 10, 11}, {kGogglesPart, 4, 18, 19},
    {kGogglesPart, 5, 2, 3}, {kGogglesPart, 5, 10, 11}, {kGogglesPart, 5, 18, 19},
    {kGogglesPart, 6, 2, 3}, {kGogglesPart, 6, 9, 12}, {kGogglesPart, 6, 18, 19},
    {kGogglesPart, 7, 2, 4}, {kGogglesPart, 7, 9, 12}, {kGogglesPart, 7, 17, 19},
    {kGogglesPart, 8, 4, 17},
    {kGogglesPart, 9, 4, 9}, {kGogglesPart, 9, 12, 17},
    // Tête autour du visage, oreilles sur les côtés.
    {kHeadPart, 8, 3, 3}, {kHeadPart, 8, 18, 18},
    {kHeadPart, 9, 1, 3}, {kHeadPart, 9, 18, 20},
    {kHeadPart, 10, 0, 3}, {kHeadPart, 10, 18, 21},
    {kHeadPart, 11, 0, 3}, {kHeadPart, 11, 18, 21},
    {kHeadPart, 12, 0, 3}, {kHeadPart, 12, 18, 21},
    {kHeadPart, 13, 0, 3}, {kHeadPart, 13, 18, 21},
    {kHeadPart, 14, 0, 3}, {kHeadPart, 14, 18, 21},
    {kHeadPart, 15, 1, 4}, {kHeadPart, 15, 17, 20},
    {kHeadPart, 16, 3, 18},
    {kHeadPart, 17, 5, 16},
};
constexpr uint8_t kEyeColumns[2] = {9, 12};  // yeux de 1 × 3 pixels
constexpr int kEyeRow = 11;
constexpr int kEyeRows = 3;
constexpr int kColumns = 22;
constexpr int kRows = 18;

constexpr uint32_t kPartColors[3] = {theme::kCopilotHead, theme::kCopilotGoggles, theme::kCopilotEyes};

constexpr uint32_t kFrameMs = 100;
constexpr uint32_t kBlinkEvery = 25;  // un clignement toutes les N images (2,5 s)
// Coup d'œil toutes les N images (4 s) : à gauche, puis à droite.
constexpr uint32_t kGlanceEvery = 40;
constexpr uint32_t kGlanceFrames = 6;

}  // namespace

void CopilotLogo::create(lv_obj_t *parent, uint8_t pixelSize) {
  pixelSize_ = pixelSize;

  for (int i = 0; i < 3; i++) {
    lv_style_init(&styles_[i]);
    lv_style_set_bg_opa(&styles_[i], LV_OPA_COVER);
    lv_style_set_bg_color(&styles_[i], lv_color_hex(kPartColors[i]));
  }

  root_ = lv_obj_create(parent);
  lv_obj_remove_style_all(root_);
  lv_obj_set_size(root_, kColumns * pixelSize, kRows * pixelSize);
  lv_obj_clear_flag(root_, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);

  for (const auto &segment : kSegments) {
    make_pixel(segment[0], segment[2], segment[1], segment[3] - segment[2] + 1, 1);
  }
  for (int i = 0; i < 2; i++) {
    eyes_[i] = make_pixel(kEyesPart, kEyeColumns[i], kEyeRow, 1, kEyeRows);
  }

  timer_ = lv_timer_create(on_timer, kFrameMs, this);
  active_ = true;
  set_active(false);
}

void CopilotLogo::set_active(bool active) {
  if (active == active_) return;
  active_ = active;

  for (int i = 0; i < 3; i++) {
    lv_style_set_bg_color(&styles_[i], lv_color_hex(active ? kPartColors[i] : theme::kUnavailable));
    lv_obj_report_style_change(&styles_[i]);
  }

  if (active) {
    lv_timer_resume(timer_);
  } else {
    lv_timer_pause(timer_);
    step_ = 0;
    draw_frame(0);  // immobile, regard droit, yeux ouverts
  }
}

void CopilotLogo::on_timer(lv_timer_t *timer) {
  CopilotLogo *self = static_cast<CopilotLogo *>(timer->user_data);
  self->draw_frame(++self->step_);
}

lv_obj_t *CopilotLogo::make_pixel(uint8_t part, int col, int row, int cols, int rows) {
  lv_obj_t *px = lv_obj_create(root_);
  lv_obj_remove_style_all(px);
  lv_obj_add_style(px, &styles_[part], 0);
  lv_obj_clear_flag(px, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_pos(px, col * pixelSize_, row * pixelSize_);
  lv_obj_set_size(px, cols * pixelSize_, rows * pixelSize_);
  return px;
}

// Les yeux glissent d'un pixel pour regarder de côté, et se plissent (une
// seule ligne, en bas) le temps d'une image pour cligner. Seuls les
// changements touchent LVGL.
void CopilotLogo::draw_frame(uint32_t step) {
  const uint32_t glance = step % kGlanceEvery;
  int shift = 0;
  if (glance >= kGlanceEvery - 2 * kGlanceFrames) {
    shift = glance < kGlanceEvery - kGlanceFrames ? -1 : 1;
  }
  const bool blink = step % kBlinkEvery == kBlinkEvery - 1;
  const bool moved = shift != shift_;
  const bool blinked = blink != blinking_;
  shift_ = shift;
  blinking_ = blink;
  for (int i = 0; i < 2; i++) {
    if (moved) lv_obj_set_x(eyes_[i], (kEyeColumns[i] + shift) * pixelSize_);
    if (blinked) {
      const int rows = blink ? 1 : kEyeRows;
      lv_obj_set_y(eyes_[i], (kEyeRow + kEyeRows - rows) * pixelSize_);
      lv_obj_set_height(eyes_[i], rows * pixelSize_);
    }
  }
}

}  // namespace beacon
