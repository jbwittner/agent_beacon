#include "page_all.h"

#include <algorithm>
#include <string>

#include "tui.h"
#include "tui_text.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

namespace {

// Géométrie, dans la zone des pages (996 × 500, sans marge) : chaque cadre
// laisse 10 px au-dessus de lui pour la moitié haute de sa légende.
constexpr int kWidth = 996;
constexpr int kLegendRoom = 10;
constexpr int kGap = 14;               // entre les cadres
constexpr int kAgentsWidth = 590;      // 3/5 de la largeur
constexpr int kFrameChrome = 12 + 10 + 2;  // marges haute et basse, bordures
constexpr int kFrameSides = 14 * 2 + 2;
constexpr int kMascotColumn = 76;  // mascotte Claude (60 px, « ! » compris) et une marge
constexpr int kItemHeight = 2 * tui::kLine + 6;  // deux lignes : zone tactile de 48 px
constexpr int kItemGap = 4;
constexpr size_t kNameColumn = 8;      // nom du fournisseur

// chars : nombre de caractères (UTF-8) d'un texte, pour aligner les colonnes
// à chasse fixe.
size_t chars(const std::string& s) {
  size_t n = 0;
  for (unsigned char c : s) n += (c & 0xC0) != 0x80;
  return n;
}

std::string pad(const std::string& s, size_t width) { return s + std::string(width > chars(s) ? width - chars(s) : 0, ' '); }

std::string pad_left(const std::string& s, size_t width) { return std::string(width > chars(s) ? width - chars(s) : 0, ' ') + s; }

// item : un élément de deux lignes d'une liste (agent, notification).
lv_obj_t* item(lv_obj_t* parent, int width, bool waiting) {
  lv_obj_t* it = box(parent);
  lv_obj_set_size(it, width, kItemHeight);
  lv_obj_set_style_pad_top(it, 1, 0);
  lv_obj_set_style_pad_bottom(it, 5, 0);
  lv_obj_set_style_pad_hor(it, 8, 0);
  lv_obj_set_style_radius(it, 6, 0);
  if (waiting) {
    lv_obj_set_style_bg_opa(it, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(it, tui::kWaitBg, 0);
  }
  lv_obj_set_flex_flow(it, LV_FLEX_FLOW_COLUMN);
  return it;
}

// fit : combien d'éléments de kItemHeight tiennent dans height, une ligne
// « +M » comprise quand ils ne tiennent pas tous.
size_t fit(int height, size_t count) {
  auto n = size_t(std::max(0, (height + kItemGap) / (kItemHeight + kItemGap)));
  if (n >= count) return count;
  // Place de la ligne « +M » prise sur le dernier élément s'il le faut.
  while (n > 0 && int(n) * (kItemHeight + kItemGap) + tui::kLine > height) --n;
  return n;
}

// list_frame : cadre d'une liste en colonne, à (x, y), de width × height.
lv_obj_t* list_frame(lv_obj_t* parent, const std::string& legend, int x, int y, int width, int height) {
  lv_obj_t* f = tui::frame(parent, legend, x, y);
  lv_obj_set_size(f, width, height);
  lv_obj_set_flex_flow(f, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_style_pad_row(f, kItemGap, 0);
  return f;
}

// quotas : cadre des quotas, une rangée par fournisseur (mascotte puis une
// ligne par fenêtre) ; renvoie le cadre.
lv_obj_t* quotas(lv_obj_t* parent, const Snapshot& s, std::vector<std::unique_ptr<Mascot>>& mascots) {
  lv_obj_t* f = tui::frame(parent, "quotas", 0, kLegendRoom);
  lv_obj_set_size(f, kWidth, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(f, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_style_pad_row(f, 8, 0);
  size_t caption = 0;
  for (const auto& q : s.quotas) {
    for (const auto& w : q.windows) caption = std::max(caption, chars(w.caption));
  }
  if (s.quotas.empty()) tui::line(f, {{"Aucun quota mesuré.", tui::kDim}}, LV_SIZE_CONTENT);
  for (const auto& q : s.quotas) {
    lv_obj_t* row = box(f);
    lv_obj_set_size(row, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
    lv_obj_set_flex_flow(row, LV_FLEX_FLOW_ROW);
    lv_obj_set_flex_align(row, LV_FLEX_ALIGN_START, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);

    lv_obj_t* col = box(row);
    lv_obj_set_size(col, kMascotColumn, LV_SIZE_CONTENT);
    MascotKind kind = mascot_kind(q.provider);
    auto m = std::make_unique<Mascot>(col, kind, kind == MascotKind::Copilot ? 2 : 3, 6);
    m->set_mood(mood_for(s, q.provider));
    mascots.push_back(std::move(m));

    lv_obj_t* lines = box(row);
    lv_obj_set_size(lines, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
    lv_obj_set_flex_flow(lines, LV_FLEX_FLOW_COLUMN);
    lv_color_t who = palette::provider_color(q.provider);
    std::string name = pad(q.name, kNameColumn);
    std::string tail = q.test ? "   données de test" : "";
    // Quota illisible (titre du serveur) ou sans fenêtre : une ligne.
    if (!q.title.empty() || q.windows.empty()) {
      tui::line(lines, {{name, who, true}, {q.title, tui::kDim}, {tail, tui::kDim}}, LV_SIZE_CONTENT);
      continue;
    }
    bool first = true;
    for (const auto& w : q.windows) {
      lv_color_t c = tui::level_color(w.level);
      bool loud = w.level == "warning" || w.level == "critical";
      std::string after = w.count.empty() ? w.reset : w.count;
      std::vector<tui::Run> runs{{first ? name : std::string(kNameColumn, ' '), who, true},
                                 {pad(w.caption, caption) + " ", tui::kDim},
                                 {text_bar(w.percent), c},
                                 {pad_left(w.value, 7), c, loud},
                                 {"   " + after, tui::kDim}};
      // Dernière mesure gardée (jeton expiré…) : « ! » ; le texte sur la page
      // de l'outil.
      if (first && !q.detail.empty()) runs.push_back({"  !", tui::kAmber, true});
      if (first && !tail.empty()) runs.push_back({tail, tui::kDim});
      tui::line(lines, runs, LV_SIZE_CONTENT);
      first = false;
    }
  }
  return f;
}

// agent : un agent qui travaille ou attend ; r : sa demande en attente.
lv_obj_t* agent(lv_obj_t* parent, int width, const Session& x, const Request* r, Countdowns& countdowns) {
  bool waiting = x.state == "waiting";
  lv_obj_t* it = item(parent, width, waiting);
  int inner = width - 16;
  lv_color_t who = palette::provider_color(x.provider);
  bool counting = waiting && r && r->remaining_s >= 0;
  std::string right = waiting ? (counting ? clock_text(r->remaining_s) : x.state_label) : x.duration;
  lv_obj_t* first = tui::line(it,
                              {{std::string(state_glyph(x.state)) + " ", waiting ? tui::kAmber : who, waiting},
                               {session_title(x), waiting ? tui::kAmber : tui::kText, waiting, true},
                               {"  " + right, waiting ? tui::kAmber : tui::kDim, waiting}},
                              inner);
  std::vector<tui::Run> sub{{"  " + join({x.label, x.project, x.model, x.context}), tui::kDim, false, true}};
  if (!x.via.empty()) sub.push_back({"  " + x.via, who});
  tui::line(it, sub, inner);
  if (counting) {
    lv_obj_t* bar = thin_bar(it, inner, tui::kAmber);
    lv_obj_add_flag(bar, LV_OBJ_FLAG_IGNORE_LAYOUT);
    lv_obj_set_pos(bar, 0, 2 * tui::kLine + 1);
    countdowns.add(lv_obj_get_child(first, -1), bar, "  ", x);
  }
  return it;
}

lv_obj_t* notice(lv_obj_t* parent, int width, const Notification& n) {
  lv_obj_t* it = item(parent, width, false);
  int inner = width - 16;
  tui::line(it,
            {{std::string(notice_glyph(n.kind)) + " " + n.title, tui::notice_color(n.kind), true, true},
             {"  " + n.since_text, tui::kDim}},
            inner);
  tui::line(it, {{"  " + (n.session.empty() ? n.label : n.session), tui::kDim, false, true}}, inner);
  return it;
}

}  // namespace

void PageAll::build(lv_obj_t* parent, const Snapshot& s, const Opener& open) {
  targets_.set(open);
  lv_obj_t* q = quotas(parent, s, mascots_);
  lv_obj_update_layout(q);
  int top = kLegendRoom + int(lv_obj_get_height(q)) + kGap + kLegendRoom;
  int height = int(lv_obj_get_height(parent)) - top;
  int inner = height - kFrameChrome;

  // Agents en cours (qui attend d'abord : ordre du serveur) ; les sessions au
  // repos ne sont que comptées dans la barre d'état.
  std::vector<const Session*> active;
  for (const auto& x : s.sessions) {
    if (is_active(x)) active.push_back(&x);
  }
  lv_obj_t* agents = list_frame(parent, "agents en cours · " + std::to_string(active.size()), 0, top, kAgentsWidth, height);
  int agents_inner = kAgentsWidth - kFrameSides;
  if (active.empty()) tui::line(agents, {{"Aucun agent en cours.", tui::kDim}}, agents_inner);
  size_t shown = fit(inner, active.size());
  for (size_t i = 0; i < shown; ++i) {
    targets_.attach(agent(agents, agents_inner, *active[i], request_for(s, active[i]->id), countdowns_), active[i]->id);
  }
  if (shown < active.size()) tui::line(agents, {{"+" + std::to_string(active.size() - shown), tui::kDim}}, agents_inner);

  // Notifications, la plus urgente d'abord (ordre du serveur).
  int64_t count = int64_t(s.notifications.size()) + s.notifications_more;
  int notices_width = kWidth - kAgentsWidth - kGap;
  lv_obj_t* notices = list_frame(parent, "notifications · " + std::to_string(count), kAgentsWidth + kGap, top, notices_width, height);
  int notices_inner = notices_width - kFrameSides;
  if (count == 0) tui::line(notices, {{"Rien à signaler.", tui::kDim}}, notices_inner);
  size_t room = fit(inner, size_t(count));
  size_t n = std::min(room, s.notifications.size());
  for (size_t i = 0; i < n; ++i) {
    targets_.attach(notice(notices, notices_inner, s.notifications[i]), s.notifications[i].session_id, s.notifications[i].id);
  }
  if (int64_t(n) < count) tui::line(notices, {{"+" + std::to_string(count - int64_t(n)), tui::kDim}}, notices_inner);
}

}  // namespace beacon::crowpanel
