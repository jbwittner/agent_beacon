#include "page_tool.h"

#include <algorithm>
#include <string>

#include "tui.h"
#include "tui_text.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

using tui::chars;

namespace {

// Géométrie, dans la zone des pages (996 × 500, sans marge), placée sans
// mise en page flex (mesuré en S31 sur la carte).
constexpr int kWidth = 996;
constexpr int kLegendRoom = 10;
constexpr int kGap = 14;
constexpr int kFrameChrome = 12 + 10 + 2;
constexpr int kFrameSides = 14 * 2 + 2;
constexpr int kMascotColumn = 104;          // grande mascotte Claude (80 px, « ! » compris) et une marge
constexpr int kProviderGap = 10;
constexpr int kBarCells = 40;               // barre d'une fenêtre : 320 px
constexpr int kItemHeight = 3 * tui::kLine + 6;  // trois lignes : zone tactile de 69 px
constexpr int kItemGap = 4;

std::string pad(const std::string& s, size_t width) { return s + std::string(width > chars(s) ? width - chars(s) : 0, ' '); }

std::string pad_left(const std::string& s, size_t width) { return std::string(width > chars(s) ? width - chars(s) : 0, ' ') + s; }

lv_obj_t* item(lv_obj_t* parent, int y, int width, bool waiting) {
  lv_obj_t* it = box(parent);
  lv_obj_set_pos(it, 0, y);
  lv_obj_set_size(it, width, kItemHeight);
  lv_obj_set_style_pad_top(it, 1, 0);
  lv_obj_set_style_pad_hor(it, 8, 0);
  lv_obj_set_style_radius(it, 6, 0);
  if (waiting) {
    lv_obj_set_style_bg_opa(it, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(it, tui::kWaitBg, 0);
  }
  return it;
}

size_t fit(int height, size_t count) {
  auto n = size_t(std::max(0, (height + kItemGap) / (kItemHeight + kItemGap)));
  if (n >= count) return count;
  while (n > 0 && int(n) * (kItemHeight + kItemGap) + tui::kLine > height) --n;
  return n;
}

// quotas : cadre des abonnements de l'outil, une rangée par fournisseur
// (grande mascotte, une ligne par fenêtre, l'âge de la mesure, son
// avertissement) ; renvoie sa hauteur.
int quotas(lv_obj_t* parent, const Snapshot& s, const Tool& tool, std::vector<std::unique_ptr<Mascot>>& mascots) {
  std::string legend = "abonnements";
  if (tool.providers.size() == 1) {
    const Quota* q = quota_for(s, tool.providers.front());
    const Agent* a = agent_for(s, tool.providers.front());
    legend = "abonnement " + (q && !q->name.empty() ? q->name : a && !a->name.empty() ? a->name : tool.providers.front());
  }
  lv_obj_t* f = tui::frame(parent, legend, 0, kLegendRoom);
  size_t caption = 0;
  for (const auto& p : tool.providers) {
    if (const Quota* q = quota_for(s, p)) {
      for (const auto& w : q->windows) caption = std::max(caption, chars(w.caption));
    }
  }
  int y = 0;
  if (tool.providers.empty()) {
    tui::line(f, {{"Aucun quota pour cet outil.", tui::kDim}}, LV_SIZE_CONTENT);
    y = tui::kLine;
  }
  for (const auto& p : tool.providers) {
    if (y > 0) y += kProviderGap;
    const Quota* q = quota_for(s, p);
    std::vector<std::vector<tui::Run>> rows;
    if (!q) {
      const Agent* a = agent_for(s, p);
      rows.push_back({{(a && !a->name.empty() ? a->name : p) + " : pas de quota suivi", tui::kDim}});
    } else if (!q->title.empty() || q->windows.empty()) {
      rows.push_back({{q->name + "  ", palette::provider_color(p), true}, {q->title, tui::kDim}});
      if (!q->detail.empty()) rows.push_back({{q->detail, tui::kDim}});
    } else {
      for (const auto& w : q->windows) {
        lv_color_t c = tui::level_color(w.level);
        bool loud = w.level == "warning" || w.level == "critical";
        rows.push_back({{pad(w.caption, caption) + " ", tui::kDim},
                        {text_bar(w.percent, kBarCells), c},
                        {pad_left(w.value, 7), c, loud},
                        {"   " + join({w.count, w.reset}), tui::kDim}});
      }
      std::string tail = join({q->refresh, q->test ? "données de test" : ""});
      if (!tail.empty()) rows.push_back({{tail, tui::kDim}});
      // Dernière mesure gardée (jeton expiré…) : l'avertissement du serveur.
      if (!q->detail.empty()) rows.push_back({{"! " + q->detail, tui::kAmber}});
    }
    MascotKind kind = mascot_kind(p);
    auto m = std::make_unique<Mascot>(f, kind, kind == MascotKind::Copilot ? 3 : 4, 8);
    m->set_mood(mood_for(s, p));
    lv_obj_t* m_obj = m->obj();
    mascots.push_back(std::move(m));
    int mh = int(lv_obj_get_style_height(m_obj, LV_PART_MAIN));
    int lh = int(rows.size()) * tui::kLine;
    int h = std::max(mh, lh);
    lv_obj_set_pos(m_obj, 0, y + (h - mh) / 2);
    int ly = y + (h - lh) / 2;
    for (const auto& runs : rows) {
      lv_obj_set_pos(tui::line(f, runs, kWidth - kFrameSides - kMascotColumn), kMascotColumn, ly);
      ly += tui::kLine;
    }
    y += h;
  }
  int height = kFrameChrome + y;
  lv_obj_set_size(f, kWidth, height);
  return height;
}

// session : une session de l'outil sur trois lignes, en y : état, titre et
// attente ou état ; projet · branche · origine · modèle et durée ; contexte
// et demande en attente (r).
lv_obj_t* session(lv_obj_t* parent, int y, int width, const Session& x, const Request* r, Countdowns& countdowns) {
  bool waiting = x.state == "waiting";
  bool resting = !is_active(x);
  lv_obj_t* it = item(parent, y, width, waiting);
  int inner = width - 16;
  lv_color_t who = palette::provider_color(x.provider);
  lv_color_t rest = x.state == "failed" ? tui::kRed : tui::kDim;
  bool counting = waiting && r && r->remaining_s >= 0;
  std::string right = counting ? "attend " + clock_text(r->remaining_s) : x.state_label;
  lv_obj_t* first = tui::line(it,
                              {{std::string(state_glyph(x.state)) + " ", waiting ? tui::kAmber : resting ? rest : who, waiting},
                               {session_title(x), waiting ? tui::kAmber : resting ? tui::kDim : tui::kText, waiting, true},
                               {"  " + right, waiting ? tui::kAmber : resting ? rest : tui::kDim, waiting}},
                              inner);
  std::vector<tui::Run> where{{"  " + join({x.project, x.branch, x.label, x.model}), tui::kDim, false, true}};
  if (!x.via.empty()) where.push_back({"  " + x.via, who});
  if (!x.duration.empty()) where.push_back({"  depuis " + x.duration, tui::kDim});
  lv_obj_set_y(tui::line(it, where, inner), tui::kLine);
  std::vector<tui::Run> third;
  if (x.context_percent >= 0) {
    third = {{"  contexte ", tui::kDim}, {text_bar(x.context_percent), tui::kNeutral}, {" " + std::to_string(x.context_percent) + " %", tui::kDim}};
  }
  if (r) third.push_back({"   └ " + join({r->title, r->text}), tui::kAmber, false, true});
  if (!third.empty()) lv_obj_set_y(tui::line(it, third, inner), 2 * tui::kLine);
  if (counting) {
    lv_obj_t* bar = thin_bar(it, inner, tui::kAmber);
    lv_obj_set_pos(bar, 0, 3 * tui::kLine + 1);
    countdowns.add(lv_obj_get_child(first, -1), bar, "  attend ", x);
  }
  return it;
}

}  // namespace

void PageTool::build(lv_obj_t* parent, const Snapshot& s, const Tool& tool, const Opener& open) {
  targets_.set(open);
  int top = kLegendRoom + quotas(parent, s, tool, mascots_) + kGap + kLegendRoom;
  int height = int(lv_obj_get_style_height(parent, LV_PART_MAIN)) - top;

  // Sessions de l'outil : actives (qui attend d'abord, ordre du serveur), puis
  // au repos depuis peu (recent).
  std::vector<const Session*> listed;
  size_t running = 0;
  for (const auto& x : s.sessions) {
    if (x.tool != tool.tool) continue;
    if (is_listed(x)) listed.push_back(&x);
    if (is_active(x)) ++running;
  }
  lv_obj_t* f = tui::frame(parent, "sessions en cours · " + std::to_string(running), 0, top);
  lv_obj_set_size(f, kWidth, height);
  int inner = kWidth - kFrameSides;
  if (listed.empty()) tui::line(f, {{"Aucune session en cours de " + tool.name + ".", tui::kDim}}, inner);
  size_t shown = fit(height - kFrameChrome, listed.size());
  for (size_t i = 0; i < shown; ++i) {
    int y = int(i) * (kItemHeight + kItemGap);
    targets_.attach(session(f, y, inner, *listed[i], request_for(s, listed[i]->id), countdowns_), listed[i]->id);
  }
  if (shown < listed.size()) {
    lv_obj_set_y(tui::line(f, {{"+" + std::to_string(listed.size() - shown), tui::kDim}}, inner), int(shown) * (kItemHeight + kItemGap));
  }
}

}  // namespace beacon::crowpanel
