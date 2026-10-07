/* Interface et protocole de l'objet quotas, communs à la carte et au simulateur.
 * Aucune dépendance Arduino ici : seulement LVGL et ArduinoJson.
 *
 * Protocole : une ligne JSON par message, terminée par un retour à la ligne.
 *   {"q5h":0.62,"qweek":0.35,"reset":"14:30"}     quotas (0.0 à 1.0)
 *   {"alert":{"tool":"cc","session":"api-gateway"}} alerte ("cc" ou "oc")
 *   {"clear":true}                                  efface l'alerte
 * Réponses :
 *   {"t":"ack"}            quand on touche l'alerte
 *   lignes commençant par #  : logs, à ignorer côté Mac
 */
#include <math.h>
#include <stdio.h>
#include <string.h>
#include <lvgl.h>
#include <ArduinoJson.h>
#include "ui.h"

// Sans message pendant ce délai, l'écran passe "hors ligne".
// L'app Mac enverra un message au moins toutes les 10 s.
#define OFFLINE_TIMEOUT_MS 60000

// Couleurs
#define C_BG        0x111111
#define C_TRACK     0x2F2F2D
#define C_5H        0x5DCAA5
#define C_WEEK      0x85B7EB
#define C_OFF       0x444441
#define C_TEXT      0xF1EFE8
#define C_MUTED     0x888780
#define C_CLAUDE    0xD85A30
#define C_OPENCODE  0x534AB7

// ---------------------------------------------------------------------------
// Interface
// ---------------------------------------------------------------------------

static lv_obj_t *arc5h, *arcWeek;
static lv_obj_t *lblStatus, *lblPct, *lblReset, *lblWeek;
static lv_obj_t *alertLayer, *alertTool, *alertSession;

static lv_style_t styLogo;

static uint32_t lastMsgMs = 0;
static bool offline = true;

static void set_font(lv_obj_t *label, int size) {
#if LV_FONT_MONTSERRAT_48
  if (size >= 48) { lv_obj_set_style_text_font(label, &lv_font_montserrat_48, 0); return; }
#endif
#if LV_FONT_MONTSERRAT_28
  if (size >= 28) { lv_obj_set_style_text_font(label, &lv_font_montserrat_28, 0); return; }
#endif
#if LV_FONT_MONTSERRAT_20
  if (size >= 20) { lv_obj_set_style_text_font(label, &lv_font_montserrat_20, 0); return; }
#endif
}

static lv_obj_t *make_label(lv_obj_t *parent, int size, uint32_t color, int y, const char *txt) {
  lv_obj_t *l = lv_label_create(parent);
  set_font(l, size);
  lv_obj_set_style_text_color(l, lv_color_hex(color), 0);
  lv_label_set_text(l, txt);
  lv_obj_align(l, LV_ALIGN_CENTER, 0, y);
  return l;
}

