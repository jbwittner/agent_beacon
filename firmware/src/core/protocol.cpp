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

// Au-delà de 30 jours, un reset_in_s est forcément une erreur de l'hôte
// (les fenêtres font 5 h et 7 jours). La borne évite aussi tout débordement
// de millis() dans le calcul de l'échéance.
constexpr double kMaxResetInS = 30.0 * 24 * 3600;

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
  return false;
}

// Durée facultative (age_s, next_in_s ; `name` sert au diagnostic) : absente, elle reste inconnue ;
// invalide (négative, pas un nombre, au-delà de 30 jours), elle est ignorée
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
  return window;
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
  out.quota.fiveHour = parse_window(json["five_hour"], "five_hour", out);
  out.quota.sevenDay = parse_window(json["seven_day"], "seven_day", out);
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

  // Ancien format (avant #12) : refusé explicitement pour que l'hôte pas
  // encore migré le voie dans ses logs plutôt que d'afficher des trous.
  if (root["q5h"].is<float>() || root["qweek"].is<float>() || !root["reset"].isNull()) {
    add_diagnostic(out, "ancien format q5h/qweek/reset ignore, voir docs/protocole.md");
  }

  if (!root["quota"].isNull()) parse_quota(root["quota"], out);
  parse_seconds(root["next_in_s"], "next_in_s", out.nextKnown, out.nextInS, out);

  return ParseStatus::Ok;
}

}  // namespace beacon
