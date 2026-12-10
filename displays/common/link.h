// link.h — la liaison d'un afficheur avec le serveur, sans matériel : ce que
// les deux écrans (et leurs simulateurs) font de la même façon. Le firmware
// lui donne les octets reçus (feed), l'heure (tick, au moins toutes les
// 100 ms) et une fonction d'envoi ; il dessine snapshot() quand revision()
// change.
//
// Règles du protocole (protocol/README.md, Séquence) :
//   - hello au démarrage puis toutes les 2 s tant qu'aucun instantané n'est
//     arrivé, et de nouveau dès 12 s sans message valide du serveur (serveur
//     redémarré, port rouvert), sans rien effacer ;
//   - ping toutes les 10 s une fois relié ;
//   - 30 s sans message valide : Déconnecté, tout est oublié ;
//   - error : refusé, son texte reste affiché jusqu'au prochain instantané ;
//   - une décision n'est envoyée que pour une demande du dernier instantané
//     qui propose cette réponse, un acquittement que pour une notification
//     du dernier instantané ; liaison perdue = rien d'envoyé, jamais
//     d'autorisation implicite.
//
// Heures en millisecondes d'une horloge monotone (esp_timer sur la carte,
// horloge virtuelle dans les tests). Pas de fil d'exécution : tout se passe
// dans les appels.
#pragma once

#include <cstdint>
#include <functional>
#include <string>
#include <string_view>

#include "protocol.h"

namespace beacon {

// Délais du protocole, en millisecondes.
constexpr uint64_t kHelloEveryMs = 2000;
constexpr uint64_t kHelloResumeMs = 12000;
constexpr uint64_t kPingEveryMs = 10000;
constexpr uint64_t kLinkTimeoutMs = 30000;

class Link {
 public:
  // Send reçoit une ligne complète, saut de ligne compris, à écrire telle
  // quelle sur le port ; faux si elle n'a pas pu partir entière.
  using Send = std::function<bool(std::string_view)>;

  enum class State {
    Disconnected,  // aucun instantané depuis le démarrage, ou liaison perdue
    Linked,        // un instantané valide reçu depuis moins de 30 s
    Refused,       // error reçu : refusal() à afficher
  };

  // Gesture : ce qu'il est advenu d'une décision ou d'un acquittement.
  enum class Gesture {
    Sent,        // envoyé ; result() dira s'il a pris effet
    NotLinked,   // pas relié : rien envoyé
    Unknown,     // pas dans le dernier instantané : rien envoyé
    NotOffered,  // réponse absente des answers de la demande : rien envoyé
    NotSent,     // écriture sur le port impossible : le geste n'est pas parti
  };

  Link(Hello hello, Send send);

  // feed : octets reçus du port, découpés en lignes ; une ligne plus longue
  // que la taille maximale annoncée est ignorée jusqu'à son saut de ligne.
  void feed(const char* data, size_t n, uint64_t now_ms);
  void feed(std::string_view data, uint64_t now_ms) { feed(data.data(), data.size(), now_ms); }

  // tick : délais (hello, ping, perte). Le premier appel envoie le premier
  // hello.
  void tick(uint64_t now_ms);

  State state() const { return state_; }
  // snapshot : le dernier instantané (vide hors de State::Linked).
  const Snapshot& snapshot() const { return snapshot_; }
  const std::string& refusal() const { return refusal_; }
  const Hello& hello() const { return hello_; }
  // revision : change à chaque changement à redessiner (instantané, état,
  // résultat d'un geste).
  uint32_t revision() const { return revision_; }

  // Comptes à rebours entre deux instantanés : secondes annoncées moins le
  // temps écoulé depuis la réception (au plus bas 0), ou plus le temps
  // écoulé ; -1 (inconnu) reste -1.
  int64_t countdown(int64_t seconds, uint64_t now_ms) const;
  int64_t count_up(int64_t seconds, uint64_t now_ms) const;

  Gesture decide(std::string_view request_id, std::string_view answer);
  Gesture dismiss(std::string_view notification_id);
  // focus : ouvre le détail d'une session (id de l'instantané), ou le ferme
  // (vide). Sans liaison : NotLinked, et rien n'est gardé (le détail
  // redemandera la session ouverte au retour, jamais une ancienne).
  // Gardé et renvoyé au premier instantané qui suit chaque reprise des hello
  // (le serveur oublie le focus à chaque hello).
  Gesture focus(std::string_view session_id);

  // take_sound : la sorte à faire sonner (une fois), vide sinon.
  std::string take_sound();
  // take_result : le dernier result reçu, une fois.
  bool take_result(Result& out);

  // Diagnostic : lignes reçues ignorées (trop longues, invalides).
  uint64_t ignored_lines() const { return ignored_; }

 private:
  void line(std::string_view text, uint64_t now_ms);
  bool send(const std::string& message);
  void send_hello(uint64_t now_ms);
  void forget();

  Hello hello_;
  Send send_;
  size_t max_line_;

  std::string buffer_;
  bool overflow_ = false;
  uint64_t ignored_ = 0;

  bool started_ = false;
  bool hello_mode_ = true;   // hello toutes les 2 s
  uint64_t last_valid_ = 0;  // dernier message valide du serveur
  uint64_t last_hello_ = 0;
  uint64_t last_ping_ = 0;
  uint64_t snapshot_at_ = 0;

  State state_ = State::Disconnected;
  Snapshot snapshot_;
  std::string refusal_;
  std::string sound_;
  Result result_;
  bool has_result_ = false;
  uint32_t revision_ = 0;
  std::string focus_;  // session ouverte ; vide : aucune
};

}  // namespace beacon
