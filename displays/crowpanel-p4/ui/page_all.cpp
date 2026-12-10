#include "page_all.h"

#include <algorithm>
#include <string>

#include "perf.h"
#include "tui.h"
#include "tui_text.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

using tui::chars;

namespace {

// Géométrie, dans la zone des pages (996 × 500, sans marge) : chaque cadre
// laisse 10 px au-dessus de lui pour la moitié haute de sa légende. Tout est
// placé à des positions calculées, sans mise en page flex : sur la carte,
// la mise en page de LVGL coûtait autant que la création des objets.
constexpr int kWidth = 996;
constexpr int kLegendRoom = 10;
constexpr int kGap = 14;                    // entre les cadres
constexpr int kAgentsWidth = 590;           // 3/5 de la largeur
constexpr int kFrameChrome = 12 + 10 + 2;   // marges haute et basse, bordures
constexpr int kFrameSides = 14 * 2 + 2;
constexpr int kMascotColumn = 76;           // mascotte Claude (60 px, « ! » compris) et une marge
constexpr int kProviderGap = 8;             // entre deux fournisseurs du cadre des quotas
constexpr int kItemHeight = 2 * tui::kLine + 6;  // deux lignes : zone tactile de 48 px
constexpr int kItemGap = 4;
constexpr size_t kNameColumn = 8;           // nom du fournisseur

std::string pad(const std::string& s, size_t width) { return s + std::string(width > chars(s) ? width - chars(s) : 0, ' '); }

std::string pad_left(const std::string& s, size_t width) { return std::string(width > chars(s) ? width - chars(s) : 0, ' ') + s; }

// item : un élément de deux lignes d'une liste (agent, notification), en y.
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

// fit : combien d'éléments de kItemHeight tiennent dans height, une ligne
// « +M » comprise quand ils ne tiennent pas tous.
size_t fit(int height, size_t count) {
  auto n = size_t(std::max(0, (height + kItemGap) / (kItemHeight + kItemGap)));
  if (n >= count) return count;
  // Place de la ligne « +M » prise sur le dernier élément s'il le faut.
  while (n > 0 && int(n) * (kItemHeight + kItemGap) + tui::kLine > height) --n;
  return n;
}

// below : la ligne « +M » ou le texte d'une liste vide, en y.
void below(lv_obj_t* frame, int y, int width, const std::string& text) {
  lv_obj_set_y(tui::line(frame, {{text, tui::kDim}}, width), y);
}

// quotas : cadre des quotas, une rangée par fournisseur (mascotte puis une
// ligne par fenêtre) ; renvoie sa hauteur.
int quotas(lv_obj_t* parent, const Snapshot& s, std::vector<std::unique_ptr<Mascot>>& mascots) {
  lv_obj_t* f = tui::frame(parent, "quotas", 0, kLegendRoom);
  size_t caption = 0;
  for (const auto& q : s.quotas) {
    for (const auto& w : q.windows) caption = std::max(caption, chars(w.caption));
  }
  int y = 0;
  if (s.quotas.empty()) {
    tui::line(f, {{"Aucun quota mesuré.", tui::kDim}}, LV_SIZE_CONTENT);
    y = tui::kLine;
  }
  for (const auto& q : s.quotas) {
    if (y > 0) y += kProviderGap;
    // Les lignes du fournisseur, à droite de la colonne de la mascotte.
    lv_color_t who = palette::provider_color(q.provider);
    std::string name = pad(q.name, kNameColumn);
    std::string tail = q.test ? "   données de test" : "";
    std::vector<std::vector<tui::Run>> rows;
    if (!q.title.empty() || q.windows.empty()) {
      // Quota illisible (titre du serveur) ou sans fenêtre : une ligne.
      rows.push_back({{name, who, true}, {q.title, tui::kDim}, {tail, tui::kDim}});
    } else {
      for (const auto& w : q.windows) {
        bool first = rows.empty();
        lv_color_t c = tui::level_color(w.level);
        bool loud = w.level == "warning" || w.level == "critical";
        std::string after = w.count.empty() ? w.reset : w.count;
        std::vector<tui::Run> runs{{first ? name : std::string(kNameColumn, ' '), who, true},
                                   {pad(w.caption, caption) + " ", tui::kDim},
                                   {text_bar(w.percent), c},
                                   {pad_left(w.value, 7), c, loud},
                                   {"   " + after, tui::kDim}};
        // Dernière mesure gardée (jeton expiré…) : « ! » ; le texte sur la
        // page de l'outil.
        if (first && !q.detail.empty()) runs.push_back({"  !", tui::kAmber, true});
        if (first && !tail.empty()) runs.push_back({tail, tui::kDim});
        rows.push_back(std::move(runs));
      }
    }
    MascotKind kind = mascot_kind(q.provider);
    lv_obj_t* m_obj;
    {
      PERF_SPAN("mascotte");
      auto m = std::make_unique<Mascot>(f, kind, kind == MascotKind::Copilot ? 2 : 3, 6);
      m->set_mood(mood_for(s, q.provider));
      m_obj = m->obj();
      mascots.push_back(std::move(m));
    }
    // Hauteur de la rangée : la mascotte (taille fixée par Mascot) ou les
    // lignes, la plus haute ; l'autre centrée.
    int mh = int(lv_obj_get_style_height(m_obj, LV_PART_MAIN));
    int lh = int(rows.size()) * tui::kLine;
    int h = std::max(mh, lh);
    lv_obj_set_pos(m_obj, 0, y + (h - mh) / 2);
    int ly = y + (h - lh) / 2;
    for (const auto& runs : rows) {
      lv_obj_set_pos(tui::line(f, runs, LV_SIZE_CONTENT), kMascotColumn, ly);
      ly += tui::kLine;
    }
    y += h;
  }
  int height = kFrameChrome + y;
  lv_obj_set_size(f, kWidth, height);
  return height;
}

// agent : une session listée, en y : qui travaille, qui attend (r : sa
// demande en attente), ou au repos depuis peu (en gris, rouge pour un échec).
lv_obj_t* agent(lv_obj_t* parent, int y, int width, const Session& x, const Request* r, Countdowns& countdowns) {
  bool waiting = x.state == "waiting";
  bool resting = !is_active(x);
  lv_obj_t* it = item(parent, y, width, waiting);
  int inner = width - 16;
  lv_color_t who = palette::provider_color(x.provider);
  bool counting = waiting && r && r->remaining_s >= 0;
  std::string right = waiting || resting ? (counting ? clock_text(r->remaining_s) : x.state_label) : x.duration;
  lv_color_t rest = x.state == "failed" ? tui::kRed : tui::kDim;
  lv_color_t glyph = waiting ? tui::kAmber : resting ? rest : who;
  lv_color_t title = waiting ? tui::kAmber : resting ? tui::kDim : tui::kText;
  lv_color_t side = waiting ? tui::kAmber : resting ? rest : tui::kDim;
  lv_obj_t* first = tui::line(it,
                              {{std::string(state_glyph(x.state)) + " ", glyph, waiting},
                               {session_title(x), title, waiting, true},
                               {"  " + right, side, waiting}},
                              inner);
  std::vector<tui::Run> sub{{"  " + join({x.label, x.project, x.model, x.context}), tui::kDim, false, true}};
  if (!x.via.empty()) sub.push_back({"  " + x.via, who});
  lv_obj_set_y(tui::line(it, sub, inner), tui::kLine);
  if (counting) {
    lv_obj_t* bar = thin_bar(it, inner, tui::kAmber);
    lv_obj_set_pos(bar, 0, 2 * tui::kLine + 1);
    countdowns.add(lv_obj_get_child(first, -1), bar, "  ", x);
  }
  return it;
}

lv_obj_t* notice(lv_obj_t* parent, int y, int width, const Notification& n) {
  lv_obj_t* it = item(parent, y, width, false);
  int inner = width - 16;
  tui::line(it,
            {{std::string(notice_glyph(n.kind)) + " " + n.title, tui::notice_color(n.kind), true, true},
             {"  " + n.since_text, tui::kDim}},
            inner);
  lv_obj_set_y(tui::line(it, {{"  " + (n.session.empty() ? n.label : n.session), tui::kDim, false, true}}, inner), tui::kLine);
  return it;
}

}  // namespace

