#pragma once
/* Interface et protocole, communs à la carte (main.cpp) et au simulateur (sim/).
 * Toutes ces fonctions s'appellent depuis la tâche qui fait tourner LVGL.
 */
#include <stddef.h>
#include <stdint.h>

void ui_build();       // construit l'écran sur lv_scr_act()
void ui_feed(char c);  // un caractère reçu de l'hôte
void ui_tick();        // à appeler à chaque tour de boucle (passage hors ligne)

// Fournis par la plateforme
uint32_t ui_now_ms();
void ui_send(const char *line);  // une ligne vers l'hôte, sans retour à la ligne
