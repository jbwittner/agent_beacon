// page_agents.h — la page Agents du rond, dernier point de page : tous les
// agents en cours, ce qui attend d'abord (ordre du serveur), une ligne
// chacun avec la pastille de son fournisseur, son titre et son état ou le
// compte à rebours de sa demande ; « +N au repos » en bas. Sans la rubrique
// sessions (décochée dans la fiche), une ligne par fournisseur avec ses
// compteurs.
#pragma once

#include <lvgl.h>

#include <cstdint>

#include "link.h"
#include "protocol.h"
#include "ui/widgets.h"

namespace beacon::round_s3 {

class PageAgents {
 public:
  void build(lv_obj_t* parent, const Snapshot& s);
  void clear() { countdowns_.clear(); }
  // tick : comptes à rebours, sur place.
  void tick(const Link& link, uint64_t now_ms) { countdowns_.tick(link, now_ms); }

 private:
  Countdowns countdowns_;
};

}  // namespace beacon::round_s3
