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
// Quotas illisibles côté PC : l'action attendue de l'utilisateur.
constexpr const char *kTokenExpired = "En veille";
constexpr const char *kOpenClaudeCode = "Ouvre Claude Code";
constexpr const char *kAuthRefused = "Accès Claude refusé";
constexpr const char *kReconnectClaudeCode = "Reconnecte Claude Code";
constexpr const char *kNoCredentials = "Claude Code introuvable";
constexpr const char *kLogInClaudeCode = "Connecte-toi à Claude Code";
// Copilot : le jeton GitHub est celui qu'OpenCode a obtenu.
constexpr const char *kCopilotRefused = "Accès Copilot refusé";
constexpr const char *kReconnectOpenCode = "Reconnecte OpenCode";
constexpr const char *kCopilotNotFound = "Copilot introuvable";
constexpr const char *kConnectOpenCode = "Connecte-toi dans OpenCode";
// Désactivé dans la configuration de l'hôte : normalement retiré de la
// rotation ; affiché seulement si tous les fournisseurs le sont.
constexpr const char *kDisabled = "Désactivé";
constexpr const char *kUnavailable = "Quotas indisponibles";
constexpr const char *kSeeHost = "Voir beacon-host sur le PC";
constexpr const char *kUnknownValue = "--";
constexpr const char *kFiveHourCaption = "5 h · utilisé";
constexpr const char *kSevenDayCaption = "7 jours · utilisé";
constexpr const char *kMonthCaption = "crédits du mois · utilisé";
constexpr const char *kWindowMissing = "donnée absente";
constexpr const char *kResetUnknown = "reset inconnu";
constexpr const char *kResetPassed = "reset atteint";
constexpr const char *kResetIn = "reset dans %s";
// Bas d'écran : prochaine mesure de l'hôte, âge d'une mesure ancienne.
constexpr const char *kRefreshIn = "Maj : %s";
constexpr const char *kRefreshing = "Maj : en cours";
constexpr const char *kMeasuredAgo = "mesuré il y a %s";
constexpr const char *kAgoRefreshIn = "il y a %s · Maj : %s";
constexpr const char *kAgoRefreshing = "il y a %s · Maj : en cours";
// Notifications d'agents.
constexpr const char *kPermission = "Autorisation demandée";
constexpr const char *kQuestion = "Question posée";
constexpr const char *kFailed = "Échec";
constexpr const char *kDone = "Terminé";
constexpr const char *kWaitingFor = "depuis %s";  // attente en cours
constexpr const char *kEndedAgo = "il y a %s";    // tour fini
constexpr const char *kJustNow = "à l'instant";
constexpr const char *kMore = "+%u";
constexpr const char *kAppName = "Agent Beacon";
constexpr const char *kVersion = "Version %s";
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

// « 6 000 », « 12 345 678 » : milliers séparés par une espace.
void format_thousands(uint32_t n, char *out, size_t size) {
  if (n >= 1000000) {
    snprintf(out, size, "%u %03u %03u", (unsigned)(n / 1000000), (unsigned)(n / 1000 % 1000),
             (unsigned)(n % 1000));
  } else if (n >= 1000) {
    snprintf(out, size, "%u %03u", (unsigned)(n / 1000), (unsigned)(n % 1000));
  } else {
    snprintf(out, size, "%u", (unsigned)n);
  }
}

}  // namespace

void format_count(uint32_t count, uint32_t limit, char *out, size_t size) {
  char used[16];
  char total[16];
  format_thousands(count, used, sizeof(used));
  format_thousands(limit, total, sizeof(total));
  snprintf(out, size, "%s / %s", used, total);
}

bool provider_enabled(const BeaconState &state, Provider provider) {
  const ProviderQuotas &q = state.quotas(provider);
  return !(q.received && q.status == SourceStatus::Disabled);
}

namespace {

// Premier fournisseur actif en partant de `provider` (exclu) dans le sens
// `step` (1 : suivant, kProviderCount - 1 : précédent) ; `provider` si aucun
// autre ne l'est.
Provider step_provider(const BeaconState &state, Provider provider, size_t step) {
  size_t index = (size_t)provider;
  for (size_t i = 1; i < kProviderCount; i++) {
    index = (index + step) % kProviderCount;
    if (provider_enabled(state, (Provider)index)) return (Provider)index;
  }
  return provider;
}

}  // namespace

Provider shown_provider(const BeaconState &state, Provider selected) {
  if (provider_enabled(state, selected)) return selected;
  return step_provider(state, selected, 1);
}

