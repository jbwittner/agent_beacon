// detail_state.h — le détail d'une session (CrowPanel), sans LVGL : ce
// qu'il montre dans l'instantané courant (la session, sa demande, la
// notification d'où il a été ouvert), quand il se ferme, et les gestes
// Autoriser / Refuser / Acquitter, un seul à la fois, jusqu'au result du
// serveur ou 10 s sans réponse.
//
// Jamais d'autorisation implicite : un geste ne part que par Link, qui
// refuse ce que le dernier instantané ne propose pas ; une demande disparue
// n'a plus de boutons ; fermer le détail oublie le geste en cours (son
// result, s'il arrive, n'est plus montré).
#pragma once

#include <cstdint>
#include <string>
#include <string_view>

#include "link.h"

namespace beacon {

constexpr uint64_t kGestureTimeoutMs = 10000;  // sans result : « Pas de réponse »
constexpr uint64_t kFeedbackMs = 3000;         // durée d'un texte de retour

class DetailState {
 public:
  // View : ce que le détail montre ; nullptr : absent de l'instantané.
  struct View {
    const Session* session = nullptr;
    const Request* request = nullptr;      // permission d'abord, sinon question
    const Notification* notice = nullptr;  // celle d'où le détail a été ouvert
  };

  void open_session(std::string session_id);
  void open_notice(std::string notice_id);
  void close();
  bool is_open() const { return open_; }

  // resolve : remplit v pour l'instantané s ; faux (et le détail se ferme)
  // quand ni la session ni la notification n'y sont plus.
  bool resolve(const Snapshot& s, View& v);
  // holds_request : ouvert sur une demande en cours (le retour à l'accueil
  // attend).
  bool holds_request(const Snapshot& s);

  // decide / dismiss : le geste sur la demande ou la notification montrée.
  // expected : id de la demande (notification) que le panneau dessinait au
  // moment de l'appui ; une autre à sa place → Unknown, rien d'envoyé (vide :
  // pas de contrôle). Pendant l'attente d'un result (busy), rien n'est envoyé
  // et Sent est rendu.
  Link::Gesture decide(Link& link, std::string_view answer, uint64_t now_ms, std::string_view expected = {});
  Link::Gesture dismiss(Link& link, uint64_t now_ms, std::string_view expected = {});
  void on_result(const Result& r, uint64_t now_ms);
  void tick(uint64_t now_ms);

  bool busy() const { return busy_; }
  // decided : une décision acceptée par le serveur pour cette demande (les
  // boutons restent grisés jusqu'à ce qu'elle disparaisse de l'instantané).
  bool decided(const Request& r) const { return !decided_.empty() && r.id == decided_; }
  // feedback : le texte de retour à montrer ; vide : rien. subject : la
  // demande (notification) montrée maintenant ; un retour qui parlait d'une
  // autre n'est pas montré (vide : pas de contrôle).
  std::string feedback(uint64_t now_ms, std::string_view subject = {}) const;

 private:
  void sent(Link::Gesture g, std::string what, std::string id, std::string ok_text, uint64_t now_ms);
  void say(std::string text, uint64_t now_ms, std::string subject = "");

  bool open_ = false;
  std::string session_id_, notice_id_;

  bool busy_ = false;
  std::string pending_what_, pending_id_, ok_text_;
  uint64_t sent_at_ = 0;
  std::string decided_;  // demande dont la décision a été acceptée
  std::string feedback_;
  uint64_t feedback_until_ = 0;  // 0 avec busy_ : jusqu'au result
  std::string feedback_subject_;  // id dont parle le retour ; vide : tous
};

// gesture_text : pourquoi un geste n'est pas parti, en français ; vide pour
// Sent.
std::string gesture_text(Link::Gesture g);

}  // namespace beacon
