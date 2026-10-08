#include "ui/screen.h"

#include <string.h>
#include "ui/fonts/fonts.h"
#include "ui/theme.h"

namespace beacon {

namespace {

// --- Mise en page ------------------------------------------------------------
// Ordonnées du centre de chaque élément, par rapport au centre de l'écran.
// Vérifier tout changement dans le simulateur (./dev.sh shots) : le texte doit
// rester dans le disque libre au centre des arcs.
constexpr int kHeaderY = -122;
constexpr int kFiveHourValueY = -62;
constexpr int kFiveHourCaptionY = -20;
constexpr int kFiveHourResetY = 6;
constexpr int kSevenDayValueY = 50;
constexpr int kSevenDayCaptionY = 82;
constexpr int kSevenDayResetY = 108;
constexpr int kRefreshY = 140;    // minuteur de la prochaine mesure, âge
constexpr int kTestBadgeY = 146;          // seul en bas d'écran
constexpr int kTestBadgeBelowRefreshY = 170;  // sous le minuteur : le disque y fait ~185 px de large
constexpr int kStatusY = 20;           // centre du bloc titre + détail
constexpr int kStatusTextWidth = 300;  // le titre passe à la ligne au-delà
constexpr int kStatusGap = 16;

// Mascotte de l'en-tête : un pixel du dessin = 4 × 8 px (64 × 40 au total).
constexpr uint8_t kMascotPixelWidth = 4;
constexpr uint8_t kMascotPixelHeight = 8;

// --- Construction --------------------------------------------------------------

// Conteneur plein écran, transparent et sans interaction : sert à grouper des
// objets pour les montrer ou les cacher d'un coup.
lv_obj_t *make_layer(lv_obj_t *parent) {
  lv_obj_t *layer = lv_obj_create(parent);
  lv_obj_remove_style_all(layer);
  lv_obj_set_size(layer, theme::kScreenSize, theme::kScreenSize);
  lv_obj_center(layer);
  lv_obj_clear_flag(layer, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  return layer;
}

lv_obj_t *make_label(lv_obj_t *parent, const lv_font_t *font, uint32_t color, int y) {
  lv_obj_t *label = lv_label_create(parent);
  lv_obj_set_style_text_font(label, font, 0);
  lv_obj_set_style_text_color(label, lv_color_hex(color), 0);
  lv_obj_set_style_text_align(label, LV_TEXT_ALIGN_CENTER, 0);
  lv_label_set_text(label, "");
  lv_obj_align(label, LV_ALIGN_CENTER, 0, y);
  return label;
}

lv_obj_t *make_arc(lv_obj_t *parent, int size, int width, uint32_t color) {
  lv_obj_t *arc = lv_arc_create(parent);
  lv_obj_set_size(arc, size, size);
  lv_obj_center(arc);
  lv_arc_set_rotation(arc, 270);  // départ en haut, sens horaire
  lv_arc_set_bg_angles(arc, 0, 360);
  lv_arc_set_range(arc, 0, 100);
  lv_arc_set_value(arc, 0);
  lv_obj_remove_style(arc, NULL, LV_PART_KNOB);
  lv_obj_clear_flag(arc, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_style_arc_width(arc, width, LV_PART_MAIN);
  lv_obj_set_style_arc_width(arc, width, LV_PART_INDICATOR);
  lv_obj_set_style_arc_color(arc, lv_color_hex(theme::kTrack), LV_PART_MAIN);
  lv_obj_set_style_arc_color(arc, lv_color_hex(color), LV_PART_INDICATOR);
  return arc;
}

// --- Mises à jour sans redessin inutile ----------------------------------------
// Chaque setter LVGL invalide l'objet, même si la valeur ne change pas. Avec
// full_refresh, cela redessinerait tout l'écran : on compare d'abord.

void set_text(lv_obj_t *label, const char *text) {
  if (strcmp(lv_label_get_text(label), text) != 0) lv_label_set_text(label, text);
}

void set_text_color(lv_obj_t *obj, uint32_t rgb) {
  lv_color_t color = lv_color_hex(rgb);
  if (lv_obj_get_style_text_color(obj, 0).full != color.full) {
    lv_obj_set_style_text_color(obj, color, 0);
  }
}

void set_arc_color(lv_obj_t *arc, uint32_t rgb) {
  lv_color_t color = lv_color_hex(rgb);
  if (lv_obj_get_style_arc_color(arc, LV_PART_INDICATOR).full != color.full) {
    lv_obj_set_style_arc_color(arc, color, LV_PART_INDICATOR);
  }
}

void set_visible(lv_obj_t *obj, bool visible) {
  if (visible == lv_obj_has_flag(obj, LV_OBJ_FLAG_HIDDEN)) {
    if (visible) {
      lv_obj_clear_flag(obj, LV_OBJ_FLAG_HIDDEN);
    } else {
      lv_obj_add_flag(obj, LV_OBJ_FLAG_HIDDEN);
    }
  }
}

}  // namespace

void BeaconScreen::build(lv_obj_t *screen) {
  lv_obj_clean(screen);  // retire le label de démo créé par Lvgl_Init
  lv_obj_set_style_bg_color(screen, lv_color_hex(theme::kBackground), 0);
  lv_obj_set_style_bg_opa(screen, LV_OPA_COVER, 0);
  lv_obj_clear_flag(screen, LV_OBJ_FLAG_SCROLLABLE);

  // Les arcs sont communs aux deux vues : grisés et vides hors des quotas.
  fiveHour_.color = theme::kFiveHour;
  fiveHour_.arc = make_arc(screen, theme::kFiveHourArcSize, theme::kFiveHourArcWidth, theme::kFiveHour);
  sevenDay_.color = theme::kSevenDay;
  sevenDay_.arc = make_arc(screen, theme::kSevenDayArcSize, theme::kSevenDayArcWidth, theme::kSevenDay);

  // En-tête commun : mascotte, suivie du nom du fournisseur en vue quotas.
  // La rangée flex recentre la mascotte seule quand le nom est caché.
  header_ = lv_obj_create(screen);
  lv_obj_remove_style_all(header_);
  lv_obj_set_size(header_, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(header_, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(header_, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(header_, 14, 0);
  lv_obj_clear_flag(header_, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_flag(header_, LV_OBJ_FLAG_OVERFLOW_VISIBLE);
  lv_obj_align(header_, LV_ALIGN_CENTER, 0, kHeaderY);
  mascot_.create(header_, kMascotPixelWidth, kMascotPixelHeight);
  providerName_ = lv_label_create(header_);
  lv_obj_set_style_text_font(providerName_, &beacon_font_28, 0);
  lv_obj_set_style_text_color(providerName_, lv_color_hex(theme::kText), 0);
  lv_label_set_text(providerName_, "");

  build_quota_view(screen);
  build_status_view(screen);
}

void BeaconScreen::build_quota_view(lv_obj_t *parent) {
  quotaView_ = make_layer(parent);

  fiveHour_.value = make_label(quotaView_, &beacon_font_48, theme::kText, kFiveHourValueY);
  fiveHour_.caption = make_label(quotaView_, &beacon_font_20, theme::kFiveHour, kFiveHourCaptionY);
  fiveHour_.reset = make_label(quotaView_, &beacon_font_20, theme::kMuted, kFiveHourResetY);

  sevenDay_.value = make_label(quotaView_, &beacon_font_28, theme::kText, kSevenDayValueY);
  sevenDay_.caption = make_label(quotaView_, &beacon_font_20, theme::kSevenDay, kSevenDayCaptionY);
  sevenDay_.reset = make_label(quotaView_, &beacon_font_20, theme::kMuted, kSevenDayResetY);

  refresh_ = make_label(quotaView_, &beacon_font_20, theme::kMuted, kRefreshY);

  testBadge_ = make_label(quotaView_, &beacon_font_20, theme::kTestBadgeText, kTestBadgeY);
  lv_label_set_text(testBadge_, "données de test");
  lv_obj_set_style_bg_color(testBadge_, lv_color_hex(theme::kTestBadge), 0);
  lv_obj_set_style_bg_opa(testBadge_, LV_OPA_COVER, 0);
  lv_obj_set_style_radius(testBadge_, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_pad_hor(testBadge_, 12, 0);
  lv_obj_set_style_pad_ver(testBadge_, 3, 0);
}

void BeaconScreen::build_status_view(lv_obj_t *parent) {
  statusView_ = make_layer(parent);

  // Colonne centrée : reste équilibrée quand le titre passe sur deux lignes.
  lv_obj_t *column = lv_obj_create(statusView_);
  lv_obj_remove_style_all(column);
  lv_obj_set_size(column, kStatusTextWidth, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(column, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(column, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_row(column, kStatusGap, 0);
  lv_obj_clear_flag(column, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_align(column, LV_ALIGN_CENTER, 0, kStatusY);

  statusTitle_ = make_label(column, &beacon_font_28, theme::kText, 0);
  lv_label_set_long_mode(statusTitle_, LV_LABEL_LONG_WRAP);
  lv_obj_set_width(statusTitle_, kStatusTextWidth);
  statusDetail_ = make_label(column, &beacon_font_20, theme::kMuted, 0);
}

// --- Rendu -------------------------------------------------------------------------

void BeaconScreen::render(const ScreenView &view) {
  const bool quotas = view.screen == Screen::Quotas;
  set_visible(quotaView_, quotas);
  set_visible(statusView_, !quotas);
  set_visible(providerName_, quotas);
  mascot_.set_active(view.mascotActive);

  if (quotas) {
    set_text(providerName_, view.providerName);
    render_window(fiveHour_, view.fiveHour);
    render_window(sevenDay_, view.sevenDay);
    set_visible(testBadge_, view.testBadge);
    set_text(refresh_, view.refresh);
    // Le bandeau descend sous la ligne du bas quand elle est affichée.
    const bool belowRefresh = view.refresh[0] != '\0';
    if (belowRefresh != testBadgeLowered_) {
      lv_obj_align(testBadge_, LV_ALIGN_CENTER, 0, belowRefresh ? kTestBadgeBelowRefreshY : kTestBadgeY);
      testBadgeLowered_ = belowRefresh;
    }
  } else {
    set_text(statusTitle_, view.statusTitle);
    set_text(statusDetail_, view.statusDetail);
    // Arcs vides et gris : aucune valeur n'est affichée hors de la vue quotas.
    render_window(fiveHour_, WindowView());
    render_window(sevenDay_, WindowView());
  }
}

// Couleur du cercle d'une fenêtre. Seul le cercle change avec les seuils :
// la légende garde la couleur de la fenêtre, qui sert à l'identifier.
uint32_t BeaconScreen::arc_color(const WindowWidgets &widgets, Tone tone) {
  switch (tone) {
    case Tone::Normal: return widgets.color;
    case Tone::Warning: return theme::kWarning;
    case Tone::Critical: return theme::kCritical;
    case Tone::Stale:
    case Tone::Unavailable: return theme::kUnavailable;
  }
  return theme::kUnavailable;
}

void BeaconScreen::render_window(WindowWidgets &widgets, const WindowView &view) {
  // Mesure ancienne : valeur et arc gardés, mais tout en gris.
  const bool available = view.tone != Tone::Unavailable && view.tone != Tone::Stale;
  lv_arc_set_value(widgets.arc, view.arcPercent);  // ne redessine que si la valeur change
  set_arc_color(widgets.arc, arc_color(widgets, view.tone));

  set_text(widgets.value, view.value);
  set_text(widgets.caption, view.caption);
  set_text(widgets.reset, view.reset);
  set_text_color(widgets.value, available ? theme::kText : theme::kUnavailable);
  set_text_color(widgets.caption, available ? widgets.color : theme::kUnavailable);
  set_text_color(widgets.reset, available ? theme::kMuted : theme::kUnavailable);
}

}  // namespace beacon
