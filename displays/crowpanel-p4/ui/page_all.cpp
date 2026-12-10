#include "page_all.h"

#include <algorithm>
#include <string>

#include "fonts/fonts.h"
#include "perf.h"
#include "tui.h"
#include "tui_text.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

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
constexpr int kOwlPixel = 2;                // hibou de 26 × 28 (boîte 32 × 34, « z » compris)
constexpr int kOwlColumn = 44;              // le hibou et une marge
constexpr int kItemHeight = 2 * tui::kLine + 6;  // deux lignes : zone tactile de 48 px
constexpr int kItemGap = 4;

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

// Piece : un morceau de la ligne des quotas, dans sa police (14 px, 14 px gras
// ou 24 px gras pour les valeurs) ; chasse fixe dans chaque police.
struct Piece {
  std::string text;
  const lv_font_t* font;
  lv_color_t color;
};

int advance(const lv_font_t* font) { return int(lv_font_get_glyph_width(font, '0', 0)); }

// quota_line : place les morceaux sur une rangée de width px, alignés sur la
// même ligne de base ; un morceau qui ne tient plus est remplacé par « … » et
// la suite est omise. Renvoie la rangée.
lv_obj_t* quota_line(lv_obj_t* parent, const std::vector<Piece>& pieces, int width) {
  int top = 0, height = 0;  // ligne de base depuis le haut ; hauteur de la rangée
  for (const auto& p : pieces) top = std::max(top, int(p.font->line_height - p.font->base_line));
  for (const auto& p : pieces) height = std::max(height, top + int(p.font->base_line));
  lv_obj_t* row = box(parent);
  lv_obj_set_size(row, width, height);
  int x = 0;
  for (const auto& p : pieces) {
    int w = int(tui::chars(p.text)) * advance(p.font);
    if (x + w > width) {
      lv_obj_t* cut = label(row, &beacon_mono_14, tui::kDim, "…");
      lv_obj_set_pos(cut, x, top - int(beacon_mono_14.line_height - beacon_mono_14.base_line));
      break;
    }
    lv_obj_t* l = label(row, p.font, p.color, p.text);
    lv_obj_set_pos(l, x, top - int(p.font->line_height - p.font->base_line));
    x += w;
  }
  return row;
}

// quotas : cadre des quotas, sur une ligne à droite du hibou d'Agent Beacon
// (D83) : chaque fournisseur, puis pour chaque fenêtre sa légende, une jauge
// de 10 cases et le pourcentage en 24 px gras — blanc au niveau normal, sinon
// la couleur du niveau (ambre, rouge, gris foncé périmé) ; « ! » si la
// dernière mesure est gardée, le titre du serveur pour un quota illisible.
// Remises à zéro et crédits sont sur la page de l'outil. Trop long : « … ».
// Renvoie la hauteur du cadre.
int quotas(lv_obj_t* parent, const Snapshot& s, std::unique_ptr<Owl>& owl) {
  lv_obj_t* f = tui::frame(parent, "quotas", 0, kLegendRoom);
  {
    PERF_SPAN("hibou");
    owl = std::make_unique<Owl>(f, OwlMood::Awake, kOwlPixel);
  }
  std::vector<Piece> pieces;
  for (const auto& q : s.quotas) {
    pieces.push_back({std::string(pieces.empty() ? "" : "   ") + q.name, &beacon_mono_14_bold, palette::provider_color(q.provider)});
    if (!q.title.empty() || q.windows.empty()) {
      pieces.push_back({" " + q.title, &beacon_mono_14, tui::kDim});
      continue;
    }
    for (const auto& w : q.windows) {
      bool normal = w.level == "normal";
      lv_color_t c = tui::level_color(w.level);
      pieces.push_back({"  " + w.caption + " ", &beacon_mono_14, tui::kDim});
      pieces.push_back({text_bar(w.percent, 10) + " ", &beacon_mono_14, c});
      pieces.push_back({w.value, &beacon_mono_24_bold, normal ? tui::kText : c});
    }
    if (!q.detail.empty()) pieces.push_back({" !", &beacon_mono_14_bold, tui::kAmber});
  }
  if (pieces.empty()) pieces.push_back({"Aucun quota mesuré.", &beacon_mono_14, tui::kDim});

  // Hauteur : le hibou ou la rangée, la plus haute ; la rangée centrée sur le
  // corps du hibou (sous la bande du « z », trois pixels du dessin).
  int oh = int(lv_obj_get_style_height(owl->obj(), LV_PART_MAIN));
  lv_obj_t* row = quota_line(f, pieces, kWidth - kFrameSides - kOwlColumn);
  int rh = int(lv_obj_get_style_height(row, LV_PART_MAIN));
  int body_mid = (3 + kOwlRows / 2) * kOwlPixel;
  int ry = std::max(0, body_mid - rh / 2);
  lv_obj_set_pos(owl->obj(), 0, 0);
  lv_obj_set_pos(row, kOwlColumn, ry);
  int height = kFrameChrome + std::max(oh, ry + rh);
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
    quotas_height = quotas(parent, s, owl_);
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
