/* Tests du protocole : découpage en lignes et décodage JSON.
 * Lancer : pio test -e test
 */
#include <stdio.h>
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

// --- Quotas illisibles côté PC ----------------------------------------------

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
      {"{\"quota\":{\"provider\":\"copilot\",\"status\":\"disabled\",\"month\":null}}", SourceStatus::Disabled},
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

// --- Copilot -----------------------------------------------------------------

void test_copilot_month_with_counts() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(
      "{\"quota\":{\"provider\":\"copilot\",\"age_s\":0,\"next_in_s\":600,"
      "\"month\":{\"used\":0.395,\"reset_in_s\":2073600,\"count\":2371,\"limit\":6000}}}", m));
  TEST_ASSERT_TRUE(m.hasQuota);
  TEST_ASSERT_EQUAL(Provider::Copilot, m.quota.provider);
  TEST_ASSERT_TRUE(m.quota.month.known);
  TEST_ASSERT_FLOAT_WITHIN(0.0001f, 0.395f, m.quota.month.used);
  TEST_ASSERT_TRUE(m.quota.month.resetKnown);
  TEST_ASSERT_EQUAL_UINT32(2073600, m.quota.month.resetInS);
  TEST_ASSERT_TRUE(m.quota.month.countKnown);
  TEST_ASSERT_EQUAL_UINT32(2371, m.quota.month.count);
  TEST_ASSERT_EQUAL_UINT32(6000, m.quota.month.limit);
  TEST_ASSERT_FALSE(m.quota.fiveHour.known);  // fenêtres de Claude : jamais lues ici
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
}

void test_windows_belong_to_their_provider() {
  Message m;
  parse("{\"quota\":{\"provider\":\"claude\",\"month\":{\"used\":0.5}}}", m);
  TEST_ASSERT_FALSE(m.quota.month.known);
  Message n;
  parse("{\"quota\":{\"provider\":\"copilot\",\"five_hour\":{\"used\":0.5}}}", n);
  TEST_ASSERT_FALSE(n.quota.fiveHour.known);
  TEST_ASSERT_FALSE(n.quota.month.known);
}

void test_monthly_reset_up_to_32_days() {
  Message m;
  parse("{\"quota\":{\"provider\":\"copilot\",\"month\":{\"used\":0.1,\"reset_in_s\":2678400}}}", m);
  TEST_ASSERT_TRUE(m.quota.month.resetKnown);  // 31 jours
  Message n;
  parse("{\"quota\":{\"provider\":\"copilot\",\"month\":{\"used\":0.1,\"reset_in_s\":2851200}}}", n);
  TEST_ASSERT_FALSE(n.quota.month.resetKnown);  // 33 jours
  TEST_ASSERT_NOT_NULL(strstr(n.diagnostic, "month.reset_in_s invalide"));
}

void test_invalid_counts_are_dropped_value_kept() {
  const char *cases[] = {
      "{\"quota\":{\"provider\":\"copilot\",\"month\":{\"used\":0.4,\"count\":10}}}",
      "{\"quota\":{\"provider\":\"copilot\",\"month\":{\"used\":0.4,\"count\":10,\"limit\":0}}}",
      "{\"quota\":{\"provider\":\"copilot\",\"month\":{\"used\":0.4,\"count\":-1,\"limit\":10}}}",
      "{\"quota\":{\"provider\":\"copilot\",\"month\":{\"used\":0.4,\"count\":1.5,\"limit\":10}}}",
      "{\"quota\":{\"provider\":\"copilot\",\"month\":{\"used\":0.4,\"count\":\"10\",\"limit\":10}}}",
  };
  for (const char *json : cases) {
    Message m;
    parse(json, m);
    TEST_ASSERT_TRUE_MESSAGE(m.quota.month.known, json);
    TEST_ASSERT_FALSE_MESSAGE(m.quota.month.countKnown, json);
    TEST_ASSERT_NOT_NULL_MESSAGE(strstr(m.diagnostic, "month.count/limit invalides"), json);
  }
  // Sans valeur, les compteurs n'ont pas de sens : ignorés sans bruit.
  Message n;
  parse("{\"quota\":{\"provider\":\"copilot\",\"month\":{\"count\":10,\"limit\":20}}}", n);
  TEST_ASSERT_FALSE(n.quota.month.known);
  TEST_ASSERT_FALSE(n.quota.month.countKnown);
}

