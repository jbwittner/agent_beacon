// Essai S4 : écran rond Waveshare ESP32-S3-Touch-LCD-2.1 en ESP-IDF 6.1 + LVGL 9.5, code jetable.
// Pilotes portés de l'exemple Arduino Waveshare (firmware/src/board/drivers) :
// extenseur TCA9554 (reset écran et tactile, CS de l'écran, buzzer), ST7701 initialisé
// en SPI 3 fils puis en RGB 16 bits, tactile CST820, rétroéclairage MLI, console USB.
// Compilation : idf.py (voir docs/essais/rond-s3.md).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "freertos/FreeRTOS.h"
#include "freertos/task.h"
#include "esp_log.h"
#include "esp_err.h"
#include "esp_chip_info.h"
#include "esp_psram.h"
#include "esp_idf_version.h"
#include "esp_timer.h"
#include "driver/gpio.h"
#include "driver/ledc.h"
#include "driver/i2c_master.h"
#include "driver/spi_master.h"
#include "esp_lcd_panel_ops.h"
#include "esp_lcd_panel_rgb.h"
#include "esp_lvgl_port.h"
#include "lvgl.h"
#include "driver/usb_serial_jtag.h"
#include "driver/usb_serial_jtag_vfs.h"

#define RES 480
#define PIN_BACKLIGHT 6
#define PIN_I2C_SDA 15
#define PIN_I2C_SCL 7
#define PIN_SPI_CLK 2
#define PIN_SPI_MOSI 1
#define TCA9554_ADDR 0x20
#define CST820_ADDR 0x15

// Sorties de l'extenseur (bits 0 à 7 = EXIO1 à EXIO8).
#define EXIO_LCD_RST 0
#define EXIO_TOUCH_RST 1
#define EXIO_LCD_CS 2
#define EXIO_SD_CS 3
#define EXIO_BUZZER 7

static i2c_master_dev_handle_t tca, cst;
static uint8_t tca_out = 0xFF;
static spi_device_handle_t spi;
static esp_lcd_panel_handle_t panel;
static lv_display_t *disp;

static lv_obj_t *label_touch, *label_rx, *label_count, *dot;
static int taps;

// ---------------------------------------------------------------- extenseur TCA9554

static void tca_write(uint8_t reg, uint8_t val)
{
    uint8_t buf[2] = {reg, val};
    ESP_ERROR_CHECK(i2c_master_transmit(tca, buf, 2, 100));
}

static void exio(int bit, int level)
{
    tca_out = level ? (tca_out | (1u << bit)) : (tca_out & ~(1u << bit));
    tca_write(0x01, tca_out);
}

static void i2c_init(void)
{
    i2c_master_bus_handle_t bus;
    const i2c_master_bus_config_t b = {
        .i2c_port = 0, .sda_io_num = PIN_I2C_SDA, .scl_io_num = PIN_I2C_SCL,
        .clk_source = I2C_CLK_SRC_DEFAULT, .glitch_ignore_cnt = 7,
        .flags.enable_internal_pullup = true,
    };
    ESP_ERROR_CHECK(i2c_new_master_bus(&b, &bus));
    const i2c_device_config_t t = {.dev_addr_length = I2C_ADDR_BIT_LEN_7, .device_address = TCA9554_ADDR, .scl_speed_hz = 400000};
    ESP_ERROR_CHECK(i2c_master_bus_add_device(bus, &t, &tca));
    const i2c_device_config_t c = {.dev_addr_length = I2C_ADDR_BIT_LEN_7, .device_address = CST820_ADDR, .scl_speed_hz = 400000};
    ESP_ERROR_CHECK(i2c_master_bus_add_device(bus, &c, &cst));
    // Toutes les broches en sortie, buzzer éteint, CS de l'écran et de la carte SD au repos (haut).
    tca_out = 0xFF & ~(1u << EXIO_BUZZER);
    tca_write(0x01, tca_out);
    tca_write(0x03, 0x00);
}

// ---------------------------------------------------------------- buzzer (EXIO8, actif)

static esp_timer_handle_t buzzer_timer;
static void buzzer_off(void *arg) { (void)arg; exio(EXIO_BUZZER, 0); }

static void beep(int ms)
{
    exio(EXIO_BUZZER, 1);
    esp_timer_stop(buzzer_timer);
    esp_timer_start_once(buzzer_timer, (uint64_t)ms * 1000);
    printf("beep %d ms\n", ms);
}

