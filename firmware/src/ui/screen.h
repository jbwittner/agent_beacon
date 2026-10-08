#pragma once
/* Écran LVGL du Beacon : construit les objets une fois, puis affiche
 * fidèlement chaque ScreenView qu'on lui donne.
 *
 * Aucune décision ici : quoi afficher est calculé par core/view_model.
 * Cette classe ne fait que le placement, les polices et les couleurs.
 * Toutes les méthodes s'appellent depuis la tâche qui fait tourner LVGL.
 */
#include <lvgl.h>
#include "core/view_model.h"
#include "ui/mascot.h"

namespace beacon {

class BeaconScreen {
 public:
  // Construit l'interface sur `screen` (en général lv_scr_act()), après en
  // avoir retiré tout contenu existant.
  void build(lv_obj_t *screen);

  // Met l'écran en conformité avec `view`. Ne touche que ce qui a changé :
  // l'écran étant redessiné entièrement à chaque modification (full_refresh),
  // un rendu sans changement ne coûte rien.
  void render(const ScreenView &view);

 private:
  // Objets d'une fenêtre de quota.
  struct WindowWidgets {
    uint32_t color;  // couleur quand la donnée est disponible
    lv_obj_t *arc;
    lv_obj_t *value;
    lv_obj_t *caption;
    lv_obj_t *reset;
  };

  void build_quota_view(lv_obj_t *parent);
  void build_status_view(lv_obj_t *parent);
  void render_window(WindowWidgets &widgets, const WindowView &view);
  static uint32_t arc_color(const WindowWidgets &widgets, Tone tone);

  Mascot mascot_;
  lv_obj_t *header_ = nullptr;        // mascotte + nom du fournisseur
  lv_obj_t *providerName_ = nullptr;

  lv_obj_t *quotaView_ = nullptr;
  WindowWidgets fiveHour_ = {};
  WindowWidgets sevenDay_ = {};
  lv_obj_t *refresh_ = nullptr;  // bas d'écran : minuteur, âge
  lv_obj_t *testBadge_ = nullptr;
  bool testBadgeLowered_ = false;  // bandeau placé sous la ligne du bas

  lv_obj_t *statusView_ = nullptr;
  lv_obj_t *statusTitle_ = nullptr;
  lv_obj_t *statusDetail_ = nullptr;
};

}  // namespace beacon
