// notice_view.h — les notifications du rond en plein écran, par-dessus les
// pages : la plus urgente de la file (ordre du serveur), tout l'écran dans
// la couleur de sa sorte (orange permission, bleu question, rouge échec,
// vert fin) qui pulse à son arrivée, la mascotte de son fournisseur sur une
// pastille sombre (« ! » pour ce qui attend), le titre, la session, le
// début de la commande, depuis quand, le compte à rebours de la demande en
// anneau autour du cadran, « +N » et « toucher : suivante ».
//
// Un appui envoie dismiss pour la notification affichée et montre aussitôt
// la suivante (le serveur la retire de la file à l'instantané suivant) ;
// après la dernière, les pages reviennent. Une notification retirée ne
// revient pas tant qu'elle reste dans l'instantané (elle peut y rester si le
// serveur n'a pas encore répondu).
#pragma once

#include <lvgl.h>

#include <cstdint>
#include <memory>
#include <set>
#include <string>

#include "link.h"
#include "protocol.h"
#include "ui/mascot.h"

namespace beacon::round_s3 {

constexpr uint64_t kNoticePulseMs = 6000;  // fond pulsé à l'arrivée d'une notification

class NoticeView {
 public:
  // Construit la vue, cachée, sur parent.
  explicit NoticeView(lv_obj_t* parent);
  NoticeView(const NoticeView&) = delete;
  NoticeView& operator=(const NoticeView&) = delete;

  // show : à chaque tour de boucle, relié ou non ; envoie l'acquittement d'un
  // appui, montre la notification à afficher ou se cache. Vrai si elle est
  // montrée.
  bool show(Link& link, uint64_t now_ms);

 private:
  static void on_click(lv_event_t* e);
  const Notification* current(const Snapshot& s, size_t& visible) const;
  void draw(const Snapshot& s, const Notification& n, size_t visible);
  void watch(const Snapshot& s, uint64_t now_ms);
  void hide();

  lv_obj_t* root_ = nullptr;
  lv_obj_t* ring_ = nullptr;  // compte à rebours de la demande
  lv_obj_t* pill_ = nullptr;  // mascotte et origine, sur fond sombre
  lv_obj_t* origin_ = nullptr;
  lv_obj_t* title_ = nullptr;
  lv_obj_t* session_ = nullptr;
  lv_obj_t* command_ = nullptr;
  lv_obj_t* since_ = nullptr;
  lv_obj_t* more_ = nullptr;
  lv_obj_t* hint_ = nullptr;
  std::unique_ptr<Mascot> mascot_;
  std::string mascot_key_;
  std::string key_;    // contenu dessiné
  std::string shown_;  // id de la notification montrée
  std::string tapped_;  // appui à acquitter au prochain tour

  std::set<std::string> hidden_;  // acquittées ici, encore dans l'instantané
  std::set<std::string> seen_;    // vues sur cette liaison (fond pulsé pour une neuve)
  bool watching_ = false;         // un instantané reçu depuis la liaison
  uint32_t revision_ = 0;
  uint64_t pulse_until_ = 0;
};

}  // namespace beacon::round_s3
