// test_scenario.cpp — lecture des scénarios (host/scenario.h), même format et
// mêmes refus que server/internal/scenario.
#include "../host/scenario.h"

#include <dirent.h>

#include <algorithm>

#include "check.h"

using beacon::host::parse_scenario;
using beacon::host::Step;

namespace {

std::string error_of(std::string_view text) {
  std::vector<Step> steps;
  std::string error;
  CHECK(!parse_scenario(text, steps, error));
  return error;
}

}  // namespace

TEST(scenario_etapes) {
  std::vector<Step> steps;
  std::string error;
  CHECK(parse_scenario("// commentaire\n\n  {\"type\":\"snapshot\",\"seq\":1}  \r\n@wait 1500\n@shot vue-1\n"
                       "{\"type\":\"error\",\"text\":\"non\"}\n@quit",
                       steps, error));
  CHECK_EQ(error, std::string());
  CHECK_EQ(steps.size(), size_t(5));
  CHECK(steps[0].kind == Step::Kind::Send);
  CHECK_EQ(steps[0].line, 3);
  CHECK_EQ(steps[0].type, std::string("snapshot"));
  CHECK_EQ(steps[0].message, std::string("{\"type\":\"snapshot\",\"seq\":1}"));
  CHECK(steps[1].kind == Step::Kind::Wait);
  CHECK_EQ(steps[1].ms, uint64_t(1500));
  CHECK(steps[2].kind == Step::Kind::Shot);
  CHECK_EQ(steps[2].name, std::string("vue-1"));
  CHECK_EQ(steps[3].type, std::string("error"));
  CHECK(steps[4].kind == Step::Kind::Quit);
  CHECK_EQ(steps[4].line, 7);
}

TEST(scenario_silence) {
  std::vector<Step> steps;
  std::string error;
  CHECK(parse_scenario("{\"type\":\"snapshot\",\"seq\":1}\n@silence\n", steps, error));
  CHECK_EQ(steps.size(), size_t(2));
  CHECK(steps[1].kind == Step::Kind::Silence);
  CHECK_EQ(steps[1].line, 2);
}

TEST(scenario_refus) {
  CHECK_EQ(error_of("{\"type\":\"snapshot\""), std::string("ligne 1 : JSON invalide"));
  CHECK_EQ(error_of("\n{\"seq\":1}"), std::string("ligne 2 : message sans type"));
  CHECK_EQ(error_of("{\"type\":\"\"}"), std::string("ligne 1 : message sans type"));
  CHECK_EQ(error_of("@wait -5"), std::string("ligne 1 : @wait attend des millisecondes : \"-5\""));
  CHECK_EQ(error_of("@wait"), std::string("ligne 1 : @wait attend des millisecondes : \"\""));
  CHECK_EQ(error_of("@shot"), std::string("ligne 1 : @shot attend un nom"));
  CHECK_EQ(error_of("@toucher 10 10"), std::string("ligne 1 : commande inconnue @toucher (@wait, @shot, @touch, @drag, @silence, @quit)"));
  CHECK_EQ(error_of("bonjour"), std::string("ligne 1 : ni message JSON, ni commande @, ni commentaire //"));
}

// Chaque scénario du dépôt (displays/scenarios/*.txt) se lit aussi côté
// afficheur ; le serveur les vérifie de son côté.
TEST(scenario_fichiers_du_depot) {
  std::vector<std::string> names;
  if (DIR* d = opendir(SCENARIOS_DIR)) {
    while (dirent* e = readdir(d)) {
      std::string n = e->d_name;
      if (n.size() > 4 && n.compare(n.size() - 4, 4, ".txt") == 0) names.push_back(n);
    }
    closedir(d);
  }
  std::sort(names.begin(), names.end());
  CHECK(names.size() >= 2);
  for (const auto& name : names) {
    std::vector<Step> steps;
    std::string error;
    CHECK(parse_scenario(check::read_file(std::string(SCENARIOS_DIR) + "/" + name), steps, error));
    CHECK_EQ(error, std::string());
    CHECK(!steps.empty());
  }
}

TEST(scenario_touch) {
  std::vector<Step> steps;
  std::string error;
  CHECK(parse_scenario("@touch 240 30", steps, error));
  CHECK_EQ(steps.size(), size_t(1));
  CHECK(steps[0].kind == Step::Kind::Touch);
  CHECK_EQ(steps[0].x, 240);
  CHECK_EQ(steps[0].y, 30);
  for (const char* bad : {"@touch", "@touch 10", "@touch -1 5", "@touch a b", "@touch 1 2 3"}) {
    CHECK(error_of(bad).rfind("ligne 1 : @touch attend deux coordonnées : ", 0) == 0);
  }
  CHECK_EQ(error_of("@touch 10"), std::string("ligne 1 : @touch attend deux coordonnées : \"10\""));
}

TEST(scenario_drag) {
  std::vector<Step> steps;
  std::string error;
  CHECK(parse_scenario("@drag 196 500 600 510", steps, error));
  CHECK_EQ(steps.size(), size_t(1));
  CHECK(steps[0].kind == Step::Kind::Drag);
  CHECK(steps[0].x == 196 && steps[0].y == 500 && steps[0].x2 == 600 && steps[0].y2 == 510);
  for (const char* bad : {"@drag", "@drag 1 2", "@drag 1 2 3", "@drag 1 2 3 -4", "@drag 1 2 3 4 5"}) {
    CHECK(error_of(bad).rfind("ligne 1 : @drag attend quatre coordonnées : ", 0) == 0);
  }
}
