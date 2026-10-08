#pragma once
/* Types de données échangés entre le protocole, l'état et la vue.
 *
 * Règle centrale (issue #12) : une donnée que la source n'a pas fournie est
 * « inconnue », jamais zéro. Chaque valeur porte donc son propre drapeau
 * `known` au lieu d'utiliser une valeur sentinelle.
 */
#include <stddef.h>
#include <stdint.h>

namespace beacon {

// Fournisseur de quotas. Copilot viendra avec #5 : ajouter une valeur ici,
// puis la gérer dans protocol.cpp (nom JSON) et view_model.cpp (nom affiché).
enum class Provider : uint8_t {
  Claude,
};
constexpr size_t kProviderCount = 1;  // nombre de valeurs de Provider

// Une fenêtre de quota (5 h ou 7 jours), telle que l'hôte l'a mesurée.
struct QuotaWindow {
  bool known = false;       // false : l'hôte n'a pas fourni la fenêtre
  float used = 0.0f;        // part utilisée, 0.0 à 1.0 (peut dépasser 1.0)
  bool resetKnown = false;  // false : l'hôte ne connaît pas l'heure du reset
  uint32_t resetInS = 0;    // secondes avant le reset, au moment de l'émission
};

// Lecture des quotas par l'hôte (#14). Hors Ok, l'hôte ne peut pas lire les
// quotas tant que l'utilisateur n'a pas agi : un état dédié remplace la vue.
enum class SourceStatus : uint8_t {
  Ok,             // quotas lus (ou champ `status` absent)
  TokenExpired,   // jeton Claude Code expiré : « En veille »
  AuthRefused,    // Anthropic refuse le jeton
  NoCredentials,  // identifiants Claude Code introuvables sur le PC
  Unavailable,    // autre motif, inconnu de ce firmware
};

// Instantané complet des quotas d'un fournisseur, tel qu'un message le décrit.
struct QuotaReport {
  Provider provider = Provider::Claude;
  bool isTest = false;  // données de fixture : à signaler à l'écran
  SourceStatus status = SourceStatus::Ok;
  bool ageKnown = false;   // âge de la mesure fourni par l'hôte
  uint32_t ageS = 0;       // âge au moment de l'émission
  bool nextKnown = false;  // prochaine mesure prévue par l'hôte
  uint32_t nextInS = 0;    // secondes avant elle, au moment de l'émission
  QuotaWindow fiveHour;
  QuotaWindow sevenDay;
};

}  // namespace beacon
