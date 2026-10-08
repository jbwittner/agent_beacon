/* Tests de la vue : ce que l'écran affiche pour chaque état.
 * Tout le comportement visible, vérifié sans écran.
 * Lancer : pio test -e test
 */
#include <string.h>
#include <unity.h>
#include "core/view_model.h"

using namespace beacon;

void setUp() {}
void tearDown() {}

static Message quota_message() {
  Message m;
  m.hasQuota = true;
  m.quota.fiveHour = {true, 0.62f, true, 5400};
  m.quota.sevenDay = {true, 0.35f, true, 3 * 86400 + 4 * 3600};
  return m;
}

static ScreenView view_after(const Message &m, uint32_t receivedMs, uint32_t nowMs) {
  BeaconState s;
  s.on_message(m, receivedMs);
  return build_view(s, Provider::Claude, nowMs);
}

static ScreenView view_after_provider(const Message &m, Provider selected) {
  BeaconState s;
  s.on_message(m, 0);
  return build_view(s, selected, 0);
}

// --- Formats -----------------------------------------------------------------

static void assert_duration(const char *expected, uint32_t seconds) {
  char out[16];
  format_duration(seconds, out, sizeof(out));
  TEST_ASSERT_EQUAL_STRING(expected, out);
}

void test_format_duration() {
  assert_duration("< 1 min", 0);
  assert_duration("< 1 min", 59);
  assert_duration("1 min", 60);
  assert_duration("59 min", 3599);
  assert_duration("1 h 00", 3600);
  assert_duration("1 h 30", 5400);
  assert_duration("4 h 59", 5 * 3600 - 1);
  assert_duration("23 h 59", 86399);
  assert_duration("1 j", 86400);
  assert_duration("3 j 4 h", 3 * 86400 + 4 * 3600 + 59 * 60);
  assert_duration("7 j", 7 * 86400);
}

void test_format_percent() {
  char out[12];
  format_percent(0.0f, out, sizeof(out));
  TEST_ASSERT_EQUAL_STRING("0 %", out);
  format_percent(0.625f, out, sizeof(out));
  TEST_ASSERT_EQUAL_STRING("63 %", out);
  format_percent(1.08f, out, sizeof(out));
  TEST_ASSERT_EQUAL_STRING("108 %", out);  // dépassement montré tel quel
}

// --- Vues de liaison --------------------------------------------------------

void test_disconnected_view() {
  BeaconState s;
  ScreenView v = build_view(s, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Screen::Status, v.screen);
  TEST_ASSERT_EQUAL_STRING("Déconnecté", v.statusTitle);
  TEST_ASSERT_EQUAL_STRING("Aucune information reçue", v.statusDetail);
  TEST_ASSERT_FALSE(v.logoActive);
}

void test_waiting_view() {
  ScreenView v = view_after(Message(), 0, 0);
  TEST_ASSERT_EQUAL(Screen::Status, v.screen);
  TEST_ASSERT_EQUAL_STRING("En attente de données", v.statusTitle);
  TEST_ASSERT_EQUAL_STRING("Liaison USB active", v.statusDetail);
}

void test_waiting_view_shows_next_measure() {
  Message m;
  m.nextKnown = true;
  m.nextInS = 840;
  ScreenView v = view_after(m, 0, 60000);
  TEST_ASSERT_EQUAL_STRING("En attente de données", v.statusTitle);
  TEST_ASSERT_EQUAL_STRING("Mesure dans 13 min", v.statusDetail);
  TEST_ASSERT_FALSE(v.logoActive);

  v = view_after(m, 0, 840000);
  TEST_ASSERT_EQUAL_STRING("Mesure en cours", v.statusDetail);
}

// --- Vue des quotas ---------------------------------------------------------

void test_valid_reception_shows_values_windows_and_unit() {
  ScreenView v = view_after(quota_message(), 0, 0);
  TEST_ASSERT_EQUAL(Screen::Quotas, v.screen);
  TEST_ASSERT_EQUAL_STRING("Claude", v.providerName);
  TEST_ASSERT_FALSE(v.testBadge);
  TEST_ASSERT_TRUE(v.logoActive);

  TEST_ASSERT_EQUAL(Tone::Normal, v.fiveHour.tone);
  TEST_ASSERT_EQUAL_STRING("62 %", v.fiveHour.value);
  TEST_ASSERT_EQUAL_STRING("5 h · utilisé", v.fiveHour.caption);
  TEST_ASSERT_EQUAL_STRING("reset dans 1 h 30", v.fiveHour.reset);
  TEST_ASSERT_EQUAL(62, v.fiveHour.arcPercent);

  TEST_ASSERT_EQUAL_STRING("35 %", v.sevenDay.value);
  TEST_ASSERT_EQUAL_STRING("7 jours · utilisé", v.sevenDay.caption);
  TEST_ASSERT_EQUAL_STRING("reset dans 3 j 4 h", v.sevenDay.reset);
}

void test_countdown_runs_without_new_message() {
  ScreenView v = view_after(quota_message(), 0, 30 * 60 * 1000);
  TEST_ASSERT_EQUAL_STRING("reset dans 1 h 00", v.fiveHour.reset);
}

void test_new_reception_updates_display() {
  BeaconState s;
  s.on_message(quota_message(), 0);
  Message next = quota_message();
  next.quota.fiveHour.used = 0.7f;
  s.on_message(next, 60000);
  TEST_ASSERT_EQUAL_STRING("70 %", build_view(s, Provider::Claude, 60000).fiveHour.value);
}

void test_missing_window_is_greyed_never_zero() {
  Message m = quota_message();
  m.quota.sevenDay = QuotaWindow();
  ScreenView v = view_after(m, 0, 0);
  TEST_ASSERT_EQUAL(Tone::Unavailable, v.sevenDay.tone);
  TEST_ASSERT_EQUAL_STRING("--", v.sevenDay.value);
  TEST_ASSERT_EQUAL_STRING("donnée absente", v.sevenDay.reset);
  TEST_ASSERT_EQUAL(0, v.sevenDay.arcPercent);
  TEST_ASSERT_EQUAL_STRING("7 jours · utilisé", v.sevenDay.caption);  // fenêtre toujours identifiée
  TEST_ASSERT_EQUAL(Tone::Normal, v.fiveHour.tone);  // l'autre fenêtre reste affichée
}

