# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

Agent Beacon: firmware for a Waveshare ESP32-S3-Touch-LCD-2.1 (round 480×480 ST7701 RGB panel, CST820 touch, 8 MB OPI PSRAM, 16 MB flash). A host computer pushes Claude quota snapshots over USB serial; the board renders them with LVGL. Scope is currently **Claude quotas only** — no session alerts, no other tools/providers. Code comments, UI strings and docs are in French — keep that convention. Serial logs stay ASCII.

Detailed docs live in `docs/` (French): `protocole.md` (serial contract, shared with the host side), `architecture.md` (layers, rules, how-to recipes), `ecran.md` (every screen state with simulator captures), `hote.md` (beacon-host, the PC program), `decisions.md` (choices awaiting product validation).

## Commands

PlatformIO project; `platformio.ini` at the repo root, sources under `firmware/` (`src_dir`/`include_dir` remapped). `dev.sh` wraps everything:

```bash
./dev.sh build            # board firmware (env waveshare_21, pioarduino / Arduino-ESP32 3.x)
./dev.sh upload | flash   # flash (then monitor), 115200 with esp32_exception_decoder
./dev.sh test             # Unity tests of core/ on the Mac (env test) — pio test -e test
./dev.sh sim              # SDL2 simulator window (env sim), JSON lines on stdin
./dev.sh scenario <file>  # replay a scenario headless (virtual clock), shots in .pio/captures/
./dev.sh shots            # regenerate docs/captures/*.png from scenarios/captures.txt
./dev.sh send [file]      # play a scenario on the real board over USB (Go, host/cmd/beacon-send); no file = interactive
./dev.sh version          # sha256[:8] of last built ELF; must match "# pret (protocole 4, firmware xxxxxxxx)" from the board
./dev.sh host [-test-api]  # build + run beacon-host (Go PC program, foreground, Ctrl-C): real Claude quotas; -test-api replaces them with the local test API (closed by default), -port - for stdout
./dev.sh install [opts]    # macOS only (errors elsewhere): LaunchAgent tech.wittner.agent-beacon.host, binary copied to ~/Library/Application Support/agent-beacon, logs ~/Library/Logs/agent-beacon/beacon-host.log; rerun to update; upload/monitor/flash/send/host pause it while they hold the port
./dev.sh status | logs | uninstall
./dev.sh api-test         # replay the Bruno collection host/bruno (npx @usebruno/cli) against a running `host -test-api`
./dev.sh host-test        # go vet + go test of host/ (extra args go to go test, e.g. -race)
./dev.sh sim-port         # simulator (--passif) behind a pty (Go, host/cmd/sim-port): prints a port path for `host -port` / `send -port`
./tools/gen_fonts.sh      # regenerate firmware/src/ui/fonts (needs npx + a prior pio run)
```

Library versions are pinned on purpose (`lvgl@8.3.10`, `ArduinoJson@7.4.2`) — LVGL code is v8 API, don't use v9 calls.

After any UI change: run `./dev.sh shots` and look at the PNGs; after any logic change: `./dev.sh test`; after any `host/` change: `./dev.sh host-test`. Validate with the simulator before the board.

## Architecture

Layers under `firmware/src/` (include paths are rooted there: `#include "core/protocol.h"`):

- `core/` — pure C++ (ArduinoJson only, no LVGL/Arduino), compiled alone by the `test` env. `protocol` (line assembly + JSON → `Message`), `beacon_state` (link status + latest quota snapshot; time passed in as `nowMs`, unsigned-subtraction arithmetic), `view_model` (state → `ScreenView`: all texts, greyed values, which screen). **Every display decision belongs in `view_model.cpp`, with a test.**
- `ui/` — LVGL only: `screen` builds widgets once and renders a `ScreenView`, touching only what changed (full_refresh redraws the whole screen on any invalidation). Layout constants at the top of `screen.cpp`, colours/ring geometry in `theme.h`, `mascot` is the animated Claude sprite.
- `app/` — glue: `app_feed(char)`, `app_tick()` (re-renders on `revision()` change or every second for countdowns). Platforms implement `platform_now_ms()` / `platform_send_line()` (`app/platform.h`).
- `board/` — `main.cpp` (setup/loop) + `drivers/` = Waveshare `01_LVGL_Arduino` demo drivers, kept unchanged (moved, not edited; they include each other by bare filename).
- `sim/` — `main_sim.cpp` (window mode, or `--headless` with virtual clock reading a scenario from stdin; `@wait/@shot/@touch/@quit` directives).
- `scenarios/` (repo root) — scenario files shared by the simulator (`@shot` = capture) and the board via `beacon-send` (`@shot` = pause, `@touch` ignored).

