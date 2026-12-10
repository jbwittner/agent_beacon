// line_out.cpp — voir line_out.h.
#include "line_out.h"

namespace beacon {

void LineOut::add(std::string_view chunk, const std::function<void(std::string_view)>& emit) {
  for (char c : chunk) {
    pending_.push_back(c);
    if (c == '\n') {
      emit(pending_);
      pending_.clear();
    } else if (pending_.size() + 1 >= max_) {
      pending_.push_back('\n');  // ligne trop longue : coupée ici
      emit(pending_);
      pending_.clear();
    }
  }
}

}  // namespace beacon
