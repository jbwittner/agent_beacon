// saver_view.h — l'économiseur du rond (sur lv_layer_top, sous les
// notifications) : cadran sombre, heure au centre, quotas en discret, les
// mascottes de Claude et de Copilot qui font le tour du cadran, l'une en
// face de l'autre, et le hibou qui dort sous l'heure. Il absorbe le toucher
// qui le réveille (rien dessous ne le reçoit). Quand l'allumer :
// displays/common/saver.h.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <memory>
#include <string>

#include "protocol.h"
#include "ui/mascot.h"
#include "ui/owl.h"

namespace beacon::round_s3 {

constexpr uint32_t kSaverLapMs = 60000;  // un tour du cadran par minute
constexpr int kSaverRadius = 192;       // cercle que suivent les mascottes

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
  void walker(MascotKind kind, int pw, int ph, int32_t start_deg10, std::unique_ptr<Mascot>& out);

  lv_obj_t* root_ = nullptr;
  lv_obj_t* clock_ = nullptr;
  lv_obj_t* quotas_ = nullptr;
  std::unique_ptr<Mascot> claude_, copilot_;
  std::unique_ptr<Owl> owl_;
};

// saver_quotas : « Claude 17 % · Copilot 86 % » (première fenêtre de chaque
// fournisseur ; « — » sans valeur lisible).
std::string saver_quotas(const Snapshot& s);

}  // namespace beacon::round_s3
