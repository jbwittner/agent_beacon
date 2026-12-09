// page_all.h — page « Tout » du CrowPanel (l'accueil) : quotas de chaque
// fournisseur en pourcentage derrière sa mascotte, liste de tous les agents
// (qui attend d'abord, ordre du serveur), colonne des notifications.
#pragma once

#include <lvgl.h>

#include <memory>
#include <vector>

#include "protocol.h"
#include "ui/mascot.h"

namespace beacon::crowpanel {

class PageAll {
 public:
  // build : dessine la page dans parent (vide) ; clear avant de vider parent.
  void build(lv_obj_t* parent, const Snapshot& s);
  void clear() { mascots_.clear(); }

 private:
  std::vector<std::unique_ptr<Mascot>> mascots_;
};

}  // namespace beacon::crowpanel
