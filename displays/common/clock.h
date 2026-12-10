// clock.h — l'heure affichée par les écrans, depuis les secondes de la
// journée du serveur (clock_s de l'instantané, avancé par Link::count_up
// entre deux instantanés). Avec les secondes sur les pages : elles avancent
// à chaque seconde, on voit si l'écran est figé.
#pragma once

#include <cstdint>
#include <string>

namespace beacon {

// clock_hms : « 13:42:04 » ; vide si l'heure est inconnue (s < 0).
std::string clock_hms(int64_t s);
// clock_hm : « 13:42 » ; vide si l'heure est inconnue.
std::string clock_hm(int64_t s);

}  // namespace beacon
