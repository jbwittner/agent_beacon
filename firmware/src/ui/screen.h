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
#include "ui/claude_logo.h"
#include "ui/copilot_logo.h"

namespace beacon {

class BeaconScreen {
 public:
  using TouchHandler = void (*)();
  // `forward` : glissement vers la gauche (page suivante).
  using SwipeHandler = void (*)(bool forward);

  // Construit l'interface sur `screen` (en général lv_scr_act()), après en
  // avoir retiré tout contenu existant.
  void build(lv_obj_t *screen);

  // Appelé à chaque appui bref n'importe où sur l'écran (acquittement).
  void set_touch_handler(TouchHandler handler) { touchHandler_ = handler; }

  // Appelé à chaque glissement horizontal sur l'écran (changement de
  // fournisseur) ; l'appui qui glisse n'est pas un appui bref.
  void set_swipe_handler(SwipeHandler handler) { swipeHandler_ = handler; }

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
    lv_obj_t *count;  // compteur « 2 371 / 6 000 » ; nullptr si la fenêtre n'en a pas
  };

  void build_quota_view(lv_obj_t *parent);
  void build_month_view(lv_obj_t *parent);
  void build_footer(lv_obj_t *parent);
  void build_status_view(lv_obj_t *parent);
  void build_notification_view(lv_obj_t *parent);
  void build_message_view(lv_obj_t *parent);
  void render_identity(const ScreenView &view, bool onColor);
  void set_background(uint32_t rgb);
  void render_notification(const NotificationView &view);
  void render_footer(const ScreenView &view);
  void render_page_dots(const ScreenView &view);
  void render_window(WindowWidgets &widgets, const WindowView &view);
  static uint32_t arc_color(const WindowWidgets &widgets, Tone tone);
  static void on_clicked(lv_event_t *event);
  static void on_gesture(lv_event_t *event);

  TouchHandler touchHandler_ = nullptr;
  SwipeHandler swipeHandler_ = nullptr;

  // Fond de l'écran : sombre, ou la couleur d'une notification.
  lv_obj_t *screen_ = nullptr;
  uint32_t background_ = 0;

  // En-tête : logo du fournisseur (un seul visible) + son nom.
  ClaudeLogo claudeLogo_;
  CopilotLogo copilotLogo_;
  lv_obj_t *header_ = nullptr;
  lv_obj_t *providerName_ = nullptr;
  lv_obj_t *agentsBadge_ = nullptr;  // agents en cours, après le nom
  bool headerOnColor_ = false;       // en-tête sur pastille sombre (notification)

  // Points de page au-dessus de l'en-tête : un par fournisseur.
  lv_obj_t *pageDots_ = nullptr;
  lv_obj_t *pageDot_[kProviderCount] = {};

  // Claude : deux anneaux.
  lv_obj_t *quotaView_ = nullptr;
  WindowWidgets fiveHour_ = {};
  WindowWidgets sevenDay_ = {};

  // Copilot : l'anneau extérieur seul, partagé avec fiveHour_.
  lv_obj_t *monthView_ = nullptr;
  WindowWidgets month_ = {};

  // Bas d'écran des deux vues de quotas.
  lv_obj_t *footer_ = nullptr;
  lv_obj_t *refresh_ = nullptr;  // minuteur, âge
  lv_obj_t *testBadge_ = nullptr;
  bool testBadgeLowered_ = false;  // bandeau placé sous la ligne du bas

  lv_obj_t *statusView_ = nullptr;
  lv_obj_t *statusTitle_ = nullptr;
  lv_obj_t *statusDetail_ = nullptr;

  // Notification d'agent : tout l'écran dans sa couleur, sans anneau.
  lv_obj_t *notificationView_ = nullptr;
  lv_obj_t *noticeTitle_ = nullptr;
  lv_obj_t *noticeProject_ = nullptr;
  lv_obj_t *noticeSession_ = nullptr;
  lv_obj_t *noticeSince_ = nullptr;
  lv_obj_t *noticeMore_ = nullptr;  // « +2 » : autres notifications

  // Message plein écran de l'hôte : titre et texte, sans anneau.
  lv_obj_t *messageView_ = nullptr;
  lv_obj_t *messageTitle_ = nullptr;
  lv_obj_t *messageText_ = nullptr;
};

}  // namespace beacon
