// ui/owl.h — le hibou, mascotte d'Agent Beacon (LVGL), commun aux deux
// écrans. Les poses viennent de owl_pose.h ; ici on dessine.
//
// Boîte : (13 + 3) × (14 + 3) pixels du dessin ; la grille est dessinée à
// (0, 3), le « z » du sommeil dans la bande de 3 × 3 en haut à droite,
// au-dessus de l'aigrette droite. Une image ne touche que les yeux (lignes 4
// à 6) ou le « z », jamais tout le hibou. L'endormi gris n'a pas de
// minuteur. L'objet LVGL peut être détruit avec son parent (lv_obj_clean) :
// le hibou arrête alors son minuteur et ne touche plus à rien.
#pragma once

#include <lvgl.h>

#include <cstdint>

#include "owl_pose.h"

namespace beacon {

class Owl {
 public:
  // pixel : côté d'un pixel du dessin, en pixels de l'écran.
  Owl(lv_obj_t* parent, OwlMood mood, int pixel);
  ~Owl();
  Owl(const Owl&) = delete;
  Owl& operator=(const Owl&) = delete;

  void set_mood(OwlMood mood);
  lv_obj_t* obj() const { return root_; }

 private:
  static void on_timer(lv_timer_t* timer);
  static void on_delete(lv_event_t* e);
  lv_obj_t* rect(lv_obj_t* parent, lv_style_t* style, int col, int row, int cols, int rows);
  void draw_rows(lv_obj_t* parent, OwlEyes eyes, int first, int last);
  void recolor();
  void apply();

  int px_;
  OwlMood mood_;
  uint32_t step_ = 0;
  lv_obj_t* root_ = nullptr;
  lv_obj_t* eyes_ = nullptr;  // lignes 4 à 6, refaites quand les yeux changent
  lv_obj_t* z_[3] = {};       // barre du haut, diagonale, barre du bas
  lv_timer_t* timer_ = nullptr;
  lv_style_t styles_[7]{};  // une par lettre, dans l'ordre de kOwlColors
  lv_style_t z_style_{};
  bool has_pose_ = false;
  OwlPose pose_{};
};

}  // namespace beacon
