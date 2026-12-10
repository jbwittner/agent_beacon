// board.h — le matériel du CrowPanel Advanced 10.1" V1.3 (ESP32-P4) :
// alimentations, écran MIPI-DSI EK79007 1024×600, rétroéclairage, tactile
// GT911, LVGL par esp_lvgl_port. Pilotes de l'essai S3 (essais/crowpanel-p4,
// docs/essais/crowpanel-p4.md), d'après les exemples Elecrow V1.2.
#pragma once

#include <cstdint>
#include <string>

namespace board {

// start : alimente la carte, démarre l'écran, le tactile et LVGL (sa tâche
// tourne ensuite seule ; tout appel LVGL se fait sous lvgl_port_lock),
// rétroéclairage plein. Arrête la carte (ESP_ERROR_CHECK) si un pilote
// manque : sans écran, rien à faire.
void start();

// backlight : rétroéclairage en pourcentage (0 éteint, 100 plein).
void backlight(uint8_t percent);

// display_id : « crowpanel-xxxxxxxx », tiré de l'adresse MAC de la puce :
// stable d'un démarrage à l'autre, unique par carte (clé de sa fiche).
std::string display_id();

}  // namespace board
