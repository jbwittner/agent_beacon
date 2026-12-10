#include "alert.h"

#include <iterator>

namespace beacon {

namespace {

int rank(const std::string& kind) {
  if (kind == "permission") return 0;
  if (kind == "question") return 1;
  if (kind == "failed") return 2;
  if (kind == "done") return 3;
  return 4;
}

}  // namespace

void Alert::seen(const Snapshot& s) {
  // Une notification de demande porte la demande dans request_id : même
  // clé, pour ne compter qu'une fois ce que l'écran reçoit des deux côtés.
  std::map<std::string, std::string> now;
  for (const auto& r : s.requests) now[r.id] = r.kind.empty() ? "permission" : r.kind;
  for (const auto& n : s.notifications) now[n.request_id.empty() ? n.id : n.request_id] = n.kind;
  for (auto it = pending_.begin(); it != pending_.end();) {
    it = now.count(it->first) ? std::next(it) : pending_.erase(it);
  }
  if (watching_) {
    for (const auto& [key, kind] : now) {
      if (!present_.count(key)) pending_[key] = kind;
    }
  }
  present_ = std::move(now);
  watching_ = true;
}

void Alert::lost() {
  present_.clear();
  pending_.clear();
  watching_ = false;
}

void Alert::touch() { pending_.clear(); }

std::string Alert::kind() const {
  std::string best;
  for (const auto& [key, kind] : pending_) {
    if (best.empty() || rank(kind) < rank(best)) best = kind;
  }
  return best;
}

// top : la plus urgente à voir (même rang que kind, le bord et le bandeau
// disent la même chose), à rang égal la première de l'instantané ;
// notifications d'abord, demandes sans notification ensuite.
bool Alert::top(const Snapshot& s, AlertItem& out) const {
  if (pending_.empty()) return false;
  const Notification* best_n = nullptr;
  const Request* best_r = nullptr;
  int best = 5;
  for (const auto& n : s.notifications) {
    if (pending_.count(n.request_id.empty() ? n.id : n.request_id) && rank(n.kind) < best) {
      best = rank(n.kind);
      best_n = &n;
    }
  }
  for (const auto& r : s.requests) {
    std::string kind = r.kind.empty() ? "permission" : r.kind;
    if (pending_.count(r.id) && rank(kind) < best) {
      best = rank(kind);
      best_n = nullptr;
      best_r = &r;
    }
  }
  if (!best_n && !best_r) return false;
  out = AlertItem{};
  out.more = pending_.size() - 1;
  if (best_n) {
    out.kind = best_n->kind;
    out.title = best_n->title;
    out.session = best_n->session.empty() ? best_n->label : best_n->session;
    out.since_text = best_n->since_text;
    out.session_id = best_n->session_id;
    out.notice_id = best_n->id;
  } else {
    out.kind = best_r->kind.empty() ? "permission" : best_r->kind;
    out.title = best_r->title;
    out.session = best_r->session.empty() ? best_r->label : best_r->session;
    out.since_text = best_r->since_text;
    out.session_id = best_r->session_id;
  }
  return true;
}

}  // namespace beacon
