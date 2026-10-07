#include "app/app.h"

#include <lvgl.h>
#include <stdio.h>
#include "app/platform.h"
#include "core/beacon_state.h"
#include "core/protocol.h"
#include "core/view_model.h"
#include "ui/screen.h"

namespace beacon {

namespace {

// L'écran est redessiné à chaque changement d'état, et au moins à ce rythme
// pour faire avancer les comptes à rebours de reset.
constexpr uint32_t kRefreshMs = 1000;

LineAssembler gLines;
BeaconState gState;
BeaconScreen gScreen;
uint32_t gRenderedRevision = 0;
uint32_t gLastRenderMs = 0;

void log_line(const char *prefix, const char *detail) {
  char line[kDiagnosticSize + 32];
  snprintf(line, sizeof(line), "# %s%s", prefix, detail);
  platform_send_line(line);
}

void render_now() {
  const uint32_t now = platform_now_ms();
  gScreen.render(build_view(gState, now));
  gRenderedRevision = gState.revision();
  gLastRenderMs = now;
}

void handle_line(const char *line, size_t length) {
  Message message;
  const ParseStatus status = parse_message(line, length, message);
  if (status != ParseStatus::Ok) {
    log_line("ligne ignoree : ", message.diagnostic);
    return;
  }
  gState.on_message(message, platform_now_ms());
  if (message.diagnostic[0] != '\0') {
    log_line("partiellement ignore : ", message.diagnostic);
  } else {
    platform_send_line("# ok");
  }
}

}  // namespace

void app_init() {
  gScreen.build(lv_scr_act());
  render_now();
}

void app_feed(char c) {
  switch (gLines.feed(c)) {
    case LineAssembler::Result::Pending:
      break;
    case LineAssembler::Result::Line:
      handle_line(gLines.line(), gLines.length());
      break;
    case LineAssembler::Result::Overflow:
      platform_send_line("# ligne trop longue, ignoree");
      break;
  }
}

void app_tick() {
  const uint32_t now = platform_now_ms();
  if (gState.tick(now)) {
    platform_send_line("# liaison perdue : quotas effaces");
  }
  if (gState.revision() != gRenderedRevision || now - gLastRenderMs >= kRefreshMs) {
    render_now();
  }
}

}  // namespace beacon