void test_unknown_reset_keeps_value() {
  Message m = quota_message();
  m.quota.fiveHour.resetKnown = false;
  ScreenView v = view_after(m, 0, 0);
  TEST_ASSERT_EQUAL(Tone::Normal, v.fiveHour.tone);
  TEST_ASSERT_EQUAL_STRING("62 %", v.fiveHour.value);
  TEST_ASSERT_EQUAL_STRING("reset inconnu", v.fiveHour.reset);
}

void test_passed_reset_greys_window() {
  ScreenView v = view_after(quota_message(), 0, 5400 * 1000);
  TEST_ASSERT_EQUAL(Tone::Unavailable, v.fiveHour.tone);
  TEST_ASSERT_EQUAL_STRING("--", v.fiveHour.value);
  TEST_ASSERT_EQUAL_STRING("reset atteint", v.fiveHour.reset);
}

void test_arc_is_capped_at_full_circle() {
  Message m = quota_message();
  m.quota.fiveHour.used = 1.3f;
  ScreenView v = view_after(m, 0, 0);
  TEST_ASSERT_EQUAL(100, v.fiveHour.arcPercent);
  TEST_ASSERT_EQUAL_STRING("130 %", v.fiveHour.value);
}

void test_fixture_is_flagged() {
  Message m = quota_message();
  m.quota.isTest = true;
  TEST_ASSERT_TRUE(view_after(m, 0, 0).testBadge);
}

// --- Seuils de couleur ----------------------------------------

static Tone five_hour_tone(float used) {
  Message m = quota_message();
  m.quota.fiveHour.used = used;
  return view_after(m, 0, 0).fiveHour.tone;
}

void test_below_warning_threshold_is_normal() {
  TEST_ASSERT_EQUAL(Tone::Normal, five_hour_tone(0.0f));
  TEST_ASSERT_EQUAL(Tone::Normal, five_hour_tone(0.79f));
  TEST_ASSERT_EQUAL(Tone::Normal, five_hour_tone(0.794f));  // affiché « 79 % »
}

void test_warning_from_80_percent() {
  TEST_ASSERT_EQUAL(Tone::Warning, five_hour_tone(0.80f));
  TEST_ASSERT_EQUAL(Tone::Warning, five_hour_tone(0.795f));  // affiché « 80 % » : jaune aussi
  TEST_ASSERT_EQUAL(Tone::Warning, five_hour_tone(0.94f));
  TEST_ASSERT_EQUAL(Tone::Warning, five_hour_tone(0.944f));  // affiché « 94 % »
}

void test_critical_from_95_percent() {
  TEST_ASSERT_EQUAL(Tone::Critical, five_hour_tone(0.945f));  // affiché « 95 % »
  TEST_ASSERT_EQUAL(Tone::Critical, five_hour_tone(0.95f));
  TEST_ASSERT_EQUAL(Tone::Critical, five_hour_tone(1.0f));
  TEST_ASSERT_EQUAL(Tone::Critical, five_hour_tone(1.3f));  // dépassement
}

void test_thresholds_apply_to_each_window_independently() {
  Message m = quota_message();
  m.quota.fiveHour.used = 0.97f;
  m.quota.sevenDay.used = 0.50f;
  ScreenView v = view_after(m, 0, 0);
  TEST_ASSERT_EQUAL(Tone::Critical, v.fiveHour.tone);
  TEST_ASSERT_EQUAL(Tone::Normal, v.sevenDay.tone);

  m.quota.fiveHour.used = 0.10f;
  m.quota.sevenDay.used = 0.85f;
  v = view_after(m, 0, 0);
  TEST_ASSERT_EQUAL(Tone::Normal, v.fiveHour.tone);
  TEST_ASSERT_EQUAL(Tone::Warning, v.sevenDay.tone);
}

void test_missing_window_never_gets_threshold_colour() {
  Message m = quota_message();
  m.quota.fiveHour.used = 0.99f;
  m.quota.sevenDay = QuotaWindow();
  ScreenView v = view_after(m, 0, 0);
  TEST_ASSERT_EQUAL(Tone::Critical, v.fiveHour.tone);
  TEST_ASSERT_EQUAL(Tone::Unavailable, v.sevenDay.tone);
}

void test_back_to_normal_after_reset() {
  BeaconState s;
  Message full = quota_message();
  full.quota.fiveHour = {true, 0.98f, true, 60};
  s.on_message(full, 0);
  TEST_ASSERT_EQUAL(Tone::Critical, build_view(s, Provider::Claude, 0).fiveHour.tone);

  // Reset passé sans nouveau message : grisé, plus de rouge
  TEST_ASSERT_EQUAL(Tone::Unavailable, build_view(s, Provider::Claude, 60000).fiveHour.tone);

  // Nouvelle fenêtre, peu consommée : couleur normale
  Message fresh = quota_message();
  fresh.quota.fiveHour = {true, 0.02f, true, 5 * 3600};
  s.on_message(fresh, 61000);
  TEST_ASSERT_EQUAL(Tone::Normal, build_view(s, Provider::Claude, 61000).fiveHour.tone);
}

// --- Quotas illisibles côté PC ----------------------------------------------

static Message status_message(SourceStatus status) {
  Message m;
  m.hasQuota = true;
  m.quota.status = status;
  return m;
}

void test_expired_token_shows_standby() {
  ScreenView v = view_after(status_message(SourceStatus::TokenExpired), 0, 0);
  TEST_ASSERT_EQUAL(Screen::Status, v.screen);
  TEST_ASSERT_EQUAL_STRING("En veille", v.statusTitle);
  TEST_ASSERT_EQUAL_STRING("Ouvre Claude Code", v.statusDetail);
  TEST_ASSERT_FALSE(v.logoActive);
}

