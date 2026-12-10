// test_protocol.cpp — messages du protocole, à partir des exemples de
// protocol/examples/ (la spécification) : ce que le serveur construit doit
// se lire ici, et ce que l'afficheur écrit doit valoir les exemples.
#include "../protocol.h"

#include <set>

#include "../../crowpanel-p4/ui/hello.h"
#include "../../round-s3/ui/hello.h"
#include "../json.h"
#include "check.h"

#ifndef EXAMPLES_DIR
#error "EXAMPLES_DIR (chemin de protocol/examples) doit être défini à la compilation"
#endif

using namespace beacon;

namespace {

std::string example(const std::string& name) { return check::read_file(std::string(EXAMPLES_DIR) + "/" + name); }

// equal : mêmes valeurs JSON, ordre des membres d'objet indifférent.
bool equal(const json::Value& a, const json::Value& b) {
  if (a.type != b.type) return false;
  switch (a.type) {
    case json::Type::Null: return true;
    case json::Type::Bool: return a.boolean == b.boolean;
    case json::Type::Number: return a.number == b.number;
    case json::Type::String: return a.text == b.text;
    case json::Type::Array:
      if (a.items.size() != b.items.size()) return false;
      for (size_t i = 0; i < a.items.size(); ++i) {
        if (!equal(a.items[i], b.items[i])) return false;
      }
      return true;
    case json::Type::Object:
      if (a.members.size() != b.members.size()) return false;
      for (const auto& [key, value] : a.members) {
        const json::Value* other = b.find(key);
        if (!other || !equal(value, *other)) return false;
      }
      return true;
  }
  return false;
}

// same_json : le message encodé vaut l'exemple.
void same_json(const std::string& encoded, const std::string& example_name) {
  json::Value got, want;
  CHECK(json::parse(encoded, got));
  CHECK(json::parse(example(example_name), want));
  if (!equal(got, want)) check::fail(__FILE__, __LINE__, example_name + " : encodé " + encoded);
}

// Champs que protocol.cpp lit, par sorte d'objet : un exemple qui en porte
// un autre veut dire que le serveur envoie un champ que les écrans ignorent
// encore (à ajouter ici et dans protocol.cpp).
const std::set<std::string> kSnapshotKeys = {"type", "seq", "server", "paused", "message", "clock_s", "sound", "quotas", "agents",
                                             "tools", "sessions", "sessions_more", "requests", "requests_more", "notifications",
                                             "notifications_more", "more", "focus"};
const std::set<std::string> kQuotaKeys = {"provider", "name", "title", "detail", "windows", "refresh", "age_s",
                                          "next_in_s", "stale", "test"};
const std::set<std::string> kWindowKeys = {"name", "caption", "level", "percent", "arc", "value", "reset",
                                           "reset_in_s", "count", "history"};
const std::set<std::string> kAgentKeys = {"provider", "name", "count", "badge", "running", "waiting", "activity"};
const std::set<std::string> kToolKeys = {"tool", "name", "providers", "running", "waiting"};
const std::set<std::string> kSessionKeys = {"id", "tool", "label", "provider", "project", "title", "name", "model",
                                            "branch", "state", "state_label", "autonomous", "context", "duration",
                                            "duration_s", "via", "context_percent", "recent"};
const std::set<std::string> kRequestKeys = {"id", "session_id", "kind", "title", "session", "project", "label", "text",
                                            "description", "answers", "since_text", "since_s", "remaining_s"};
const std::set<std::string> kNotificationKeys = {"id", "seq", "kind", "title", "session", "project", "label", "tool",
                                                 "provider", "request_id", "since_text", "since_s", "new", "session_id"};
const std::set<std::string> kFocusKeys = {"session_id", "available", "reason", "mode", "mode_alert", "prompt", "said",
                                          "actions", "tasks", "agents", "files"};
const std::set<std::string> kFocusActionKeys = {"tool", "arg", "status", "duration", "since_s"};
const std::set<std::string> kFocusTasksKeys = {"listed", "progress", "items", "more"};
const std::set<std::string> kFocusTaskKeys = {"text", "status"};
const std::set<std::string> kFocusAgentKeys = {"description", "kind", "since_s"};
const std::set<std::string> kFocusFilesKeys = {"count", "items"};
const std::set<std::string> kFocusFileKeys = {"path", "change"};

void known_keys(const json::Value& v, const std::set<std::string>& keys, const std::string& where) {
  for (const auto& [key, value] : v.members) {
    if (!keys.count(key)) check::fail(__FILE__, __LINE__, where + " : champ non lu par protocol.cpp : " + key);
  }
}

void all_known(const std::string& name) {
  json::Value v;
  CHECK(json::parse(example(name), v));
  known_keys(v, kSnapshotKeys, name);
  for (const auto& q : v.find("quotas")->items) {
    known_keys(q, kQuotaKeys, name + " quotas");
    for (const auto& w : q.find("windows")->items) known_keys(w, kWindowKeys, name + " windows");
  }
  for (const auto& a : v.find("agents")->items) known_keys(a, kAgentKeys, name + " agents");
  for (const auto& t : v.find("tools")->items) known_keys(t, kToolKeys, name + " tools");
  for (const auto& s : v.find("sessions")->items) known_keys(s, kSessionKeys, name + " sessions");
  for (const auto& r : v.find("requests")->items) known_keys(r, kRequestKeys, name + " requests");
  for (const auto& n : v.find("notifications")->items) known_keys(n, kNotificationKeys, name + " notifications");
  if (const json::Value* f = v.find("focus")) {
    known_keys(*f, kFocusKeys, name + " focus");
    for (const auto& a : f->find("actions")->items) known_keys(a, kFocusActionKeys, name + " focus.actions");
    known_keys(*f->find("tasks"), kFocusTasksKeys, name + " focus.tasks");
    for (const auto& t : f->find("tasks")->find("items")->items) known_keys(t, kFocusTaskKeys, name + " focus.tasks.items");
    for (const auto& a : f->find("agents")->items) known_keys(a, kFocusAgentKeys, name + " focus.agents");
    known_keys(*f->find("files"), kFocusFilesKeys, name + " focus.files");
    for (const auto& x : f->find("files")->find("items")->items) known_keys(x, kFocusFileKeys, name + " focus.files.items");
  }
}

Snapshot snapshot_of(const std::string& name) {
  ServerMessage m = decode(example(name));
  CHECK(m.type == MessageType::Snapshot);
  return m.snapshot;
}

}  // namespace

