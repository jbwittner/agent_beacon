#pragma once
/* Application Beacon : relie le flux série, l'état et l'écran.
 *
 *   octets reçus ─► LineAssembler ─► parse_message ─► BeaconState
 *                                                        │
 *   écran ◄── BeaconScreen::render ◄── build_view ◄──────┘
 *
 * Utilisation par une plateforme : app_init() une fois LVGL prêt, puis à
 * chaque tour de boucle app_feed() pour chaque octet reçu et app_tick().
 * Tout s'exécute sur la tâche LVGL (LVGL n'est pas thread-safe).
 */

namespace beacon {

void app_init();
void app_feed(char c);
void app_tick();

}  // namespace beacon