void test_each_status_has_its_own_screen() {
  const struct {
    SourceStatus status;
    const char *title;
    const char *detail;
  } cases[] = {
      {SourceStatus::AuthRefused, "Accès Claude refusé", "Reconnecte Claude Code"},
      {SourceStatus::NoCredentials, "Claude Code introuvable", "Connecte-toi à Claude Code"},
      {SourceStatus::Unavailable, "Quotas indisponibles", "Voir beacon-host sur le PC"},
  };
  for (const auto &c : cases) {
    ScreenView v = view_after(status_message(c.status), 0, 0);
    TEST_ASSERT_EQUAL(Screen::Status, v.screen);
    TEST_ASSERT_EQUAL_STRING(c.title, v.statusTitle);
    TEST_ASSERT_EQUAL_STRING(c.detail, v.statusDetail);
  }
}

void test_status_replaces_quotas_then_quotas_come_back() {
  BeaconState s;
  s.on_message(quota_message(), 0);
  TEST_ASSERT_EQUAL(Screen::Quotas, build_view(s, Provider::Claude, 0).screen);

  s.on_message(status_message(SourceStatus::TokenExpired), 1000);
  TEST_ASSERT_EQUAL(Screen::Status, build_view(s, Provider::Claude, 1000).screen);

  // Claude Code a renouvelé le jeton : reprise sans action sur le Beacon.
  s.on_message(quota_message(), 2000);
  ScreenView v = build_view(s, Provider::Claude, 2000);
  TEST_ASSERT_EQUAL(Screen::Quotas, v.screen);
  TEST_ASSERT_EQUAL_STRING("62 %", v.fiveHour.value);
}

// --- Copilot et alternance au toucher -----------------------------------------

static Message copilot_message() {
  Message m;
  m.hasQuota = true;
  m.quota.provider = Provider::Copilot;
  m.quota.month = {true, 0.3952f, true, 23 * 86400 + 14 * 3600, true, 2371, 6000};
  return m;
}

void test_format_count() {
  char out[kViewTextSize];
  format_count(2371, 6000, out, sizeof(out));
  TEST_ASSERT_EQUAL_STRING("2 371 / 6 000", out);
  format_count(0, 300, out, sizeof(out));
  TEST_ASSERT_EQUAL_STRING("0 / 300", out);
  format_count(1005, 1000000, out, sizeof(out));
  TEST_ASSERT_EQUAL_STRING("1 005 / 1 000 000", out);
}

void test_swipe_alternates_providers() {
  const BeaconState s;
  TEST_ASSERT_EQUAL(Provider::Copilot, next_provider(s, Provider::Claude));
  TEST_ASSERT_EQUAL(Provider::Claude, next_provider(s, Provider::Copilot));
  TEST_ASSERT_EQUAL(Provider::Copilot, previous_provider(s, Provider::Claude));
  TEST_ASSERT_EQUAL(Provider::Claude, previous_provider(s, Provider::Copilot));
}

void test_copilot_shows_one_ring_with_counts() {
  BeaconState s;
  s.on_message(copilot_message(), 0);
  ScreenView v = build_view(s, Provider::Copilot, 0);
  TEST_ASSERT_EQUAL(Screen::Monthly, v.screen);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);
  TEST_ASSERT_FALSE(v.innerRing);
  TEST_ASSERT_TRUE(v.logoActive);
  TEST_ASSERT_EQUAL_STRING("Copilot", v.providerName);
  TEST_ASSERT_EQUAL_STRING("40 %", v.month.value);
  TEST_ASSERT_EQUAL_UINT8(40, v.month.arcPercent);
  TEST_ASSERT_EQUAL(Tone::Normal, v.month.tone);
  TEST_ASSERT_EQUAL_STRING("crédits du mois · utilisé", v.month.caption);
  TEST_ASSERT_EQUAL_STRING("2 371 / 6 000", v.month.count);
  TEST_ASSERT_EQUAL_STRING("reset dans 23 j 14 h", v.month.reset);
}

void test_copilot_thresholds_and_missing_counts() {
  Message m = copilot_message();
  m.quota.month.used = 0.85f;
  m.quota.month.countKnown = false;
  ScreenView v = view_after_provider(m, Provider::Copilot);
  TEST_ASSERT_EQUAL(Tone::Warning, v.month.tone);
  TEST_ASSERT_EQUAL_STRING("", v.month.count);  // pas de compteur : rien d'inventé

  m.quota.month = QuotaWindow();  // fenêtre absente : grisée, jamais 0 %
  v = view_after_provider(m, Provider::Copilot);
  TEST_ASSERT_EQUAL(Tone::Unavailable, v.month.tone);
  TEST_ASSERT_EQUAL_STRING("--", v.month.value);
  TEST_ASSERT_EQUAL_STRING("donnée absente", v.month.reset);
  TEST_ASSERT_EQUAL_STRING("", v.month.count);
}

void test_stale_copilot_keeps_counts_greyed() {
  Message m = copilot_message();
  m.quota.ageKnown = true;
  m.quota.ageS = kStaleAfterS + 60;
  ScreenView v = view_after_provider(m, Provider::Copilot);
  TEST_ASSERT_EQUAL(Tone::Stale, v.month.tone);
  TEST_ASSERT_EQUAL_STRING("2 371 / 6 000", v.month.count);
}

void test_selected_provider_waits_for_its_own_data() {
  BeaconState s;
  s.on_message(quota_message(), 0);  // Claude seulement
  Message pending;
  pending.pendingProvider = Provider::Copilot;
  pending.nextKnown = true;
  pending.nextInS = 300;
  s.on_message(pending, 0);

  ScreenView v = build_view(s, Provider::Copilot, 0);
  TEST_ASSERT_EQUAL(Screen::Status, v.screen);
  TEST_ASSERT_EQUAL_STRING("Copilot", v.providerName);
  TEST_ASSERT_EQUAL_STRING("En attente de données", v.statusTitle);
  TEST_ASSERT_EQUAL_STRING("Mesure dans 5 min", v.statusDetail);
  TEST_ASSERT_FALSE(v.logoActive);

  // Claude reste affichable tel quel.
  TEST_ASSERT_EQUAL(Screen::Quotas, build_view(s, Provider::Claude, 0).screen);
}

