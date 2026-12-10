#include "page_tool.h"

#include <string>

#include "fonts/fonts.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

namespace {

constexpr int kInnerWidth = 956;
constexpr int kHeaderHeight = 142;  // barres et courbe 24 h
constexpr int kCardWidth = 310;
constexpr int kCardHeight = 150;
// Hauteur utile de la page : 488 px ; en-tête (142) + trait et écart (22) +
// deux rangées de cartes (2 × 150 + 13) = 477.
constexpr int kCardGap = 13;
constexpr size_t kMaxCards = 6;
constexpr int kNoteWidth = 130;  // avertissement à côté des barres, sur deux lignes

// history_chart : la courbe des 24 h sous la barre (rubrique quota_history),
// couleur du niveau ; rien sans point mesuré.
void history_chart(lv_obj_t* parent, const Window& w) {
  bool any = false;
  for (int64_t v : w.history) any = any || v >= 0;
  if (!any) return;
  lv_obj_t* chart = lv_chart_create(parent);
  lv_obj_remove_flag(chart, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_pos(chart, 0, 86);
  lv_obj_set_size(chart, LV_PCT(100), 36);
  lv_chart_set_type(chart, LV_CHART_TYPE_LINE);
  lv_chart_set_point_count(chart, uint32_t(w.history.size()));
  lv_chart_set_axis_range(chart, LV_CHART_AXIS_PRIMARY_Y, 0, 100);
  lv_chart_set_div_line_count(chart, 0, 0);
  lv_obj_set_style_bg_opa(chart, LV_OPA_TRANSP, 0);
  lv_obj_set_style_border_width(chart, 0, 0);
  lv_obj_set_style_pad_all(chart, 2, 0);
  lv_obj_set_style_line_width(chart, 2, LV_PART_ITEMS);
  // Petits points : une mesure isolée (cases vides autour) reste visible.
  lv_obj_set_style_size(chart, 4, 4, LV_PART_INDICATOR);
  lv_chart_series_t* ser = lv_chart_add_series(chart, palette::level_color(w.level), LV_CHART_AXIS_PRIMARY_Y);
  for (size_t i = 0; i < w.history.size(); ++i) {
    int64_t v = w.history[i];
    lv_chart_set_series_value_by_id(chart, ser, uint32_t(i), v < 0 ? LV_CHART_POINT_NONE : int32_t(v > 100 ? 100 : v));
  }
}

// window_block : une fenêtre de quota en barre : « légende   valeur », la
// barre dans la couleur du niveau, puis le compteur et le reset.
void window_block(lv_obj_t* parent, const Window& w) {
  lv_obj_t* b = box(parent);
  lv_obj_set_height(b, 124);
  lv_obj_set_flex_grow(b, 1);
  lv_obj_t* caption = label(b, &beacon_font_20, palette::kText, w.caption, 220);
  lv_obj_set_pos(caption, 0, 4);
  lv_obj_t* value = label(b, &beacon_font_28, palette::level_color(w.level), w.value);
  lv_obj_align(value, LV_ALIGN_TOP_RIGHT, 0, 0);
  lv_obj_t* bar = lv_bar_create(b);
  lv_obj_set_size(bar, LV_PCT(100), 14);
  lv_obj_set_pos(bar, 0, 38);
  lv_bar_set_range(bar, 0, 100);
  lv_bar_set_value(bar, int32_t(w.percent < 0 ? 0 : w.percent > 100 ? 100 : w.percent), LV_ANIM_OFF);
  lv_obj_set_style_bg_color(bar, lv_color_hex(0x2A3242), 0);
  lv_obj_set_style_bg_color(bar, palette::level_color(w.level), LV_PART_INDICATOR);
  lv_obj_t* reset = label(b, &beacon_font_16, palette::kMuted, join({w.count, w.reset}));
  lv_obj_set_pos(reset, 0, 60);
  history_chart(b, w);
}

// card : une carte de session ; r : sa demande en attente (compte à rebours).
lv_obj_t* card(lv_obj_t* parent, const Session& x, const Request* r, Countdowns& countdowns) {
  lv_obj_t* c = box(parent);
  lv_obj_set_size(c, kCardWidth, kCardHeight);
  lv_obj_set_style_radius(c, 10, 0);
  lv_obj_set_style_bg_opa(c, LV_OPA_COVER, 0);
  lv_obj_set_style_pad_all(c, 14, 0);
  bool waiting = x.state == "waiting";
  lv_obj_set_style_bg_color(c, waiting ? lv_color_hex(0x2A2212) : palette::kRow, 0);
  if (waiting) {
    lv_obj_set_style_outline_width(c, 2, 0);
    lv_obj_set_style_outline_color(c, palette::kAmber, 0);
  }
  if (x.state == "done" || x.state == "failed") lv_obj_set_style_opa(c, LV_OPA_60, 0);
  lv_obj_set_flex_flow(c, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_style_pad_row(c, 5, 0);

  int w = kCardWidth - 28;
  std::string state = x.state_label;
  if (waiting) state = std::string(LV_SYMBOL_BELL " ") + state;
  if (x.state == "running") state = "• " + state;
  bool counting = waiting && r && r->remaining_s >= 0;
  std::string prefix = state + " · ";
  lv_obj_t* state_label = label(c, &beacon_font_16, state_color(x.state), counting ? prefix + clock_text(r->remaining_s) : state, w);
  label(c, &beacon_font_20, palette::kText, session_title(x), w);
  label(c, &beacon_font_16, palette::kMuted, join({x.project, x.branch}), w);
  label(c, &beacon_font_16, palette::kMuted, join({x.label, x.model, x.context, x.via}), w);
  label(c, &beacon_font_16, palette::kMuted, x.duration, w);
  if (counting) {
    lv_obj_t* bar = thin_bar(c, w, palette::kAmber);
    lv_obj_add_flag(bar, LV_OBJ_FLAG_IGNORE_LAYOUT);
    lv_obj_align(bar, LV_ALIGN_BOTTOM_LEFT, 0, 9);  // dans la marge du bas, sous la durée
    countdowns.add(state_label, bar, prefix, x);
  }
  return c;
}

}  // namespace

void PageTool::build(lv_obj_t* parent, const Snapshot& s, const Tool& tool, const Opener& open) {
  targets_.set(open);
  lv_obj_t* head = box(parent);
  lv_obj_set_size(head, kInnerWidth, kHeaderHeight);
  lv_obj_set_flex_flow(head, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(head, LV_FLEX_ALIGN_START, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(head, 26, 0);

  if (tool.providers.empty()) label(head, &beacon_font_20, palette::kMuted, "Aucun quota pour cet outil.");
  for (size_t i = 0; i < tool.providers.size(); ++i) {
    const std::string& p = tool.providers[i];
    MascotKind kind = mascot_kind(p);
    bool big = i == 0;  // la première mascotte en grand, les suivantes en petit
    int pw = kind == MascotKind::Copilot ? (big ? 4 : 2) : (big ? 5 : 3);
    auto m = std::make_unique<Mascot>(head, kind, pw, big ? 10 : 6);
    m->set_mood(mood_for(s, p));
    mascots_.push_back(std::move(m));
    const Quota* q = quota_for(s, p);
    if (!q) {
      const Agent* a = agent_for(s, p);
      label(head, &beacon_font_20, palette::kMuted, (a && !a->name.empty() ? a->name : p) + " : pas de quota suivi");
      continue;
    }
    if (!q->title.empty() || q->windows.empty()) {
      label(head, &beacon_font_20, palette::kMuted, join({q->name, q->title, q->detail}), 300);
      continue;
    }
    for (const auto& w : q->windows) window_block(head, w);
    if (!q->detail.empty()) {
      // Dernière mesure gardée (jeton expiré) : l'avertissement après les barres.
      // Deux lignes : coupé au « · » plutôt qu'au hasard du retour à la ligne.
      std::string text = q->detail;
      if (size_t at = text.find(" · "); at != std::string::npos) text.replace(at, 4, "\n");  // « · » : 2 octets
      lv_obj_t* note = label(head, &beacon_font_16, palette::kAmber, std::string(LV_SYMBOL_WARNING " ") + text);
      lv_obj_set_width(note, kNoteWidth);
      lv_label_set_long_mode(note, LV_LABEL_LONG_WRAP);
    }
  }

  lv_obj_t* line = box(parent);
  lv_obj_set_size(line, kInnerWidth, 1);
  lv_obj_set_pos(line, 0, kHeaderHeight + 8);
  lv_obj_set_style_bg_opa(line, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(line, lv_color_hex(0x2A3242), 0);

  lv_obj_t* grid = box(parent);
  lv_obj_set_pos(grid, 0, kHeaderHeight + 22);
  lv_obj_set_size(grid, kInnerWidth, 2 * kCardHeight + kCardGap);
  lv_obj_set_flex_flow(grid, LV_FLEX_FLOW_ROW_WRAP);
  lv_obj_set_style_pad_column(grid, kCardGap, 0);
  lv_obj_set_style_pad_row(grid, kCardGap, 0);
  size_t shown = 0, total = 0;
  for (const auto& x : s.sessions) {
    if (x.tool != tool.tool) continue;
    ++total;
    if (shown < kMaxCards) {
      targets_.attach(card(grid, x, request_for(s, x.id), countdowns_), x.id);
      ++shown;
    }
  }
  if (total == 0) label(grid, &beacon_font_20, palette::kMuted, "Aucune session de " + tool.name + ".");
  if (total > shown) {
    lv_obj_t* more = label(parent, &beacon_font_20, palette::kMuted, "+" + std::to_string(total - shown));
    lv_obj_align(more, LV_ALIGN_BOTTOM_RIGHT, 0, 0);
  }
}

}  // namespace beacon::crowpanel
