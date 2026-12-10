// host/scenario.h — lecture d'un scénario (displays/scenarios/*.txt) pour les
// simulateurs graphiques, qui le rejouent eux-mêmes sans fenêtre pour faire
// les captures de la doc. Même format, mêmes refus que le joueur du serveur
// (server/internal/scenario) :
//
//   {...}         message du serveur sur une ligne (type obligatoire)
//   // texte      commentaire ; ligne vide ignorée
//   @wait <ms>    attente
//   @shot <nom>   capture
//   @touch <x> <y> appui bref à cette position
//   @drag <x> <y> <x2> <y2>  glissement du doigt de (x, y) à (x2, y2)
//   @silence      le serveur se tait (ni battement ni instantané) jusqu'au
//                 prochain message : l'écran finit Déconnecté
//   @quit         fin
//
// Jamais compilé pour une carte.
#pragma once

#include <cstdint>
#include <string>
#include <string_view>
#include <vector>

namespace beacon::host {

struct Step {
  enum class Kind { Send, Wait, Shot, Touch, Drag, Silence, Quit };
  Kind kind = Kind::Send;
  int line = 0;         // numéro de ligne dans le fichier
  std::string message;  // Send : la ligne JSON telle quelle, sans saut de ligne
  std::string type;     // Send : type du message
  uint64_t ms = 0;      // Wait
  std::string name;     // Shot
  int x = 0, y = 0;     // Touch, Drag : position (départ) en pixels de l'écran
  int x2 = 0, y2 = 0;   // Drag : arrivée
};

// parse_scenario : faux avec error en français (« ligne N : … ») si une
// ligne n'est ni un message JSON avec un type, ni une commande connue bien
// formée, ni un commentaire.
bool parse_scenario(std::string_view text, std::vector<Step>& out, std::string& error);

}  // namespace beacon::host
