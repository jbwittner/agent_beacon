#pragma once
/* Son d'une notification d'agent : le buzzer de la carte ne fait que
 * marche/arrêt (une seule note), la sorte se reconnaît au nombre et à la
 * durée des bips.
 */
#include <stdint.h>
#include "core/model.h"

namespace beacon {

constexpr uint8_t kChimeMaxBeeps = 3;
// Silence entre deux bips d'un même motif.
constexpr uint16_t kChimeGapMs = 90;

// Motif : `count` bips, de `onMs[i]` millisecondes chacun.
struct Chime {
  uint8_t count = 0;
  uint16_t onMs[kChimeMaxBeeps] = {};
};

// Autorisation : 2 bips courts ; question : 1 bip court ; échec : 1 bip
// long ; tour terminé : 1 bip très court.
Chime chime_for(NoticeKind kind);

}  // namespace beacon
