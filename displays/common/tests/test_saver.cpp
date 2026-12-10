// test_saver.cpp — économiseur (saver.h) : allumé après 5 min sans agent
// actif ni toucher, éteint par un toucher ou un agent qui travaille.
#include "../saver.h"

#include "check.h"

using beacon::Saver;

TEST(saver_allume_apres_cinq_minutes) {
  Saver s;
  s.update(false, 0);
  s.update(false, 299999);
  CHECK(!s.on());
  s.update(false, 300000);
  CHECK(s.on());
}

TEST(saver_toucher_repousse_et_eteint) {
  Saver s;
  s.touch(299000);
  s.update(false, 300000);
  CHECK(!s.on());
  s.update(false, 599000);
  CHECK(s.on());
  s.touch(600000);
  CHECK(!s.on());
  s.update(false, 899999);
  CHECK(!s.on());
}

TEST(saver_agent_actif_eteint) {
  Saver s(1000);
  s.update(false, 1000);
  CHECK(s.on());
  s.update(true, 1500);
  CHECK(!s.on());
  s.update(false, 2499);
  CHECK(!s.on());
  s.update(false, 2500);
  CHECK(s.on());
}

TEST(saver_agents_actifs_de_l_instantane) {
  beacon::Snapshot snap;
  CHECK(!beacon::any_active(snap));  // liaison perdue : instantané vide
  beacon::Agent a;
  a.provider = "claude";
  snap.agents.push_back(a);
  CHECK(!beacon::any_active(snap));
  snap.agents[0].waiting = 1;
  CHECK(beacon::any_active(snap));
  snap.agents[0].waiting = 0;
  snap.agents[0].running = 2;
  CHECK(beacon::any_active(snap));
}
