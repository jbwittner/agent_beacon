// test_link.cpp — la liaison (link.h) sur une horloge virtuelle : hello,
// ping, reprise, perte, refus, gestes, découpage des lignes.
#include "../link.h"

#include "check.h"

using namespace beacon;

namespace {

// Bench : une liaison, ses envois, et l'heure virtuelle.
struct Bench {
  std::vector<std::string> sent;
  bool broken = false;  // le port refuse les écritures
  uint64_t now = 1000;
  Link link;

  explicit Bench(Hello h = hello()) : link(std::move(h), [this](std::string_view l) {
          if (broken) return false;
          sent.emplace_back(l);
          return true;
        }) {}

  static Hello hello() {
    return Hello{"sim-test", "console", "0.0.1", true, true, {"quotas", "agents", "notifications", "requests", "sessions"}, 4096};
  }

  // advance : l'heure avance de ms, par pas de 100 ms (comme la boucle d'un firmware).
  void advance(uint64_t ms) {
    for (uint64_t t = 0; t < ms; t += 100) {
      now += 100;
      link.tick(now);
    }
  }
  void receive(const std::string& line) { link.feed(line + "\n", now); }
  size_t count(const std::string& type) const {
    size_t n = 0;
    for (const auto& s : sent) {
      if (s.find("\"type\":\"" + type + "\"") != std::string::npos) ++n;
    }
    return n;
  }
};

const char* kSnapshot =
    R"({"type":"snapshot","seq":1,"server":"2.0.0","paused":false,"message":"","sound":"",)"
    R"("requests":[{"id":"r1","kind":"permission","text":"ls","answers":["allow_once","deny"],"remaining_s":100},)"
    R"({"id":"q1","kind":"question","answers":[]}],)"
    R"("notifications":[{"id":"r1","seq":7,"kind":"permission"},{"id":"s#1","seq":8,"kind":"done"}]})";

}  // namespace

TEST(liaison_hello_au_demarrage_puis_toutes_les_2_s) {
  Bench b;
  b.link.tick(b.now);
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK_EQ(b.sent[0], encode_hello(Bench::hello()) + "\n");
  b.advance(1900);
  CHECK_EQ(b.count("hello"), size_t(1));
  b.advance(100);
  CHECK_EQ(b.count("hello"), size_t(2));
  b.advance(10000);
  CHECK_EQ(b.count("hello"), size_t(7));
  CHECK_EQ(b.count("ping"), size_t(0));  // pas de ping avant d'être relié
  CHECK(b.link.state() == Link::State::Disconnected);
}

TEST(liaison_instantane_relie_hello_arretes_ping_toutes_les_10_s) {
  Bench b;
  b.link.tick(b.now);
  uint32_t rev = b.link.revision();
  b.receive(kSnapshot);
  CHECK(b.link.state() == Link::State::Linked);
  CHECK(b.link.revision() != rev);
  CHECK_EQ(b.link.snapshot().requests.size(), size_t(2));
  size_t hellos = b.count("hello");
  // Le serveur parle toutes les 10 s : jamais de reprise des hello.
  for (int i = 0; i < 3; ++i) {
    b.advance(9900);
    CHECK_EQ(b.count("ping"), size_t(i));
    b.advance(100);
    CHECK_EQ(b.count("ping"), size_t(i + 1));
    b.receive(kSnapshot);
  }
  CHECK_EQ(b.count("hello"), hellos);
  CHECK(b.link.state() == Link::State::Linked);
}

TEST(liaison_reprise_des_hello_apres_12_s_puis_perte_a_30_s) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  size_t hellos = b.count("hello");
  b.advance(11900);
  CHECK_EQ(b.count("hello"), hellos);
  b.advance(100);  // 12 s sans message : hello de nouveau, sans rien effacer
  CHECK_EQ(b.count("hello"), hellos + 1);
  CHECK(b.link.state() == Link::State::Linked);
  CHECK(!b.link.snapshot().requests.empty());
  size_t pings = b.count("ping");
  b.advance(2000);
  CHECK_EQ(b.count("hello"), hellos + 2);
  b.advance(15900);  // 29,9 s
  CHECK(b.link.state() == Link::State::Linked);
  CHECK_EQ(b.count("ping"), pings);  // en reprise des hello, plus de ping
  b.advance(100);  // 30 s : Déconnecté, tout oublié
  CHECK(b.link.state() == Link::State::Disconnected);
  CHECK(b.link.snapshot().requests.empty());
  CHECK(b.link.snapshot().notifications.empty());
  size_t now_hellos = b.count("hello");
  b.advance(4000);
  CHECK_EQ(b.count("hello"), now_hellos + 2);  // toujours toutes les 2 s
  b.receive(kSnapshot);  // reconnexion
  CHECK(b.link.state() == Link::State::Linked);
  b.advance(4000);
  CHECK_EQ(b.count("hello"), now_hellos + 2);
}

