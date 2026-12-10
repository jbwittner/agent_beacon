// test_tui_text.cpp — textes des pages en style terminal (tui_text.h) :
// barre en caractères, glyphes d'état et de notification, compteurs de la
// barre d'état.
#include "../tui_text.h"

#include "check.h"

using namespace beacon;

TEST(tui_barre) {
  CHECK_EQ(text_bar(0, 4), std::string("░░░░"));
  CHECK_EQ(text_bar(-1, 4), std::string("░░░░"));  // inconnu : vide
  CHECK_EQ(text_bar(100, 4), std::string("████"));
  CHECK_EQ(text_bar(108, 4), std::string("████"));  // au-delà de 100 % : pleine, sans déborder
  CHECK_EQ(text_bar(50, 4), std::string("██░░"));
  CHECK_EQ(text_bar(62, 20), std::string("████████████▍░░░░░░░"));  // 12,4 cases : 3/8
  CHECK_EQ(text_bar(83, 20), std::string("████████████████▌░░░"));  // 16,6 cases : 4/8
  CHECK_EQ(text_bar(1, 20), std::string("▏░░░░░░░░░░░░░░░░░░░"));  // 0,2 case = 1,6 huitième : 1/8
  CHECK_EQ(text_bar(99, 20), std::string("███████████████████▊"));  // 19,8 cases : 6/8
}

TEST(tui_glyphes) {
  CHECK_EQ(state_glyph("waiting"), std::string_view("◆"));
  CHECK_EQ(state_glyph("running"), std::string_view("●"));
  CHECK_EQ(state_glyph("done"), std::string_view("○"));
  CHECK_EQ(state_glyph("failed"), std::string_view("✗"));
  CHECK_EQ(state_glyph("grille-pain"), std::string_view("·"));
  CHECK_EQ(notice_glyph("permission"), std::string_view("◆"));
  CHECK_EQ(notice_glyph("question"), std::string_view("?"));
  CHECK_EQ(notice_glyph("failed"), std::string_view("✗"));
  CHECK_EQ(notice_glyph("done"), std::string_view("✓"));
  CHECK_EQ(notice_glyph("grille-pain"), std::string_view("·"));
}

TEST(tui_actives) {
  Session x;
  x.state = "running";
  CHECK(is_active(x));
  x.state = "waiting";
  CHECK(is_active(x));
  x.state = "done";
  CHECK(!is_active(x));
  x.state = "failed";
  CHECK(!is_active(x));
}

TEST(tui_barre_etat) {
  Snapshot s;
  for (const char* st : {"running", "running", "running", "waiting", "done", "failed"}) {
    Session x;
    x.state = st;
    s.sessions.push_back(x);
  }
  StatusCounts c = status_counts(s);
  CHECK_EQ(c.running, int64_t(3));
  CHECK_EQ(c.waiting, int64_t(1));
  CHECK_EQ(c.resting, int64_t(2));
  CHECK(!c.resting_more);
  CHECK_EQ(status_text(c), std::string("3 en cours · 1 attend · 2 au repos"));
  s.sessions_more = 4;
  CHECK_EQ(status_text(status_counts(s)), std::string("3 en cours · 1 attend · 2+ au repos"));
  CHECK_EQ(status_text(StatusCounts{}), std::string("0 en cours"));
  CHECK_EQ(status_text(StatusCounts{0, 2, 0, false}), std::string("2 attendent"));
  CHECK_EQ(status_text(StatusCounts{0, 0, 0, true}), std::string("0+ au repos"));
}

TEST(tui_listees) {
  Session x;
  x.state = "running";
  CHECK(is_listed(x));
  x.state = "done";
  CHECK(!is_listed(x));
  x.recent = true;
  CHECK(is_listed(x));
  x.state = "failed";
  CHECK(is_listed(x));
}

TEST(tui_recentes_hors_du_compte_au_repos) {
  Snapshot s;
  for (bool recent : {true, false, false}) {
    Session x;
    x.state = "done";
    x.recent = recent;
    s.sessions.push_back(x);
  }
  CHECK_EQ(status_counts(s).resting, int64_t(2));  // la récente est listée, pas comptée
}