void test_copilot_statuses_name_opencode() {
  const struct {
    SourceStatus status;
    const char *title;
    const char *detail;
  } cases[] = {
      {SourceStatus::AuthRefused, "Accès Copilot refusé", "Reconnecte OpenCode"},
      {SourceStatus::NoCredentials, "Copilot introuvable", "Connecte-toi dans OpenCode"},
      {SourceStatus::TokenExpired, "Quotas indisponibles", "Voir beacon-host sur le PC"},
      {SourceStatus::Unavailable, "Quotas indisponibles", "Voir beacon-host sur le PC"},
  };
  for (const auto &c : cases) {
    Message m = status_message(c.status);
    m.quota.provider = Provider::Copilot;
    ScreenView v = view_after_provider(m, Provider::Copilot);
    TEST_ASSERT_EQUAL(Screen::Status, v.screen);
    TEST_ASSERT_EQUAL_STRING("Copilot", v.providerName);
    TEST_ASSERT_EQUAL_STRING(c.title, v.statusTitle);
    TEST_ASSERT_EQUAL_STRING(c.detail, v.statusDetail);
  }
}

void test_disconnected_names_no_provider() {
  BeaconState s;
  ScreenView v = build_view(s, Provider::Copilot, 0);
  TEST_ASSERT_EQUAL(Screen::Status, v.screen);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);  // logo du choix courant, gris
  TEST_ASSERT_FALSE(v.innerRing);
  TEST_ASSERT_EQUAL_STRING("", v.providerName);
}

// --- Mesure ancienne et minuteur ------------------------------------------------

static Message timed_message(uint32_t ageS, bool nextKnown, uint32_t nextInS) {
  Message m = quota_message();
  m.quota.ageKnown = true;
  m.quota.ageS = ageS;
  m.quota.nextKnown = nextKnown;
  m.quota.nextInS = nextInS;
  return m;
}

void test_countdown_to_next_refresh() {
  ScreenView v = view_after(timed_message(0, true, 420), 0, 0);
  TEST_ASSERT_EQUAL_STRING("Maj : 7 min", v.refresh);
  // Décompté localement entre deux messages.
  v = view_after(timed_message(0, true, 420), 0, 181000);
  TEST_ASSERT_EQUAL_STRING("Maj : 3 min", v.refresh);
  v = view_after(timed_message(0, true, 420), 0, 420000);
  TEST_ASSERT_EQUAL_STRING("Maj : en cours", v.refresh);
}

void test_no_refresh_line_without_host_information() {
  TEST_ASSERT_EQUAL_STRING("", view_after(quota_message(), 0, 0).refresh);
  TEST_ASSERT_EQUAL_STRING("", view_after(timed_message(60, false, 0), 0, 0).refresh);
}

void test_old_measure_is_greyed_with_its_age() {
  // 19 min : encore à jour, couleurs normales.
  ScreenView v = view_after(timed_message(19 * 60, true, 240), 0, 0);
  TEST_ASSERT_EQUAL(Tone::Normal, v.fiveHour.tone);

  // 21 min (vieillie localement) : valeur gardée, grisée, âge affiché.
  v = view_after(timed_message(19 * 60, true, 240), 0, 120000);
  TEST_ASSERT_EQUAL(Tone::Stale, v.fiveHour.tone);
  TEST_ASSERT_EQUAL(Tone::Stale, v.sevenDay.tone);
  TEST_ASSERT_EQUAL_STRING("62 %", v.fiveHour.value);
  TEST_ASSERT_EQUAL(62, v.fiveHour.arcPercent);
  TEST_ASSERT_EQUAL_STRING("il y a 21 min · Maj : 2 min", v.refresh);
  TEST_ASSERT_TRUE(v.logoActive);
}

void test_stale_threshold_is_exclusive() {
  TEST_ASSERT_EQUAL(Tone::Normal, view_after(timed_message(kStaleAfterS, false, 0), 0, 0).fiveHour.tone);
  TEST_ASSERT_EQUAL(Tone::Stale, view_after(timed_message(kStaleAfterS + 1, false, 0), 0, 0).fiveHour.tone);
}

void test_old_measure_never_gets_threshold_colour() {
  Message m = timed_message(30 * 60, false, 0);
  m.quota.fiveHour.used = 0.97f;
  ScreenView v = view_after(m, 0, 0);
  TEST_ASSERT_EQUAL(Tone::Stale, v.fiveHour.tone);
  TEST_ASSERT_EQUAL_STRING("mesuré il y a 30 min", v.refresh);
}

void test_old_measure_refreshing_and_passed_reset() {
  Message m = timed_message(25 * 60, true, 0);
  m.quota.fiveHour = {true, 0.62f, true, 10};
  ScreenView v = view_after(m, 0, 11000);
  TEST_ASSERT_EQUAL_STRING("il y a 25 min · Maj : en cours", v.refresh);
  // Reset passé : la valeur n'est plus montrée du tout, même grisée.
  TEST_ASSERT_EQUAL(Tone::Unavailable, v.fiveHour.tone);
  TEST_ASSERT_EQUAL_STRING("--", v.fiveHour.value);
}

// --- Agents en cours ----------------------------------------------------------

static ScreenView view_with_agents(bool known, uint16_t busy, Provider selected = Provider::Claude) {
  Message m = quota_message();
  m.agents.known = known;
  m.agents.busy = busy;
  return view_after_provider(m, selected);
}

void test_agents_badge_shows_busy_count() {
  TEST_ASSERT_EQUAL_STRING("2", view_with_agents(true, 2).agents);
  TEST_ASSERT_EQUAL_STRING("99+", view_with_agents(true, 120).agents);
  // Aucun agent, ou hôte qui ne compte pas : pas de pastille.
  TEST_ASSERT_EQUAL_STRING("", view_with_agents(true, 0).agents);
  TEST_ASSERT_EQUAL_STRING("", view_with_agents(false, 0).agents);
}

void test_agents_badge_belongs_to_its_provider() {
  // Les agents de Claude Code ne s'affichent pas sur l'écran Copilot.
  TEST_ASSERT_EQUAL_STRING("", view_with_agents(true, 2, Provider::Copilot).agents);
}

void test_agents_badge_on_status_screens() {
  Message m;
  m.agents.known = true;
  m.agents.busy = 1;
  const ScreenView view = view_after_provider(m, Provider::Claude);
  TEST_ASSERT_EQUAL(Screen::Status, view.screen);  // en attente de données
  TEST_ASSERT_EQUAL_STRING("1", view.agents);

  BeaconState s;
  s.on_message(m, 0);
  s.tick(kLinkTimeoutMs + 1);
  TEST_ASSERT_EQUAL_STRING("", build_view(s, Provider::Claude, kLinkTimeoutMs + 1).agents);
}