// ---------------------------------------------------------------- ST7701

static void lcd_cmd(uint8_t cmd, const uint8_t *data, int n)
{
    spi_transaction_t t = {.cmd = 0, .addr = cmd};
    ESP_ERROR_CHECK(spi_device_transmit(spi, &t));
    for (int i = 0; i < n; i++) {
        spi_transaction_t d = {.cmd = 1, .addr = data[i]};
        ESP_ERROR_CHECK(spi_device_transmit(spi, &d));
    }
}

#define CMD(c, ...) do { static const uint8_t d_[] = {__VA_ARGS__}; lcd_cmd(c, d_, sizeof d_); } while (0)
#define CMD0(c) lcd_cmd(c, NULL, 0)

// Séquence d'initialisation reprise telle quelle de Display_ST7701.cpp (Waveshare).
static void st7701_init(void)
{
    exio(EXIO_LCD_RST, 0); vTaskDelay(pdMS_TO_TICKS(10));
    exio(EXIO_LCD_RST, 1); vTaskDelay(pdMS_TO_TICKS(50));

    const spi_bus_config_t bus = {
        .mosi_io_num = PIN_SPI_MOSI, .miso_io_num = -1, .sclk_io_num = PIN_SPI_CLK,
        .quadwp_io_num = -1, .quadhd_io_num = -1, .max_transfer_sz = 64,
    };
    ESP_ERROR_CHECK(spi_bus_initialize(SPI2_HOST, &bus, SPI_DMA_CH_AUTO));
    const spi_device_interface_config_t dev = {
        .command_bits = 1, .address_bits = 8, .mode = 0,
        .clock_speed_hz = 40000000, .spics_io_num = -1, .queue_size = 1,
    };
    ESP_ERROR_CHECK(spi_bus_add_device(SPI2_HOST, &dev, &spi));

    exio(EXIO_LCD_CS, 0); vTaskDelay(pdMS_TO_TICKS(10));
    CMD(0xFF, 0x77, 0x01, 0x00, 0x00, 0x10);
    CMD(0xC0, 0x3B, 0x00);
    CMD(0xC1, 0x0B, 0x02);
    CMD(0xC2, 0x07, 0x02);
    CMD(0xCC, 0x10);
    CMD(0xCD, 0x08);
    CMD(0xB0, 0x00, 0x11, 0x16, 0x0e, 0x11, 0x06, 0x05, 0x09, 0x08, 0x21, 0x06, 0x13, 0x10, 0x29, 0x31, 0x18);
    CMD(0xB1, 0x00, 0x11, 0x16, 0x0e, 0x11, 0x07, 0x05, 0x09, 0x09, 0x21, 0x05, 0x13, 0x11, 0x2a, 0x31, 0x18);
    CMD(0xFF, 0x77, 0x01, 0x00, 0x00, 0x11);
    CMD(0xB0, 0x6d);
    CMD(0xB1, 0x37);
    CMD(0xB2, 0x81);
    CMD(0xB3, 0x80);
    CMD(0xB5, 0x43);
    CMD(0xB7, 0x85);
    CMD(0xB8, 0x20);
    CMD(0xC1, 0x78);
    CMD(0xC2, 0x78);
    CMD(0xD0, 0x88);
    CMD(0xE0, 0x00, 0x00, 0x02);
    CMD(0xE1, 0x03, 0xA0, 0x00, 0x00, 0x04, 0xA0, 0x00, 0x00, 0x00, 0x20, 0x20);
    CMD(0xE2, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00);
    CMD(0xE3, 0x00, 0x00, 0x11, 0x00);
    CMD(0xE4, 0x22, 0x00);
    CMD(0xE5, 0x05, 0xEC, 0xA0, 0xA0, 0x07, 0xEE, 0xA0, 0xA0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00);
    CMD(0xE6, 0x00, 0x00, 0x11, 0x00);
    CMD(0xE7, 0x22, 0x00);
    CMD(0xE8, 0x06, 0xED, 0xA0, 0xA0, 0x08, 0xEF, 0xA0, 0xA0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00);
    CMD(0xEB, 0x00, 0x00, 0x40, 0x40, 0x00, 0x00, 0x00);
    CMD(0xED, 0xFF, 0xFF, 0xFF, 0xBA, 0x0A, 0xBF, 0x45, 0xFF, 0xFF, 0x54, 0xFB, 0xA0, 0xAB, 0xFF, 0xFF, 0xFF);
    CMD(0xEF, 0x10, 0x0D, 0x04, 0x08, 0x3F, 0x1F);
    CMD(0xFF, 0x77, 0x01, 0x00, 0x00, 0x13);
    CMD(0xEF, 0x08);
    CMD(0xFF, 0x77, 0x01, 0x00, 0x00, 0x00);
    CMD(0x36, 0x00);
    CMD(0x3A, 0x66);
    CMD0(0x11);
    vTaskDelay(pdMS_TO_TICKS(480));
    CMD0(0x20);
    vTaskDelay(pdMS_TO_TICKS(120));
    CMD0(0x29);
    exio(EXIO_LCD_CS, 1); vTaskDelay(pdMS_TO_TICKS(10));
}

