#include "host/lvgl_sim.h"

#include <SDL.h>
#include <lvgl.h>
#include <signal.h>
#include <unistd.h>

#include <cstdio>
#include <cstdlib>
#include <fstream>
#include <sstream>
#include <string>
#include <vector>

#include "host/pty_port.h"
#include "host/scenario.h"

// Encodeur PNG de lodepng, compilé avec LVGL (LV_USE_LODEPNG) : son en-tête
// n'est pas utilisable en C++ tel que LVGL le livre.
extern "C" unsigned lodepng_encode24(unsigned char** out, size_t* outsize, const unsigned char* image, unsigned w,
                                     unsigned h);
extern "C" unsigned lodepng_encode32(unsigned char** out, size_t* outsize, const unsigned char* image, unsigned w,
                                     unsigned h);
extern "C" const char* lodepng_error_text(unsigned code);

namespace beacon::host {

namespace {

constexpr uint64_t kStepMs = 100;         // pas de la boucle des captures (comme un firmware)
constexpr uint64_t kHeartbeatMs = 10000;  // battement du serveur (protocol.Heartbeat)

volatile sig_atomic_t g_stop = 0;

std::vector<std::string> split(const std::string& s, char sep) {
  std::vector<std::string> out;
  size_t start = 0;
  for (;;) {
    size_t end = s.find(sep, start);
    std::string part = s.substr(start, end == std::string::npos ? std::string::npos : end - start);
    if (!part.empty()) out.push_back(part);
    if (end == std::string::npos) return out;
    start = end + 1;
  }
}

struct Options {
  Hello hello;
  std::string dir = default_sim_dir();
  bool verbose = false;
  std::string captures;  // dossier des captures : mode sans fenêtre
  std::string scenario;
};

bool parse_args(int argc, char** argv, const SimSpec& spec, Options& o) {
  o.hello = spec.hello;
  o.hello.id = "sim-" + spec.screen;
  for (int i = 1; i < argc; ++i) {
    std::string a = argv[i];
    auto value = [&](std::string& out) {
      if (i + 1 >= argc) return false;
      out = argv[++i];
      return true;
    };
    std::string v;
    if (a == "-id" && value(v)) {
      o.hello.id = v;
    } else if (a == "-modele" && value(v)) {
      o.hello.model = v;
    } else if (a == "-max-octets" && value(v)) {
      o.hello.max_bytes = size_t(std::strtoul(v.c_str(), nullptr, 10));
    } else if (a == "-rubriques" && value(v)) {
      o.hello.sections = split(v, ',');
    } else if (a == "-dossier" && value(v)) {
      o.dir = v;
    } else if (a == "-captures" && value(v) && value(o.scenario)) {
      o.captures = v;
    } else if (a == "-sans-reponse") {
      o.hello.can_reply = false;
    } else if (a == "-sans-son") {
      o.hello.sounds = false;
    } else if (a == "-v") {
      o.verbose = true;
    } else {
      std::fprintf(stderr, "sim : option inconnue ou incomplète : %s (voir l'en-tête de displays/common/host/lvgl_sim.h)\n",
                   a.c_str());
      return false;
    }
  }
  if (!valid_id(o.hello.id)) {
    std::fprintf(stderr, "sim : identifiant %s invalide (1 à 64 caractères parmi A-Z a-z 0-9 . _ -)\n", o.hello.id.c_str());
    return false;
  }
  return true;
}

// Report : ce que la liaison a de nouveau (état), et ce que l'écran remonte
// (son, résultat d'un geste), sur stdout.
class Report {
 public:
  void update(Link& link) {
    if (link.state() != state_) {
      state_ = link.state();
      switch (state_) {
        case Link::State::Linked: std::printf("== relié (serveur %s)\n", link.snapshot().server.c_str()); break;
        case Link::State::Disconnected: std::printf("== Déconnecté\n"); break;
        case Link::State::Refused: std::printf("== refusé : %s\n", link.refusal().c_str()); break;
      }
    }
  }

  // make : l'écran de spec, dont le son et les résultats s'écrivent ici.
  static std::unique_ptr<SimScreen> make(const SimSpec& spec) {
    return spec.make([](const std::string& kind) { std::printf("♪ son : %s\n", kind.c_str()); },
                     [](const Result& r) {
                       std::printf("<- résultat %s %s : %s\n", r.what.c_str(), r.id.c_str(), r.ok ? "ok" : r.text.c_str());
                     });
  }