// --- Notifications d'agents ---------------------------------------------------

// Ajoute une notification à la ligne `m`, après celles qu'elle a déjà.
static Message add_notice(Message m, NoticeKind kind, uint32_t seq, uint32_t sinceS) {
  const bool claude = m.pendingProvider == Provider::Claude;
  Notice &n = m.notices.items[m.notices.count++];
  n.kind = kind;
  n.seq = seq;
  n.sinceS = sinceS;
  strcpy(n.project, claude ? "agent_beacon" : "site-vitrine");
  strcpy(n.session, claude ? "agent-beacon-97" : "Refonte de la page d'accueil");
  return m;
}

static Message notice_line(Provider provider, NoticeKind kind, uint32_t seq, uint32_t sinceS) {
  Message m;
  m.pendingProvider = provider;
  return add_notice(m, kind, seq, sinceS);
}

void test_notification_titles() {
  const NoticeKind kinds[] = {NoticeKind::Permission, NoticeKind::Question, NoticeKind::Failed, NoticeKind::Done};
  const char *titles[] = {"Autorisation demandée", "Question posée", "Échec", "Terminé"};
  for (size_t i = 0; i < 4; i++) {
    BeaconState s;
    s.on_message(notice_line(Provider::Claude, kinds[i], 1, 0), 0);
    const ScreenView v = build_view(s, Provider::Claude, 0);
    TEST_ASSERT_EQUAL(Screen::Notification, v.screen);
    TEST_ASSERT_EQUAL(kinds[i], v.notification.kind);
    TEST_ASSERT_EQUAL_STRING(titles[i], v.notification.title);
    TEST_ASSERT_EQUAL_STRING("agent_beacon", v.notification.project);
    TEST_ASSERT_EQUAL_STRING("agent-beacon-97", v.notification.session);
    TEST_ASSERT_EQUAL_STRING("", v.notification.more);
  }
}

void test_notification_shows_its_provider() {
  // Copilot choisi ou non : la notification porte l'identité de sa session.
  BeaconState s;
  s.on_message(quota_message(), 0);
  Message m = notice_line(Provider::Copilot, NoticeKind::Question, 1, 0);
  m.agents.known = true;
  m.agents.busy = 2;
  s.on_message(m, 0);
  const ScreenView v = build_view(s, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Screen::Notification, v.screen);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);
  TEST_ASSERT_EQUAL_STRING("Copilot", v.providerName);
  TEST_ASSERT_EQUAL_STRING("2", v.agents);
  TEST_ASSERT_FALSE(v.innerRing);
  TEST_ASSERT_TRUE(v.logoActive);
  TEST_ASSERT_EQUAL_STRING("", v.refresh);
}

void test_notification_priority() {
  // Autorisation (Copilot) avant tour terminé (Claude), même plus récente.
  BeaconState s;
  s.on_message(notice_line(Provider::Claude, NoticeKind::Done, 1, 600), 0);
  s.on_message(notice_line(Provider::Copilot, NoticeKind::Permission, 2, 10), 0);
  ScreenView v = build_view(s, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);
  TEST_ASSERT_EQUAL(NoticeKind::Permission, v.notification.kind);
  TEST_ASSERT_EQUAL_STRING("+1", v.notification.more);

  // Même sorte : la plus ancienne, d'un fournisseur à l'autre…
  BeaconState t;
  t.on_message(notice_line(Provider::Claude, NoticeKind::Question, 1, 60), 0);
  t.on_message(notice_line(Provider::Copilot, NoticeKind::Question, 2, 300), 0);
  TEST_ASSERT_EQUAL(Provider::Copilot, build_view(t, Provider::Claude, 0).provider);

  // … et dans la liste d'un fournisseur, quel que soit son ordre.
  BeaconState u;
  u.on_message(add_notice(notice_line(Provider::Claude, NoticeKind::Done, 1, 60), NoticeKind::Question, 2, 5), 0);
  TEST_ASSERT_EQUAL(NoticeKind::Question, build_view(u, Provider::Claude, 0).notification.kind);
}

void test_notification_more_counts_the_next_ones() {
  BeaconState s;
  s.on_message(add_notice(notice_line(Provider::Claude, NoticeKind::Permission, 1, 0), NoticeKind::Done, 3, 0), 0);
  s.on_message(notice_line(Provider::Copilot, NoticeKind::Done, 2, 0), 0);
  TEST_ASSERT_EQUAL_STRING("+2", build_view(s, Provider::Claude, 0).notification.more);
  // Une retirée ne compte plus.
  s.dismiss_notice(1);
  TEST_ASSERT_EQUAL_STRING("+1", build_view(s, Provider::Claude, 0).notification.more);
}

void test_notification_elapsed_time() {
  BeaconState s;
  s.on_message(notice_line(Provider::Claude, NoticeKind::Permission, 1, 30), 0);
  TEST_ASSERT_EQUAL_STRING("à l'instant", build_view(s, Provider::Claude, 0).notification.since);
  TEST_ASSERT_EQUAL_STRING("depuis 3 min", build_view(s, Provider::Claude, 150000).notification.since);

  BeaconState t;
  t.on_message(notice_line(Provider::Claude, NoticeKind::Done, 1, 3900), 0);
  TEST_ASSERT_EQUAL_STRING("il y a 1 h 05", build_view(t, Provider::Claude, 0).notification.since);
  BeaconState u;
  u.on_message(notice_line(Provider::Claude, NoticeKind::Failed, 1, 300), 0);
  TEST_ASSERT_EQUAL_STRING("il y a 5 min", build_view(u, Provider::Claude, 0).notification.since);
}

void test_notification_without_texts() {
  BeaconState s;
  Message m = notice_line(Provider::Claude, NoticeKind::Done, 1, 0);
  m.notices.items[0].project[0] = '\0';
  m.notices.items[0].session[0] = '\0';
  s.on_message(m, 0);
  const ScreenView v = build_view(s, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Screen::Notification, v.screen);
  TEST_ASSERT_EQUAL_STRING("", v.notification.project);
  TEST_ASSERT_EQUAL_STRING("", v.notification.session);
}

