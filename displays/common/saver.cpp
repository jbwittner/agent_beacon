#include "saver.h"

namespace beacon {

void Saver::update(bool active, uint64_t now_ms) {
  if (active) since_ = now_ms;
  on_ = now_ms >= since_ + delay_ms_;
}

void Saver::touch(uint64_t now_ms) {
  since_ = now_ms;
  on_ = false;
}

bool any_active(const Snapshot& s) {
  for (const auto& a : s.agents) {
    if (a.running > 0 || a.waiting > 0) return true;
  }
  return false;
}

}  // namespace beacon
