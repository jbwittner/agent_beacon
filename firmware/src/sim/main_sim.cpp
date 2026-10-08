/* Simulateur de l'écran rond sur le Mac (SDL2) : même application que la
 * carte (app/, core/, ui/), sans téléverser.
 *
 * Deux modes :
 *
 *   program               fenêtre interactive. Les lignes tapées sur stdin
 *                         sont envoyées comme par le port série ; la souris
 *                         fait le doigt (glisser à gauche ou à droite change de
 *                         fournisseur). Raccourcis (fenêtre au premier plan) :
 *                           espace  quotas au hasard (marqués données de test)
 *                           p       quotas partiels (fenêtre 7 jours absente)
 *                           c       quotas Copilot au hasard (données de test)
 *                           h       battement toutes les 10 s (oui/non)
 *                           q, Échap  quitter
 *
 *   program --passif      fenêtre, mais le simulateur n'envoie rien de lui-même
 *                         (ni quotas au hasard, ni battement) : c'est l'hôte
 *                         qui alimente l'écran, comme pour la vraie carte.
 *                         Utilisé par host/cmd/sim-port (./dev.sh sim-port).
 *
 *   program --headless    sans fenêtre, avec une horloge virtuelle : lit un
 *                         scénario complet sur stdin, le rejoue aussi vite que
 *                         possible, puis s'arrête. Sert à valider l'interface
 *                         et à produire les captures de la documentation
 *                         (./dev.sh shots, scénarios dans scenarios/).
 *
 * Format des lignes, dans les deux modes :
 *   {...}            message JSON envoyé au Beacon
 *   // texte         commentaire, ignoré
 *   @wait <ms>       attend (temps virtuel en mode --headless)
 *   @shot <fichier>  capture l'écran au format BMP
 *   @touch <x> <y>   appui bref à cette position (0 à 479)
 *   @swipe left|right  glissement horizontal au milieu de l'écran
 *   @quit            quitte
 *
 * Sortie : ce que la carte enverrait à l'hôte, sur stdout.
 */
#define SDL_MAIN_HANDLED
#include <SDL.h>
#include <poll.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <lvgl.h>
#include <string>
#include <deque>
#include "app/app.h"
#include "app/platform.h"

