// test_pager.cpp — pages d'un écran (pager.h) : onglets, glissement, retour
// à l'accueil après inactivité.
#include "../pager.h"

#include "check.h"

using beacon::Pager;

TEST(pager_sans_outil_seulement_tout) {
  Pager p;
  p.set_pages({"tout"});
  CHECK_EQ(p.current(), std::string("tout"));
  p.next(0);
  CHECK_EQ(p.index(), size_t(0));
}

TEST(pager_liste_vide_une_page) {
  Pager p;
  p.set_pages({});
  CHECK_EQ(p.pages().size(), size_t(1));
  CHECK_EQ(p.current(), std::string(""));
}

TEST(pager_page_retiree_revient_a_tout) {
  Pager p;
  p.set_pages({"tout", "claude-code", "opencode"});
  CHECK(p.select("opencode", 0));
  p.set_pages({"tout", "claude-code"});
  CHECK_EQ(p.current(), std::string("tout"));
  CHECK(p.select("claude-code", 0));
  p.set_pages({"tout", "claude-code", "opencode"});
  CHECK_EQ(p.current(), std::string("claude-code"));
  CHECK_EQ(p.index(), size_t(1));
  CHECK(!p.select("absent", 0));
  CHECK_EQ(p.current(), std::string("claude-code"));
}

TEST(pager_retour_a_tout_apres_inactivite) {
  Pager p(60000);
  p.set_pages({"tout", "claude-code"});
  p.select("claude-code", 0);
  p.tick(59000);
  CHECK_EQ(p.index(), size_t(1));
  p.touch(59000);
  p.tick(118000);
  CHECK_EQ(p.index(), size_t(1));
  p.tick(119000);
  CHECK_EQ(p.index(), size_t(0));
}

TEST(pager_jamais_de_retour) {
  Pager p(Pager::kNever);  // le rond garde la page choisie
  p.set_pages({"claude", "copilot", "agents"});
  p.select("agents", 5000);
  p.tick(5000 + 365ull * 24 * 3600 * 1000);
  CHECK_EQ(p.current(), std::string("agents"));
  p.tick(4000);  // horloge revenue en arrière : rien non plus
  CHECK_EQ(p.current(), std::string("agents"));
}

TEST(pager_glissement_sans_boucler) {
  Pager p;
  p.set_pages({"a", "b"});
  p.previous(0);
  CHECK_EQ(p.index(), size_t(0));
  p.next(0);
  p.next(0);
  CHECK_EQ(p.index(), size_t(1));
  CHECK_EQ(p.current(), std::string("b"));
}
