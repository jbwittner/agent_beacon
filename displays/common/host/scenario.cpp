#include "host/scenario.h"

#include "json.h"

namespace beacon::host {

namespace {

std::string_view trim(std::string_view s) {
  const char* ws = " \t\r";
  size_t a = s.find_first_not_of(ws);
  if (a == std::string_view::npos) return {};
  size_t b = s.find_last_not_of(ws);
  return s.substr(a, b - a + 1);
}

bool fail(std::string& error, int line, const std::string& text) {
  error = "ligne " + std::to_string(line) + " : " + text;
  return false;
}

}  // namespace

bool parse_scenario(std::string_view text, std::vector<Step>& out, std::string& error) {
  out.clear();
  int n = 0;
  size_t pos = 0;
  while (pos <= text.size()) {
    size_t end = text.find('\n', pos);
    if (end == std::string_view::npos) end = text.size();
    std::string_view line = trim(text.substr(pos, end - pos));
    pos = end + 1;
    ++n;
    if (line.empty() || line.rfind("//", 0) == 0) {
      if (end == text.size()) break;
      continue;
    }
    Step step;
    step.line = n;
    if (line.front() == '{') {
      json::Value v;
      if (!json::parse(line, v) || v.type != json::Type::Object) return fail(error, n, "JSON invalide");
      const json::Value* type = v.find("type");
      if (!type || type->type != json::Type::String || type->text.empty()) {
        return fail(error, n, "message sans type");
      }
      step.kind = Step::Kind::Send;
      step.message = std::string(line);
      step.type = type->text;
    } else if (line.front() == '@') {
      size_t sp = line.find(' ');
      std::string_view cmd = line.substr(0, sp);
      std::string_view arg = sp == std::string_view::npos ? std::string_view{} : trim(line.substr(sp + 1));
      if (cmd == "@wait") {
        if (arg.empty() || arg.size() > 12 || arg.find_first_not_of("0123456789") != std::string_view::npos) {
          return fail(error, n, "@wait attend des millisecondes : \"" + std::string(arg) + "\"");
        }
        step.kind = Step::Kind::Wait;
        step.ms = std::stoull(std::string(arg));
      } else if (cmd == "@shot") {
        if (arg.empty()) return fail(error, n, "@shot attend un nom");
        step.kind = Step::Kind::Shot;
        step.name = std::string(arg);
      } else if (cmd == "@quit") {
        step.kind = Step::Kind::Quit;
      } else {
        return fail(error, n, "commande inconnue " + std::string(cmd) + " (@wait, @shot, @quit)");
      }
    } else {
      return fail(error, n, "ni message JSON, ni commande @, ni commentaire //");
    }
    out.push_back(std::move(step));
    if (end == text.size()) break;
  }
  return true;
}

}  // namespace beacon::host
