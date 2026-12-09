// ui/mascot.h — mascotte animée d'un fournisseur (LVGL), commune aux deux
// écrans : la petite bête de Claude Code (16 × 5 pixels, deux fois plus
// hauts que larges) qui marche et cligne, celle de Copilot CLI (22 × 18
// pixels carrés) qui regarde de côté et cligne ; dessins de l'ancien rond
// (v1.4.0). La pose de chaque image vient de mascot_pose.h ; ici on dessine.
//
// Un fournisseur sans mascotte (MascotKind::Other) est une pastille neutre.
// L'objet LVGL peut être détruit avec son parent (lv_obj_clean) : la
// mascotte arrête alors son minuteur et ne touche plus à rien.
#pragma once

#include <lvgl.h>

#include <cstdint>

#include "mascot_pose.h"

namespace beacon {

class Mascot {
 public:
  // pixel_w × pixel_h : taille d'un pixel du dessin (Copilot : carré de
  // pixel_w ; Other : pastille de 5 pixel_w de diamètre).
  Mascot(lv_obj_t* parent, MascotKind kind, int pixel_w, int pixel_h);
  ~Mascot();
  Mascot(const Mascot&) = delete;
  Mascot& operator=(const Mascot&) = delete;

  void set_mood(Mood mood);
  lv_obj_t* obj() const { return root_; }

 private:
  static void on_timer(lv_timer_t* timer);
  static void on_delete(lv_event_t* e);
  lv_obj_t* rect(lv_obj_t* parent, lv_style_t* style, int col, int row, int cols, int rows);
  void build_claude();
  void build_copilot();
  void apply();
  void apply_claude(const ClaudePose& p);
  void apply_copilot(const CopilotPose& p);
  void recolor();

  MascotKind kind_;
  int pw_, ph_;
  Mood mood_ = Mood::Still;
  uint32_t step_ = 0;
  lv_obj_t* root_ = nullptr;
  lv_timer_t* timer_ = nullptr;

  // Claude : corps, paupières, pattes, « ! ».
  lv_style_t body_style_{}, bang_style_{};
  lv_obj_t* body_ = nullptr;
  lv_obj_t* lids_[2] = {};
  lv_obj_t* legs_[4] = {};
  lv_obj_t* bang_[2] = {};
  // Copilot : tête, lunettes, yeux, sourcils.
  lv_style_t head_style_{}, goggles_style_{}, eyes_style_{};
  lv_obj_t* eyes_[2] = {};
  lv_obj_t* brows_[2] = {};

  bool has_pose_ = false;
  ClaudePose claude_{};
  CopilotPose copilot_{};
};

}  // namespace beacon
