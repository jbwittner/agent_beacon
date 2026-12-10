#include "owl_pose.h"

namespace beacon {

namespace {

// Copie de la section [grille] de hibou.txt (test : hibou_egal_au_fichier).
constexpr std::array<std::string_view, kOwlRows> kGrid = {
    "D...........D", "DD.........DD", "BDBBBBBBBBBDB", "BBFFFFBFFFFBB", "BFYYYFBFYYYFB",
    "BFYKYFOFYKYFB", "BFYYYFOFYYYFB", "BBFFFBBBFFFBB", "DBLLLLLLLLLBD", "DBLBLBLBLBLBD",
    "DBLLLLLLLLLBD", ".DBLBLBLBLBD.", "..DBBBBBBBD..", "...OO...OO...",
};

// Sections [ferme], [gauche], [droite].
constexpr std::string_view kClosed4 = "BFFFFFBFFFFFB";
constexpr std::string_view kClosed5 = "BFKKKFOFKKKFB";
constexpr std::string_view kClosed6 = "BFFFFFOFFFFFB";
constexpr std::string_view kLeft5 = "BFKYYFOFKYYFB";
constexpr std::string_view kRight5 = "BFYYKFOFYYKFB";

}  // namespace

const OwlColor kOwlColors[7] = {
    {'D', 0x5E3A1A}, {'B', 0x8B5A2B}, {'F', 0xC9A06A}, {'L', 0xE3C79A},
    {'Y', 0xF2C14E}, {'K', 0x1A1A1A}, {'O', 0xE8762C},
};

const OwlColor kOwlGreyColors[7] = {
    {'D', 0x4A4A4A}, {'B', 0x6E6E6E}, {'F', 0x9A9A9A}, {'L', 0xB5B5B5},
    {'Y', 0xC8C8C8}, {'K', 0x1A1A1A}, {'O', 0x858585},
};

OwlPose owl_pose(uint32_t step, OwlMood mood) {
  OwlPose p;
  switch (mood) {
    case OwlMood::Awake: {
      uint32_t k = step % 40;
      if (k >= 38) p.eyes = OwlEyes::Closed;
      else if (k >= 14 && k < 20) p.eyes = OwlEyes::Left;
      else if (k >= 26 && k < 32) p.eyes = OwlEyes::Right;
      break;
    }
    case OwlMood::Asleep:
      p.eyes = OwlEyes::Closed;
      p.z = 1 + int(step % 15 / 5);
      break;
    case OwlMood::Off:
      p.eyes = OwlEyes::Closed;
      break;
  }
  return p;
}

bool owl_animated(OwlMood mood) { return mood != OwlMood::Off; }

bool owl_grey(OwlMood mood) { return mood == OwlMood::Off; }

std::array<std::string_view, kOwlRows> owl_rows(OwlEyes eyes) {
  auto rows = kGrid;
  switch (eyes) {
    case OwlEyes::Open:
      break;
    case OwlEyes::Closed:
      rows[4] = kClosed4;
      rows[5] = kClosed5;
      rows[6] = kClosed6;
      break;
    case OwlEyes::Left:
      rows[5] = kLeft5;
      break;
    case OwlEyes::Right:
      rows[5] = kRight5;
      break;
  }
  return rows;
}

}  // namespace beacon
