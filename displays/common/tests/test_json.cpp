// test_json.cpp — lecture et écriture JSON (json.h).
#include "../json.h"

#include "check.h"

using beacon::json::parse;
using beacon::json::quote;
using beacon::json::Type;
using beacon::json::Value;

TEST(json_document_imbrique) {
  Value v;
  CHECK(parse(R"( {"a": [1, -2.5, 3e2, true, false, null], "b": {"c": "d"}, "e": []} )", v));
  CHECK(v.type == Type::Object);
  const Value* a = v.find("a");
  CHECK(a && a->type == Type::Array);
  CHECK_EQ(a->items.size(), size_t(6));
  CHECK_EQ(a->items[1].number, -2.5);
  CHECK_EQ(a->items[2].number, 300.0);
  CHECK(a->items[3].type == Type::Bool && a->items[3].boolean);
  CHECK(a->items[5].type == Type::Null);
  const Value* b = v.find("b");
  CHECK(b && b->find("c") && b->find("c")->text == "d");
  CHECK(v.find("e")->items.empty());
  CHECK(!v.find("absent"));
  CHECK(!a->find("x"));  // pas un objet
}

TEST(json_echappements_et_unicode) {
  Value v;
  CHECK(parse(R"("a\"b\\c\/d\n\t\u00e9\ud83d\ude00")", v));
  CHECK_EQ(v.text, std::string("a\"b\\c/d\n\t\xC3\xA9\xF0\x9F\x98\x80"));
  // UTF-8 brut gardé tel quel.
  CHECK(parse("\"d\xC3\xA9j\xC3\xA0 \xE2\x9C\x93\"", v));
  CHECK_EQ(v.text, std::string("d\xC3\xA9j\xC3\xA0 \xE2\x9C\x93"));
  // Moitié de paire seule : U+FFFD.
  CHECK(parse(R"("\ud83dx")", v));
  CHECK_EQ(v.text, std::string("\xEF\xBF\xBDx"));
  CHECK(parse(R"("\ude00")", v));
  CHECK_EQ(v.text, std::string("\xEF\xBF\xBD"));
}

TEST(json_textes_refuses) {
  Value v;
  const char* bad[] = {
      "",          "{",          "{\"a\":1,}",   "[1,]",     "{a:1}",        "01",   "1.",   "-",
      "1e",        "tru",        "\"abc",        "\"a\nb\"", "\"\\x\"",      "{} x", "[1 2]", "{\"a\" 1}",
      "\"\\u12\"", "nul",        "+1",           ".5",
  };
  for (const char* s : bad) {
    if (parse(s, v)) ::check::fail(__FILE__, __LINE__, std::string("accepté à tort : ") + s);
  }
}

TEST(json_profondeur_bornee) {
  Value v;
  std::string deep(beacon::json::kMaxDepth + 1, '[');
  deep += std::string(beacon::json::kMaxDepth + 1, ']');
  CHECK(!parse(deep, v));
  std::string ok(beacon::json::kMaxDepth, '[');
  ok += std::string(beacon::json::kMaxDepth, ']');
  CHECK(parse(ok, v));
}

TEST(json_cle_repetee_derniere) {
  Value v;
  CHECK(parse(R"({"a":1,"a":2})", v));
  CHECK_EQ(v.find("a")->number, 2.0);
}

TEST(json_entiers) {
  Value v;
  int64_t n = 0;
  CHECK(parse("42", v) && v.integer(n) && n == 42);
  CHECK(parse("-1", v) && v.integer(n) && n == -1);
  CHECK(parse("1e3", v) && v.integer(n) && n == 1000);
  CHECK(parse("1.5", v) && !v.integer(n));
  CHECK(parse("1e30", v) && !v.integer(n));
  CHECK(parse("\"1\"", v) && !v.integer(n));
}

TEST(json_quote_aller_retour) {
  std::string s = "a\"b\\c\n\x01\xC3\xA9<&>";
  std::string out;
  quote(out, s);
  CHECK_EQ(out, std::string("\"a\\\"b\\\\c\\n\\u0001\xC3\xA9<&>\""));
  Value v;
  CHECK(parse(out, v));
  CHECK_EQ(v.text, s);
}
