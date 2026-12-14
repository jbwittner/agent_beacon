/* lv_conf.h — réglages de LVGL 9.5 pour l'écran rond 2,1" (480×480) et son
 * simulateur. Seuls les écarts aux valeurs par défaut de LVGL sont écrits
 * ici ; le reste vient de lv_conf_internal.h. Une même mise en page doit
 * donner les mêmes pixels sur la carte et dans le simulateur : les réglages
 * qui touchent au dessin (profondeur de couleur, polices) sont communs ; ceux
 * du poste (mémoire, SDL, PNG des captures) sont sous BEACON_SIM, la mémoire
 * de la carte dans son #else.
 *
 * Le firmware (S26) lira ce fichier au lieu du Kconfig du composant LVGL
 * (CONFIG_LV_CONF_SKIP=n). */
#ifndef LV_CONF_H
#define LV_CONF_H

/* Dalle EK79007 en RGB565 (essai S3). */
#define LV_COLOR_DEPTH 16

/* Police par défaut de LVGL gardée pour ses propres objets ; la mise en page
 * n'utilise que ses polices (ui/fonts/, avec les accents). */
#define LV_FONT_MONTSERRAT_14 1
/* Heure de l'économiseur en grand (chiffres et « : » seulement, l'ASCII de
 * LVGL suffit). */
#define LV_FONT_MONTSERRAT_48 1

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
/* Carte : tas de LVGL en PSRAM et grand, comme le CrowPanel (ses 64 Kio par
 * défaut en RAM interne n'y tenaient pas une page plus l'économiseur, hibou et
 * mascottes : lv_realloc rendait NULL et LVGL plantait, 14 décembre 2026). */
#define LV_MEM_SIZE (2 * 1024 * 1024U)
#define LV_MEM_POOL_INCLUDE <esp_heap_caps.h>
#define LV_MEM_POOL_ALLOC(size) heap_caps_malloc(size, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT)
#endif

#endif /* LV_CONF_H */
