// Essai S3 : allumage du CrowPanel Advanced 10.1" (ESP32-P4), code jetable.
// Écran MIPI-DSI EK79007 1024x600 + tactile GT911 + LVGL 9 via esp_lvgl_port,
// lignes sur la console série dans les deux sens.
// Réglages repris des exemples Elecrow V1.2 (Lesson09), portés en ESP-IDF 6.1 / LVGL 9.5.
// Compilation : idf.py (voir docs/essais/crowpanel-p4.md).
#include <stdio.h>
#include <string.h>
#include <stdlib.h>
#include "esp_timer.h"
#include "freertos/FreeRTOS.h"
#include "freertos/task.h"
#include "esp_log.h"
#include "esp_err.h"
#include "esp_chip_info.h"
#include "esp_psram.h"
#include "esp_idf_version.h"
#include "esp_ldo_regulator.h"
#include "driver/gpio.h"
#include "driver/ledc.h"
#include "driver/i2c_master.h"
#include "esp_lcd_mipi_dsi.h"
#include "esp_lcd_panel_ops.h"
#include "esp_lcd_panel_io.h"
#include "esp_lcd_ek79007.h"
#include "esp_lcd_touch_gt911.h"
#include "esp_lvgl_port.h"
#include "lvgl.h"
#if CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG
#include "driver/usb_serial_jtag.h"
#include "driver/usb_serial_jtag_vfs.h"
#else
#include "driver/uart.h"
#include "driver/uart_vfs.h"
#endif

static const char *TAG = "essai";

#define H_RES 1024
#define V_RES 600
#define PIN_BACKLIGHT 31
#define PIN_I2C_SDA 45
#define PIN_I2C_SCL 46
#define PIN_TOUCH_RST 40
#define PIN_TOUCH_INT 42

static esp_ldo_channel_handle_t ldo3, ldo4;
static i2c_master_bus_handle_t i2c_bus;
static esp_lcd_touch_handle_t touch;
static esp_lcd_dsi_bus_handle_t dsi_bus;
static esp_lcd_panel_io_handle_t dbi_io;
static esp_lcd_panel_handle_t panel;
static lv_display_t *disp;

static lv_obj_t *label_touch;
static lv_obj_t *label_rx;
static lv_obj_t *label_count;
static lv_obj_t *label_fingers;
#define MAX_FINGERS CONFIG_ESP_LCD_TOUCH_MAX_POINTS
static lv_obj_t *dots[MAX_FINGERS];
static uint8_t fingers_shown;
static int taps;

static void backlight(uint32_t percent)
{
    const gpio_config_t io = {.pin_bit_mask = 1ULL << PIN_BACKLIGHT, .mode = GPIO_MODE_OUTPUT};
    ESP_ERROR_CHECK(gpio_config(&io));
    const ledc_timer_config_t t = {
        .clk_cfg = LEDC_USE_PLL_DIV_CLK, .duty_resolution = LEDC_TIMER_11_BIT,
        .freq_hz = 30000, .speed_mode = LEDC_LOW_SPEED_MODE, .timer_num = LEDC_TIMER_0,
    };
    ESP_ERROR_CHECK(ledc_timer_config(&t));
    const ledc_channel_config_t c = {
        .gpio_num = PIN_BACKLIGHT, .speed_mode = LEDC_LOW_SPEED_MODE, .channel = LEDC_CHANNEL_0,
        .timer_sel = LEDC_TIMER_0, .duty = percent ? percent * 18 + 200 : 0,
    };
    ESP_ERROR_CHECK(ledc_channel_config(&c));
}

