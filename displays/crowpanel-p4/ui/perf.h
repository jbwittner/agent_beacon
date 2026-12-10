// perf.h — chronomètres de la mise en page, seulement dans le firmware de
// mesure (BEACON_PERF=1 ./dev.sh flash crowpanel-p4) : PERF_SPAN("nom") écrit
// la durée du bloc courant par perf::log (le firmware la branche sur la
// liaison série). Sans BEACON_PERF, rien n'est compilé.
#pragma once

#ifdef BEACON_PERF
#include <chrono>
#include <functional>

namespace beacon::crowpanel::perf {

inline std::function<void(const char* name, long us)> log;

class Span {
 public:
  explicit Span(const char* name) : name_(name), start_(std::chrono::steady_clock::now()) {}
  ~Span() {
    if (!log) return;
    auto us = std::chrono::duration_cast<std::chrono::microseconds>(std::chrono::steady_clock::now() - start_).count();
    log(name_, long(us));
  }

 private:
  const char* name_;
  std::chrono::steady_clock::time_point start_;
};

}  // namespace beacon::crowpanel::perf

#define PERF_CAT2(a, b) a##b
#define PERF_CAT(a, b) PERF_CAT2(a, b)
#define PERF_SPAN(name) ::beacon::crowpanel::perf::Span PERF_CAT(perf_span_, __LINE__)(name)
#else
#define PERF_SPAN(name)
#endif
