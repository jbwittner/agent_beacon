// test_mascot_pose.cpp — humeur et poses des mascottes (mascot_pose.h).
#include "../mascot_pose.h"

#include "check.h"

using beacon::Mood;

namespace {

beacon::Quota quota_at(const char* level) {
  beacon::Quota q;
  q.windows.push_back({});
  q.windows[0].level = level;
  return q;
}

}  // namespace

TEST(mascotte_humeur_priorites) {
  beacon::Agent w;
  w.activity = "waiting";
  beacon::Agent r;
  r.activity = "running";
  beacon::Agent idle;
  idle.activity = "idle";
  beacon::Quota ok = quota_at("normal");
  beacon::Quota crit = quota_at("critical");
  beacon::Quota stale = quota_at("normal");
  stale.stale = true;
  beacon::Quota absent = quota_at("absent");
  CHECK(beacon::mood_of(&w, &crit) == Mood::Waiting);
  CHECK(beacon::mood_of(&r, &crit) == Mood::Critical);
  CHECK(beacon::mood_of(&r, &stale) == Mood::Grey);
  CHECK(beacon::mood_of(&r, &absent) == Mood::Grey);
  CHECK(beacon::mood_of(&r, nullptr) == Mood::Grey);
  CHECK(beacon::mood_of(&r, &ok) == Mood::Moving);
  CHECK(beacon::mood_of(&idle, &ok) == Mood::Still);
  CHECK(beacon::mood_of(nullptr, &ok) == Mood::Still);
}

TEST(mascotte_poses_claude) {
  beacon::ClaudePose p = beacon::claude_pose(19, Mood::Moving);
  CHECK_EQ(p.phase, 3);
  CHECK(p.blink);
  CHECK(!p.bang);
  CHECK(!beacon::claude_pose(18, Mood::Moving).blink);
  beacon::ClaudePose w0 = beacon::claude_pose(0, Mood::Waiting), w3 = beacon::claude_pose(3, Mood::Waiting);
  CHECK(w0.bang);
  CHECK(!w3.bang);
  CHECK_EQ(w0.phase, 0);
  CHECK(!w0.blink);
  beacon::ClaudePose s = beacon::claude_pose(5, Mood::Grey);
  CHECK_EQ(s.phase, 0);
  CHECK(!s.blink);
  CHECK(!s.bang);
}

TEST(mascotte_poses_copilot) {
  CHECK_EQ(beacon::copilot_pose(27, Mood::Moving).shift, 0);
  CHECK_EQ(beacon::copilot_pose(28, Mood::Moving).shift, -1);
  CHECK_EQ(beacon::copilot_pose(34, Mood::Moving).shift, 1);
  CHECK_EQ(beacon::copilot_pose(39, Mood::Waiting).shift, 1);
  CHECK(beacon::copilot_pose(24, Mood::Moving).blink);
  CHECK(beacon::copilot_pose(7, Mood::Critical).angry);
  CHECK(!beacon::copilot_pose(7, Mood::Moving).angry);
  CHECK_EQ(beacon::copilot_pose(30, Mood::Still).shift, 0);
  CHECK(beacon::mascot_kind("claude") == beacon::MascotKind::Claude);
  CHECK(beacon::mascot_kind("copilot") == beacon::MascotKind::Copilot);
  CHECK(beacon::mascot_kind("openai") == beacon::MascotKind::Other);
}