TEST(protocole_exemples_tous_les_champs_lus) {
  for (const char* name : {"snapshot-crowpanel-p4.json", "snapshot-round-s3.json", "snapshot-empty.json", "snapshot-focus.json"}) {
    all_known(name);
  }
}

TEST(protocole_instantane_crowpanel) {
  Snapshot s = snapshot_of("snapshot-crowpanel-p4.json");
  CHECK_EQ(s.seq, uint64_t(1));
  CHECK_EQ(s.server, std::string("2.0.0"));
  CHECK(!s.paused);
  CHECK_EQ(s.quotas.size(), size_t(2));
  CHECK_EQ(s.quotas[0].provider, std::string("claude"));
  CHECK_EQ(s.quotas[0].windows.size(), size_t(2));
  const Window& w = s.quotas[0].windows[1];
  CHECK_EQ(w.name, std::string("seven_day"));
  CHECK_EQ(w.level, std::string("warning"));
  CHECK_EQ(w.percent, int64_t(83));
  CHECK_EQ(w.reset_in_s, int64_t(273600));
  CHECK_EQ(s.quotas[1].windows[0].count, std::string("2 371 / 6 000"));
  CHECK(s.quotas[0].test);
  CHECK_EQ(s.quotas[0].age_s, int64_t(180));
  CHECK_EQ(s.agents.size(), size_t(2));
  CHECK_EQ(s.agents[0].badge, std::string("2"));
  CHECK_EQ(s.sessions.size(), size_t(4));
  CHECK_EQ(s.sessions[0].state, std::string("waiting"));
  CHECK_EQ(s.sessions[1].title, std::string("Menu burger \xF0\x9F\x8D\x94 cass\xC3\xA9"));
  CHECK(s.sessions[2].autonomous);
  CHECK_EQ(s.sessions[3].duration_s, int64_t(10800));
  CHECK_EQ(s.requests.size(), size_t(2));
  const Request* r = s.request("claude-code/toolu_01ABCD");
  CHECK(r != nullptr);
  CHECK(r && r->offers(kAllowOnce) && r->offers(kDeny));
  CHECK(r && r->remaining_s == 205);
  CHECK(s.requests[1].answers.empty());
  CHECK(!s.request("absente"));
  CHECK(s.notifications.size() >= 3);
  CHECK_EQ(s.notifications[0].seq, uint64_t(1796810305));
  CHECK_EQ(s.notifications[0].request_id, std::string("claude-code/toolu_01ABCD"));
  CHECK(s.notification("claude-code/sess-3#1796810400") != nullptr);
}

