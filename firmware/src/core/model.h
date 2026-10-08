#pragma once
/* Types de données échangés entre le protocole, l'état et la vue.
 *
 * Règle centrale : une donnée que la source n'a pas fournie est
 * « inconnue », jamais zéro. Chaque valeur porte donc son propre drapeau
 * `known` au lieu d'utiliser une valeur sentinelle.
 */
#include <stddef.h>
#include <stdint.h>

namespace beacon {

// Fournisseur de quotas. Un nouveau : ajouter une valeur ici, puis la gérer
// dans protocol.cpp (nom JSON, fenêtres) et view_model.cpp (textes, vue).
enum class Provider : uint8_t {
  Claude,   // fenêtres 5 h et 7 jours
  Copilot,  // crédits premium du mois
};
constexpr size_t kProviderCount = 2;  // nombre de valeurs de Provider

// Une fenêtre de quota (5 h, 7 jours ou mois), telle que l'hôte l'a mesurée.
struct QuotaWindow {
  bool known = false;       // false : l'hôte n'a pas fourni la fenêtre
  float used = 0.0f;        // part utilisée, 0.0 à 1.0 (peut dépasser 1.0)
  bool resetKnown = false;  // false : l'hôte ne connaît pas l'heure du reset
  uint32_t resetInS = 0;    // secondes avant le reset, au moment de l'émission
  // Consommation en unités (crédits Copilot) : « 2 371 / 6 000 ». Fournie
  // seulement par les fournisseurs qui comptent ainsi.
  bool countKnown = false;
  uint32_t count = 0;  // unités consommées (peut dépasser limit)
  uint32_t limit = 0;  // unités incluses dans la période, > 0
};

// Lecture des quotas par l'hôte. Hors Ok, l'hôte ne peut pas lire les
// quotas tant que l'utilisateur n'a pas agi : un état dédié remplace la vue.
enum class SourceStatus : uint8_t {
  Ok,             // quotas lus (ou champ `status` absent)
  TokenExpired,   // jeton expiré (Claude Code) : « En veille »
  AuthRefused,    // le fournisseur (Anthropic, GitHub) refuse le jeton
  NoCredentials,  // identifiants introuvables sur le PC
  // Fournisseur désactivé dans la configuration de l'hôte (D52) : retiré de
  // la rotation des fournisseurs, sans écran propre.
  Disabled,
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
  QuotaWindow fiveHour;  // Claude
  QuotaWindow sevenDay;  // Claude
  QuotaWindow month;     // Copilot : crédits premium du mois
};

// Agents en cours sur le PC pour un fournisseur (sessions Claude Code pour
// Claude, sessions OpenCode sur un modèle Copilot pour Copilot), comptés par
// l'hôte.
struct AgentCount {
  bool known = false;  // false : l'hôte ne compte pas (ancien hôte)
  uint16_t busy = 0;   // sessions en train de travailler
};

// Sorte de notification d'agent, par priorité décroissante (l'ordre compte).
enum class NoticeKind : uint8_t {
  Permission,  // autorisation demandée
  Question,    // question posée
  Failed,      // tour en échec
  Done,        // tour terminé
};

// Tailles des textes d'une notification, terminateur compris (l'hôte envoie
// au plus 40 et 60 octets).
constexpr size_t kNoticeProjectSize = 48;
constexpr size_t kNoticeSessionSize = 64;

// Notification d'agent apparue (un élément de la clé `notif`).
struct Notice {
  NoticeKind kind = NoticeKind::Done;
  char project[kNoticeProjectSize] = {};  // dossier de la session ; vide : inconnu
  char session[kNoticeSessionSize] = {};  // nom ou titre de la session ; vide : inconnu
  uint32_t sinceS = 0;  // durée de l'attente (ou depuis la fin) à l'émission
  uint32_t seq = 0;     // numéro propre à cette notification : la levée la désigne par lui
};

// Message plein écran de l'hôte (clé `message`) : démonstration, scénario.
// Tailles des textes, terminateur compris : 40 et 160 octets au plus.
constexpr size_t kHostMessageTitleSize = 41;
constexpr size_t kHostMessageTextSize = 161;

struct HostMessage {
  char title[kHostMessageTitleSize] = {};  // vide : pas de titre
  char text[kHostMessageTextSize] = {};    // vide : pas de texte
};

// Par ligne, au plus : notifications apparues (`notif`) et levées
// (`notif_clear`). L'hôte n'en envoie pas plus.
constexpr size_t kMaxNotices = 4;
constexpr size_t kMaxNoticeClears = 16;

// Notifications apparues d'une ligne, dans l'ordre de l'hôte.
struct NoticeList {
  Notice items[kMaxNotices];
  uint8_t count = 0;  // 0 : aucune
};

// Numéros des notifications levées d'une ligne.
struct NoticeClears {
  uint32_t seqs[kMaxNoticeClears] = {};
  uint8_t count = 0;  // 0 : aucune
};

}  // namespace beacon
