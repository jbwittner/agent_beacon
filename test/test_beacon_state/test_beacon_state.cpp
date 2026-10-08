/* Tests de l'état du Beacon : liaison (#11) et instantanés de quotas (#4).
 * Le temps est simulé : aucun test n'attend réellement.
 * Lancer : pio test -e test
 */
#include <string.h>
#include <initializer_list>
#include <unity.h>
#include "core/beacon_state.h"
#include "core/chime.h"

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

// --- Notifications d'agents ---------------------------------------------------

// Ajoute une notification apparue à la ligne `m`.
static Message with_notice(Message m, NoticeKind kind, uint32_t seq, uint32_t sinceS = 0) {
  Notice &n = m.notices.items[m.notices.count++];
  n.kind = kind;
  n.seq = seq;
  n.sinceS = sinceS;
  strcpy(n.project, "agent_beacon");
  return m;
}

// Ajoute une notification levée à la ligne `m`.
static Message with_clear(Message m, uint32_t seq) {
  m.cleared.seqs[m.cleared.count++] = seq;
  return m;
}

static Message copilot_heartbeat() {
  Message m;
  m.pendingProvider = Provider::Copilot;
  return m;
}

// Numéros en file, dans l'ordre.
static void assert_queue(const BeaconState &s, std::initializer_list<uint32_t> seqs) {
  TEST_ASSERT_EQUAL(seqs.size(), s.notice_count());
  size_t i = 0;
  for (uint32_t seq : seqs) TEST_ASSERT_EQUAL_UINT32(seq, s.notice(i++).notice.seq);
}

void test_pushed_notices_are_queued() {
  BeaconState s;
  s.on_message(with_notice(with_notice(heartbeat(), NoticeKind::Done, 5), NoticeKind::Done, 6), 0);
  s.on_message(with_notice(copilot_heartbeat(), NoticeKind::Permission, 7), 0);
  assert_queue(s, {5, 6, 7});
  TEST_ASSERT_EQUAL(Provider::Claude, s.notice(0).provider);
  TEST_ASSERT_EQUAL(Provider::Copilot, s.notice(2).provider);
  TEST_ASSERT_EQUAL(NoticeKind::Permission, s.notice(2).notice.kind);

  // Une ligne sans événement ne change rien : la carte garde sa file.
  const uint32_t revision = s.revision();
  s.on_message(heartbeat(), 1000);
  s.on_message(copilot_heartbeat(), 1000);
  assert_queue(s, {5, 6, 7});
  TEST_ASSERT_EQUAL(revision, s.revision());

  // Un numéro déjà en file n'est pas ajouté deux fois.
  s.on_message(with_notice(heartbeat(), NoticeKind::Done, 6), 2000);
  assert_queue(s, {5, 6, 7});
}

void test_cleared_notices_leave_the_queue() {
  BeaconState s;
  s.on_message(with_notice(with_notice(heartbeat(), NoticeKind::Question, 5), NoticeKind::Done, 6), 0);
  uint32_t revision = s.revision();
  // Levée sur n'importe quelle ligne : le numéro suffit. Inconnu : rien.
  s.on_message(with_clear(with_clear(copilot_heartbeat(), 5), 99), 1000);
  assert_queue(s, {6});
  TEST_ASSERT_NOT_EQUAL(revision, s.revision());
  revision = s.revision();
  s.on_message(with_clear(heartbeat(), 99), 2000);
  TEST_ASSERT_EQUAL(revision, s.revision());
  // Levée et nouvelle sur la même ligne (une attente remplacée).
  s.on_message(with_notice(with_clear(heartbeat(), 6), NoticeKind::Permission, 7), 3000);
  assert_queue(s, {7});
}

void test_notice_time_counts_up_locally() {
  BeaconState s;
  s.on_message(with_notice(heartbeat(), NoticeKind::Question, 1, 120), 1000);
  TEST_ASSERT_EQUAL(120, s.notice(0).since_s(1000));
  TEST_ASSERT_EQUAL(185, s.notice(0).since_s(66000));
}

