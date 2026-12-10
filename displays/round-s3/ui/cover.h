// cover.h — un plein écran du rond, par-dessus les pages : mascottes en
// haut, un titre et un texte qui passe à la ligne au centre, les fonds des
// anneaux au besoin, une indication en bas. Sert à l'écran de démarrage, au
// message du serveur, à « Déconnecté » et au refus. Ne redessine que si son
// contenu change (les mascottes ne repartent pas de zéro).
#pragma once

#include <lvgl.h>

#include <functional>
#include <memory>
#include <string>
#include <utility>
#include <vector>

#include "mascot_pose.h"
#include "ui/mascot.h"

namespace beacon::round_s3 {

struct CoverContent {
  std::vector<std::pair<MascotKind, Mood>> mascots;
  bool rings = false;  // fonds des deux anneaux (Déconnecté, refus : rien n'est mesuré)
  std::string title, text, hint;
};

class Cover {
 public:
  // Construit le plein écran, caché, sur parent ; il absorbe les touchers
  // (rien ne change dessous) et appelle on_tap pour un appui (pas pour la
  // fin d'un glissement).
  explicit Cover(lv_obj_t* parent);
  Cover(const Cover&) = delete;
  Cover& operator=(const Cover&) = delete;

  void show(const CoverContent& c);
  void hide();
  bool shown() const { return !lv_obj_has_flag(root_, LV_OBJ_FLAG_HIDDEN); }

  std::function<void()> on_tap;

 private:
  static void on_click(lv_event_t* e);

  lv_obj_t* root_ = nullptr;
  lv_obj_t* rings_[2] = {};
  lv_obj_t* mascots_row_ = nullptr;
  lv_obj_t* title_ = nullptr;
  lv_obj_t* text_ = nullptr;
  lv_obj_t* hint_ = nullptr;
  std::vector<std::unique_ptr<Mascot>> mascots_;
  std::string key_;  // contenu dessiné
};

}  // namespace beacon::round_s3
