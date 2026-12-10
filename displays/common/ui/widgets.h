// ui/widgets.h — petits outils de mise en page (LVGL) communs aux écrans :
// conteneurs sans défilement (les glissements doivent atteindre l'écran),
// étiquettes, recherches dans l'instantané, comptes à rebours. Jamais
// compilé par les tests C++ de displays/common (pas de LVGL).
#pragma once

#include <lvgl.h>

#include <functional>
#include <memory>
#include <string>
#include <string_view>
#include <vector>

#include "link.h"
#include "mascot_pose.h"
#include "protocol.h"

namespace beacon {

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

// clock_text : « 3:25 » (minutes:secondes), 0:00 au plus bas.
std::string clock_text(int64_t seconds);

// request_for : la demande en attente d'une session (permission d'abord) ;
// nullptr : aucune.
const Request* request_for(const Snapshot& s, std::string_view session_id);

// Countdowns : comptes à rebours d'une page (lignes, cartes qui attendent),
// mis à jour sur place à chaque tour sans redessiner la page (les
// mascottes ne repartent pas de zéro). Vidé avec la page.
class Countdowns {
 public:
  // add : label reçoit prefix + « 3:25 », bar (peut être nullptr) se vide
  // de since_s + remaining_s à 0. La demande de la session est relue à
  // chaque tour dans l'instantané courant (la liaison décompte depuis le
  // dernier reçu ; une demande peut en remplacer une autre sans que la page
  // soit redessinée).
  void add(lv_obj_t* label, lv_obj_t* bar, std::string prefix, const Session& x);
  void tick(const Link& link, uint64_t now_ms);
  void clear() { items_.clear(); }

 private:
  struct Item {
    lv_obj_t* label;
    lv_obj_t* bar;
    std::string prefix;
    std::string session_id;
  };
  std::vector<Item> items_;
};

// thin_bar : fine barre de compte à rebours (largeur, couleur), 0 à 1000.
lv_obj_t* thin_bar(lv_obj_t* parent, int width, lv_color_t color);

}  // namespace beacon
