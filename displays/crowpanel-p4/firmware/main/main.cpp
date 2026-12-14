// main.cpp — firmware du CrowPanel 10.1" : la boucle du simulateur fenêtre
// (displays/crowpanel-p4/sim/main.cpp) sur la carte. Lire l'UART → Link,
// battements et délais (Link::tick), dessin (Screen::show). La tâche
// d'esp_lvgl_port appelle lv_timer_handler et les rappels des boutons, qui
// touchent la liaison (Autoriser, Refuser, Acquitter) : la boucle tient donc
// le verrou de LVGL pendant tout ce qui touche Link et Screen.
#include <cstdint>
#include <string>

#include "audio.h"
#include "board.h"
#include "esp_lvgl_port.h"
#include "esp_system.h"
#include "esp_timer.h"
#include "freertos/FreeRTOS.h"
#include "freertos/task.h"
#include "link.h"
#include "serial.h"
#include "ui/hello.h"
#include "ui/perf.h"
#include "ui/screen.h"
#include "version.h"

namespace {

constexpr TickType_t kLoopPeriod = pdMS_TO_TICKS(10);  // Link::tick au moins toutes les 100 ms
constexpr uint8_t kBacklightOn = 100;
constexpr uint8_t kBacklightSaver = 15;  // économiseur : réglé à l'œil sur la carte

uint64_t now_ms() { return uint64_t(esp_timer_get_time() / 1000); }

// reset_text : la cause du dernier redémarrage, en ASCII pour la ligne « pret »
// (le serveur la recopie dans son journal) : un plantage, un chien de garde
// ou une baisse de tension se lisent sans moniteur série.
const char* reset_text() {
  switch (esp_reset_reason()) {
    case ESP_RST_POWERON: return "mise sous tension";
    case ESP_RST_EXT: return "broche de reset";
    case ESP_RST_SW: return "logiciel";
    case ESP_RST_PANIC: return "plantage";
    case ESP_RST_INT_WDT: return "chien de garde des interruptions";
    case ESP_RST_TASK_WDT: return "chien de garde des taches";
    case ESP_RST_WDT: return "chien de garde";
    case ESP_RST_DEEPSLEEP: return "sortie de veille";
    case ESP_RST_BROWNOUT: return "baisse de tension";
    case ESP_RST_SDIO: return "SDIO";
    case ESP_RST_USB: return "USB";
    case ESP_RST_JTAG: return "JTAG";
    case ESP_RST_EFUSE: return "efuse";
    case ESP_RST_PWR_GLITCH: return "creux d'alimentation";
    case ESP_RST_CPU_LOCKUP: return "blocage du processeur";
    default: return "inconnue";
  }
}

}  // namespace

extern "C" void app_main() {
  board::start();
  serial::start();
  audio::start();
  const std::string id = board::display_id();
#ifdef BEACON_PERF
  // Mesure des performances (lv_conf.h) : les lignes du moniteur de LVGL sur
  // la liaison, en lignes de journal « # … » (ASCII, sans le saut de ligne).
  lv_log_register_print_cb([](lv_log_level_t, const char* buf) {
    std::string line(buf);
    while (!line.empty() && (line.back() == '\n' || line.back() == '\r')) line.pop_back();
    serial::log("%s", line.c_str());
  });
  beacon::crowpanel::perf::log = [](const char* name, long us) {
    if (us >= 1000) serial::log("chrono %s : %ld ms", name, us / 1000);
  };
  serial::log("mesure des performances active (BEACON_PERF)");
#endif
  serial::log("pret (agent-beacon crowpanel-p4, firmware %s, id %s, redemarrage : %s)", BEACON_VERSION, id.c_str(), reset_text());

  beacon::Link link(beacon::crowpanel::hello(id, BEACON_VERSION),
                    [](std::string_view line) { return serial::write_line(line); });

  beacon::crowpanel::Screen* screen = nullptr;
  lvgl_port_lock(0);
  screen = new beacon::crowpanel::Screen();
  lvgl_port_unlock();
  screen->on_sound = [](const std::string& kind) {
    bool queued = audio::play(kind);
    serial::log("son : %s%s", kind.c_str(), queued ? "" : " (file pleine, ignore)");
  };
  // Journal en ASCII : ni le texte du résultat ni la sorte traduite.
  screen->on_result = [](const beacon::Result& r) {
    serial::log("resultat %s %s : %s", r.what.c_str(), r.id.c_str(), r.ok ? "ok" : "refuse");
  };

  beacon::Link::State shown = beacon::Link::State::Disconnected;
  bool saver = false;  // économiseur montré : rétroéclairage baissé
  char buf[2048];
  for (;;) {
    uint64_t now = now_ms();
    lvgl_port_lock(0);
    size_t n;
    while ((n = serial::read(buf, sizeof buf)) > 0) link.feed(buf, n, now);
    link.tick(now);
#ifdef BEACON_PERF
    int64_t shown_at = esp_timer_get_time();
    screen->show(link, now);
    // Construction d'une page (objets LVGL, hors rendu) : le moniteur de LVGL
    // ne la voit pas, elle se fait ici sous le verrou.
    int64_t built_us = esp_timer_get_time() - shown_at;
    if (built_us >= 5000) {
      // Rendu forcé tout de suite (sinon fait par la tâche de LVGL) : la
      // reconstruction entière, objets et pixels.
      int64_t render_at = esp_timer_get_time();
      lv_refr_now(nullptr);
      int64_t render_us = esp_timer_get_time() - render_at;
      serial::log("mise a jour de l'ecran : %d ms + rendu %d ms = %d ms", int(built_us / 1000), int(render_us / 1000),
                  int((built_us + render_us) / 1000));
    }
#else
    screen->show(link, now);
#endif
    beacon::Link::State state = link.state();
    bool saver_now = screen->saver_on();
    // Tas de LVGL relevé à chaque bascule de l'économiseur (évènement qui
    // revient) : un plancher qui monte d'une fois sur l'autre = une fuite.
    lv_mem_monitor_t mem{};
    if (saver_now != saver) lv_mem_monitor(&mem);
    lvgl_port_unlock();
    if (saver_now != saver) {
      saver = saver_now;
      board::backlight(saver ? kBacklightSaver : kBacklightOn);
      serial::log("economiseur : %s (memoire lvgl : %u Kio utilises, max %u Kio, libre %u Kio, frag %u %%)",
                  saver ? "allume" : "eteint", unsigned((mem.total_size - mem.free_size) / 1024),
                  unsigned(mem.max_used / 1024), unsigned(mem.free_size / 1024), unsigned(mem.frag_pct));
    }
    if (state != shown) {
      shown = state;
      serial::log("liaison : %s", state == beacon::Link::State::Linked       ? "reliee"
                                  : state == beacon::Link::State::Refused    ? "refusee"
                                                                              : "deconnectee");
    }
    vTaskDelay(kLoopPeriod);
  }
}
