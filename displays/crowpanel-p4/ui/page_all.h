// page_all.h — page « Tout » du CrowPanel (l'accueil), en style terminal :
// cadre des quotas (le hibou d'Agent Beacon, puis une seule ligne : chaque
// fournisseur et le pourcentage de chaque fenêtre ; barres et remises à zéro
// sur la page de l'outil), cadre des agents en cours (qui attend d'abord,
// ordre du serveur ; les sessions au repos sont seulement comptées dans la
// barre d'état), cadre des notifications.
#pragma once

#include <lvgl.h>

#include <memory>

#include "protocol.h"
#include "ui/owl.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

class PageAll {
 public:
  // build : dessine la page dans parent (vide) ; clear avant de vider parent.
  // Toucher une ligne d'agent ou une notification appelle open.
  void build(lv_obj_t* parent, const Snapshot& s, const Opener& open);
  void clear() {
    owl_.reset();
    targets_.clear();
    countdowns_.clear();
  }
  // tick : comptes à rebours, sur place.
  void tick(const Link& link, uint64_t now_ms) { countdowns_.tick(link, now_ms); }

 private:
  std::unique_ptr<Owl> owl_;
  Targets targets_;  // lignes, cartes et notifications qui ouvrent le détail
  Countdowns countdowns_;
};

}  // namespace beacon::crowpanel
