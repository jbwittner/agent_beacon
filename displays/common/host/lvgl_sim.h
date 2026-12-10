// host/lvgl_sim.h — le simulateur graphique d'un écran sur le poste (LVGL +
// SDL2), commun à tous les écrans : chaque displays/<écran>/sim/main.cpp ne
// donne que sa taille, son hello et sa mise en page (ui/), le reste est ici.
//
//   ./dev.sh sim <écran> [options]
//       fenêtre, branchée au serveur par un pty comme le simulateur console :
//       le serveur en marche (service ou ./dev.sh run) l'ouvre comme une
//       carte au plus 10 s plus tard ; ./dev.sh scenario peut aussi le
//       piloter à la place du serveur. Fermer la fenêtre ou Ctrl-C arrête.
//
//   ./dev.sh captures <écran> [-o dossier] [scénario]
//       (programme -captures DOSSIER SCÉNARIO) sans fenêtre ni pty, avec une
//       horloge virtuelle : rejoue le scénario aussi vite que possible, un PNG
//       DOSSIER/<nom>.png par @shot, puis s'arrête (@touch : un doigt virtuel
//       appuie 100 ms à la position donnée ; @drag : il glisse). Comme le
//       joueur du serveur, renvoie le dernier instantané toutes les 10 s
//       pendant les attentes (sauf après un error ou @silence). Le firmware
//       annoncé vaut « 2.0.0 » : les images ne changent pas à chaque commit.
//       Écran rond : les coins hors du cadran sont transparents.
//
// Options (fenêtre ; -id, -modele, -max-octets, -rubriques, -sans-reponse
// et -sans-son valent aussi pour les captures) :
//   -id ID            identifiant de l'écran (défaut : sim-<écran>)
//   -modele NOM       modèle annoncé (défaut : celui de l'écran)
//   -max-octets N     taille maximale d'un instantané (défaut : celle de l'écran)
//   -rubriques LISTE  rubriques annoncées (défaut : celles de l'écran)
//   -sans-reponse     can_reply faux
//   -sans-son         sounds faux
//   -dossier DOSSIER  dossier des simulateurs (défaut : celui du serveur)
//   -v                montrer les lignes envoyées au serveur
//
// Sortie : changements d'état, son, résultats des gestes (et lignes envoyées
// avec -v, toujours en mode captures).
#pragma once

#include <cstdint>
#include <functional>
#include <memory>
#include <string>

#include "link.h"
#include "protocol.h"

namespace beacon::host {

// SimScreen : la mise en page d'un écran vue du simulateur.
class SimScreen {
 public:
  virtual ~SimScreen() = default;
  // show : à chaque tour de boucle (comme sur la carte).
  virtual void show(Link& link, uint64_t now_ms) = 0;
};

// Ce que l'écran remonte au simulateur, qui l'écrit sur sa sortie.
using SoundFn = std::function<void(const std::string& kind)>;
using ResultFn = std::function<void(const Result& r)>;

struct SimSpec {
  std::string screen;  // « crowpanel-p4 » : identifiant par défaut sim-<screen>
  int width = 0, height = 0;
  bool round = false;  // cadran rond : coins transparents dans les captures
  Hello hello;         // hello de la carte (l'identifiant est remplacé)
  // make : construit la mise en page sur l'affichage par défaut, une fois
  // LVGL prêt ; sound et result reçoivent ce qu'elle remonte.
  std::function<std::unique_ptr<SimScreen>(SoundFn sound, ResultFn result)> make;
};

// run_sim : lit les options et fait tourner le simulateur ; code de sortie.
int run_sim(int argc, char** argv, SimSpec spec);

}  // namespace beacon::host
