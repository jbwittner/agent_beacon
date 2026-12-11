// board.cpp — voir board.h. Valeurs (broches, horloges, porches) relevées à
// l'essai S3 et dans les exemples Elecrow V1.2 ; la V1.3 a le même circuit.
#include "board.h"

#include <cstdio>

#include "driver/gpio.h"
#include "driver/i2c_master.h"
#include "driver/ledc.h"
#include "esp_err.h"
#include "esp_lcd_ek79007.h"
#include "esp_lcd_mipi_dsi.h"
#include "esp_lcd_panel_io.h"
#include "esp_lcd_panel_ops.h"
#include "esp_lcd_touch_gt911.h"
#include "esp_ldo_regulator.h"
#include "esp_log.h"
#include "esp_lvgl_port.h"
#include "esp_mac.h"

namespace board {

namespace {

constexpr const char* kTag = "carte";

constexpr int kWidth = 1024;
constexpr int kHeight = 600;
constexpr gpio_num_t kPinBacklight = GPIO_NUM_31;
constexpr gpio_num_t kPinSda = GPIO_NUM_45;
constexpr gpio_num_t kPinScl = GPIO_NUM_46;
constexpr gpio_num_t kPinTouchReset = GPIO_NUM_40;
constexpr gpio_num_t kPinTouchInt = GPIO_NUM_42;

esp_ldo_channel_handle_t g_ldo3 = nullptr;
esp_ldo_channel_handle_t g_ldo4 = nullptr;
i2c_master_bus_handle_t g_i2c = nullptr;
esp_lcd_touch_handle_t g_touch = nullptr;
esp_lcd_dsi_bus_handle_t g_dsi = nullptr;
esp_lcd_panel_io_handle_t g_dbi = nullptr;
esp_lcd_panel_handle_t g_panel = nullptr;
bool g_backlight_ready = false;

// LDO3 2,5 V : PHY MIPI-DSI ; LDO4 3,3 V : domaine analogique (carte SD,
// audio), comme les exemples Elecrow.
void power() {
  esp_ldo_channel_config_t l3 = {};
  l3.chan_id = 3;
  l3.voltage_mv = 2500;
  ESP_ERROR_CHECK(esp_ldo_acquire_channel(&l3, &g_ldo3));
  esp_ldo_channel_config_t l4 = {};
  l4.chan_id = 4;
  l4.voltage_mv = 3300;
  ESP_ERROR_CHECK(esp_ldo_acquire_channel(&l4, &g_ldo4));
}

// Tactile GT911 sur I2C (400 kHz). Il répond à l'une de deux adresses selon
// la séquence de reset : la seconde est essayée si la première échoue. En
// mode événement, il ne signale pas toujours le relâché ; LVGL n'en est pas
// gêné (essai S3).
void touch() {
  i2c_master_bus_config_t bus = {};
  bus.i2c_port = I2C_NUM_0;
  bus.sda_io_num = kPinSda;
  bus.scl_io_num = kPinScl;
  bus.clk_source = I2C_CLK_SRC_DEFAULT;
  bus.glitch_ignore_cnt = 7;
  bus.flags.enable_internal_pullup = true;
  ESP_ERROR_CHECK(i2c_new_master_bus(&bus, &g_i2c));

  esp_lcd_panel_io_i2c_config_t io_cfg = ESP_LCD_TOUCH_IO_I2C_GT911_CONFIG();
  io_cfg.scl_speed_hz = 400000;
  esp_lcd_touch_config_t tp = {};
  tp.x_max = kWidth;
  tp.y_max = kHeight;
  tp.rst_gpio_num = kPinTouchReset;
  tp.int_gpio_num = kPinTouchInt;
  tp.driver_data = &io_cfg.dev_addr;
  esp_lcd_panel_io_handle_t io = nullptr;
  ESP_ERROR_CHECK(esp_lcd_new_panel_io_i2c(g_i2c, &io_cfg, &io));
  if (esp_lcd_touch_new_i2c_gt911(io, &tp, &g_touch) != ESP_OK) {
    io_cfg.dev_addr = ESP_LCD_TOUCH_IO_I2C_GT911_ADDRESS_BACKUP;
    ESP_ERROR_CHECK(esp_lcd_new_panel_io_i2c(g_i2c, &io_cfg, &io));
    ESP_ERROR_CHECK(esp_lcd_touch_new_i2c_gt911(io, &tp, &g_touch));
  }
  ESP_LOGI(kTag, "gt911 adresse 0x%02x", unsigned(io_cfg.dev_addr));
}

// Écran EK79007 : DSI 2 voies à 900 Mb/s, DPI 51 MHz, RGB565, DMA 2D.
void panel() {
  esp_lcd_dsi_bus_config_t bus = {};
  bus.bus_id = 0;
  bus.num_data_lanes = 2;
  bus.phy_clk_src = MIPI_DSI_PHY_CLK_SRC_DEFAULT;
  bus.lane_bit_rate_mbps = 900;
  ESP_ERROR_CHECK(esp_lcd_new_dsi_bus(&bus, &g_dsi));
  esp_lcd_dbi_io_config_t dbi = {};
  dbi.virtual_channel = 0;
  dbi.lcd_cmd_bits = 8;
  dbi.lcd_param_bits = 8;
  ESP_ERROR_CHECK(esp_lcd_new_panel_io_dbi(g_dsi, &dbi, &g_dbi));

  esp_lcd_dpi_panel_config_t dpi = {};
  dpi.dpi_clk_src = MIPI_DSI_DPI_CLK_SRC_DEFAULT;
  dpi.dpi_clock_freq_mhz = 51;
  dpi.virtual_channel = 0;
  dpi.num_fbs = 1;
  dpi.in_color_format = LCD_COLOR_FMT_RGB565;
  dpi.video_timing.h_size = kWidth;
  dpi.video_timing.v_size = kHeight;
  dpi.video_timing.hsync_back_porch = 160;
  dpi.video_timing.hsync_pulse_width = 70;
  dpi.video_timing.hsync_front_porch = 160;
  dpi.video_timing.vsync_back_porch = 23;
  dpi.video_timing.vsync_pulse_width = 10;
  dpi.video_timing.vsync_front_porch = 12;
  ek79007_vendor_config_t vendor = {};
  vendor.mipi_config.dsi_bus = g_dsi;
  vendor.mipi_config.dpi_config = &dpi;
  esp_lcd_panel_dev_config_t dev = {};
  dev.reset_gpio_num = GPIO_NUM_NC;
  dev.rgb_ele_order = LCD_RGB_ELEMENT_ORDER_RGB;
  dev.bits_per_pixel = 16;
  dev.vendor_config = &vendor;
  ESP_ERROR_CHECK(esp_lcd_new_panel_ek79007(g_dbi, &dev, &g_panel));
  ESP_ERROR_CHECK(esp_lcd_panel_reset(g_panel));
  ESP_ERROR_CHECK(esp_lcd_panel_init(g_panel));
  ESP_ERROR_CHECK(esp_lcd_dpi_panel_enable_dma2d(g_panel));
}

// LVGL par esp_lvgl_port : sa tâche appelle lv_timer_handler ; deux tampons
// plein écran en PSRAM ; swap_bytes = false (un écran DSI lit le tampon tel
// quel : avec true, les couleurs sortent fausses, essai S3).
void lvgl() {
  lvgl_port_cfg_t cfg = ESP_LVGL_PORT_INIT_CONFIG();
  cfg.task_priority = configMAX_PRIORITIES - 4;
  cfg.task_stack = 16384;
  cfg.task_affinity = -1;
  cfg.task_max_sleep_ms = 10;
  cfg.timer_period_ms = 5;
  ESP_ERROR_CHECK(lvgl_port_init(&cfg));

  lvgl_port_display_cfg_t d = {};
  d.io_handle = g_dbi;
  d.panel_handle = g_panel;
  d.control_handle = g_panel;
  d.buffer_size = kWidth * kHeight * 2;
  d.double_buffer = true;
  d.hres = kWidth;
  d.vres = kHeight;
  d.color_format = LV_COLOR_FORMAT_RGB565;
  d.flags.buff_spiram = true;
  d.flags.sw_rotate = true;
  d.flags.swap_bytes = false;
  lvgl_port_display_dsi_cfg_t dsi = {};
  dsi.flags.avoid_tearing = false;
  lv_display_t* disp = lvgl_port_add_disp_dsi(&d, &dsi);
  if (!disp) ESP_ERROR_CHECK(ESP_FAIL);
  // Carte montée dans l'autre sens : image tournée de 180°.
  // L'EK79007 en DPI ne sait pas se retourner, d'où sw_rotate : esp_lvgl_port
  // tourne chaque zone dessinée dans son tampon de rotation avant l'envoi.
  // LVGL tourne aussi les points du tactile (lv_display_rotate_point) : les
  // coordonnées vues par l'interface restent celles de l'écran.
  lvgl_port_lock(0);
  lv_display_set_rotation(disp, LV_DISPLAY_ROTATION_180);
  lvgl_port_unlock();
  lvgl_port_touch_cfg_t t = {};
  t.disp = disp;
  t.handle = g_touch;
  if (!lvgl_port_add_touch(&t)) ESP_ERROR_CHECK(ESP_FAIL);
}

}  // namespace

void start() {
  power();
  touch();
  panel();
  lvgl();
  backlight(100);
}

// Rétroéclairage : LEDC 30 kHz sur 11 bits (réglage de l'essai : 0 éteint,
// puis 200 + 18 par point de pourcentage).
void backlight(uint8_t percent) {
  if (percent > 100) percent = 100;
  uint32_t duty = percent ? uint32_t(percent) * 18 + 200 : 0;
  if (!g_backlight_ready) {
    ledc_timer_config_t t = {};
    t.speed_mode = LEDC_LOW_SPEED_MODE;
    t.duty_resolution = LEDC_TIMER_11_BIT;
    t.timer_num = LEDC_TIMER_0;
    t.freq_hz = 30000;
    t.clk_cfg = LEDC_USE_PLL_DIV_CLK;
    ESP_ERROR_CHECK(ledc_timer_config(&t));
    ledc_channel_config_t c = {};
    c.gpio_num = kPinBacklight;
    c.speed_mode = LEDC_LOW_SPEED_MODE;
    c.channel = LEDC_CHANNEL_0;
    c.timer_sel = LEDC_TIMER_0;
    c.duty = duty;
    ESP_ERROR_CHECK(ledc_channel_config(&c));
    g_backlight_ready = true;
    return;
  }
  ESP_ERROR_CHECK(ledc_set_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0, duty));
  ESP_ERROR_CHECK(ledc_update_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0));
}

std::string display_id() {
  uint8_t mac[6] = {};
  esp_efuse_mac_get_default(mac);
  char id[24];
  std::snprintf(id, sizeof id, "crowpanel-%02x%02x%02x%02x", mac[2], mac[3], mac[4], mac[5]);
  return id;
}

}  // namespace board
