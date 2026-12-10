// test_owl_pose.cpp — poses du hibou (owl_pose.h) et égalité avec le dessin
// de référence displays/common/hibou.txt.
#include <cstdio>
#include <map>
#include <string>
#include <vector>

#include "../owl_pose.h"
#include "check.h"

#ifndef HIBOU_FILE
#error "HIBOU_FILE (chemin de displays/common/hibou.txt) doit être défini à la compilation"
#endif

using beacon::OwlEyes;
using beacon::OwlMood;

namespace {

// sections : lit hibou.txt — « # » commentaire, lignes vides, « \r » et
// espaces de fin ignorés ; une section par « [nom] ».
std::map<std::string, std::vector<std::string>> sections(const std::string& text) {
  std::map<std::string, std::vector<std::string>> out;
  std::string current;
  size_t start = 0;
  while (start <= text.size()) {
    size_t end = text.find('\n', start);
    if (end == std::string::npos) end = text.size();
    std::string line = text.substr(start, end - start);
    start = end + 1;
    while (!line.empty() && (line.back() == '\r' || line.back() == ' ' || line.back() == '\t')) line.pop_back();
    if (line.empty() || line[0] == '#') continue;
    if (line.front() == '[' && line.back() == ']') {
      current = line.substr(1, line.size() - 2);
      continue;
    }
    out[current].push_back(line);
  }
  return out;
}

std::string hex(uint32_t rgb) {
  char buf[8];
  std::snprintf(buf, sizeof buf, "%06X", unsigned(rgb));
  return buf;
}

std::vector<std::string> colors(const beacon::OwlColor (&c)[7]) {
  std::vector<std::string> out;
  for (const auto& e : c) out.push_back(std::string(1, e.key) + " " + hex(e.rgb));
  return out;
}

std::string crlf(const std::string& text) {
  std::string out = "\r\n";
  for (char c : text) {
    if (c == '\n') out += "\r\n\r\n";
    else out += c;
  }
  return out;
}

void check_against(const std::map<std::string, std::vector<std::string>>& s) {
  auto open = beacon::owl_rows(OwlEyes::Open);
  CHECK_EQ(s.at("grille").size(), size_t(beacon::kOwlRows));
  for (int i = 0; i < beacon::kOwlRows; ++i) CHECK_EQ(std::string(open[i]), s.at("grille")[i]);
  CHECK(colors(beacon::kOwlColors) == s.at("couleurs"));
  CHECK(colors(beacon::kOwlGreyColors) == s.at("gris"));
  auto closed = beacon::owl_rows(OwlEyes::Closed);
  std::vector<std::string> ferme;
  for (int i : {4, 5, 6}) ferme.push_back(std::to_string(i) + " " + std::string(closed[i]));
  CHECK(ferme == s.at("ferme"));
  CHECK(std::vector<std::string>{"5 " + std::string(beacon::owl_rows(OwlEyes::Left)[5])} == s.at("gauche"));
  CHECK(std::vector<std::string>{"5 " + std::string(beacon::owl_rows(OwlEyes::Right)[5])} == s.at("droite"));
}

}  // namespace

TEST(hibou_veille_cycle) {
  // Yeux ouverts dès l'apparition ; clignement en fin de boucle (38–39).
  CHECK(beacon::owl_pose(0, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(37, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(38, OwlMood::Awake).eyes == OwlEyes::Closed);
  CHECK(beacon::owl_pose(39, OwlMood::Awake).eyes == OwlEyes::Closed);
  CHECK(beacon::owl_pose(2, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(13, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(14, OwlMood::Awake).eyes == OwlEyes::Left);
  CHECK(beacon::owl_pose(19, OwlMood::Awake).eyes == OwlEyes::Left);
  CHECK(beacon::owl_pose(20, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(26, OwlMood::Awake).eyes == OwlEyes::Right);
  CHECK(beacon::owl_pose(31, OwlMood::Awake).eyes == OwlEyes::Right);
  CHECK(beacon::owl_pose(32, OwlMood::Awake).eyes == OwlEyes::Open);
  CHECK(beacon::owl_pose(78, OwlMood::Awake).eyes == OwlEyes::Closed);  // boucle
  CHECK_EQ(beacon::owl_pose(14, OwlMood::Awake).z, 0);
}

TEST(hibou_dort_z) {
  // Yeux fermés partout ; z 1 (0–4), 2 (5–9), 3 (10–14), 1 à 15.
  for (uint32_t s : {0u, 4u, 5u, 9u, 10u, 14u, 15u}) CHECK(beacon::owl_pose(s, OwlMood::Asleep).eyes == OwlEyes::Closed);
  CHECK_EQ(beacon::owl_pose(0, OwlMood::Asleep).z, 1);
  CHECK_EQ(beacon::owl_pose(4, OwlMood::Asleep).z, 1);
  CHECK_EQ(beacon::owl_pose(5, OwlMood::Asleep).z, 2);
  CHECK_EQ(beacon::owl_pose(10, OwlMood::Asleep).z, 3);
  CHECK_EQ(beacon::owl_pose(15, OwlMood::Asleep).z, 1);
}

TEST(hibou_endormi_gris_immobile) {
  for (uint32_t s : {0u, 7u, 26u, 1000u}) {
    CHECK(beacon::owl_pose(s, OwlMood::Off).eyes == OwlEyes::Closed);
    CHECK_EQ(beacon::owl_pose(s, OwlMood::Off).z, 0);
  }
  CHECK(!beacon::owl_animated(OwlMood::Off));
  CHECK(beacon::owl_animated(OwlMood::Awake));
  CHECK(beacon::owl_animated(OwlMood::Asleep));
  CHECK(beacon::owl_grey(OwlMood::Off));
  CHECK(!beacon::owl_grey(OwlMood::Asleep));
  CHECK(!beacon::owl_grey(OwlMood::Awake));
}

TEST(hibou_lignes_des_poses) {
  const auto closed = beacon::owl_rows(OwlEyes::Closed);
  const auto left = beacon::owl_rows(OwlEyes::Left);
  const auto right = beacon::owl_rows(OwlEyes::Right);
  const auto open = beacon::owl_rows(OwlEyes::Open);
  CHECK_EQ(closed[5], std::string_view("BFKKKFOFKKKFB"));
  CHECK_EQ(left[5], std::string_view("BFKYYFOFKYYFB"));
  CHECK_EQ(right[4], std::string_view("BFYYYFBFYYYFB"));  // seule la ligne 5 change
  CHECK_EQ(open[13], std::string_view("...OO...OO..."));
}

TEST(hibou_egal_au_fichier) { check_against(sections(check::read_file(HIBOU_FILE))); }

TEST(hibou_lecteur_crlf) { check_against(sections(crlf(check::read_file(HIBOU_FILE)))); }
