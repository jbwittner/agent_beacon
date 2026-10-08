#include "app/app.h"

#include <lvgl.h>
#include <stdio.h>
#include "app/platform.h"
#include "core/beacon_state.h"
#include "core/chime.h"
#include "core/protocol.h"
#include "core/view_model.h"
#include "ui/screen.h"

namespace beacon {

namespace {

// L'écran est redessiné à chaque changement d'état, et au moins à ce rythme
// pour faire avancer les comptes à rebours de reset.
constexpr uint32_t kRefreshMs = 1000;
// Écran de démarrage : nom de l'application et version, le temps de les lire.
constexpr uint32_t kSplashMs = 4000;

// Version du firmware, fournie au build (tools/version_flag.sh).
#ifndef BEACON_VERSION
#define BEACON_VERSION "inconnue"
#endif

LineAssembler gLines;
BeaconState gState;
BeaconScreen gScreen;
uint32_t gRenderedRevision = 0;
uint32_t gLastRenderMs = 0;
// Fournisseur affiché, choisi en glissant ou imposé par l'hôte (`show`).
// Claude au démarrage ; le choix reste jusqu'au prochain glissement ou
// `show`, même après une perte de liaison.
Provider gSelected = Provider::Claude;
// Écran de démarrage affiché, depuis gSplashStartMs : jusqu'à kSplashMs ou
// au premier appui. Les lignes reçues pendant ce temps s'appliquent dessous.
bool gSplash = false;
uint32_t gSplashStartMs = 0;

void log_line(const char *prefix, const char *detail) {
  char line[kDiagnosticSize + 32];
  snprintf(line, sizeof(line), "# %s%s", prefix, detail);
  platform_send_line(line);
}

void render_now() {
  const uint32_t now = platform_now_ms();
  gScreen.render(gSplash ? build_splash_view(BEACON_VERSION) : build_view(gState, gSelected, now));
  gRenderedRevision = gState.revision();
  gLastRenderMs = now;
}

// Appui bref sur l'écran : retire le message de l'hôte s'il est affiché,
// sinon la notification affichée (la suivante apparaît) ; sur les quotas,
// sans effet. Affiché tout de suite.
void on_touch() {
  ShownNotice shown;
  if (gSplash) {
    gSplash = false;  // l'appui passe l'écran de démarrage, sans autre effet
  } else if (shown_host_message(gState)) {
    gState.dismiss_host_message();
  } else if (shown_notice(gState, platform_now_ms(), shown)) {
    gState.dismiss_notice(shown.seq);
  }
  render_now();
}

// Glissement horizontal : fournisseur suivant (vers la gauche) ou précédent,
// seulement là où les points de page sont montrés. Ailleurs (message,
// notification, déconnecté) il ne fait rien, pour ne rien masquer par erreur.
void on_swipe(bool forward) {
  if (gSplash) {
    gSplash = false;  // comme un appui : passe l'écran de démarrage
  } else if (build_view(gState, gSelected, platform_now_ms()).pages > 1) {
    // Depuis le fournisseur affiché : le choisi peut être désactivé.
    const Provider shown = shown_provider(gState, gSelected);
    gSelected = forward ? next_provider(gState, shown) : previous_provider(gState, shown);
  }
  render_now();
}

void handle_line(const char *line, size_t length) {
  Message message;
  const ParseStatus status = parse_message(line, length, message);
  if (status != ParseStatus::Ok) {
    log_line("ligne ignoree : ", message.diagnostic);
    return;
  }
  gState.on_message(message, platform_now_ms());
  // L'hôte choisit le fournisseur affiché : comme un glissement, tout de suite.
  if (message.showKnown && message.show != gSelected) {
    gSelected = message.show;
    render_now();
  }
  NoticeKind kind;
  if (gState.take_chime(kind)) platform_chime(chime_for(kind));
  if (message.diagnostic[0] != '\0') {
    log_line("partiellement ignore : ", message.diagnostic);
  } else {
    platform_send_line("# ok");
  }
}

}  // namespace

void app_init(bool splash) {
  gSplash = splash;
  gSplashStartMs = platform_now_ms();
  gScreen.build(lv_scr_act());
  gScreen.set_touch_handler(on_touch);
  gScreen.set_swipe_handler(on_swipe);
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
  if (gSplash && now - gSplashStartMs >= kSplashMs) {
    gSplash = false;
    render_now();
  }
  if (gState.revision() != gRenderedRevision || now - gLastRenderMs >= kRefreshMs) {
    render_now();
  }
}

}  // namespace beacon