static int64_t raw_last_us;
static int raw_x = -1000, raw_y = -1000;
// Trace brute du pilote GT911, appelée dans la tâche LVGL (verrou tenu) à chaque lecture :
// un message par nouvel appui (trou > 150 ms ou saut > 80 px) et à chaque changement
// du nombre de doigts ; une pastille suit chaque doigt.
static void touch_raw(esp_lcd_touch_handle_t tp, uint16_t *x, uint16_t *y, uint16_t *strength,
                      uint8_t *n, uint8_t max)
{
    (void)tp; (void)strength; (void)max;
    int64_t now = esp_timer_get_time();
    // En mode événement, le GT911 ne signale pas toujours le relâché : 150 ms sans lecture = levé.
    uint8_t count = *n;
    if (count != fingers_shown) {
        printf("fingers %u", count);
        for (int i = 0; i < count; i++) printf(" (%u,%u)", x[i], y[i]);
        printf("\n");
        fingers_shown = count;
        if (label_fingers) lv_label_set_text_fmt(label_fingers, "Doigts : %u", count);
    }
    for (int i = 0; i < MAX_FINGERS && dots[i]; i++) {
        if (i < count) {
            lv_obj_set_pos(dots[i], x[i] - 30, y[i] - 30);
            lv_obj_remove_flag(dots[i], LV_OBJ_FLAG_HIDDEN);
        } else {
            lv_obj_add_flag(dots[i], LV_OBJ_FLAG_HIDDEN);
        }
    }
    if (count == 0) return;
    if (now - raw_last_us > 150000 || abs(x[0] - raw_x) > 80 || abs(y[0] - raw_y) > 80) {
        printf("raw x=%u y=%u n=%u\n", x[0], y[0], count);
        raw_x = x[0]; raw_y = y[0];
    }
    raw_last_us = now;
}

// Le relâché manque parfois : sans lecture depuis 200 ms, on considère tous les doigts levés.
static void fingers_timeout(lv_timer_t *t)
{
    (void)t;
    if (fingers_shown && esp_timer_get_time() - raw_last_us > 200000) {
        uint8_t none = 0;
        touch_raw(NULL, NULL, NULL, NULL, &none, 0);
    }
}

static void touch_init(void)
{
    const i2c_master_bus_config_t bus = {
        .i2c_port = 0, .sda_io_num = PIN_I2C_SDA, .scl_io_num = PIN_I2C_SCL,
        .clk_source = I2C_CLK_SRC_DEFAULT, .glitch_ignore_cnt = 7,
        .flags.enable_internal_pullup = true,
    };
    ESP_ERROR_CHECK(i2c_new_master_bus(&bus, &i2c_bus));

    esp_lcd_panel_io_i2c_config_t io_cfg = ESP_LCD_TOUCH_IO_I2C_GT911_CONFIG();
    io_cfg.scl_speed_hz = 400000;
    esp_lcd_touch_config_t tp_cfg = {
        .x_max = H_RES, .y_max = V_RES,
        .rst_gpio_num = PIN_TOUCH_RST, .int_gpio_num = PIN_TOUCH_INT,
        .process_coordinates = touch_raw,
    };
    tp_cfg.driver_data = &io_cfg.dev_addr;
    esp_lcd_panel_io_handle_t io;
    ESP_ERROR_CHECK(esp_lcd_new_panel_io_i2c(i2c_bus, &io_cfg, &io));
    if (esp_lcd_touch_new_i2c_gt911(io, &tp_cfg, &touch) != ESP_OK) {
        // Le GT911 a deux adresses possibles selon la séquence de reset.
        io_cfg.dev_addr = ESP_LCD_TOUCH_IO_I2C_GT911_ADDRESS_BACKUP;
        ESP_ERROR_CHECK(esp_lcd_new_panel_io_i2c(i2c_bus, &io_cfg, &io));
        ESP_ERROR_CHECK(esp_lcd_touch_new_i2c_gt911(io, &tp_cfg, &touch));
    }
    printf("# gt911 adresse 0x%02x\n", (unsigned)io_cfg.dev_addr);
}

