// page_quota.h — la page d'un fournisseur sur le rond : ses quotas en
// anneaux colorés par niveau (extérieur : première fenêtre, intérieur : la
// suivante), sa mascotte animée et son nom, ses agents en cours et qui
// attendent, les valeurs au centre et le minuteur de la prochaine mesure.
// Quota illisible (title du serveur) : son message à la place des valeurs.
#pragma once

#include <lvgl.h>

#include <memory>

#include "protocol.h"
#include "ui/mascot.h"

namespace beacon::round_s3 {

class PageQuota {
 public:
  void build(lv_obj_t* parent, const Snapshot& s, const Quota& q);
  // clear : avant de vider le parent (la mascotte arrête son minuteur).
  void clear() { mascot_.reset(); }

 private:
  std::unique_ptr<Mascot> mascot_;
};

}  // namespace beacon::round_s3
