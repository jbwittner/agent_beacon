#include "tui_text.h"

#include <algorithm>

namespace beacon {

namespace {

constexpr std::string_view kFull = "█";
constexpr std::string_view kEmpty = "░";
// Huitièmes 1/8 à 7/8 (U+258F à U+2589).
constexpr std::string_view kEighths[] = {"▏", "▎", "▍", "▌", "▋", "▊", "▉"};

}  // namespace

std::string text_bar(int64_t percent, int cells) {
  if (cells <= 0) return "";
  int64_t p = std::clamp<int64_t>(percent, 0, 100);
  int64_t eighths = p * cells * 8 / 100;  // tronqué
  int64_t full = eighths / 8, part = eighths % 8;
  std::string out;
  for (int64_t i = 0; i < full; ++i) out += kFull;
  int64_t used = full;
  if (part > 0) {
    out += kEighths[part - 1];
    ++used;
  }
  for (int64_t i = used; i < cells; ++i) out += kEmpty;
  return out;
}

std::string_view state_glyph(std::string_view state) {
  if (state == "running") return "●";
  if (state == "waiting") return "◆";
  if (state == "done") return "○";
  if (state == "failed") return "✗";
  return "·";
}

std::string_view notice_glyph(std::string_view kind) {
  if (kind == "permission") return "◆";
  if (kind == "question") return "?";
  if (kind == "failed") return "✗";
  if (kind == "done") return "✓";
  return "·";
}

bool is_active(const Session& x) { return x.state == "running" || x.state == "waiting"; }

bool is_listed(const Session& x) { return is_active(x) || x.recent; }

StatusCounts status_counts(const Snapshot& s) {
  StatusCounts c;
  for (const auto& x : s.sessions) {
    if (x.state == "running") ++c.running;
    else if (x.state == "waiting") ++c.waiting;
    else if ((x.state == "done" || x.state == "failed") && !x.recent) ++c.resting;
  }
  c.resting_more = s.sessions_more > 0;
  return c;
}

std::string status_text(const StatusCounts& c) {
  std::string out;
  auto add = [&](const std::string& part) {
    if (!out.empty()) out += " · ";
    out += part;
  };
  if (c.running > 0) add(std::to_string(c.running) + " en cours");
  if (c.waiting > 0) add(std::to_string(c.waiting) + (c.waiting > 1 ? " attendent" : " attend"));
  if (c.resting > 0 || c.resting_more) add(std::to_string(c.resting) + (c.resting_more ? "+" : "") + " au repos");
  return out.empty() ? "0 en cours" : out;
}

}  // namespace beacon
