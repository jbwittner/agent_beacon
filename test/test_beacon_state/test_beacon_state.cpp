/* Tests de l'état du Beacon : liaison (#11) et instantanés de quotas (#4).
 * Le temps est simulé : aucun test n'attend réellement.
 * Lancer : pio test -e test
 */
#include <string.h>
#include <unity.h>
#include "core/beacon_state.h"

using namespace beacon;

void setUp() {}
void tearDown() {}

static Message heartbeat() { return Message(); }

static Message heartbeat_next(uint32_t nextInS) {
  Message m;
  m.nextKnown = true;
  m.nextInS = nextInS;
  return m;
}

static Message quota(float fiveHourUsed, uint32_t fiveHourResetS) {
  Message m;
  m.hasQuota = true;
  m.quota.fiveHour.known = true;
  m.quota.fiveHour.used = fiveHourUsed;
  m.quota.fiveHour.resetKnown = true;
  m.quota.fiveHour.resetInS = fiveHourResetS;
  return m;
}

// --- Liaison -----------------------------------------------------------------

void test_starts_disconnected() {
  BeaconState s;
  TEST_ASSERT_EQUAL(LinkStatus::Disconnected, s.link());
}

void test_heartbeat_waits_for_data() {
  BeaconState s;
  s.on_message(heartbeat(), 1000);
  TEST_ASSERT_EQUAL(LinkStatus::WaitingData, s.link());
}

void test_quota_makes_link_active() {
  BeaconState s;
  s.on_message(quota(0.5f, 600), 1000);
  TEST_ASSERT_EQUAL(LinkStatus::Active, s.link());
}

void test_link_lost_after_timeout_only() {
  BeaconState s;
  s.on_message(quota(0.5f, 600), 1000);
  TEST_ASSERT_FALSE(s.tick(1000 + kLinkTimeoutMs));
  TEST_ASSERT_EQUAL(LinkStatus::Active, s.link());
  TEST_ASSERT_TRUE(s.tick(1000 + kLinkTimeoutMs + 1));
  TEST_ASSERT_EQUAL(LinkStatus::Disconnected, s.link());
  TEST_ASSERT_FALSE(s.tick(1000 + kLinkTimeoutMs + 2));  // signalé une seule fois
}

void test_heartbeats_keep_link_alive() {
  BeaconState s;
  s.on_message(quota(0.5f, 600), 0);
  for (uint32_t t = 10000; t <= 300000; t += 10000) {
    s.on_message(heartbeat(), t);
    TEST_ASSERT_FALSE(s.tick(t + 5000));
  }
  TEST_ASSERT_EQUAL(LinkStatus::Active, s.link());
}

void test_link_loss_forgets_quotas() {
  BeaconState s;
  s.on_message(quota(0.5f, 600), 0);
  s.tick(kLinkTimeoutMs + 1);
  TEST_ASSERT_FALSE(s.quotas(Provider::Claude).received);

  // Reprise : en attente, sans restaurer l'ancien quota
  s.on_message(heartbeat(), kLinkTimeoutMs + 10);
  TEST_ASSERT_EQUAL(LinkStatus::WaitingData, s.link());
}

void test_millis_wraparound_is_harmless() {
  BeaconState s;
  const uint32_t nearWrap = UINT32_MAX - 5000;
  s.on_message(quota(0.5f, 600), nearWrap);
  TEST_ASSERT_FALSE(s.tick(nearWrap + 30000));  // déborde, 30 s plus tard
  TEST_ASSERT_EQUAL(LinkStatus::Active, s.link());
}

// --- Quotas ------------------------------------------------------------------

void test_quota_message_replaces_whole_snapshot() {
  BeaconState s;
  Message both = quota(0.5f, 600);
  both.quota.sevenDay.known = true;
  both.quota.sevenDay.used = 0.2f;
  s.on_message(both, 0);
  TEST_ASSERT_TRUE(s.quotas(Provider::Claude).sevenDay.report.known);

  // Le message suivant ne fournit plus la fenêtre 7 jours : elle devient
  // inconnue au lieu de garder l'ancienne valeur comme si elle était actuelle.
  s.on_message(quota(0.6f, 500), 1000);
  TEST_ASSERT_FALSE(s.quotas(Provider::Claude).sevenDay.report.known);
  TEST_ASSERT_FLOAT_WITHIN(0.0001f, 0.6f, s.quotas(Provider::Claude).fiveHour.report.used);
}