void test_heartbeat_names_its_provider() {
  Message m;
  parse("{\"provider\":\"copilot\",\"next_in_s\":300}", m);
  TEST_ASSERT_TRUE(m.pendingValid);
  TEST_ASSERT_EQUAL(Provider::Copilot, m.pendingProvider);
  TEST_ASSERT_TRUE(m.nextKnown);
  TEST_ASSERT_EQUAL_UINT32(300, m.nextInS);

  Message n;  // sans provider : Claude, comme avant le protocole 5
  parse("{\"next_in_s\":300}", n);
  TEST_ASSERT_EQUAL(Provider::Claude, n.pendingProvider);

  Message o;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"provider\":\"mistral\",\"next_in_s\":300}", o));
  TEST_ASSERT_FALSE(o.pendingValid);
  TEST_ASSERT_FALSE(o.nextKnown);
  TEST_ASSERT_NOT_NULL(strstr(o.diagnostic, "provider inconnu"));
}

// --- Fournisseur affiché (clé `show` à la racine) ---------------------------

void test_show_selects_a_provider() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"show\":\"copilot\"}", m));
  TEST_ASSERT_TRUE(m.showKnown);
  TEST_ASSERT_EQUAL(Provider::Copilot, m.show);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
  // Seule, la ligne n'est le battement d'aucun fournisseur.
  TEST_ASSERT_FALSE(m.pendingValid);

  // Avec un quota ou un battement : la ligne garde son sens.
  Message n;
  parse("{\"quota\":{\"provider\":\"claude\",\"five_hour\":{\"used\":0.5}},\"show\":\"claude\",\"agents\":1}", n);
  TEST_ASSERT_TRUE(n.showKnown);
  TEST_ASSERT_EQUAL(Provider::Claude, n.show);
  TEST_ASSERT_TRUE(n.hasQuota);
  TEST_ASSERT_TRUE(n.agents.known);
  Message o;
  parse("{\"provider\":\"copilot\",\"next_in_s\":60,\"show\":\"copilot\"}", o);
  TEST_ASSERT_TRUE(o.pendingValid);
  TEST_ASSERT_TRUE(o.nextKnown);
}

void test_unknown_show_is_ignored() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"show\":\"mistral\"}", m));
  TEST_ASSERT_FALSE(m.showKnown);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "show inconnu"));
  Message n;
  parse("{\"show\":3}", n);
  TEST_ASSERT_FALSE(n.showKnown);
  Message o;  // absent : rien
  parse("{}", o);
  TEST_ASSERT_FALSE(o.showKnown);
  TEST_ASSERT_TRUE(o.pendingValid);
}

// --- Message plein écran (clé `message` à la racine) -------------------------

void test_host_message_is_parsed() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"message\":{\"title\":\"Agent Beacon\",\"text\":\"Démonstration\"}}", m));
  TEST_ASSERT_TRUE(m.hasHostMessage);
  TEST_ASSERT_FALSE(m.clearHostMessage);
  TEST_ASSERT_EQUAL_STRING("Agent Beacon", m.hostMessage.title);
  TEST_ASSERT_EQUAL_STRING("Démonstration", m.hostMessage.text);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
  // Seul, ce n'est le battement d'aucun fournisseur.
  TEST_ASSERT_FALSE(m.pendingValid);

  Message n;  // titre seul
  parse("{\"message\":{\"title\":\"Fin\"}}", n);
  TEST_ASSERT_TRUE(n.hasHostMessage);
  TEST_ASSERT_EQUAL_STRING("", n.hostMessage.text);

  Message o;  // avec un battement : la ligne garde son sens
  parse("{\"provider\":\"copilot\",\"agents\":1,\"message\":{\"text\":\"x\"}}", o);
  TEST_ASSERT_TRUE(o.hasHostMessage);
  TEST_ASSERT_TRUE(o.pendingValid);
  TEST_ASSERT_TRUE(o.agents.known);
}

