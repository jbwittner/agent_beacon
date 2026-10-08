#pragma once
/* Logo Claude : la mascotte de Claude Code, le petit personnage pixel art du
 * terminal, 16 × 5 pixels, qui marche sur place et cligne des yeux.
 *
 * Il identifie Claude d'un coup d'œil (#4). Actif : orange et animé.
 * Inactif : gris et immobile, pattes au sol (pas de données à jour).
 */
#include <stdint.h>
#include <lvgl.h>

namespace beacon {

class ClaudeLogo {
 public:
  // Crée le logo dans `parent`. Un « pixel » du dessin mesure
  // pixelWidth × pixelHeight px (les pixels du terminal sont deux fois plus
  // hauts que larges). À appeler une seule fois.
  void create(lv_obj_t *parent, uint8_t pixelWidth, uint8_t pixelHeight);

  // Objet racine, pour le positionner ou le cacher.
  lv_obj_t *obj() const { return root_; }

  void set_active(bool active);

 private:
  static void on_timer(lv_timer_t *timer);
  lv_obj_t *make_pixel(lv_obj_t *parent, int col, int row, int cols);
  void draw_frame(uint32_t step);

  uint8_t pixelWidth_ = 0;
  uint8_t pixelHeight_ = 0;
  lv_style_t style_;  // partagé par tous les pixels : une couleur à changer
  lv_obj_t *root_ = nullptr;
  lv_obj_t *body_ = nullptr;
  lv_obj_t *lids_[2] = {};
  lv_obj_t *legs_[4] = {};
  lv_timer_t *timer_ = nullptr;
  uint32_t step_ = 0;
  bool active_ = true;
};

}  // namespace beacon
