#include "page_all.h"

#include <algorithm>
#include <string>

#include "fonts/fonts.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::crowpanel {

namespace {

constexpr int kInnerWidth = 956;    // largeur utile du panneau (988 - 2 × 16)
constexpr int kAgentsWidth = 540;   // colonne des agents
constexpr int kNoticesWidth = 400;  // colonne des notifications
constexpr size_t kMaxAgents = 6;
constexpr size_t kMaxNotices = 4;
// Hauteurs : les colonnes font 416 px ; en-tête (21) + éléments + « +N » (21)
// + écarts doivent y tenir : 21 + 6 × 54 + 21 + 7 × 6 = 408 pour les agents,
// 21 + 4 × 80 + 21 + 5 × 6 = 392 pour les notifications.
constexpr int kRowHeight = 54;
constexpr int kNoticeHeight = 80;
constexpr int kGap = 6;

lv_color_t notice_color(const std::string& kind) {
  if (kind == "permission") return palette::kAmber;
  if (kind == "question") return palette::kBlue;
  if (kind == "failed") return palette::kRed;
  if (kind == "done") return palette::kGreen;
  return palette::kMuted;
}

// state_text : ce qui s'affiche à droite d'une ligne d'agent.
std::string state_text(const Session& x) {
  if (x.state == "waiting") return std::string(LV_SYMBOL_BELL " ") + x.state_label;
  if (x.state == "running") return "• " + (x.duration.empty() ? x.state_label : x.duration);
  return x.state_label;
}

// agent_row : une ligne d'agent ; r : sa demande en attente (compte à rebours).
lv_obj_t* agent_row(lv_obj_t* parent, const Session& x, const Request* r, Countdowns& countdowns) {
  lv_obj_t* row = box(parent);
  lv_obj_set_size(row, kAgentsWidth, kRowHeight);
  lv_obj_set_style_radius(row, 8, 0);
  lv_obj_set_style_bg_opa(row, LV_OPA_COVER, 0);
  bool waiting = x.state == "waiting";
  lv_obj_set_style_bg_color(row, waiting ? lv_color_hex(0x2A2212) : palette::kRow, 0);
  if (waiting) {
    lv_obj_set_style_outline_width(row, 2, 0);
    lv_obj_set_style_outline_color(row, palette::kAmber, 0);
  }
  bool resting = x.state == "done" || x.state == "failed";
  if (resting) lv_obj_set_style_opa(row, LV_OPA_60, 0);

  lv_obj_t* dot = box(row);
  lv_obj_set_size(dot, 12, 12);
  lv_obj_set_pos(dot, 12, 21);
  lv_obj_set_style_radius(dot, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_bg_opa(dot, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(dot, palette::provider_color(x.provider), 0);

  // L'état entier à droite (au plus 200 px), le titre et sa sous-ligne
  // prennent le reste.
  std::string prefix = std::string(LV_SYMBOL_BELL " ");
  bool counting = waiting && r && r->remaining_s >= 0;
  lv_obj_t* state = label(row, &beacon_font_16, state_color(x.state), counting ? prefix + clock_text(r->remaining_s) : state_text(x));
  lv_obj_update_layout(state);
  if (lv_obj_get_width(state) > 200) {
    lv_obj_set_size(state, 200, lv_font_get_line_height(&beacon_font_16));
    lv_label_set_long_mode(state, LV_LABEL_LONG_DOT);
  }
  lv_obj_align(state, LV_ALIGN_RIGHT_MID, -12, 0);
  lv_obj_update_layout(state);
  int text_width = kAgentsWidth - 34 - 12 - 12 - int(lv_obj_get_width(state));
  lv_obj_t* title = label(row, &beacon_font_20, palette::kText, session_title(x), text_width);
  lv_obj_set_pos(title, 34, 5);
  lv_obj_t* sub = label(row, &beacon_font_16, palette::kMuted, join({x.label, x.project, x.model, x.via}), text_width);
  lv_obj_set_pos(sub, 34, 30);
  if (counting) {
    lv_obj_t* bar = thin_bar(row, kAgentsWidth - 24, palette::kAmber);
    lv_obj_set_pos(bar, 12, kRowHeight - 4);  // sous la sous-ligne (qui finit vers 49 px)
    countdowns.add(state, bar, prefix, x);
  }
  return row;
}

lv_obj_t* notice_item(lv_obj_t* parent, const Notification& n) {
  lv_obj_t* item = box(parent);
  lv_obj_set_size(item, kNoticesWidth, kNoticeHeight);
  lv_obj_set_style_radius(item, 8, 0);
  lv_obj_set_style_bg_opa(item, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(item, palette::kRow, 0);
  lv_obj_set_style_border_side(item, LV_BORDER_SIDE_LEFT, 0);
  lv_obj_set_style_border_width(item, 5, 0);
  lv_obj_set_style_border_color(item, notice_color(n.kind), 0);

  // « depuis 3 min » entier à droite, le titre prend le reste.
  lv_obj_t* since = label(item, &beacon_font_16, palette::kMuted, n.since_text);
  lv_obj_align(since, LV_ALIGN_TOP_RIGHT, -12, 9);
  lv_obj_update_layout(since);
  int title_width = kNoticesWidth - 16 - 12 - 10 - int(lv_obj_get_width(since));
  lv_obj_t* title = label(item, &beacon_font_20, palette::kText, n.title, title_width);
  lv_obj_set_pos(title, 16, 6);
  lv_obj_t* session = label(item, &beacon_font_16, palette::kMuted, n.session, kNoticesWidth - 32);
  lv_obj_set_pos(session, 16, 32);
  lv_obj_t* who = label(item, &beacon_font_16, palette::kMuted, n.label, kNoticesWidth - 32);
  lv_obj_set_pos(who, 16, 54);
  return item;
}

}  // namespace

void PageAll::build(lv_obj_t* parent, const Snapshot& s, const Opener& open) {
  targets_.set(open);
  // Quotas : mascotte puis chaque fenêtre « légende valeur », la valeur
  // dans la couleur de son niveau ; le titre remplace les valeurs illisibles ;
  // un avertissement sans titre (dernière mesure gardée) ajoute un signe.
  lv_obj_t* strip = box(parent);
  lv_obj_set_size(strip, kInnerWidth, 52);
  lv_obj_set_flex_flow(strip, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(strip, LV_FLEX_ALIGN_START, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(strip, 12, 0);
  for (const auto& q : s.quotas) {
    MascotKind kind = mascot_kind(q.provider);
    auto m = std::make_unique<Mascot>(strip, kind, kind == MascotKind::Copilot ? 2 : 3, 6);
    m->set_mood(mood_for(s, q.provider));
    mascots_.push_back(std::move(m));
    if (!q.title.empty() || q.windows.empty()) {
      label(strip, &beacon_font_20, palette::kMuted, q.title.empty() ? q.name : q.title);
    }
    for (const auto& w : q.windows) {
      label(strip, &beacon_font_16, palette::kMuted, w.caption);
      label(strip, &beacon_font_24, palette::level_color(w.level), w.value);
    }
    // Dernière mesure gardée (jeton expiré) : un signe ici, le texte sur la
    // page de l'outil.
    if (q.title.empty() && !q.detail.empty() && !q.windows.empty()) label(strip, &beacon_font_20, palette::kAmber, LV_SYMBOL_WARNING);
    lv_obj_t* gap = box(strip);
    lv_obj_set_size(gap, 18, 1);
  }

  lv_obj_t* line = box(parent);
  lv_obj_set_size(line, kInnerWidth, 1);
  lv_obj_set_pos(line, 0, 60);
  lv_obj_set_style_bg_opa(line, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(line, lv_color_hex(0x2A3242), 0);

  // Agents.
  lv_obj_t* agents = box(parent);
  lv_obj_set_pos(agents, 0, 72);
  lv_obj_set_size(agents, kAgentsWidth, 416);
  lv_obj_set_flex_flow(agents, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_style_pad_row(agents, kGap, 0);
  int64_t total = int64_t(s.sessions.size()) + s.sessions_more;
  label(agents, &beacon_font_16, palette::kMuted, "Agents · " + std::to_string(total));
  if (s.sessions.empty()) label(agents, &beacon_font_20, palette::kMuted, "Aucune session suivie.");
  for (size_t i = 0; i < s.sessions.size() && i < kMaxAgents; ++i) targets_.attach(agent_row(agents, s.sessions[i], request_for(s, s.sessions[i].id), countdowns_), s.sessions[i].id);
  int64_t hidden = total - int64_t(std::min(s.sessions.size(), kMaxAgents));
  if (hidden > 0) label(agents, &beacon_font_16, palette::kMuted, "+" + std::to_string(hidden));

  // Notifications.
  lv_obj_t* notices = box(parent);
  lv_obj_set_pos(notices, kInnerWidth - kNoticesWidth, 72);
  lv_obj_set_size(notices, kNoticesWidth, 416);
  lv_obj_set_flex_flow(notices, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_style_pad_row(notices, kGap, 0);
  int64_t count = int64_t(s.notifications.size()) + s.notifications_more;
  std::string head = "Notifications · " + std::to_string(count);
  label(notices, &beacon_font_16, palette::kMuted, head);
  if (s.notifications.empty()) label(notices, &beacon_font_20, palette::kMuted, "Rien à signaler.");
  for (size_t i = 0; i < s.notifications.size() && i < kMaxNotices; ++i) targets_.attach(notice_item(notices, s.notifications[i]), s.notifications[i].session_id, s.notifications[i].id);
  int64_t more = count - int64_t(std::min(s.notifications.size(), kMaxNotices));
  if (more > 0) label(notices, &beacon_font_16, palette::kMuted, "+" + std::to_string(more));
}

}  // namespace beacon::crowpanel
