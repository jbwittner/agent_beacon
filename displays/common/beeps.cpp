#include "beeps.h"

namespace beacon {

Beeps beeps_for(std::string_view kind) {
  if (kind == "permission") return Beeps{2, {80, 80}};
  if (kind == "question") return Beeps{1, {80}};
  if (kind == "failed") return Beeps{1, {400}};
  if (kind == "done") return Beeps{1, {40}};
  return Beeps{};
}

void BeepPlayer::start(std::string_view kind, uint64_t now_ms) {
  beeps_ = beeps_for(kind);
  start_ = now_ms;
}

bool BeepPlayer::on(uint64_t now_ms) const {
  if (now_ms < start_) return false;
  uint64_t t = now_ms - start_;
  for (int i = 0; i < beeps_.count; ++i) {
    if (t < beeps_.on_ms[i]) return true;
    t -= beeps_.on_ms[i];
    if (t < kBeepGapMs) return false;
    t -= kBeepGapMs;
  }
  return false;
}

bool BeepPlayer::busy(uint64_t now_ms) const {
  uint64_t total = 0;
  for (int i = 0; i < beeps_.count; ++i) total += beeps_.on_ms[i] + (i + 1 < beeps_.count ? kBeepGapMs : 0);
  return now_ms >= start_ && now_ms - start_ < total;
}

}  // namespace beacon