static void panel_init(void)
{
    const esp_lcd_dsi_bus_config_t bus = {
        .bus_id = 0, .num_data_lanes = 2,
        .phy_clk_src = MIPI_DSI_PHY_CLK_SRC_DEFAULT, .lane_bit_rate_mbps = 900,
    };
    ESP_ERROR_CHECK(esp_lcd_new_dsi_bus(&bus, &dsi_bus));
    const esp_lcd_dbi_io_config_t dbi = {.virtual_channel = 0, .lcd_cmd_bits = 8, .lcd_param_bits = 8};
    ESP_ERROR_CHECK(esp_lcd_new_panel_io_dbi(dsi_bus, &dbi, &dbi_io));
    const esp_lcd_dpi_panel_config_t dpi = {
        .dpi_clk_src = MIPI_DSI_DPI_CLK_SRC_DEFAULT, .dpi_clock_freq_mhz = 51,
        .virtual_channel = 0, .num_fbs = 1,
        .in_color_format = LCD_COLOR_FMT_RGB565,
        .video_timing = {
            .h_size = H_RES, .v_size = V_RES,
            .hsync_back_porch = 160, .hsync_pulse_width = 70, .hsync_front_porch = 160,
            .vsync_back_porch = 23, .vsync_pulse_width = 10, .vsync_front_porch = 12,
        },
    };
    ek79007_vendor_config_t vendor = {.mipi_config = {.dsi_bus = dsi_bus, .dpi_config = &dpi}};
    const esp_lcd_panel_dev_config_t dev = {
        .reset_gpio_num = -1, .rgb_ele_order = LCD_RGB_ELEMENT_ORDER_RGB,
        .bits_per_pixel = 16, .vendor_config = &vendor,
    };
    ESP_ERROR_CHECK(esp_lcd_new_panel_ek79007(dbi_io, &dev, &panel));
    ESP_ERROR_CHECK(esp_lcd_panel_reset(panel));
    ESP_ERROR_CHECK(esp_lcd_panel_init(panel));
    // DMA 2D pour copier les tampons LVGL vers l'écran (s'active après création en IDF 6).
    ESP_ERROR_CHECK(esp_lcd_dpi_panel_enable_dma2d(panel));
}

static void lvgl_init(void)
{
    const lvgl_port_cfg_t cfg = {
        .task_priority = configMAX_PRIORITIES - 4, .task_stack = 16384,
        .task_affinity = -1, .task_max_sleep_ms = 10, .timer_period_ms = 5,
    };
    ESP_ERROR_CHECK(lvgl_port_init(&cfg));
    const lvgl_port_display_cfg_t d = {
        .io_handle = dbi_io, .panel_handle = panel, .control_handle = panel,
        .buffer_size = H_RES * V_RES * 2, .double_buffer = true,
        .hres = H_RES, .vres = V_RES, .color_format = LV_COLOR_FORMAT_RGB565,
        .flags = {.buff_spiram = true, .sw_rotate = true, .swap_bytes = false},
    };
    const lvgl_port_display_dsi_cfg_t dsi = {.flags = {.avoid_tearing = false}};
    disp = lvgl_port_add_disp_dsi(&d, &dsi);
    assert(disp);
    const lvgl_port_touch_cfg_t t = {.disp = disp, .handle = touch};
    assert(lvgl_port_add_touch(&t));
}

static void on_screen_touch(lv_event_t *e)
{
    lv_indev_t *indev = lv_indev_active();
    if (!indev) return;
    lv_point_t p;
    lv_indev_get_point(indev, &p);
    const char *what = lv_event_get_code(e) == LV_EVENT_PRESSED ? "appui" : "relache";
    lv_label_set_text_fmt(label_touch, "Toucher : %s x=%d y=%d", what, (int)p.x, (int)p.y);
    printf("touch %s x=%d y=%d\n", what, (int)p.x, (int)p.y);
}

static void on_button(lv_event_t *e)
{
    (void)e;
    taps++;
    lv_label_set_text_fmt(label_count, "Bouton : %d", taps);
    printf("button %d\n", taps);
}