static lv_obj_t *make_arc(lv_obj_t *parent, int size, int width, uint32_t color) {
  lv_obj_t *a = lv_arc_create(parent);
  lv_obj_set_size(a, size, size);
  lv_obj_center(a);
  lv_arc_set_rotation(a, 270);
  lv_arc_set_bg_angles(a, 0, 360);
  lv_arc_set_range(a, 0, 100);
  lv_arc_set_value(a, 0);
  lv_obj_remove_style(a, NULL, LV_PART_KNOB);
  lv_obj_clear_flag(a, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_style_arc_width(a, width, LV_PART_MAIN);
  lv_obj_set_style_arc_width(a, width, LV_PART_INDICATOR);
  lv_obj_set_style_arc_color(a, lv_color_hex(C_TRACK), LV_PART_MAIN);
  lv_obj_set_style_arc_color(a, lv_color_hex(color), LV_PART_INDICATOR);
  return a;
}

// Logo Claude Code : la mascotte pixel art du terminal, 16 × 5 pixels,
// qui marche sur place et cligne des yeux.
// Corps : segments (ligne, première colonne, dernière colonne incluse).
static const uint8_t LOGO_BODY[][3] = {
  {0, 2, 13},
  {1, 2, 3}, {1, 5, 10}, {1, 12, 13},
  {2, 0, 15},
  {3, 2, 13},
};
static const uint8_t LOGO_EYES[2] = {4, 11};         // trous de la ligne 1
static const uint8_t LOGO_LEGS[4] = {3, 5, 10, 12};  // pattes, ligne 4
#define LOGO_COLS 16
#define LOGO_ROWS 5
#define LOGO_PX_W 8           // les pixels du terminal sont deux fois plus hauts que larges
#define LOGO_PX_H 16
#define LOGO_STEP_MS 150      // durée d'une image (4 images par cycle de marche)
#define LOGO_BLINK_EVERY 20   // un clignement toutes les N images (~3 s)
#define LOGO_BOB 3            // le corps monte de quelques pixels quand une patte est levée

static lv_obj_t *logoBody, *logoLids[2], *logoLegs[4];
static lv_timer_t *logoTimer;
static uint32_t logoStep = 0;

static lv_obj_t *make_px(lv_obj_t *parent, int col, int row, int cols) {
  lv_obj_t *px = lv_obj_create(parent);
  lv_obj_remove_style_all(px);
  lv_obj_add_style(px, &styLogo, 0);
  lv_obj_clear_flag(px, LV_OBJ_FLAG_CLICKABLE);
  lv_obj_set_pos(px, col * LOGO_PX_W, row * LOGO_PX_H);
  lv_obj_set_size(px, cols * LOGO_PX_W, LOGO_PX_H);
  return px;
}

// Image n du cycle : 0 et 2 pattes au sol, 1 pattes 1 et 3 levées, 3 pattes 2 et 4 levées.
// Les pattes au sol s'allongent quand le corps monte, pour rester posées.
static void logo_frame(uint32_t step) {
  uint8_t phase = step % 4;
  bool walking = phase == 1 || phase == 3;
  int bodyY = walking ? -LOGO_BOB : 0;
  lv_obj_set_y(logoBody, bodyY);
  for (int i = 0; i < 4; i++) {
    bool up = walking && (i % 2) == (phase == 1 ? 0 : 1);
    lv_obj_set_y(logoLegs[i], 4 * LOGO_PX_H + bodyY);
    lv_obj_set_height(logoLegs[i], (up ? LOGO_PX_H / 2 : LOGO_PX_H) - bodyY);
  }
  bool blink = step % LOGO_BLINK_EVERY == LOGO_BLINK_EVERY - 1;
  for (int i = 0; i < 2; i++) {
    if (blink) lv_obj_clear_flag(logoLids[i], LV_OBJ_FLAG_HIDDEN);
    else       lv_obj_add_flag(logoLids[i], LV_OBJ_FLAG_HIDDEN);
  }
}

static void logo_timer_cb(lv_timer_t *t) {
  logo_frame(++logoStep);
}

static void make_logo(lv_obj_t *parent, int y) {
  lv_style_init(&styLogo);
  lv_style_set_bg_opa(&styLogo, LV_OPA_COVER);
  lv_style_set_bg_color(&styLogo, lv_color_hex(C_CLAUDE));

  lv_obj_t *logo = lv_obj_create(parent);
  lv_obj_remove_style_all(logo);
  lv_obj_set_size(logo, LOGO_COLS * LOGO_PX_W, LOGO_ROWS * LOGO_PX_H);
  lv_obj_align(logo, LV_ALIGN_CENTER, 0, y);
  lv_obj_clear_flag(logo, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_flag(logo, LV_OBJ_FLAG_OVERFLOW_VISIBLE);   // le corps dépasse en haut quand il monte

  logoBody = lv_obj_create(logo);
  lv_obj_remove_style_all(logoBody);
  lv_obj_set_size(logoBody, LOGO_COLS * LOGO_PX_W, (LOGO_ROWS - 1) * LOGO_PX_H);
  lv_obj_clear_flag(logoBody, LV_OBJ_FLAG_CLICKABLE | LV_OBJ_FLAG_SCROLLABLE);

  for (size_t i = 0; i < sizeof(LOGO_BODY) / sizeof(LOGO_BODY[0]); i++) {
    make_px(logoBody, LOGO_BODY[i][1], LOGO_BODY[i][0], LOGO_BODY[i][2] - LOGO_BODY[i][1] + 1);
  }
  for (int i = 0; i < 2; i++) {
    logoLids[i] = make_px(logoBody, LOGO_EYES[i], 1, 1);   // paupières : bouchent les yeux
  }
  for (int i = 0; i < 4; i++) {
    logoLegs[i] = make_px(logo, LOGO_LEGS[i], LOGO_ROWS - 1, 1);
  }

  logo_frame(0);
  logoTimer = lv_timer_create(logo_timer_cb, LOGO_STEP_MS, NULL);
}

// Pulsation de l'alerte : fait varier l'opacité du fond
static void pulse_cb(void *obj, int32_t v) {
  lv_obj_set_style_bg_opa((lv_obj_t *)obj, (lv_opa_t)v, 0);
}

// Toucher l'alerte : on la masque et on prévient le Mac
static void on_alert_touch(lv_event_t *e) {
  lv_obj_add_flag(alertLayer, LV_OBJ_FLAG_HIDDEN);
  ui_send("{\"t\":\"ack\"}");
}

static void set_offline(bool off);

void ui_build() {
  lv_obj_t *scr = lv_scr_act();
  lv_obj_clean(scr);   // retire le label "Hello Ardino and LVGL!" créé par Lvgl_Init
  lv_obj_set_style_bg_color(scr, lv_color_hex(C_BG), 0);
  lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
  lv_obj_clear_flag(scr, LV_OBJ_FLAG_SCROLLABLE);

  arc5h   = make_arc(scr, 440, 26, C_5H);
  arcWeek = make_arc(scr, 368, 20, C_WEEK);

  lblStatus = make_label(scr, 20, C_MUTED, -125, "hors ligne");
  make_logo(scr, -55);
  lblPct    = make_label(scr, 48, C_TEXT,   25,  "-- %");
  lblReset  = make_label(scr, 20, C_MUTED,  72,  "5 h");
  lblWeek   = make_label(scr, 20, C_WEEK,  102,  "hebdo -- %");

  // Calque d'alerte plein écran, masqué par défaut
  alertLayer = lv_obj_create(scr);
  lv_obj_set_size(alertLayer, 480, 480);
  lv_obj_center(alertLayer);
  lv_obj_set_style_radius(alertLayer, LV_RADIUS_CIRCLE, 0);
  lv_obj_set_style_border_width(alertLayer, 0, 0);
  lv_obj_set_style_bg_color(alertLayer, lv_color_hex(C_CLAUDE), 0);
  lv_obj_clear_flag(alertLayer, LV_OBJ_FLAG_SCROLLABLE);
  lv_obj_add_event_cb(alertLayer, on_alert_touch, LV_EVENT_CLICKED, NULL);

  make_label(alertLayer, 48, C_TEXT, -80, "?");
  alertTool    = make_label(alertLayer, 28, C_TEXT, 0,  "Claude Code");
  alertSession = make_label(alertLayer, 20, C_TEXT, 45, "");
  make_label(alertLayer, 20, C_TEXT, 120, "toucher pour acquitter");
  lv_obj_add_flag(alertLayer, LV_OBJ_FLAG_HIDDEN);

  lv_anim_t a;
  lv_anim_init(&a);
  lv_anim_set_var(&a, alertLayer);
  lv_anim_set_exec_cb(&a, pulse_cb);
  lv_anim_set_values(&a, 255, 150);
  lv_anim_set_time(&a, 800);
  lv_anim_set_playback_time(&a, 800);
  lv_anim_set_repeat_count(&a, LV_ANIM_REPEAT_INFINITE);
  lv_anim_start(&a);

  set_offline(true);
}

static void set_offline(bool off) {
  offline = off;
  lv_obj_set_style_arc_color(arc5h,   lv_color_hex(off ? C_OFF : C_5H),   LV_PART_INDICATOR);
  lv_obj_set_style_arc_color(arcWeek, lv_color_hex(off ? C_OFF : C_WEEK), LV_PART_INDICATOR);
  lv_label_set_text(lblStatus, off ? "hors ligne" : "USB");
  lv_style_set_bg_color(&styLogo, lv_color_hex(off ? C_OFF : C_CLAUDE));
  lv_obj_report_style_change(&styLogo);
  // Hors ligne, la mascotte s'arrête, pattes au sol
  if (off) {
    lv_timer_pause(logoTimer);
    logoStep = 0;
    logo_frame(0);
  } else {
    lv_timer_resume(logoTimer);
  }
}

// ---------------------------------------------------------------------------
// Protocole
// ---------------------------------------------------------------------------

static int to_percent(float q) {
  int p = (int)roundf(q * 100.0f);
  return p < 0 ? 0 : p > 100 ? 100 : p;
}

static void apply(JsonDocument &doc) {
  if (doc["q5h"].is<float>()) {
    int p = to_percent(doc["q5h"].as<float>());
    lv_arc_set_value(arc5h, p);
    lv_label_set_text_fmt(lblPct, "%d %%", p);
  }
  if (doc["qweek"].is<float>()) {
    int p = to_percent(doc["qweek"].as<float>());
    lv_arc_set_value(arcWeek, p);
    lv_label_set_text_fmt(lblWeek, "hebdo %d %%", p);
  }
  if (doc["reset"].is<const char *>()) {
    lv_label_set_text_fmt(lblReset, "5 h - reset %s", doc["reset"].as<const char *>());
  }

  JsonObject al = doc["alert"];
  if (!al.isNull()) {
    const char *tool    = al["tool"]    | "cc";
    const char *session = al["session"] | "";
    bool oc = strcmp(tool, "oc") == 0;
    lv_obj_set_style_bg_color(alertLayer, lv_color_hex(oc ? C_OPENCODE : C_CLAUDE), 0);
    lv_label_set_text(alertTool, oc ? "opencode" : "Claude Code");
    lv_label_set_text(alertSession, session);
    lv_obj_clear_flag(alertLayer, LV_OBJ_FLAG_HIDDEN);
  }

  if (doc["clear"] | false) {
    lv_obj_add_flag(alertLayer, LV_OBJ_FLAG_HIDDEN);
  }
}

// Accumule les caractères jusqu'au retour à la ligne, puis applique le message
void ui_feed(char c) {
  static char buf[512];
  static size_t len = 0;

  if (c == '\n' || c == '\r') {
    if (len == 0) return;
    buf[len] = '\0';
    JsonDocument doc;
    DeserializationError err = deserializeJson(doc, buf, len);
    if (err) {
      char msg[64];
      snprintf(msg, sizeof(msg), "# JSON invalide : %s", err.c_str());
      ui_send(msg);
    } else {
      lastMsgMs = ui_now_ms();
      if (offline) set_offline(false);
      apply(doc);
      ui_send("# ok");
    }
    len = 0;
  } else if (len < sizeof(buf) - 1) {
    buf[len++] = c;
  } else {
    len = 0;
    ui_send("# ligne trop longue, ignoree");
  }
}

void ui_tick() {
  if (!offline && ui_now_ms() - lastMsgMs > OFFLINE_TIMEOUT_MS) {
    set_offline(true);
  }
}