void test_dismissal_removes_one_notice() {
  BeaconState s;
  s.on_message(with_notice(with_notice(heartbeat(), NoticeKind::Permission, 10), NoticeKind::Done, 8), 0);
  const uint32_t revision = s.revision();
  s.dismiss_notice(10);
  TEST_ASSERT_NOT_EQUAL(revision, s.revision());
  assert_queue(s, {8});
  // Un numéro inconnu : rien ne change.
  const uint32_t after = s.revision();
  s.dismiss_notice(10);
  TEST_ASSERT_EQUAL(after, s.revision());
  assert_queue(s, {8});
}

void test_full_queue_forgets_the_last_to_show() {
  BeaconState s;
  // File pleine : une question puis des tours terminés de plus en plus
  // récents.
  s.on_message(with_notice(heartbeat(), NoticeKind::Question, 1, 0), 0);
  for (uint32_t i = 2; i <= kNoticeQueueSize; i++) {
    s.on_message(with_notice(heartbeat(), NoticeKind::Done, i, 1000 - i), 0);
  }
  TEST_ASSERT_EQUAL(kNoticeQueueSize, s.notice_count());
  // Une autorisation arrive : le tour terminé le plus récent part.
  s.on_message(with_notice(heartbeat(), NoticeKind::Permission, 100, 0), 0);
  TEST_ASSERT_EQUAL(kNoticeQueueSize, s.notice_count());
  bool newestDone = false, permission = false;
  for (size_t i = 0; i < s.notice_count(); i++) {
    newestDone = newestDone || s.notice(i).notice.seq == kNoticeQueueSize;
    permission = permission || s.notice(i).notice.seq == 100;
  }
  TEST_ASSERT_FALSE(newestDone);
  TEST_ASSERT_TRUE(permission);
  // Un tour terminé encore plus récent : c'est lui qui part.
  const uint32_t revision = s.revision();
  s.on_message(with_notice(heartbeat(), NoticeKind::Done, 200, 0), 0);
  TEST_ASSERT_EQUAL(revision, s.revision());
}

void test_notices_are_forgotten_on_link_loss() {
  BeaconState s;
  s.on_message(with_notice(heartbeat(), NoticeKind::Permission, 10), 0);
  TEST_ASSERT_TRUE(s.tick(kLinkTimeoutMs + 1));
  TEST_ASSERT_EQUAL(0, s.notice_count());
  // L'hôte ne les renvoie pas : rien à la reprise.
  s.on_message(heartbeat(), kLinkTimeoutMs + 2);
  TEST_ASSERT_EQUAL(0, s.notice_count());
}

// --- Message plein écran de l'hôte ---------------------------------------------

static Message host_message(const char *title) {
  Message m;
  m.pendingValid = false;
  m.hasHostMessage = true;
  strcpy(m.hostMessage.title, title);
  return m;
}

void test_host_message_is_set_replaced_and_cleared() {
  BeaconState s;
  TEST_ASSERT_FALSE(s.has_host_message());
  s.on_message(host_message("Début"), 0);
  TEST_ASSERT_TRUE(s.has_host_message());
  TEST_ASSERT_EQUAL_STRING("Début", s.host_message().title);
  s.on_message(host_message("Suite"), 1000);
  TEST_ASSERT_EQUAL_STRING("Suite", s.host_message().title);
  // Une autre ligne sans `message` ne le touche pas.
  s.on_message(heartbeat(), 2000);
  TEST_ASSERT_TRUE(s.has_host_message());
  Message clear;
  clear.pendingValid = false;
  clear.clearHostMessage = true;
  const uint32_t before = s.revision();
  s.on_message(clear, 3000);
  TEST_ASSERT_FALSE(s.has_host_message());
  TEST_ASSERT_NOT_EQUAL(before, s.revision());
}

