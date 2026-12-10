// sim-round-s3 — simulateur de l'écran rond 2,1" sur le poste : la mise en
// page de la carte (ui/) dans une fenêtre SDL2 de 480×480, ou sans fenêtre
// pour les captures. Options et modes : displays/common/host/lvgl_sim.h.
//
//   ./dev.sh sim round-s3 [options]
//   ./dev.sh captures round-s3 [-o dossier] [scénario]
#include <memory>
#include <utility>

#include "host/lvgl_sim.h"
#include "ui/hello.h"
#include "ui/layout.h"
#include "ui/screen.h"
#include "version.h"

namespace {

class Sim : public beacon::host::SimScreen {
 public:
  Sim(beacon::host::SoundFn sound, beacon::host::ResultFn result) {
    screen_.on_sound = std::move(sound);
    screen_.on_result = std::move(result);
  }
  void show(beacon::Link& link, uint64_t now_ms) override { screen_.show(link, now_ms); }

 private:
  beacon::round_s3::Screen screen_;
};

}  // namespace

int main(int argc, char** argv) {
  beacon::host::SimSpec spec;
  spec.screen = "round-s3";
  spec.width = beacon::round_s3::kSize;
  spec.height = beacon::round_s3::kSize;
  spec.round = true;
  spec.hello = beacon::round_s3::hello("", BEACON_VERSION);
  spec.make = [](beacon::host::SoundFn sound, beacon::host::ResultFn result) {
    return std::make_unique<Sim>(std::move(sound), std::move(result));
  };
  return beacon::host::run_sim(argc, argv, std::move(spec));
}