 private:
  Link::State state_ = Link::State::Disconnected;
};

// --- Fenêtre ------------------------------------------------------------------

void on_signal(int) { g_stop = 1; }

// Fermer la fenêtre ou Cmd-Q (SDL_QUIT) : on s'arrête nous-mêmes, avant que
// le pilote SDL de LVGL ne détruise l'affichage ou LVGL entier sous nos pieds
// (il ne voit pas ces événements). Ctrl-C et SIGTERM : nos propres
// gestionnaires (ceux de SDL sont coupés), pour retirer le fichier .pty.
int SDLCALL quit_filter(void*, SDL_Event* e) {
  if (e->type == SDL_QUIT || (e->type == SDL_WINDOWEVENT && e->window.event == SDL_WINDOWEVENT_CLOSE)) {
    g_stop = 1;
    return 0;
  }
  return 1;
}

int run_window(const SimSpec& spec, const Options& opt) {
  PtyPort port;
  std::string error;
  if (!port.open(opt.dir, opt.hello.id, error)) {
    std::fprintf(stderr, "sim : %s\n", error.c_str());
    return 1;
  }
  struct sigaction sa {};
  sa.sa_handler = on_signal;
  sigaction(SIGINT, &sa, nullptr);
  sigaction(SIGTERM, &sa, nullptr);
  signal(SIGPIPE, SIG_IGN);
  SDL_SetHint(SDL_HINT_NO_SIGNAL_HANDLERS, "1");

  lv_init();
  lv_display_t* disp = lv_sdl_window_create(spec.width, spec.height);
  if (!disp) {
    std::fprintf(stderr, "sim : fenêtre SDL impossible : %s\n", SDL_GetError());
    return 1;
  }
  SDL_SetEventFilter(quit_filter, nullptr);
  std::string title = "Agent Beacon · " + opt.hello.id;
  lv_sdl_window_set_title(disp, title.c_str());
  lv_sdl_mouse_create();

  std::printf("# simulateur %s (%s, firmware %s) sur %s\n", opt.hello.id.c_str(), opt.hello.model.c_str(),
              opt.hello.firmware.c_str(), port.path().c_str());
  std::printf("# déclaré dans %s : le serveur l'ouvre en 10 s au plus\n", port.file().c_str());

  bool verbose = opt.verbose;
  Link link(opt.hello, [&](std::string_view line) {
    if (line.rfind("{\"type\":\"hello\"", 0) == 0) port.drop_unread();
    bool ok = port.write(line);
    if (!ok) std::printf("!! écriture sur %s impossible\n", port.path().c_str());
    if (verbose) std::printf("> %.*s", int(line.size()), line.data());
    return ok;
  });
  std::unique_ptr<SimScreen> screen = Report::make(spec);
  Report report;
  char buf[4096];

  while (!g_stop) {
    uint64_t now = SDL_GetTicks64();
    ssize_t n;
    while ((n = port.read(buf, sizeof buf)) > 0) link.feed(buf, size_t(n), now);
    link.tick(now);
    report.update(link);
    screen->show(link, now);
    uint32_t wait = lv_timer_handler();
    SDL_Delay(wait < 5 ? wait : 5);
  }
  std::printf("# arrêt\n");
  return 0;
}

// --- Captures -----------------------------------------------------------------

uint32_t g_virtual_ms = 0;
uint32_t virtual_tick() { return g_virtual_ms; }

std::vector<uint16_t> g_frame;  // RGB565, ce que recevrait la dalle

void flush_cb(lv_display_t* disp, const lv_area_t*, uint8_t*) { lv_display_flush_ready(disp); }

// Doigt virtuel des captures : @touch appuie à (x, y) pendant 100 ms, @drag glisse.
struct Finger {
  int32_t x = 0, y = 0;
  bool down = false;
} g_finger;

void finger_cb(lv_indev_t*, lv_indev_data_t* data) {
  data->point.x = g_finger.x;
  data->point.y = g_finger.y;
  data->state = g_finger.down ? LV_INDEV_STATE_PRESSED : LV_INDEV_STATE_RELEASED;
}

// write_png : l'image de la dalle en PNG 24 bits ; écran rond : 32 bits,
// transparente hors du cadran (ce que la dalle ne montre pas).
bool write_png(const SimSpec& spec, const std::string& path, std::string& error) {
  const unsigned w = unsigned(spec.width), h = unsigned(spec.height);
  const size_t channels = spec.round ? 4 : 3;
  std::vector<unsigned char> img(size_t(w) * h * channels);
  const double cx = w / 2.0, cy = h / 2.0, r2 = cx * cx;
  for (size_t i = 0; i < size_t(w) * h; ++i) {
    uint16_t v = g_frame[i];
    unsigned r = (v >> 11) & 0x1F, g = (v >> 5) & 0x3F, b = v & 0x1F;
    unsigned char* p = &img[i * channels];
    p[0] = (unsigned char)((r << 3) | (r >> 2));
    p[1] = (unsigned char)((g << 2) | (g >> 4));
    p[2] = (unsigned char)((b << 3) | (b >> 2));
    if (spec.round) {
      const size_t x = i % w, y = i / w;
      double dx = double(x) + 0.5 - cx, dy = double(y) + 0.5 - cy;
      p[3] = dx * dx + dy * dy <= r2 ? 255 : 0;
    }
  }
  unsigned char* png = nullptr;
  size_t size = 0;
  unsigned rc = spec.round ? lodepng_encode32(&png, &size, img.data(), w, h) : lodepng_encode24(&png, &size, img.data(), w, h);
  if (rc) {
    error = std::string("encodage PNG : ") + lodepng_error_text(rc);
    return false;
  }
  FILE* f = std::fopen(path.c_str(), "wb");
  bool ok = f && std::fwrite(png, 1, size, f) == size;
  if (f && std::fclose(f) != 0) ok = false;
  lv_free(png);
  if (!ok) error = "écriture de " + path + " impossible";
  return ok;
}

int run_captures(const SimSpec& spec, const Options& opt) {
  std::ifstream in(opt.scenario, std::ios::binary);
  if (!in) {
    std::fprintf(stderr, "captures : %s illisible\n", opt.scenario.c_str());
    return 1;
  }
  std::stringstream text;
  text << in.rdbuf();
  std::vector<Step> steps;
  std::string error;
  if (!parse_scenario(text.str(), steps, error)) {
    std::fprintf(stderr, "captures : %s : %s\n", opt.scenario.c_str(), error.c_str());
    return 1;
  }

  lv_init();
  lv_tick_set_cb(virtual_tick);
  g_frame.assign(size_t(spec.width) * spec.height, 0);
  lv_display_t* disp = lv_display_create(spec.width, spec.height);
  lv_display_set_color_format(disp, LV_COLOR_FORMAT_RGB565);
  lv_display_set_buffers(disp, g_frame.data(), nullptr, uint32_t(g_frame.size() * sizeof(uint16_t)),
                         LV_DISPLAY_RENDER_MODE_DIRECT);
  lv_display_set_flush_cb(disp, flush_cb);
  lv_indev_t* finger = lv_indev_create();
  lv_indev_set_type(finger, LV_INDEV_TYPE_POINTER);
  lv_indev_set_read_cb(finger, finger_cb);

  // Version fixe : les captures de la doc ne changent pas à chaque commit.
  Hello hello = opt.hello;
  hello.firmware = "2.0.0";
  Link link(hello, [](std::string_view line) {
    std::printf("> %.*s", int(line.size()), line.data());
    return true;
  });
  std::unique_ptr<SimScreen> screen = Report::make(spec);
  Report report;

  uint64_t now = 0;
  std::string last_snapshot;  // pour le battement
  uint64_t last_sent = 0;
  bool silent = false;  // après un error ou @silence, plus rien jusqu'au snapshot suivant

  auto settle = [&] {
    link.tick(now);
    report.update(link);
    screen->show(link, now);
    lv_timer_handler();
  };
  auto advance = [&](uint64_t ms) {
    for (uint64_t done = 0; done < ms; done += kStepMs) {
      now += kStepMs;
      g_virtual_ms = uint32_t(now);
      if (!silent && !last_snapshot.empty() && now - last_sent >= kHeartbeatMs) {
        link.feed(last_snapshot + "\n", now);
        last_sent = now;
      }
      settle();
    }
  };

  settle();  // premier hello
  for (const auto& step : steps) {
    switch (step.kind) {
      case Step::Kind::Send:
        link.feed(step.message + "\n", now);
        last_sent = now;
        if (step.type == "snapshot") {
          last_snapshot = step.message;
          silent = false;
        } else if (step.type == "error") {
          silent = true;
        }
        settle();
        break;
      case Step::Kind::Wait:
        advance(step.ms);
        break;
      case Step::Kind::Shot: {
        if (!valid_id(step.name)) {
          std::fprintf(stderr, "captures : ligne %d : nom de capture %s invalide (A-Z a-z 0-9 . _ -)\n", step.line,
                       step.name.c_str());
          return 1;
        }
        settle();
        lv_refr_now(disp);
        std::string path = opt.captures + "/" + step.name + ".png";
        if (!write_png(spec, path, error)) {
          std::fprintf(stderr, "captures : %s\n", error.c_str());
          return 1;
        }
        std::printf("# capture %s\n", path.c_str());
        break;
      }
      case Step::Kind::Touch:
        g_finger = {step.x, step.y, true};
        advance(kStepMs);
        g_finger.down = false;
        advance(kStepMs);
        break;
      case Step::Kind::Drag:
        // Doigt posé au départ, six pas jusqu'à l'arrivée, relevé là.
        g_finger = {step.x, step.y, true};
        advance(kStepMs);
        for (int i = 1; i <= 6; ++i) {
          g_finger.x = step.x + (step.x2 - step.x) * i / 6;
          g_finger.y = step.y + (step.y2 - step.y) * i / 6;
          advance(kStepMs);
        }
        g_finger.down = false;
        advance(kStepMs);
        break;
      case Step::Kind::Silence:
        silent = true;  // plus de battement : Déconnecté après 30 s
        break;
      case Step::Kind::Quit:
        return 0;
    }
  }
  return 0;
}

}  // namespace

int run_sim(int argc, char** argv, SimSpec spec) {
  Options opt;
  if (!parse_args(argc, argv, spec, opt)) return 2;
  setvbuf(stdout, nullptr, _IOLBF, 0);
  return opt.captures.empty() ? run_window(spec, opt) : run_captures(spec, opt);
}

}  // namespace beacon::host
