// screen.h — mise en page de l'écran rond 2,1" (480×480), la même sur la
// carte et dans le simulateur : elle ne connaît que LVGL et displays/common,
// ni pilote, ni SDL, ni port.
//
// Une page par fournisseur de la rubrique quotas (Claude, Copilot, puis les
// autres), puis la page Agents ; points de page en haut, un glissement
// horizontal passe à la voisine (sans boucler). La page choisie reste
// jusqu'au glissement suivant, comme sur l'ancien rond ; elle ne revient à
// la première que si elle disparaît de l'instantané. En pause, un anneau de
// points orange au bord. Hors liaison, plein écran : démarrage (modèle,
// firmware, identifiant), « Déconnecté », refus du serveur.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <functional>
#include <string>

#include "link.h"
#include "page_agents.h"
#include "page_quota.h"
#include "pager.h"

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

 private:
  static void on_gesture(lv_event_t* e);
  void draw(const Link& link);
  void draw_dots();
  void full_screen(const char* title, const std::string& text);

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
  lv_obj_t* overlay_ = nullptr;
  lv_obj_t* overlay_title_ = nullptr;
  lv_obj_t* overlay_text_ = nullptr;
  PageQuota quota_;
  PageAgents agents_;
};

}  // namespace beacon::round_s3