TEST(protocole_instantane_rond) {
  Snapshot s = snapshot_of("snapshot-round-s3.json");
  CHECK(!s.requests.empty());
  for (const auto& r : s.requests) CHECK(r.answers.empty());  // can_reply faux : montrer seulement
  CHECK(!s.sessions.empty());
  CHECK(!s.sessions[0].name.empty());  // session_details coché
  CHECK(s.tools.empty());              // rubrique non annoncée
  CHECK(!s.notifications.empty());
  CHECK(!s.notifications[0].session.empty());
}

TEST(protocole_instantane_vide) {
  Snapshot s = snapshot_of("snapshot-empty.json");
  CHECK_EQ(s.quotas.size(), size_t(2));
  CHECK_EQ(s.quotas[0].title, std::string("En attente de donn\xC3\xA9" "es"));
  CHECK(s.quotas[0].windows.empty());
  CHECK_EQ(s.quotas[0].age_s, int64_t(-1));
  CHECK(s.sessions.empty() && s.requests.empty() && s.notifications.empty());
}

TEST(protocole_result_et_error) {
  ServerMessage ok = decode(example("result-ok.json"));
  CHECK(ok.type == MessageType::Result);
  CHECK(ok.result.ok && ok.result.what == "decision" && ok.result.id == "claude-code/toolu_01ABCD");
  ServerMessage paused = decode(example("result-paused.json"));
  CHECK(paused.type == MessageType::Result);
  CHECK(!paused.result.ok);
  CHECK_EQ(paused.result.text, std::string("En pause : aucune d\xC3\xA9" "cision accept\xC3\xA9" "e"));
  ServerMessage err = decode(example("error-protocol.json"));
  CHECK(err.type == MessageType::Error);
  CHECK(err.error.find("Protocole 2") == 0);
}

TEST(protocole_messages_de_l_afficheur_valent_les_exemples) {
  // Les hello des écrans eux-mêmes (ui/hello.h, sans LVGL) : les exemples
  // disent ce que les firmwares annoncent vraiment.
  Hello round = round_s3::hello("rond-3c84a1f0", "2.0.0");
  Hello crow = crowpanel::hello("crowpanel-9f2e04b7", "1.0.0");
  same_json(encode_hello(round), "hello-round-s3.json");
  same_json(encode_hello(crow), "hello-crowpanel-p4.json");
  same_json(encode_decision("claude-code/toolu_01ABCD", kAllowOnce), "decision-allow.json");
  same_json(encode_decision("claude-code/toolu_01ABCD", kDeny), "decision-deny.json");
  same_json(encode_dismiss("claude-code/sess-3#1796810400"), "dismiss.json");
  same_json(encode_ping(), "ping.json");
  // Une ligne, sans saut de ligne (Link l'ajoute), et sous la limite de 1 Kio.
  CHECK(encode_hello(crow).find('\n') == std::string::npos);
  CHECK(encode_hello(crow).size() < kMaxDisplayMessage);
}

TEST(protocole_messages_de_l_afficheur_ignores_par_l_afficheur) {
  for (const char* name : {"hello-round-s3.json", "decision-allow.json", "dismiss.json", "ping.json"}) {
    CHECK(decode(example(name)).type == MessageType::Unknown);
  }
}