static lv_obj_t *swatch(lv_obj_t *parent, uint32_t rgb, const char *name, int x)
{
    lv_obj_t *r = lv_obj_create(parent);
    lv_obj_remove_style_all(r);
    lv_obj_set_size(r, 180, 90);
    lv_obj_set_style_bg_opa(r, LV_OPA_COVER, 0);
    lv_obj_set_style_bg_color(r, lv_color_hex(rgb), 0);
    lv_obj_align(r, LV_ALIGN_BOTTOM_LEFT, x, -20);
    lv_obj_t *l = lv_label_create(r);
    lv_label_set_text(l, name);
    lv_obj_set_style_text_color(l, lv_color_hex(rgb == 0xFFFFFF ? 0x000000 : 0xFFFFFF), 0);
    lv_obj_center(l);
    return r;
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
    lv_obj_t *title = lv_label_create(scr);
    lv_obj_set_style_text_font(title, &lv_font_montserrat_48, 0);
    lv_label_set_text(title, "Agent Beacon - essai CrowPanel");
    lv_obj_align(title, LV_ALIGN_TOP_MID, 0, 24);

    lv_obj_t *info = lv_label_create(scr);
    lv_obj_set_style_text_font(info, &lv_font_montserrat_24, 0);
    lv_label_set_text_fmt(info, "ESP-IDF %s  -  P4 rev v%d.%d  -  PSRAM %u Mo  -  LVGL %d.%d.%d",
                          esp_get_idf_version(), chip.revision / 100, chip.revision % 100,
                          (unsigned)(esp_psram_get_size() >> 20),
                          LVGL_VERSION_MAJOR, LVGL_VERSION_MINOR, LVGL_VERSION_PATCH);
    lv_obj_align(info, LV_ALIGN_TOP_MID, 0, 96);

    label_touch = lv_label_create(scr);
    lv_obj_set_style_text_font(label_touch, &lv_font_montserrat_24, 0);
    lv_label_set_text(label_touch, "Toucher : -");
    lv_obj_align(label_touch, LV_ALIGN_TOP_LEFT, 40, 170);

    label_rx = lv_label_create(scr);
    lv_obj_set_style_text_font(label_rx, &lv_font_montserrat_24, 0);
    lv_label_set_long_mode(label_rx, LV_LABEL_LONG_DOT);
    lv_obj_set_size(label_rx, 940, 32);
    lv_label_set_text(label_rx, "Serie recue : -");
    lv_obj_align(label_rx, LV_ALIGN_TOP_LEFT, 40, 215);

    lv_obj_t *btn = lv_button_create(scr);
    lv_obj_set_size(btn, 300, 110);
    lv_obj_align(btn, LV_ALIGN_TOP_RIGHT, -40, 270);
    lv_obj_add_event_cb(btn, on_button, LV_EVENT_CLICKED, NULL);
    lv_obj_t *bl = lv_label_create(btn);
    lv_obj_set_style_text_font(bl, &lv_font_montserrat_24, 0);
    lv_label_set_text(bl, "Appuie ici");
    lv_obj_center(bl);

    label_count = lv_label_create(scr);
    lv_obj_set_style_text_font(label_count, &lv_font_montserrat_48, 0);
    lv_label_set_text(label_count, "Bouton : 0");
    lv_obj_align(label_count, LV_ALIGN_TOP_LEFT, 40, 300);

    label_fingers = lv_label_create(scr);
    lv_obj_set_style_text_font(label_fingers, &lv_font_montserrat_48, 0);
    lv_label_set_text(label_fingers, "Doigts : 0");
    lv_obj_align(label_fingers, LV_ALIGN_TOP_LEFT, 40, 370);

    static const uint32_t dot_colors[] = {0xFFB000, 0x00E0FF, 0xFF4FD8, 0x9DFF00, 0xFFFFFF};
    for (int i = 0; i < MAX_FINGERS; i++) {
        dots[i] = lv_obj_create(scr);
        lv_obj_remove_style_all(dots[i]);
        lv_obj_set_size(dots[i], 60, 60);
        lv_obj_set_style_radius(dots[i], LV_RADIUS_CIRCLE, 0);
        lv_obj_set_style_bg_opa(dots[i], LV_OPA_70, 0);
        lv_obj_set_style_bg_color(dots[i], lv_color_hex(dot_colors[i % 5]), 0);
        lv_obj_remove_flag(dots[i], LV_OBJ_FLAG_CLICKABLE);
        lv_obj_add_flag(dots[i], LV_OBJ_FLAG_HIDDEN | LV_OBJ_FLAG_FLOATING);
        lv_obj_t *l = lv_label_create(dots[i]);
        lv_label_set_text_fmt(l, "%d", i + 1);
        lv_obj_set_style_text_color(l, lv_color_hex(0x000000), 0);
        lv_obj_center(l);
    }

    // Couleurs pures : vérifie l'ordre RGB et les lignes de données (problème signalé en V1.1).
    swatch(scr, 0xFF0000, "Rouge", 40);
    swatch(scr, 0x00FF00, "Vert", 280);
    swatch(scr, 0x0000FF, "Bleu", 520);
    swatch(scr, 0xFFFFFF, "Blanc", 760);
    for (int i = 0; i < MAX_FINGERS; i++) lv_obj_move_foreground(dots[i]);
    lv_timer_create(fingers_timeout, 100, NULL);
}