Host side (`host/`, Go module, own `go.mod`, Go ≥ 1.27). **All PC-side tools are Go (`host/cmd/beacon-host`, `beacon-send`, `sim-port`), shell otherwise — no Python.** `beacon-host` pushes protocol-v4 lines to the board. By default it measures real Claude quotas (`internal/claude`, #14); `-test-api` replaces that source with a loopback-only HTTP API (`PUT /v1/quota` → always `test: true`, `GET /v1/status`; Host header checked) feeds test snapshots; Bruno collection in `host/bruno/`. Packages under `internal/`: `quota` (snapshot with absolute times + `ParseTest`; `UnavailableError`/`Status` for blocked sources), `claude` (`GET https://api.anthropic.com/api/oauth/usage`, undocumented, `utilization`/100; token read-only from Claude Code storage — macOS keychain via `security`, else `~/.claude/.credentials.json` — memory only, never refresh token, never logged; <60 s to expiry → reread, reread expired → `token_expired` without request, 401 → reread + one retry; redirects refused; `Source.Run` schedules in wall-clock time (checked every 5 s, so sleep/wake is safe) every `-interval` 10 m ±10 % jitter; 429 → Retry-After if non-zero else 20 then 30 min; expired/missing token → storage reread every minute without request; next due time, backoff and last snapshot persisted in `~/Library/Caches/agent-beacon/claude-state.json` so restarts make no extra request — the endpoint returns persistent 429s when polled every minute), `api` (Store = feed.Source, handlers), `protocol` (snapshot → line, v4; `reset_in_s`, `age_s`, `next_in_s` recomputed per send; older than `-max-age` 24 h → both windows `null`), `feed` (source+protocol, logs each change once; `UnavailableError` → `quota` with `status` replacing values, transient errors keep last value), `link` (wait `# pret` ≤4 s, send every 10 s + immediately on change/stale/`# pret`, reopen every 2 s after unplug; tested with `net.Pipe`), `serialport` (detect VID 303A, DTR/RTS low, fallback without modem bits for ptys), `scenario` (scenario replay for beacon-send), `simport` (pty ↔ passive simulator bridge), `single` (per-user flock lock: one beacon-host at a time, taken after `-check`). The token never leaves memory except in the Authorization header to api.anthropic.com. The PC pushes; the board never fetches (D19).

Key rules (see `docs/decisions.md`): a `quota` message is a full snapshot (missing window → greyed "donnée absente", never 0 %); `reset_in_s` is relative and counted down locally; past reset → greyed; ring colour per window from the displayed (rounded) percent: ≥80 % yellow, ≥95 % red, else window colour (JB decision, `kWarningPercent`/`kCriticalPercent`); `test: true` → "données de test" badge; `age_s` > 20 min (`kStaleAfterS`) → values kept but greyed (`Tone::Stale`, no threshold colour) with age in the footer; `next_in_s` → footer countdown "mise à jour dans 7 min"; `status` in `quota` (protocol v3: `token_expired`/`auth_refused`/`no_credentials`, unknown → generic) → Status screen replacing the quotas ("En veille / Ouvre Claude Code"…); 30 s without a valid line → disconnected, quotas forgotten, nothing restored on reconnect.

Board threading: `loop()` on core 1 does serial, app and `Lvgl_Loop()` — all LVGL calls must stay there. `Driver_Loop` runs on core 0 polling IMU/RTC/battery. LVGL tick from an `esp_timer`.

Board init order matters (`setup()`): `Driver_Init` (I2C, TCA9554PWR IO expander — LCD, touch, SD control lines and buzzer EXIO8 go through it) → `LCD_Init` → `SD_Init` (after LCD; re-init SD if LCD is re-initialised) → `Lvgl_Init` (creates a demo label, cleared by `BeaconScreen::build`) → `app_init`.

Fonts: LVGL's built-in Montserrat is ASCII-only, so the UI uses generated `beacon_font_20/28` (ASCII + Latin-1) and `beacon_font_48` (digits, `%`, `-` only). Only built-in Montserrat 14 stays enabled in `firmware/include/lv_conf.h` (LVGL/demo default).
