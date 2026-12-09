// page_tool.h — page d'un outil (Claude Code, opencode…) : mascotte en grand
// et quotas en barres des fournisseurs de l'outil (tools[].providers), puis
// les cartes de ses sessions, trois colonnes, au plus six et « +N ».
#pragma once

#include <lvgl.h>

#include <memory>
#include <vector>

#include "protocol.h"
#include "ui/mascot.h"

namespace beacon::crowpanel {

class PageTool {
 public:
  void build(lv_obj_t* parent, const Snapshot& s, const Tool& tool);
  void clear() { mascots_.clear(); }

 private:
  std::vector<std::unique_ptr<Mascot>> mascots_;
};

}  // namespace beacon::crowpanel
