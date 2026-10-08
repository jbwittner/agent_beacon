#pragma once
/* Ce que l'écran doit montrer, calculé à partir de l'état.
 *
 * Toutes les décisions d'affichage vivent ici : textes, valeurs grisées,
 * vue à afficher. La couche LVGL (ui/) ne fait que placer ces textes et
 * choisir les couleurs selon le `Tone`. Résultat : tout le comportement
 * visible est testable sans écran (test/test_view_model).
 */
#include <stddef.h>
#include <stdint.h>
#include "core/beacon_state.h"

namespace beacon {

constexpr size_t kViewTextSize = 40;

// Comment présenter une fenêtre. Les seuils de consommation s'appliquent à
// chaque fenêtre indépendamment, sur le pourcentage affiché.
enum class Tone : uint8_t {
  Normal,       // sous kWarningPercent : couleur propre à la fenêtre
  Warning,      // de kWarningPercent à kCriticalPercent exclu : cercle jaune
  Critical,     // à partir de kCriticalPercent : cercle rouge
  Stale,        // mesure plus vieille que kStaleAfterS : valeur gardée, grisée
  Unavailable,  // donnée absente ou périmée : grisée, jamais une valeur
};

constexpr int kWarningPercent = 80;
constexpr int kCriticalPercent = 95;

// Au-delà, une mesure est montrée grisée avec son âge plutôt que retirée :
// ces pourcentages bougent lentement, une valeur de 20 min reste utile. Deux
// mesures prévues (10 min chacune) ont alors manqué.
constexpr uint32_t kStaleAfterS = 20 * 60;

struct WindowView {
  Tone tone = Tone::Unavailable;
  uint8_t arcPercent = 0;          // longueur de l'arc, 0 à 100
  char value[12] = {};             // « 62 % », ou « -- » si inconnue
  char caption[kViewTextSize] = {};  // fenêtre et sens : « 5 h · utilisé »
  char reset[kViewTextSize] = {};    // « reset dans 1 h 30 », « reset inconnu »…
  char count[kViewTextSize] = {};    // « 2 371 / 6 000 » ; vide : pas de compteur
};

enum class Screen : uint8_t {
  Status,   // message plein écran à la place des quotas (liaison)
  Quotas,   // Claude : deux anneaux, 5 h (extérieur) et 7 jours (intérieur)
  Monthly,  // Copilot : un anneau, le mois, avec le compte des crédits
  Notification,  // un agent a besoin de l'utilisateur : à la place des quotas
  Message,       // message plein écran de l'hôte (démonstration) : avant tout
};

// Screen::Notification : la notification la plus prioritaire de tous les
// fournisseurs, en tête de la file.
struct NotificationView {
  NoticeKind kind = NoticeKind::Done;     // couleur de l'écran
  char title[kViewTextSize] = {};         // « Autorisation demandée »
  char project[kNoticeProjectSize] = {};  // vide : inconnu
  char session[kNoticeSessionSize] = {};  // vide : inconnu
  char since[kViewTextSize] = {};         // « depuis 3 min », « il y a 5 min »
  char more[8] = {};                      // « +2 » : montrées aux taps suivants ; vide : aucune
};

// Screen::Message : texte choisi par l'hôte.
struct MessageView {
  char title[kHostMessageTitleSize] = {};  // vide : pas de titre
  char text[kHostMessageTextSize] = {};    // vide : pas de texte
};

struct ScreenView {
  Screen screen = Screen::Status;
  // Fournisseur dont l'identité est dessinée (logo, anneaux), même sur un
  // écran d'état.
  Provider provider = Provider::Claude;
  bool innerRing = true;  // anneau intérieur : Claude seulement (7 jours)
  // Nom à côté du logo ; vide quand l'écran ne concerne pas un fournisseur
  // (déconnecté).
  char providerName[16] = {};
  // Pastille à côté du nom : agents en cours sur le PC pour l'outil du
  // fournisseur (« 2 »). Vide : aucun, ou l'hôte ne compte pas.
  char agents[8] = {};