TEST(liaison_reprise_arretee_par_un_instantane) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  b.advance(13000);
  size_t hellos = b.count("hello");
  b.receive(kSnapshot);  // serveur redémarré : il a lu un hello et répond
  b.advance(8000);
  CHECK_EQ(b.count("hello"), hellos);
}

TEST(liaison_result_ne_suffit_pas_a_arreter_les_hello) {
  Bench b;
  b.link.tick(b.now);
  b.receive(R"({"type":"result","for":"dismiss","id":"x","ok":false,"text":"non"})");
  b.advance(2000);
  CHECK_EQ(b.count("hello"), size_t(2));
  CHECK(b.link.state() == Link::State::Disconnected);
  Result r;
  CHECK(b.link.take_result(r));
  CHECK_EQ(r.text, std::string("non"));
  CHECK(!b.link.take_result(r));
}

TEST(liaison_type_inconnu_garde_la_liaison) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  for (int i = 0; i < 5; ++i) {
    b.advance(10000);
    b.receive(R"({"type":"futur"})");
  }
  CHECK(b.link.state() == Link::State::Linked);  // 50 s, des messages valides
}

TEST(liaison_refus) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  b.receive(R"({"type":"error","text":"Identifiant déjà relié par un autre port : sim-test"})");
  CHECK(b.link.state() == Link::State::Refused);
  CHECK(b.link.refusal().find("Identifiant") == 0);
  CHECK(b.link.snapshot().requests.empty());
  CHECK(b.link.decide("r1", kAllowOnce) == Link::Gesture::NotLinked);
  b.advance(40000);  // le texte reste, pas de « Déconnecté »
  CHECK(b.link.state() == Link::State::Refused);
  b.receive(kSnapshot);
  CHECK(b.link.state() == Link::State::Linked);
  CHECK(b.link.refusal().empty());
}

TEST(liaison_decisions) {
  Bench b;
  b.link.tick(b.now);
  CHECK(b.link.decide("r1", kAllowOnce) == Link::Gesture::NotLinked);
  b.receive(kSnapshot);
  b.sent.clear();
  CHECK(b.link.decide("absente", kAllowOnce) == Link::Gesture::Unknown);
  CHECK(b.link.decide("q1", kAllowOnce) == Link::Gesture::NotOffered);  // question : montrer seulement
  CHECK(b.link.decide("r1", "allow_always") == Link::Gesture::NotOffered);
  CHECK(b.sent.empty());
  CHECK(b.link.decide("r1", kDeny) == Link::Gesture::Sent);
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK_EQ(b.sent[0], encode_decision("r1", kDeny) + "\n");
  // Liaison perdue : plus rien.
  b.advance(30000);
  CHECK(b.link.decide("r1", kAllowOnce) == Link::Gesture::NotLinked);
}

TEST(liaison_acquittements) {
  Bench b;
  b.link.tick(b.now);
  CHECK(b.link.dismiss("s#1") == Link::Gesture::NotLinked);
  b.receive(kSnapshot);
  b.sent.clear();
  CHECK(b.link.dismiss("autre") == Link::Gesture::Unknown);
  CHECK(b.link.dismiss("s#1") == Link::Gesture::Sent);
  CHECK_EQ(b.sent[0], encode_dismiss("s#1") + "\n");
}

TEST(liaison_son_une_fois) {
  Bench b;
  b.link.tick(b.now);
  std::string with_sound = kSnapshot;
  with_sound.replace(with_sound.find("\"sound\":\"\""), 10, "\"sound\":\"done\"");
  b.receive(with_sound);
  CHECK_EQ(b.link.take_sound(), std::string("done"));
  CHECK_EQ(b.link.take_sound(), std::string(""));
  b.receive(kSnapshot);
  CHECK_EQ(b.link.take_sound(), std::string(""));
}

TEST(liaison_comptes_a_rebours) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  CHECK_EQ(b.link.countdown(100, b.now), int64_t(100));
  b.advance(2500);
  CHECK_EQ(b.link.countdown(100, b.now), int64_t(98));
  CHECK_EQ(b.link.count_up(10, b.now), int64_t(12));
  CHECK_EQ(b.link.countdown(1, b.now), int64_t(0));
  CHECK_EQ(b.link.countdown(-1, b.now), int64_t(-1));
  CHECK_EQ(b.link.count_up(-1, b.now), int64_t(-1));
  b.receive(kSnapshot);  // le nouvel instantané repart de ses propres valeurs
  CHECK_EQ(b.link.countdown(100, b.now), int64_t(100));
}

