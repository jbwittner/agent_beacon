// screen.h — mise en page de l'écran rond 2,1" (480×480), la même sur la
// carte et dans le simulateur : elle ne connaît que LVGL et displays/common,
// ni pilote, ni SDL, ni port.
//
// Une page par fournisseur de la rubrique quotas (Claude, Copilot, puis les
// autres), puis la page Agents ; points de page en haut, un glissement
// horizontal passe à la voisine (sans boucler). La page choisie reste
// jusqu'au glissement suivant, comme sur l'ancien rond ; elle ne revient à
// la première que si elle disparaît de l'instantané. En pause, un anneau de
// points orange au bord.
//
// Par-dessus les pages : les notifications en plein écran (NoticeView, un
// appui = la suivante), le message du serveur (un appui le masque), et hors
// liaison l'écran de démarrage (version, identifiant) jusqu'au premier
// instantané, « Déconnecté » ou le refus du serveur (Cover). Économiseur
// (SaverView, sous les notifications) après 5 min sans agent actif ni
// toucher ; un toucher, un agent actif ou une notification le réveille.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <functional>
#include <memory>
#include <string>

#include "link.h"
#include "cover.h"
#include "notice_view.h"
#include "page_agents.h"
#include "page_quota.h"
#include "pager.h"
#include "saver.h"
#include "saver_view.h"

namespace beacon::round_s3 {

class Screen {
 public:
  // Construit l'écran sur l'écran actif de l'affichage par défaut.
  Screen();
  Screen(const Screen&) = delete;
  Screen& operator=(const Screen&) = delete;

  // show : à chaque tour de boucle ; redessine ce qui a changé (instantané,
  // état de la liaison, page) et prend le son et le résultat de la liaison.
  void show(Link& link, uint64_t now_ms);

  // Rappels du simulateur (et plus tard du firmware : buzzer) : son à jouer,
  // résultat d'un acquittement.
  std::function<void(const std::string& kind)> on_sound;
  std::function<void(const Result& r)> on_result;

  // saver_on : l'économiseur est montré (le firmware baisse alors le
  // rétroéclairage).
  bool saver_on() const { return saver_shown_; }

 private:
  static void on_gesture(lv_event_t* e);
  void draw(const Link& link);
  void draw_dots();
  void show_covers(const Link& link);

  Pager pager_{Pager::kNever};
  uint64_t now_ = 0;
  bool drawn_ = false;
  uint32_t revision_ = 0;
  std::string digest_;  // contenu de la page dessinée : on ne redessine que s'il change
  bool dirty_ = false;  // page changée par un glissement
  bool ever_linked_ = false;  // relié au moins une fois : sinon l'écran de démarrage

  lv_obj_t* content_ = nullptr;  // la page
  lv_obj_t* dots_ = nullptr;     // points de page
  lv_obj_t* pause_ = nullptr;    // anneau de points orange, en pause
  std::unique_ptr<SaverView> saver_view_;  // sur lv_layer_top, dans cet ordre
  std::unique_ptr<NoticeView> notices_;
  std::unique_ptr<Cover> message_;
  std::unique_ptr<Cover> full_;
  bool message_tapped_ = false;
  std::string message_hidden_;      // message masqué par un appui (revient s'il change)
  std::string provider_ = "claude";  // fournisseur de la dernière page montrée
  Saver saver_;
  bool saver_shown_ = false;
  PageQuota quota_;
  PageAgents agents_;
};

}  // namespace beacon::round_s3
