// owl_pose.h — le hibou, mascotte d'Agent Beacon, sans LVGL : le dessin
// (13 × 14 pixels carrés, copie de displays/common/hibou.txt vérifiée par
// test), ses couleurs et la pose de chaque image. Le widget
// (displays/common/ui/owl.*) applique la pose.
//
// Le hibou n'est pas un fournisseur : ses humeurs ne disent rien des quotas.
// Il veille sur les écrans d'attente, dort sur l'économiseur, et reste
// endormi gris, immobile, sur « Déconnecté » (un écran perdu ne doit pas
// avoir l'air vivant).
#pragma once

#include <array>
#include <cstdint>
#include <string_view>

namespace beacon {

enum class OwlMood {
  Awake,   // veille : cligne, regarde à gauche puis à droite
  Asleep,  // dort : yeux fermés, un « z » qui grandit
  Off,     // endormi gris : yeux fermés, palette grise, immobile
};

enum class OwlEyes { Open, Closed, Left, Right };

constexpr int kOwlCols = 13;
constexpr int kOwlRows = 14;
constexpr uint32_t kOwlFrameMs = 150;  // une image du hibou

// OwlColor : une lettre du dessin et sa couleur (0xRRGGBB).
struct OwlColor {
  char key;
  uint32_t rgb;
};
extern const OwlColor kOwlColors[7];
extern const OwlColor kOwlGreyColors[7];

// OwlPose : les yeux, et la taille du « z » (0 sans, 1 à 3).
struct OwlPose {
  OwlEyes eyes = OwlEyes::Open;
  int z = 0;
};

// owl_pose : la pose de l'image step. Veille : boucle de 40 images
// (regard à gauche 14–19, à droite 26–31, clignement 38–39 : yeux
// ouverts dès l'apparition). Dort : « z » d'une
// taille de plus toutes les 5 images, boucle de 15. Endormi gris : fixe.
OwlPose owl_pose(uint32_t step, OwlMood mood);

// owl_animated : l'humeur demande un minuteur (pas l'endormi gris).
bool owl_animated(OwlMood mood);

// owl_grey : l'humeur se dessine dans la palette grise.
bool owl_grey(OwlMood mood);

// owl_rows : les lignes du dessin pour ces yeux (« . » = transparent).
std::array<std::string_view, kOwlRows> owl_rows(OwlEyes eyes);

}  // namespace beacon