void test_notification_over_status_screens() {
  // En attente de données…
  BeaconState s;
  s.on_message(notice_line(Provider::Claude, NoticeKind::Question, 1, 0), 0);
  TEST_ASSERT_EQUAL(Screen::Notification, build_view(s, Provider::Claude, 0).screen);
  // … et quotas illisibles.
  Message expired = quota_message();
  expired.quota.status = SourceStatus::TokenExpired;
  expired.notices = notice_line(Provider::Claude, NoticeKind::Question, 1, 0).notices;
  BeaconState t;
  t.on_message(expired, 0);
  TEST_ASSERT_EQUAL(Screen::Notification, build_view(t, Provider::Claude, 0).screen);
}

void test_touch_dismisses_one_notification_at_a_time() {
  BeaconState s;
  s.on_message(quota_message(), 0);
  s.on_message(add_notice(notice_line(Provider::Claude, NoticeKind::Done, 4, 0), NoticeKind::Done, 5, 0), 0);
  s.on_message(notice_line(Provider::Copilot, NoticeKind::Permission, 6, 0), 0);

  // Tap après tap : chacune à son tour, la plus urgente d'abord.
  const uint32_t expected[] = {6, 4, 5};
  for (uint32_t seq : expected) {
    ShownNotice shown;
    TEST_ASSERT_TRUE(shown_notice(s, 0, shown));
    TEST_ASSERT_EQUAL_UINT32(seq, shown.seq);
    TEST_ASSERT_EQUAL(seq == 6 ? Provider::Copilot : Provider::Claude, shown.provider);
    TEST_ASSERT_EQUAL(Screen::Notification, build_view(s, Provider::Claude, 0).screen);
    s.dismiss_notice(shown.seq);
  }
  // File vide : retour au fournisseur choisi.
  ShownNotice none;
  TEST_ASSERT_FALSE(shown_notice(s, 0, none));
  TEST_ASSERT_EQUAL(Screen::Quotas, build_view(s, Provider::Claude, 0).screen);
  TEST_ASSERT_EQUAL(Provider::Claude, build_view(s, Provider::Claude, 0).provider);

  // Une nouvelle poussée réaffiche l'écran, seule.
  s.on_message(notice_line(Provider::Claude, NoticeKind::Question, 7, 0), 1000);
  ShownNotice next;
  TEST_ASSERT_TRUE(shown_notice(s, 1000, next));
  TEST_ASSERT_EQUAL_UINT32(7, next.seq);
  TEST_ASSERT_EQUAL_STRING("", build_view(s, Provider::Claude, 1000).notification.more);
}

void test_notification_cleared_by_the_host() {
  // Répondue sur le PC : l'hôte la lève, la suivante s'affiche sans tap.
  BeaconState s;
  s.on_message(quota_message(), 0);
  s.on_message(add_notice(notice_line(Provider::Claude, NoticeKind::Permission, 1, 0), NoticeKind::Done, 2, 0), 0);
  TEST_ASSERT_EQUAL(NoticeKind::Permission, build_view(s, Provider::Claude, 0).notification.kind);
  Message cleared;
  cleared.pendingProvider = Provider::Claude;
  cleared.cleared.seqs[cleared.cleared.count++] = 1;
  s.on_message(cleared, 1000);
  const ScreenView v = build_view(s, Provider::Claude, 1000);
  TEST_ASSERT_EQUAL(NoticeKind::Done, v.notification.kind);
  TEST_ASSERT_EQUAL_STRING("", v.notification.more);
}

void test_no_notification_when_disconnected() {
  BeaconState s;
  ShownNotice shown;
  TEST_ASSERT_FALSE(shown_notice(s, 0, shown));
  s.on_message(notice_line(Provider::Claude, NoticeKind::Permission, 1, 0), 0);
  s.tick(kLinkTimeoutMs + 1);
  TEST_ASSERT_EQUAL(Screen::Status, build_view(s, Provider::Claude, kLinkTimeoutMs + 1).screen);
  TEST_ASSERT_FALSE(shown_notice(s, kLinkTimeoutMs + 1, shown));
}

// --- Message plein écran de l'hôte ---------------------------------------------

static Message host_message_line(const char *title, const char *text) {
  Message m;
  m.pendingValid = false;
  m.hasHostMessage = true;
  strcpy(m.hostMessage.title, title);
  strcpy(m.hostMessage.text, text);
  return m;
}

void test_host_message_comes_before_everything() {
  BeaconState s;
  s.on_message(quota_message(), 0);
  s.on_message(notice_line(Provider::Copilot, NoticeKind::Permission, 1, 0), 0);
  s.on_message(host_message_line("Agent Beacon", "Démonstration"), 0);
  const ScreenView v = build_view(s, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Screen::Message, v.screen);
  TEST_ASSERT_EQUAL_STRING("Agent Beacon", v.message.title);
  TEST_ASSERT_EQUAL_STRING("Démonstration", v.message.text);
  // Aucun fournisseur : les deux logos animés, sans nom ni anneau intérieur.
  TEST_ASSERT_TRUE(v.bothLogos);
  TEST_ASSERT_TRUE(v.logoActive);
  TEST_ASSERT_EQUAL_STRING("", v.providerName);
  TEST_ASSERT_EQUAL_STRING("", v.agents);
  TEST_ASSERT_FALSE(v.innerRing);
  // Un tap le retire, lui d'abord : la notification reste en file.
  ShownNotice shown;
  TEST_ASSERT_TRUE(shown_host_message(s));
  TEST_ASSERT_FALSE(shown_notice(s, 0, shown));
  s.dismiss_host_message();
  TEST_ASSERT_FALSE(shown_host_message(s));
  TEST_ASSERT_EQUAL(Screen::Notification, build_view(s, Provider::Claude, 0).screen);
  TEST_ASSERT_FALSE(build_view(s, Provider::Claude, 0).bothLogos);
}

void test_host_message_is_forgotten_on_link_loss() {
  BeaconState s;
  s.on_message(host_message_line("Fin", ""), 0);
  s.tick(kLinkTimeoutMs + 1);
  TEST_ASSERT_FALSE(shown_host_message(s));
  TEST_ASSERT_EQUAL(Screen::Status, build_view(s, Provider::Claude, kLinkTimeoutMs + 1).screen);
}

