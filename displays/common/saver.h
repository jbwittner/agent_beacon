// saver.h — l'économiseur d'un écran, sans LVGL : il s'allume quand aucun
// agent ne travaille ni n'attend et que personne n'a touché l'écran depuis
// un délai ; un toucher ou un agent actif l'éteint aussitôt et relance le
// délai. L'écran dessine son économiseur quand on() est vrai.
#pragma once

#include <cstdint>

#include "protocol.h"

namespace beacon {

constexpr uint64_t kSaverAfterMs = 300000;  // 5 min

class Saver {
 public:
  explicit Saver(uint64_t delay_ms = kSaverAfterMs) : delay_ms_(delay_ms) {}

  // update : à chaque tour de boucle ; active : un agent travaille ou
  // attend (any_active).
  void update(bool active, uint64_t now_ms);
  // touch : l'écran a été touché.
  void touch(uint64_t now_ms);
  bool on() const { return on_; }

 private:
  uint64_t delay_ms_;
  uint64_t since_ = 0;  // dernier toucher ou dernier agent actif
  bool on_ = false;
};

// any_active : un agent travaille ou attend une réponse (rubrique agents) ;
// un instantané vide (liaison perdue) n'en a pas.
bool any_active(const Snapshot& s);

}  // namespace beacon
