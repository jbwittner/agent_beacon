// protocol.cpp — voir protocol.h.
#include "protocol.h"

#include "json.h"

namespace beacon {

using json::Type;
using json::Value;

bool valid_id(std::string_view id) {
  if (id.empty() || id.size() > 64) return false;
  for (char c : id) {
    bool ok = (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' ||
              c == '-';
    if (!ok) return false;
  }
  return true;
}

size_t effective_max_bytes(const Hello& h) {
  if (h.max_bytes == 0) return kDefaultMaxBytes;
  if (h.max_bytes < kMinMaxBytes) return kMinMaxBytes;
  if (h.max_bytes > kMaxMaxBytes) return kMaxMaxBytes;
  return h.max_bytes;
}

bool Request::offers(std::string_view answer) const {
  for (const auto& a : answers) {
    if (a == answer) return true;
  }
  return false;
}

const Request* Snapshot::request(std::string_view id) const {
  for (const auto& r : requests) {
    if (r.id == id) return &r;
  }
  return nullptr;
}

const Notification* Snapshot::notification(std::string_view id) const {
  for (const auto& n : notifications) {
    if (n.id == id) return &n;
  }
  return nullptr;
}

namespace {

// Fields lit les champs d'un objet : absent = valeur par défaut, mauvais
// type = ok passe à faux (le message entier sera invalide).
class Fields {
 public:
  Fields(const Value& v, bool& ok) : v_(v), ok_(ok) {
    if (v.type != Type::Object) ok_ = false;
  }

  void text(const char* key, std::string& out) {
    const Value* f = v_.find(key);
    if (!f) return;
    if (f->type != Type::String) { ok_ = false; return; }
    out = f->text;
  }

  // required_text : présent, texte, non vide.
  void required_text(const char* key, std::string& out) {
    if (!v_.find(key)) { ok_ = false; return; }
    text(key, out);
    if (out.empty()) ok_ = false;
  }

  void boolean(const char* key, bool& out) {
    const Value* f = v_.find(key);
    if (!f) return;
    if (f->type != Type::Bool) { ok_ = false; return; }
    out = f->boolean;
  }

  void required_boolean(const char* key, bool& out) {
    if (!v_.find(key)) { ok_ = false; return; }
    boolean(key, out);
  }

  void integer(const char* key, int64_t& out) {
    const Value* f = v_.find(key);
    if (!f) return;
    if (!f->integer(out)) ok_ = false;
  }

  // integers : tableau d'entiers.
  void integers(const char* key, std::vector<int64_t>& out) {
    const Value* f = v_.find(key);
    if (!f) return;
    if (f->type != Type::Array) { ok_ = false; return; }
    for (const auto& item : f->items) {
      int64_t n = 0;
      if (!item.integer(n)) { ok_ = false; return; }
      out.push_back(n);
    }
  }

  // object : le sous-objet key ; absent : nullptr ; pas un objet : ok passe
  // à faux.
  const Value* object(const char* key) {
    const Value* f = v_.find(key);
    if (!f) return nullptr;
    if (f->type != Type::Object) { ok_ = false; return nullptr; }
    return f;
  }

  void counter(const char* key, uint64_t& out) {
    int64_t v = 0;
    const Value* f = v_.find(key);
    if (!f) return;
    if (!f->integer(v) || v < 0) { ok_ = false; return; }
    out = static_cast<uint64_t>(v);
  }

  void texts(const char* key, std::vector<std::string>& out) {
    const Value* f = v_.find(key);
    if (!f) return;
    if (f->type != Type::Array) { ok_ = false; return; }
    for (const auto& item : f->items) {
      if (item.type != Type::String) { ok_ = false; return; }
      out.push_back(item.text);
    }
  }

  // list : chaque élément du tableau key lu par read(élément, sortie, ok).
  template <typename T, typename Read>
  void list(const char* key, std::vector<T>& out, Read read) {
    const Value* f = v_.find(key);
    if (!f) return;
    if (f->type != Type::Array) { ok_ = false; return; }
    out.reserve(f->items.size());
    for (const auto& item : f->items) {
      out.emplace_back();
      read(item, out.back(), ok_);
      if (!ok_) return;
    }
  }

 private:
  const Value& v_;
  bool& ok_;
};

void read_window(const Value& v, Window& w, bool& ok) {
  Fields f(v, ok);
  f.text("name", w.name);
  f.text("caption", w.caption);
  f.text("level", w.level);
  f.integer("percent", w.percent);
  f.integer("arc", w.arc);
  f.text("value", w.value);
  f.text("reset", w.reset);
  f.integer("reset_in_s", w.reset_in_s);
  f.text("count", w.count);
  f.integers("history", w.history);
}

void read_quota(const Value& v, Quota& q, bool& ok) {
  Fields f(v, ok);
  f.required_text("provider", q.provider);
  f.text("name", q.name);
  f.text("title", q.title);
  f.text("detail", q.detail);
  f.list("windows", q.windows, read_window);
  f.text("refresh", q.refresh);
  f.integer("age_s", q.age_s);
  f.integer("next_in_s", q.next_in_s);
  f.boolean("stale", q.stale);
  f.boolean("test", q.test);
}

void read_agent(const Value& v, Agent& a, bool& ok) {
  Fields f(v, ok);
  f.required_text("provider", a.provider);
  f.text("name", a.name);
  f.integer("count", a.count);
  f.text("badge", a.badge);
  f.integer("running", a.running);
  f.integer("waiting", a.waiting);
  f.text("activity", a.activity);
}

void read_tool(const Value& v, Tool& t, bool& ok) {
  Fields f(v, ok);
  f.required_text("tool", t.tool);
  f.text("name", t.name);
  f.texts("providers", t.providers);
  f.integer("running", t.running);
  f.integer("waiting", t.waiting);
}

void read_session(const Value& v, Session& s, bool& ok) {
  Fields f(v, ok);
  f.required_text("id", s.id);
  f.text("tool", s.tool);
  f.text("label", s.label);
  f.text("provider", s.provider);
  f.text("project", s.project);
  f.text("title", s.title);
  f.text("name", s.name);
  f.text("model", s.model);
  f.text("branch", s.branch);
  f.text("state", s.state);
  f.text("state_label", s.state_label);
  f.boolean("autonomous", s.autonomous);
  f.text("context", s.context);
  f.text("duration", s.duration);
  f.integer("duration_s", s.duration_s);
  f.text("via", s.via);
  f.boolean("recent", s.recent);
  f.integer("context_percent", s.context_percent);
}

void read_request(const Value& v, Request& r, bool& ok) {
  Fields f(v, ok);
  f.required_text("id", r.id);
  f.text("session_id", r.session_id);
  f.text("kind", r.kind);
  f.text("title", r.title);
  f.text("session", r.session);
  f.text("project", r.project);
  f.text("label", r.label);
  f.text("text", r.text);
  f.text("description", r.description);
  f.texts("answers", r.answers);
  f.text("since_text", r.since_text);
  f.integer("since_s", r.since_s);
  f.integer("remaining_s", r.remaining_s);
}

void read_notification(const Value& v, Notification& n, bool& ok) {
  Fields f(v, ok);
  f.required_text("id", n.id);
  f.counter("seq", n.seq);
  f.text("kind", n.kind);
  f.text("title", n.title);
  f.text("session", n.session);
  f.text("project", n.project);
  f.text("label", n.label);
  f.text("tool", n.tool);
  f.text("provider", n.provider);
  f.text("request_id", n.request_id);
  f.text("session_id", n.session_id);
  f.text("since_text", n.since_text);
  f.integer("since_s", n.since_s);
  f.boolean("new", n.is_new);
}

void read_focus_action(const Value& v, FocusAction& a, bool& ok) {
  Fields f(v, ok);
  f.text("tool", a.tool);
  f.text("arg", a.arg);
  f.text("status", a.status);
  f.text("duration", a.duration);
  f.integer("since_s", a.since_s);
}

void read_focus_task(const Value& v, FocusTask& t, bool& ok) {
  Fields f(v, ok);
  f.text("text", t.text);
  f.text("status", t.status);
}

void read_focus_agent(const Value& v, FocusAgent& a, bool& ok) {
  Fields f(v, ok);
  f.text("description", a.description);
  f.text("kind", a.kind);
  f.integer("since_s", a.since_s);
}

void read_focus_file(const Value& v, FocusFile& x, bool& ok) {
  Fields f(v, ok);
  f.text("path", x.path);
  f.text("change", x.change);
}

void read_focus(const Value& v, Focus& x, bool& ok) {
  Fields f(v, ok);
  f.required_text("session_id", x.session_id);
  f.boolean("available", x.available);
  f.text("reason", x.reason);
  f.text("mode", x.mode);
  f.boolean("mode_alert", x.mode_alert);
  f.text("prompt", x.prompt);
  f.text("said", x.said);
  f.list("actions", x.actions, read_focus_action);
  if (const Value* t = f.object("tasks")) {
    Fields ft(*t, ok);
    ft.boolean("listed", x.tasks_listed);
    ft.text("progress", x.tasks_progress);
    ft.list("items", x.tasks, read_focus_task);
    ft.integer("more", x.tasks_more);
  }
  f.list("agents", x.agents, read_focus_agent);
  if (const Value* files = f.object("files")) {
    Fields ff(*files, ok);
    ff.integer("count", x.files_count);
    ff.list("items", x.files, read_focus_file);
  }
}

bool read_snapshot(const Value& v, Snapshot& s) {
  bool ok = true;
  Fields f(v, ok);
  if (!v.find("seq")) return false;
  f.counter("seq", s.seq);
  f.text("server", s.server);
  f.boolean("paused", s.paused);
  f.text("message", s.message);
  f.integer("clock_s", s.clock_s);
  f.text("sound", s.sound);
  f.list("quotas", s.quotas, read_quota);
  f.list("agents", s.agents, read_agent);
  f.list("tools", s.tools, read_tool);
  f.list("sessions", s.sessions, read_session);
  f.integer("sessions_more", s.sessions_more);
  f.list("requests", s.requests, read_request);
  f.integer("requests_more", s.requests_more);
  f.list("notifications", s.notifications, read_notification);
  f.integer("notifications_more", s.notifications_more);
  f.text("more", s.more);
  if (const Value* focus = f.object("focus")) {
    s.has_focus = true;
    read_focus(*focus, s.focus, ok);
  }
  return ok;
}

bool read_result(const Value& v, Result& r) {
  bool ok = true;
  Fields f(v, ok);
  f.required_text("for", r.what);
  f.required_text("id", r.id);
  f.required_boolean("ok", r.ok);
  f.text("text", r.text);
  return ok;
}

}  // namespace

ServerMessage decode(std::string_view line) {
  ServerMessage m;
  Value v;
  if (!json::parse(line, v) || v.type != Type::Object) return m;
  const Value* type = v.find("type");
  if (!type || type->type != Type::String) return m;
  if (type->text == "snapshot") {
    if (read_snapshot(v, m.snapshot)) m.type = MessageType::Snapshot;
  } else if (type->text == "result") {
    if (read_result(v, m.result)) m.type = MessageType::Result;
  } else if (type->text == "error") {
    bool ok = true;
    Fields f(v, ok);
    if (!v.find("text")) ok = false;
    f.text("text", m.error);
    if (ok) m.type = MessageType::Error;
  } else {
    m.type = MessageType::Unknown;
  }
  return m;
}

namespace {

void field(std::string& out, const char* key) {
  if (out.size() > 1) out += ',';
  json::quote(out, key);
  out += ':';
}

}  // namespace

std::string encode_hello(const Hello& h) {
  std::string out = "{";
  field(out, "type");
  out += "\"hello\"";
  field(out, "protocol");
  out += std::to_string(kProtocol);
  field(out, "id");
  json::quote(out, h.id);
  field(out, "model");
  json::quote(out, h.model);
  field(out, "firmware");
  json::quote(out, h.firmware);
  field(out, "can_reply");
  out += h.can_reply ? "true" : "false";
  field(out, "sounds");
  out += h.sounds ? "true" : "false";
  field(out, "sections");
  out += '[';
  for (size_t i = 0; i < h.sections.size(); ++i) {
    if (i) out += ',';
    json::quote(out, h.sections[i]);
  }
  out += ']';
  field(out, "max_bytes");
  out += std::to_string(h.max_bytes);
  out += '}';
  return out;
}

std::string encode_decision(std::string_view request_id, std::string_view answer) {
  std::string out = "{";
  field(out, "type");
  out += "\"decision\"";
  field(out, "request_id");
  json::quote(out, request_id);
  field(out, "answer");
  json::quote(out, answer);
  out += '}';
  return out;
}

std::string encode_dismiss(std::string_view notification_id) {
  std::string out = "{";
  field(out, "type");
  out += "\"dismiss\"";
  field(out, "notification_id");
  json::quote(out, notification_id);
  out += '}';
  return out;
}

std::string encode_ping() { return "{\"type\":\"ping\"}"; }

std::string encode_focus(std::string_view session_id) {
  std::string out = "{";
  field(out, "type");
  out += "\"focus\"";
  field(out, "session_id");
  json::quote(out, session_id);
  out += '}';
  return out;
}

}  // namespace beacon
