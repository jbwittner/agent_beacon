#include "alert.h"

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

}  // namespace beacon
