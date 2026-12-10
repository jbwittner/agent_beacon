#include "page_agents.h"

#include <string>

#include "fonts/fonts.h"
#include "layout.h"
#include "ui/palette.h"

namespace beacon::round_s3 {

namespace {

// Lignes : sous les pastilles, jusqu'au bas du disque (sans anneau ici, le
// disque utile a un rayon de ~224 px : à ces hauteurs, 360 px y tiennent).
constexpr int kRowsY = -50;
constexpr int kRowStep = 40;
constexpr int kRowWidth = 360;
constexpr int kRowHeight = 34;
constexpr int kRowPad = 14;
constexpr int kDotSize = 10;
constexpr int kStateWidth = 96;
constexpr int kTitleWidth = kRowWidth - 2 * kRowPad - kDotSize - kStateWidth - 2 * 10;
constexpr size_t kMaxRows = 5;
constexpr int kFooterY = 150;

bool active(const Session& x) { return x.state == "running" || x.state == "waiting"; }

// row : une ligne vide (fond, pastille du fournisseur) ; titre et état
// viennent ensuite, dans cet ordre.
lv_obj_t* row(lv_obj_t* parent, size_t i, std::string_view provider, bool waiting) {
  lv_obj_t* r = box(parent);
  lv_obj_set_size(r, kRowWidth, kRowHeight);
  lv_obj_align(r, LV_ALIGN_CENTER, 0, kRowsY + int(i) * kRowStep);
  lv_obj_set_style_radius(r, kRowHeight / 2, 0);
  lv_obj_set_style_bg_opa(r, LV_OPA_COVER, 0);
  lv_obj_set_style_bg_color(r, waiting ? kWaitingRow : palette::kRow, 0);
  lv_obj_set_style_pad_hor(r, kRowPad, 0);
  lv_obj_set_flex_flow(r, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(r, LV_FLEX_ALIGN_START, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(r, 10, 0);
  dot(r, palette::provider_color(provider), kDotSize);
  return r;
}

// state : à droite de la ligne, une pastille verte (en cours) puis le texte ;
// renvoie l'étiquette (compte à rebours mis à jour sur place).
lv_obj_t* state(lv_obj_t* r, lv_color_t color, const std::string& text, bool running_dot = false) {
  lv_obj_t* s = box(r);
  lv_obj_set_size(s, kStateWidth, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(s, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(s, LV_FLEX_ALIGN_END, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(s, 8, 0);
  if (running_dot) dot(s, palette::kGreen, kStatusDotSize - 2);
  return label(s, &beacon_font_20, color, text);
}

}  // namespace

void PageAgents::build(lv_obj_t* parent, const Snapshot& s) {
  int64_t running = 0, waiting = 0;
  for (const auto& a : s.agents) {
    running += a.running;
    waiting += a.waiting;
  }
  centered(parent, &beacon_font_28, palette::kText, "Agents", kHeaderY);
  status_row(parent, running, waiting, s.paused);

  size_t shown = 0, hidden = 0, resting = 0;
  if (s.sessions.empty() && s.sessions_more == 0) {
    // Sans la rubrique sessions : les compteurs par fournisseur.
    for (const auto& a : s.agents) {
      if (a.count <= 0) continue;
      if (shown == kMaxRows) {
        ++hidden;
        continue;
      }
      lv_obj_t* r = row(parent, shown++, a.provider, a.waiting > 0);
      label(r, &beacon_font_20, palette::kText, a.name.empty() ? a.provider : a.name, kTitleWidth);
      lv_obj_t* l = a.running > 0 ? state(r, palette::kGreen, std::to_string(a.running), true) : nullptr;
      if (a.waiting > 0) {
        std::string text = LV_SYMBOL_BELL " " + std::to_string(a.waiting);
        if (l) label(lv_obj_get_parent(l), &beacon_font_20, palette::kAmber, text);
        else state(r, palette::kAmber, text);
      }
    }
  } else {
    for (const auto& x : s.sessions) {
      if (!active(x)) {
        ++resting;
        continue;
      }
      if (shown == kMaxRows) {
        ++hidden;
        continue;
      }
      bool wait = x.state == "waiting";
      lv_obj_t* r = row(parent, shown++, x.provider, wait);
      // Le titre seul (le projet ne tient pas) ; sans les détails de session,
      // l'outil et son origine.
      label(r, &beacon_font_20, palette::kText, !x.title.empty() ? x.title : !x.label.empty() ? x.label : x.id, kTitleWidth);
      if (!wait) {
        state(r, palette::kGreen, x.duration.empty() ? std::string("en cours") : x.duration, true);
        continue;
      }
      const Request* req = request_for(s, x.id);
      bool counting = req && req->remaining_s >= 0;
      std::string prefix = LV_SYMBOL_BELL " ";
      lv_obj_t* l = state(r, palette::kAmber, prefix + (counting ? clock_text(req->remaining_s) : "attend"));
      if (counting) countdowns_.add(l, nullptr, prefix, x);
    }
  }

  if (shown == 0) centered(parent, &beacon_font_20, palette::kMuted, "Aucun agent en cours", 20);
  // Bas : ce qui n'a pas de ligne. sessions_more : retirées par le serveur
  // pour tenir dans la taille (au repos d'abord, mais pas seulement).
  std::string footer = join({hidden ? "+" + std::to_string(hidden) + " en cours" : "",
                             resting ? "+" + std::to_string(resting) + " au repos" : "",
                             s.sessions_more ? "+" + std::to_string(s.sessions_more) + " autres" : ""});
  if (!footer.empty()) centered(parent, &beacon_font_16, palette::kMuted, footer, kFooterY, 300);
}

}  // namespace beacon::round_s3
