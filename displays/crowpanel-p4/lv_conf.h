/* lv_conf.h — réglages de LVGL 9.5 pour le CrowPanel 10.1" (1024×600) et son
 * simulateur. Seuls les écarts aux valeurs par défaut de LVGL sont écrits
 * ici ; le reste vient de lv_conf_internal.h. Une même mise en page doit
 * donner les mêmes pixels sur la carte et dans le simulateur : les réglages
 * qui touchent au dessin (profondeur de couleur, polices) sont communs ; ceux
 * du poste (mémoire, SDL, PNG des captures) sont sous BEACON_SIM, la mémoire
 * de la carte dans son #else.
 *
 * Le firmware (S23) lira ce fichier au lieu du Kconfig du composant LVGL
 * (CONFIG_LV_CONF_SKIP=n). */
#ifndef LV_CONF_H
#define LV_CONF_H

/* Dalle EK79007 en RGB565 (essai S3). */
#define LV_COLOR_DEPTH 16

/* Police par défaut de LVGL gardée pour ses propres objets ; la mise en page
 * n'utilise que ses polices (ui/fonts/, avec les accents). */
#define LV_FONT_MONTSERRAT_14 1

#ifdef BEACON_SIM
/* Poste : mémoire, chaînes et printf de la bibliothèque C. */
#define LV_USE_STDLIB_MALLOC LV_STDLIB_CLIB
#define LV_USE_STDLIB_STRING LV_STDLIB_CLIB
#define LV_USE_STDLIB_SPRINTF LV_STDLIB_CLIB

/* Fenêtre SDL2 (sdl2-config --cflags donne le dossier de SDL.h). La fermer
 * ne quitte pas le programme : le simulateur doit retirer son fichier .pty. */
#define LV_USE_SDL 1
#define LV_SDL_INCLUDE_PATH <SDL.h>
#define LV_SDL_RENDER_MODE LV_DISPLAY_RENDER_MODE_DIRECT
#define LV_SDL_BUF_COUNT 1
#define LV_SDL_DIRECT_EXIT 0

/* lodepng : encodeur PNG des captures (son décodeur est enregistré aussi,
 * sans usage). */
#define LV_USE_LODEPNG 1

/* Avertissements de LVGL sur la sortie d'erreur. */
#define LV_USE_LOG 1
#define LV_LOG_LEVEL LV_LOG_LEVEL_WARN
#define LV_LOG_PRINTF 1
#else
/* Carte : l'allocateur de LVGL garde son tas à lui (lv_mem_monitor reste
 * disponible pour le journal de la carte), mais en PSRAM et grand. Les 64 Kio
 * par défaut, en RAM interne, ne tenaient pas une page chargée plus
 * l'économiseur (hibou et mascottes : un objet par rectangle) : lv_realloc
 * rendait NULL et LVGL plantait (« Store access fault » dans
 * lv_obj_class_create_obj, 14 décembre 2026). */
#define LV_MEM_SIZE (4 * 1024 * 1024U)
#define LV_MEM_POOL_INCLUDE <esp_heap_caps.h>
#define LV_MEM_POOL_ALLOC(size) heap_caps_malloc(size, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT)
#endif

/* Mesure des performances (BEACON_PERF=1 ./dev.sh flash crowpanel-p4, carte
 * seulement) : moniteur de LVGL en mode journal, une ligne « sysmon: … FPS …,
 * refr …ms (render …ms | flush …ms), CPU …% » environ par seconde, envoyée sur
 * la liaison série par le rappel du firmware (jamais printf : il couperait une
 * ligne du protocole). */
#if defined(BEACON_PERF) && !defined(BEACON_SIM)
#define LV_USE_SYSMON 1
#define LV_USE_PERF_MONITOR 1
#define LV_USE_PERF_MONITOR_LOG_MODE 1
#define LV_SYSMON_REFR_PERIOD_DEF 1000
#define LV_USE_LOG 1
#define LV_LOG_LEVEL LV_LOG_LEVEL_WARN
#define LV_LOG_PRINTF 0
#endif

#endif /* LV_CONF_H */
