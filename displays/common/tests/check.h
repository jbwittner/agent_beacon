// check.h — banc de tests minimal de displays/common (aucune dépendance) :
// TEST(nom) { CHECK(...); CHECK_EQ(a, b); }, lancés par tests/main.cpp.
#pragma once

#include <sstream>
#include <string>
#include <string_view>
#include <vector>

namespace check {

struct Test {
  const char* name;
  void (*fn)();
};

std::vector<Test>& tests();
void fail(const char* file, int line, const std::string& what);

struct Register {
  Register(const char* name, void (*fn)()) { tests().push_back({name, fn}); }
};

template <typename T>
std::string show(const T& v) {
  std::ostringstream o;
  o << v;
  return o.str();
}
inline std::string show(bool v) { return v ? "true" : "false"; }
inline std::string show(const std::string& v) { return "\"" + v + "\""; }
inline std::string show(std::string_view v) { return "\"" + std::string(v) + "\""; }
inline std::string show(const char* v) { return "\"" + std::string(v) + "\""; }

// read_file : contenu d'un fichier ; échec du test s'il est illisible.
std::string read_file(const std::string& path);

}  // namespace check

#define TEST(name)                                         \
  static void name();                                      \
  static ::check::Register name##_register(#name, name);   \
  static void name()

#define CHECK(cond)                                                  \
  do {                                                               \
    if (!(cond)) ::check::fail(__FILE__, __LINE__, "CHECK(" #cond ")"); \
  } while (0)

#define CHECK_EQ(a, b)                                                                          \
  do {                                                                                          \
    const auto& check_a_ = (a);                                                                 \
    const auto& check_b_ = (b);                                                                 \
    if (!(check_a_ == check_b_))                                                                \
      ::check::fail(__FILE__, __LINE__,                                                         \
                    "CHECK_EQ(" #a ", " #b ") : " + ::check::show(check_a_) + " != " + ::check::show(check_b_)); \
  } while (0)