TEST(protocole_lecture_tolerante) {
  // Champ inconnu ignoré, à tous les niveaux.
  ServerMessage m = decode(
      R"({"type":"snapshot","seq":3,"futur":{"x":1},"sessions":[{"id":"a","nouveau":true,"state":"running"}]})");
  CHECK(m.type == MessageType::Snapshot);
  CHECK_EQ(m.snapshot.seq, uint64_t(3));
  CHECK_EQ(m.snapshot.sessions.size(), size_t(1));
  // Champs facultatifs absents : défauts.
  CHECK(m.snapshot.quotas.empty() && m.snapshot.message.empty());
  CHECK_EQ(m.snapshot.sessions[0].duration_s, int64_t(-1));
  // Type inconnu : à ignorer sans couper.
  CHECK(decode(R"({"type":"futur","x":1})").type == MessageType::Unknown);
}

TEST(protocole_messages_invalides) {
  const char* bad[] = {
      "pas du json",
      "[1,2]",
      R"({"seq":1})",                                                  // sans type
      R"({"type":1})",                                                 // type pas un texte
      R"({"type":"snapshot"})",                                        // sans seq
      R"({"type":"snapshot","seq":-1})",                               // seq négatif
      R"({"type":"snapshot","seq":"1"})",                              // seq pas un nombre
      R"({"type":"snapshot","seq":1,"paused":"oui"})",                 // mauvais type
      R"({"type":"snapshot","seq":1,"sessions":{}})",                  // liste attendue
      R"({"type":"snapshot","seq":1,"requests":[{"text":"ls"}]})",     // demande sans id
      R"({"type":"snapshot","seq":1,"requests":[{"id":"a","answers":[1]}]})",
      R"({"type":"snapshot","seq":1,"quotas":[{"name":"Claude"}]})",   // quota sans fournisseur
      R"({"type":"snapshot","seq":1,"agents":[{"provider":"c","count":1.5}]})",
      R"({"type":"result","for":"decision","id":"a"})",                // sans ok
      R"({"type":"result","id":"a","ok":true})",                       // sans for
      R"({"type":"error"})",                                           // sans texte
  };
  for (const char* s : bad) {
    if (decode(s).type != MessageType::Invalid) check::fail(__FILE__, __LINE__, std::string("accepté à tort : ") + s);
  }
}

TEST(protocole_identifiant_et_taille) {
  CHECK(valid_id("rond-3c84a1f0"));
  CHECK(valid_id("a.b_c-D9"));
  CHECK(!valid_id(""));
  CHECK(!valid_id("avec espace"));
  CHECK(!valid_id("é"));
  CHECK(valid_id(std::string(64, 'a')));
  CHECK(!valid_id(std::string(65, 'a')));
  Hello h;
  CHECK_EQ(effective_max_bytes(h), kDefaultMaxBytes);
  h.max_bytes = 100;
  CHECK_EQ(effective_max_bytes(h), kMinMaxBytes);
  h.max_bytes = 1 << 20;
  CHECK_EQ(effective_max_bytes(h), kMaxMaxBytes);
  h.max_bytes = 32768;
  CHECK_EQ(effective_max_bytes(h), size_t(32768));
}

TEST(protocole_tools_et_activite) {
  Snapshot s = snapshot_of("snapshot-crowpanel-p4.json");
  CHECK_EQ(s.tools.size(), size_t(2));
  CHECK_EQ(s.tools[0].tool, std::string("claude-code"));
  CHECK_EQ(s.tools[0].name, std::string("Claude Code"));
  CHECK_EQ(s.tools[0].providers.size(), size_t(1));
  CHECK_EQ(s.tools[0].providers[0], std::string("claude"));
  CHECK_EQ(s.tools[0].running, int64_t(1));
  CHECK_EQ(s.tools[0].waiting, int64_t(1));
  CHECK_EQ(s.tools[1].tool, std::string("opencode"));
  CHECK_EQ(s.agents[0].activity, std::string("waiting"));
  CHECK_EQ(s.agents[1].activity, std::string("running"));
  for (const auto& a : s.agents) CHECK_EQ(a.count, a.running + a.waiting);
  CHECK_EQ(s.sessions[1].via, std::string(""));
}

// Un serveur d'avant la rubrique tools (ou une fiche qui la décoche) : rien
// de neuf, des valeurs par défaut.
TEST(protocole_sans_tools_vide) {
  ServerMessage m = decode(R"({"type":"snapshot","seq":1,"agents":[{"provider":"claude","name":"Claude","count":1,"badge":"1"}]})");
  CHECK(m.type == MessageType::Snapshot);
  CHECK(m.snapshot.tools.empty());
  CHECK_EQ(m.snapshot.agents[0].activity, std::string(""));
  CHECK_EQ(m.snapshot.agents[0].running, int64_t(0));
}

