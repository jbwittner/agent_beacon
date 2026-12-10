// detail.h — le panneau de détail d'une session, par-dessus la page (sur
// lv_layer_top, sous le plein écran « Déconnecté ») : outil, titre, projet,
// branche, modèle, contexte, durée ; la permission en attente avec sa
// commande, son compte à rebours et Autoriser / Refuser très écartés ; une
// question avec « réponse dans l'outil » ; une fin ouverte depuis sa
// notification avec Acquitter. Fermé par ✕ ou un toucher hors du panneau.
//
// La logique (ce qui est montré, un seul geste à la fois, résultat ou
// délai) est dans displays/common/detail_state.h ; ici, le dessin.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <string>

#include "detail_state.h"
#include "link.h"

namespace beacon::crowpanel {

// Géométrie (écran) : les scénarios de captures touchent ces boutons.
constexpr int kPanelX = 62;
constexpr int kPanelY = 40;
constexpr int kPanelW = 900;
constexpr int kPanelH = 520;
constexpr int kPanelPad = 24;
constexpr int kButtonW = 220;
constexpr int kButtonH = 72;
constexpr int kButtonY = kPanelY + kPanelH - kPanelPad - kButtonH;      // 464
constexpr int kAllowX = kPanelX + kPanelPad;                             // 86 : Autoriser, à gauche
constexpr int kDenyX = kPanelX + kPanelW - kPanelPad - kButtonW;         // 718 : Refuser, à droite
constexpr int kAckX = kDenyX;                                            // Acquitter, à droite
constexpr int kCloseSize = 56;
constexpr int kCloseX = kPanelX + kPanelW - 12 - kCloseSize;             // 894
constexpr int kCloseY = kPanelY + 12;                                    // 52
static_assert(kDenyX - (kAllowX + kButtonW) >= 400, "Autoriser et Refuser bien séparés (F33)");

class DetailView {
 public:
  explicit DetailView(lv_obj_t* layer);
  DetailView(const DetailView&) = delete;
  DetailView& operator=(const DetailView&) = delete;

  // show : à chaque tour de boucle, relié ; redessine quand ce qui est
  // montré change, met à jour sur place le compte à rebours et le retour.
  void show(DetailState& state, Link& link, uint64_t now_ms);
  void hide();

 private:
  static void on_dim(lv_event_t* e);
  static void on_close(lv_event_t* e);
  static void on_allow(lv_event_t* e);
  static void on_deny(lv_event_t* e);
  static void on_ack(lv_event_t* e);
  void build(const DetailState::View& v, const Snapshot& s, bool busy);
  lv_obj_t* button(const char* text, lv_color_t color, int x, lv_event_cb_t cb, bool enabled);
  void update(const DetailState::View& v);

  DetailState* state_ = nullptr;
  Link* link_ = nullptr;
  uint64_t now_ = 0;

  std::string digest_;
  lv_obj_t* dim_ = nullptr;
  lv_obj_t* panel_ = nullptr;
  lv_obj_t* countdown_ = nullptr;  // « Rendue à l'outil sans décision dans 3:25 »
  lv_obj_t* bar_ = nullptr;
  lv_obj_t* feedback_ = nullptr;   // « Envoyé… », résultat, erreur
  lv_obj_t* hint_ = nullptr;       // texte de la rangée des boutons quand rien d'autre
  int64_t total_s_ = 0;            // durée totale de la demande (barre)
  std::string subject_;  // demande (ou notification) dessinée : les gestes la visent
};

}  // namespace beacon::crowpanel
