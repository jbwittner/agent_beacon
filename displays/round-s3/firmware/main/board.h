// board.h — le matériel de l'écran rond Waveshare ESP32-S3-Touch-LCD-2.1 :
// extenseur TCA9554 (resets, CS de l'écran, buzzer), écran ST7701 480×480
// (initialisé en SPI 3 fils puis en RGB 16 bits), rétroéclairage, tactile
// CST820, LVGL par esp_lvgl_port. Pilotes de l'essai S4 (essais/rond-s3,
// docs/essais/rond-s3.md), d'après l'exemple Arduino de Waveshare.
#pragma once

#include <cstdint>
#include <string>

namespace board {

// start : démarre l'extenseur, l'écran, le tactile et LVGL (sa tâche
// tourne ensuite seule, sur le cœur qui a créé l'écran ; tout appel LVGL se
// fait sous lvgl_port_lock), rétroéclairage allumé. Arrête la carte
// (ESP_ERROR_CHECK) si un pilote manque : sans écran, rien à faire.
void start();

// backlight : rétroéclairage en pourcentage (0 éteint, 100 plein).
void backlight(uint8_t percent);

// buzzer : buzzer actif allumé ou éteint (sortie EXIO8 de l'extenseur, par
// l'I2C) ; n'écrit que si l'état change.
void buzzer(bool on);

// display_id : « rond-xxxxxxxx », tiré de l'adresse MAC de la puce : stable
// d'un démarrage à l'autre, unique par carte (clé de sa fiche).
std::string display_id();

}  // namespace board
