#pragma once
/* Logo Copilot en pixel art, dans le style du logo Claude (claude_logo.h) : la tête
 * aux lunettes et au masque, 16 × 10 pixels, qui cligne des yeux et regarde
 * de côté.
 *
 * Il identifie Copilot d'un coup d'œil (#5). Actif : violet et animé.
 * Inactif : gris et immobile, regard droit (pas de données à jour).
 */
#include <stdint.h>
#include <lvgl.h>

namespace beacon {

class CopilotLogo {
 public:
  // Crée le logo dans `parent`. Un « pixel » du dessin mesure
  // pixelSize × pixelSize px. À appeler une seule fois.
  void create(lv_obj_t *parent, uint8_t pixelSize);

  // Objet racine, pour le positionner ou le cacher.
  lv_obj_t *obj() const { return root_; }

  void set_active(bool active);

 private:
  static void on_timer(lv_timer_t *timer);
  lv_obj_t *make_pixel(int col, int row, int cols, int rows);
  void draw_frame(uint32_t step);

  uint8_t pixelSize_ = 0;
  lv_style_t style_;  // partagé par tous les pixels : une couleur à changer
  lv_obj_t *root_ = nullptr;
  lv_obj_t *eyes_[2] = {};
  lv_timer_t *timer_ = nullptr;
  uint32_t step_ = 0;
  int shift_ = 0;  // décalage courant des yeux, en pixels du dessin
  bool active_ = true;
};

}  // namespace beacon
