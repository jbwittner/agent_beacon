#include "detail_state.h"

namespace beacon {

namespace {

const Session* session_of(const Snapshot& s, std::string_view id) {
  for (const auto& x : s.sessions) {
    if (!id.empty() && x.id == id) return &x;
  }
  return nullptr;
}

// request_of : la permission de la session, sinon sa question (la plus
// ancienne : l'ordre du serveur).
const Request* request_of(const Snapshot& s, std::string_view session_id) {
  const Request* question = nullptr;
  for (const auto& r : s.requests) {
    if (session_id.empty() || r.session_id != session_id) continue;
    if (r.kind == "permission") return &r;
    if (!question) question = &r;
  }
  return question;
}

}  // namespace

void DetailState::open_session(std::string session_id) {
  close();
  open_ = true;
  session_id_ = std::move(session_id);
}

void DetailState::open_notice(std::string notice_id) {
  close();
  open_ = true;
  notice_id_ = std::move(notice_id);
}

void DetailState::close() {
  open_ = busy_ = false;
  session_id_.clear();
  notice_id_.clear();
  pending_what_.clear();
  pending_id_.clear();
  decided_.clear();
  feedback_.clear();
  feedback_until_ = 0;
}

bool DetailState::resolve(const Snapshot& s, View& v) {
  v = View{};
  if (!open_) return false;
  if (!notice_id_.empty()) v.notice = s.notification(notice_id_);
  if (v.notice && !v.notice->session_id.empty()) session_id_ = v.notice->session_id;
  v.session = session_of(s, session_id_);
  if (v.notice && !v.notice->request_id.empty()) {
    v.request = s.request(v.notice->request_id);
  } else {
    v.request = request_of(s, session_id_);
  }
  if (!v.session && !v.notice) {
    close();
    return false;
  }
  return true;
}

bool DetailState::holds_request(const Snapshot& s) {
  View v;
  return resolve(s, v) && v.request;
}

Link::Gesture DetailState::decide(Link& link, std::string_view answer, uint64_t now_ms, std::string_view expected) {
  if (busy_) return Link::Gesture::Sent;
  View v;
  resolve(link.snapshot(), v);
  if (!v.request || (!expected.empty() && v.request->id != expected)) {
    say(gesture_text(Link::Gesture::Unknown), now_ms);
    return Link::Gesture::Unknown;
  }
  if (decided(*v.request)) return Link::Gesture::Sent;  // déjà décidée : rien de plus
  std::string id = v.request->id;
  Link::Gesture g = link.decide(id, answer);
  sent(g, "decision", id, answer == kAllowOnce ? "Autorisé" : "Refusé", now_ms);
  return g;
}

Link::Gesture DetailState::dismiss(Link& link, uint64_t now_ms, std::string_view expected) {
  if (busy_) return Link::Gesture::Sent;
  View v;
  resolve(link.snapshot(), v);
  if (!v.notice || (!expected.empty() && v.notice->id != expected)) {
    say(gesture_text(Link::Gesture::Unknown), now_ms);
    return Link::Gesture::Unknown;
  }
  std::string id = v.notice->id;
  Link::Gesture g = link.dismiss(id);
  sent(g, "dismiss", id, "Acquitté", now_ms);
  return g;
}

void DetailState::sent(Link::Gesture g, std::string what, std::string id, std::string ok_text, uint64_t now_ms) {
  if (g != Link::Gesture::Sent) {
    say(gesture_text(g), now_ms, id);
    return;
  }
  busy_ = true;
  pending_what_ = std::move(what);
  pending_id_ = std::move(id);
  ok_text_ = std::move(ok_text);
  sent_at_ = now_ms;
  feedback_ = "Envoyé…";
  feedback_until_ = 0;
  feedback_subject_ = pending_id_;
}

void DetailState::on_result(const Result& r, uint64_t now_ms) {
  if (!busy_ || r.what != pending_what_ || r.id != pending_id_) return;
  busy_ = false;
  if (r.ok && r.what == "decision") decided_ = r.id;
  say(r.ok ? ok_text_ : (r.text.empty() ? "Refusé par le serveur." : r.text), now_ms, pending_id_);
}

void DetailState::tick(uint64_t now_ms) {
  if (busy_ && now_ms >= sent_at_ + kGestureTimeoutMs) {
    busy_ = false;
    say("Pas de réponse du serveur.", now_ms, pending_id_);
  }
}

std::string DetailState::feedback(uint64_t now_ms, std::string_view subject) const {
  if (!subject.empty() && !feedback_subject_.empty() && subject != feedback_subject_) return "";
  if (busy_ || now_ms < feedback_until_) return feedback_;
  return "";
}

void DetailState::say(std::string text, uint64_t now_ms, std::string subject) {
  feedback_ = std::move(text);
  feedback_until_ = now_ms + kFeedbackMs;
  feedback_subject_ = std::move(subject);
}

std::string gesture_text(Link::Gesture g) {
  switch (g) {
    case Link::Gesture::Sent: return "";
    case Link::Gesture::NotLinked: return "Pas relié au serveur : rien envoyé.";
    case Link::Gesture::Unknown: return "Demande déjà traitée.";
    case Link::Gesture::NotOffered: return "Réponse non proposée.";
    case Link::Gesture::NotSent: return "Envoi impossible sur le port.";
  }
  return "";
}

}  // namespace beacon
