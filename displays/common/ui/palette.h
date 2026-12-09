// ui/palette.h — couleurs communes des écrans (LVGL) : fournisseurs (celles
// des mascottes), niveaux de quota, fonds et textes. Jamais compilé par les
// tests C++ de displays/common (pas de LVGL).
#pragma once

#include <lvgl.h>

#include <string_view>

namespace beacon::palette {

inline const lv_color_t kClaude = lv_color_hex(0xD85A30);          // mascotte de Claude Code
inline const lv_color_t kCopilotHead = lv_color_hex(0xC875D1);     // tête de la mascotte Copilot
inline const lv_color_t kCopilotGoggles = lv_color_hex(0x5AB6D7);  // ses lunettes
inline const lv_color_t kCopilotEyes = lv_color_hex(0x63CF91);     // ses yeux
inline const lv_color_t kOtherProvider = lv_color_hex(0x8A94A6);   // fournisseur sans mascotte
inline const lv_color_t kInactive = lv_color_hex(0x5A6170);        // mascotte grise
inline const lv_color_t kAmber = lv_color_hex(0xF5A623);           // attend, warning
inline const lv_color_t kRed = lv_color_hex(0xE5484D);             // critical, échec
inline const lv_color_t kGreen = lv_color_hex(0x4CAF7A);           // normal, travaille
inline const lv_color_t kBlue = lv_color_hex(0x5BA3F5);            // question
inline const lv_color_t kBackground = lv_color_hex(0x10141C);
inline const lv_color_t kPanel = lv_color_hex(0x1B2230);
inline const lv_color_t kRow = lv_color_hex(0x222A3A);
inline const lv_color_t kText = lv_color_hex(0xE8ECF2);
inline const lv_color_t kMuted = lv_color_hex(0x8A94A6);

// provider_color : couleur d'un fournisseur (pastilles, bords de carte).
inline lv_color_t provider_color(std::string_view provider) {
  if (provider == "claude") return kClaude;
  if (provider == "copilot") return kCopilotHead;
  return kOtherProvider;
}

// level_color : couleur d'un niveau de quota calculé par le serveur.
inline lv_color_t level_color(std::string_view level) {
  if (level == "critical") return kRed;
  if (level == "warning") return kAmber;
  if (level == "normal") return kGreen;
  return kMuted;
}

}  // namespace beacon::palette