TEST(protocole_courbes_contexte_heure) {
  Snapshot s = snapshot_of("snapshot-crowpanel-p4.json");
  CHECK_EQ(s.clock_s, int64_t(36000));
  // Le CrowPanel ne demande plus quota_history (S32) : pas de courbe.
  CHECK(s.quotas[0].windows[0].history.empty());
  // Les courbes restent lues pour qui les demande.
  ServerMessage h = decode(R"({"type":"snapshot","seq":1,"quotas":[{"provider":"claude","name":"Claude","title":"","detail":"","windows":[{"name":"five_hour","caption":"Session 5 h","level":"normal","percent":62,"arc":62,"value":"62 %","reset":"","reset_in_s":-1,"count":"","history":[-1,5,62]}],"refresh":"","age_s":0,"next_in_s":0,"stale":false,"test":false}]})");
  CHECK(h.type == MessageType::Snapshot);
  CHECK(!h.snapshot.quotas.empty() && h.snapshot.quotas[0].windows.size() == 1);
  if (!h.snapshot.quotas.empty() && !h.snapshot.quotas[0].windows.empty()) {
    const Window& five = h.snapshot.quotas[0].windows[0];
    CHECK_EQ(five.history.size(), size_t(3));
    if (five.history.size() == 3) CHECK_EQ(five.history[2], int64_t(62));
  }
  CHECK_EQ(s.sessions[0].context_percent, int64_t(42));
  CHECK_EQ(s.notifications[0].session_id, std::string("claude-code/sess-1"));
  CHECK_EQ(s.sessions[0].context, std::string("84 846 tokens \xC2\xB7 42 %"));
  // Rond : ni la rubrique quota_history ni session_details pour les sessions.
  Snapshot r = snapshot_of("snapshot-round-s3.json");
  CHECK(r.quotas[0].windows[0].history.empty());
  // Serveur plus ancien : valeurs par défaut.
  ServerMessage m = decode(R"({"type":"snapshot","seq":1,"sessions":[{"id":"a"}]})");
  CHECK(m.type == MessageType::Snapshot);
  CHECK_EQ(m.snapshot.clock_s, int64_t(-1));
  CHECK_EQ(m.snapshot.sessions[0].context_percent, int64_t(-1));
  // Une courbe qui n'est pas une liste d'entiers : instantané invalide.
  CHECK(decode(R"({"type":"snapshot","seq":1,"quotas":[{"provider":"c","windows":[{"history":[1,"x"]}]}]})").type ==
        MessageType::Invalid);
}

TEST(protocole_focus) {
  Snapshot s = snapshot_of("snapshot-focus.json");
  CHECK(s.has_focus);
  const Focus& f = s.focus;
  CHECK_EQ(f.session_id, std::string("opencode/ses_2"));
  CHECK(f.available);
  CHECK_EQ(f.prompt, std::string("répare le menu burger sur mobile"));
  CHECK_EQ(f.said, std::string("Le menu s'ouvre de nouveau."));
  CHECK_EQ(f.actions.size(), size_t(3));
  CHECK_EQ(f.actions[0].duration, std::string("2,1 s"));
  CHECK_EQ(f.actions[0].since_s, int64_t(-1));
  CHECK_EQ(f.actions[2].status, std::string("running"));
  CHECK_EQ(f.actions[2].since_s, int64_t(80));
  CHECK(f.tasks_listed);
  CHECK_EQ(f.tasks_progress, std::string("3/7"));
  CHECK_EQ(f.tasks.size(), size_t(7));
  CHECK_EQ(f.tasks[3].status, std::string("active"));
  CHECK_EQ(f.agents.size(), size_t(1));
  CHECK_EQ(f.agents[0].since_s, int64_t(40));
  CHECK_EQ(f.files_count, int64_t(2));
  CHECK_EQ(f.files[0].change, std::string("+12 −3"));
  CHECK(!snapshot_of("snapshot-crowpanel-p4.json").has_focus);
}

TEST(protocole_encode_focus) {
  same_json(encode_focus("opencode/ses_2"), "focus.json");
  same_json(encode_focus(""), "focus-close.json");
}
