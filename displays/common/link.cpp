// link.cpp — voir link.h.
#include "link.h"

#include <utility>

namespace beacon {

Link::Link(Hello hello, Send send)
    : hello_(std::move(hello)), send_(std::move(send)), max_line_(effective_max_bytes(hello_) - 1) {}

void Link::feed(const char* data, size_t n, uint64_t now_ms) {
  for (size_t i = 0; i < n; ++i) {
    char c = data[i];
    if (c == '\n') {
      if (overflow_) {
        ++ignored_;
      } else {
        std::string_view text(buffer_);
        if (!text.empty() && text.back() == '\r') text.remove_suffix(1);
        line(text, now_ms);
      }
      buffer_.clear();
      overflow_ = false;
      continue;
    }
    if (overflow_) continue;
    if (buffer_.size() >= max_line_) {
      overflow_ = true;
      buffer_.clear();
      continue;
    }
    buffer_ += c;
  }
}

void Link::line(std::string_view text, uint64_t now_ms) {
  if (text.empty()) return;
  ServerMessage m = decode(text);
  switch (m.type) {
    case MessageType::Invalid:
      ++ignored_;
      return;
    case MessageType::Unknown:
      last_valid_ = now_ms;  // serveur plus récent : il est bien là
      return;
    case MessageType::Snapshot:
      last_valid_ = now_ms;
      if (hello_mode_ && !focus_.empty()) send(encode_focus(focus_));  // le serveur l'a oublié au hello
      hello_mode_ = false;
      if (state_ != State::Linked) {
        state_ = State::Linked;
        last_ping_ = now_ms;
      }
      refusal_.clear();
      snapshot_ = std::move(m.snapshot);
      snapshot_at_ = now_ms;
      if (!snapshot_.sound.empty()) sound_ = snapshot_.sound;
      ++revision_;
      return;
    case MessageType::Result:
      last_valid_ = now_ms;
      result_ = std::move(m.result);
      has_result_ = true;
      ++revision_;
      return;
    case MessageType::Error:
      last_valid_ = now_ms;
      forget();
      state_ = State::Refused;
      refusal_ = std::move(m.error);
      ++revision_;
      return;
  }
}

void Link::tick(uint64_t now_ms) {
  if (!started_) {
    started_ = true;
    last_valid_ = now_ms;
    send_hello(now_ms);
    return;
  }
  uint64_t silent = now_ms - last_valid_;
  if (state_ == State::Linked && silent >= kLinkTimeoutMs) {
    forget();
    state_ = State::Disconnected;
    ++revision_;
  }
  if (!hello_mode_ && silent >= kHelloResumeMs) {
    hello_mode_ = true;
    send_hello(now_ms);
  } else if (hello_mode_ && now_ms - last_hello_ >= kHelloEveryMs) {
    send_hello(now_ms);
  }
  if (state_ == State::Linked && !hello_mode_ && now_ms - last_ping_ >= kPingEveryMs) {
    last_ping_ = now_ms;
    send(encode_ping());
  }
}

bool Link::send(const std::string& message) {
  std::string out = message;
  out += '\n';
  return send_(out);
}

void Link::send_hello(uint64_t now_ms) {
  last_hello_ = now_ms;
  send(encode_hello(hello_));
}

void Link::forget() {
  snapshot_ = Snapshot{};
  sound_.clear();
  has_result_ = false;
}

int64_t Link::countdown(int64_t seconds, uint64_t now_ms) const {
  if (seconds < 0) return -1;
  int64_t left = seconds - static_cast<int64_t>((now_ms - snapshot_at_) / 1000);
  return left < 0 ? 0 : left;
}

int64_t Link::count_up(int64_t seconds, uint64_t now_ms) const {
  if (seconds < 0) return -1;
  return seconds + static_cast<int64_t>((now_ms - snapshot_at_) / 1000);
}

Link::Gesture Link::decide(std::string_view request_id, std::string_view answer) {
  if (state_ != State::Linked) return Gesture::NotLinked;
  const Request* r = snapshot_.request(request_id);
  if (!r) return Gesture::Unknown;
  if (!r->offers(answer)) return Gesture::NotOffered;
  return send(encode_decision(request_id, answer)) ? Gesture::Sent : Gesture::NotSent;
}

Link::Gesture Link::dismiss(std::string_view notification_id) {
  if (state_ != State::Linked) return Gesture::NotLinked;
  if (!snapshot_.notification(notification_id)) return Gesture::Unknown;
  return send(encode_dismiss(notification_id)) ? Gesture::Sent : Gesture::NotSent;
}

Link::Gesture Link::focus(std::string_view session_id) {
  if (state_ != State::Linked) {
    focus_.clear();  // rien de gardé : le détail redemandera la session ouverte
    return Gesture::NotLinked;
  }
  if (!send(encode_focus(session_id))) return Gesture::NotSent;  // le serveur garde l'ancien
  focus_ = std::string(session_id);
  return Gesture::Sent;
}

std::string Link::take_sound() { return std::exchange(sound_, std::string()); }

bool Link::take_result(Result& out) {
  if (!has_result_) return false;
  out = std::move(result_);
  has_result_ = false;
  return true;
}

}  // namespace beacon
