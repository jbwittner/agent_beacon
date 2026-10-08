#include "core/view_model.h"

#include <math.h>
#include <stdio.h>

namespace beacon {

// Textes affichés. Regroupés ici pour être relus d'un coup d'œil ; ils sont
// en UTF-8 et les polices de ui/fonts couvrent le Latin-1.
namespace text {
constexpr const char *kDisconnected = "Déconnecté";
constexpr const char *kNoInformation = "Aucune information reçue";
constexpr const char *kWaiting = "En attente de données";
constexpr const char *kLinkActive = "Liaison USB active";
// Hôte encore sans mesure qui annonce la prochaine (backoff après un 429…).
constexpr const char *kMeasureIn = "Mesure dans %s";
constexpr const char *kMeasuring = "Mesure en cours";
// Quotas illisibles côté PC (#14) : l'action attendue de l'utilisateur.
constexpr const char *kTokenExpired = "En veille";
constexpr const char *kOpenClaudeCode = "Ouvre Claude Code";
constexpr const char *kAuthRefused = "Accès Claude refusé";
constexpr const char *kReconnectClaudeCode = "Reconnecte Claude Code";
constexpr const char *kNoCredentials = "Claude Code introuvable";
constexpr const char *kLogInClaudeCode = "Connecte-toi à Claude Code";
constexpr const char *kUnavailable = "Quotas indisponibles";
constexpr const char *kSeeHost = "Voir beacon-host sur le PC";
constexpr const char *kUnknownValue = "--";
constexpr const char *kFiveHourCaption = "5 h · utilisé";
constexpr const char *kSevenDayCaption = "7 jours · utilisé";
constexpr const char *kWindowMissing = "donnée absente";
constexpr const char *kResetUnknown = "reset inconnu";
constexpr const char *kResetPassed = "reset atteint";
constexpr const char *kResetIn = "reset dans %s";
// Bas d'écran : prochaine mesure de l'hôte, âge d'une mesure ancienne.
constexpr const char *kRefreshIn = "mise à jour dans %s";
constexpr const char *kRefreshing = "mise à jour en cours";
constexpr const char *kMeasuredAgo = "mesuré il y a %s";
constexpr const char *kAgoRefreshIn = "il y a %s · màj dans %s";
constexpr const char *kAgoRefreshing = "il y a %s · màj en cours";
}  // namespace text

void format_duration(uint32_t seconds, char *out, size_t size) {
  const uint32_t minutes = seconds / 60;
  const uint32_t hours = minutes / 60;
  const uint32_t days = hours / 24;

  if (days > 0) {
    if (hours % 24 == 0) {
      snprintf(out, size, "%u j", (unsigned)days);
    } else {
      snprintf(out, size, "%u j %u h", (unsigned)days, (unsigned)(hours % 24));
    }
  } else if (hours > 0) {
    snprintf(out, size, "%u h %02u", (unsigned)hours, (unsigned)(minutes % 60));
  } else if (minutes > 0) {
    snprintf(out, size, "%u min", (unsigned)minutes);
  } else {
    snprintf(out, size, "< 1 min");
  }
}

void format_percent(float used, char *out, size_t size) {
  snprintf(out, size, "%d %%", (int)lroundf(used * 100.0f));
}

namespace {

const char *provider_name(Provider provider) {
  switch (provider) {
    case Provider::Claude: return "Claude";
  }
  return "?";
}

// Écran d'état quand l'hôte ne peut pas lire les quotas (#14). Rend false si
// les quotas sont lisibles.
bool unavailable_texts(SourceStatus status, const char *&title, const char *&detail) {
  switch (status) {
    case SourceStatus::Ok:
      return false;
    case SourceStatus::TokenExpired:
      title = text::kTokenExpired;
      detail = text::kOpenClaudeCode;
      return true;
    case SourceStatus::AuthRefused:
      title = text::kAuthRefused;
      detail = text::kReconnectClaudeCode;
      return true;
    case SourceStatus::NoCredentials:
      title = text::kNoCredentials;
      detail = text::kLogInClaudeCode;
      return true;
    case SourceStatus::Unavailable:
      break;
  }
  title = text::kUnavailable;
  detail = text::kSeeHost;
  return true;
}

Tone tone_for_percent(long percent) {
  if (percent >= kCriticalPercent) return Tone::Critical;
  if (percent >= kWarningPercent) return Tone::Warning;
  return Tone::Normal;
}

void copy(char *out, size_t size, const char *text) {
  snprintf(out, size, "%s", text);
}

// Vue d'une fenêtre. Deux cas sont grisés, sans valeur affichée : la fenêtre
// non fournie, et la fenêtre dont le reset annoncé est passé (la valeur reçue
// décrit alors une période terminée, pas la consommation actuelle). Une mesure
// ancienne (`stale`) garde sa valeur, grisée et sans couleur de seuil.
WindowView build_window(const WindowState &window, const char *caption, bool stale, uint32_t nowMs) {
  WindowView view;
  copy(view.caption, sizeof(view.caption), caption);

  const QuotaWindow &report = window.report;
  if (!report.known) {
    copy(view.value, sizeof(view.value), text::kUnknownValue);
    copy(view.reset, sizeof(view.reset), text::kWindowMissing);
    return view;
  }
  if (window.reset_passed(nowMs)) {
    copy(view.value, sizeof(view.value), text::kUnknownValue);
    copy(view.reset, sizeof(view.reset), text::kResetPassed);
    return view;
  }

  // Seuils évalués sur le pourcentage affiché, arrondi : un « 80 % » à
  // l'écran est toujours jaune, le chiffre et la couleur ne se contredisent
  // jamais.
  const long percent = lroundf(report.used * 100.0f);
  view.tone = stale ? Tone::Stale : tone_for_percent(percent);
  format_percent(report.used, view.value, sizeof(view.value));
  view.arcPercent = (uint8_t)(percent < 0 ? 0 : percent > 100 ? 100 : percent);

  if (report.resetKnown) {
    char duration[16];
    format_duration(window.reset_remaining_s(nowMs), duration, sizeof(duration));
    snprintf(view.reset, sizeof(view.reset), text::kResetIn, duration);
  } else {
    copy(view.reset, sizeof(view.reset), text::kResetUnknown);
  }
  return view;
}

// Bas d'écran. Rien si l'hôte ne dit ni l'âge ni la prochaine mesure (API de
// test, ancien hôte) ; l'âge n'apparaît que pour une mesure ancienne.
void build_refresh(const ProviderQuotas &q, bool stale, uint32_t nowMs, char *out, size_t size) {
  char next[16] = {};
  const bool refreshing = q.nextKnown && q.next_in_s(nowMs) == 0;
  if (q.nextKnown) format_duration(q.next_in_s(nowMs), next, sizeof(next));
  if (!stale) {
    if (refreshing) {
      copy(out, size, text::kRefreshing);
    } else if (q.nextKnown) {
      snprintf(out, size, text::kRefreshIn, next);
    }
    return;
  }
  char age[16];
  format_duration(q.age_s(nowMs), age, sizeof(age));
  if (refreshing) {
    snprintf(out, size, text::kAgoRefreshing, age);
  } else if (q.nextKnown) {
    snprintf(out, size, text::kAgoRefreshIn, age, next);
  } else {
    snprintf(out, size, text::kMeasuredAgo, age);
  }
}

// Sous « En attente de données » : quand arrive la mesure, si l'hôte le dit.
void build_waiting_detail(const PendingMeasure &pending, uint32_t nowMs, char *out, size_t size) {
  if (!pending.known) {
    copy(out, size, text::kLinkActive);
  } else if (pending.next_in_s(nowMs) == 0) {
    copy(out, size, text::kMeasuring);
  } else {
    char next[16];
    format_duration(pending.next_in_s(nowMs), next, sizeof(next));
    snprintf(out, size, text::kMeasureIn, next);
  }
}

}  // namespace

ScreenView build_view(const BeaconState &state, uint32_t nowMs) {
  ScreenView view;

  switch (state.link()) {
    case LinkStatus::Disconnected:
      view.screen = Screen::Status;
      copy(view.statusTitle, sizeof(view.statusTitle), text::kDisconnected);
      copy(view.statusDetail, sizeof(view.statusDetail), text::kNoInformation);
      break;

    case LinkStatus::WaitingData:
      view.screen = Screen::Status;
      copy(view.statusTitle, sizeof(view.statusTitle), text::kWaiting);
      build_waiting_detail(state.pending(), nowMs, view.statusDetail, sizeof(view.statusDetail));
      break;

    case LinkStatus::Active: {
      // Un seul fournisseur pour l'instant ; l'alternance au toucher (#6)
      // choisira ici lequel afficher.
      const Provider provider = Provider::Claude;
      const ProviderQuotas &q = state.quotas(provider);
      const char *title = nullptr;
      const char *detail = nullptr;
      if (unavailable_texts(q.status, title, detail)) {
        // Liaison vivante mais quotas illisibles : l'état remplace les quotas,
        // sans valeur ni mascotte animée.
        view.screen = Screen::Status;
        copy(view.statusTitle, sizeof(view.statusTitle), title);
        copy(view.statusDetail, sizeof(view.statusDetail), detail);
        break;
      }
      view.screen = Screen::Quotas;
      view.mascotActive = true;
      copy(view.providerName, sizeof(view.providerName), provider_name(provider));
      view.testBadge = q.isTest;
      const bool stale = q.ageKnown && q.age_s(nowMs) > kStaleAfterS;
      view.fiveHour = build_window(q.fiveHour, text::kFiveHourCaption, stale, nowMs);
      view.sevenDay = build_window(q.sevenDay, text::kSevenDayCaption, stale, nowMs);
      build_refresh(q, stale, nowMs, view.refresh, sizeof(view.refresh));
      break;
    }
  }
  return view;
}

}  // namespace beacon
