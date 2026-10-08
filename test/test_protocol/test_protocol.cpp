/* Tests du protocole : découpage en lignes et décodage JSON.
 * Lancer : pio test -e test
 */
#include <string.h>
#include <unity.h>
#include "core/protocol.h"

using namespace beacon;

void setUp() {}
void tearDown() {}

static ParseStatus parse(const char *json, Message &out) {
  return parse_message(json, strlen(json), out);
}

// --- LineAssembler ---------------------------------------------------------

static LineAssembler::Result feed_all(LineAssembler &lines, const char *text) {
  LineAssembler::Result last = LineAssembler::Result::Pending;
  for (const char *p = text; *p; p++) last = lines.feed(*p);
  return last;
}

void test_line_is_returned_at_newline() {
  LineAssembler lines;
  TEST_ASSERT_EQUAL(LineAssembler::Result::Pending, feed_all(lines, "{\"a\":1}"));
  TEST_ASSERT_EQUAL(LineAssembler::Result::Line, lines.feed('\n'));
  TEST_ASSERT_EQUAL_STRING("{\"a\":1}", lines.line());
  TEST_ASSERT_EQUAL(7, lines.length());
}

void test_crlf_and_blank_lines_are_ignored() {
  LineAssembler lines;
  TEST_ASSERT_EQUAL(LineAssembler::Result::Pending, feed_all(lines, "\r\n\n"));
  TEST_ASSERT_EQUAL(LineAssembler::Result::Line, feed_all(lines, "{}\r"));
  TEST_ASSERT_EQUAL(LineAssembler::Result::Pending, lines.feed('\n'));
  TEST_ASSERT_EQUAL(LineAssembler::Result::Line, feed_all(lines, "x\n"));
  TEST_ASSERT_EQUAL_STRING("x", lines.line());
}

void test_overflowing_line_is_dropped_entirely() {
  LineAssembler lines;
  for (size_t i = 0; i < kMaxLineLength + 50; i++) lines.feed('a');
  TEST_ASSERT_EQUAL(LineAssembler::Result::Overflow, lines.feed('\n'));
  // La ligne suivante est intacte, sans reste de la précédente
  TEST_ASSERT_EQUAL(LineAssembler::Result::Line, feed_all(lines, "{}\n"));
  TEST_ASSERT_EQUAL_STRING("{}", lines.line());
}

void test_line_of_maximum_length_is_accepted() {
  LineAssembler lines;
  for (size_t i = 0; i < kMaxLineLength; i++) lines.feed('a');
  TEST_ASSERT_EQUAL(LineAssembler::Result::Line, lines.feed('\n'));
  TEST_ASSERT_EQUAL(kMaxLineLength, lines.length());
}

// --- Messages ----------------------------------------------------------------

void test_invalid_json_is_rejected() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::InvalidJson, parse("{oops", m));
  TEST_ASSERT_TRUE(strlen(m.diagnostic) > 0);
}

void test_non_object_is_rejected() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::NotAnObject, parse("[1,2]", m));
}

void test_heartbeat_is_valid_and_empty() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{}", m));
  TEST_ASSERT_FALSE(m.hasQuota);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
}

void test_heartbeat_with_next_measure() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"next_in_s\":840}", m));
  TEST_ASSERT_FALSE(m.hasQuota);
  TEST_ASSERT_TRUE(m.nextKnown);
  TEST_ASSERT_EQUAL_UINT32(840, m.nextInS);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);

  Message n;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"next_in_s\":-5}", n));
  TEST_ASSERT_FALSE(n.nextKnown);
  TEST_ASSERT_NOT_NULL(strstr(n.diagnostic, "next_in_s invalide"));
}

void test_complete_quota() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(
      "{\"quota\":{\"provider\":\"claude\","
      "\"five_hour\":{\"used\":0.62,\"reset_in_s\":5400},"
      "\"seven_day\":{\"used\":0.35,\"reset_in_s\":302400}}}", m));
  TEST_ASSERT_TRUE(m.hasQuota);
  TEST_ASSERT_EQUAL(Provider::Claude, m.quota.provider);
  TEST_ASSERT_FALSE(m.quota.isTest);
  TEST_ASSERT_TRUE(m.quota.fiveHour.known);
  TEST_ASSERT_FLOAT_WITHIN(0.0001f, 0.62f, m.quota.fiveHour.used);
  TEST_ASSERT_TRUE(m.quota.fiveHour.resetKnown);
  TEST_ASSERT_EQUAL_UINT32(5400, m.quota.fiveHour.resetInS);
  TEST_ASSERT_TRUE(m.quota.sevenDay.known);
  TEST_ASSERT_EQUAL_UINT32(302400, m.quota.sevenDay.resetInS);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
}

void test_missing_window_is_unknown_not_zero() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"five_hour\":{\"used\":0.1},\"seven_day\":null}}", m);
  TEST_ASSERT_TRUE(m.hasQuota);
  TEST_ASSERT_TRUE(m.quota.fiveHour.known);
  TEST_ASSERT_FALSE(m.quota.fiveHour.resetKnown);
  TEST_ASSERT_FALSE(m.quota.sevenDay.known);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);  // absent n'est pas une erreur
}

void test_invalid_values_become_unknown_with_diagnostic() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\","
        "\"five_hour\":{\"used\":-0.2,\"reset_in_s\":10},"
        "\"seven_day\":{\"used\":0.5,\"reset_in_s\":\"bientot\"}}}", m);
  TEST_ASSERT_TRUE(m.hasQuota);
  TEST_ASSERT_FALSE(m.quota.fiveHour.known);
  TEST_ASSERT_FALSE(m.quota.fiveHour.resetKnown);
  TEST_ASSERT_TRUE(m.quota.sevenDay.known);
  TEST_ASSERT_FALSE(m.quota.sevenDay.resetKnown);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "five_hour.used"));
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "seven_day.reset_in_s"));
}