Provider next_provider(const BeaconState &state, Provider provider) {
  return step_provider(state, provider, 1);
}

Provider previous_provider(const BeaconState &state, Provider provider) {
  return step_provider(state, provider, kProviderCount - 1);
}

namespace {

const char *provider_name(Provider provider) {
  switch (provider) {
    case Provider::Claude: return "Claude";
    case Provider::Copilot: return "Copilot";
  }
  return "?";
}

// Écran d'état quand l'hôte ne peut pas lire les quotas. Rend false si
// les quotas sont lisibles. Les textes disent quoi faire, propre à chaque
// fournisseur : Claude Code pour Claude, OpenCode pour Copilot.
bool unavailable_texts(Provider provider, SourceStatus status, const char *&title, const char *&detail) {
  const bool claude = provider == Provider::Claude;
  switch (status) {
    case SourceStatus::Ok:
      return false;
    case SourceStatus::TokenExpired:
      if (!claude) break;  // le jeton GitHub n'expire pas : motif inattendu
      title = text::kTokenExpired;
      detail = text::kOpenClaudeCode;
      return true;
    case SourceStatus::AuthRefused:
      title = claude ? text::kAuthRefused : text::kCopilotRefused;
      detail = claude ? text::kReconnectClaudeCode : text::kReconnectOpenCode;
      return true;
    case SourceStatus::NoCredentials:
      title = claude ? text::kNoCredentials : text::kCopilotNotFound;
      detail = claude ? text::kLogInClaudeCode : text::kConnectOpenCode;
      return true;
    case SourceStatus::Disabled:
      title = text::kDisabled;
      detail = text::kSeeHost;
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
  if (report.countKnown) format_count(report.count, report.limit, view.count, sizeof(view.count));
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

// Pastille des agents : leur nombre, rien à zéro (l'écran au repos reste
// sobre). Au-delà de 99, « 99+ » tient dans la pastille.
void build_agents(const AgentCount &agents, char *out, size_t size) {
  if (!agents.known || agents.busy == 0) return;
  if (agents.busy > 99) {
    copy(out, size, "99+");
  } else {
    snprintf(out, size, "%u", (unsigned)agents.busy);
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

const char *notice_title(NoticeKind kind) {
  switch (kind) {
    case NoticeKind::Permission: return text::kPermission;
    case NoticeKind::Question: return text::kQuestion;
    case NoticeKind::Failed: return text::kFailed;
    case NoticeKind::Done: return text::kDone;
  }
  return text::kDone;
}

// Notification à afficher : la première de la file selon notice_before
// (sorte la plus urgente, puis la plus ancienne, puis l'ordre d'arrivée).
// nullptr : file vide.
const QueuedNotice *top_notice(const BeaconState &state, uint32_t nowMs) {
  const QueuedNotice *best = nullptr;
  for (size_t i = 0; i < state.notice_count(); i++) {
    const QueuedNotice &candidate = state.notice(i);
    if (best == nullptr || notice_before(candidate, *best, nowMs)) best = &candidate;
  }
  return best;
}

// Écran de notification : l'identité (logo, nom, pastille) du fournisseur
// de la session, sans anneau ni pied (l'écran prend la couleur de la sorte).
void build_notification(const BeaconState &state, const QueuedNotice &queued, uint32_t nowMs, ScreenView &view) {
  const Notice &n = queued.notice;
  NotificationView &out = view.notification;
  view.screen = Screen::Notification;
  view.provider = queued.provider;
  view.innerRing = false;
  view.logoActive = true;
  out.kind = n.kind;
  copy(out.title, sizeof(out.title), notice_title(n.kind));
  copy(out.project, sizeof(out.project), n.project);
  copy(out.session, sizeof(out.session), n.session);
  const uint32_t since = queued.since_s(nowMs);
  if (since < 60) {
    copy(out.since, sizeof(out.since), text::kJustNow);
  } else {
    char duration[16];
    format_duration(since, duration, sizeof(duration));
    const bool waiting = n.kind == NoticeKind::Permission || n.kind == NoticeKind::Question;
    snprintf(out.since, sizeof(out.since), waiting ? text::kWaitingFor : text::kEndedAgo, duration);
  }
  // « +N » : celles que les taps suivants montreront.
  const size_t others = state.notice_count() - 1;
  if (others > 0) snprintf(out.more, sizeof(out.more), text::kMore, (unsigned)others);
}

}  // namespace

ScreenView build_splash_view(const char *version) {
  ScreenView view;
  view.screen = Screen::Message;
  view.innerRing = false;
  view.bothLogos = true;
  view.logoActive = true;
  copy(view.message.title, sizeof(view.message.title), text::kAppName);
  snprintf(view.message.text, sizeof(view.message.text), text::kVersion, version);
  return view;
}

bool shown_host_message(const BeaconState &state) {
  return state.link() != LinkStatus::Disconnected && state.has_host_message();
}

bool shown_notice(const BeaconState &state, uint32_t nowMs, ShownNotice &out) {
  if (state.link() == LinkStatus::Disconnected) return false;
  if (state.has_host_message()) return false;  // le message est devant
  const QueuedNotice *top = top_notice(state, nowMs);
  if (top == nullptr) return false;
  out = {top->provider, top->notice.seq};
  return true;
}

ScreenView build_view(const BeaconState &state, Provider selected, uint32_t nowMs) {
  // Un fournisseur désactivé par l'hôte cède sa place au suivant actif.
  selected = shown_provider(state, selected);
  ScreenView view;
  view.provider = selected;
  view.innerRing = selected == Provider::Claude;

  if (state.link() == LinkStatus::Disconnected) {
    // Rien ne concerne un fournisseur en particulier : logo seul, gris.
    view.screen = Screen::Status;
    copy(view.statusTitle, sizeof(view.statusTitle), text::kDisconnected);
    copy(view.statusDetail, sizeof(view.statusDetail), text::kNoInformation);
    return view;
  }

  // Message de l'hôte : avant tout, jusqu'au tap ou à son retrait. Il ne
  // concerne aucun fournisseur : les deux logos, animés, sans nom.
  if (state.has_host_message()) {
    view.screen = Screen::Message;
    view.innerRing = false;
    view.bothLogos = true;
    view.logoActive = true;
    copy(view.message.title, sizeof(view.message.title), state.host_message().title);
    copy(view.message.text, sizeof(view.message.text), state.host_message().text);
    return view;
  }

  // Un agent attend l'utilisateur : sa notification passe avant les quotas
  // du fournisseur choisi, jusqu'au tap.
  if (const QueuedNotice *top = top_notice(state, nowMs)) {
    copy(view.providerName, sizeof(view.providerName), provider_name(top->provider));
    build_agents(state.agents(top->provider), view.agents, sizeof(view.agents));
    build_notification(state, *top, nowMs, view);
    return view;
  }

  // Liaison vivante : tout ce qui suit concerne le fournisseur choisi, même
  // si l'autre a déjà ses quotas. Un glissement passe à l'autre : les points
  // le disent, un par fournisseur actif ; un seul actif : pas de points, le
  // glissement ne fait rien.
  uint8_t active = 0;
  for (size_t i = 0; i < kProviderCount; i++) {
    if (!provider_enabled(state, (Provider)i)) continue;
    if (i == (size_t)selected) view.page = active;
    active++;
  }
  if (active > 1) view.pages = active;
  copy(view.providerName, sizeof(view.providerName), provider_name(selected));
  build_agents(state.agents(selected), view.agents, sizeof(view.agents));
  const ProviderQuotas &q = state.quotas(selected);
  if (!q.received) {
    view.screen = Screen::Status;
    copy(view.statusTitle, sizeof(view.statusTitle), text::kWaiting);
    build_waiting_detail(state.pending(selected), nowMs, view.statusDetail, sizeof(view.statusDetail));
    return view;
  }

  const char *title = nullptr;
  const char *detail = nullptr;
  if (unavailable_texts(selected, q.status, title, detail)) {
    // Quotas illisibles : l'état remplace les quotas, sans valeur ni logo
    // animé.
    view.screen = Screen::Status;
    copy(view.statusTitle, sizeof(view.statusTitle), title);
    copy(view.statusDetail, sizeof(view.statusDetail), detail);
    return view;
  }

  view.logoActive = true;
  view.testBadge = q.isTest;
  const bool stale = q.ageKnown && q.age_s(nowMs) > kStaleAfterS;
  switch (selected) {
    case Provider::Claude:
      view.screen = Screen::Quotas;
      view.fiveHour = build_window(q.fiveHour, text::kFiveHourCaption, stale, nowMs);
      view.sevenDay = build_window(q.sevenDay, text::kSevenDayCaption, stale, nowMs);
      break;
    case Provider::Copilot:
      view.screen = Screen::Monthly;
      view.month = build_window(q.month, text::kMonthCaption, stale, nowMs);
      break;
  }
  build_refresh(q, stale, nowMs, view.refresh, sizeof(view.refresh));
  return view;
}

}  // namespace beacon
