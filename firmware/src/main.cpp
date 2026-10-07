/* Objet quotas – V1 pilotée par USB
 * Basé sur la démo 01_LVGL_Arduino de Waveshare (ESP32-S3-Touch-LCD-2.1).
 * Les pilotes de la démo (onglets .h/.cpp) restent inchangés.
 *
 * Protocole : une ligne JSON par message, terminée par un retour à la ligne.
 *   {"q5h":0.62,"qweek":0.35,"reset":"14:30"}     quotas (0.0 à 1.0)
 *   {"alert":{"tool":"cc","session":"api-gateway"}} alerte ("cc" ou "oc")
 *   {"clear":true}                                  efface l'alerte
 * Réponses de la carte :
 *   {"t":"ack"}            quand on touche l'alerte
 *   lignes commençant par #  : logs, à ignorer côté Mac
 *
 * Bibliothèque requise : ArduinoJson (Benoit Blanchon), version 7.
 */
#include <Arduino.h>
#include <ArduinoJson.h>
#include "Wireless.h"
#include "Gyro_QMI8658.h"
#include "RTC_PCF85063.h"
#include "SD_Card.h"
#include "LVGL_Driver.h"
#include "LVGL_Example.h"
#include "BAT_Driver.h"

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

// Pulsation de l'alerte : fait varier l'opacité du fond
static void pulse_cb(void *obj, int32_t v) {
  lv_obj_set_style_bg_opa((lv_obj_t *)obj, (lv_opa_t)v, 0);
}

// Toucher l'alerte : on la masque et on prévient le Mac
static void on_alert_touch(lv_event_t *e) {
  lv_obj_add_flag(alertLayer, LV_OBJ_FLAG_HIDDEN);
  Serial.println("{\"t\":\"ack\"}");
}

static void build_ui() {
  lv_obj_t *scr = lv_scr_act();
  lv_obj_set_style_bg_color(scr, lv_color_hex(C_BG), 0);
  lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
  lv_obj_clear_flag(scr, LV_OBJ_FLAG_SCROLLABLE);

  arc5h   = make_arc(scr, 440, 26, C_5H);
  arcWeek = make_arc(scr, 368, 20, C_WEEK);

  lblStatus = make_label(scr, 20, C_MUTED, -110, "hors ligne");
  lblPct    = make_label(scr, 48, C_TEXT,  -15,  "-- %");
  lblReset  = make_label(scr, 20, C_MUTED,  40,  "5 h");
  lblWeek   = make_label(scr, 20, C_WEEK,   75,  "hebdo -- %");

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
}

static void set_offline(bool off) {
  offline = off;
  lv_obj_set_style_arc_color(arc5h,   lv_color_hex(off ? C_OFF : C_5H),   LV_PART_INDICATOR);
  lv_obj_set_style_arc_color(arcWeek, lv_color_hex(off ? C_OFF : C_WEEK), LV_PART_INDICATOR);
  lv_label_set_text(lblStatus, off ? "hors ligne" : "USB");
}

// ---------------------------------------------------------------------------
// Protocole
// ---------------------------------------------------------------------------

static int to_percent(float q) {
  int p = (int)roundf(q * 100.0f);
  return constrain(p, 0, 100);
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

// Lecture non bloquante : on accumule jusqu'au retour à la ligne
static void read_serial() {
  static char buf[512];
  static size_t len = 0;

  while (Serial.available()) {
    char c = (char)Serial.read();
    if (c == '\n' || c == '\r') {
      if (len == 0) continue;
      buf[len] = '\0';
      JsonDocument doc;
      DeserializationError err = deserializeJson(doc, buf, len);
      if (err) {
        Serial.printf("# JSON invalide : %s\n", err.c_str());
      } else {
        lastMsgMs = millis();
        if (offline) set_offline(false);
        apply(doc);
        Serial.println("# ok");
      }
      len = 0;
    } else if (len < sizeof(buf) - 1) {
      buf[len++] = c;
    } else {
      len = 0;
      Serial.println("# ligne trop longue, ignoree");
    }
  }

  if (!offline && millis() - lastMsgMs > OFFLINE_TIMEOUT_MS) {
    set_offline(true);
  }
}

// ---------------------------------------------------------------------------
// Pilotes de la démo Waveshare (inchangés)
// ---------------------------------------------------------------------------

void Driver_Loop(void *parameter)
{
  while (1)
  {
    QMI8658_Loop();
    RTC_Loop();
    BAT_Get_Volts();
    vTaskDelay(pdMS_TO_TICKS(100));
  }
}

void Driver_Init()
{
  Flash_test();
  BAT_Init();
  I2C_Init();
  TCA9554PWR_Init(0x00);
  Set_EXIO(EXIO_PIN8, Low);   // buzzer éteint
  PCF85063_Init();
  QMI8658_Init();

  xTaskCreatePinnedToCore(Driver_Loop, "Other Driver task", 4096, NULL, 3, NULL, 0);
}

void setup()
{
  Serial.begin(115200);
  // Wireless_Test2();  // scan Wi-Fi de la démo : inutile ici
  Driver_Init();
  LCD_Init();   // si l'écran est réinitialisé plus tard, réinitialiser aussi la carte SD
  SD_Init();    // doit être appelé après LCD_Init()
  Lvgl_Init();

  build_ui();
  Serial.println("# pret");
}

void loop()
{
  read_serial();
  Lvgl_Loop();
  vTaskDelay(pdMS_TO_TICKS(5));
}