void test_splash_shows_name_and_version() {
  const ScreenView v = build_splash_view("v1.2.0");
  TEST_ASSERT_EQUAL(Screen::Message, v.screen);
  TEST_ASSERT_EQUAL_STRING("Agent Beacon", v.message.title);
  TEST_ASSERT_EQUAL_STRING("Version v1.2.0", v.message.text);
  TEST_ASSERT_TRUE(v.bothLogos);
  TEST_ASSERT_TRUE(v.logoActive);
  TEST_ASSERT_FALSE(v.innerRing);
  TEST_ASSERT_EQUAL_STRING("", v.providerName);
}

// --- Points de page -----------------------------------------------------------

static void assert_pages(const ScreenView &v, Provider selected) {
  TEST_ASSERT_EQUAL_UINT8(kProviderCount, v.pages);
  TEST_ASSERT_EQUAL_UINT8((uint8_t)selected, v.page);
}

void test_page_dots_on_provider_screens() {
  // En attente, quotas et état illisible : le glissement change de
  // fournisseur, les points montrent lequel.
  BeaconState s;
  s.on_message(Message(), 0);
  assert_pages(build_view(s, Provider::Claude, 0), Provider::Claude);
  assert_pages(build_view(s, Provider::Copilot, 0), Provider::Copilot);
  s.on_message(quota_message(), 0);
  assert_pages(build_view(s, Provider::Claude, 0), Provider::Claude);
  Message expired = quota_message();
  expired.quota.status = SourceStatus::TokenExpired;
  s.on_message(expired, 0);
  TEST_ASSERT_EQUAL(Screen::Status, build_view(s, Provider::Claude, 0).screen);
  assert_pages(build_view(s, Provider::Claude, 0), Provider::Claude);
}

void test_no_page_dots_elsewhere() {
  // Déconnecté : aucun fournisseur à choisir.
  BeaconState s;
  TEST_ASSERT_EQUAL_UINT8(0, build_view(s, Provider::Copilot, 0).pages);
  // Notification : un glissement ne doit pas la faire passer.
  s.on_message(notice_line(Provider::Claude, NoticeKind::Permission, 1, 0), 0);
  TEST_ASSERT_EQUAL_UINT8(0, build_view(s, Provider::Claude, 0).pages);
  // Message de l'hôte et écran de démarrage.
  s.on_message(host_message_line("Agent Beacon", ""), 0);
  TEST_ASSERT_EQUAL_UINT8(0, build_view(s, Provider::Claude, 0).pages);
  TEST_ASSERT_EQUAL_UINT8(0, build_splash_view("v1.2.0").pages);
}

// --- Fournisseur désactivé par l'hôte (D52) ------------------------------------

static Message disabled_message(Provider provider) {
  Message m = status_message(SourceStatus::Disabled);
  m.quota.provider = provider;
  return m;
}

void test_disabled_provider_leaves_rotation() {
  BeaconState s;
  s.on_message(quota_message(), 0);
  s.on_message(disabled_message(Provider::Copilot), 0);
  TEST_ASSERT_TRUE(provider_enabled(s, Provider::Claude));
  TEST_ASSERT_FALSE(provider_enabled(s, Provider::Copilot));
  // Seul actif : Claude, sans points de page ; le glissement n'a nulle part
  // où aller.
  const ScreenView v = build_view(s, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Screen::Quotas, v.screen);
  TEST_ASSERT_EQUAL_UINT8(0, v.pages);
  TEST_ASSERT_EQUAL(Provider::Claude, next_provider(s, Provider::Claude));
  TEST_ASSERT_EQUAL(Provider::Claude, previous_provider(s, Provider::Claude));
}

void test_disabled_selected_provider_gives_way() {
  // Copilot choisi (glissement, `show`) puis désactivé : Claude s'affiche.
  BeaconState s;
  s.on_message(quota_message(), 0);
  s.on_message(disabled_message(Provider::Copilot), 0);
  TEST_ASSERT_EQUAL(Provider::Claude, shown_provider(s, Provider::Copilot));
  ScreenView v = build_view(s, Provider::Copilot, 0);
  TEST_ASSERT_EQUAL(Provider::Claude, v.provider);
  TEST_ASSERT_EQUAL(Screen::Quotas, v.screen);
  TEST_ASSERT_EQUAL_STRING("Claude", v.providerName);
  TEST_ASSERT_TRUE(v.innerRing);

  // Claude désactivé, Copilot actif : Copilot, même choisi Claude.
  BeaconState t;
  t.on_message(disabled_message(Provider::Claude), 0);
  v = build_view(t, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);
  TEST_ASSERT_EQUAL_STRING("Copilot", v.providerName);
  TEST_ASSERT_EQUAL(Screen::Status, v.screen);  // pas encore de quotas
  TEST_ASSERT_EQUAL_STRING("En attente de données", v.statusTitle);
  TEST_ASSERT_EQUAL_UINT8(0, v.pages);
}

void test_reenabled_provider_comes_back() {
  BeaconState s;
  s.on_message(disabled_message(Provider::Copilot), 0);
  TEST_ASSERT_EQUAL_UINT8(0, build_view(s, Provider::Claude, 0).pages);
  // Réactivé : son prochain `quota` sans `status` le remet dans la rotation.
  s.on_message(copilot_message(), 1000);
  ScreenView v = build_view(s, Provider::Copilot, 1000);
  TEST_ASSERT_EQUAL(Screen::Monthly, v.screen);
  TEST_ASSERT_EQUAL_UINT8(kProviderCount, v.pages);
  TEST_ASSERT_EQUAL_UINT8(1, v.page);
}

void test_page_counts_only_enabled_providers() {
  // Claude désactivé : Copilot seul, rang 0, sans points.
  BeaconState s;
  s.on_message(disabled_message(Provider::Claude), 0);
  s.on_message(copilot_message(), 0);
  const ScreenView v = build_view(s, Provider::Copilot, 0);
  TEST_ASSERT_EQUAL(Screen::Monthly, v.screen);
  TEST_ASSERT_EQUAL_UINT8(0, v.pages);
  TEST_ASSERT_EQUAL_UINT8(0, v.page);
}

