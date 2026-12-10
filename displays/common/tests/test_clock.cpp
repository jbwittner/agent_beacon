// test_clock.cpp — heure affichée par les écrans (clock.h), depuis les
// secondes de la journée du serveur (clock_s avancé par la liaison).
#include "../clock.h"

#include "check.h"

using beacon::clock_hm;
using beacon::clock_hms;

TEST(clock_secondes) {
  CHECK_EQ(clock_hms(0), std::string("00:00:00"));
  CHECK_EQ(clock_hms(49324), std::string("13:42:04"));
  CHECK_EQ(clock_hms(86399), std::string("23:59:59"));
  CHECK_EQ(clock_hms(86400 + 61), std::string("00:01:01"));  // lendemain (la liaison avance sans fin)
}

TEST(clock_minutes) {
  CHECK_EQ(clock_hm(49324), std::string("13:42"));
  CHECK_EQ(clock_hm(86400 + 3600), std::string("01:00"));
}

TEST(clock_inconnue) {
  CHECK_EQ(clock_hms(-1), std::string());
  CHECK_EQ(clock_hm(-1), std::string());
}
