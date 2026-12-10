// board.cpp — voir board.h. Pilotes repris de essais/rond-s3/main/main.c.
#include "board.h"

#include <cstdio>

#include "driver/i2c_master.h"
#include "driver/ledc.h"
#include "driver/spi_master.h"
#include "esp_check.h"
#include "esp_lcd_panel_ops.h"
#include "esp_lcd_panel_rgb.h"
#include "esp_log.h"
#include "esp_lvgl_port.h"
#include "esp_mac.h"
#include "freertos/FreeRTOS.h"
#include "freertos/task.h"
#include "lvgl.h"

namespace board {

namespace {

const char* const kTag = "board";

constexpr int kRes = 480;
constexpr gpio_num_t kBacklightPin = GPIO_NUM_6;
constexpr gpio_num_t kSdaPin = GPIO_NUM_15;
constexpr gpio_num_t kSclPin = GPIO_NUM_7;
constexpr gpio_num_t kSpiClkPin = GPIO_NUM_2;
constexpr gpio_num_t kSpiMosiPin = GPIO_NUM_1;
constexpr uint8_t kTca9554 = 0x20;
constexpr uint8_t kCst820 = 0x15;

// Sorties de l'extenseur (bits 0 à 7 = EXIO1 à EXIO8).
constexpr int kExioLcdReset = 0;
constexpr int kExioTouchReset = 1;
constexpr int kExioLcdCs = 2;
constexpr int kExioBuzzer = 7;

i2c_master_dev_handle_t g_tca = nullptr;
i2c_master_dev_handle_t g_cst = nullptr;
uint8_t g_tca_out = 0xFF;  // copie des sorties : pas de relecture avant d'écrire
spi_device_handle_t g_spi = nullptr;
esp_lcd_panel_handle_t g_panel = nullptr;
bool g_buzzer = false;

void delay_ms(uint32_t ms) { vTaskDelay(pdMS_TO_TICKS(ms)); }

// --- Extenseur TCA9554 ----------------------------------------------------------

esp_err_t tca_write(uint8_t reg, uint8_t value) {
  uint8_t buf[2] = {reg, value};
  return i2c_master_transmit(g_tca, buf, 2, 100);
}

// exio : une sortie de l'extenseur ; au démarrage, une erreur arrête la carte.
void exio(int bit, bool level) {
  g_tca_out = level ? uint8_t(g_tca_out | (1u << bit)) : uint8_t(g_tca_out & ~(1u << bit));
  ESP_ERROR_CHECK(tca_write(0x01, g_tca_out));
}

// i2c : le bus (thread-safe : le tactile est lu par la tâche LVGL, le buzzer
// écrit par la boucle), l'extenseur et le tactile ; toutes les sorties de
// l'extenseur hautes (CS au repos) sauf le buzzer.
void i2c() {
  i2c_master_bus_handle_t bus = nullptr;
  i2c_master_bus_config_t b = {};
  b.i2c_port = I2C_NUM_0;
  b.sda_io_num = kSdaPin;
  b.scl_io_num = kSclPin;
  b.clk_source = I2C_CLK_SRC_DEFAULT;
  b.glitch_ignore_cnt = 7;
  b.flags.enable_internal_pullup = true;
  ESP_ERROR_CHECK(i2c_new_master_bus(&b, &bus));
  i2c_device_config_t d = {};
  d.dev_addr_length = I2C_ADDR_BIT_LEN_7;
  d.scl_speed_hz = 400000;
  d.device_address = kTca9554;
  ESP_ERROR_CHECK(i2c_master_bus_add_device(bus, &d, &g_tca));
  d.device_address = kCst820;
  ESP_ERROR_CHECK(i2c_master_bus_add_device(bus, &d, &g_cst));
  g_tca_out = uint8_t(0xFF & ~(1u << kExioBuzzer));
  ESP_ERROR_CHECK(tca_write(0x01, g_tca_out));
  ESP_ERROR_CHECK(tca_write(0x03, 0x00));  // toutes en sortie
}

// --- Écran ST7701 ------------------------------------------------------------

// lcd_cmd : une commande et ses données en SPI 3 fils (9 bits : 1 bit
// commande/donnée, 8 bits) ; le CS est tenu par l'extenseur autour de la séquence.
void lcd_cmd(uint8_t cmd, std::initializer_list<uint8_t> data = {}) {
  spi_transaction_t t = {};
  t.cmd = 0;
  t.addr = cmd;
  ESP_ERROR_CHECK(spi_device_transmit(g_spi, &t));
  for (uint8_t v : data) {
    spi_transaction_t d = {};
    d.cmd = 1;
    d.addr = v;
    ESP_ERROR_CHECK(spi_device_transmit(g_spi, &d));
  }
}

// st7701 : séquence d'initialisation reprise telle quelle de Display_ST7701.cpp (Waveshare).
void st7701() {
  exio(kExioLcdReset, false);
  delay_ms(10);
  exio(kExioLcdReset, true);
  delay_ms(50);

  spi_bus_config_t bus = {};
  bus.mosi_io_num = kSpiMosiPin;
  bus.miso_io_num = -1;
  bus.sclk_io_num = kSpiClkPin;
  bus.quadwp_io_num = -1;
  bus.quadhd_io_num = -1;
  bus.max_transfer_sz = 64;
  ESP_ERROR_CHECK(spi_bus_initialize(SPI2_HOST, &bus, SPI_DMA_CH_AUTO));
  spi_device_interface_config_t dev = {};
  dev.command_bits = 1;
  dev.address_bits = 8;
  dev.mode = 0;
  dev.clock_speed_hz = 40000000;
  dev.spics_io_num = -1;
  dev.queue_size = 1;
  ESP_ERROR_CHECK(spi_bus_add_device(SPI2_HOST, &dev, &g_spi));

  exio(kExioLcdCs, false);
  delay_ms(10);
  lcd_cmd(0xFF, {0x77, 0x01, 0x00, 0x00, 0x10});
  lcd_cmd(0xC0, {0x3B, 0x00});
  lcd_cmd(0xC1, {0x0B, 0x02});
  lcd_cmd(0xC2, {0x07, 0x02});
  lcd_cmd(0xCC, {0x10});
  lcd_cmd(0xCD, {0x08});
  lcd_cmd(0xB0, {0x00, 0x11, 0x16, 0x0e, 0x11, 0x06, 0x05, 0x09, 0x08, 0x21, 0x06, 0x13, 0x10, 0x29, 0x31, 0x18});
  lcd_cmd(0xB1, {0x00, 0x11, 0x16, 0x0e, 0x11, 0x07, 0x05, 0x09, 0x09, 0x21, 0x05, 0x13, 0x11, 0x2a, 0x31, 0x18});
  lcd_cmd(0xFF, {0x77, 0x01, 0x00, 0x00, 0x11});
  lcd_cmd(0xB0, {0x6d});
  lcd_cmd(0xB1, {0x37});
  lcd_cmd(0xB2, {0x81});
  lcd_cmd(0xB3, {0x80});
  lcd_cmd(0xB5, {0x43});
  lcd_cmd(0xB7, {0x85});
  lcd_cmd(0xB8, {0x20});
  lcd_cmd(0xC1, {0x78});
  lcd_cmd(0xC2, {0x78});
  lcd_cmd(0xD0, {0x88});
  lcd_cmd(0xE0, {0x00, 0x00, 0x02});
  lcd_cmd(0xE1, {0x03, 0xA0, 0x00, 0x00, 0x04, 0xA0, 0x00, 0x00, 0x00, 0x20, 0x20});
  lcd_cmd(0xE2, {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00});
  lcd_cmd(0xE3, {0x00, 0x00, 0x11, 0x00});
  lcd_cmd(0xE4, {0x22, 0x00});
  lcd_cmd(0xE5, {0x05, 0xEC, 0xA0, 0xA0, 0x07, 0xEE, 0xA0, 0xA0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00});
  lcd_cmd(0xE6, {0x00, 0x00, 0x11, 0x00});
  lcd_cmd(0xE7, {0x22, 0x00});
  lcd_cmd(0xE8, {0x06, 0xED, 0xA0, 0xA0, 0x08, 0xEF, 0xA0, 0xA0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00});
  lcd_cmd(0xEB, {0x00, 0x00, 0x40, 0x40, 0x00, 0x00, 0x00});
  lcd_cmd(0xED, {0xFF, 0xFF, 0xFF, 0xBA, 0x0A, 0xBF, 0x45, 0xFF, 0xFF, 0x54, 0xFB, 0xA0, 0xAB, 0xFF, 0xFF, 0xFF});
  lcd_cmd(0xEF, {0x10, 0x0D, 0x04, 0x08, 0x3F, 0x1F});
  lcd_cmd(0xFF, {0x77, 0x01, 0x00, 0x00, 0x13});
  lcd_cmd(0xEF, {0x08});
  lcd_cmd(0xFF, {0x77, 0x01, 0x00, 0x00, 0x00});
  lcd_cmd(0x36, {0x00});
  lcd_cmd(0x3A, {0x66});
  lcd_cmd(0x11);
  delay_ms(480);
  lcd_cmd(0x20);
  delay_ms(120);
  lcd_cmd(0x29);
  exio(kExioLcdCs, true);
  delay_ms(10);
}

// rgb : le panneau RGB 16 bits, mêmes réglages que l'exemple Arduino ; deux
// tampons plein écran en PSRAM, bounce buffer de 10 lignes. L'interruption
// de l'écran est installée sur le cœur qui appelle ceci (celui d'app_main).
void rgb() {
  esp_lcd_rgb_panel_config_t cfg = {};
  cfg.clk_src = LCD_CLK_SRC_DEFAULT;
  cfg.timings.pclk_hz = 16 * 1000 * 1000;
  cfg.timings.h_res = kRes;
  cfg.timings.v_res = kRes;
  cfg.timings.hsync_pulse_width = 8;
  cfg.timings.hsync_back_porch = 10;
  cfg.timings.hsync_front_porch = 50;
  cfg.timings.vsync_pulse_width = 3;
  cfg.timings.vsync_back_porch = 8;
  cfg.timings.vsync_front_porch = 8;
  cfg.data_width = 16;
  cfg.in_color_format = LCD_COLOR_FMT_RGB565;
  cfg.num_fbs = 2;
  cfg.bounce_buffer_size_px = 10 * kRes;
  cfg.dma_burst_size = 64;
  cfg.hsync_gpio_num = GPIO_NUM_38;
  cfg.vsync_gpio_num = GPIO_NUM_39;
  cfg.de_gpio_num = GPIO_NUM_40;
  cfg.pclk_gpio_num = GPIO_NUM_41;
  cfg.disp_gpio_num = GPIO_NUM_NC;
  const int data[16] = {5, 45, 48, 47, 21, 14, 13, 12, 11, 10, 9, 46, 3, 8, 18, 17};
  for (int i = 0; i < 16; ++i) cfg.data_gpio_nums[i] = gpio_num_t(data[i]);
  cfg.flags.fb_in_psram = true;
  ESP_ERROR_CHECK(esp_lcd_new_rgb_panel(&cfg, &g_panel));
  ESP_ERROR_CHECK(esp_lcd_panel_reset(g_panel));
  ESP_ERROR_CHECK(esp_lcd_panel_init(g_panel));
}

// --- Tactile CST820 -----------------------------------------------------------

void touch() {
  exio(kExioTouchReset, false);
  delay_ms(10);
  exio(kExioTouchReset, true);
  delay_ms(50);
  const uint8_t no_sleep[2] = {0xFE, 0xFF};  // pas de mise en veille automatique
  ESP_ERROR_CHECK(i2c_master_transmit(g_cst, no_sleep, 2, 100));
  uint8_t reg = 0xA7, id[3] = {};
  if (i2c_master_transmit_receive(g_cst, &reg, 1, id, 3, 100) == ESP_OK) {
    ESP_LOGI(kTag, "cst820 puce 0x%02x projet 0x%02x firmware 0x%02x", id[0], id[1], id[2]);
  } else {
    ESP_LOGW(kTag, "cst820 muet");
  }
}

// touch_read (tâche LVGL) : 6 octets à partir du registre 0x01 — geste,
// nombre de points, X et Y sur 12 bits ; coordonnées brutes = écran.
void touch_read(lv_indev_t*, lv_indev_data_t* data) {
  uint8_t reg = 0x01, b[6] = {};
  data->state = LV_INDEV_STATE_RELEASED;
  if (i2c_master_transmit_receive(g_cst, &reg, 1, b, 6, 50) != ESP_OK || b[1] == 0) return;
  data->point.x = ((b[2] & 0x0F) << 8) | b[3];
  data->point.y = ((b[4] & 0x0F) << 8) | b[5];
  data->state = LV_INDEV_STATE_PRESSED;
}

// --- LVGL ------------------------------------------------------------------

// lvgl : la tâche d'esp_lvgl_port tourne sur le cœur 0, celui de
// l'interruption de l'écran (sinon l'image saute pendant les redessins : les
// deux cœurs se disputent la PSRAM) ; LVGL dessine directement dans les
// tampons du panneau (avoid_tearing, full_refresh).
void lvgl() {
  lvgl_port_cfg_t cfg = ESP_LVGL_PORT_INIT_CONFIG();
  cfg.task_priority = 4;
  cfg.task_stack = 8192;
  cfg.task_affinity = 0;
  cfg.task_max_sleep_ms = 500;
  cfg.timer_period_ms = 5;
  ESP_ERROR_CHECK(lvgl_port_init(&cfg));
  lvgl_port_display_cfg_t d = {};
  d.panel_handle = g_panel;
  d.buffer_size = kRes * kRes;
  d.double_buffer = true;
  d.hres = kRes;
  d.vres = kRes;
  d.color_format = LV_COLOR_FORMAT_RGB565;
  d.flags.buff_spiram = true;
  d.flags.full_refresh = true;
  lvgl_port_display_rgb_cfg_t rgb_cfg = {};
  rgb_cfg.flags.bb_mode = true;
  rgb_cfg.flags.avoid_tearing = true;
  lv_display_t* disp = lvgl_port_add_disp_rgb(&d, &rgb_cfg);
  if (!disp) ESP_ERROR_CHECK(ESP_FAIL);
  lvgl_port_lock(0);
  lv_indev_t* indev = lv_indev_create();  // pas de composant esp_lcd_touch pour le CST820
  lv_indev_set_type(indev, LV_INDEV_TYPE_POINTER);
  lv_indev_set_read_cb(indev, touch_read);
  lv_indev_set_display(indev, disp);
  lvgl_port_unlock();
}

}  // namespace

void start() {
  i2c();
  st7701();
  rgb();
  touch();
  lvgl();
  backlight(80);  // kBacklightOn de main.cpp
}

void backlight(uint8_t percent) {
  static bool ready = false;
  if (!ready) {
    ledc_timer_config_t t = {};
    t.speed_mode = LEDC_LOW_SPEED_MODE;
    t.duty_resolution = LEDC_TIMER_10_BIT;
    t.timer_num = LEDC_TIMER_0;
    t.freq_hz = 20000;
    t.clk_cfg = LEDC_AUTO_CLK;
    ESP_ERROR_CHECK(ledc_timer_config(&t));
    ledc_channel_config_t c = {};
    c.gpio_num = kBacklightPin;
    c.speed_mode = LEDC_LOW_SPEED_MODE;
    c.channel = LEDC_CHANNEL_0;
    c.timer_sel = LEDC_TIMER_0;
    c.duty = 0;
    ESP_ERROR_CHECK(ledc_channel_config(&c));
    ready = true;
  }
  if (percent > 100) percent = 100;
  ledc_set_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0, uint32_t(percent) * 1023 / 100);
  ledc_update_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0);
}

// buzzer : en marche, un raté de l'I2C ne doit pas arrêter la carte : journal,
// et on réessaiera au prochain changement.
void buzzer(bool on) {
  if (on == g_buzzer) return;
  uint8_t out = on ? uint8_t(g_tca_out | (1u << kExioBuzzer)) : uint8_t(g_tca_out & ~(1u << kExioBuzzer));
  esp_err_t err = tca_write(0x01, out);
  if (err != ESP_OK) {
    ESP_LOGW(kTag, "buzzer : %s", esp_err_to_name(err));
    return;
  }
  g_tca_out = out;
  g_buzzer = on;
}

std::string display_id() {
  uint8_t mac[6] = {};
  esp_efuse_mac_get_default(mac);
  char id[24];
  std::snprintf(id, sizeof id, "rond-%02x%02x%02x%02x", mac[2], mac[3], mac[4], mac[5]);
  return id;
}

}  // namespace board
