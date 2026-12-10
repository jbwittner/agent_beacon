// page_tool.h — page d'un outil (Claude Code, opencode…), en style terminal
// (S32) : cadre des abonnements de l'outil (tools[].providers : grande
// mascotte, une barre en caractères par fenêtre, âge de la mesure,
// avertissement), puis cadre « sessions en cours · N » : trois lignes par
// session listée (actives, puis au repos depuis peu), « +N ». Pas de courbes.
#pragma once

#include <lvgl.h>

#include <memory>
#include <vector>

#include "protocol.h"
#include "ui/mascot.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

class PageTool {
 public:
  // Toucher une carte appelle open.
  void build(lv_obj_t* parent, const Snapshot& s, const Tool& tool, const Opener& open);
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
