#include "pager.h"

#include <utility>

namespace beacon {

Pager::Pager(uint64_t idle_ms) : idle_ms_(idle_ms) {}

void Pager::set_pages(std::vector<std::string> keys) {
  if (keys.empty()) keys.push_back("");
  std::string shown = current();
  pages_ = std::move(keys);
  index_ = 0;
  for (size_t i = 0; i < pages_.size(); ++i) {
    if (pages_[i] == shown) index_ = i;
  }
}

bool Pager::select(std::string_view key, uint64_t now_ms) {
  for (size_t i = 0; i < pages_.size(); ++i) {
    if (pages_[i] == key) {
      index_ = i;
      touch(now_ms);
      return true;
    }
  }
  return false;
}

void Pager::next(uint64_t now_ms) {
  if (index_ + 1 < pages_.size()) ++index_;
  touch(now_ms);
}

void Pager::previous(uint64_t now_ms) {
  if (index_ > 0) --index_;
  touch(now_ms);
}

void Pager::touch(uint64_t now_ms) { last_touch_ = now_ms; }

void Pager::tick(uint64_t now_ms) {
  if (idle_ms_ == kNever) return;
  if (index_ != 0 && now_ms - last_touch_ >= idle_ms_) index_ = 0;
}

}  // namespace beacon
