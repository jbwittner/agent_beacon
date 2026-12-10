// alert.h — l'alerte visuelle d'un écran, sans LVGL : toute demande ou
// notification jamais vue sur la liaison (agent qui termine, échec, question,
// permission) reste « à voir » jusqu'à ce qu'on touche l'écran ou qu'elle
// disparaisse de l'instantané. L'écran la montre tant que kind() n'est pas
// vide (le CrowPanel : bord pulsé de sa couleur). Le son de l'écran peut être
// coupé, l'alerte ne dépend pas de lui.
#pragma once

#include <iterator>
#include <map>
#include <string>

#include "protocol.h"

namespace beacon {

class Alert {
 public:
  // seen : à chaque nouvel instantané d'une liaison reliée. Rien n'est « à
  // voir » au premier instantané (rien de neuf à la connexion).
  void seen(const Snapshot& s);
  // lost : la liaison n'est plus reliée ; tout est oublié.
  void lost();
  // touch : l'écran a été touché ; ce qui était à voir est vu.
  void touch();
  // kind : sorte la plus urgente à voir (permission > question > failed >
  // done > autre), vide s'il n'y a rien.
  std::string kind() const;

 private:
  std::map<std::string, std::string> present_;  // clé → sorte, dernier instantané
  std::map<std::string, std::string> pending_;  // à voir : clé → sorte
  bool watching_ = false;
};

}  // namespace beacon
