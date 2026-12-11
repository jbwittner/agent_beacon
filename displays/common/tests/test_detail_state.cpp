// test_detail_state.cpp — le détail d'une session (detail_state.h) : ce
// qu'il montre, quand il se ferme, un seul geste à la fois, résultat ou
// délai.
#include "../detail_state.h"

#include "check.h"

using namespace beacon;

namespace {

std::string example(const std::string& name) { return check::read_file(std::string(EXAMPLES_DIR) + "/" + name); }

struct Bench {
  std::vector<std::string> sent;
  uint64_t now = 1000;
  Link link;
  DetailState d;

  Bench() : link(Hello{"sim", "crowpanel-p4", "0.0.1", true, true, {"requests", "sessions", "notifications"}, 32768},
                 [this](std::string_view l) {
                   sent.emplace_back(l);
                   return true;
                 }) {
    link.tick(now);
    receive(example("snapshot-crowpanel-p4.json"));
    sent.clear();
  }
  void receive(std::string text) {
    for (auto& c : text) {
      if (c == '\n') c = ' ';
    }
    link.feed(text + "\n", now);
  }
  DetailState::View view() {
    DetailState::View v;
    d.resolve(link.snapshot(), v);
    return v;
  }
};

const char* kResultOk = R"({"type":"result","for":"decision","id":"claude-code/toolu_01ABCD","ok":true,"text":""})";

}  // namespace

TEST(detail_session_et_sa_permission) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  DetailState::View v = b.view();
  CHECK(b.d.is_open());
  CHECK(v.session && v.session->id == "claude-code/sess-1");
  CHECK(v.request && v.request->id == "claude-code/toolu_01ABCD");
  CHECK(!v.notice);
  CHECK(b.d.holds_request(b.link.snapshot()));
}

TEST(detail_depuis_une_fin_retrouve_sa_session) {
  Bench b;
  b.d.open_notice("claude-code/sess-3#1796810400");
  DetailState::View v = b.view();
  CHECK(v.notice && v.notice->kind == "done");
  CHECK(v.session && v.session->id == "claude-code/sess-3");
  CHECK(!v.request);
  CHECK(!b.d.holds_request(b.link.snapshot()));
}

TEST(detail_question_sans_reponse_possible) {
  Bench b;
  b.d.open_session("opencode/ses_2");
  DetailState::View v = b.view();
  CHECK(v.request && v.request->kind == "question");
  CHECK(v.request->answers.empty());
}

TEST(detail_ferme_quand_la_session_disparait) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.receive(R"({"type":"snapshot","seq":2,"sessions":[],"requests":[],"notifications":[]})");
  DetailState::View v;
  CHECK(!b.d.resolve(b.link.snapshot(), v));
  CHECK(!b.d.is_open());
}

TEST(detail_demande_disparue_plus_de_boutons) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.receive(R"({"type":"snapshot","seq":2,"sessions":[{"id":"claude-code/sess-1","state":"running"}],"requests":[]})");
  DetailState::View v = b.view();
  CHECK(v.session);
  CHECK(!v.request);
  // Rien ne part pour une demande qui n'est plus là.
  CHECK(b.d.decide(b.link, kAllowOnce, b.now) == Link::Gesture::Unknown);
  CHECK(b.sent.empty());
  CHECK_EQ(b.d.feedback(b.now), std::string("Demande d\xC3\xA9j\xC3\xA0 trait\xC3\xA9""e."));
}

// Titre de la session de la demande de l'exemple (sess-1).
const std::string kTitle = "Protocole des afficheurs";

TEST(detail_un_seul_envoi_puis_resultat) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  CHECK(b.d.decide(b.link, kAllowOnce, b.now) == Link::Gesture::Sent);
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK(b.d.busy());
  CHECK_EQ(b.d.status(b.now), "envoi\xE2\x80\xA6 · " + kTitle);
  CHECK(b.d.tone(b.now) == DetailState::Tone::Neutral);
  // Appuis répétés pendant l'attente : rien de plus, et ce n'est pas « parti ».
  CHECK(b.d.decide(b.link, kAllowOnce, b.now) == Link::Gesture::NotSent);
  CHECK(b.d.decide(b.link, kDeny, b.now) == Link::Gesture::NotSent);
  CHECK_EQ(b.sent.size(), size_t(1));
  b.receive(kResultOk);
  Result r;
  CHECK(b.link.take_result(r));
  b.d.on_result(r, b.now);
  CHECK(!b.d.busy());
  CHECK_EQ(b.d.status(b.now), "\xE2\x9C\x93 Autoris\xC3\xA9""e · " + kTitle);
  CHECK(b.d.tone(b.now) == DetailState::Tone::Ok);
  CHECK_EQ(b.d.status(b.now + 3000), std::string(""));
}

