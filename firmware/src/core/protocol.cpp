#include "core/protocol.h"

#include <stdio.h>
#include <string.h>
#include <ArduinoJson.h>

namespace beacon {

// ---------------------------------------------------------------------------
// Découpage en lignes
// ---------------------------------------------------------------------------

LineAssembler::Result LineAssembler::feed(char c) {
  if (complete_) {  // la ligne rendue au tour précédent a été lue
    len_ = 0;
    complete_ = false;
  }

  if (c == '\n' || c == '\r') {
    if (overflowing_) {
      overflowing_ = false;
      len_ = 0;
      return Result::Overflow;
    }
    if (len_ == 0) return Result::Pending;  // ligne vide, ou \n d'un \r\n
    buf_[len_] = '\0';
    complete_ = true;
    return Result::Line;
  }

  if (overflowing_) return Result::Pending;
  if (len_ < kMaxLineLength) {
    buf_[len_++] = c;
  } else {
    overflowing_ = true;
  }
  return Result::Pending;
}

// ---------------------------------------------------------------------------
// Décodage
// ---------------------------------------------------------------------------

namespace {

// Au-delà de 32 jours, une durée est forcément une erreur de l'hôte (les
// fenêtres font 5 h, 7 jours ou un mois, jusqu'à 31 jours). La borne évite
// aussi tout débordement de millis() dans le calcul de l'échéance.
constexpr double kMaxResetInS = 32.0 * 24 * 3600;

// Compteurs de crédits (`count`, `limit`) : au-delà, la valeur est absurde.
constexpr double kMaxCount = 1e9;

// Agents en cours : au-delà, l'hôte se trompe.
constexpr double kMaxAgents = 999;

// Ajoute un avertissement au diagnostic, séparé par « ; ». Tronque sans
// déborder si la place manque : le diagnostic ne sert qu'aux logs.
void add_diagnostic(Message &out, const char *text) {
  size_t used = strlen(out.diagnostic);
  if (used > 0 && used + 2 < kDiagnosticSize) {
    strcat(out.diagnostic, "; ");
    used += 2;
  }
  snprintf(out.diagnostic + used, kDiagnosticSize - used, "%s", text);
}

bool parse_provider(const char *name, Provider &out) {
  if (name == nullptr) return false;
  if (strcmp(name, "claude") == 0) {
    out = Provider::Claude;
    return true;
  }
  if (strcmp(name, "copilot") == 0) {
    out = Provider::Copilot;
    return true;
  }
  return false;
}

// Durée facultative (age_s, next_in_s ; `name` sert au diagnostic) : absente, elle reste inconnue ;
// invalide (négative, pas un nombre, au-delà de 32 jours), elle est ignorée
// avec un avertissement. Jamais de valeur par défaut.
void parse_seconds(JsonVariantConst json, const char *name, bool &known, uint32_t &value, Message &out) {
  if (json.isNull()) return;
  double seconds = json.as<double>();
  if (json.is<double>() && seconds >= 0.0 && seconds <= kMaxResetInS) {
    known = true;
    value = (uint32_t)seconds;
    return;
  }
  char problem[48];
  snprintf(problem, sizeof(problem), "%s invalide", name);
  add_diagnostic(out, problem);
}

// `status` absent : quotas lus. Valeur inconnue de ce firmware (hôte plus
// récent) : état « indisponible » générique, plutôt que des fenêtres vides
// sans explication.
SourceStatus parse_status(JsonVariantConst json, Message &out) {
  if (json.isNull()) return SourceStatus::Ok;
  const char *name = json.as<const char *>();
  if (name != nullptr) {
    if (strcmp(name, "token_expired") == 0) return SourceStatus::TokenExpired;
    if (strcmp(name, "auth_refused") == 0) return SourceStatus::AuthRefused;
    if (strcmp(name, "no_credentials") == 0) return SourceStatus::NoCredentials;
    if (strcmp(name, "disabled") == 0) return SourceStatus::Disabled;
  }
  add_diagnostic(out, "quota.status inconnu");
  return SourceStatus::Unavailable;
}

// Fenêtre absente ou null : inconnue, c'est normal (donnée non fournie).
// Fenêtre présente mais invalide : inconnue aussi, avec un avertissement,
// pour ne jamais afficher une valeur douteuse comme si elle était mesurée.
QuotaWindow parse_window(JsonVariantConst json, const char *key, Message &out) {
  QuotaWindow window;
  if (json.isNull()) return window;

  char problem[48];
  if (!json.is<JsonObjectConst>()) {
    snprintf(problem, sizeof(problem), "%s n'est pas un objet", key);
    add_diagnostic(out, problem);
    return window;
  }

  JsonVariantConst used = json["used"];
  if (!used.isNull()) {
    if (used.is<float>() && used.as<float>() >= 0.0f) {
      window.known = true;
      window.used = used.as<float>();
    } else {
      snprintf(problem, sizeof(problem), "%s.used invalide", key);
      add_diagnostic(out, problem);
    }
  }

  // Le reset n'a de sens qu'avec une valeur : sans elle, la fenêtre entière
  // est inconnue et l'écran n'en montre rien.
  JsonVariantConst resetIn = json["reset_in_s"];
  if (window.known && !resetIn.isNull()) {
    double seconds = resetIn.as<double>();
    if (resetIn.is<double>() && seconds >= 0.0 && seconds <= kMaxResetInS) {
      window.resetKnown = true;
      window.resetInS = (uint32_t)seconds;
    } else {
      snprintf(problem, sizeof(problem), "%s.reset_in_s invalide", key);
      add_diagnostic(out, problem);
    }
  }

  // Compteurs : les deux ou rien, entiers, avec une limite non nulle. Comme
  // le reset, ils n'ont de sens qu'avec une valeur.
  JsonVariantConst count = json["count"];
  JsonVariantConst limit = json["limit"];
  if (window.known && (!count.isNull() || !limit.isNull())) {
    const double c = count.as<double>();
    const double l = limit.as<double>();
    if (count.is<double>() && limit.is<double>() && c >= 0.0 && c <= kMaxCount && l >= 1.0 &&
        l <= kMaxCount && c == (double)(uint32_t)c && l == (double)(uint32_t)l) {
      window.countKnown = true;
      window.count = (uint32_t)c;
      window.limit = (uint32_t)l;
    } else {
      snprintf(problem, sizeof(problem), "%s.count/limit invalides", key);
      add_diagnostic(out, problem);
    }
  }
  return window;
}

// `agents` : entier de 0 à kMaxAgents ; absent, inconnu ; invalide, inconnu
// avec un avertissement.
void parse_agents(JsonVariantConst json, Message &out) {
  if (json.isNull()) return;
  const double n = json.as<double>();
  if (json.is<double>() && n >= 0.0 && n <= kMaxAgents && n == (double)(uint16_t)n) {
    out.agents.known = true;
    out.agents.busy = (uint16_t)n;
    return;
  }
  add_diagnostic(out, "agents invalide");
}

// Copie `src` dans `dst` (taille `size`, terminateur compris) sans couper un
// caractère UTF-8 en deux. Pas une chaîne : texte vide.
void copy_utf8(char *dst, size_t size, const char *src) {
  dst[0] = '\0';
  if (src == nullptr) return;
  size_t n = strlen(src);
  if (n >= size) {
    n = size - 1;
    // Recule tant que l'octet suivant la coupe continue un caractère.
    while (n > 0 && ((uint8_t)src[n] & 0xC0) == 0x80) n--;
  }
  memcpy(dst, src, n);
  dst[n] = '\0';
}

// Vrai si `root` a la clé `key`, même à `null` (que root[key] ne distingue
// pas d'une clé absente).
bool has_key(JsonObjectConst root, const char *key) {
  for (JsonPairConst pair : root) {
    if (strcmp(pair.key().c_str(), key) == 0) return true;
  }
  return false;
}

// `message` : objet `{"title":…,"text":…}` à afficher en plein écran, ou
// `null` pour le retirer. Textes coupés à 40 et 160 octets ; sans titre ni
// texte, ou d'un autre type : ignoré avec un avertissement.
void parse_host_message(JsonVariantConst json, Message &out) {
  if (json.isNull()) {
    out.clearHostMessage = true;
    return;
  }
  if (!json.is<JsonObjectConst>()) {
    add_diagnostic(out, "message n'est pas un objet");
    return;
  }
  HostMessage &m = out.hostMessage;
  copy_utf8(m.title, sizeof(m.title), json["title"].as<const char *>());
  copy_utf8(m.text, sizeof(m.text), json["text"].as<const char *>());
  if (m.title[0] == '\0' && m.text[0] == '\0') {
    add_diagnostic(out, "message sans titre ni texte");
    return;
  }
  out.hasHostMessage = true;
}

bool parse_notice_kind(const char *name, NoticeKind &out) {
  if (name == nullptr) return false;
  static const struct {
    const char *name;
    NoticeKind kind;
  } kKinds[] = {
      {"permission", NoticeKind::Permission},
      {"question", NoticeKind::Question},
      {"failed", NoticeKind::Failed},
      {"done", NoticeKind::Done},
  };
  for (const auto &k : kKinds) {
    if (strcmp(name, k.name) == 0) {
      out = k.kind;
      return true;
    }
  }
  return false;
}

// Un élément de `notif`. Invalide (sorte inconnue d'un hôte plus récent,
// numéro hors bornes) : rend false, avec un avertissement.
bool parse_notice(JsonVariantConst json, Notice &notice, Message &out) {
  if (!json.is<JsonObjectConst>()) {
    add_diagnostic(out, "notif : element qui n'est pas un objet");
    return false;
  }
  if (!parse_notice_kind(json["kind"].as<const char *>(), notice.kind)) {
    add_diagnostic(out, "notif.kind inconnu");
    return false;
  }
  JsonVariantConst seq = json["seq"];
  const double s = seq.as<double>();
  if (!seq.is<double>() || s < 1.0 || s > 4294967295.0 || s != (double)(uint32_t)s) {
    add_diagnostic(out, "notif.seq invalide");
    return false;
  }
  notice.seq = (uint32_t)s;
  bool sinceKnown = false;
  parse_seconds(json["since_s"], "notif.since_s", sinceKnown, notice.sinceS, out);
  copy_utf8(notice.project, sizeof(notice.project), json["project"].as<const char *>());
  copy_utf8(notice.session, sizeof(notice.session), json["session"].as<const char *>());
  return true;
}

// `notif` : tableau des notifications apparues depuis la ligne précédente ;
// absente, aucune. Un élément invalide est ignoré avec un avertissement,
// les autres restent : rien n'est inventé. Au-delà de kMaxNotices, ignorés.
void parse_notices(JsonVariantConst json, Message &out) {
  if (json.isNull()) return;
  if (!json.is<JsonArrayConst>()) {
    add_diagnostic(out, "notif n'est pas un tableau");
    return;
  }
  NoticeList &list = out.notices;
  for (JsonVariantConst item : json.as<JsonArrayConst>()) {
    if (list.count == kMaxNotices) {
      add_diagnostic(out, "notif : trop de notifications, suivantes ignorees");
      return;
    }
    Notice notice;
    if (parse_notice(item, notice, out)) list.items[list.count++] = notice;
  }
}

// `notif_clear` : tableau des numéros des notifications levées ; absente,
// aucune. Même traitement des éléments invalides.
void parse_clears(JsonVariantConst json, Message &out) {
  if (json.isNull()) return;
  if (!json.is<JsonArrayConst>()) {
    add_diagnostic(out, "notif_clear n'est pas un tableau");
    return;
  }
  NoticeClears &clears = out.cleared;
  for (JsonVariantConst item : json.as<JsonArrayConst>()) {
    if (clears.count == kMaxNoticeClears) {
      add_diagnostic(out, "notif_clear : trop de numeros, suivants ignores");
      return;
    }
    const double s = item.as<double>();
    if (!item.is<double>() || s < 1.0 || s > 4294967295.0 || s != (double)(uint32_t)s) {
      add_diagnostic(out, "notif_clear : numero invalide");
      continue;
    }
    clears.seqs[clears.count++] = (uint32_t)s;
  }
}

void parse_quota(JsonVariantConst json, Message &out) {
  if (!json.is<JsonObjectConst>()) {
    add_diagnostic(out, "quota n'est pas un objet");
    return;
  }
  if (!parse_provider(json["provider"].as<const char *>(), out.quota.provider)) {
    add_diagnostic(out, "quota.provider absent ou inconnu");
    return;
  }

  JsonVariantConst test = json["test"];
  if (!test.isNull() && !test.is<bool>()) {
    // Dans le doute, on considère les données comme des données de test :
    // mieux vaut un bandeau en trop qu'une fixture prise pour du réel.
    add_diagnostic(out, "quota.test n'est pas un booleen");
    out.quota.isTest = true;
  } else {
    out.quota.isTest = test | false;
  }

  out.quota.status = parse_status(json["status"], out);
  parse_seconds(json["age_s"], "quota.age_s", out.quota.ageKnown, out.quota.ageS, out);
  parse_seconds(json["next_in_s"], "quota.next_in_s", out.quota.nextKnown, out.quota.nextInS, out);
  // Chaque fournisseur a ses fenêtres ; les autres clés sont ignorées.
  switch (out.quota.provider) {
    case Provider::Claude:
      out.quota.fiveHour = parse_window(json["five_hour"], "five_hour", out);
      out.quota.sevenDay = parse_window(json["seven_day"], "seven_day", out);
      break;
    case Provider::Copilot:
      out.quota.month = parse_window(json["month"], "month", out);
      break;
  }
  out.hasQuota = true;
}

}  // namespace

ParseStatus parse_message(const char *json, size_t length, Message &out) {
  out = Message();

  JsonDocument doc;
  DeserializationError err = deserializeJson(doc, json, length);
  if (err) {
    add_diagnostic(out, err.c_str());
    return ParseStatus::InvalidJson;
  }
  if (!doc.is<JsonObjectConst>()) {
    add_diagnostic(out, "le message doit etre un objet JSON");
    return ParseStatus::NotAnObject;
  }

  JsonObjectConst root = doc.as<JsonObjectConst>();

  // Ancien format (avant le protocole 2) : refusé explicitement pour que l'hôte pas
  // encore migré le voie dans ses logs plutôt que d'afficher des trous.
  if (root["q5h"].is<float>() || root["qweek"].is<float>() || !root["reset"].isNull()) {
    add_diagnostic(out, "ancien format q5h/qweek/reset ignore, voir docs/protocole.md");
  }

  if (!root["quota"].isNull()) parse_quota(root["quota"], out);
  JsonVariantConst show = root["show"];
  if (!show.isNull()) {
    out.showKnown = parse_provider(show.as<const char *>(), out.show);
    if (!out.showKnown) add_diagnostic(out, "show inconnu");
  }
  const bool message = has_key(root, "message");
  if (message) parse_host_message(root["message"], out);
  // Ligne `show` ou `message` seule : battement d'aucun fournisseur
  // (contrairement à `{}`, qui vaut pour Claude) : agents et mesure prévue
  // intacts.
  if ((!show.isNull() || message) && !out.hasQuota && root["provider"].isNull()) {
    out.pendingValid = false;
    return ParseStatus::Ok;
  }
  // Battement : `provider` à la racine dit de quel fournisseur il annonce la
  // mesure (Claude si absent, comme avant le protocole 5).
  JsonVariantConst pendingProvider = root["provider"];
  if (!pendingProvider.isNull() && !parse_provider(pendingProvider.as<const char *>(), out.pendingProvider)) {
    add_diagnostic(out, "provider inconnu");
    out.pendingValid = false;
    return ParseStatus::Ok;
  }
  parse_agents(root["agents"], out);
  parse_notices(root["notif"], out);
  parse_clears(root["notif_clear"], out);
  parse_seconds(root["next_in_s"], "next_in_s", out.nextKnown, out.nextInS, out);

  return ParseStatus::Ok;
}

}  // namespace beacon
