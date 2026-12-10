// tui_text.h — textes des pages en style terminal (CrowPanel), sans LVGL :
// barre en caractères blocs, glyphe d'un état de session ou d'une sorte de
// notification, compteurs de la barre d'état. Les états, sortes et textes
// viennent du serveur ; ici seulement la façon de les écrire.
#pragma once

#include <cstdint>
#include <string>
#include <string_view>

#include "protocol.h"

namespace beacon {

// text_bar : cells cases, pleines « █ », la case entamée en huitièmes
// tronqués (▏ 1/8 … ▉ 7/8), le reste « ░ » ; percent ≤ 0 : vide, ≥ 100 :
// pleine.
std::string text_bar(int64_t percent, int cells = 20);

// state_glyph : running ●, waiting ◆, done ○, failed ✗, autre ·.
std::string_view state_glyph(std::string_view state);

// notice_glyph : permission ◆, question ?, failed ✗, done ✓, autre ·.
std::string_view notice_glyph(std::string_view kind);

// is_active : la session travaille ou attend.
bool is_active(const Session& x);

// is_listed : la session apparaît dans les listes du CrowPanel : active, ou
// au repos depuis peu (recent, calculé par le serveur).
bool is_listed(const Session& x);

struct StatusCounts {
  int64_t running = 0, waiting = 0, resting = 0;
  bool resting_more = false;  // des sessions retirées de l'instantané (état inconnu)
};

// status_counts : sessions de l'instantané par état ; resting = done + failed
// présents et non récents (les récentes sont listées), resting_more =
// sessions_more > 0.
StatusCounts status_counts(const Snapshot& s);

// status_text : « 3 en cours · 1 attend · 2 au repos » (« 2 attendent »,
// « 2+ au repos » quand des sessions ont été retirées) ; les parties à 0 sont
// omises, « 0 en cours » quand il ne reste rien.
std::string status_text(const StatusCounts& c);

}  // namespace beacon