TEST(liaison_decoupage_des_lignes) {
  Bench b;
  b.link.tick(b.now);
  std::string s = kSnapshot;
  // Par petits morceaux, fin de ligne CRLF.
  for (size_t i = 0; i < s.size(); i += 7) b.link.feed(s.substr(i, 7), b.now);
  CHECK(b.link.state() == Link::State::Disconnected);
  b.link.feed("\r\n", b.now);
  CHECK(b.link.state() == Link::State::Linked);
  // Ligne invalide, ligne vide : ignorées.
  b.link.feed("n'importe quoi\n\n", b.now);
  CHECK_EQ(b.link.ignored_lines(), uint64_t(1));
  // Ligne plus longue que max_bytes (4096, saut de ligne compris) : ignorée
  // en entier, la suivante est lue.
  std::string big = R"({"type":"snapshot","seq":9,"message":")" + std::string(5000, 'x') + "\"}";
  b.link.feed(big + "\n", b.now);
  CHECK_EQ(b.link.ignored_lines(), uint64_t(2));
  CHECK_EQ(b.link.snapshot().seq, uint64_t(1));
  std::string fits = R"({"type":"snapshot","seq":10,"message":")";
  fits += std::string(4095 - fits.size() - 2, 'y') + "\"}";
  CHECK_EQ(fits.size() + 1, size_t(4096));
  b.link.feed(fits + "\n", b.now);
  CHECK_EQ(b.link.snapshot().seq, uint64_t(10));
}

TEST(liaison_geste_non_parti) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  b.broken = true;
  CHECK(b.link.decide("r1", kAllowOnce) == Link::Gesture::NotSent);
  CHECK(b.link.dismiss("s#1") == Link::Gesture::NotSent);
  b.broken = false;
  CHECK(b.link.decide("r1", kAllowOnce) == Link::Gesture::Sent);
}

TEST(liaison_focus_sans_liaison) {
  Bench b;
  b.link.tick(b.now);
  CHECK(b.link.focus("essai/s1") == Link::Gesture::NotLinked);
  CHECK_EQ(b.count("focus"), size_t(0));
}

TEST(liaison_focus_renvoye_apres_hello) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  CHECK(b.link.focus("essai/s1") == Link::Gesture::Sent);
  CHECK_EQ(b.sent.back(), encode_focus("essai/s1") + "\n");
  // Le serveur se tait : l'écran reprend ses hello, puis le premier
  // instantané qui suit fait repartir le focus (le serveur l'oublie au hello).
  b.advance(12000);
  CHECK(b.count("hello") >= size_t(2));
  size_t before = b.count("focus");
  b.receive(kSnapshot);
  CHECK_EQ(b.count("focus"), before + 1);
  CHECK_EQ(b.sent.back(), encode_focus("essai/s1") + "\n");
  // Fermé : plus rien n'est renvoyé.
  CHECK(b.link.focus("") == Link::Gesture::Sent);
  CHECK_EQ(b.sent.back(), encode_focus("") + "\n");
  b.advance(12000);
  before = b.count("focus");
  b.receive(kSnapshot);
  CHECK_EQ(b.count("focus"), before);
}

// focus(B) hors liaison oublie A : au retour, la liaison ne renvoie rien
// d'elle-même (le détail redemandera la bonne session).
TEST(liaison_focus_oublie_hors_liaison) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  CHECK(b.link.focus("A") == Link::Gesture::Sent);
  b.advance(31000);  // perdue
  CHECK(b.link.focus("B") == Link::Gesture::NotLinked);
  size_t before = b.count("focus");
  b.receive(kSnapshot);
  CHECK_EQ(b.count("focus"), before);
}

// Écriture ratée : la liaison garde la session que le serveur connaît (A),
// pas celle qui n'est pas partie (B), pour la renvoyer après les hello.
TEST(liaison_focus_non_parti_garde_l_ancien) {
  Bench b;
  b.link.tick(b.now);
  b.receive(kSnapshot);
  CHECK(b.link.focus("A") == Link::Gesture::Sent);
  b.broken = true;
  CHECK(b.link.focus("B") == Link::Gesture::NotSent);
  b.broken = false;
  b.advance(12000);  // le serveur se tait : hello repris
  b.receive(kSnapshot);
  CHECK_EQ(b.sent.back(), encode_focus("A") + "\n");
}
