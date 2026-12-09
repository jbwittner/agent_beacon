// screen.h — mise en page du CrowPanel 10.1" (1024×600), la même sur la
// carte et dans le simulateur : elle ne connaît que LVGL et la liaison de
// displays/common, ni pilote, ni SDL, ni port.
//
// Page provisoire (S21) : état de la liaison et liste brute des sessions,
// le temps de choisir la vraie mise en page ; « Déconnecté » et le refus du
// serveur en plein écran par-dessus.
#pragma once

#include <lvgl.h>

#include <cstdint>

#include "link.h"

namespace beacon::crowpanel {

constexpr int kWidth = 1024;
constexpr int kHeight = 600;

class Screen {
 public:
  // Construit la page sur l'écran actif de l'affichage par défaut.
  Screen();
  Screen(const Screen&) = delete;
  Screen& operator=(const Screen&) = delete;

  // show : redessine ce qui a changé depuis le dernier appel (revision() de
  // la liaison) ; à appeler à chaque tour de boucle.
  void show(const Link& link);

 private:
  void draw(const Link& link);

  bool drawn_ = false;
  uint32_t revision_ = 0;
  lv_obj_t* status_ = nullptr;
  lv_obj_t* list_ = nullptr;
  lv_obj_t* footer_ = nullptr;
  lv_obj_t* overlay_ = nullptr;
  lv_obj_t* overlay_title_ = nullptr;
  lv_obj_t* overlay_text_ = nullptr;
};

}  // namespace beacon::crowpanel
