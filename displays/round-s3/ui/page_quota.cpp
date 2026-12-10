#include "page_quota.h"

#include <string>

#include "fonts/fonts.h"
#include "layout.h"
#include "ui/palette.h"
#include "ui/widgets.h"

namespace beacon::round_s3 {

namespace {

// Deux fenêtres (Claude) : la première en grand, la seconde dessous.
constexpr int kValueY = -46;
constexpr int kCaptionY = -6;
constexpr int kResetY = 20;
constexpr int kValue2Y = 58;
constexpr int kCaption2Y = 88;
constexpr int kReset2Y = 114;
// Une fenêtre (Copilot) : plus de place, sans anneau intérieur.
constexpr int kMonthValueY = -40;
constexpr int kMonthCaptionY = 0;
constexpr int kMonthCountY = 40;
constexpr int kMonthResetY = 78;
// Bas : minuteur, puis bandeau des données de test.
constexpr int kRefreshY = 144;
constexpr int kTestY = 170;
constexpr int kTextWidth = 300;   // valeurs, légendes, resets (« … » au-delà)
constexpr int kRefreshWidth = 230;  // le disque se resserre en bas
constexpr int kAgeWidth = 170;      // à kTestY, entre les anneaux

// Mascottes : Claude 4 × 8 px par pixel du dessin (64 × 40), Copilot 3 px
// (66 × 54), comme l'ancien rond.
constexpr int kClaudePixelWidth = 4;
constexpr int kClaudePixelHeight = 8;
constexpr int kCopilotPixel = 3;

// ring : un anneau, départ en haut, sens horaire ; longueur = arc de la
// fenêtre, couleur de son niveau ; sans fenêtre, le fond seul.
void ring(lv_obj_t* parent, int size, int width, const Window* w) {
  lv_obj_t* arc = lv_arc_create(parent);
  lv_obj_set_size(arc, size, size);
  lv_obj_center(arc);
  lv_arc_set_rotation(arc, 270);
  lv_arc_set_bg_angles(arc, 0, 360);
  lv_arc_set_range(arc, 0, 100);
  int64_t v = w ? w->arc : 0;
  lv_arc_set_value(arc, int32_t(v < 0 ? 0 : v > 100 ? 100 : v));
  lv_obj_remove_style(arc, nullptr, LV_PART_KNOB);
  lv_obj_remove_flag(arc, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_style_arc_width(arc, width, LV_PART_MAIN);
  lv_obj_set_style_arc_width(arc, width, LV_PART_INDICATOR);
  lv_obj_set_style_arc_color(arc, kTrack, LV_PART_MAIN);
  lv_obj_set_style_arc_color(arc, w ? palette::level_color(w->level) : kTrack, LV_PART_INDICATOR);
  if (!w || v <= 0) lv_obj_set_style_arc_opa(arc, LV_OPA_TRANSP, LV_PART_INDICATOR);  // pas de point à 0 %
}

// caption : « Session 5 h · utilisé », dans la couleur du niveau (comme son
// anneau) ; la valeur est la part utilisée, jamais ce qui reste.
std::string caption(const Window& w) { return join({w.caption, "utilisé"}); }

}  // namespace

void PageQuota::build(lv_obj_t* parent, const Snapshot& s, const Quota& q) {
  bool readable = q.title.empty() && !q.windows.empty();
  const Window* w1 = readable ? &q.windows[0] : nullptr;
  const Window* w2 = readable && q.windows.size() > 1 ? &q.windows[1] : nullptr;
  ring(parent, kOuterRingSize, kOuterRingWidth, w1);
  bool two = !readable || w2;  // illisible : les deux fonds, comme Claude
  if (two) ring(parent, kInnerRingSize, kInnerRingWidth, w2);

  // En-tête : mascotte et nom ; dessous, les agents de ce fournisseur.
  lv_obj_t* head = box(parent);
  lv_obj_set_size(head, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(head, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(head, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(head, 14, 0);
  lv_obj_align(head, LV_ALIGN_CENTER, 0, kHeaderY);
  MascotKind kind = mascot_kind(q.provider);
  int pw = kind == MascotKind::Copilot ? kCopilotPixel : kClaudePixelWidth;
  mascot_ = std::make_unique<Mascot>(head, kind, pw, kind == MascotKind::Copilot ? kCopilotPixel : kClaudePixelHeight);
  mascot_->set_mood(mood_for(s, q.provider));
  label(head, &beacon_font_28, palette::kText, q.name.empty() ? q.provider : q.name);
  const Agent* a = agent_for(s, q.provider);
  status_row(parent, a ? a->running : 0, a ? a->waiting : 0, s.paused);

  if (!readable) {
    lv_obj_t* col = box(parent);
    lv_obj_set_size(col, kTextWidth, LV_SIZE_CONTENT);
    lv_obj_set_flex_flow(col, LV_FLEX_FLOW_COLUMN);
    lv_obj_set_flex_align(col, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
    lv_obj_set_style_pad_row(col, 14, 0);
    lv_obj_align(col, LV_ALIGN_CENTER, 0, 24);
    auto wrapped = [col](const lv_font_t* font, lv_color_t color, const std::string& text) {
      lv_obj_t* l = label(col, font, color, text);
      lv_obj_set_width(l, kTextWidth);
      lv_label_set_long_mode(l, LV_LABEL_LONG_WRAP);
      lv_obj_set_style_text_align(l, LV_TEXT_ALIGN_CENTER, 0);
    };
    wrapped(&beacon_font_28, palette::kText, q.title.empty() ? "Aucune fenêtre" : q.title);
    if (!q.detail.empty()) wrapped(&beacon_font_20, palette::kMuted, q.detail);
  } else if (w2) {
    centered(parent, &lv_font_montserrat_48, palette::kText, w1->value, kValueY);
    centered(parent, &beacon_font_20, palette::level_color(w1->level), caption(*w1), kCaptionY, kTextWidth);
    centered(parent, &beacon_font_20, palette::kMuted, join({w1->count, w1->reset}), kResetY, kTextWidth);
    centered(parent, &beacon_font_28, palette::kText, w2->value, kValue2Y);
    centered(parent, &beacon_font_20, palette::level_color(w2->level), caption(*w2), kCaption2Y, kTextWidth);
    centered(parent, &beacon_font_20, palette::kMuted, join({w2->count, w2->reset}), kReset2Y, kTextWidth);
  } else {
    centered(parent, &lv_font_montserrat_48, palette::kText, w1->value, kMonthValueY);
    centered(parent, &beacon_font_20, palette::level_color(w1->level), caption(*w1), kMonthCaptionY, kTextWidth);
    if (!w1->count.empty()) centered(parent, &beacon_font_28, palette::kText, w1->count, kMonthCountY, kTextWidth);
    centered(parent, &beacon_font_20, palette::kMuted, w1->reset, kMonthResetY, kTextWidth);
  }

  if (readable && !q.detail.empty()) {
    // Dernière mesure gardée (jeton expiré) : l'avertissement à la place du
    // minuteur, l'âge de la mesure dessous.
    centered(parent, &beacon_font_16, palette::kAmber, q.detail, kRefreshY, kRefreshWidth);
    if (!q.refresh.empty()) centered(parent, &beacon_font_16, palette::kMuted, q.refresh, kTestY, kAgeWidth);
  } else if (!q.refresh.empty()) {
    centered(parent, &beacon_font_16, palette::kMuted, q.refresh, kRefreshY, kRefreshWidth);
  }
  if (q.test) {
    // Données de test : bandeau neutre, pour ne pas ressembler aux niveaux.
    lv_obj_t* t = label(parent, &beacon_font_16, palette::kBackground, "données de test");
    lv_obj_set_style_bg_color(t, palette::kMuted, 0);
    lv_obj_set_style_bg_opa(t, LV_OPA_COVER, 0);
    lv_obj_set_style_radius(t, LV_RADIUS_CIRCLE, 0);
    lv_obj_set_style_pad_hor(t, 12, 0);
    lv_obj_set_style_pad_ver(t, 2, 0);
    lv_obj_align(t, LV_ALIGN_CENTER, 0, q.refresh.empty() ? kRefreshY : kTestY);
  }
}

}  // namespace beacon::round_s3