void PageAll::build(lv_obj_t* parent, const Snapshot& s, const Opener& open) {
  targets_.set(open);
  int quotas_height;
  {
    PERF_SPAN("quotas");
    quotas_height = quotas(parent, s, mascots_);
  }
  PERF_SPAN("agents et notifications");
  int top = kLegendRoom + quotas_height + kGap + kLegendRoom;
  int height = int(lv_obj_get_style_height(parent, LV_PART_MAIN)) - top;
  int inner = height - kFrameChrome;

  // Agents en cours (qui attend d'abord : ordre du serveur), puis les sessions
  // au repos depuis peu (recent, serveur) ; les autres ne sont que comptées
  // dans la barre d'état.
  std::vector<const Session*> active;
  size_t running = 0;
  for (const auto& x : s.sessions) {
    if (is_listed(x)) active.push_back(&x);
    if (is_active(x)) ++running;
  }
  lv_obj_t* agents = tui::frame(parent, "agents en cours · " + std::to_string(running), 0, top);
  lv_obj_set_size(agents, kAgentsWidth, height);
  int agents_inner = kAgentsWidth - kFrameSides;
  if (active.empty()) below(agents, 0, agents_inner, "Aucun agent en cours.");
  size_t shown = fit(inner, active.size());
  for (size_t i = 0; i < shown; ++i) {
    int y = int(i) * (kItemHeight + kItemGap);
    targets_.attach(agent(agents, y, agents_inner, *active[i], request_for(s, active[i]->id), countdowns_), active[i]->id);
  }
  if (shown < active.size()) below(agents, int(shown) * (kItemHeight + kItemGap), agents_inner, "+" + std::to_string(active.size() - shown));

  // Notifications, la plus urgente d'abord (ordre du serveur).
  int64_t count = int64_t(s.notifications.size()) + s.notifications_more;
  int notices_width = kWidth - kAgentsWidth - kGap;
  lv_obj_t* notices = tui::frame(parent, "notifications · " + std::to_string(count), kAgentsWidth + kGap, top);
  lv_obj_set_size(notices, notices_width, height);
  int notices_inner = notices_width - kFrameSides;
  if (count == 0) below(notices, 0, notices_inner, "Rien à signaler.");
  size_t n = std::min(fit(inner, size_t(count)), s.notifications.size());
  for (size_t i = 0; i < n; ++i) {
    int y = int(i) * (kItemHeight + kItemGap);
    targets_.attach(notice(notices, y, notices_inner, s.notifications[i]), s.notifications[i].session_id, s.notifications[i].id);
  }
  if (int64_t(n) < count) below(notices, int(n) * (kItemHeight + kItemGap), notices_inner, "+" + std::to_string(count - int64_t(n)));
}

}  // namespace beacon::crowpanel