void test_host_message_null_clears_it() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"message\":null}", m));
  TEST_ASSERT_TRUE(m.clearHostMessage);
  TEST_ASSERT_FALSE(m.hasHostMessage);
  TEST_ASSERT_FALSE(m.pendingValid);
  Message n;  // absent : rien ne change
  parse("{}", n);
  TEST_ASSERT_FALSE(n.clearHostMessage);
  TEST_ASSERT_FALSE(n.hasHostMessage);
}

void test_host_message_texts_are_cut_and_checked() {
  Message m;
  // 39 octets puis « é » (2 octets) : coupé avant, sans couper le caractère.
  parse("{\"message\":{\"title\":\"123456789012345678901234567890123456789é\"}}", m);
  TEST_ASSERT_TRUE(m.hasHostMessage);
  TEST_ASSERT_EQUAL_STRING("123456789012345678901234567890123456789", m.hostMessage.title);
  Message n;
  parse("{\"message\":3}", n);
  TEST_ASSERT_FALSE(n.hasHostMessage);
  TEST_ASSERT_NOT_NULL(strstr(n.diagnostic, "message n'est pas un objet"));
  Message o;
  parse("{\"message\":{}}", o);
  TEST_ASSERT_FALSE(o.hasHostMessage);
  TEST_ASSERT_NOT_NULL(strstr(o.diagnostic, "message sans titre ni texte"));
}

// --- Agents en cours (clé `agents` à la racine) ----------------------------

void test_agents_follow_the_line_provider() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"quota\":{\"provider\":\"copilot\",\"month\":null},\"agents\":2}", m));
  TEST_ASSERT_TRUE(m.agents.known);
  TEST_ASSERT_EQUAL(2, m.agents.busy);
  TEST_ASSERT_EQUAL(Provider::Copilot, m.quota.provider);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);

  // Battement : zéro est un compte, distinct de l'absence.
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"provider\":\"claude\",\"agents\":0}", m));
  TEST_ASSERT_FALSE(m.hasQuota);
  TEST_ASSERT_TRUE(m.agents.known);
  TEST_ASSERT_EQUAL(0, m.agents.busy);

  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{}", m));
  TEST_ASSERT_FALSE(m.agents.known);
}

void test_invalid_agents_are_unknown() {
  const char *lines[] = {
      "{\"agents\":-1}", "{\"agents\":1.5}", "{\"agents\":\"2\"}", "{\"agents\":1000}",
  };
  for (const char *line : lines) {
    Message m;
    TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(line, m));
    TEST_ASSERT_FALSE_MESSAGE(m.agents.known, line);
    TEST_ASSERT_NOT_NULL_MESSAGE(strstr(m.diagnostic, "agents invalide"), line);
  }
}

// --- Notifications d'agents (clé `notif` à la racine) ------------------------

