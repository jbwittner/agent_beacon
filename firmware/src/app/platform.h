#pragma once
/* Services que chaque plateforme (carte ou simulateur) fournit à l'application.
 * Implémentés dans board/main.cpp et sim/main_sim.cpp.
 */
#include <stdint.h>
#include "core/chime.h"

namespace beacon {

// Horloge monotone en millisecondes (millis(), SDL_GetTicks()…). Peut
// repasser par zéro : le code ne fait que des soustractions non signées.
uint32_t platform_now_ms();

// Envoie une ligne à l'hôte ; le retour à la ligne est ajouté par la plateforme.
void platform_send_line(const char *line);

// Joue `chime` sur le buzzer sans bloquer l'appelant ; un nouveau motif
// pendant qu'un autre joue passe après lui.
void platform_chime(const Chime &chime);

}  // namespace beacon
