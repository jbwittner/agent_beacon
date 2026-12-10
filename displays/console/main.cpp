// console — simulateur d'afficheur en mode texte, derrière un port série
// simulé (pty) : la liaison de displays/common sans écran, pour essayer le
// serveur de bout en bout avant les simulateurs graphiques et les cartes.
//
//   ./dev.sh sim [options]
//
// Le simulateur crée un pty et le déclare dans le dossier « simulateurs » du
// cache du serveur ; le serveur (service ou ./dev.sh run) l'ouvre comme une
// carte branchée au plus 10 s plus tard, reçoit son hello, lui envoie ses
// instantanés. Le simulateur les résume à chaque changement ; on lui répond
// au clavier (une commande par ligne, aussi depuis un tube) :
//
//   a N    autoriser la demande N (numéro de la liste, ou son id)
//   r N    refuser la demande N
//   x [N]  acquitter la notification N (la première par défaut)
//   f N    ouvrir le détail de la session N (message focus) ; f seul le ferme
//   e      réafficher l'instantané en entier
//   v      montrer ou cacher les lignes envoyées au serveur
//   q      quitter (Ctrl-C aussi)
//
// Options :
//   -id ID            identifiant de l'écran (défaut : sim-console), clé de sa fiche
//   -modele NOM       modèle annoncé (défaut : console)
//   -max-octets N     taille maximale d'un instantané (défaut : 16384)
//   -rubriques LISTE  rubriques annoncées, séparées par des virgules
//                     (défaut : quotas,quota_history,agents,tools,notifications,requests,sessions,session_focus)
//   -sans-reponse     pas de boutons Autoriser / Refuser (can_reply faux)
//   -sans-son         pas de son (sounds faux)
//   -dossier DOSSIER  dossier des simulateurs (défaut : celui du serveur,
//                     selon AGENT_BEACON_HOME)
//   -v                montrer les lignes envoyées dès le départ
#include <poll.h>
#include <signal.h>
#include <time.h>
#include <unistd.h>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <string>
#include <vector>

#include "host/pty_port.h"
#include "link.h"

#ifndef BEACON_VERSION
#define BEACON_VERSION "dev"
#endif

using beacon::Link;

