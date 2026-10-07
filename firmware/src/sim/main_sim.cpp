/* Simulateur de l'écran rond sur le Mac (SDL2) : même interface et même
 * protocole que la carte (ui.cpp), sans téléverser.
 *
 * Entrée : lignes JSON sur stdin, comme sur le port série. La souris fait le doigt.
 * Sortie : ce que la carte enverrait au Mac, sur stdout.
 * Raccourcis (fenêtre au premier plan) :
 *   espace  quotas au hasard     a  alerte Claude Code    o  alerte opencode
 *   c       efface l'alerte      h  battement toutes les 10 s (oui/non)
 *   q, Échap  quitter
 */
#define SDL_MAIN_HANDLED
#include <SDL.h>
#include <poll.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>
#include <lvgl.h>
#include "../ui.h"

#define W 480
#define H 480
#define BEAT_MS 10000

static SDL_Renderer *ren;
static SDL_Texture *tex;
static uint16_t frame[W * H];
static bool inside[W * H];   // l'écran est rond : le reste reste noir
static lv_color_t lvBuf[W * H];
static int mouseX, mouseY;
static bool mouseDown;

uint32_t ui_now_ms() {
  return SDL_GetTicks();
}

void ui_send(const char *line) {
  printf("%s\n", line);
  fflush(stdout);
}

// Comme si le Mac envoyait la ligne
static void send_line(const char *line) {
  printf("> %s\n", line);
  for (const char *p = line; *p; p++) ui_feed(*p);
  ui_feed('\n');
}

static void flush_cb(lv_disp_drv_t *drv, const lv_area_t *area, lv_color_t *px) {
  for (int y = area->y1; y <= area->y2; y++) {
    for (int x = area->x1; x <= area->x2; x++, px++) {
      int i = y * W + x;
      frame[i] = inside[i] ? px->full : 0;
    }
  }
  SDL_UpdateTexture(tex, NULL, frame, W * sizeof(uint16_t));
  SDL_RenderClear(ren);
  SDL_RenderCopy(ren, tex, NULL, NULL);
  SDL_RenderPresent(ren);
  lv_disp_flush_ready(drv);
}

static void mouse_cb(lv_indev_drv_t *drv, lv_indev_data_t *data) {
  data->point.x = mouseX;
  data->point.y = mouseY;
  data->state = mouseDown ? LV_INDEV_STATE_PR : LV_INDEV_STATE_REL;
}

static void random_quotas() {
  char line[96];
  snprintf(line, sizeof(line), "{\"q5h\":%.2f,\"qweek\":%.2f,\"reset\":\"%02d:%02d\"}",
           rand() % 101 / 100.0, rand() % 101 / 100.0, rand() % 24, rand() % 4 * 15);
  send_line(line);
}

int main() {
  SDL_Init(SDL_INIT_VIDEO);
  SDL_Window *win = SDL_CreateWindow("Objet quotas – simulateur", SDL_WINDOWPOS_CENTERED,
                                     SDL_WINDOWPOS_CENTERED, W, H, 0);
  ren = SDL_CreateRenderer(win, -1, SDL_RENDERER_ACCELERATED);
  tex = SDL_CreateTexture(ren, SDL_PIXELFORMAT_RGB565, SDL_TEXTUREACCESS_STREAMING, W, H);
  for (int y = 0; y < H; y++) {
    for (int x = 0; x < W; x++) {
      float dx = x - (W - 1) / 2.0f, dy = y - (H - 1) / 2.0f;
      inside[y * W + x] = dx * dx + dy * dy <= (W / 2.0f) * (W / 2.0f);
    }
  }

  // Même configuration d'affichage que la carte : écran entier redessiné à chaque fois
  lv_init();
  static lv_disp_draw_buf_t drawBuf;
  lv_disp_draw_buf_init(&drawBuf, lvBuf, NULL, W * H);
  static lv_disp_drv_t dispDrv;
  lv_disp_drv_init(&dispDrv);
  dispDrv.hor_res = W;
  dispDrv.ver_res = H;
  dispDrv.flush_cb = flush_cb;
  dispDrv.full_refresh = 1;
  dispDrv.draw_buf = &drawBuf;
  lv_disp_drv_register(&dispDrv);

  static lv_indev_drv_t indevDrv;
  lv_indev_drv_init(&indevDrv);
  indevDrv.type = LV_INDEV_TYPE_POINTER;
  indevDrv.read_cb = mouse_cb;
  lv_indev_drv_register(&indevDrv);

  ui_build();
  ui_send("# pret");
  ui_send("# simulateur : JSON sur stdin ; espace quotas, a/o alerte, c efface, h battement, q quitter");

  bool running = true, stdinOpen = true, beat = true;
  uint32_t lastTick = SDL_GetTicks(), lastBeat = 0;
  srand(lastTick);
  random_quotas();
  lastBeat = SDL_GetTicks();

  while (running) {
    SDL_Event e;
    while (SDL_PollEvent(&e)) {
      switch (e.type) {
        case SDL_QUIT:
          running = false;
          break;
        case SDL_MOUSEMOTION:
          mouseX = e.motion.x;
          mouseY = e.motion.y;
          break;
        case SDL_MOUSEBUTTONDOWN:
        case SDL_MOUSEBUTTONUP:
          if (e.button.button == SDL_BUTTON_LEFT) {
            mouseX = e.button.x;
            mouseY = e.button.y;
            mouseDown = e.type == SDL_MOUSEBUTTONDOWN;
          }
          break;
        case SDL_KEYDOWN:
          switch (e.key.keysym.sym) {
            case SDLK_SPACE: random_quotas(); break;
            case SDLK_a: send_line("{\"alert\":{\"tool\":\"cc\",\"session\":\"api-gateway\"}}"); break;
            case SDLK_o: send_line("{\"alert\":{\"tool\":\"oc\",\"session\":\"mobile-app\"}}"); break;
            case SDLK_c: send_line("{\"clear\":true}"); break;
            case SDLK_h:
              beat = !beat;
              ui_send(beat ? "# battement : oui" : "# battement : non (hors ligne dans 60 s)");
              break;
            case SDLK_q:
            case SDLK_ESCAPE: running = false; break;
          }
          break;
      }
    }

    // stdin non bloquant ; à la fin du flux (pipe), la fenêtre reste ouverte
    struct pollfd pfd = {STDIN_FILENO, POLLIN, 0};
    while (stdinOpen && poll(&pfd, 1, 0) > 0) {
      char buf[256];
      ssize_t n = read(STDIN_FILENO, buf, sizeof(buf));
      if (n <= 0) { stdinOpen = false; break; }
      for (ssize_t i = 0; i < n; i++) ui_feed(buf[i]);
    }

    // Battement : un message vide garde l'écran en ligne sans rien changer
    uint32_t now = SDL_GetTicks();
    if (beat && now - lastBeat >= BEAT_MS) {
      lastBeat = now;
      for (const char *p = "{}\n"; *p; p++) ui_feed(*p);
    }

    lv_tick_inc(now - lastTick);
    lastTick = now;
    ui_tick();
    lv_timer_handler();
    SDL_Delay(5);
  }

  SDL_Quit();
  return 0;
}
