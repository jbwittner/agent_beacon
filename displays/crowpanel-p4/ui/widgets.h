// widgets.h — petits outils de mise en page partagés par les pages du
// CrowPanel : conteneurs sans défilement (les glissements doivent atteindre
// l'écran), étiquettes, recherches dans l'instantané.
#pragma once

#include <lvgl.h>

#include <functional>
#include <memory>
#include <string>
#include <string_view>
#include <vector>

#include "mascot_pose.h"
#include "protocol.h"

namespace beacon::crowpanel {

// box : conteneur nu (sans style, sans défilement, non cliquable).
lv_obj_t* box(lv_obj_t* parent);

// label : étiquette d'une police et d'une couleur ; width > 0 : une seule
// ligne de cette largeur, coupée par « … ».
lv_obj_t* label(lv_obj_t* parent, const lv_font_t* font, lv_color_t color, const std::string& text, int width = 0);

// join : parts non vides séparées par « · ».
std::string join(std::initializer_list<std::string_view> parts);

const Quota* quota_for(const Snapshot& s, std::string_view provider);
const Agent* agent_for(const Snapshot& s, std::string_view provider);
// mood_for : humeur de la mascotte d'un fournisseur.
Mood mood_for(const Snapshot& s, std::string_view provider);

// session_title : le titre d'une session, sinon son nom, sinon son id.
const std::string& session_title(const Session& x);

// state_color : couleur de l'état d'une session.
lv_color_t state_color(std::string_view state);

// Opener : ouvre le détail d'une session (notice_id vide) ou d'une
// notification.
using Opener = std::function<void(const std::string& session_id, const std::string& notice_id)>;

// Targets : objets d'une page qui ouvrent le détail quand on les touche.
// Possédé par la page, vidé avec elle (clear avant de vider le parent). Un
// glissement qui finit sur l'objet n'ouvre rien (LVGL envoie quand même un
// clic au relâcher).
class Targets {
 public:
  void set(Opener open) { open_ = std::move(open); }
  void attach(lv_obj_t* obj, std::string session_id, std::string notice_id = "");
  void clear() { items_.clear(); }

 private:
  struct Item {
    Targets* owner;
    std::string session, notice;
  };
  static void on_click(lv_event_t* e);
  Opener open_;
  std::vector<std::unique_ptr<Item>> items_;
};

}  // namespace beacon::crowpanel
