// pager.h — les pages d'un écran (onglets du CrowPanel, points de page du
// rond), sans LVGL : quelle page est montrée, glissement d'une page à
// l'autre sans boucler, retour à l'accueil (la première page) après un
// temps sans toucher l'écran.
//
// La liste des pages vient de l'instantané (une par outil, par
// fournisseur…) et change sous l'écran : la page montrée reste tant que sa
// clé existe, sinon l'écran revient à l'accueil.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>
#include <vector>

namespace beacon {

class Pager {
 public:
  // idle_ms : temps sans toucher (touch, select, next, previous) avant le
  // retour à la première page ; kNever : jamais (la page choisie reste).
  static constexpr uint64_t kNever = UINT64_MAX;
  explicit Pager(uint64_t idle_ms = 60000);

  // set_pages : nouvelles pages, la première est l'accueil ; la page
  // courante reste si sa clé est encore là. Liste vide : une page "".
  void set_pages(std::vector<std::string> keys);

  // select : montre la page key ; faux (rien ne change) si elle n'existe pas.
  bool select(std::string_view key, uint64_t now_ms);
  void next(uint64_t now_ms);      // page suivante, sans boucler
  void previous(uint64_t now_ms);  // page précédente, sans boucler
  void touch(uint64_t now_ms);     // l'écran a été touché
  void tick(uint64_t now_ms);      // retour à l'accueil après idle_ms

  const std::string& current() const { return pages_[index_]; }
  size_t index() const { return index_; }
  const std::vector<std::string>& pages() const { return pages_; }

 private:
  uint64_t idle_ms_;
  uint64_t last_touch_ = 0;
  std::vector<std::string> pages_{""};
  size_t index_ = 0;
};

}  // namespace beacon
