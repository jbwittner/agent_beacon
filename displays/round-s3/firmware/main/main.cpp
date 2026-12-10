// main.cpp — firmware de l'écran rond : la boucle du simulateur fenêtre
// (displays/common/host/lvgl_sim.cpp) sur la carte. Lire l'USB → Link,
// battements et délais (Link::tick), dessin (Screen::show), bips du buzzer.
// La tâche d'esp_lvgl_port appelle lv_timer_handler et les rappels des
// touchers, qui marquent l'acquittement à envoyer (NoticeView, Cover) : la
// boucle tient donc le verrou de LVGL pendant tout ce qui touche Link et
// Screen.
#include <cstdint>
#include <string>

#include "beeps.h"
#include "board.h"
#include "esp_lvgl_port.h"
#include "esp_timer.h"
#include "freertos/FreeRTOS.h"
#include "freertos/task.h"
#include "link.h"
#include "serial.h"
#include "ui/hello.h"
#include "ui/screen.h"
#include "version.h"

namespace {

constexpr TickType_t kLoopPeriod = pdMS_TO_TICKS(10);  // Link::tick au moins toutes les 100 ms ; bips au pas de 10 ms
constexpr uint8_t kBacklightOn = 80;
constexpr uint8_t kBacklightSaver = 15;  // économiseur, comme le CrowPanel

uint64_t now_ms() { return uint64_t(esp_timer_get_time() / 1000); }

}  // namespace

extern "C" void app_main() {
  serial::start();
  board::start();
  const std::string id = board::display_id();
  serial::log("pret (agent-beacon round-s3, firmware %s, id %s)", BEACON_VERSION, id.c_str());

  beacon::Link link(beacon::round_s3::hello(id, BEACON_VERSION),
                    [](std::string_view line) { return serial::write_line(line); });

  beacon::BeepPlayer beeps;
  beacon::round_s3::Screen* screen = nullptr;
  lvgl_port_lock(0);
  screen = new beacon::round_s3::Screen();
  lvgl_port_unlock();
  screen->on_sound = [&beeps](const std::string& kind) {
    beeps.start(kind, now_ms());
    serial::log("son : %s", kind.c_str());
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
    screen->show(link, now);
    beacon::Link::State state = link.state();
    bool saver_now = screen->saver_on();
    lvgl_port_unlock();
    board::buzzer(beeps.on(now_ms()));
    if (saver_now != saver) {
      saver = saver_now;
      board::backlight(saver ? kBacklightSaver : kBacklightOn);
      serial::log("economiseur : %s", saver ? "allume" : "eteint");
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
