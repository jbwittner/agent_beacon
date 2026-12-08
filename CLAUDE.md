# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

Agent Beacon, **being rewritten** (`ROADMAP.md` tracks sessions S1–S30 and progress, `docs/superpowers/specs/2026-12-07-refonte-agent-beacon-design.md` is the design, features `F1…F52`). Target: a local **server** (`agent-beacon`, Go) that follows Claude Code (via a `beacon-hook` command hook + transcripts) and opencode (local service, SSE + REST), CLI and Desktop, plus Claude/Copilot quotas; it routes permission decisions and pushes "state + conclusions" (priorities, levels, French texts computed server-side) to **displays**: the round Waveshare ESP32-S3-Touch-LCD-2.1 (480×480), the Elecrow CrowPanel Advanced 10.1" ESP32-P4 (1024×600), a local htmx web UI and a menu-bar icon (`beacon-menubar`, cgo, separate binary). Never an implicit "allow": timeout, link loss, server down = no decision.

The old system (beacon-host in `host/`, Arduino/LVGL 8 round firmware in `firmware/`, its docs) was **deleted at S5**; its last state is tag **`v1.4.0`** — reference for parity and for proven code to port (`git show v1.4.0:host/internal/…`). Old design decisions D1–D56 are archived in `docs/decisions-v1.md` until carried over. No coexistence: the new server uses the final names directly.

Code comments, UI strings and docs are in **French** — keep that convention. Serial logs stay ASCII. PC-side tools are Go (shell OK), **no Python**. The author installs toolchains himself: docs and `./dev.sh doctor` say what to install, nothing installs it. Every feature = code + tests + docs in the same change.

## Commands

```bash
./dev.sh build            # server → .build/agent-beacon (version = git describe, -X main.version)
./dev.sh test             # go vet + go test ./... in server/ (extra args → go test, e.g. -race)
./dev.sh run [opts]       # build + run the server in the foreground (log mirrored on stderr)
./dev.sh check [opts]     # config.json + tool presence, no lock (works while the service runs)
./dev.sh devices          # USB serial ports + VID/PID + likely model, via ioreg, never opens a port
./dev.sh doctor           # dev machine check (Go, ESP-IDF 6.1.1 + esp32s3/esp32p4 compilers, cmake/ninja, IDF Python certs, SDL2, npx, WCH driver); installs nothing; exit 1 if something is missing
./dev.sh install          # macOS LaunchAgent tech.wittner.agent-beacon; binary copied to ~/Library/Application Support/agent-beacon; retires the old tech.wittner.agent-beacon.host service (plist + binary, keeps its cache)
./dev.sh restart | status | logs | uninstall
./dev.sh version | clean
```

After any change in `server/`: `./dev.sh test`. After a dev.sh change touching the toolchain: `./dev.sh doctor`.

## Layout

- `server/` — Go module `forgejo.wittner.tech/jbwittner/agent_beacon/server` (Go ≥ 1.27, no dependencies yet, **no cgo**). `cmd/agent-beacon` (subcommands `serve` (default), `check`, `devices`, `version`; startup: config → lock → capped log → startup lines → tool checks → wait for SIGINT/SIGTERM). `internal/paths` (dirs all named `agent-beacon`: config = `os.UserConfigDir`, cache = `os.UserCacheDir`, logs = `~/Library/Logs/agent-beacon` on macOS), `internal/config` (defaults → `config.json`, unknown key / bad type / out of range refused; `server/config.example.json` must equal `Default()` and every key must appear in `docs/configuration.md` — both tested), `internal/single` (flock lock `agent-beacon.lock` in cache), `internal/logfile` (size-capped log with rotation `.1…keep`, `logs.max_size_mb`/`logs.keep`; launchd's own stdout file `launchd.log` only gets crashes), `internal/presence` (startup line per tracked tool, never blocking, no network, no secret), `internal/usb` (parses `ioreg -r -c IOUSBHostDevice -l -w0`; VID/PID never proves the model — only the display's `hello` will).
- `essais/` — throwaway spike code kept as a starting point: `crowpanel-p4/` and `rond-s3/` (ESP-IDF 6.1.1 + LVGL 9.5, ported drivers); notes in `docs/essais/`.
- `tools/pilotes/` — verified copy of the WCH CH34x macOS driver (CrowPanel).
- Coming (created when used): `protocol/` (S8, spec + examples used as tests on both sides), `displays/common/` (S20, C++ tested on the Mac), `displays/round-s3/`, `displays/crowpanel-p4/`.

ESP-IDF in dev.sh: `load_idf` puts `$IDF_TOOLS_PATH/python_env/idf6.1_py*_env/bin` first in PATH before sourcing `$IDF_PATH/export.sh` (the env name embeds the Python version; the first `python3` on PATH may lack certificates). Firmware builds use `idf.py` (decided in the CrowPanel spike), not PlatformIO.

## Docs

French, Mermaid diagrams welcome. `README.md`, `ROADMAP.md`, `docs/serveur.md` (every server module, files, service, log), `docs/configuration.md` (every key), `docs/poste-de-dev.md` (dev machine from scratch, pinned versions, pitfalls), `docs/essais/*.md`, `docs/decisions-v1.md` (archive). Still to write as the roadmap goes: `protocol/README.md`, `docs/architecture.md`, `docs/sources.md`, `docs/interface.md`, `docs/afficheurs/<écran>.md`, `docs/decisions.md`, `docs/installation.md`.
