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
// Copilot : un seul anneau, le disque libre est plus grand.
constexpr int kMonthValueY = -52;
constexpr int kMonthCaptionY = -10;
constexpr int kMonthCountY = 32;
constexpr int kMonthResetY = 72;
constexpr int kRefreshY = 140;    // minuteur de la prochaine mesure, âge
constexpr int kTestBadgeY = 146;          // seul en bas d'écran
constexpr int kTestBadgeBelowRefreshY = 170;  // sous le minuteur : le disque y fait ~185 px de large
constexpr int kStatusY = 20;           // centre du bloc titre + détail
constexpr int kStatusTextWidth = 300;  // le titre passe à la ligne au-delà
constexpr int kStatusGap = 16;
// Pastille des agents : un rond de ce diamètre, élargi pour « 12 », « 99+ ».
// L'en-tête de Claude doit rester dans le disque libre (rayon 190 px) : pas
// de place pour un mot en plus.
constexpr int kAgentsBadgeSize = 28;
// Points de page : entre le haut de l'anneau intérieur (rayon ~190 px) et
// l'en-tête ; à cette hauteur, le disque libre fait ~170 px de large.
constexpr int kPageDotsY = -168;
constexpr int kPageDotSize = 8;
constexpr int kPageDotGap = 10;
// Notification : sans anneau intérieur, le disque libre a un rayon de
// ~210 px ; à ces hauteurs, une ligne de kNoticeTextWidth y tient.
constexpr int kNoticeTitleY = -56;
constexpr int kNoticeProjectY = -12;
constexpr int kNoticeSessionY = 26;
constexpr int kNoticeSinceY = 64;
constexpr int kNoticeMoreY = kRefreshY;
// Message de l'hôte : sans anneau, le texte peut s'élargir ; titre et texte
// passent à la ligne, la colonne reste centrée sous l'en-tête.
constexpr int kMessageY = 30;
constexpr int kMessageTextWidth = 360;
constexpr int kMessageGap = 18;
constexpr int kNoticeTextWidth = 340;  // au-delà, « ... »
// Pastille sombre sous l'en-tête d'une notification.
constexpr int kHeaderPillPadX = 22;
constexpr int kHeaderPillPadY = 10;

// Logo Claude : un pixel du dessin = 4 × 8 px (64 × 40 au total).
constexpr uint8_t kClaudePixelWidth = 4;
constexpr uint8_t kClaudePixelHeight = 8;
// Logo Copilot : pixels carrés de 3 px (66 × 54 au total).
constexpr uint8_t kCopilotPixelSize = 3;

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

