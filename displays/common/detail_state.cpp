#include "detail_state.h"

namespace beacon {

namespace {

const char* const kBusy = "Décision précédente en cours.";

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

// title_of : le titre de la session du geste, sinon le texte de session de
// la demande (ou notification).
std::string title_of(const Session* x, const std::string& fallback) {
  if (x && !x->title.empty()) return x->title;
  if (x && !x->name.empty()) return x->name;
  return fallback;
}

}  // namespace

void DetailState::open_session(std::string session_id) {
  close();
  decided_.clear();  // rouvert : le serveur dira si la demande est déjà décidée
  open_ = true;
  session_id_ = std::move(session_id);
}

void DetailState::open_notice(std::string notice_id) {
  close();
  decided_.clear();
  open_ = true;
  notice_id_ = std::move(notice_id);
}

void DetailState::close() {
  open_ = false;
  session_id_.clear();
  notice_id_.clear();
  feedback_.clear();
  feedback_until_ = 0;
}

void DetailState::reset() {
  close();
  busy_ = false;
  pending_what_.clear();
  pending_id_.clear();
  title_.clear();
  decided_.clear();
  status_.clear();
  status_until_ = 0;
  tone_ = Tone::Neutral;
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
  View v;
  resolve(link.snapshot(), v);
  std::string subject = !expected.empty() ? std::string(expected) : v.request ? v.request->id : "";
  if (busy_) {
    say(kBusy, now_ms, subject);
    return Link::Gesture::NotSent;
  }
  if (!v.request || (!expected.empty() && v.request->id != expected)) {
    say(gesture_text(Link::Gesture::Unknown), now_ms, subject);
    return Link::Gesture::Unknown;
  }
  if (decided(*v.request)) return Link::Gesture::Sent;  // déjà acceptée : rien de plus
  std::string id = v.request->id;
  Link::Gesture g = link.decide(id, answer);
  sent(g, "decision", id, answer == kAllowOnce ? "✓ Autorisée" : "✗ Refusée", title_of(v.session, v.request->session), now_ms);
  return g;
}

Link::Gesture DetailState::dismiss(Link& link, uint64_t now_ms, std::string_view expected) {
  View v;
  resolve(link.snapshot(), v);
  std::string subject = !expected.empty() ? std::string(expected) : v.notice ? v.notice->id : "";
  if (busy_) {
    say(kBusy, now_ms, subject);
    return Link::Gesture::NotSent;
  }
  if (!v.notice || (!expected.empty() && v.notice->id != expected)) {
    say(gesture_text(Link::Gesture::Unknown), now_ms, subject);
    return Link::Gesture::Unknown;
  }
  std::string id = v.notice->id;
  Link::Gesture g = link.dismiss(id);
  sent(g, "dismiss", id, "✓ Acquittée", title_of(v.session, v.notice->session), now_ms);
  return g;
}

void DetailState::sent(Link::Gesture g, std::string what, std::string id, std::string ok_text, std::string title, uint64_t now_ms) {
  if (g != Link::Gesture::Sent) {
    say(gesture_text(g), now_ms, id);
    return;
  }
  busy_ = true;
  pending_what_ = std::move(what);
  pending_id_ = std::move(id);
  ok_text_ = std::move(ok_text);
  title_ = std::move(title);
  sent_at_ = now_ms;
  status_ = "envoi… · " + title_;
  tone_ = Tone::Neutral;
  status_until_ = 0;
}

void DetailState::on_result(const Result& r, uint64_t now_ms) {
  if (!busy_ || r.what != pending_what_ || r.id != pending_id_) return;
  busy_ = false;
  if (r.ok && r.what == "decision") decided_ = r.id;
  if (feedback_ == kBusy) feedback_.clear();  // un nouveau geste peut partir
  if (r.ok) {
    report(ok_text_, Tone::Ok, now_ms);
  } else {
    report("✗ " + (r.text.empty() ? std::string("Refusé par le serveur") : r.text), Tone::Error, now_ms);
  }
}

void DetailState::tick(uint64_t now_ms) {
  if (busy_ && now_ms >= sent_at_ + kGestureTimeoutMs) {
    busy_ = false;
    if (feedback_ == kBusy) feedback_.clear();
    report("Pas de réponse du serveur", Tone::Error, now_ms);
  }
}

std::string DetailState::feedback(uint64_t now_ms, std::string_view subject) const {
  if (!subject.empty() && !feedback_subject_.empty() && subject != feedback_subject_) return "";
  if (now_ms < feedback_until_) return feedback_;
  return "";
}

std::string DetailState::status(uint64_t now_ms) const {
  if (busy_ || now_ms < status_until_) return status_;
  return "";
}

DetailState::Tone DetailState::tone(uint64_t now_ms) const { return status(now_ms).empty() ? Tone::Neutral : tone_; }

void DetailState::say(std::string text, uint64_t now_ms, std::string subject) {
  feedback_ = std::move(text);
  feedback_until_ = now_ms + kFeedbackMs;
  feedback_subject_ = std::move(subject);
}

void DetailState::report(std::string text, Tone tone, uint64_t now_ms) {
  status_ = std::move(text) + " · " + title_;
  tone_ = tone;
  status_until_ = now_ms + kFeedbackMs;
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

namespace beacon {

std::string DetailState::focus_target(const Snapshot& s) {
  View v;
  if (!resolve(s, v) || v.request || !v.session) return "";
  return session_id_;
}

bool FocusSync::sync(Link& link, const std::string& target) {
  if (target == sent_) return false;
  if (link.focus(target) != Link::Gesture::Sent) return false;
  sent_ = target;
  return true;
}

}  // namespace beacon