void test_host_message_dismissed_or_lost_with_the_link() {
  BeaconState s;
  s.on_message(host_message("Début"), 0);
  s.dismiss_host_message();
  TEST_ASSERT_FALSE(s.has_host_message());
  s.on_message(host_message("Début"), 1000);
  s.tick(1000 + kLinkTimeoutMs + 1);
  TEST_ASSERT_FALSE(s.has_host_message());
}

// --- Son des notifications ----------------------------------------------------

void test_new_notice_chimes_once_with_the_most_urgent_kind() {
  BeaconState s;
  NoticeKind kind;
  TEST_ASSERT_FALSE(s.take_chime(kind));
  s.on_message(with_notice(with_notice(heartbeat(), NoticeKind::Done, 5), NoticeKind::Question, 6), 0);
  TEST_ASSERT_TRUE(s.take_chime(kind));
  TEST_ASSERT_EQUAL(NoticeKind::Question, kind);
  TEST_ASSERT_FALSE(s.take_chime(kind));  // une seule fois
  // Déjà en file : pas de nouveau son.
  s.on_message(with_notice(heartbeat(), NoticeKind::Question, 6), 1000);
  TEST_ASSERT_FALSE(s.take_chime(kind));
  // Levée seule, quotas, tap : silence.
  s.on_message(with_clear(heartbeat(), 5), 2000);
  s.dismiss_notice(6);
  TEST_ASSERT_FALSE(s.take_chime(kind));
}

void test_notice_dropped_from_a_full_queue_does_not_chime() {
  BeaconState s;
  NoticeKind kind;
  for (uint32_t seq = 1; seq <= kNoticeQueueSize; seq++) {
    s.on_message(with_notice(heartbeat(), NoticeKind::Permission, seq), 0);
  }
  s.take_chime(kind);
  // Moins urgente que toute la file : écartée, sans son.
  s.on_message(with_notice(heartbeat(), NoticeKind::Done, 100), 0);
  TEST_ASSERT_FALSE(s.take_chime(kind));
}

void test_link_loss_forgets_a_pending_chime() {
  BeaconState s;
  NoticeKind kind;
  s.on_message(with_notice(heartbeat(), NoticeKind::Done, 5), 0);
  s.tick(kLinkTimeoutMs + 1);
  TEST_ASSERT_FALSE(s.take_chime(kind));
}

void test_each_kind_has_its_own_chime() {
  const Chime permission = chime_for(NoticeKind::Permission);
  TEST_ASSERT_EQUAL(2, permission.count);
  TEST_ASSERT_EQUAL(80, permission.onMs[0]);
  TEST_ASSERT_EQUAL(80, permission.onMs[1]);
  const Chime question = chime_for(NoticeKind::Question);
  TEST_ASSERT_EQUAL(1, question.count);
  TEST_ASSERT_EQUAL(80, question.onMs[0]);
  const Chime failed = chime_for(NoticeKind::Failed);
  TEST_ASSERT_EQUAL(1, failed.count);
  TEST_ASSERT_EQUAL(400, failed.onMs[0]);
  const Chime done = chime_for(NoticeKind::Done);
  TEST_ASSERT_EQUAL(1, done.count);
  TEST_ASSERT_EQUAL(40, done.onMs[0]);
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
  RUN_TEST(test_pushed_notices_are_queued);
  RUN_TEST(test_cleared_notices_leave_the_queue);
  RUN_TEST(test_notice_time_counts_up_locally);
  RUN_TEST(test_dismissal_removes_one_notice);
  RUN_TEST(test_full_queue_forgets_the_last_to_show);
  RUN_TEST(test_notices_are_forgotten_on_link_loss);
  RUN_TEST(test_host_message_is_set_replaced_and_cleared);
  RUN_TEST(test_host_message_dismissed_or_lost_with_the_link);
  RUN_TEST(test_new_notice_chimes_once_with_the_most_urgent_kind);
  RUN_TEST(test_notice_dropped_from_a_full_queue_does_not_chime);
  RUN_TEST(test_link_loss_forgets_a_pending_chime);
  RUN_TEST(test_each_kind_has_its_own_chime);
  return UNITY_END();
}