void set_bg_color(lv_obj_t *obj, uint32_t rgb) {
  lv_color_t color = lv_color_hex(rgb);
  if (lv_obj_get_style_bg_color(obj, 0).full != color.full) {
    lv_obj_set_style_bg_color(obj, color, 0);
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
  screen_ = screen;
  background_ = theme::kBackground;
  lv_obj_set_style_bg_color(screen, lv_color_hex(theme::kBackground), 0);
  lv_obj_set_style_bg_opa(screen, LV_OPA_COVER, 0);
  lv_obj_clear_flag(screen, LV_OBJ_FLAG_SCROLLABLE);
  // Aucun objet de l'écran n'est cliquable : un appui ou un glissement
  // n'importe où arrive ici.
  lv_obj_add_flag(screen, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_add_event_cb(screen, on_clicked, LV_EVENT_CLICKED, this);
  lv_obj_add_event_cb(screen, on_gesture, LV_EVENT_GESTURE, this);

  // Les arcs sont communs à toutes les vues : grisés et vides hors des
  // quotas. L'arc extérieur sert aussi au mois de Copilot.
  fiveHour_.color = theme::kFiveHour;
  fiveHour_.arc = make_arc(screen, theme::kFiveHourArcSize, theme::kFiveHourArcWidth, theme::kFiveHour);
  sevenDay_.color = theme::kSevenDay;
  sevenDay_.arc = make_arc(screen, theme::kSevenDayArcSize, theme::kSevenDayArcWidth, theme::kSevenDay);
  month_.color = theme::kMonth;
  month_.arc = fiveHour_.arc;

  // En-tête commun : logo du fournisseur, suivi de son nom. La rangée flex
  // recentre le logo seul quand le nom est caché, et ignore le logo caché.
  header_ = lv_obj_create(screen);
  lv_obj_remove_style_all(header_);
  lv_obj_set_size(header_, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(header_, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(header_, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_column(header_, 14, 0);
  lv_obj_set_style_bg_color(header_, lv_color_hex(theme::kNoticeInk), 0);  // pastille des notifications
  lv_obj_set_style_radius(header_, LV_RADIUS_CIRCLE, 0);
  lv_obj_clear_flag(header_, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_flag(header_, LV_OBJ_FLAG_OVERFLOW_VISIBLE);
  lv_obj_align(header_, LV_ALIGN_CENTER, 0, kHeaderY);
  claudeLogo_.create(header_, kClaudePixelWidth, kClaudePixelHeight);
  copilotLogo_.create(header_, kCopilotPixelSize);
  lv_obj_add_flag(copilotLogo_.obj(), LV_OBJ_FLAG_HIDDEN);
  providerName_ = lv_label_create(header_);
  lv_obj_set_style_text_font(providerName_, &beacon_font_28, 0);
  lv_obj_set_style_text_color(providerName_, lv_color_hex(theme::kText), 0);
  lv_label_set_text(providerName_, "");
  // Pastille ronde des agents en cours : un nombre, sur fond clair.
  agentsBadge_ = lv_label_create(header_);
  lv_obj_set_style_text_font(agentsBadge_, &beacon_font_20, 0);
  lv_obj_set_style_text_color(agentsBadge_, lv_color_hex(theme::kAgentsBadgeText), 0);
  lv_obj_set_style_text_align(agentsBadge_, LV_TEXT_ALIGN_CENTER, 0);
  lv_obj_set_style_bg_color(agentsBadge_, lv_color_hex(theme::kAgentsBadge), 0);
  lv_obj_set_style_bg_opa(agentsBadge_, LV_OPA_COVER, 0);
  lv_obj_set_style_radius(agentsBadge_, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_min_width(agentsBadge_, kAgentsBadgeSize, 0);
  lv_obj_set_style_min_height(agentsBadge_, kAgentsBadgeSize, 0);
  lv_obj_set_style_pad_hor(agentsBadge_, 7, 0);
  lv_obj_set_style_pad_ver(agentsBadge_, 2, 0);
  lv_label_set_text(agentsBadge_, "");
  lv_obj_add_flag(agentsBadge_, LV_OBJ_FLAG_HIDDEN);

  // Points de page : une rangée centrée, un rond par fournisseur.
  pageDots_ = lv_obj_create(screen);
  lv_obj_remove_style_all(pageDots_);
  lv_obj_set_size(pageDots_, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(pageDots_, LV_FLEX_FLOW_ROW);
  lv_obj_set_style_pad_column(pageDots_, kPageDotGap, 0);
  lv_obj_clear_flag(pageDots_, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_align(pageDots_, LV_ALIGN_CENTER, 0, kPageDotsY);
  for (lv_obj_t *&dot : pageDot_) {
    dot = lv_obj_create(pageDots_);
    lv_obj_remove_style_all(dot);
    lv_obj_set_size(dot, kPageDotSize, kPageDotSize);
    lv_obj_set_style_radius(dot, LV_RADIUS_CIRCLE, 0);
    lv_obj_set_style_bg_color(dot, lv_color_hex(theme::kPageDotOff), 0);
    lv_obj_set_style_bg_opa(dot, LV_OPA_COVER, 0);
    lv_obj_clear_flag(dot, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  }
  lv_obj_add_flag(pageDots_, LV_OBJ_FLAG_HIDDEN);

  build_quota_view(screen);
  build_month_view(screen);
  build_footer(screen);
  build_status_view(screen);
  build_notification_view(screen);
  build_message_view(screen);
}

void BeaconScreen::build_quota_view(lv_obj_t *parent) {
  quotaView_ = make_layer(parent);

  fiveHour_.value = make_label(quotaView_, &beacon_font_48, theme::kText, kFiveHourValueY);
  fiveHour_.caption = make_label(quotaView_, &beacon_font_20, theme::kFiveHour, kFiveHourCaptionY);
  fiveHour_.reset = make_label(quotaView_, &beacon_font_20, theme::kMuted, kFiveHourResetY);

  sevenDay_.value = make_label(quotaView_, &beacon_font_28, theme::kText, kSevenDayValueY);
  sevenDay_.caption = make_label(quotaView_, &beacon_font_20, theme::kSevenDay, kSevenDayCaptionY);
  sevenDay_.reset = make_label(quotaView_, &beacon_font_20, theme::kMuted, kSevenDayResetY);
}

void BeaconScreen::build_month_view(lv_obj_t *parent) {
  monthView_ = make_layer(parent);

  month_.value = make_label(monthView_, &beacon_font_48, theme::kText, kMonthValueY);
  month_.caption = make_label(monthView_, &beacon_font_20, theme::kMonth, kMonthCaptionY);
  month_.count = make_label(monthView_, &beacon_font_28, theme::kText, kMonthCountY);
  month_.reset = make_label(monthView_, &beacon_font_20, theme::kMuted, kMonthResetY);
}

void BeaconScreen::build_footer(lv_obj_t *parent) {
  footer_ = make_layer(parent);

  refresh_ = make_label(footer_, &beacon_font_20, theme::kMuted, kRefreshY);

  testBadge_ = make_label(footer_, &beacon_font_20, theme::kTestBadgeText, kTestBadgeY);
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

void BeaconScreen::build_notification_view(lv_obj_t *parent) {
  notificationView_ = make_layer(parent);

  // Une ligne chacun, coupée par « ... » : un titre de session long ne
  // déborde jamais du disque.
  auto line = [&](const lv_font_t *font, uint32_t color, int y) {
    lv_obj_t *label = make_label(notificationView_, font, color, y);
    lv_label_set_long_mode(label, LV_LABEL_LONG_DOT);
    lv_obj_set_width(label, kNoticeTextWidth);
    return label;
  };
  // Encre sombre sur la couleur de la sorte.
  noticeTitle_ = line(&beacon_font_28, theme::kNoticeInk, kNoticeTitleY);
  noticeProject_ = line(&beacon_font_28, theme::kNoticeInk, kNoticeProjectY);
  noticeSession_ = line(&beacon_font_20, theme::kNoticeInk, kNoticeSessionY);
  noticeSince_ = line(&beacon_font_20, theme::kNoticeInk, kNoticeSinceY);
  lv_obj_set_style_text_opa(noticeSession_, theme::kNoticeMutedOpa, 0);
  lv_obj_set_style_text_opa(noticeSince_, theme::kNoticeMutedOpa, 0);

  // « +2 » : pastille comme celle des agents, inversée (encre sur clair).
  noticeMore_ = make_label(notificationView_, &beacon_font_20, theme::kText, kNoticeMoreY);
  lv_obj_set_style_bg_color(noticeMore_, lv_color_hex(theme::kNoticeInk), 0);
  lv_obj_set_style_bg_opa(noticeMore_, LV_OPA_COVER, 0);
  lv_obj_set_style_radius(noticeMore_, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_min_width(noticeMore_, kAgentsBadgeSize, 0);
  lv_obj_set_style_pad_hor(noticeMore_, 9, 0);
  lv_obj_set_style_pad_ver(noticeMore_, 2, 0);
}

void BeaconScreen::build_message_view(lv_obj_t *parent) {
  messageView_ = make_layer(parent);

  lv_obj_t *column = lv_obj_create(messageView_);
  lv_obj_remove_style_all(column);
  lv_obj_set_size(column, kMessageTextWidth, LV_SIZE_CONTENT);
  lv_obj_set_flex_flow(column, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(column, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_set_style_pad_row(column, kMessageGap, 0);
  lv_obj_clear_flag(column, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_align(column, LV_ALIGN_CENTER, 0, kMessageY);

  auto paragraph = [&](const lv_font_t *font, uint32_t color) {
    lv_obj_t *label = make_label(column, font, color, 0);
    lv_label_set_long_mode(label, LV_LABEL_LONG_WRAP);
    lv_obj_set_width(label, kMessageTextWidth);
    return label;
  };
  messageTitle_ = paragraph(&beacon_font_28, theme::kText);
  messageText_ = paragraph(&beacon_font_20, theme::kMuted);
}

// --- Rendu -------------------------------------------------------------------------

void BeaconScreen::render(const ScreenView &view) {
  const bool status = view.screen == Screen::Status;
  const bool notification = view.screen == Screen::Notification;
  const bool message = view.screen == Screen::Message;
  const bool quotas = !status && !notification && !message;
  set_visible(quotaView_, view.screen == Screen::Quotas);
  set_visible(monthView_, view.screen == Screen::Monthly);
  set_visible(footer_, quotas);
  set_visible(statusView_, status);
  set_visible(notificationView_, notification);
  set_visible(messageView_, message);
  set_visible(fiveHour_.arc, !notification && !message);
  set_visible(sevenDay_.arc, view.innerRing);
  if (!notification) set_background(theme::kBackground);
  render_identity(view, notification);
  render_page_dots(view);

  switch (view.screen) {
    case Screen::Quotas:
      render_window(fiveHour_, view.fiveHour);
      render_window(sevenDay_, view.sevenDay);
      break;
    case Screen::Monthly:
      render_window(month_, view.month);
      break;
    case Screen::Status:
      set_text(statusTitle_, view.statusTitle);
      set_text(statusDetail_, view.statusDetail);
      // Arcs vides et gris : aucune valeur n'est affichée hors des quotas.
      render_window(fiveHour_, WindowView());
      render_window(sevenDay_, WindowView());
      break;
    case Screen::Notification:
      render_notification(view.notification);
      break;
    case Screen::Message:
      set_visible(messageTitle_, view.message.title[0] != '\0');
      set_text(messageTitle_, view.message.title);
      set_visible(messageText_, view.message.text[0] != '\0');
      set_text(messageText_, view.message.text);
      break;
  }
  if (quotas) render_footer(view);
}

void BeaconScreen::set_background(uint32_t rgb) {
  if (rgb == background_) return;
  lv_obj_set_style_bg_color(screen_, lv_color_hex(rgb), 0);
  background_ = rgb;
}

// Tout l'écran dans la couleur de la sorte : visible de loin.
void BeaconScreen::render_notification(const NotificationView &view) {
  uint32_t color = theme::kNoticeDone;
  switch (view.kind) {
    case NoticeKind::Permission: color = theme::kNoticePermission; break;
    case NoticeKind::Question: color = theme::kNoticeQuestion; break;
    case NoticeKind::Failed: color = theme::kNoticeFailed; break;
    case NoticeKind::Done: color = theme::kNoticeDone; break;
  }
  set_background(color);
  set_text(noticeTitle_, view.title);
  set_text(noticeProject_, view.project);
  set_text(noticeSession_, view.session);
  set_text(noticeSince_, view.since);
  set_visible(noticeMore_, view.more[0] != '\0');
  set_text(noticeMore_, view.more);
}

// En-tête : le logo du fournisseur affiché, animé seulement avec des données.
// Sur la couleur d'une notification (`onColor`), posé sur une pastille
// sombre : logo, nom et compte d'agents gardent leurs couleurs.
void BeaconScreen::render_identity(const ScreenView &view, bool onColor) {
  const bool claude = view.bothLogos || view.provider == Provider::Claude;
  const bool copilot = view.bothLogos || view.provider == Provider::Copilot;
  set_visible(claudeLogo_.obj(), claude);
  set_visible(copilotLogo_.obj(), copilot);
  claudeLogo_.set_active(claude && view.logoActive);
  copilotLogo_.set_active(copilot && view.logoActive);
  set_visible(providerName_, view.providerName[0] != '\0');
  set_text(providerName_, view.providerName);
  set_visible(agentsBadge_, view.agents[0] != '\0');
  set_text(agentsBadge_, view.agents);
  if (onColor != headerOnColor_) {
    lv_obj_set_style_bg_opa(header_, onColor ? LV_OPA_COVER : LV_OPA_TRANSP, 0);
    lv_obj_set_style_pad_hor(header_, onColor ? kHeaderPillPadX : 0, 0);
    lv_obj_set_style_pad_ver(header_, onColor ? kHeaderPillPadY : 0, 0);
    headerOnColor_ = onColor;
  }
}

void BeaconScreen::render_footer(const ScreenView &view) {
  set_visible(testBadge_, view.testBadge);
  set_text(refresh_, view.refresh);
  // Le bandeau descend sous la ligne du bas quand elle est affichée.
  const bool belowRefresh = view.refresh[0] != '\0';
  if (belowRefresh != testBadgeLowered_) {
    lv_obj_align(testBadge_, LV_ALIGN_CENTER, 0, belowRefresh ? kTestBadgeBelowRefreshY : kTestBadgeY);
    testBadgeLowered_ = belowRefresh;
  }
}

void BeaconScreen::render_page_dots(const ScreenView &view) {
  set_visible(pageDots_, view.pages > 1);
  for (uint8_t i = 0; i < kProviderCount; i++) {
    set_visible(pageDot_[i], i < view.pages);
    set_bg_color(pageDot_[i], i == view.page ? theme::kPageDot : theme::kPageDotOff);
  }
}

void BeaconScreen::on_clicked(lv_event_t *event) {
  BeaconScreen *self = static_cast<BeaconScreen *>(lv_event_get_user_data(event));
  if (self->touchHandler_ != nullptr) self->touchHandler_();
}

// Glissement : LVGL l'annonce dès que le doigt a assez bougé. L'appui en cours
// est alors abandonné jusqu'au relâché : il ne finit pas en appui bref (pas
// d'acquittement par erreur).
void BeaconScreen::on_gesture(lv_event_t *event) {
  BeaconScreen *self = static_cast<BeaconScreen *>(lv_event_get_user_data(event));
  lv_indev_t *indev = lv_indev_get_act();
  if (indev == nullptr) return;
  const lv_dir_t dir = lv_indev_get_gesture_dir(indev);
  lv_indev_wait_release(indev);
  if (dir != LV_DIR_LEFT && dir != LV_DIR_RIGHT) return;  // vertical : ignoré
  if (self->swipeHandler_ != nullptr) self->swipeHandler_(dir == LV_DIR_LEFT);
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
  if (widgets.count != nullptr) {
    set_text(widgets.count, view.count);
    set_text_color(widgets.count, available ? theme::kText : theme::kUnavailable);
  }
}

}  // namespace beacon