void test_reset_countdown() {
  BeaconState s;
  s.on_message(quota(0.5f, 120), 10000);
  const WindowState &w = s.quotas(Provider::Claude).fiveHour;
  TEST_ASSERT_EQUAL_UINT32(120, w.reset_remaining_s(10000));
  TEST_ASSERT_EQUAL_UINT32(119, w.reset_remaining_s(11000));
  TEST_ASSERT_EQUAL_UINT32(1, w.reset_remaining_s(10000 + 119999));
  TEST_ASSERT_FALSE(w.reset_passed(10000 + 119999));
  TEST_ASSERT_EQUAL_UINT32(0, w.reset_remaining_s(10000 + 120000));
  TEST_ASSERT_TRUE(w.reset_passed(10000 + 120000));
}

void test_unknown_reset_never_passes() {
  BeaconState s;
  Message m = quota(0.5f, 0);
  m.quota.fiveHour.resetKnown = false;
  s.on_message(m, 0);
  TEST_ASSERT_FALSE(s.quotas(Provider::Claude).fiveHour.reset_passed(999999));
}

void test_test_flag_follows_latest_snapshot() {
  BeaconState s;
  Message fixture = quota(0.5f, 600);
  fixture.quota.isTest = true;
  s.on_message(fixture, 0);
  TEST_ASSERT_TRUE(s.quotas(Provider::Claude).isTest);
  s.on_message(quota(0.5f, 600), 1000);
  TEST_ASSERT_FALSE(s.quotas(Provider::Claude).isTest);
}

// --- Mesure prévue, avant toute donnée ----------------------------------------

void test_pending_measure_counts_down_and_follows_heartbeats() {
  BeaconState s;
  s.on_message(heartbeat_next(840), 1000);
  TEST_ASSERT_EQUAL(LinkStatus::WaitingData, s.link());
  TEST_ASSERT_TRUE(s.pending(Provider::Claude).known);
  TEST_ASSERT_EQUAL_UINT32(780, s.pending(Provider::Claude).next_in_s(61000));
  TEST_ASSERT_EQUAL_UINT32(0, s.pending(Provider::Claude).next_in_s(900000));

  // Battement recalculé par l'hôte, même échéance : écran inchangé.
  const uint32_t r = s.revision();
  s.on_message(heartbeat_next(830), 11000);
  TEST_ASSERT_EQUAL_UINT32(r, s.revision());

  // Hôte qui ne dit plus rien (`{}`) : l'échéance est oubliée.
  s.on_message(heartbeat(), 21000);
  TEST_ASSERT_FALSE(s.pending(Provider::Claude).known);
  TEST_ASSERT_NOT_EQUAL(r, s.revision());
}

void test_link_loss_forgets_pending_measure() {
  BeaconState s;
  s.on_message(heartbeat_next(840), 0);
  s.tick(kLinkTimeoutMs + 1);
  TEST_ASSERT_FALSE(s.pending(Provider::Claude).known);
}

// --- Plusieurs fournisseurs (#5) ------------------------------------------------

static Message copilot_quota(float used) {
  Message m;
  m.hasQuota = true;
  m.quota.provider = Provider::Copilot;
  m.quota.month = {true, used, true, 86400, true, 10, 100};
  return m;
}

void test_each_provider_keeps_its_own_snapshot() {
  BeaconState s;
  s.on_message(quota(0.5f, 600), 0);
  s.on_message(copilot_quota(0.4f), 10);
  TEST_ASSERT_TRUE(s.quotas(Provider::Claude).received);
  TEST_ASSERT_TRUE(s.quotas(Provider::Claude).fiveHour.report.known);  // pas écrasé par Copilot
  TEST_ASSERT_TRUE(s.quotas(Provider::Copilot).received);
  TEST_ASSERT_EQUAL_UINT32(10, s.quotas(Provider::Copilot).month.report.count);

  s.tick(10 + kLinkTimeoutMs + 1);  // perte de liaison : tout est oublié
  TEST_ASSERT_FALSE(s.quotas(Provider::Claude).received);
  TEST_ASSERT_FALSE(s.quotas(Provider::Copilot).received);
}