void test_notices_follow_the_line_provider() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok,
                    parse("{\"provider\":\"copilot\",\"notif\":[{\"kind\":\"permission\",\"project\":\"agent_beacon\","
                          "\"session\":\"agent-beacon-97\",\"since_s\":185,\"seq\":1791464230},"
                          "{\"kind\":\"done\",\"since_s\":20,\"seq\":1791464100}]}",
                          m));
  TEST_ASSERT_EQUAL(2, m.notices.count);
  const Notice &first = m.notices.items[0];
  TEST_ASSERT_EQUAL(NoticeKind::Permission, first.kind);
  TEST_ASSERT_EQUAL_STRING("agent_beacon", first.project);
  TEST_ASSERT_EQUAL_STRING("agent-beacon-97", first.session);
  TEST_ASSERT_EQUAL(185, first.sinceS);
  TEST_ASSERT_EQUAL_UINT32(1791464230u, first.seq);
  TEST_ASSERT_EQUAL(NoticeKind::Done, m.notices.items[1].kind);
  TEST_ASSERT_EQUAL_UINT32(1791464100u, m.notices.items[1].seq);
  TEST_ASSERT_EQUAL(Provider::Copilot, m.pendingProvider);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);

  // Sur une ligne quota, textes facultatifs ; sorte par sorte.
  const char *kinds[] = {"question", "failed", "done"};
  const NoticeKind expected[] = {NoticeKind::Question, NoticeKind::Failed, NoticeKind::Done};
  for (size_t i = 0; i < 3; i++) {
    char line[160];
    snprintf(line, sizeof(line),
             "{\"quota\":{\"provider\":\"claude\",\"five_hour\":null,\"seven_day\":null},"
             "\"notif\":[{\"kind\":\"%s\",\"since_s\":0,\"seq\":4294967295}]}",
             kinds[i]);
    TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(line, m));
    TEST_ASSERT_EQUAL_MESSAGE(1, m.notices.count, line);
    TEST_ASSERT_EQUAL_MESSAGE(expected[i], m.notices.items[0].kind, line);
    TEST_ASSERT_EQUAL_STRING("", m.notices.items[0].project);
    TEST_ASSERT_EQUAL_UINT32(4294967295u, m.notices.items[0].seq);
  }

  // Absente ou vide : aucune.
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"provider\":\"claude\"}", m));
  TEST_ASSERT_EQUAL(0, m.notices.count);
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"provider\":\"claude\",\"notif\":[]}", m));
  TEST_ASSERT_EQUAL(0, m.notices.count);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);
}

void test_invalid_notices_are_ignored() {
  // Pas un tableau : rien.
  const char *lines[] = {"{\"notif\":3}", "{\"notif\":{\"kind\":\"done\",\"seq\":1}}"};
  for (const char *line : lines) {
    Message m;
    TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(line, m));
    TEST_ASSERT_EQUAL_MESSAGE(0, m.notices.count, line);
    TEST_ASSERT_NOT_NULL_MESSAGE(strstr(m.diagnostic, "notif"), line);
  }
  // Un élément invalide est ignoré, les autres restent.
  const char *items[] = {
      "3",
      "{\"kind\":\"alarme\",\"seq\":1}",
      "{\"seq\":1}",
      "{\"kind\":\"done\"}",
      "{\"kind\":\"done\",\"seq\":0}",
      "{\"kind\":\"done\",\"seq\":4294967296}",
      "{\"kind\":\"done\",\"seq\":-5}",
      "{\"kind\":\"done\",\"seq\":1.5}",
  };
  for (const char *item : items) {
    char line[160];
    snprintf(line, sizeof(line), "{\"notif\":[%s,{\"kind\":\"question\",\"seq\":7}]}", item);
    Message m;
    TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(line, m));
    TEST_ASSERT_EQUAL_MESSAGE(1, m.notices.count, line);
    TEST_ASSERT_EQUAL_UINT32_MESSAGE(7, m.notices.items[0].seq, line);
    TEST_ASSERT_NOT_NULL_MESSAGE(strstr(m.diagnostic, "notif"), line);
  }
  // Durée invalide : la notification reste, sans durée.
  Message m;
  parse("{\"notif\":[{\"kind\":\"done\",\"since_s\":-1,\"seq\":1}]}", m);
  TEST_ASSERT_EQUAL(1, m.notices.count);
  TEST_ASSERT_EQUAL(0, m.notices.items[0].sinceS);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "notif.since_s invalide"));
}

void test_notices_beyond_the_limit_are_ignored() {
  char line[400] = "{\"notif\":[";
  for (size_t i = 0; i < kMaxNotices + 2; i++) {
    char item[40];
    snprintf(item, sizeof(item), "%s{\"kind\":\"done\",\"seq\":%u}", i == 0 ? "" : ",", (unsigned)(i + 1));
    strcat(line, item);
  }
  strcat(line, "]}");
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(line, m));
  TEST_ASSERT_EQUAL(kMaxNotices, m.notices.count);
  TEST_ASSERT_EQUAL_UINT32(kMaxNotices, m.notices.items[kMaxNotices - 1].seq);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "trop de notifications"));
}

