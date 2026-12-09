// main.cpp — lance tous les TEST de displays/common (./dev.sh test).
// Argument facultatif : ne lancer que les tests dont le nom le contient.
#include <cstdio>
#include <cstring>
#include <fstream>
#include <sstream>

#include "check.h"

namespace check {

namespace {
int failures = 0;
}

std::vector<Test>& tests() {
  static std::vector<Test> all;
  return all;
}

void fail(const char* file, int line, const std::string& what) {
  ++failures;
  std::fprintf(stderr, "  %s:%d: %s\n", file, line, what.c_str());
}

std::string read_file(const std::string& path) {
  std::ifstream in(path, std::ios::binary);
  if (!in) {
    fail(__FILE__, __LINE__, "fichier illisible : " + path);
    return "";
  }
  std::ostringstream s;
  s << in.rdbuf();
  return s.str();
}

}  // namespace check

int main(int argc, char** argv) {
  const char* only = argc > 1 ? argv[1] : nullptr;
  int run = 0, failed = 0;
  for (const auto& t : check::tests()) {
    if (only && !std::strstr(t.name, only)) continue;
    int before = check::failures;
    t.fn();
    ++run;
    if (check::failures != before) {
      ++failed;
      std::fprintf(stderr, "ÉCHEC %s\n", t.name);
    }
  }
  if (failed) {
    std::fprintf(stderr, "displays/common : %d test(s) sur %d en échec\n", failed, run);
    return 1;
  }
  std::printf("displays/common : %d tests ok\n", run);
  return 0;
}