void test_usage_above_100_percent_is_kept() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"five_hour\":{\"used\":1.08}}}", m);
  TEST_ASSERT_TRUE(m.quota.fiveHour.known);
  TEST_ASSERT_FLOAT_WITHIN(0.0001f, 1.08f, m.quota.fiveHour.used);
}

void test_absurd_reset_is_rejected() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"five_hour\":{\"used\":0.5,\"reset_in_s\":9e12}}}", m);
  TEST_ASSERT_TRUE(m.quota.fiveHour.known);
  TEST_ASSERT_FALSE(m.quota.fiveHour.resetKnown);
}

void test_unknown_provider_ignores_quota() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"quota\":{\"provider\":\"mistral\"}}", m));
  TEST_ASSERT_FALSE(m.hasQuota);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "provider"));
}

void test_test_flag() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"test\":true}}", m);
  TEST_ASSERT_TRUE(m.quota.isTest);
}

void test_malformed_test_flag_counts_as_test() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"test\":\"non\"}}", m);
  TEST_ASSERT_TRUE(m.quota.isTest);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "test"));
}

void test_legacy_format_is_reported() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"q5h\":0.62,\"qweek\":0.35,\"reset\":\"14:30\"}", m));
  TEST_ASSERT_FALSE(m.hasQuota);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "ancien format"));
}

// --- Quotas illisibles côté PC (#14) -----------------------------------------

void test_status_absent_means_ok() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"five_hour\":{\"used\":0.1}}}", m);
  TEST_ASSERT_EQUAL(SourceStatus::Ok, m.quota.status);
}

void test_known_statuses() {
  const struct {
    const char *json;
    SourceStatus status;
  } cases[] = {
      {"{\"quota\":{\"provider\":\"claude\",\"status\":\"token_expired\",\"five_hour\":null,\"seven_day\":null}}", SourceStatus::TokenExpired},
      {"{\"quota\":{\"provider\":\"claude\",\"status\":\"auth_refused\"}}", SourceStatus::AuthRefused},
      {"{\"quota\":{\"provider\":\"claude\",\"status\":\"no_credentials\"}}", SourceStatus::NoCredentials},
  };
  for (const auto &c : cases) {
    Message m;
    TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(c.json, m));
    TEST_ASSERT_TRUE(m.hasQuota);
    TEST_ASSERT_EQUAL(c.status, m.quota.status);
    TEST_ASSERT_FALSE(m.quota.fiveHour.known);
    TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
  }
}

void test_unknown_status_is_generic_unavailable() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"status\":\"quota_exploded\"}}", m);
  TEST_ASSERT_EQUAL(SourceStatus::Unavailable, m.quota.status);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "quota.status inconnu"));

  Message n;
  parse("{\"quota\":{\"provider\":\"claude\",\"status\":3}}", n);
  TEST_ASSERT_EQUAL(SourceStatus::Unavailable, n.quota.status);
}

// --- Âge et prochaine mesure ----------------------------------------------------

void test_age_and_next_refresh() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"age_s\":1530,\"next_in_s\":240,\"five_hour\":{\"used\":0.1}}}", m);
  TEST_ASSERT_TRUE(m.quota.ageKnown);
  TEST_ASSERT_EQUAL_UINT32(1530, m.quota.ageS);
  TEST_ASSERT_TRUE(m.quota.nextKnown);
  TEST_ASSERT_EQUAL_UINT32(240, m.quota.nextInS);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
}

void test_age_and_next_absent_or_invalid_stay_unknown() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\"}}", m);
  TEST_ASSERT_FALSE(m.quota.ageKnown);
  TEST_ASSERT_FALSE(m.quota.nextKnown);

  Message n;
  parse("{\"quota\":{\"provider\":\"claude\",\"age_s\":-1,\"next_in_s\":\"bientot\"}}", n);
  TEST_ASSERT_FALSE(n.quota.ageKnown);
  TEST_ASSERT_FALSE(n.quota.nextKnown);
  TEST_ASSERT_NOT_NULL(strstr(n.diagnostic, "quota.age_s invalide"));
  TEST_ASSERT_NOT_NULL(strstr(n.diagnostic, "quota.next_in_s invalide"));
}

int main() {
  UNITY_BEGIN();
  RUN_TEST(test_line_is_returned_at_newline);
  RUN_TEST(test_crlf_and_blank_lines_are_ignored);
  RUN_TEST(test_overflowing_line_is_dropped_entirely);
  RUN_TEST(test_line_of_maximum_length_is_accepted);
  RUN_TEST(test_invalid_json_is_rejected);
  RUN_TEST(test_non_object_is_rejected);
  RUN_TEST(test_heartbeat_is_valid_and_empty);
  RUN_TEST(test_heartbeat_with_next_measure);
  RUN_TEST(test_complete_quota);
  RUN_TEST(test_missing_window_is_unknown_not_zero);
  RUN_TEST(test_invalid_values_become_unknown_with_diagnostic);
  RUN_TEST(test_usage_above_100_percent_is_kept);
  RUN_TEST(test_absurd_reset_is_rejected);
  RUN_TEST(test_unknown_provider_ignores_quota);
  RUN_TEST(test_test_flag);
  RUN_TEST(test_malformed_test_flag_counts_as_test);
  RUN_TEST(test_legacy_format_is_reported);
  RUN_TEST(test_status_absent_means_ok);
  RUN_TEST(test_known_statuses);
  RUN_TEST(test_unknown_status_is_generic_unavailable);
  RUN_TEST(test_age_and_next_refresh);
  RUN_TEST(test_age_and_next_absent_or_invalid_stay_unknown);
  return UNITY_END();
}
