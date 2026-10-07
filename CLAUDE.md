# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

"Objet quotas": firmware for a Waveshare ESP32-S3-Touch-LCD-2.1 (round 480×480 ST7701 RGB panel, CST820 touch, 8 MB OPI PSRAM, 16 MB flash). A Mac companion app (not in this repo) drives the board over USB serial: it pushes Claude Code / opencode quota levels and session alerts, and the board renders them with LVGL. Code comments and UI strings are in French — keep that convention.

## Commands

PlatformIO project; `platformio.ini` sits at the repo root, sources live under `firmware/` (`src_dir`/`include_dir` are remapped). Single env: `waveshare_21`. Uses the pioarduino platform (Arduino-ESP32 3.x), not the stock espressif32 platform.

```bash
pio run                       # build
pio run -t upload             # flash over USB
pio device monitor            # serial monitor, 115200, with esp32_exception_decoder
pio run -t upload -t monitor  # flash then monitor
```

No tests or linter. Library versions are pinned on purpose (`lvgl@8.3.10`, `ArduinoJson@7.4.2`) — LVGL code is v8 API, don't use v9 calls.

## Serial protocol (USB CDC, 115200)

One JSON object per line, newline-terminated, max 511 bytes. Host → board:

- `{"q5h":0.62,"qweek":0.35,"reset":"14:30"}` — quotas as 0.0–1.0 (fields optional, applied independently)
- `{"alert":{"tool":"cc"|"oc","session":"name"}}` — shows full-screen pulsing alert (orange for Claude Code, purple for opencode)
- `{"clear":true}` — hides alert

Board → host: `{"t":"ack"}` when the alert is touched; every line starting with `#` is a log the host must ignore. No valid message for `OFFLINE_TIMEOUT_MS` (60 s) → UI greys out as "hors ligne"; host is expected to send at least every 10 s.

## Architecture

- `firmware/src/main.cpp` is the only application code: UI construction (`build_ui`), protocol parsing (`read_serial` → `apply`), and offline handling. Everything else in `firmware/src/` is Waveshare's `01_LVGL_Arduino` demo drivers, kept intentionally unchanged — prefer adding logic to `main.cpp` over editing drivers.
- Threading: `loop()` on core 1 polls serial and calls `Lvgl_Loop()` (`lv_timer_handler`); all LVGL calls must stay on this task (LVGL is not thread-safe). `Driver_Loop` runs as a FreeRTOS task pinned to core 0 polling IMU/RTC/battery. LVGL tick comes from an `esp_timer` (`LV_TICK_CUSTOM 0`).
- Display: LVGL draw buffers are the RGB panel's two PSRAM frame buffers (`esp_lcd_rgb_panel_get_frame_buffer`) with `full_refresh = 1`; flush goes through `LCD_addWindow`.
- Init order matters (`setup()`): `Driver_Init` (I2C, TCA9554PWR IO expander — LCD, touch and SD control lines plus buzzer (EXIO8) go through it via `Set_EXIO`, so it must be up first — RTC, IMU) → `LCD_Init` → `SD_Init` (must come after LCD; re-init SD if LCD is re-initialised) → `Lvgl_Init` → `build_ui`.
- `Lvgl_Init` still creates the demo "Hello Ardino and LVGL!" label on the active screen; `build_ui` draws on that same screen.
- LVGL config: `firmware/include/lv_conf.h` (picked up via `-DLV_CONF_INCLUDE_SIMPLE`). Only Montserrat 20/28/48 are enabled for the UI's `set_font` helper; enable more fonts there if a new size is needed.
