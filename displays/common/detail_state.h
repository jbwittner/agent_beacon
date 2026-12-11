// detail_state.h — le détail d'une session (CrowPanel), sans LVGL : ce
// qu'il montre dans l'instantané courant (la session, sa demande, la
// notification d'où il a été ouvert), quand il se ferme, et les gestes
// Autoriser / Refuser / Acquitter, un seul à la fois, jusqu'au result du
// serveur ou 10 s sans réponse.
//
// Jamais d'autorisation implicite : un geste ne part que par Link, qui
// refuse ce que le dernier instantané ne propose pas ; une demande disparue
// n'a plus de boutons. Le CrowPanel ferme le détail dès qu'un geste part :
// fermer ne fait pas oublier ce geste, son result s'affiche dans la barre
// d'état (status) ; un second geste n'est envoyé qu'après ce result.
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
  // close : ferme la vue (session, notification) ; le geste envoyé, son
  // résultat et la demande décidée restent : le CrowPanel ferme le détail dès
  // qu'un geste part, le résultat va dans la barre d'état.
  void close();
  // reset : oublie tout (liaison perdue).
  void reset();
  bool is_open() const { return open_; }

  // resolve : remplit v pour l'instantané s ; faux (et le détail se ferme)
  // quand ni la session ni la notification n'y sont plus.
  bool resolve(const Snapshot& s, View& v);
  // focus_target : la session dont le détail demande le transcript (message
  // focus) : ouverte, sans demande montrée ; vide sinon (fermé, boîte de
  // permission ou question).
  std::string focus_target(const Snapshot& s);
  // holds_request : ouvert sur une demande en cours (le retour à l'accueil
  // attend).
  bool holds_request(const Snapshot& s);

  // decide / dismiss : le geste sur la demande ou la notification montrée.
  // expected : id de la demande (notification) que le panneau dessinait au
  // moment de l'appui ; une autre à sa place → Unknown, rien d'envoyé (vide :
  // pas de contrôle). Pendant l'attente d'un result (busy), rien n'est envoyé
  // et NotSent est rendu (« Décision précédente en cours. »). Sent : écrit sur
  // la liaison (ou demande déjà acceptée par le serveur : rien de plus à faire).
  Link::Gesture decide(Link& link, std::string_view answer, uint64_t now_ms, std::string_view expected = {});
  Link::Gesture dismiss(Link& link, uint64_t now_ms, std::string_view expected = {});
  void on_result(const Result& r, uint64_t now_ms);
  void tick(uint64_t now_ms);

  bool busy() const { return busy_; }
  // decided : une décision acceptée par le serveur pour cette demande (les
  // boutons restent grisés jusqu'à ce qu'elle disparaisse de l'instantané).
  bool decided(const Request& r) const { return !decided_.empty() && r.id == decided_; }
  // feedback : pourquoi le dernier geste n'est pas parti (pour le détail
  // ouvert) ; vide : rien. subject : la demande (notification) montrée
  // maintenant ; une raison qui parlait d'une autre n'est pas montrée (vide :
  // pas de contrôle).
  std::string feedback(uint64_t now_ms, std::string_view subject = {}) const;

  // status : le geste envoyé, pour la barre d'état : « envoi… · <titre> »
  // pendant l'attente, puis kFeedbackMs « ✓ Autorisée · <titre> », « ✗ Refusée
  // · <titre> », « ✓ Acquittée · <titre> », « ✗ <refus du serveur> · <titre> »,
  // « Pas de réponse du serveur · <titre> » ; vide sinon. <titre> : la session
  // du geste, relevée à l'envoi.
  enum class Tone { Neutral, Ok, Error };
  std::string status(uint64_t now_ms) const;
  Tone tone(uint64_t now_ms) const;

 private:
  void sent(Link::Gesture g, std::string what, std::string id, std::string ok_text, std::string title, uint64_t now_ms);
  void report(std::string text, Tone tone, uint64_t now_ms);
  void say(std::string text, uint64_t now_ms, std::string subject = "");

  bool open_ = false;
  std::string session_id_, notice_id_;

  bool busy_ = false;
  std::string pending_what_, pending_id_, ok_text_, title_;
  uint64_t sent_at_ = 0;
  std::string decided_;  // demande dont la décision a été acceptée
  std::string feedback_;
  uint64_t feedback_until_ = 0;
  std::string feedback_subject_;  // id dont parle le retour ; vide : tous
  std::string status_;            // barre d'état
  Tone tone_ = Tone::Neutral;
  uint64_t status_until_ = 0;      // sans effet pendant l'attente (busy_)
};

// FocusSync : envoie le focus quand la cible change (Link::focus), et seulement
// alors ; un envoi qui n'est pas parti (hors liaison, écriture refusée) est
// refait au tour suivant.
class FocusSync {
 public:
  // sync : vrai si la cible vient de partir (changée et écrite).
  bool sync(Link& link, const std::string& target);

 private:
  std::string sent_;  // dernière cible envoyée avec succès ; vide : aucune
};

// gesture_text : pourquoi un geste n'est pas parti, en français ; vide pour
// Sent.
std::string gesture_text(Link::Gesture g);

}  // namespace beacon
