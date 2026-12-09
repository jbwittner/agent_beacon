#include "mascot_pose.h"

namespace beacon {

MascotKind mascot_kind(std::string_view provider) {
  if (provider == "claude") return MascotKind::Claude;
  if (provider == "copilot") return MascotKind::Copilot;
  return MascotKind::Other;
}

namespace {

// readable : au moins une fenêtre lue (niveau normal, warning ou critical).
bool readable(const Quota& q) {
  for (const auto& w : q.windows) {
    if (w.level == "normal" || w.level == "warning" || w.level == "critical") return true;
  }
  return false;
}

bool critical(const Quota& q) {
  for (const auto& w : q.windows) {
    if (w.level == "critical") return true;
  }
  return false;
}

}  // namespace

Mood mood_of(const Agent* agent, const Quota* quota) {
  if (agent && agent->activity == "waiting") return Mood::Waiting;
  if (quota && critical(*quota)) return Mood::Critical;
  if (!quota || quota->stale || !readable(*quota)) return Mood::Grey;
  if (agent && agent->activity == "running") return Mood::Moving;
  return Mood::Still;
}

ClaudePose claude_pose(uint32_t step, Mood mood) {
  ClaudePose p;
  if (mood == Mood::Moving) {
    p.phase = int(step % 4);
    p.blink = step % 20 == 19;
  } else if (mood == Mood::Waiting) {
    p.bang = (step / 3) % 2 == 0;
  }
  return p;
}

CopilotPose copilot_pose(uint32_t step, Mood mood) {
  CopilotPose p;
  if (mood == Mood::Moving || mood == Mood::Waiting) {
    uint32_t g = step % 40;
    p.shift = g >= 34 ? 1 : g >= 28 ? -1 : 0;
    p.blink = step % 25 == 24;
  } else if (mood == Mood::Critical) {
    p.angry = true;
  }
  return p;
}

}  // namespace beacon
