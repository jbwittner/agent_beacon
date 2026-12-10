// saver_view.h — l'économiseur du CrowPanel (sur lv_layer_top), en style
// terminal (S33) : fond Sobre, heure HH:MM à chasse fixe en 48 px, « Claude
// 62 % · Copilot 40 % » en discret, le hibou qui dort à gauche de l'heure,
// les mascottes de Claude et de Copilot qui traversent l'écran lentement. Il
// absorbe le toucher qui le réveille (rien dessous ne le reçoit). Quand
// l'allumer : displays/common/saver.h.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <memory>
#include <string>

#include "protocol.h"
#include "ui/mascot.h"
#include "ui/owl.h"

namespace beacon::crowpanel {

class SaverView {
 public:
  explicit SaverView(lv_obj_t* layer);
  ~SaverView();
  SaverView(const SaverView&) = delete;
  SaverView& operator=(const SaverView&) = delete;

  // show : allume (mascottes lancées la première fois) et met à jour
  // l'heure (secondes depuis minuit, -1 : rien) et les quotas.
  void show(const Snapshot& s, int64_t clock_s);
  void hide();
  bool shown() const { return !lv_obj_has_flag(root_, LV_OBJ_FLAG_HIDDEN); }

 private:
  void walker(MascotKind kind, int pw, int ph, int y, uint32_t duration_ms, std::unique_ptr<Mascot>& out);

  lv_obj_t* root_ = nullptr;
  lv_obj_t* clock_ = nullptr;
  lv_obj_t* quotas_ = nullptr;
  std::unique_ptr<Mascot> claude_, copilot_;
  std::unique_ptr<Owl> owl_;
};

}  // namespace beacon::crowpanel