static void rgb_init(void)
{
    const esp_lcd_rgb_panel_config_t cfg = {
        .clk_src = LCD_CLK_SRC_DEFAULT,
        .timings = {
            .pclk_hz = 16 * 1000 * 1000, .h_res = RES, .v_res = RES,
            .hsync_pulse_width = 8, .hsync_back_porch = 10, .hsync_front_porch = 50,
            .vsync_pulse_width = 3, .vsync_back_porch = 8, .vsync_front_porch = 8,
        },
        .data_width = 16,
        .in_color_format = LCD_COLOR_FMT_RGB565,
        .num_fbs = 2,
        .bounce_buffer_size_px = 10 * RES,
        .dma_burst_size = 64,
        .hsync_gpio_num = 38, .vsync_gpio_num = 39, .de_gpio_num = 40, .pclk_gpio_num = 41,
        .disp_gpio_num = -1,
        .data_gpio_nums = {5, 45, 48, 47, 21, 14, 13, 12, 11, 10, 9, 46, 3, 8, 18, 17},
        .flags = {.fb_in_psram = true},
    };
    ESP_ERROR_CHECK(esp_lcd_new_rgb_panel(&cfg, &panel));
    ESP_ERROR_CHECK(esp_lcd_panel_reset(panel));
    ESP_ERROR_CHECK(esp_lcd_panel_init(panel));
}

static void backlight(uint32_t percent)
{
    const ledc_timer_config_t t = {
        .speed_mode = LEDC_LOW_SPEED_MODE, .duty_resolution = LEDC_TIMER_10_BIT,
        .timer_num = LEDC_TIMER_0, .freq_hz = 20000, .clk_cfg = LEDC_AUTO_CLK,
    };
    ESP_ERROR_CHECK(ledc_timer_config(&t));
    const ledc_channel_config_t c = {
        .gpio_num = PIN_BACKLIGHT, .speed_mode = LEDC_LOW_SPEED_MODE, .channel = LEDC_CHANNEL_0,
        .timer_sel = LEDC_TIMER_0, .duty = percent * 1023 / 100,
    };
    ESP_ERROR_CHECK(ledc_channel_config(&c));
}

// ---------------------------------------------------------------- CST820

static void touch_init(void)
{
    exio(EXIO_TOUCH_RST, 0); vTaskDelay(pdMS_TO_TICKS(10));
    exio(EXIO_TOUCH_RST, 1); vTaskDelay(pdMS_TO_TICKS(50));
    const uint8_t no_sleep[2] = {0xFE, 0xFF};  // pas de mise en veille automatique
    ESP_ERROR_CHECK(i2c_master_transmit(cst, no_sleep, 2, 100));
    uint8_t reg = 0xA7, id[3] = {0};
    if (i2c_master_transmit_receive(cst, &reg, 1, id, 3, 100) == ESP_OK)
        printf("# cst820 chip=0x%02x proj=0x%02x fw=0x%02x\n", id[0], id[1], id[2]);
    else
        printf("# cst820 muet\n");
}

static int64_t raw_last_us;
static int raw_x = -1000, raw_y = -1000;

