#include "ui/owl.h"

namespace beacon {

namespace {

constexpr int kTop = 3;             // lignes libres au-dessus de la grille (le « z »)
constexpr int kZCol = kOwlCols;     // première colonne de la bande du « z »
constexpr uint32_t kZColor = 0x9DB0F0;  // tui::kBlue

int color_index(char key) {
  for (int i = 0; i < 7; ++i) {
    if (kOwlColors[i].key == key) return i;
  }
  return -1;
}

void show(lv_obj_t* o, bool visible) {
  if (visible) {
    lv_obj_remove_flag(o, LV_OBJ_FLAG_HIDDEN);
  } else {
    lv_obj_add_flag(o, LV_OBJ_FLAG_HIDDEN);
  }
}

lv_obj_t* plain(lv_obj_t* parent) {
  lv_obj_t* o = lv_obj_create(parent);
  lv_obj_remove_style_all(o);
  lv_obj_remove_flag(o, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_remove_flag(o, LV_OBJ_FLAG_SCROLLABLE);
  return o;
}

}  // namespace

Owl::Owl(lv_obj_t* parent, OwlMood mood, int pixel) : px_(pixel), mood_(mood) {
  for (int i = 0; i < 7; ++i) {
    lv_style_init(&styles_[i]);
    lv_style_set_bg_opa(&styles_[i], LV_OPA_COVER);
  }
  lv_style_init(&z_style_);
  lv_style_set_bg_opa(&z_style_, LV_OPA_COVER);
  lv_style_set_bg_color(&z_style_, lv_color_hex(kZColor));
  recolor();

  root_ = plain(parent);
  lv_obj_set_size(root_, (kOwlCols + 3) * px_, (kOwlRows + kTop) * px_);
  lv_obj_add_event_cb(root_, on_delete, LV_EVENT_DELETE, this);
  // Tout sauf les yeux : dessiné une fois.
  draw_rows(root_, OwlEyes::Open, 0, 3);
  draw_rows(root_, OwlEyes::Open, 7, kOwlRows - 1);
  eyes_ = plain(root_);
  lv_obj_set_size(eyes_, kOwlCols * px_, (kOwlRows + kTop) * px_);
  for (auto& z : z_) z = rect(root_, &z_style_, 0, 0, 1, 1);
  if (owl_animated(mood_)) timer_ = lv_timer_create(on_timer, kOwlFrameMs, this);
  apply();
}

Owl::~Owl() {
  if (root_) lv_obj_delete(root_);  // on_delete arrête le minuteur
  for (auto& s : styles_) lv_style_reset(&s);
  lv_style_reset(&z_style_);
}

void Owl::on_delete(lv_event_t* e) {
  auto* self = static_cast<Owl*>(lv_event_get_user_data(e));
  if (self->timer_) lv_timer_delete(self->timer_);
  self->timer_ = nullptr;
  self->root_ = nullptr;
}

void Owl::on_timer(lv_timer_t* timer) {
  auto* self = static_cast<Owl*>(lv_timer_get_user_data(timer));
  ++self->step_;
  self->apply();
}

lv_obj_t* Owl::rect(lv_obj_t* parent, lv_style_t* style, int col, int row, int cols, int rows) {
  lv_obj_t* r = plain(parent);
  lv_obj_add_style(r, style, 0);
  lv_obj_set_pos(r, col * px_, row * px_);
  lv_obj_set_size(r, cols * px_, rows * px_);
  return r;
}

// draw_rows : les lignes first à last du dessin, une suite de pixels de même
// couleur par objet.
void Owl::draw_rows(lv_obj_t* parent, OwlEyes eyes, int first, int last) {
  const auto rows = owl_rows(eyes);
  for (int r = first; r <= last; ++r) {
    std::string_view line = rows[r];
    for (int c = 0; c < kOwlCols;) {
      int end = c + 1;
      while (end < kOwlCols && line[end] == line[c]) ++end;
      int i = color_index(line[c]);
      if (i >= 0) rect(parent, &styles_[i], c, r + kTop, end - c, 1);
      c = end;
    }
  }
}

void Owl::set_mood(OwlMood mood) {
  if (mood == mood_ || !root_) return;
  bool grey = owl_grey(mood) != owl_grey(mood_);
  mood_ = mood;
  step_ = 0;
  has_pose_ = false;
  if (owl_animated(mood_) && !timer_) timer_ = lv_timer_create(on_timer, kOwlFrameMs, this);
  if (!owl_animated(mood_) && timer_) {
    lv_timer_delete(timer_);
    timer_ = nullptr;
  }
  if (grey) {
    recolor();
    // Un style à la fois : nullptr ferait recalculer tout l'écran.
    for (auto& s : styles_) lv_obj_report_style_change(&s);
  }
  apply();
}

void Owl::recolor() {
  const OwlColor* colors = owl_grey(mood_) ? kOwlGreyColors : kOwlColors;
  for (int i = 0; i < 7; ++i) lv_style_set_bg_color(&styles_[i], lv_color_hex(colors[i].rgb));
}

// apply : les yeux s'ils ont changé, le « z » s'il a changé. Le « z » de
// taille n tient dans n × n pixels, posé sur la ligne 2 de la bande : barre
// du haut, diagonale (un pixel au centre, à partir de 3), barre du bas.
void Owl::apply() {
  if (!root_) return;
  OwlPose p = owl_pose(step_, mood_);
  if (!has_pose_ || p.eyes != pose_.eyes) {
    lv_obj_clean(eyes_);
    draw_rows(eyes_, p.eyes, 4, 6);
  }
  if (!has_pose_ || p.z != pose_.z) {
    int n = p.z;
    for (auto* z : z_) show(z, n > 0);
    if (n > 0) {
      int top = kTop - n;  // le bas du « z » sur la ligne 2
      lv_obj_set_pos(z_[0], kZCol * px_, top * px_);
      lv_obj_set_size(z_[0], n * px_, px_);
      lv_obj_set_pos(z_[2], kZCol * px_, (kTop - 1) * px_);
      lv_obj_set_size(z_[2], n * px_, px_);
      show(z_[1], n >= 3);
      lv_obj_set_pos(z_[1], (kZCol + 1) * px_, (top + 1) * px_);
      lv_obj_set_size(z_[1], px_, px_);
    }
  }
  pose_ = p;
  has_pose_ = true;
}

}  // namespace beacon