void test_all_disabled_shows_selected_as_disabled() {
  // L'hôte refuse cette configuration ; si elle arrive quand même, l'écran le
  // dit plutôt que de montrer des quotas qui n'existent pas.
  BeaconState s;
  s.on_message(disabled_message(Provider::Claude), 0);
  s.on_message(disabled_message(Provider::Copilot), 0);
  TEST_ASSERT_EQUAL(Provider::Copilot, shown_provider(s, Provider::Copilot));
  const ScreenView v = build_view(s, Provider::Copilot, 0);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);
  TEST_ASSERT_EQUAL(Screen::Status, v.screen);
  TEST_ASSERT_EQUAL_STRING("Désactivé", v.statusTitle);
  TEST_ASSERT_EQUAL_STRING("Voir beacon-host sur le PC", v.statusDetail);
  TEST_ASSERT_EQUAL_UINT8(0, v.pages);
}

void test_disabled_is_forgotten_on_link_loss() {
  BeaconState s;
  s.on_message(disabled_message(Provider::Copilot), 0);
  TEST_ASSERT_TRUE(s.tick(kLinkTimeoutMs + 1));
  TEST_ASSERT_TRUE(provider_enabled(s, Provider::Copilot));
  // Reprise : les deux en attente, avec leurs points, jusqu'au prochain statut.
  s.on_message(Message(), kLinkTimeoutMs + 2);
  const ScreenView v = build_view(s, Provider::Copilot, kLinkTimeoutMs + 2);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);
  TEST_ASSERT_EQUAL_UINT8(kProviderCount, v.pages);
}

void test_disabled_provider_notifications_still_show() {
  BeaconState s;
  s.on_message(quota_message(), 0);
  s.on_message(disabled_message(Provider::Copilot), 0);
  s.on_message(notice_line(Provider::Copilot, NoticeKind::Question, 1, 0), 0);
  const ScreenView v = build_view(s, Provider::Claude, 0);
  TEST_ASSERT_EQUAL(Screen::Notification, v.screen);
  TEST_ASSERT_EQUAL(Provider::Copilot, v.provider);
  TEST_ASSERT_EQUAL_STRING("Copilot", v.providerName);
}

int main() {
  UNITY_BEGIN();
  RUN_TEST(test_format_duration);
  RUN_TEST(test_format_percent);
  RUN_TEST(test_disconnected_view);
  RUN_TEST(test_waiting_view);
  RUN_TEST(test_waiting_view_shows_next_measure);
  RUN_TEST(test_valid_reception_shows_values_windows_and_unit);
  RUN_TEST(test_countdown_runs_without_new_message);
  RUN_TEST(test_new_reception_updates_display);
  RUN_TEST(test_missing_window_is_greyed_never_zero);
  RUN_TEST(test_unknown_reset_keeps_value);
  RUN_TEST(test_passed_reset_greys_window);
  RUN_TEST(test_arc_is_capped_at_full_circle);
  RUN_TEST(test_fixture_is_flagged);
  RUN_TEST(test_below_warning_threshold_is_normal);
  RUN_TEST(test_warning_from_80_percent);
  RUN_TEST(test_critical_from_95_percent);
  RUN_TEST(test_thresholds_apply_to_each_window_independently);
  RUN_TEST(test_missing_window_never_gets_threshold_colour);
  RUN_TEST(test_back_to_normal_after_reset);
  RUN_TEST(test_expired_token_shows_standby);
  RUN_TEST(test_each_status_has_its_own_screen);
  RUN_TEST(test_status_replaces_quotas_then_quotas_come_back);
  RUN_TEST(test_countdown_to_next_refresh);
  RUN_TEST(test_no_refresh_line_without_host_information);
  RUN_TEST(test_old_measure_is_greyed_with_its_age);
  RUN_TEST(test_stale_threshold_is_exclusive);
  RUN_TEST(test_old_measure_never_gets_threshold_colour);
  RUN_TEST(test_old_measure_refreshing_and_passed_reset);
  RUN_TEST(test_format_count);
  RUN_TEST(test_swipe_alternates_providers);
  RUN_TEST(test_copilot_shows_one_ring_with_counts);
  RUN_TEST(test_copilot_thresholds_and_missing_counts);
  RUN_TEST(test_stale_copilot_keeps_counts_greyed);
  RUN_TEST(test_selected_provider_waits_for_its_own_data);
  RUN_TEST(test_copilot_statuses_name_opencode);
  RUN_TEST(test_disconnected_names_no_provider);
  RUN_TEST(test_agents_badge_shows_busy_count);
  RUN_TEST(test_agents_badge_belongs_to_its_provider);
  RUN_TEST(test_agents_badge_on_status_screens);
  RUN_TEST(test_notification_titles);
  RUN_TEST(test_host_message_comes_before_everything);
  RUN_TEST(test_host_message_is_forgotten_on_link_loss);
  RUN_TEST(test_splash_shows_name_and_version);
  RUN_TEST(test_page_dots_on_provider_screens);
  RUN_TEST(test_no_page_dots_elsewhere);
  RUN_TEST(test_disabled_provider_leaves_rotation);
  RUN_TEST(test_disabled_selected_provider_gives_way);
  RUN_TEST(test_reenabled_provider_comes_back);
  RUN_TEST(test_page_counts_only_enabled_providers);
  RUN_TEST(test_all_disabled_shows_selected_as_disabled);
  RUN_TEST(test_disabled_is_forgotten_on_link_loss);
  RUN_TEST(test_disabled_provider_notifications_still_show);
  RUN_TEST(test_notification_shows_its_provider);
  RUN_TEST(test_notification_priority);
  RUN_TEST(test_notification_more_counts_the_next_ones);
  RUN_TEST(test_notification_elapsed_time);
  RUN_TEST(test_notification_without_texts);
  RUN_TEST(test_notification_over_status_screens);
  RUN_TEST(test_touch_dismisses_one_notification_at_a_time);
  RUN_TEST(test_notification_cleared_by_the_host);
  RUN_TEST(test_no_notification_when_disconnected);
  return UNITY_END();
}
