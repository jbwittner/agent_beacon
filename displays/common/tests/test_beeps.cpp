// test_beeps.cpp — bips du rond (beeps.h) : motif de chaque sorte, comme
// l'ancien rond, déroulé dans le temps, silence pour une sorte inconnue.
#include "../beeps.h"

#include "check.h"

using beacon::BeepPlayer;
using beacon::beeps_for;

TEST(bips_motifs_de_l_ancien_rond) {
  auto p = beeps_for("permission");
  CHECK_EQ(p.count, 2);
  CHECK_EQ(p.on_ms[0], uint32_t(80));
  CHECK_EQ(p.on_ms[1], uint32_t(80));
  CHECK_EQ(beeps_for("question").count, 1);
  CHECK_EQ(beeps_for("question").on_ms[0], uint32_t(80));
  CHECK_EQ(beeps_for("failed").on_ms[0], uint32_t(400));
  CHECK_EQ(beeps_for("done").on_ms[0], uint32_t(40));
  CHECK_EQ(beeps_for("autre").count, 0);
  CHECK_EQ(beeps_for("").count, 0);
}

TEST(bips_deroules_dans_le_temps) {
  BeepPlayer b;
  CHECK(!b.on(0) && !b.busy(0));  // rien de commencé
  b.start("permission", 1000);
  CHECK(!b.on(999));
  CHECK(b.on(1000) && b.on(1079));
  CHECK(!b.on(1080) && !b.on(1169));  // silence de 90 ms
  CHECK(b.on(1170) && b.on(1249));
  CHECK(!b.on(1250) && !b.on(5000));
  CHECK(b.busy(1249) && !b.busy(1250));
}

TEST(bips_remplaces_et_inconnus) {
  BeepPlayer b;
  b.start("failed", 0);
  CHECK(b.on(300));
  b.start("done", 300);  // remplace l'échec
  CHECK(b.on(339) && !b.on(340) && !b.on(399));
  b.start("inconnue", 500);
  CHECK(!b.on(500) && !b.busy(500));
}
