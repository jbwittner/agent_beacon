// test_alert.cpp — alerte visuelle (alert.h) : ce qui est nouveau reste à
// voir jusqu'au toucher ou à sa disparition, jamais au premier instantané.
#include "../alert.h"

#include "check.h"

using beacon::Alert;
using beacon::Notification;
using beacon::Request;
using beacon::Snapshot;

namespace {

Notification notice(const std::string& id, const std::string& kind, const std::string& request_id = "") {
  Notification n;
  n.id = id;
  n.kind = kind;
  n.request_id = request_id;
  return n;
}

Request request(const std::string& id, const std::string& kind) {
  Request r;
  r.id = id;
  r.kind = kind;
  return r;
}

}  // namespace

TEST(alert_rien_au_premier_instantane) {
  Alert a;
  Snapshot s;
  s.notifications.push_back(notice("n1", "done"));
  a.seen(s);
  CHECK(a.kind().empty());
  a.seen(s);
  CHECK(a.kind().empty());
}

TEST(alert_fin_reste_jusquau_toucher) {
  Alert a;
  Snapshot s;
  a.seen(s);
  s.notifications.push_back(notice("n1", "done"));
  a.seen(s);
  CHECK_EQ(a.kind(), std::string("done"));
  a.seen(s);  // instantané suivant, rien de neuf : toujours à voir
  CHECK_EQ(a.kind(), std::string("done"));
  a.touch();
  CHECK(a.kind().empty());
  a.seen(s);  // vue : ne revient pas
  CHECK(a.kind().empty());
}

TEST(alert_disparue_nest_plus_a_voir) {
  Alert a;
  Snapshot s;
  a.seen(s);
  s.notifications.push_back(notice("n1", "failed"));
  a.seen(s);
  CHECK_EQ(a.kind(), std::string("failed"));
  a.seen(Snapshot{});  // acquittée ailleurs (page, autre écran)
  CHECK(a.kind().empty());
}

TEST(alert_la_plus_urgente) {
  Alert a;
  Snapshot s;
  a.seen(s);
  s.notifications.push_back(notice("n1", "done"));
  a.seen(s);
  s.notifications.push_back(notice("n2", "failed"));
  a.seen(s);
  CHECK_EQ(a.kind(), std::string("failed"));
  s.requests.push_back(request("r1", "question"));
  s.notifications.push_back(notice("r1", "question", "r1"));
  a.seen(s);
  CHECK_EQ(a.kind(), std::string("question"));
  s.requests.push_back(request("r2", "permission"));
  a.seen(s);
  CHECK_EQ(a.kind(), std::string("permission"));
  s.requests.clear();
  s.notifications.resize(2);
  a.seen(s);
  CHECK_EQ(a.kind(), std::string("failed"));
}

TEST(alert_demande_sans_notification) {
  // Notifications de demande coupées par le serveur : la demande alerte seule.
  Alert a;
  Snapshot s;
  a.seen(s);
  s.requests.push_back(request("r1", "permission"));
  a.seen(s);
  CHECK_EQ(a.kind(), std::string("permission"));
}

TEST(alert_liaison_perdue_oublie_tout) {
  Alert a;
  Snapshot s;
  a.seen(s);
  s.notifications.push_back(notice("n1", "done"));
  a.seen(s);
  a.lost();
  CHECK(a.kind().empty());
  a.seen(s);  // premier instantané de la nouvelle liaison
  CHECK(a.kind().empty());
}

TEST(alert_top_dit_qui) {
  Alert a;
  Snapshot s;
  beacon::AlertItem it;
  a.seen(s);
  CHECK(!a.top(s, it));
  Notification n = notice("claude-code/sess-5#1", "done");
  n.title = "Terminé";
  n.session = "agent_beacon · Corriger les tests e2e";
  n.since_text = "à l’instant";
  n.session_id = "claude-code/sess-5";
  s.notifications.push_back(n);
  a.seen(s);
  CHECK(a.top(s, it));
  CHECK_EQ(it.kind, std::string("done"));
  CHECK_EQ(it.title, std::string("Terminé"));
  CHECK_EQ(it.session, std::string("agent_beacon · Corriger les tests e2e"));
  CHECK_EQ(it.since_text, std::string("à l’instant"));
  CHECK_EQ(it.session_id, std::string("claude-code/sess-5"));
  CHECK_EQ(it.notice_id, std::string("claude-code/sess-5#1"));
  CHECK_EQ(it.more, size_t(0));
  a.touch();
  CHECK(!a.top(s, it));
}

TEST(alert_top_ordre_de_l_instantane_et_autres) {
  // L'instantané range la plus urgente d'abord : top suit cet ordre et ne
  // montre que ce qui est à voir ; more compte le reste.
  Alert a;
  Snapshot s;
  s.notifications.push_back(notice("vieille", "done"));  // déjà là : vue
  a.seen(s);
  s.notifications.insert(s.notifications.begin(), notice("echec", "failed"));
  s.notifications.push_back(notice("fin", "done"));
  a.seen(s);
  beacon::AlertItem it;
  CHECK(a.top(s, it));
  CHECK_EQ(it.notice_id, std::string("echec"));
  CHECK_EQ(it.more, size_t(1));
  s.notifications.erase(s.notifications.begin());  // échec acquitté ailleurs
  a.seen(s);
  CHECK(a.top(s, it));
  CHECK_EQ(it.notice_id, std::string("fin"));
  CHECK_EQ(it.more, size_t(0));
}

TEST(alert_top_la_plus_urgente_comme_kind) {
  // Instantané où une fin précède un échec : le bandeau montre l'échec,
  // comme la couleur du bord.
  Alert a;
  Snapshot s;
  a.seen(s);
  s.notifications.push_back(notice("fin", "done"));
  s.notifications.push_back(notice("echec", "failed"));
  a.seen(s);
  beacon::AlertItem it;
  CHECK(a.top(s, it));
  CHECK_EQ(it.notice_id, std::string("echec"));
  CHECK_EQ(it.kind, a.kind());
  CHECK_EQ(it.more, size_t(1));
}

TEST(alert_top_demande_seule) {
  Alert a;
  Snapshot s;
  a.seen(s);
  Request r = request("r1", "permission");
  r.title = "Autorisation demandée";
  r.session = "agent_beacon · Revue nocturne";
  r.session_id = "claude-code/sess-4";
  s.requests.push_back(r);
  a.seen(s);
  beacon::AlertItem it;
  CHECK(a.top(s, it));
  CHECK_EQ(it.kind, std::string("permission"));
  CHECK_EQ(it.session, std::string("agent_beacon · Revue nocturne"));
  CHECK_EQ(it.session_id, std::string("claude-code/sess-4"));
  CHECK(it.notice_id.empty());
}
