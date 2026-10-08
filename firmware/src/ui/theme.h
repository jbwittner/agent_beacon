#pragma once
/* Couleurs et géométrie de l'écran rond 480 × 480. */
#include <stdint.h>

namespace beacon {
namespace theme {

// --- Couleurs (RGB 24 bits, converties par lv_color_hex) ---
constexpr uint32_t kBackground = 0x111111;
constexpr uint32_t kTrack = 0x2F2F2D;        // fond des arcs
constexpr uint32_t kFiveHour = 0x5DCAA5;     // arc et textes de la fenêtre 5 h
constexpr uint32_t kSevenDay = 0x85B7EB;     // arc et textes de la fenêtre 7 jours
constexpr uint32_t kMonth = 0xA371F7;        // arc et textes du mois (Copilot)
constexpr uint32_t kWarning = 0xF2C94C;      // cercle à partir de 80 % utilisés
constexpr uint32_t kCritical = 0xE5484D;     // cercle à partir de 95 % utilisés
constexpr uint32_t kUnavailable = 0x5F5E5A;  // donnée absente ou périmée
constexpr uint32_t kText = 0xF1EFE8;
constexpr uint32_t kMuted = 0x888780;
// Bandeau « données de test » : neutre, pour ne pas ressembler aux seuils.
constexpr uint32_t kTestBadge = 0xD3D1C7;
constexpr uint32_t kTestBadgeText = 0x111111;
// Pastille des agents en cours, à côté du nom : neutre aussi.
constexpr uint32_t kAgentsBadge = 0xF1EFE8;
constexpr uint32_t kAgentsBadgeText = 0x111111;
// Points de page (un par fournisseur) : clair pour celui affiché.
constexpr uint32_t kPageDot = 0xF1EFE8;
constexpr uint32_t kPageDotOff = 0x5F5E5A;
// Notifications d'agents : tout l'écran dans la couleur de la sorte, pour
// se voir de loin. Orange et rouge disent l'urgence ; bleu et vert reprennent
// les couleurs calmes des fenêtres.
constexpr uint32_t kNoticePermission = 0xF2994A;  // autorisation demandée
constexpr uint32_t kNoticeQuestion = 0x85B7EB;    // question posée
constexpr uint32_t kNoticeFailed = 0xE5484D;      // échec
constexpr uint32_t kNoticeDone = 0x5DCAA5;        // tour terminé
// Sur cette couleur : textes et pastilles en encre sombre ; session et temps
// plus pâles (encre en partie transparente).
constexpr uint32_t kNoticeInk = 0x111111;
constexpr uint8_t kNoticeMutedOpa = 170;  // sur 255
constexpr uint32_t kClaudeLogo = 0xD85A30;   // logo Claude (la mascotte de Claude Code)
// Logo Copilot : couleurs de la mascotte de Copilot CLI.
constexpr uint32_t kCopilotHead = 0xC875D1;     // tête et oreilles
constexpr uint32_t kCopilotGoggles = 0x5AB6D7;  // lunettes
constexpr uint32_t kCopilotEyes = 0x63CF91;     // yeux

// --- Géométrie ---
constexpr int kScreenSize = 480;
// Deux anneaux concentriques : 5 h à l'extérieur, 7 jours à l'intérieur.
// Copilot n'a que l'anneau extérieur (le mois).
// Le texte doit rester dans le disque libre au centre (rayon ~190 px).
constexpr int kFiveHourArcSize = 464;
constexpr int kFiveHourArcWidth = 20;
constexpr int kSevenDayArcSize = 412;
constexpr int kSevenDayArcWidth = 16;

}  // namespace theme
}  // namespace beacon