static void console_init(void)
{
#if CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG
    usb_serial_jtag_driver_config_t c = USB_SERIAL_JTAG_DRIVER_CONFIG_DEFAULT();
    c.rx_buffer_size = 8192;
    ESP_ERROR_CHECK(usb_serial_jtag_driver_install(&c));
    usb_serial_jtag_vfs_use_driver();
#else
    ESP_ERROR_CHECK(uart_driver_install(CONFIG_ESP_CONSOLE_UART_NUM, 8192, 0, 0, NULL, 0));
    uart_vfs_dev_use_driver(CONFIG_ESP_CONSOLE_UART_NUM);
#endif
    setvbuf(stdin, NULL, _IONBF, 0);
}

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
        printf("# recu %u octets: %s\n", (unsigned)strlen(line), line);
        if (lvgl_port_lock(0)) {
            lv_label_set_text_fmt(label_rx, "Serie recue : %s", line);
            lvgl_port_unlock();
        }
    }
}

void app_main(void)
{
    // LDO3 2,5 V : PHY MIPI-DSI ; LDO4 3,3 V : comme l'exemple Elecrow.
    const esp_ldo_channel_config_t l3 = {.chan_id = 3, .voltage_mv = 2500};
    ESP_ERROR_CHECK(esp_ldo_acquire_channel(&l3, &ldo3));
    const esp_ldo_channel_config_t l4 = {.chan_id = 4, .voltage_mv = 3300};
    ESP_ERROR_CHECK(esp_ldo_acquire_channel(&l4, &ldo4));

    touch_init();
    panel_init();
    lvgl_init();
    if (lvgl_port_lock(0)) {
        build_ui();
        lvgl_port_unlock();
    }
    backlight(100);
    console_init();
    printf("# pret (essai crowpanel, idf %s)\n", esp_get_idf_version());
    xTaskCreate(rx_task, "rx", 4096, NULL, 5, NULL);

    for (int n = 0;; n++) {
        vTaskDelay(pdMS_TO_TICKS(5000));
        printf("# tick %d heap=%u psram=%u\n", n,
               (unsigned)heap_caps_get_free_size(MALLOC_CAP_INTERNAL),
               (unsigned)heap_caps_get_free_size(MALLOC_CAP_SPIRAM));
    }
    ESP_LOGI(TAG, "jamais");
}