  // Screen::Status
  char statusTitle[kViewTextSize] = {};
  char statusDetail[kViewTextSize] = {};

  // Screen::Quotas et Screen::Monthly
  bool testBadge = false;  // les données affichées sont des fixtures
  // Bas d'écran : minuteur de la prochaine mesure, et âge d'une mesure
  // ancienne. Vide : rien à afficher (pas d'information de l'hôte).
  char refresh[kViewTextSize] = {};
  WindowView fiveHour;  // Screen::Quotas
  WindowView sevenDay;  // Screen::Quotas
  WindowView month;     // Screen::Monthly

  NotificationView notification;  // Screen::Notification
  MessageView message;            // Screen::Message

  // Logo : animé et en couleur seulement quand des données sont là.
  bool logoActive = false;
  // Les deux logos côte à côte (Screen::Message) plutôt que celui de
  // `provider`.
  bool bothLogos = false;

  // Points de page en haut de l'écran : un par fournisseur actif, celui de
  // `page` (rang parmi les actifs) allumé. Montrés quand un glissement change
  // de fournisseur (écrans propres au fournisseur choisi, au moins deux
  // actifs) ; 0 : cachés, le glissement est ignoré.
  uint8_t pages = 0;
  uint8_t page = 0;
};

// Construit la vue du fournisseur choisi par l'utilisateur (`selected`,
// changé en glissant), ou du suivant actif si l'hôte l'a désactivé (voir
// shown_provider). `nowMs` sert aux comptes à rebours. Une notification non
// masquée passe avant : elle porte l'identité de son fournisseur.
ScreenView build_view(const BeaconState &state, Provider selected, uint32_t nowMs);

// Écran de démarrage : nom de l'application et `version` (tag git), sur
// l'écran des messages de l'hôte (Screen::Message).
ScreenView build_splash_view(const char *version);

// Faux si le dernier `quota` du fournisseur porte `status: "disabled"`
// (désactivé dans la configuration de l'hôte, D52). Avant toute ligne et
// après une perte de liaison, tous sont actifs.
bool provider_enabled(const BeaconState &state, Provider provider);

// Fournisseur dont les écrans s'affichent : `selected` s'il est actif, sinon
// le suivant actif ; `selected` si aucun ne l'est (l'hôte ne l'envoie pas).
Provider shown_provider(const BeaconState &state, Provider selected);

// Fournisseurs actifs voisins de `provider`, pour le glissement : vers la
// gauche le suivant (Claude → Copilot → Claude), vers la droite le
// précédent. Les désactivés sont sautés ; `provider` s'il est le seul actif.
Provider next_provider(const BeaconState &state, Provider provider);
Provider previous_provider(const BeaconState &state, Provider provider);

// Notification affichée : son fournisseur et son numéro.
struct ShownNotice {
  Provider provider = Provider::Claude;
  uint32_t seq = 0;
};

// Vrai si l'écran de notification est affiché (`out` : laquelle) : un
// toucher la retire de la file, et montre la suivante.
bool shown_notice(const BeaconState &state, uint32_t nowMs, ShownNotice &out);

// Vrai si le message plein écran de l'hôte est affiché : un toucher le
// retire, avant toute notification.
bool shown_host_message(const BeaconState &state);

// « 3 j 4 h », « 1 h 05 », « 12 min », « < 1 min ». Arrondi à l'inférieur :
// on n'annonce jamais un reset plus tard qu'en réalité.
void format_duration(uint32_t seconds, char *out, size_t size);

// « 62 % » : arrondi au pour-cent le plus proche, sans plafond à 100.
void format_percent(float used, char *out, size_t size);

// « 2 371 / 6 000 » : unités consommées et incluses, milliers séparés par
// une espace.
void format_count(uint32_t count, uint32_t limit, char *out, size_t size);

}  // namespace beacon
