// mascot_pose.h — les mascottes de Claude (Claude Code) et de Copilot
// (Copilot CLI), sans LVGL : humeur d'après ce que dit le serveur, et pose
// de chaque image. Le dessin (displays/common/ui/mascot.*) applique la pose.
//
// L'humeur choisit seulement une apparence d'après des conclusions du
// serveur (activité des agents, niveaux des quotas), aucun seuil ici.
// Animations reprises de l'ancien rond (v1.4.0).
#pragma once

#include <cstdint>
#include <string_view>

#include "protocol.h"

namespace beacon {

enum class MascotKind { Claude, Copilot, Other };

// mascot_kind : mascotte d'un fournisseur ; Other : pas de mascotte
// (pastille neutre).
MascotKind mascot_kind(std::string_view provider);

enum class Mood {
  Still,     // aucun agent ne tourne : immobile
  Moving,    // un agent travaille : marche (Claude), regarde de côté (Copilot)
  Waiting,   // un agent attend une réponse : « ! » (Claude)
  Critical,  // une fenêtre de quota critique : yeux plissés en rouge (Copilot)
  Grey,      // mesure du quota périmée ou absente : grise et immobile
};

// mood_of : l'humeur d'un fournisseur ; agent et quota peuvent manquer.
// Attend > critique > grise > travaille > immobile.
Mood mood_of(const Agent* agent, const Quota* quota);

constexpr uint32_t kClaudeFrameMs = 150;   // une image de la mascotte Claude
constexpr uint32_t kCopilotFrameMs = 100;  // une image de la mascotte Copilot

// ClaudePose : phase de marche (0 à 3 ; 1 et 3 : une paire de pattes levée,
// le corps monte), paupières fermées, « ! » allumé.
struct ClaudePose {
  int phase = 0;
  bool blink = false;
  bool bang = false;
};
ClaudePose claude_pose(uint32_t step, Mood mood);

// CopilotPose : décalage des yeux (-1 gauche, 0, 1 droite), clignement,
// yeux plissés en rouge.
struct CopilotPose {
  int shift = 0;
  bool blink = false;
  bool angry = false;
};
CopilotPose copilot_pose(uint32_t step, Mood mood);

}  // namespace beacon