// Lecture du tactile par LVGL (tâche LVGL) : geste, nombre de points, X, Y.
static void touch_read(lv_indev_t *indev, lv_indev_data_t *data)
{
    (void)indev;
    uint8_t reg = 0x01, b[6];
    data->state = LV_INDEV_STATE_RELEASED;
    if (i2c_master_transmit_receive(cst, &reg, 1, b, 6, 50) != ESP_OK) return;
    int points = b[1];
    if (points == 0) {
        lv_obj_add_flag(dot, LV_OBJ_FLAG_HIDDEN);
        return;
    }
    int x = ((b[2] & 0x0F) << 8) | b[3];
    int y = ((b[4] & 0x0F) << 8) | b[5];
    data->point.x = x;
    data->point.y = y;
    data->state = LV_INDEV_STATE_PRESSED;
    lv_obj_set_pos(dot, x - 25, y - 25);
    lv_obj_remove_flag(dot, LV_OBJ_FLAG_HIDDEN);
    int64_t now = esp_timer_get_time();
    if (now - raw_last_us > 150000 || abs(x - raw_x) > 60 || abs(y - raw_y) > 60) {
        printf("raw x=%d y=%d n=%d geste=0x%02x\n", x, y, points, b[0]);
        raw_x = x; raw_y = y;
    }
    raw_last_us = now;
}

// ---------------------------------------------------------------- LVGL

static void lvgl_init(void)
{
    const lvgl_port_cfg_t cfg = {
        .task_priority = 4, .task_stack = 8192, .task_affinity = 0, /* même cœur que l interruption de l écran (créée dans app_main) */
        .task_max_sleep_ms = 500, .timer_period_ms = 5,
    };
    ESP_ERROR_CHECK(lvgl_port_init(&cfg));
    const lvgl_port_display_cfg_t d = {
        .panel_handle = panel, .buffer_size = RES * RES, .double_buffer = true,
        .hres = RES, .vres = RES, .color_format = LV_COLOR_FORMAT_RGB565,
        .flags = {.buff_spiram = true, .full_refresh = true},
    };
    const lvgl_port_display_rgb_cfg_t rgb = {.flags = {.bb_mode = true, .avoid_tearing = true}};
    disp = lvgl_port_add_disp_rgb(&d, &rgb);
    assert(disp);
    if (lvgl_port_lock(0)) {
        lv_indev_t *indev = lv_indev_create();
        lv_indev_set_type(indev, LV_INDEV_TYPE_POINTER);
        lv_indev_set_read_cb(indev, touch_read);
        lv_indev_set_display(indev, disp);
        lvgl_port_unlock();
    }
}

static void on_screen_touch(lv_event_t *e)
{
    lv_point_t p;
    lv_indev_get_point(lv_indev_active(), &p);
    const char *what = lv_event_get_code(e) == LV_EVENT_PRESSED ? "appui" : "relache";
    lv_label_set_text_fmt(label_touch, "%s x=%d y=%d", what, (int)p.x, (int)p.y);
    printf("touch %s x=%d y=%d\n", what, (int)p.x, (int)p.y);
}

static void on_button(lv_event_t *e)
{
    (void)e;
    taps++;
    lv_label_set_text_fmt(label_count, "Bip : %d", taps);
    printf("button %d\n", taps);
    beep(80);
}

