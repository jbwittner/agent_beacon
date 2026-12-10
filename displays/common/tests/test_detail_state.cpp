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

TEST(detail_un_seul_envoi_puis_resultat) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  CHECK(b.d.decide(b.link, kAllowOnce, b.now) == Link::Gesture::Sent);
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK(b.d.busy());
  CHECK_EQ(b.d.feedback(b.now), std::string("Envoy\xC3\xA9\xE2\x80\xA6"));
  // Appuis répétés pendant l'attente : rien de plus.
  b.d.decide(b.link, kAllowOnce, b.now);
  b.d.decide(b.link, kDeny, b.now);
  CHECK_EQ(b.sent.size(), size_t(1));
  b.receive(kResultOk);
  Result r;
  CHECK(b.link.take_result(r));
  b.d.on_result(r, b.now);
  CHECK(!b.d.busy());
  CHECK_EQ(b.d.feedback(b.now), std::string("Autoris\xC3\xA9"));
  CHECK_EQ(b.d.feedback(b.now + 3000), std::string(""));
}

TEST(detail_refus_du_serveur_en_pause) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kDeny, b.now);
  Result r{"decision", "claude-code/toolu_01ABCD", false, "En pause : aucune d\xC3\xA9""cision accept\xC3\xA9""e"};
  b.d.on_result(r, b.now);
  CHECK_EQ(b.d.feedback(b.now), r.text);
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
  CHECK_EQ(b.d.feedback(b.now + 10000), std::string("Pas de r\xC3\xA9ponse du serveur."));
}

TEST(detail_acquitter_une_fin) {
  Bench b;
  b.d.open_notice("claude-code/sess-3#1796810400");
  CHECK(b.d.dismiss(b.link, b.now) == Link::Gesture::Sent);
  CHECK(b.sent.size() == 1 && b.sent[0].find("\"dismiss\"") != std::string::npos);
  b.d.on_result(Result{"dismiss", "claude-code/sess-3#1796810400", true, ""}, b.now);
  CHECK_EQ(b.d.feedback(b.now), std::string("Acquitt\xC3\xA9"));
  // Fermer oublie tout.
  b.d.close();
  CHECK(!b.d.is_open() && !b.d.busy());
  CHECK_EQ(b.d.feedback(b.now), std::string(""));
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
  // montrée, mais décidée ; un nouvel appui n'envoie rien.
  DetailState::View v = b.view();
  CHECK(v.request && b.d.decided(*v.request));
  CHECK(b.d.decide(b.link, kDeny, b.now + 500) == Link::Gesture::Sent);
  CHECK_EQ(b.sent.size(), size_t(1));
  CHECK_EQ(b.d.feedback(b.now + 500), std::string("Autoris\xC3\xA9"));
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

// Le texte de retour ne vaut que pour la demande (ou notification) dont il
// parle : une nouvelle demande de la même session ne montre pas « Autorisé ».
TEST(detail_retour_lie_a_sa_demande) {
  Bench b;
  b.d.open_session("claude-code/sess-1");
  b.d.decide(b.link, kAllowOnce, b.now, "claude-code/toolu_01ABCD");
  b.d.on_result(Result{"decision", "claude-code/toolu_01ABCD", true, ""}, b.now);
  CHECK_EQ(b.d.feedback(b.now, "claude-code/toolu_01ABCD"), std::string("Autoris\xC3\xA9"));
  CHECK_EQ(b.d.feedback(b.now, "claude-code/toolu_02"), std::string(""));
}