// Le détail se ferme dès que le geste part : le résultat arrive détail
// fermé et s'affiche dans la barre d'état.
TEST(detail_ferme_le_geste_continue) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  CHECK(b.d.decide(b.link, kDeny, b.now) == Link::Gesture::Sent);
  b.d.close();
  CHECK(!b.d.is_open());
  CHECK(b.d.busy());
  CHECK_EQ(b.d.status(b.now), "envoi\xE2\x80\xA6 · " + kTitle);
  b.d.on_result(Result{"decision", "claude-code/toolu_01ABCD", true, ""}, b.now + 200);
  CHECK_EQ(b.d.status(b.now + 200), "\xE2\x9C\x97 Refus\xC3\xA9""e · " + kTitle);
}

// Un geste à la fois : pendant l'attente du résultat de A, le détail de B ne
// fait rien partir et dit pourquoi ; le résultat de A ne s'affiche pas dans
// le détail de B.
TEST(detail_un_geste_a_la_fois) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kAllowOnce, b.now);
  b.d.close();
  b.d.open_notice("claude-code/sess-3#1796810400");
  CHECK(b.d.dismiss(b.link, b.now + 100) == Link::Gesture::NotSent);
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK_EQ(b.d.feedback(b.now + 100), std::string("D\xC3\xA9""cision pr\xC3\xA9""c\xC3\xA9""dente en cours."));
  b.d.on_result(Result{"decision", "claude-code/toolu_01ABCD", true, ""}, b.now + 200);
  CHECK(b.d.is_open());
  CHECK_EQ(b.d.feedback(b.now + 200, "claude-code/sess-3#1796810400"), std::string(""));
  CHECK_EQ(b.d.status(b.now + 200), "\xE2\x9C\x93 Autoris\xC3\xA9""e · " + kTitle);
}

TEST(detail_lien_perdu_oublie_tout) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kAllowOnce, b.now);
  b.d.reset();
  CHECK(!b.d.is_open() && !b.d.busy());
  CHECK_EQ(b.d.status(b.now), std::string(""));
}

TEST(detail_refus_du_serveur_en_pause) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kDeny, b.now);
  Result r{"decision", "claude-code/toolu_01ABCD", false, "En pause : aucune d\xC3\xA9""cision accept\xC3\xA9""e"};
  b.d.on_result(r, b.now);
  CHECK_EQ(b.d.status(b.now), "\xE2\x9C\x97 " + r.text + " · " + kTitle);
  CHECK(b.d.tone(b.now) == DetailState::Tone::Error);
  // Un résultat pour un autre geste ne compte pas.
  b.d.decide(b.link, kDeny, b.now);
  b.d.on_result(Result{"decision", "autre", true, ""}, b.now);
  CHECK(b.d.busy());
}

TEST(detail_sans_resultat_apres_10_s) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kAllowOnce, b.now);
  b.d.tick(b.now + 9999);
  CHECK(b.d.busy());
  b.d.tick(b.now + 10000);
  CHECK(!b.d.busy());
  CHECK_EQ(b.d.status(b.now + 10000), "Pas de r\xC3\xA9ponse du serveur · " + kTitle);
  CHECK(b.d.tone(b.now + 10000) == DetailState::Tone::Error);
}

TEST(detail_acquitter_une_fin) {
  Bench b;
  b.d.open_notice("claude-code/sess-3#1796810400");
  CHECK(b.d.dismiss(b.link, b.now) == Link::Gesture::Sent);
  CHECK(b.sent.size() == 1 && b.sent[0].find("\"dismiss\"") != std::string::npos);
  b.d.close();
  b.d.on_result(Result{"dismiss", "claude-code/sess-3#1796810400", true, ""}, b.now);
  CHECK_EQ(b.d.status(b.now), std::string("\xE2\x9C\x93 Acquitt\xC3\xA9""e · Ranger les brouillons"));
}

