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