static void swatch(lv_obj_t *parent, uint32_t rgb, int x)
{
    lv_obj_t *r = lv_obj_create(parent);
    lv_obj_remove_style_all(r);
    lv_obj_set_size(r, 60, 60);
    lv_obj_set_style_bg_opa(r, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(r, lv_color_hex(rgb), 0);
    lv_obj_align(r, LV_ALIGN_CENTER, x, 120);
}

static lv_obj_t *centered_label(lv_obj_t *scr, const lv_font_t *font, int y)
{
    lv_obj_t *l = lv_label_create(scr);
    lv_obj_set_style_text_font(l, font, 0);
    lv_obj_set_style_text_align(l, LV_TEXT_ALIGN_CENTER, 0);
    lv_obj_align(l, LV_ALIGN_CENTER, 0, y);
    return l;
}

static void build_ui(void)
{
    lv_obj_t *scr = lv_screen_active();
    lv_obj_set_style_bg_color(scr, lv_color_hex(0x10141c), 0);
    lv_obj_set_style_text_color(scr, lv_color_hex(0xE8E8E8), 0);
    lv_obj_add_event_cb(scr, on_screen_touch, LV_EVENT_PRESSED, NULL);
    lv_obj_add_event_cb(scr, on_screen_touch, LV_EVENT_RELEASED, NULL);

    esp_chip_info_t chip;
    esp_chip_info(&chip);
    lv_label_set_text(centered_label(scr, &lv_font_montserrat_24, -170), "Agent Beacon\nessai rond");
    lv_label_set_text_fmt(centered_label(scr, &lv_font_montserrat_14, -115),
                          "ESP-IDF %s - S3 rev v%d.%d\nPSRAM %u Mo - LVGL %d.%d.%d",
                          esp_get_idf_version(), chip.revision / 100, chip.revision % 100,
                          (unsigned)(esp_psram_get_size() >> 20),
                          LVGL_VERSION_MAJOR, LVGL_VERSION_MINOR, LVGL_VERSION_PATCH);
    label_touch = centered_label(scr, &lv_font_montserrat_24, -70);
    lv_label_set_text(label_touch, "Toucher : -");
    label_rx = centered_label(scr, &lv_font_montserrat_14, -35);
    lv_label_set_long_mode(label_rx, LV_LABEL_LONG_DOT);
    lv_obj_set_size(label_rx, 360, 20);
    lv_label_set_text(label_rx, "Serie recue : -");

    lv_obj_t *btn = lv_button_create(scr);
    lv_obj_set_size(btn, 200, 70);
    lv_obj_align(btn, LV_ALIGN_CENTER, 0, 20);
    lv_obj_add_event_cb(btn, on_button, LV_EVENT_CLICKED, NULL);
    lv_obj_t *bl = lv_label_create(btn);
    lv_obj_set_style_text_font(bl, &lv_font_montserrat_24, 0);
    lv_label_set_text(bl, "Bip");
    lv_obj_center(bl);
    label_count = centered_label(scr, &lv_font_montserrat_24, 70);
    lv_label_set_text(label_count, "Bip : 0");

    // Couleurs pures : rouge, vert, bleu, blanc (ordre RGB et octets).
    swatch(scr, 0xFF0000, -105);
    swatch(scr, 0x00FF00, -35);
    swatch(scr, 0x0000FF, 35);
    swatch(scr, 0xFFFFFF, 105);

    dot = lv_obj_create(scr);
    lv_obj_remove_style_all(dot);
    lv_obj_set_size(dot, 50, 50);
    lv_obj_set_style_radius(dot, LV_RADIUS_CIRCLE, 0);
    lv_obj_set_style_bg_opa(dot, LV_OPA_70, 0);
    lv_obj_set_style_bg_color(dot, lv_color_hex(0xFFB000), 0);
    lv_obj_remove_flag(dot, LV_OBJ_FLAG_CLICKABLE);
    lv_obj_add_flag(dot, LV_OBJ_FLAG_HIDDEN | LV_OBJ_FLAG_FLOATING);
}

// ---------------------------------------------------------------- console USB

static void rx_task(void *arg)
{
    (void)arg;
    static char line[1600];
    for (;;) {
        if (!fgets(line, sizeof line, stdin)) {
            vTaskDelay(pdMS_TO_TICKS(10));
            continue;
        }
        line[strcspn(line, "\r\n")] = 0;
        printf("# recu %u octets: %.60s\n", (unsigned)strlen(line), line);
        if (strncmp(line, "bip", 3) == 0) beep(atoi(line + 3) > 0 ? atoi(line + 3) : 80);
        if (lvgl_port_lock(0)) {
            lv_label_set_text_fmt(label_rx, "Serie recue : %s", line);
            lvgl_port_unlock();
        }
    }
}

void app_main(void)
{
    usb_serial_jtag_driver_config_t u = USB_SERIAL_JTAG_DRIVER_CONFIG_DEFAULT();
    u.rx_buffer_size = 8192;
    ESP_ERROR_CHECK(usb_serial_jtag_driver_install(&u));
    usb_serial_jtag_vfs_use_driver();
    setvbuf(stdin, NULL, _IONBF, 0);

    const esp_timer_create_args_t bt = {.callback = buzzer_off, .name = "buzzer"};
    ESP_ERROR_CHECK(esp_timer_create(&bt, &buzzer_timer));

    i2c_init();
    st7701_init();
    rgb_init();
    touch_init();
    lvgl_init();
    if (lvgl_port_lock(0)) {
        build_ui();
        lvgl_port_unlock();
    }
    backlight(80);
    printf("# pret (essai rond, idf %s)\n", esp_get_idf_version());
    xTaskCreate(rx_task, "rx", 4096, NULL, 5, NULL);

    for (int n = 0;; n++) {
        vTaskDelay(pdMS_TO_TICKS(5000));
        printf("# tick %d heap=%u psram=%u\n", n,
               (unsigned)heap_caps_get_free_size(MALLOC_CAP_INTERNAL),
               (unsigned)heap_caps_get_free_size(MALLOC_CAP_SPIRAM));
    }
}
