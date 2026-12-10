// test_chime.cpp — carillons des notifications (chime.h) : notes de chaque
// sorte, silence pour une sorte inconnue, longueur exacte, pas de claquement.
#include "../chime.h"

#include <cstdlib>
#include <vector>

#include "check.h"

using beacon::chime_notes;
using beacon::ChimePlayer;

namespace {

constexpr uint32_t kRate = 16000;
constexpr int16_t kAmp = 8000;

// drain : tous les échantillons d'un carillon, par morceaux de `chunk`.
std::vector<int16_t> drain(ChimePlayer& p, size_t chunk) {
  std::vector<int16_t> all;
  std::vector<int16_t> buf(chunk);
  for (int guard = 0; guard < 100000; ++guard) {
    size_t n = p.fill(buf.data(), buf.size());
    if (n == 0) break;
    all.insert(all.end(), buf.begin(), buf.begin() + n);
  }
  return all;
}

// samples : nombre d'échantillons de `ms` millisecondes.
size_t samples(uint32_t ms) { return size_t(kRate) * ms / 1000; }

}  // namespace

TEST(chime_sortes_connues) {
  CHECK_EQ(chime_notes("permission").size(), size_t(3));
  CHECK_EQ(chime_notes("question").size(), size_t(2));
  CHECK_EQ(chime_notes("failed").size(), size_t(2));
  CHECK_EQ(chime_notes("done").size(), size_t(1));
  auto up = chime_notes("permission");
  for (size_t i = 1; i < up.size(); ++i) CHECK(up[i].hz > up[i - 1].hz);
  auto down = chime_notes("failed");
  for (size_t i = 1; i < down.size(); ++i) CHECK(down[i].hz < down[i - 1].hz);
}

TEST(chime_sorte_inconnue_silence) {
  CHECK(chime_notes("autre").empty());
  CHECK(chime_notes("").empty());
  ChimePlayer p(kRate, kAmp);
  p.start("autre");
  CHECK(!p.playing());
  int16_t buf[256];
  CHECK_EQ(p.fill(buf, 256), size_t(0));
}

TEST(chime_longueur) {
  // Une note de 60 ms : 960 échantillons, puis plus rien.
  ChimePlayer p(kRate, kAmp);
  p.start("done");
  CHECK(p.playing());
  CHECK_EQ(drain(p, 100).size(), size_t(960));
  CHECK(!p.playing());
  int16_t buf[16];
  CHECK_EQ(p.fill(buf, 16), size_t(0));

  // Plusieurs notes : leurs durées et les silences entre elles, pas après la dernière.
  auto notes = chime_notes("permission");
  size_t expected = 0;
  for (size_t i = 0; i < notes.size(); ++i) {
    expected += samples(notes[i].ms);
    if (i + 1 < notes.size()) expected += samples(notes[i].gap_ms);
  }
  p.start("permission");
  CHECK_EQ(drain(p, 333).size(), expected);
}

TEST(chime_sans_claquement) {
  for (const char* kind : {"permission", "question", "failed", "done"}) {
    ChimePlayer p(kRate, kAmp);
    p.start(kind);
    std::vector<int16_t> all = drain(p, 128);
    size_t at = 0;
    auto notes = chime_notes(kind);
    for (size_t i = 0; i < notes.size(); ++i) {
      size_t len = samples(notes[i].ms);
      CHECK(std::abs(int(all[at])) <= kAmp / 10);
      CHECK(std::abs(int(all[at + len - 1])) <= kAmp / 10);
      at += len;
      if (i + 1 < notes.size()) {
        size_t gap = samples(notes[i].gap_ms);
        for (size_t k = 0; k < gap; ++k) CHECK_EQ(all[at + k], int16_t(0));
        at += gap;
      }
    }
    for (int16_t v : all) CHECK(std::abs(int(v)) <= kAmp);
  }
}

TEST(chime_remplace) {
  ChimePlayer p(kRate, kAmp);
  p.start("done");
  int16_t buf[100];
  CHECK_EQ(p.fill(buf, 100), size_t(100));
  p.start("question");
  auto notes = chime_notes("question");
  size_t expected = samples(notes[0].ms) + samples(notes[0].gap_ms) + samples(notes[1].ms);
  CHECK_EQ(drain(p, 64).size(), expected);
}
