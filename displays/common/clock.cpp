// clock.cpp — voir clock.h.
#include "clock.h"

#include <cstdio>

namespace beacon {

std::string clock_hms(int64_t s) {
  if (s < 0) return {};
  s %= 86400;
  char buf[12];
  std::snprintf(buf, sizeof buf, "%02d:%02d:%02d", int(s / 3600), int(s / 60 % 60), int(s % 60));
  return buf;
}

std::string clock_hm(int64_t s) {
  std::string t = clock_hms(s);
  return t.empty() ? t : t.substr(0, 5);
}

}  // namespace beacon
