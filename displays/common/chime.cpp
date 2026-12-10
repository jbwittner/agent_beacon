// chime.cpp — voir chime.h.
#include "chime.h"

#include <algorithm>
#include <cmath>

namespace beacon {

namespace {
constexpr double kTwoPi = 6.283185307179586;
}

std::vector<Note> chime_notes(std::string_view kind) {
  if (kind == "permission") return {{880, 90, 40}, {1175, 90, 40}, {1568, 90, 0}};
  if (kind == "question") return {{988, 90, 40}, {1319, 90, 0}};
  if (kind == "failed") return {{659, 180, 40}, {440, 180, 0}};
  if (kind == "done") return {{1319, 60, 0}};
  return {};
}

ChimePlayer::ChimePlayer(uint32_t sample_rate, int16_t amplitude) : rate_(sample_rate), amplitude_(amplitude) {}

void ChimePlayer::start(std::string_view kind) {
  notes_ = chime_notes(kind);
  enter(0);
}

// enter : passe à la note i (fin du carillon si i dépasse).
void ChimePlayer::enter(size_t i) {
  note_ = i;
  pos_ = 0;
  phase_ = 0;
  if (i >= notes_.size()) return;
  len_ = size_t(rate_) * notes_[i].ms / 1000;
  gap_ = i + 1 < notes_.size() ? size_t(rate_) * notes_[i].gap_ms / 1000 : 0;
}

size_t ChimePlayer::fill(int16_t* out, size_t n) {
  const size_t ramp = std::max<size_t>(1, size_t(rate_) * kChimeRampMs / 1000);
  size_t written = 0;
  while (written < n && playing()) {
    if (pos_ < len_) {
      // Enveloppe : 0 au premier et au dernier échantillon, 1 au milieu.
      size_t from_end = len_ - 1 - pos_;
      double env = std::min({1.0, double(pos_) / double(ramp), double(from_end) / double(ramp)});
      out[written++] = int16_t(std::lround(amplitude_ * env * std::sin(phase_)));
      phase_ += kTwoPi * notes_[note_].hz / double(rate_);
      if (phase_ >= kTwoPi) phase_ -= kTwoPi;
    } else {
      out[written++] = 0;  // silence entre deux notes
    }
    if (++pos_ >= len_ + gap_) enter(note_ + 1);
  }
  return written;
}

}  // namespace beacon
