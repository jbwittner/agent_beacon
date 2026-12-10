// beeps.h — sons du rond, sans matériel : son buzzer actif ne fait que
// marche / arrêt (une seule note), la sorte se reconnaît au nombre et à la
// durée des bips, repris de l'ancien rond (v1.4.0) : permission deux bips
// courts, question un bip court, échec un bip long, fin un bip très court.
// Sorte inconnue : silence. Le firmware allume le buzzer quand
// BeepPlayer::on() le dit, à chaque tour de boucle.
#pragma once

#include <cstdint>
#include <string_view>

namespace beacon {

constexpr int kMaxBeeps = 3;
constexpr uint32_t kBeepGapMs = 90;  // silence entre deux bips d'un motif

// Beeps : count bips de on_ms[i] millisecondes chacun.
struct Beeps {
  int count = 0;
  uint32_t on_ms[kMaxBeeps] = {};
};

// beeps_for : le motif d'une sorte de notification (« permission »,
// « question », « failed », « done ») ; aucun bip pour une autre.
Beeps beeps_for(std::string_view kind);

// BeepPlayer : où en est le motif en cours.
class BeepPlayer {
 public:
  // start : commence le motif de kind à now_ms ; remplace celui en cours.
  void start(std::string_view kind, uint64_t now_ms);
  // on : le buzzer doit être allumé à now_ms.
  bool on(uint64_t now_ms) const;
  // busy : le motif n'est pas fini à now_ms.
  bool busy(uint64_t now_ms) const;

 private:
  Beeps beeps_;
  uint64_t start_ = 0;
};

}  // namespace beacon