namespace {

constexpr int kWidth = 480;
constexpr int kHeight = 480;
constexpr uint32_t kHeartbeatMs = 10000;  // comme l'hôte réel
constexpr uint32_t kStepMs = 5;           // pas de la boucle principale
constexpr uint32_t kTouchMs = 100;        // durée d'un @touch
constexpr uint32_t kSwipeMs = 200;        // durée d'un @swipe
constexpr int kSwipeDistance = 200;       // px parcourus, centrés sur l'écran

// --- Écran ---------------------------------------------------------------------

bool gHeadless = false;
SDL_Renderer *gRenderer = nullptr;
SDL_Texture *gTexture = nullptr;
uint16_t gFrame[kWidth * kHeight];   // RGB565, ce que montrerait la dalle
bool gInsideCircle[kWidth * kHeight];  // l'écran est rond : le reste reste noir
lv_color_t gLvglBuffer[kWidth * kHeight];

void compute_round_mask() {
  const float radius = kWidth / 2.0f;
  for (int y = 0; y < kHeight; y++) {
    for (int x = 0; x < kWidth; x++) {
      const float dx = x - (kWidth - 1) / 2.0f;
      const float dy = y - (kHeight - 1) / 2.0f;
      gInsideCircle[y * kWidth + x] = dx * dx + dy * dy <= radius * radius;
    }
  }
}

void flush_cb(lv_disp_drv_t *drv, const lv_area_t *area, lv_color_t *px) {
  for (int y = area->y1; y <= area->y2; y++) {
    for (int x = area->x1; x <= area->x2; x++, px++) {
      const int i = y * kWidth + x;
      gFrame[i] = gInsideCircle[i] ? px->full : 0;
    }
  }
  if (!gHeadless) {
    SDL_UpdateTexture(gTexture, NULL, gFrame, kWidth * sizeof(uint16_t));
    SDL_RenderClear(gRenderer);
    SDL_RenderCopy(gRenderer, gTexture, NULL, NULL);
    SDL_RenderPresent(gRenderer);
  }
  lv_disp_flush_ready(drv);
}

bool save_screenshot(const char *path) {
  beacon::app_tick();  // applique les messages qui précèdent immédiatement le @shot
  lv_refr_now(NULL);   // et les dessine
  SDL_Surface *surface = SDL_CreateRGBSurfaceWithFormatFrom(
      gFrame, kWidth, kHeight, 16, kWidth * sizeof(uint16_t), SDL_PIXELFORMAT_RGB565);
  const bool ok = surface != nullptr && SDL_SaveBMP(surface, path) == 0;
  SDL_FreeSurface(surface);
  return ok;
}

// --- Doigt (souris, @touch ou @swipe) ----------------------------------------------

int gPointerX = 0;
int gPointerY = 0;
bool gPointerDown = false;

void pointer_cb(lv_indev_drv_t *, lv_indev_data_t *data) {
  data->point.x = gPointerX;
  data->point.y = gPointerY;
  data->state = gPointerDown ? LV_INDEV_STATE_PR : LV_INDEV_STATE_REL;
}

// --- Horloge ---------------------------------------------------------------------------
// Temps réel en mode fenêtre, temps virtuel en mode --headless : un scénario
// d'une heure se rejoue alors en quelques secondes.

uint32_t gNowMs = 0;

void advance_clock() {
  if (gHeadless) {
    gNowMs += kStepMs;
  } else {
    gNowMs = SDL_GetTicks();
  }
}

// --- Lignes entrantes (stdin, scénario, raccourcis) ---------------------------------

std::deque<std::string> gPending;  // lignes en attente d'exécution
uint32_t gResumeAtMs = 0;          // fin du @wait en cours
uint32_t gReleaseAtMs = 0;         // fin du @touch ou @swipe en cours
// @swipe en cours : le doigt va de gSwipeFromX à gSwipeToX pendant kSwipeMs.
bool gSwiping = false;
int gSwipeFromX = 0;
int gSwipeToX = 0;
uint32_t gSwipeStartMs = 0;
bool gRunning = true;

void send_to_beacon(const char *json) {
  printf("> %s\n", json);
  for (const char *p = json; *p; p++) beacon::app_feed(*p);
  beacon::app_feed('\n');
}

// Exécute une ligne : message JSON, commentaire ou commande @.
void run_line(const std::string &line) {
  const char *text = line.c_str();
  while (*text == ' ' || *text == '\t') text++;
  if (*text == '\0' || strncmp(text, "//", 2) == 0) return;
  if (*text != '@') {
    send_to_beacon(text);
    return;
  }

  char path[512];
  char direction[8];
  unsigned ms = 0;
  int x = 0, y = 0;
  if (sscanf(text, "@wait %u", &ms) == 1) {
    gResumeAtMs = gNowMs + ms;
  } else if (sscanf(text, "@shot %511s", path) == 1) {
    printf(save_screenshot(path) ? "# capture : %s\n" : "# capture impossible : %s\n", path);
  } else if (sscanf(text, "@touch %d %d", &x, &y) == 2) {
    gPointerX = x;
    gPointerY = y;
    gPointerDown = true;
    gReleaseAtMs = gNowMs + kTouchMs;
    gResumeAtMs = gReleaseAtMs + kTouchMs;  // laisse LVGL voir l'appui puis le relâché
  } else if (sscanf(text, "@swipe %7s", direction) == 1 &&
             (strcmp(direction, "left") == 0 || strcmp(direction, "right") == 0)) {
    const int half = kSwipeDistance / 2;
    const bool left = strcmp(direction, "left") == 0;
    gSwipeFromX = kWidth / 2 + (left ? half : -half);
    gSwipeToX = kWidth / 2 + (left ? -half : half);
    gSwipeStartMs = gNowMs;
    gSwiping = true;
    gPointerX = gSwipeFromX;
    gPointerY = kHeight / 2;
    gPointerDown = true;
    gReleaseAtMs = gNowMs + kSwipeMs;
    gResumeAtMs = gReleaseAtMs + kTouchMs;
  } else if (strncmp(text, "@quit", 5) == 0) {
    gRunning = false;
  } else {
    printf("# commande inconnue : %s\n", text);
  }
}

void run_pending_lines() {
  if (gSwiping) {
    const uint32_t elapsed = gNowMs - gSwipeStartMs;
    gPointerX = elapsed >= kSwipeMs
                    ? gSwipeToX
                    : gSwipeFromX + (gSwipeToX - gSwipeFromX) * (int)elapsed / (int)kSwipeMs;
  }
  if (gPointerDown && gNowMs >= gReleaseAtMs) {
    gPointerDown = false;
    gSwiping = false;
  }
  while (gRunning && !gPending.empty() && gNowMs >= gResumeAtMs) {
    std::string line = gPending.front();
    gPending.pop_front();
    run_line(line);
  }
}

// Découpe stdin en lignes. `blocking` : lit tout jusqu'à la fin du flux (mode
// --headless, pour que l'attente du pipe ne consomme pas de temps virtuel) ;
// sinon lit seulement ce qui est déjà disponible.
bool gStdinOpen = true;
std::string gStdinPartial;

void read_stdin(bool blocking) {
  struct pollfd pfd = {STDIN_FILENO, POLLIN, 0};
  while (gStdinOpen && (blocking || poll(&pfd, 1, 0) > 0)) {
    char buf[256];
    const ssize_t n = read(STDIN_FILENO, buf, sizeof(buf));
    if (n <= 0) {
      gStdinOpen = false;
      if (!gStdinPartial.empty()) gPending.push_back(gStdinPartial);
      break;
    }
    for (ssize_t i = 0; i < n; i++) {
      if (buf[i] == '\n') {
        gPending.push_back(gStdinPartial);
        gStdinPartial.clear();
      } else {
        gStdinPartial += buf[i];
      }
    }
  }
}

// --- Raccourcis du mode fenêtre --------------------------------------------------------

bool gHeartbeat = true;

void send_random_quotas(bool withSevenDay) {
  char line[256];
  const double fiveHour = rand() % 101 / 100.0;
  const int fiveHourReset = rand() % (5 * 3600);
  if (withSevenDay) {
    snprintf(line, sizeof(line),
             "{\"quota\":{\"provider\":\"claude\",\"test\":true,"
             "\"five_hour\":{\"used\":%.2f,\"reset_in_s\":%d},"
             "\"seven_day\":{\"used\":%.2f,\"reset_in_s\":%d}}}",
             fiveHour, fiveHourReset, rand() % 101 / 100.0, rand() % (7 * 86400));
  } else {
    snprintf(line, sizeof(line),
             "{\"quota\":{\"provider\":\"claude\",\"test\":true,"
             "\"five_hour\":{\"used\":%.2f,\"reset_in_s\":%d}}}",
             fiveHour, fiveHourReset);
  }
  send_to_beacon(line);
}

void send_random_copilot() {
  char line[256];
  const int limit = 300 * (1 + rand() % 20);
  const int count = rand() % (limit + limit / 10);  // jusqu'à 110 %
  snprintf(line, sizeof(line),
           "{\"quota\":{\"provider\":\"copilot\",\"test\":true,"
           "\"month\":{\"used\":%.4f,\"reset_in_s\":%d,\"count\":%d,\"limit\":%d}}}",
           (double)count / limit, rand() % (31 * 86400), count, limit);
  send_to_beacon(line);
}

void handle_key(SDL_Keycode key) {
  switch (key) {
    case SDLK_SPACE: send_random_quotas(true); break;
    case SDLK_p: send_random_quotas(false); break;
    case SDLK_c: send_random_copilot(); break;
    case SDLK_h:
      gHeartbeat = !gHeartbeat;
      beacon::platform_send_line(gHeartbeat ? "# battement : oui"
                                            : "# battement : non (deconnexion dans 30 s)");
      break;
    case SDLK_q:
    case SDLK_ESCAPE: gRunning = false; break;
  }
}

void poll_window_events() {
  SDL_Event e;
  while (SDL_PollEvent(&e)) {
    switch (e.type) {
      case SDL_QUIT:
        gRunning = false;
        break;
      case SDL_MOUSEMOTION:
        gPointerX = e.motion.x;
        gPointerY = e.motion.y;
        break;
      case SDL_MOUSEBUTTONDOWN:
      case SDL_MOUSEBUTTONUP:
        if (e.button.button == SDL_BUTTON_LEFT) {
          gPointerX = e.button.x;
          gPointerY = e.button.y;
          gPointerDown = e.type == SDL_MOUSEBUTTONDOWN;
        }
        break;
      case SDL_KEYDOWN:
        handle_key(e.key.keysym.sym);
        break;
    }
  }
}

// --- Initialisation ---------------------------------------------------------------------

void open_window() {
  SDL_Init(SDL_INIT_VIDEO);
  SDL_Window *window = SDL_CreateWindow("Agent Beacon – simulateur", SDL_WINDOWPOS_CENTERED,
                                        SDL_WINDOWPOS_CENTERED, kWidth, kHeight, 0);
  gRenderer = SDL_CreateRenderer(window, -1, SDL_RENDERER_ACCELERATED);
  gTexture = SDL_CreateTexture(gRenderer, SDL_PIXELFORMAT_RGB565, SDL_TEXTUREACCESS_STREAMING,
                               kWidth, kHeight);
}

// Même configuration d'affichage que la carte : écran entier redessiné à
// chaque modification (full_refresh).
void init_lvgl() {
  lv_init();

  static lv_disp_draw_buf_t drawBuffer;
  lv_disp_draw_buf_init(&drawBuffer, gLvglBuffer, NULL, kWidth * kHeight);
  static lv_disp_drv_t display;
  lv_disp_drv_init(&display);
  display.hor_res = kWidth;
  display.ver_res = kHeight;
  display.flush_cb = flush_cb;
  display.full_refresh = 1;
  display.draw_buf = &drawBuffer;
  lv_disp_drv_register(&display);

  static lv_indev_drv_t pointer;
  lv_indev_drv_init(&pointer);
  pointer.type = LV_INDEV_TYPE_POINTER;
  pointer.read_cb = pointer_cb;
  lv_indev_drv_register(&pointer);
}

}  // namespace

