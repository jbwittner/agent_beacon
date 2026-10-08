# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

Agent Beacon: firmware for a Waveshare ESP32-S3-Touch-LCD-2.1 (round 480×480 ST7701 RGB panel, CST820 touch, 8 MB OPI PSRAM, 16 MB flash). A host computer pushes quota snapshots over USB serial; the board renders them with LVGL. Scope: **Claude quotas and GitHub Copilot premium credits** (#5), one provider on screen at a time, a tap anywhere toggles (#6, Claude at boot) — no session alerts, no other tools/providers. Code comments, UI strings and docs are in French — keep that convention. Serial logs stay ASCII.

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
./dev.sh version          # sha256[:8] of last built ELF; must match "# pret (protocole 5, firmware xxxxxxxx)" from the board
./dev.sh host [-test-api]  # build + run beacon-host (Go PC program, foreground, Ctrl-C): real Claude quotas + Copilot credits; -test-api replaces them with the local test API (closed by default), -port - for stdout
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

- `core/` — pure C++ (ArduinoJson only, no LVGL/Arduino), compiled alone by the `test` env. `protocol` (line assembly + JSON → `Message`), `beacon_state` (link status + latest quota snapshot and pending measure per provider; time passed in as `nowMs`, unsigned-subtraction arithmetic), `view_model` (`build_view(state, selected provider, now)` → `ScreenView`: all texts, greyed values, which screen; `next_provider` for the tap toggle). **Every display decision belongs in `view_model.cpp`, with a test.**
- `ui/` — LVGL only: `screen` builds widgets once and renders a `ScreenView`, touching only what changed (full_refresh redraws the whole screen on any invalidation). Layout constants at the top of `screen.cpp`, colours/ring geometry in `theme.h`, `claude_logo` / `copilot_logo` are the animated provider logos (pixel art, `ClaudeLogo`/`CopilotLogo`, only the selected provider's shown). Claude = `Screen::Quotas` (two rings); Copilot = `Screen::Monthly` (outer ring only, % used + credit count « 2 371 / 6 000 »). The screen object is the only clickable one: `LV_EVENT_CLICKED` → `app` `on_touch()` → `next_provider`.
- `app/` — glue: `app_feed(char)`, `app_tick()` (re-renders on `revision()` change or every second for countdowns). Platforms implement `platform_now_ms()` / `platform_send_line()` (`app/platform.h`).
- `board/` — `main.cpp` (setup/loop) + `drivers/` = Waveshare `01_LVGL_Arduino` demo drivers, kept unchanged (moved, not edited; they include each other by bare filename).
- `sim/` — `main_sim.cpp` (window mode, or `--headless` with virtual clock reading a scenario from stdin; `@wait/@shot/@touch/@quit` directives).
- `scenarios/` (repo root) — scenario files shared by the simulator (`@shot` = capture) and the board via `beacon-send` (`@shot` = pause, `@touch` ignored).

Host side (`host/`, Go module, own `go.mod`, Go ≥ 1.27). **All PC-side tools are Go (`host/cmd/beacon-host`, `beacon-send`, `sim-port`), shell otherwise — no Python.** `beacon-host` pushes protocol-v5 lines to the board, one per provider per emission (`feed.Group`). By default it measures real Claude quotas (`internal/claude`, #14) and Copilot credits (`internal/copilot`, #5); `-test-api` replaces that source with a loopback-only HTTP API (`PUT /v1/quota` → always `test: true`, `GET /v1/status`; Host header checked) feeds test snapshots; Bruno collection in `host/bruno/`. Packages under `internal/`: `quota` (snapshot with absolute times — `FiveHour`/`SevenDay` for Claude, `Month` + `Count` for Copilot — + `ParseTest`; `UnavailableError`/`Status`/`RateLimitError`), `poll` (generic scheduler for real sources: `poll.Source` drives a `poll.Meter`, see below), `claude` (Meter: `GET https://api.anthropic.com/api/oauth/usage`, undocumented, `utilization`/100; token read-only from Claude Code storage — macOS keychain via `security`, else `~/.claude/.credentials.json` — memory only, never refresh token, never logged; <60 s to expiry → reread, reread expired → `token_expired` without request, 401 → reread + one retry; redirects refused; `poll.Source.Run` schedules in wall-clock time (checked every 5 s, so sleep/wake is safe) every `-interval` 10 m ±10 % jitter; 429 → Retry-After if non-zero else 20 then 30 min; expired/missing token → storage reread every minute without request; next due time, backoff and last snapshot persisted in `~/Library/Caches/agent-beacon/<provider>-state.json` so restarts make no extra request — the endpoint returns persistent 429s when polled every minute), `copilot` (Meter: `GET https://api.github.com/copilot_internal/user`, undocumented, `Authorization: token`, own User-Agent, every `-copilot-interval` 2 m (JB decision); token = `github-copilot.refresh` read-only from OpenCode `~/.local/share/opencode/auth.json`; only `quota_snapshots.premium_interactions`: used = entitlement − quota_remaining (fractional) + overage_count, count floored like `credits_used`, reset `quota_reset_date_utc`; 401 → reread + one retry, 403/404 → `auth_refused`, missing → `no_credentials`), `api` (one Store per provider = feed.Source, handlers, status `quotas.<provider>`), `protocol` (snapshot → line, v5, per-provider windows, heartbeat `{"provider":…,"next_in_s":…}`; `reset_in_s`, `age_s`, `next_in_s` recomputed per send; older than `-max-age` 24 h → windows `null`; durations ≤ 32 days), `feed` (source+protocol, one log line per measure — "nouvel instantané" or "mesure inchangée" + next due time — errors logged once; `UnavailableError` → `quota` with `status` replacing values, transient errors keep last value), `link` (wait `# pret` ≤4 s, send every 10 s + immediately on change/stale/`# pret`, reopen every 2 s after unplug; tested with `net.Pipe`), `serialport` (detect VID 303A, DTR/RTS low, fallback without modem bits for ptys), `scenario` (scenario replay for beacon-send), `simport` (pty ↔ passive simulator bridge), `single` (per-user flock lock: one beacon-host at a time, taken after `-check`), `agents` (busy agents per tool every 2 s, root `agents` key on every line of the matching provider, `feed.Group.Agents`: Claude Code = `~/.claude/sessions/<pid>.json` with `status: "busy"` and live pid → Claude screen; OpenCode 2.x = local service `GET <url>/api/session/active` then `/api/session/<id>` per session (subagents with `parentID` skipped; `model.providerID` mapped by `openCodeProviders`: `github-copilot` → Copilot, other providers not counted), Basic `opencode` + password read-only from `~/.local/state/opencode/service.json`, loopback only, 500 ms timeout; JB decision, no plugin: the v2 plugin API has no session events). Tokens and the OpenCode service password never leave memory except in the Authorization header to api.anthropic.com / api.github.com / the loopback OpenCode service. The PC pushes; the board never fetches (D19).

Key rules (see `docs/decisions.md`): agents badge (round, number only, hidden at 0/unknown) right of the provider name on every non-disconnected screen, forgotten on link loss; a `quota` message is a full snapshot (missing window → greyed "donnée absente", never 0 %); `reset_in_s` is relative and counted down locally; past reset → greyed; ring colour per window from the displayed (rounded) percent: ≥80 % yellow, ≥95 % red, else window colour (JB decision, `kWarningPercent`/`kCriticalPercent`); `test: true` → "données de test" badge; `age_s` > 20 min (`kStaleAfterS`) → values kept but greyed (`Tone::Stale`, no threshold colour) with age in the footer; `next_in_s` → footer countdown "Maj : 7 min"; `status` in `quota` (protocol v3: `token_expired`/`auth_refused`/`no_credentials`, unknown → generic) → Status screen replacing the quotas, texts per provider ("En veille / Ouvre Claude Code", "Copilot introuvable / Connecte-toi dans OpenCode"…); waiting/status screens show the selected provider's logo + name; 30 s without a valid line → disconnected, quotas forgotten, nothing restored on reconnect.

Board threading: `loop()` on core 1 does serial (USB CDC RX buffer raised to 4 KB before `Serial.begin`: the host sends two lines at once, the 256-byte default overflowed during rendering), app and `Lvgl_Loop()` — all LVGL calls must stay there. `Driver_Loop` runs on core 0 polling IMU/RTC/battery. LVGL tick from an `esp_timer`.

Board init order matters (`setup()`): `Driver_Init` (I2C, TCA9554PWR IO expander — LCD, touch, SD control lines and buzzer EXIO8 go through it) → `LCD_Init` → `SD_Init` (after LCD; re-init SD if LCD is re-initialised) → `Lvgl_Init` (creates a demo label, cleared by `BeaconScreen::build`) → `app_init`.

Fonts: LVGL's built-in Montserrat is ASCII-only, so the UI uses generated `beacon_font_20/28` (ASCII + Latin-1) and `beacon_font_48` (digits, `%`, `-` only). Only built-in Montserrat 14 stays enabled in `firmware/include/lv_conf.h` (LVGL/demo default).
