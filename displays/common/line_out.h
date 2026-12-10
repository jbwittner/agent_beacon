// line_out.h — assemblage des lignes de sortie d'un firmware : le journal
// (vprintf d'ESP-IDF, printf) et les lignes du protocole partagent le même
// port série. Chaque source garde son LineOut, qui ne rend que des lignes
// entières ; le firmware écrit chaque ligne rendue d'un seul tenant, sous un
// verrou : une ligne du protocole n'est jamais coupée par une ligne du
// journal (le serveur la jetterait, et une décision se perdrait). Une ligne
// plus longue que max (saut de ligne compris) est coupée et terminée par un
// saut de ligne : le journal ne bloque jamais.
#pragma once

#include <cstddef>
#include <functional>
#include <string>
#include <string_view>

namespace beacon {

class LineOut {
 public:
  explicit LineOut(size_t max) : max_(max < 2 ? 2 : max) {}

  // add : ajoute un morceau ; emit(ligne) pour chaque ligne complète, saut
  // de ligne compris.
  void add(std::string_view chunk, const std::function<void(std::string_view)>& emit);

 private:
  size_t max_;
  std::string pending_;  // début de ligne pas encore terminée
};

}  // namespace beacon
