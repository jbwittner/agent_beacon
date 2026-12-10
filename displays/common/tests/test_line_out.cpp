// test_line_out.cpp — assemblage des lignes de sortie (line_out.h) : seules
// des lignes entières sortent, une ligne trop longue est coupée, deux
// sources mêlées morceau par morceau ne se coupent jamais l'une l'autre.
#include "../line_out.h"

#include <string>
#include <vector>

#include "check.h"

using beacon::LineOut;

namespace {

struct Sink {
  std::vector<std::string> lines;
  std::function<void(std::string_view)> fn() {
    return [this](std::string_view l) { lines.emplace_back(l); };
  }
};

}  // namespace

TEST(line_out_entier) {
  LineOut out(64);
  Sink s;
  out.add("a\nb\n", s.fn());
  CHECK_EQ(s.lines.size(), size_t(2));
  CHECK_EQ(s.lines[0], std::string("a\n"));
  CHECK_EQ(s.lines[1], std::string("b\n"));
}

TEST(line_out_morceaux) {
  LineOut out(64);
  Sink s;
  out.add("ab", s.fn());
  CHECK(s.lines.empty());
  out.add("c\nd", s.fn());
  CHECK_EQ(s.lines.size(), size_t(1));
  CHECK_EQ(s.lines[0], std::string("abc\n"));
  out.add("e\n", s.fn());
  CHECK_EQ(s.lines.size(), size_t(2));
  CHECK_EQ(s.lines[1], std::string("de\n"));
}

TEST(line_out_trop_long) {
  // max 8, saut de ligne compris : 7 caractères puis « \n ».
  LineOut out(8);
  Sink s;
  out.add(std::string(20, 'x'), s.fn());
  CHECK_EQ(s.lines.size(), size_t(2));
  for (const auto& l : s.lines) CHECK_EQ(l, std::string("xxxxxxx\n"));
  out.add("\n", s.fn());
  CHECK_EQ(s.lines.size(), size_t(3));
  CHECK_EQ(s.lines[2], std::string("xxxxxx\n"));
}

TEST(line_out_fragments_entrelaces) {
  // Le journal et le protocole écrivent par morceaux, en alternance : chaque
  // ligne sortie appartient à une seule source et reste intacte.
  LineOut journal(256), protocole(256);
  Sink s;
  const char* j[] = {"I (12) app: ", "bonjour ", "monde\n", "I (13) app: fin\n"};
  const char* p[] = {"{\"type\":", "\"ping\"}", "\n", "{\"type\":\"hello\"}\n"};
  for (int i = 0; i < 4; ++i) {
    journal.add(j[i], s.fn());
    protocole.add(p[i], s.fn());
  }
  std::vector<std::string> want = {"I (12) app: bonjour monde\n", "{\"type\":\"ping\"}\n", "I (13) app: fin\n",
                                   "{\"type\":\"hello\"}\n"};
  CHECK_EQ(s.lines.size(), want.size());
  for (size_t i = 0; i < want.size() && i < s.lines.size(); ++i) CHECK_EQ(s.lines[i], want[i]);
}
