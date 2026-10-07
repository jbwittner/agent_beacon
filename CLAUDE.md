# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

Agent Beacon: firmware for a Waveshare ESP32-S3-Touch-LCD-2.1 (round 480×480 ST7701 RGB panel, CST820 touch, 8 MB OPI PSRAM, 16 MB flash). A host computer pushes Claude quota snapshots over USB serial; the board renders them with LVGL. Scope is currently **Claude quotas only** — no session alerts, no other tools/providers. Code comments, UI strings and docs are in French — keep that convention. Serial logs stay ASCII.

Detailed docs live in `docs/` (French): `protocole.md` (serial contract, shared with the host side), `architecture.md` (layers, rules, how-to recipes), `ecran.md` (every screen state with simulator captures), `decisions.md` (choices awaiting product validation).

## Commands

PlatformIO project; `platformio.ini` at the repo root, sources under `firmware/` (`src_dir`/`include_dir` remapped). `dev.sh` wraps everything:

```bash
./dev.sh build            # board firmware (env waveshare_21, pioarduino / Arduino-ESP32 3.x)
./dev.sh upload | flash   # flash (then monitor), 115200 with esp32_exception_decoder
./dev.sh test             # Unity tests of core/ on the Mac (env test) — pio test -e test
./dev.sh sim              # SDL2 simulator window (env sim), JSON lines on stdin
./dev.sh scenario <file>  # replay a scenario headless (virtual clock), shots in .pio/captures/
./dev.sh shots            # regenerate docs/captures/*.png from scenarios/captures.txt
./dev.sh send [file]      # play a scenario on the real board over USB (tools/beacon_send.py, pio's python+pyserial); no file = interactive
./dev.sh version          # sha256[:8] of last built ELF; must match "# pret (protocole 2, firmware xxxxxxxx)" from the board
./tools/gen_fonts.sh      # regenerate firmware/src/ui/fonts (needs npx + a prior pio run)
```

Library versions are pinned on purpose (`lvgl@8.3.10`, `ArduinoJson@7.4.2`) — LVGL code is v8 API, don't use v9 calls.

After any UI change: run `./dev.sh shots` and look at the PNGs; after any logic change: `./dev.sh test`. Validate with the simulator before the board.

## Architecture

Layers under `firmware/src/` (include paths are rooted there: `#include "core/protocol.h"`):

- `core/` — pure C++ (ArduinoJson only, no LVGL/Arduino), compiled alone by the `test` env. `protocol` (line assembly + JSON → `Message`), `beacon_state` (link status + latest quota snapshot; time passed in as `nowMs`, unsigned-subtraction arithmetic), `view_model` (state → `ScreenView`: all texts, greyed values, which screen). **Every display decision belongs in `view_model.cpp`, with a test.**
- `ui/` — LVGL only: `screen` builds widgets once and renders a `ScreenView`, touching only what changed (full_refresh redraws the whole screen on any invalidation). Layout constants at the top of `screen.cpp`, colours/ring geometry in `theme.h`, `mascot` is the animated Claude sprite.
- `app/` — glue: `app_feed(char)`, `app_tick()` (re-renders on `revision()` change or every second for countdowns). Platforms implement `platform_now_ms()` / `platform_send_line()` (`app/platform.h`).
- `board/` — `main.cpp` (setup/loop) + `drivers/` = Waveshare `01_LVGL_Arduino` demo drivers, kept unchanged (moved, not edited; they include each other by bare filename).
- `sim/` — `main_sim.cpp` (window mode, or `--headless` with virtual clock reading a scenario from stdin; `@wait/@shot/@touch/@quit` directives).
- `scenarios/` (repo root) — scenario files shared by the simulator (`@shot` = capture) and the board via `tools/beacon_send.py` (`@shot` = pause, `@touch` ignored).

Key rules (see `docs/decisions.md`): a `quota` message is a full snapshot (missing window → greyed "donnée absente", never 0 %); `reset_in_s` is relative and counted down locally; past reset → greyed; ring colour per window from the displayed (rounded) percent: ≥80 % yellow, ≥95 % red, else window colour (JB decision, `kWarningPercent`/`kCriticalPercent`); `test: true` → "données de test" badge; 60 s without a valid line → disconnected, quotas forgotten, nothing restored on reconnect.

Board threading: `loop()` on core 1 does serial, app and `Lvgl_Loop()` — all LVGL calls must stay there. `Driver_Loop` runs on core 0 polling IMU/RTC/battery. LVGL tick from an `esp_timer`.

Board init order matters (`setup()`): `Driver_Init` (I2C, TCA9554PWR IO expander — LCD, touch, SD control lines and buzzer EXIO8 go through it) → `LCD_Init` → `SD_Init` (after LCD; re-init SD if LCD is re-initialised) → `Lvgl_Init` (creates a demo label, cleared by `BeaconScreen::build`) → `app_init`.

Fonts: LVGL's built-in Montserrat is ASCII-only, so the UI uses generated `beacon_font_20/28` (ASCII + Latin-1) and `beacon_font_48` (digits, `%`, `-` only). Only built-in Montserrat 14 stays enabled in `firmware/include/lv_conf.h` (LVGL/demo default).
