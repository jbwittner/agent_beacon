// screen.h — mise en page du CrowPanel 10.1" (1024×600), la même sur la
// carte et dans le simulateur : elle ne connaît que LVGL et displays/common,
// ni pilote, ni SDL, ni port.
//
// En haut, les onglets : « Tout » (l'accueil) puis un par outil de la
// rubrique tools, chacun avec ses agents qui travaillent (•) et qui
// attendent (cloche, orange). Dessous, la page choisie : PageAll ou
// PageTool. On change de page en touchant un onglet ou en glissant ;
// l'écran revient à « Tout » après une minute sans être touché.
// « Déconnecté » et le refus du serveur s'affichent en plein écran.
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <functional>
#include <memory>
#include <string>
#include <vector>

#include "alert.h"
#include "detail.h"
#include "detail_state.h"
#include "link.h"
#include "page_all.h"
#include "page_tool.h"
#include "pager.h"
#include "saver.h"
#include "saver_view.h"
#include "ui/owl.h"

namespace beacon::crowpanel {

constexpr int kWidth = 1024;
constexpr int kHeight = 600;

// Onglets : position fixe (les scénarios de captures les touchent) ;
// onglet i à x = kTabLeft + i × (kTabWidth + kTabGap), y = kTabTop.
constexpr int kTabLeft = 14;
constexpr int kTabTop = 10;
constexpr int kTabWidth = 200;
constexpr int kTabHeight = 40;
constexpr int kTabGap = 8;
// Zone des pages (sous les onglets) et barre d'état d'une ligne en bas.
constexpr int kContentTop = 62;
constexpr int kContentHeight = 500;
constexpr int kStatusTop = 572;

constexpr uint64_t kHomeAfterMs = 60000;  // retour à « Tout » sans toucher
constexpr int kHeartbeatSize = 12;        // témoin de vie, en haut à droite

class Screen {
 public:
  // Construit l'écran sur l'écran actif de l'affichage par défaut.
  Screen();
  Screen(const Screen&) = delete;
  Screen& operator=(const Screen&) = delete;

  // show : à chaque tour de boucle ; redessine ce qui a changé (instantané,
  // état de la liaison, page), fait revenir à l'accueil après inactivité,
  // prend le son et le résultat des gestes de la liaison (les gestes du
  // détail partent par elle).
  void show(Link& link, uint64_t now_ms);

  // Rappels du simulateur (et plus tard du firmware : haut-parleur) : son à
  // jouer, résultat d'un geste reçu.
  std::function<void(const std::string& kind)> on_sound;
  std::function<void(const Result& r)> on_result;

  // saver_on : l'économiseur est montré (le firmware baisse alors le
  // rétroéclairage).
  bool saver_on() const { return saver_shown_; }

 private:
  static void on_tab(lv_event_t* e);
  static void on_gesture(lv_event_t* e);
  void draw(const Link& link);
  void draw_tabs(const Snapshot& s);
  void draw_page(const Snapshot& s);
  void open(const std::string& session_id, const std::string& notice_id);
  void watch_alert(const Link& link, uint64_t now_ms);
  void draw_alert(const Link& link);
  static void on_alert(lv_event_t* e);
  void draw_banners(const Snapshot& s);
  void draw_clock(const Link& link, uint64_t now_ms);
  void draw_status(const Snapshot& s);
  void refresh_status(uint64_t now_ms);
  // Plein écran par-dessus tout : un cadre centré (démarrage, « Déconnecté »,
  // refus du serveur).
  enum class Cover { Boot, Disconnected, Refused };
  void boot_screen(const Hello& h);
  void full_screen(Cover kind, const std::string& title, const std::string& text, const std::string& detail = "");

  Pager pager_{kHomeAfterMs};
  uint64_t now_ = 0;
  bool drawn_ = false;
  uint32_t revision_ = 0;
  std::string digest_;  // contenu dessiné : on ne redessine que s'il change
  std::string page_;    // page dessinée
  bool dirty_ = false;  // page changée par un geste
  bool ever_linked_ = false;  // relié au moins une fois : sinon l'écran de démarrage
  bool saver_shown_ = false;

  lv_obj_t* tabs_ = nullptr;
  lv_obj_t* content_ = nullptr;
  lv_obj_t* overlay_ = nullptr;
  std::string overlay_key_;  // ce que montre le plein écran : refait seulement s'il change
  std::unique_ptr<Owl> overlay_owl_;  // le hibou du plein écran
  lv_obj_t* pulse_ = nullptr;         // bord pulsé de l'alerte (lv_layer_top), non cliquable
  Alert alert_;                      // demandes et notifications nouvelles, à voir
  std::string pulse_kind_;           // sorte montrée par le bord ; vide : caché
  lv_obj_t* alert_band_ = nullptr;   // qui est en cause : bandeau au-dessus de la barre d'état
  AlertItem alert_item_;             // ce qu'il montre (ouvert en le touchant)
  std::string alert_key_;            // contenu dessiné : refait seulement s'il change
  uint32_t watched_revision_ = 0;
  lv_obj_t* pause_ = nullptr;        // pause : « ‖ EN PAUSE » dans la rangée des onglets
  lv_obj_t* message_ = nullptr;      // message du serveur : bande au-dessus de la barre d'état
  lv_obj_t* message_text_ = nullptr;
  lv_obj_t* clock_ = nullptr;        // heure (HH:MM:SS), à droite des onglets
  lv_obj_t* linked_ = nullptr;       // « ● relié · », devant l'heure, seulement relié
  lv_obj_t* status_ = nullptr;       // barre d'état d'une ligne, en bas
  lv_obj_t* status_left_ = nullptr;  // sa partie gauche : compteurs ou geste du détail
  std::string status_counts_;        // « 3 en cours · 1 attend » du dernier instantané dessiné
  std::string status_shown_;         // ce que montre la partie gauche
  lv_obj_t* heartbeat_ = nullptr;    // témoin de vie qui pulse (lv_layer_top, tout en haut)
  PageAll all_;
  PageTool tool_;
  DetailState detail_;
  FocusSync focus_;  // session dont le détail demande le transcript (message focus)
  std::unique_ptr<DetailView> detail_view_;  // sur lv_layer_top, sous overlay_
  Saver saver_;
  std::unique_ptr<SaverView> saver_view_;  // sur lv_layer_top, entre le détail et le bord pulsé
};

}  // namespace beacon::crowpanel