// --- Services fournis à l'application ----------------------------------------------

namespace beacon {

uint32_t platform_now_ms() {
  return gNowMs;
}

void platform_send_line(const char *line) {
  printf("%s\n", line);
  fflush(stdout);
}

// Pas de buzzer : le motif est noté sur la sortie d'erreur (la sortie
// standard est le flux série simulé).
void platform_chime(const Chime &chime) {
  fprintf(stderr, "[bip] %u bip(s) :", (unsigned)chime.count);
  for (uint8_t i = 0; i < chime.count && i < kChimeMaxBeeps; i++) fprintf(stderr, " %u ms", (unsigned)chime.onMs[i]);
  fprintf(stderr, "\n");
}

}  // namespace beacon

// --- Boucle principale ----------------------------------------------------------------

int main(int argc, char **argv) {
  gHeadless = argc > 1 && strcmp(argv[1], "--headless") == 0;
  const bool passive = argc > 1 && strcmp(argv[1], "--passif") == 0;
  if (passive) gHeartbeat = false;

  compute_round_mask();
  if (!gHeadless) open_window();
  init_lvgl();
  advance_clock();
  if (gHeadless) read_stdin(true);

  beacon::app_init(!gHeadless);  // sans fenêtre : pas d'écran de démarrage (captures)
  beacon::platform_send_line("# pret (protocole 5)");
  if (!gHeadless && !passive) {
    beacon::platform_send_line(
        "# simulateur : JSON ou @commande sur stdin ; espace quotas, p partiels, "
        "c Copilot, glisser change de fournisseur, h battement, q quitter");
    srand(SDL_GetTicks());
    send_random_quotas(true);
    send_random_copilot();
  }

  uint32_t lastTickMs = gNowMs;
  uint32_t lastHeartbeatMs = gNowMs;

  while (gRunning) {
    if (!gHeadless) poll_window_events();
    read_stdin(false);
    run_pending_lines();

    // Fin du scénario : en mode --headless, on s'arrête quand tout est joué.
    if (gHeadless && !gStdinOpen && gPending.empty() && gNowMs >= gResumeAtMs) break;

    // Battement : un message vide garde la liaison active sans rien changer.
    if (!gHeadless && gHeartbeat && gNowMs - lastHeartbeatMs >= kHeartbeatMs) {
      lastHeartbeatMs = gNowMs;
      send_to_beacon("{}");
    }

    beacon::app_tick();
    lv_tick_inc(gNowMs - lastTickMs);
    lastTickMs = gNowMs;
    lv_timer_handler();

    if (!gHeadless) SDL_Delay(kStepMs);
    advance_clock();
  }

  SDL_Quit();
  return 0;
}