namespace {

volatile sig_atomic_t g_stop = 0;
void on_signal(int) { g_stop = 1; }

uint64_t now_ms() {
  timespec ts{};
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return uint64_t(ts.tv_sec) * 1000 + uint64_t(ts.tv_nsec) / 1000000;
}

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

std::string seconds_text(int64_t s) {
  if (s < 0) return "?";
  if (s < 120) return std::to_string(s) + " s";
  return std::to_string(s / 60) + " min";
}

// render : l'instantané en texte. times : avec ce qui change tout seul
// (« depuis », restes, durées) ; sans, il sert à savoir si quelque chose a
// vraiment changé.
std::string render(const Link& link, uint64_t now, bool times) {
  const beacon::Snapshot& s = link.snapshot();
  std::string o;
  o += "-- instantané";
  if (times) o += " " + std::to_string(s.seq);
  o += " · serveur " + s.server + (s.paused ? " · EN PAUSE (aucune décision acceptée)" : "") + "\n";
  if (!s.message.empty()) o += "   message : " + s.message + "\n";
  for (const auto& q : s.quotas) {
    std::vector<std::string> parts;
    if (!q.title.empty()) parts.push_back(q.title + (q.detail.empty() ? "" : " (" + q.detail + ")"));
    for (const auto& w : q.windows) {
      std::string p = w.caption + " " + w.value + " [" + w.level + "]";
      if (!w.count.empty()) p += " " + w.count;
      if (times && !w.reset.empty()) p += " " + w.reset;
      parts.push_back(p);
    }
    if (times && !q.refresh.empty()) parts.push_back(q.refresh);
    o += "   quota " + q.name + (q.test ? " (test)" : "") + " :";
    for (size_t i = 0; i < parts.size(); ++i) o += (i ? " · " : " ") + parts[i];
    o += "\n";
  }
  if (!s.agents.empty()) {
    o += "   agents :";
    for (const auto& a : s.agents) o += " " + a.name + " " + (a.badge.empty() ? "0" : a.badge);
    o += "\n";
  }
  if (!s.tools.empty()) {
    o += "   outils :";
    for (size_t i = 0; i < s.tools.size(); ++i) {
      const auto& t = s.tools[i];
      o += (i ? " · " : " ") + t.name;
      if (t.running) o += " ●" + std::to_string(t.running);
      if (t.waiting) o += " ⧗" + std::to_string(t.waiting);
    }
    o += "\n";
  }
  if (!s.sessions.empty() || s.sessions_more) {
    o += "   sessions (" + std::to_string(s.sessions.size()) +
         (s.sessions_more ? ", +" + std::to_string(s.sessions_more) + " retirées" : "") + ") :\n";
    for (const auto& x : s.sessions) {
      o += "     " + x.label + " · " + (x.name.empty() ? x.id : x.name) + " · " + x.state_label;
      if (!x.model.empty()) o += " · " + x.model;
      if (!x.context.empty()) o += " · " + x.context;
      if (times && !x.duration.empty()) o += " · " + x.duration;
      o += "\n";
    }
  }
  if (!s.requests.empty() || s.requests_more) {
    o += "   demandes (" + std::to_string(s.requests.size()) +
         (s.requests_more ? ", +" + std::to_string(s.requests_more) + " retirées" : "") + ") :\n";
    for (size_t i = 0; i < s.requests.size(); ++i) {
      const auto& r = s.requests[i];
      o += "     [" + std::to_string(i + 1) + "] " + r.title + " — " + r.text + " (" + r.label + ")";
      if (times) {
        o += " " + r.since_text + ", rendue à l'outil dans " + seconds_text(link.countdown(r.remaining_s, now));
      }
      o += r.answers.empty() ? " · montrer seulement" : " · a " + std::to_string(i + 1) + " / r " + std::to_string(i + 1);
      o += "\n";
    }
  }
  if (!s.notifications.empty() || s.notifications_more) {
    o += "   notifications (" + std::to_string(s.notifications.size()) +
         (s.notifications_more ? ", +" + std::to_string(s.notifications_more) + " retirées" : "") + ")" +
         (s.more.empty() ? "" : " " + s.more) + " :\n";
    for (size_t i = 0; i < s.notifications.size(); ++i) {
      const auto& n = s.notifications[i];
      o += "     [" + std::to_string(i + 1) + "] " + n.title;
      std::string who = n.session.empty() ? n.label : n.session;
      if (!who.empty()) o += " — " + who;
      if (times) o += " · " + n.since_text;
      if (times && n.is_new) o += " · nouvelle";
      o += "\n";
    }
  }
  if (s.has_focus) {
    const beacon::Focus& f = s.focus;
    o += "   focus : " + f.session_id;
    if (!f.available) {
      o += " · " + f.reason;
    } else {
      o += " · " + f.prompt + " · " + std::to_string(f.actions.size()) + " actions";
      if (!f.tasks_progress.empty()) o += " · tâches " + f.tasks_progress;
      if (!f.mode.empty()) o += " · mode " + f.mode;
    }
    o += "\n";
  }
  return o;
}

const char* gesture_text(Link::Gesture g) {
  switch (g) {
    case Link::Gesture::Sent: return "envoyé";
    case Link::Gesture::NotLinked: return "pas relié : rien envoyé";
    case Link::Gesture::Unknown: return "absent du dernier instantané : rien envoyé";
    case Link::Gesture::NotOffered: return "réponse non proposée pour cette demande : rien envoyé";
    case Link::Gesture::NotSent: return "écriture sur le port impossible : pas parti";
  }
  return "?";
}

// pick : l'id désigné par arg (numéro dans la liste, ou id tel quel) ;
// vide si le numéro est hors liste.
template <typename T>
std::string pick(const std::vector<T>& list, const std::string& arg) {
  if (arg.empty()) return list.empty() ? "" : list[0].id;
  char* end = nullptr;
  long n = std::strtol(arg.c_str(), &end, 10);
  if (end && *end == '\0' && n >= 1) return size_t(n) <= list.size() ? list[size_t(n) - 1].id : "";
  return arg;
}

void help() {
  std::printf(
      "commandes : a N (autoriser), r N (refuser), x [N] (acquitter), f N (détail de la session N), f (fermer le détail), e (instantané), v (lignes envoyées), q (quitter)\n");
}

struct Options {
  beacon::Hello hello{"sim-console", "console", BEACON_VERSION, true, true,
                      {"quotas", "quota_history", "agents", "tools", "notifications", "requests", "sessions", "session_focus"}, 16384};
  std::string dir = beacon::host::default_sim_dir();
  bool verbose = false;
};

bool parse_args(int argc, char** argv, Options& o) {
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
    } else if (a == "-sans-reponse") {
      o.hello.can_reply = false;
    } else if (a == "-sans-son") {
      o.hello.sounds = false;
    } else if (a == "-v") {
      o.verbose = true;
    } else {
      std::fprintf(stderr, "console : option inconnue ou incomplète : %s (voir l'en-tête de displays/console/main.cpp)\n",
                   a.c_str());
      return false;
    }
  }
  if (!beacon::valid_id(o.hello.id)) {
    std::fprintf(stderr, "console : identifiant %s invalide (1 à 64 caractères parmi A-Z a-z 0-9 . _ -)\n",
                 o.hello.id.c_str());
    return false;
  }
  return true;
}

}  // namespace

