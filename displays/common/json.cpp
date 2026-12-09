// json.cpp — voir json.h.
#include "json.h"

#include <cmath>
#include <cstdio>
#include <cstdlib>

namespace beacon::json {

const Value* Value::find(std::string_view key) const {
  if (type != Type::Object) return nullptr;
  for (auto it = members.rbegin(); it != members.rend(); ++it) {
    if (it->first == key) return &it->second;
  }
  return nullptr;
}

bool Value::integer(int64_t& out) const {
  if (type != Type::Number || std::trunc(number) != number) return false;
  // 2^63 n'est pas représentable : borne exclue.
  if (number < -9223372036854775808.0 || number >= 9223372036854775808.0) return false;
  out = static_cast<int64_t>(number);
  return true;
}

namespace {

class Parser {
 public:
  explicit Parser(std::string_view s) : s_(s) {}

  bool document(Value& out) {
    space();
    if (!value(out, 0)) return false;
    space();
    return pos_ == s_.size();
  }

 private:
  std::string_view s_;
  size_t pos_ = 0;

  bool end() const { return pos_ >= s_.size(); }
  char peek() const { return end() ? '\0' : s_[pos_]; }

  void space() {
    while (!end() && (s_[pos_] == ' ' || s_[pos_] == '\t' || s_[pos_] == '\n' || s_[pos_] == '\r')) ++pos_;
  }

  bool literal(std::string_view word) {
    if (s_.substr(pos_, word.size()) != word) return false;
    pos_ += word.size();
    return true;
  }

  bool value(Value& out, int depth) {
    if (depth >= kMaxDepth) return false;
    switch (peek()) {
      case '{': return object(out, depth);
      case '[': return array(out, depth);
      case '"': out.type = Type::String; return string(out.text);
      case 't': out.type = Type::Bool; out.boolean = true; return literal("true");
      case 'f': out.type = Type::Bool; out.boolean = false; return literal("false");
      case 'n': out.type = Type::Null; return literal("null");
      default: out.type = Type::Number; return number(out.number);
    }
  }

  bool object(Value& out, int depth) {
    out.type = Type::Object;
    ++pos_;  // {
    space();
    if (peek() == '}') { ++pos_; return true; }
    for (;;) {
      space();
      if (peek() != '"') return false;
      std::string key;
      if (!string(key)) return false;
      space();
      if (peek() != ':') return false;
      ++pos_;
      space();
      out.members.emplace_back(std::move(key), Value{});
      if (!value(out.members.back().second, depth + 1)) return false;
      space();
      if (peek() == ',') { ++pos_; continue; }
      if (peek() == '}') { ++pos_; return true; }
      return false;
    }
  }

  bool array(Value& out, int depth) {
    out.type = Type::Array;
    ++pos_;  // [
    space();
    if (peek() == ']') { ++pos_; return true; }
    for (;;) {
      space();
      out.items.emplace_back();
      if (!value(out.items.back(), depth + 1)) return false;
      space();
      if (peek() == ',') { ++pos_; continue; }
      if (peek() == ']') { ++pos_; return true; }
      return false;
    }
  }

  static bool digit(char c) { return c >= '0' && c <= '9'; }

  // number : grammaire JSON vérifiée ici, valeur par strtod.
  bool number(double& out) {
    size_t start = pos_;
    if (peek() == '-') ++pos_;
    if (peek() == '0') {
      ++pos_;
    } else if (digit(peek())) {
      while (digit(peek())) ++pos_;
    } else {
      return false;
    }
    if (peek() == '.') {
      ++pos_;
      if (!digit(peek())) return false;
      while (digit(peek())) ++pos_;
    }
    if (peek() == 'e' || peek() == 'E') {
      ++pos_;
      if (peek() == '+' || peek() == '-') ++pos_;
      if (!digit(peek())) return false;
      while (digit(peek())) ++pos_;
    }
    std::string copy(s_.substr(start, pos_ - start));
    out = std::strtod(copy.c_str(), nullptr);
    return std::isfinite(out);
  }

  static int hex(char c) {
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'f') return c - 'a' + 10;
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
  }

  bool hex4(uint32_t& out) {
    if (pos_ + 4 > s_.size()) return false;
    out = 0;
    for (int i = 0; i < 4; ++i) {
      int h = hex(s_[pos_ + i]);
      if (h < 0) return false;
      out = out << 4 | static_cast<uint32_t>(h);
    }
    pos_ += 4;
    return true;
  }

  static void utf8(std::string& out, uint32_t c) {
    if (c < 0x80) {
      out += static_cast<char>(c);
    } else if (c < 0x800) {
      out += static_cast<char>(0xC0 | c >> 6);
      out += static_cast<char>(0x80 | (c & 0x3F));
    } else if (c < 0x10000) {
      out += static_cast<char>(0xE0 | c >> 12);
      out += static_cast<char>(0x80 | (c >> 6 & 0x3F));
      out += static_cast<char>(0x80 | (c & 0x3F));
    } else {
      out += static_cast<char>(0xF0 | c >> 18);
      out += static_cast<char>(0x80 | (c >> 12 & 0x3F));
      out += static_cast<char>(0x80 | (c >> 6 & 0x3F));
      out += static_cast<char>(0x80 | (c & 0x3F));
    }
  }

  bool string(std::string& out) {
    ++pos_;  // "
    for (;;) {
      if (end()) return false;
      char c = s_[pos_++];
      if (c == '"') return true;
      if (static_cast<unsigned char>(c) < 0x20) return false;  // contrôle non échappé
      if (c != '\\') { out += c; continue; }
      if (end()) return false;
      switch (s_[pos_++]) {
        case '"': out += '"'; break;
        case '\\': out += '\\'; break;
        case '/': out += '/'; break;
        case 'b': out += '\b'; break;
        case 'f': out += '\f'; break;
        case 'n': out += '\n'; break;
        case 'r': out += '\r'; break;
        case 't': out += '\t'; break;
        case 'u': {
          uint32_t c1;
          if (!hex4(c1)) return false;
          if (c1 >= 0xD800 && c1 <= 0xDBFF) {
            // Première moitié : la seconde doit suivre.
            uint32_t c2;
            size_t save = pos_;
            if (literal("\\u") && hex4(c2) && c2 >= 0xDC00 && c2 <= 0xDFFF) {
              c1 = 0x10000 + ((c1 - 0xD800) << 10) + (c2 - 0xDC00);
            } else {
              pos_ = save;
              c1 = 0xFFFD;
            }
          } else if (c1 >= 0xDC00 && c1 <= 0xDFFF) {
            c1 = 0xFFFD;
          }
          utf8(out, c1);
          break;
        }
        default: return false;
      }
    }
  }
};

}  // namespace

bool parse(std::string_view text, Value& out) {
  out = Value{};
  return Parser(text).document(out);
}

void quote(std::string& out, std::string_view s) {
  out += '"';
  for (char c : s) {
    switch (c) {
      case '"': out += "\\\""; break;
      case '\\': out += "\\\\"; break;
      case '\n': out += "\\n"; break;
      case '\r': out += "\\r"; break;
      case '\t': out += "\\t"; break;
      default:
        if (static_cast<unsigned char>(c) < 0x20) {
          char buf[8];
          std::snprintf(buf, sizeof buf, "\\u%04x", static_cast<unsigned>(static_cast<unsigned char>(c)));
          out += buf;
        } else {
          out += c;
        }
    }
  }
  out += '"';
}

}  // namespace beacon::json