TEST(detail_decidee_plus_rien_ne_part) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kAllowOnce, b.now);
  Result r;
  b.receive(kResultOk);
  CHECK(b.link.take_result(r));
  b.d.on_result(r, b.now);
  // L'instantané suivant n'est pas encore là : la demande est toujours
  // montrée, mais décidée ; un nouvel appui n'envoie rien (elle est déjà
  // acceptée : le détail peut se fermer).
  DetailState::View v = b.view();
  CHECK(v.request && b.d.decided(*v.request));
  CHECK(b.d.decide(b.link, kDeny, b.now + 500) == Link::Gesture::Sent);
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK_EQ(b.d.status(b.now + 500), "\xE2\x9C\x93 Autoris\xC3\xA9""e · " + kTitle);
}

// Le geste vise la demande que le panneau montrait : si une autre l'a
// remplacée entre-temps (même session), rien ne part.
TEST(detail_geste_lie_a_la_demande_dessinee) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  CHECK(b.d.decide(b.link, kAllowOnce, b.now, "claude-code/autre") == Link::Gesture::Unknown);
  CHECK(b.sent.empty());
  CHECK(b.d.decide(b.link, kAllowOnce, b.now, "claude-code/toolu_01ABCD") == Link::Gesture::Sent);
  CHECK_EQ(b.sent.size(), size_t(1));
}

// La raison d'un geste qui n'est pas parti ne vaut que pour la demande (ou
// notification) dont elle parle.
TEST(detail_raison_liee_a_sa_demande) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kAllowOnce, b.now, "claude-code/autre");
  CHECK(!b.d.feedback(b.now, "claude-code/autre").empty());
  CHECK_EQ(b.d.feedback(b.now, "claude-code/toolu_02"), std::string(""));
}

// Rouvrir le détail d'une demande décidée remet ses boutons : si elle est
// encore là, c'est le serveur qui refusera.
TEST(detail_rouvert_boutons_remis) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kAllowOnce, b.now);
  b.d.close();
  b.d.on_result(Result{"decision", "claude-code/toolu_01ABCD", true, ""}, b.now);
  b.d.open_session("claude-code/sess-1");
  DetailState::View v = b.view();
  CHECK(v.request && !b.d.decided(*v.request));
}

TEST(detail_cible_focus) {
  Bench b;
  CHECK_EQ(b.d.focus_target(b.link.snapshot()), std::string());  // fermé
  b.d.open_session("claude-code/sess-4");  // travaille, sans demande
  CHECK_EQ(b.d.focus_target(b.link.snapshot()), std::string("claude-code/sess-4"));
  b.d.open_session("claude-code/sess-1");  // attend une permission : la boîte, pas de transcript
  CHECK_EQ(b.d.focus_target(b.link.snapshot()), std::string());
  b.d.open_notice("claude-code/sess-3#1796810400");  // fin ouverte par sa notification
  CHECK_EQ(b.d.focus_target(b.link.snapshot()), std::string("claude-code/sess-3"));
  b.d.close();
  CHECK_EQ(b.d.focus_target(b.link.snapshot()), std::string());
}

TEST(detail_focus_sync) {
  Bench b;
  FocusSync sync;
  sync.sync(b.link, "");  // rien d'ouvert : rien à dire
  CHECK_EQ(b.sent.size(), size_t(0));
  CHECK(sync.sync(b.link, "claude-code/sess-4"));  // vrai : vient de partir
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK_EQ(b.sent.back(), encode_focus("claude-code/sess-4") + "\n");
  CHECK(!sync.sync(b.link, "claude-code/sess-4"));  // inchangé : rien de plus
  CHECK_EQ(b.sent.size(), size_t(1));
  sync.sync(b.link, "");
  CHECK_EQ(b.sent.back(), encode_focus("") + "\n");
  // Liaison perdue : rien ne part, réessayé au retour.
  b.now += 31000;
  b.link.tick(b.now);
  sync.sync(b.link, "claude-code/sess-3");
  for (const auto& s : b.sent) CHECK(s.find("sess-3") == std::string::npos);
  b.receive(example("snapshot-crowpanel-p4.json"));
  sync.sync(b.link, "claude-code/sess-3");
  CHECK_EQ(b.sent.back(), encode_focus("claude-code/sess-3") + "\n");
}
