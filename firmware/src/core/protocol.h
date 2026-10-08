#pragma once
/* Protocole série hôte → Beacon : découpage en lignes et décodage JSON.
 *
 * Spécification complète (contrat partagé avec le lot 2, #13) :
 * docs/protocole.md. Ce module ne fait que traduire du texte en `Message` ;
 * il ne décide rien de l'affichage et ne garde aucun état entre deux lignes.
 */
#include <stddef.h>
#include "core/model.h"

namespace beacon {

// Longueur maximale d'une ligne, sans le retour à la ligne : les quotas et
// jusqu'à kMaxNotices notifications avec leurs textes.
constexpr size_t kMaxLineLength = 1535;

// Accumule les caractères reçus jusqu'à une fin de ligne (\n ou \r).
// Une ligne trop longue est jetée entière, jusqu'à sa fin de ligne : on ne
// tente jamais d'interpréter un morceau de message.
class LineAssembler {
 public:
  enum class Result {
    Pending,   // ligne en cours, rien à faire
    Line,      // ligne complète disponible dans line() / length()
    Overflow,  // ligne trop longue terminée : elle a été ignorée
  };

  Result feed(char c);

  // Valides uniquement juste après un feed() qui a rendu Result::Line.
  const char *line() const { return buf_; }
  size_t length() const { return len_; }

 private:
  char buf_[kMaxLineLength + 1] = {};
  size_t len_ = 0;
  bool complete_ = false;     // la ligne précédente a été rendue : repartir de zéro
  bool overflowing_ = false;  // on jette les caractères jusqu'à la fin de ligne
};

// Taille du texte de diagnostic, terminateur compris.
constexpr size_t kDiagnosticSize = 96;

// Contenu d'une ligne décodée. Un message sans quota (battement `{}`) est
// valide : il prouve seulement que la liaison est vivante.
struct Message {
  bool hasQuota = false;
  QuotaReport quota;

  // `next_in_s` à la racine (battement d'un hôte encore sans mesure) :
  // secondes avant la mesure qu'il a prévue pour `pendingProvider` (clé
  // `provider` à la racine, Claude si absente). Ignoré dans un message
  // quota, qui porte le sien.
  bool nextKnown = false;
  uint32_t nextInS = 0;
  Provider pendingProvider = Provider::Claude;
  // Faux si la ligne ne parle d'aucun fournisseur (fournisseur inconnu à la
  // racine, ligne `show` ou `message` seule) : elle ne dit alors rien des mesures prévues
  // ni des agents.
  bool pendingValid = true;

  // `agents` à la racine : agents en cours pour le fournisseur de la ligne
  // (`quota.provider`, sinon `provider` à la racine). Absent : inconnu.
  AgentCount agents;

  // `notif` à la racine : notifications d'agents apparues, du même
  // fournisseur que `agents`. Absente : aucune.
  NoticeList notices;
  // `notif_clear` à la racine : numéros des notifications levées. Absente :
  // aucune.
  NoticeClears cleared;

  // `show` à la racine : fournisseur que l'hôte demande d'afficher, comme un
  // appui qui le choisirait (démonstration…). Absent ou invalide : rien.
  bool showKnown = false;
  Provider show = Provider::Claude;

  // `message` à la racine : message plein écran à afficher (`hostMessage`)
  // ou, à `null`, à retirer (`clearHostMessage`). Absent : rien ne change.
  bool hasHostMessage = false;
  bool clearHostMessage = false;
  HostMessage hostMessage;

  // Explication lisible quand tout ou partie de la ligne a été ignorée
  // (champ invalide, ancien format…). Vide si tout a été compris.
  char diagnostic[kDiagnosticSize] = {};
};

enum class ParseStatus {
  Ok,           // objet JSON valide ; le contenu peut tout de même être vide
  InvalidJson,  // texte illisible : la ligne est entièrement ignorée
  NotAnObject,  // JSON valide mais pas un objet : ligne ignorée
};

// Décode une ligne (sans son retour à la ligne). `out` est réinitialisé.
// Seul Ok prouve que l'hôte parle le protocole : c'est ce statut qui compte
// pour la détection de liaison, même si le message ne contient rien d'utile.
ParseStatus parse_message(const char *json, size_t length, Message &out);

}  // namespace beacon