void test_pending_measure_is_per_provider() {
  BeaconState s;
  Message copilot = heartbeat_next(300);
  copilot.pendingProvider = Provider::Copilot;
  s.on_message(heartbeat_next(840), 0);
  s.on_message(copilot, 0);
  TEST_ASSERT_EQUAL_UINT32(840, s.pending(Provider::Claude).next_in_s(0));
  TEST_ASSERT_EQUAL_UINT32(300, s.pending(Provider::Copilot).next_in_s(0));

  // `{}` ne parle que de Claude : l'échéance de Copilot reste.
  s.on_message(heartbeat(), 1000);
  TEST_ASSERT_FALSE(s.pending(Provider::Claude).known);
  TEST_ASSERT_TRUE(s.pending(Provider::Copilot).known);

  // Fournisseur inconnu : le battement garde la liaison, sans rien changer.
  Message unknown = heartbeat();
  unknown.pendingValid = false;
  s.on_message(unknown, 2000);
  TEST_ASSERT_TRUE(s.pending(Provider::Copilot).known);
}

// --- Révision ----------------------------------------------------------------

void test_revision_changes_only_on_visible_change() {
  BeaconState s;
  s.on_message(quota(0.5f, 600), 0);
  const uint32_t r = s.revision();
  s.on_message(heartbeat(), 10);  // battement : rien ne change à l'écran
  TEST_ASSERT_EQUAL_UINT32(r, s.revision());
  s.on_message(quota(0.6f, 500), 20);
  TEST_ASSERT_NOT_EQUAL(r, s.revision());
}

// --- Agents en cours ----------------------------------------------------------

static Message with_agents(Message m, uint16_t busy) {
  m.agents.known = true;
  m.agents.busy = busy;
  return m;
}

void test_agents_are_kept_per_provider() {
  BeaconState s;
  Message copilot = with_agents(heartbeat(), 3);
  copilot.pendingProvider = Provider::Copilot;
  s.on_message(with_agents(quota(0.5f, 600), 1), 0);
  s.on_message(copilot, 0);
  TEST_ASSERT_EQUAL(1, s.agents(Provider::Claude).busy);
  TEST_ASSERT_EQUAL(3, s.agents(Provider::Copilot).busy);

  // Une ligne sans la clé : l'hôte ne compte plus, compte inconnu.
  s.on_message(heartbeat(), 1000);
  TEST_ASSERT_FALSE(s.agents(Provider::Claude).known);
  TEST_ASSERT_TRUE(s.agents(Provider::Copilot).known);
}

void test_agents_change_revision_only_when_they_change() {
  BeaconState s;
  s.on_message(with_agents(heartbeat(), 2), 0);
  const uint32_t revision = s.revision();
  s.on_message(with_agents(heartbeat(), 2), 1000);
  TEST_ASSERT_EQUAL(revision, s.revision());
  s.on_message(with_agents(heartbeat(), 0), 2000);
  TEST_ASSERT_NOT_EQUAL(revision, s.revision());
}

void test_agents_are_forgotten_on_link_loss() {
  BeaconState s;
  s.on_message(with_agents(heartbeat(), 2), 0);
  TEST_ASSERT_TRUE(s.tick(kLinkTimeoutMs + 1));
  TEST_ASSERT_FALSE(s.agents(Provider::Claude).known);
}

int main() {
  UNITY_BEGIN();
  RUN_TEST(test_starts_disconnected);
  RUN_TEST(test_heartbeat_waits_for_data);
  RUN_TEST(test_quota_makes_link_active);
  RUN_TEST(test_link_lost_after_timeout_only);
  RUN_TEST(test_heartbeats_keep_link_alive);
  RUN_TEST(test_link_loss_forgets_quotas);
  RUN_TEST(test_millis_wraparound_is_harmless);
  RUN_TEST(test_quota_message_replaces_whole_snapshot);
  RUN_TEST(test_reset_countdown);
  RUN_TEST(test_unknown_reset_never_passes);
  RUN_TEST(test_test_flag_follows_latest_snapshot);
  RUN_TEST(test_pending_measure_counts_down_and_follows_heartbeats);
  RUN_TEST(test_link_loss_forgets_pending_measure);
  RUN_TEST(test_each_provider_keeps_its_own_snapshot);
  RUN_TEST(test_pending_measure_is_per_provider);
  RUN_TEST(test_revision_changes_only_on_visible_change);
  RUN_TEST(test_agents_are_kept_per_provider);
  RUN_TEST(test_agents_change_revision_only_when_they_change);
  RUN_TEST(test_agents_are_forgotten_on_link_loss);
  return UNITY_END();
}