void test_notice_clears() {
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"provider\":\"claude\",\"notif_clear\":[1791464230,7]}", m));
  TEST_ASSERT_EQUAL(2, m.cleared.count);
  TEST_ASSERT_EQUAL_UINT32(1791464230u, m.cleared.seqs[0]);
  TEST_ASSERT_EQUAL_UINT32(7, m.cleared.seqs[1]);
  TEST_ASSERT_EQUAL_STRING("", m.diagnostic);

  // Absente : aucune.
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse("{\"provider\":\"claude\"}", m));
  TEST_ASSERT_EQUAL(0, m.cleared.count);

  // Pas un tableau : rien ; numéro invalide : ignoré, les autres gardés.
  parse("{\"notif_clear\":5}", m);
  TEST_ASSERT_EQUAL(0, m.cleared.count);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "notif_clear"));
  parse("{\"notif_clear\":[0,-1,1.5,4294967296,\"3\",null,9]}", m);
  TEST_ASSERT_EQUAL(1, m.cleared.count);
  TEST_ASSERT_EQUAL_UINT32(9, m.cleared.seqs[0]);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "notif_clear : numero invalide"));

  // Au-delà de la limite : ignorés.
  char line[400] = "{\"notif_clear\":[";
  for (size_t i = 0; i < kMaxNoticeClears + 2; i++) {
    char item[16];
    snprintf(item, sizeof(item), "%s%u", i == 0 ? "" : ",", (unsigned)(i + 1));
    strcat(line, item);
  }
  strcat(line, "]}");
  parse(line, m);
  TEST_ASSERT_EQUAL(kMaxNoticeClears, m.cleared.count);
  TEST_ASSERT_NOT_NULL(strstr(m.diagnostic, "trop de numeros"));
}

void test_notice_texts_are_truncated_on_character_boundaries() {
  // 62 « a » puis « é » (2 octets) : le tampon de 64 octets ne garde que
  // les « a », jamais un demi-caractère.
  char session[80] = {};
  memset(session, 'a', 62);
  strcat(session, "\xC3\xA9xyz");
  char line[200];
  snprintf(line, sizeof(line), "{\"notif\":[{\"kind\":\"done\",\"session\":\"%s\",\"project\":7,\"seq\":1}]}", session);
  Message m;
  TEST_ASSERT_EQUAL(ParseStatus::Ok, parse(line, m));
  TEST_ASSERT_EQUAL(1, m.notices.count);
  TEST_ASSERT_EQUAL(62, strlen(m.notices.items[0].session));
  TEST_ASSERT_EQUAL_STRING("", m.notices.items[0].project);  // pas une chaîne
}

void test_notice_ignored_with_unknown_provider() {
  Message m;
  parse("{\"provider\":\"gemini\",\"notif\":[{\"kind\":\"done\",\"seq\":1}]}", m);
  TEST_ASSERT_EQUAL(0, m.notices.count);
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
  RUN_TEST(test_copilot_month_with_counts);
  RUN_TEST(test_windows_belong_to_their_provider);
  RUN_TEST(test_monthly_reset_up_to_32_days);
  RUN_TEST(test_invalid_counts_are_dropped_value_kept);
  RUN_TEST(test_heartbeat_names_its_provider);
  RUN_TEST(test_show_selects_a_provider);
  RUN_TEST(test_unknown_show_is_ignored);
  RUN_TEST(test_host_message_is_parsed);
  RUN_TEST(test_host_message_null_clears_it);
  RUN_TEST(test_host_message_texts_are_cut_and_checked);
  RUN_TEST(test_agents_follow_the_line_provider);
  RUN_TEST(test_invalid_agents_are_unknown);
  RUN_TEST(test_notices_follow_the_line_provider);
  RUN_TEST(test_invalid_notices_are_ignored);
  RUN_TEST(test_notices_beyond_the_limit_are_ignored);
  RUN_TEST(test_notice_texts_are_truncated_on_character_boundaries);
  RUN_TEST(test_notice_ignored_with_unknown_provider);
  RUN_TEST(test_notice_clears);
  return UNITY_END();
}