int main(int argc, char** argv) {
  Options opt;
  if (!parse_args(argc, argv, opt)) return 2;
  setvbuf(stdout, nullptr, _IOLBF, 0);  // ligne par ligne, même dans un tube

  beacon::host::PtyPort port;
  std::string error;
  if (!port.open(opt.dir, opt.hello.id, error)) {
    std::fprintf(stderr, "console : %s\n", error.c_str());
    return 1;
  }
  struct sigaction sa {};
  sa.sa_handler = on_signal;
  sigaction(SIGINT, &sa, nullptr);
  sigaction(SIGTERM, &sa, nullptr);
  signal(SIGPIPE, SIG_IGN);

  std::printf("# simulateur %s (%s, firmware %s) sur %s\n", opt.hello.id.c_str(), opt.hello.model.c_str(),
              opt.hello.firmware.c_str(), port.path().c_str());
  std::printf("# déclaré dans %s : le serveur l'ouvre en 10 s au plus\n", port.file().c_str());
  help();

  bool verbose = opt.verbose;
  Link link(opt.hello, [&](std::string_view line) {
    if (line.rfind("{\"type\":\"hello\"", 0) == 0) port.drop_unread();
    bool ok = port.write(line);
    if (!ok) std::printf("!! écriture sur %s impossible\n", port.path().c_str());
    if (verbose) std::printf("> %.*s", int(line.size()), line.data());
    return ok;
  });

  Link::State shown_state = Link::State::Disconnected;
  std::string shown;  // dernier résumé montré (sans les temps)
  std::string input;
  bool stdin_open = true;
  char buf[4096];

  while (!g_stop) {
    pollfd fds[2] = {{port.fd(), POLLIN, 0}, {STDIN_FILENO, short(stdin_open ? POLLIN : 0), 0}};
    ::poll(fds, stdin_open ? 2 : 1, 100);
    uint64_t now = now_ms();

    if (fds[0].revents & POLLIN) {
      ssize_t n;
      while ((n = port.read(buf, sizeof buf)) > 0) link.feed(buf, size_t(n), now);
    }
    if (stdin_open && (fds[1].revents & (POLLIN | POLLHUP))) {
      ssize_t n = ::read(STDIN_FILENO, buf, sizeof buf);
      if (n <= 0) {
        stdin_open = false;  // tube fermé : on continue sans clavier
      } else {
        input.append(buf, size_t(n));
      }
    }
    size_t nl;
    while ((nl = input.find('\n')) != std::string::npos) {
      std::string cmd = input.substr(0, nl);
      input.erase(0, nl + 1);
      std::vector<std::string> words = split(cmd, ' ');
      if (words.empty()) continue;
      std::string arg = words.size() > 1 ? words[1] : "";
      const std::string& w = words[0];
      if (w == "a" || w == "r") {
        std::string id = pick(link.snapshot().requests, arg);
        auto answer = w == "a" ? beacon::kAllowOnce : beacon::kDeny;
        if (id.empty()) {
          std::printf("-> demande %s introuvable\n", arg.c_str());
        } else {
          std::printf("-> décision %.*s pour %s : %s\n", int(answer.size()), answer.data(), id.c_str(),
                      gesture_text(link.decide(id, answer)));
        }
      } else if (w == "x") {
        std::string id = pick(link.snapshot().notifications, arg);
        if (id.empty()) {
          std::printf("-> notification %s introuvable\n", arg.empty() ? "(aucune)" : arg.c_str());
        } else {
          std::printf("-> acquittement de %s : %s\n", id.c_str(), gesture_text(link.dismiss(id)));
        }
      } else if (w == "f") {
        std::string id = arg.empty() ? "" : pick(link.snapshot().sessions, arg);
        if (!arg.empty() && id.empty()) {
          std::printf("-> session %s introuvable\n", arg.c_str());
        } else {
          std::printf("-> détail %s : %s\n", id.empty() ? "fermé" : id.c_str(), gesture_text(link.focus(id)));
        }
      } else if (w == "e") {
        if (link.state() == Link::State::Linked) {
          std::printf("%s", render(link, now, true).c_str());
        } else {
          std::printf("-- rien à montrer (pas relié)\n");
        }
      } else if (w == "v") {
        verbose = !verbose;
      } else if (w == "q") {
        g_stop = 1;
      } else {
        help();
      }
    }

    link.tick(now);

    if (link.state() != shown_state) {
      shown_state = link.state();
      switch (shown_state) {
        case Link::State::Linked: std::printf("== relié (serveur %s)\n", link.snapshot().server.c_str()); break;
        case Link::State::Disconnected: std::printf("== Déconnecté (30 s sans message du serveur)\n"); break;
        case Link::State::Refused: std::printf("== refusé : %s\n", link.refusal().c_str()); break;
      }
      shown.clear();
    }
    if (link.state() == Link::State::Linked) {
      std::string digest = render(link, now, false);
      if (digest != shown) {
        shown = digest;
        std::printf("%s", render(link, now, true).c_str());
      }
    }
    std::string sound = link.take_sound();
    if (!sound.empty()) std::printf("♪ son : %s\n", sound.c_str());
    beacon::Result r;
    if (link.take_result(r)) {
      std::printf("<- résultat %s %s : %s\n", r.what.c_str(), r.id.c_str(), r.ok ? "ok" : r.text.c_str());
    }
  }
  std::printf("# arrêt\n");
  return 0;
}
