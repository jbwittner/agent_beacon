// protocol.h — messages du protocole serveur ↔ afficheurs v1, côté afficheur
// (spécification : protocol/README.md ; exemples : protocol/examples/, qui
// servent aussi de tests ici).
//
// decode lit une ligne du serveur avec la tolérance du protocole : champ
// inconnu ignoré, type de message inconnu signalé (MessageType::Unknown) pour
// être ignoré sans couper la liaison ; champ obligatoire absent ou d'un
// mauvais type, ou JSON invalide : MessageType::Invalid. Un champ facultatif
// absent prend sa valeur par défaut (texte vide, liste vide, 0, ou -1 pour
// les secondes « inconnues »). Les encode_* écrivent les messages de
// l'afficheur, sans le saut de ligne final (Link l'ajoute).
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>
#include <vector>

namespace beacon {

// Version du protocole annoncée dans hello.
constexpr int kProtocol = 1;

// max_bytes : absent ou 0 dans hello = kDefaultMaxBytes ; le serveur ramène
// toute autre valeur entre kMinMaxBytes et kMaxMaxBytes.
constexpr size_t kDefaultMaxBytes = 16384;
constexpr size_t kMinMaxBytes = 4096;
constexpr size_t kMaxMaxBytes = 262144;
// Taille maximale d'un message de l'afficheur (au-delà, le serveur l'ignore).
constexpr size_t kMaxDisplayMessage = 1024;

// Réponses possibles d'une décision.
constexpr std::string_view kAllowOnce = "allow_once";
constexpr std::string_view kDeny = "deny";

// Rubriques du catalogue qu'un firmware peut annoncer.
constexpr std::string_view kSectionQuotas = "quotas";
constexpr std::string_view kSectionQuotaHistory = "quota_history";
constexpr std::string_view kSectionAgents = "agents";
constexpr std::string_view kSectionNotifications = "notifications";
constexpr std::string_view kSectionRequests = "requests";
constexpr std::string_view kSectionSessions = "sessions";

// Hello : présentation de l'afficheur (voir protocol/README.md, hello).
struct Hello {
  std::string id;        // 1 à 64 caractères parmi A-Z a-z 0-9 . _ -
  std::string model;     // round-s3, crowpanel-p4…
  std::string firmware;  // « 1.2.0 »
  bool can_reply = false;
  bool sounds = false;
  std::vector<std::string> sections;
  size_t max_bytes = 0;  // 0 : kDefaultMaxBytes
};

// valid_id : identifiant d'écran conforme (1 à 64 caractères permis).
bool valid_id(std::string_view id);

// effective_max_bytes : la taille que le serveur appliquera pour ce hello.
size_t effective_max_bytes(const Hello& h);

struct Window {
  std::string name, caption, level, value, reset, count;
  int64_t percent = 0, arc = 0;
  int64_t reset_in_s = -1;
  std::vector<int64_t> history;  // quota_history : 20 %, le plus ancien d'abord, -1 sans mesure
};

struct Quota {
  std::string provider, name, title, detail, refresh;
  std::vector<Window> windows;
  int64_t age_s = -1, next_in_s = -1;
  bool stale = false, test = false;
};

struct Agent {
  std::string provider, name, badge;
  int64_t count = 0;              // running + waiting
  int64_t running = 0, waiting = 0;
  std::string activity;           // waiting, running, idle ; vide : serveur plus ancien
};

// Tool : un outil suivi (rubrique tools), un onglet du CrowPanel.
struct Tool {
  std::string tool, name;
  std::vector<std::string> providers;  // fournisseurs dont sa page montre les quotas
  int64_t running = 0, waiting = 0;
};

struct Session {
  std::string id, tool, label, provider, project, title, name, model, branch, state, state_label, context, duration, via;
  bool autonomous = false;
  bool recent = false;  // au repos depuis moins de 10 min (règle du serveur)
  int64_t duration_s = -1;
  int64_t context_percent = -1;  // -1 : inconnu
};

struct Request {
  std::string id, session_id, kind, title, session, project, label, text, description, since_text;
  std::vector<std::string> answers;
  int64_t since_s = -1, remaining_s = -1;

  // offers : answer figure dans answers.
  bool offers(std::string_view answer) const;
};

struct Notification {
  std::string id, kind, title, session, project, label, tool, provider, request_id, since_text, session_id;
  uint64_t seq = 0;
  int64_t since_s = -1;
  bool is_new = false;  // champ « new »
};

// Focus : le détail de la session que l'écran a ouverte (message focus,
// rubrique session_focus). available faux : rien d'autre que reason.
struct FocusAction {
  std::string tool, arg, status, duration;  // status : running, ok, error, unknown
  int64_t since_s = -1;                     // secondes écoulées d'une action en cours
};
struct FocusTask {
  std::string text, status;  // todo, active, done
};
struct FocusAgent {
  std::string description, kind;
  int64_t since_s = -1;
};
struct FocusFile {
  std::string path, change;  // change : « +12 −3 », vide si inconnu
};
struct Focus {
  std::string session_id;
  bool available = false;
  std::string reason, mode;
  bool mode_alert = false;
  std::string prompt, said;
  std::vector<FocusAction> actions;
  bool tasks_listed = false;
  std::string tasks_progress;
  std::vector<FocusTask> tasks;
  int64_t tasks_more = 0;
  std::vector<FocusAgent> agents;
  int64_t files_count = 0;
  std::vector<FocusFile> files;
};

struct Snapshot {
  uint64_t seq = 0;
  std::string server, message, sound, more;
  bool paused = false;
  int64_t clock_s = -1;  // heure du serveur, secondes depuis minuit ; -1 : inconnue
  std::vector<Quota> quotas;
  std::vector<Agent> agents;
  std::vector<Tool> tools;
  std::vector<Session> sessions;
  std::vector<Request> requests;
  std::vector<Notification> notifications;
  int64_t sessions_more = 0, requests_more = 0, notifications_more = 0;
  bool has_focus = false;  // champ focus présent
  Focus focus;

  const Request* request(std::string_view id) const;
  const Notification* notification(std::string_view id) const;
};

struct Result {
  std::string what;  // champ « for » : decision ou dismiss
  std::string id;
  bool ok = false;
  std::string text;
};

enum class MessageType { Invalid, Unknown, Snapshot, Result, Error };

// ServerMessage : une ligne du serveur décodée ; seul le membre de son type
// est rempli (error : le texte du message error).
struct ServerMessage {
  MessageType type = MessageType::Invalid;
  Snapshot snapshot;
  Result result;
  std::string error;
};

ServerMessage decode(std::string_view line);

std::string encode_hello(const Hello& h);
std::string encode_decision(std::string_view request_id, std::string_view answer);
std::string encode_dismiss(std::string_view notification_id);
std::string encode_ping();
// encode_focus : ouvre le détail de session_id, ou le ferme (vide).
std::string encode_focus(std::string_view session_id);

}  // namespace beacon
