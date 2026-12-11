// detail.h — le détail d'une session, plein écran par-dessus la page (sur
// lv_layer_top, sous le plein écran « Déconnecté »), façon boîte de
// permission de Claude Code (S32) : en tête la demande et son origine, la
// commande en grand, la session, le compte à rebours, puis « ❯ 1. Autoriser »
// et « 2. Refuser » très écartés ; une question avec « réponse dans l'outil » ;
// une fin ouverte depuis sa notification avec Acquitter. Un geste qui part
// ferme le détail (son résultat s'affiche dans la barre d'état) ; un geste qui
// ne part pas le laisse ouvert avec sa raison. Fermé aussi par « esc » ou un
// toucher hors du cadre.
//
// La logique (ce qui est montré, un seul geste à la fois, résultat ou
// délai) est dans displays/common/detail_state.h ; ici, le dessin.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <string>
#include <utility>
#include <vector>

#include "detail_state.h"
#include "link.h"

namespace beacon::crowpanel {

// Géométrie (écran) : les scénarios de captures touchent ces boutons.
constexpr int kBoxX = 28;  // cadre de la boîte (bordure 1 px)
constexpr int kBoxY = 22;
constexpr int kBoxW = 968;
constexpr int kBoxH = 542;  // finit au-dessus de la barre d'état (kStatusTop 572), qui reste visible
constexpr int kButtonW = 220;
constexpr int kButtonH = 72;
constexpr int kButtonY = 464;
constexpr int kAllowX = 86;   // Autoriser, à gauche
constexpr int kDenyX = 718;   // Refuser, à droite
constexpr int kAckX = kDenyX;                                            // Acquitter, à droite
constexpr int kCloseSize = 56;
constexpr int kCloseX = 894;  // « esc »
constexpr int kCloseY = 52;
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
  // requested : le focus de la session ouverte vient de partir ; sans champ
  // focus pendant kFocusWaitMs, « chargement… » plutôt que « Rien en attente ».
  void requested(uint64_t now_ms) { requested_at_ = now_ms; }

 private:
  static void on_dim(lv_event_t* e);
  static void on_close(lv_event_t* e);
  static void on_allow(lv_event_t* e);
  static void on_deny(lv_event_t* e);
  static void on_ack(lv_event_t* e);
  void build(const DetailState::View& v, const Snapshot& s, bool busy);
  lv_obj_t* button(const std::string& number, const std::string& text, lv_color_t color, int x, lv_event_cb_t cb, bool enabled);
  void update(const DetailState::View& v);
  void transcript(const Focus& f);  // le détail de la session (champ focus), à la place de « Rien en attente »
  static std::vector<std::string> pages(const Focus& f);
  void go(int i);
  static void on_tab(lv_event_t* e);
  static void on_gesture(lv_event_t* e);
  void sent(Link::Gesture g);

  DetailState* state_ = nullptr;
  Link* link_ = nullptr;
  uint64_t now_ = 0;

  std::string digest_;
  lv_obj_t* dim_ = nullptr;
  lv_obj_t* panel_ = nullptr;      // le cadre, ses objets en coordonnées d'écran moins (kBoxX + 1, kBoxY + 1)
  lv_obj_t* countdown_ = nullptr;  // « rendue à l'outil sans décision dans 3:25 »
  lv_obj_t* bar_ = nullptr;        // reste du délai, en caractères
  lv_obj_t* feedback_ = nullptr;   // raison d'un geste qui n'est pas parti (rouge), sinon hint_
  std::string hint_;               // texte de la rangée des boutons quand rien d'autre
  int64_t total_s_ = 0;            // durée totale de la demande (barre)
  std::string subject_;  // demande (ou notification) dessinée : les gestes la visent
  // Durées qui courent : étiquette, et où relire since_s dans le focus de
  // l'instantané courant (sous-agent ou action, rang), avancées par update.
  struct Running {
    lv_obj_t* label;
    bool agent;
    size_t index;
  };
  std::vector<Running> running_;
  uint64_t requested_at_ = 0;  // dernier envoi du focus (requested)
  // Page du transcript : « fil », « taches », « agents », « fichiers » ;
  // revient à « fil » pour une autre session. tab_keys_ : onglets dessinés.
  std::string page_ = "fil";
  std::string page_session_;
  std::vector<std::string> tab_keys_;
  bool waiting_ = false;       // focus demandé, pas encore reçu
};

}  // namespace beacon::crowpanel
