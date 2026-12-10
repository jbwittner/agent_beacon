// page_all.h — page « Tout » du CrowPanel (l'accueil) : quotas de chaque
// fournisseur en pourcentage derrière sa mascotte, liste de tous les agents
// (qui attend d'abord, ordre du serveur), colonne des notifications.
#pragma once

#include <lvgl.h>

#include <memory>
#include <vector>

#include "protocol.h"
#include "ui/mascot.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

class PageAll {
 public:
  // build : dessine la page dans parent (vide) ; clear avant de vider parent.
  // Toucher une ligne d'agent ou une notification appelle open.
  void build(lv_obj_t* parent, const Snapshot& s, const Opener& open);
  void clear() {
    mascots_.clear();
    targets_.clear();
    countdowns_.clear();
  }
  // tick : comptes à rebours, sur place.
  void tick(const Link& link, uint64_t now_ms) { countdowns_.tick(link, now_ms); }

 private:
  std::vector<std::unique_ptr<Mascot>> mascots_;
  Targets targets_;  // lignes, cartes et notifications qui ouvrent le détail
  Countdowns countdowns_;
};

}  // namespace beacon::crowpanel
