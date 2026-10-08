#pragma once
/* État du Beacon : liaison et derniers quotas reçus.
 *
 * Code pur (ni LVGL ni Arduino) : le temps est passé en paramètre, ce qui
 * permet de tester sur le Mac des scénarios de plusieurs minutes en un
 * instant. Toutes les durées utilisent millis() / SDL_GetTicks() côté appelant
 * et des soustractions non signées : le retour à zéro du compteur (49 jours)
 * est sans effet.
 *
 * Règles appliquées (voir docs/decisions.md) :
 *  - un message quota remplace entièrement l'instantané du fournisseur (#4) ;
 *  - perte de liaison : les quotas sont effacés, rien n'est restauré à la
 *    reprise (#11) ;
 *  - à la reprise, « en attente de données » jusqu'au prochain quota (#11) ;
 *  - notifications d'agents : une file, alimentée par les événements de
 *    l'hôte (apparue, levée), vidée par un tap à la fois et à la perte de
 *    liaison.
 *
 * Chaque fournisseur (Claude, Copilot) a son instantané et sa mesure prévue :
 * l'écran montre celui que l'utilisateur a choisi (#6).
 */
#include <stdint.h>
#include "core/model.h"
#include "core/protocol.h"

namespace beacon {

// Sans ligne valide pendant ce délai, la liaison est considérée perdue.
// L'hôte envoie au moins un message (ou un battement `{}`) toutes les 10 s.
constexpr uint32_t kLinkTimeoutMs = 30000;

enum class LinkStatus : uint8_t {
  Disconnected,  // jamais rien reçu, ou plus rien depuis kLinkTimeoutMs
  WaitingData,   // l'hôte parle, mais aucun quota reçu depuis la (re)connexion
  Active,        // au moins un quota reçu depuis la (re)connexion
};

// Une fenêtre telle que reçue, datée par l'horloge locale.
struct WindowState {
  QuotaWindow report;
  uint32_t receivedAtMs = 0;

  // Secondes restantes avant le reset ; 0 une fois l'échéance atteinte.
  // N'a de sens que si report.resetKnown.
  uint32_t reset_remaining_s(uint32_t nowMs) const;

  // Vrai quand le reset annoncé est passé : la valeur reçue décrit alors une
  // fenêtre terminée et ne doit plus être présentée comme actuelle.
  bool reset_passed(uint32_t nowMs) const;
};

// Derniers quotas d'un fournisseur.
struct ProviderQuotas {
  bool received = false;  // au moins un instantané depuis la (re)connexion
  bool isTest = false;
  SourceStatus status = SourceStatus::Ok;  // hors Ok : état dédié à la place des quotas
  bool ageKnown = false;
  uint32_t ageS = 0;  // âge à la réception
  bool nextKnown = false;
  uint32_t nextInS = 0;  // attente avant la prochaine mesure, à la réception
  uint32_t receivedAtMs = 0;

  // Âge de la mesure à `nowMs` (n'a de sens que si ageKnown).
  uint32_t age_s(uint32_t nowMs) const { return ageS + (nowMs - receivedAtMs) / 1000; }

  // Secondes avant la prochaine mesure prévue ; 0 une fois l'échéance
  // passée (n'a de sens que si nextKnown).
  uint32_t next_in_s(uint32_t nowMs) const {
    uint32_t elapsedS = (nowMs - receivedAtMs) / 1000;
    return elapsedS >= nextInS ? 0 : nextInS - elapsedS;
  }
  WindowState fiveHour;  // Claude
  WindowState sevenDay;  // Claude
  WindowState month;     // Copilot
};

// Mesure prévue par un hôte qui n'a encore rien mesuré pour un fournisseur,
// annoncée dans ses battements : « En attente de données » dit alors quand
// elle arrivera.
struct PendingMeasure {
  bool known = false;
  uint32_t nextInS = 0;  // à la réception
  uint32_t receivedAtMs = 0;

  // Secondes avant la mesure ; 0 une fois l'échéance passée (n'a de sens
  // que si known).
  uint32_t next_in_s(uint32_t nowMs) const {
    uint32_t elapsedS = (nowMs - receivedAtMs) / 1000;
    return elapsedS >= nextInS ? 0 : nextInS - elapsedS;
  }
};

// Notifications d'agents gardées au plus : au-delà, la moins prioritaire
// (la dernière à s'afficher) est oubliée.
constexpr size_t kNoticeQueueSize = 16;

// Notification d'agent en file, datée par l'horloge locale.
struct QueuedNotice {
  Provider provider = Provider::Claude;  // écran de la session
  Notice notice;
  uint32_t receivedAtMs = 0;

  // Durée de l'attente (ou depuis la fin du tour) à `nowMs`.
  uint32_t since_s(uint32_t nowMs) const { return notice.sinceS + (nowMs - receivedAtMs) / 1000; }
};

// Vrai si `a` s'affiche avant `b` : sorte la plus urgente, puis la plus
// ancienne.
bool notice_before(const QueuedNotice &a, const QueuedNotice &b, uint32_t nowMs);

class BeaconState {
 public:
  explicit BeaconState(uint32_t linkTimeoutMs = kLinkTimeoutMs) : linkTimeoutMs_(linkTimeoutMs) {}

  // Une ligne a été décodée avec ParseStatus::Ok : la liaison est vivante et
  // le contenu du message est appliqué.
  void on_message(const Message &message, uint32_t nowMs);

  // À appeler régulièrement. Rend true au moment précis où la liaison est
  // perdue (une seule fois par perte).
  bool tick(uint32_t nowMs);

  LinkStatus link() const;
  const ProviderQuotas &quotas(Provider provider) const;
  const PendingMeasure &pending(Provider provider) const { return pending_[(size_t)provider]; }
  // Agents en cours pour l'outil du fournisseur, d'après la dernière ligne
  // de ce fournisseur.
  const AgentCount &agents(Provider provider) const { return agents_[(size_t)provider]; }
  // Notifications d'agents en file : ajoutées quand l'hôte les pousse,
  // retirées quand il les lève ou par un tap.
  size_t notice_count() const { return noticeCount_; }
  const QueuedNotice &notice(size_t i) const { return notices_[i]; }
  // Tap sur l'écran de notification : retire celle de numéro `seq`.
  void dismiss_notice(uint32_t seq);
  // Son à jouer : vrai si une notification est entrée en file depuis le
  // dernier appel, `kind` = la plus urgente d'entre elles (un seul son pour
  // plusieurs notifications de la même ligne). Une notification déjà en file
  // ou écartée (file pleine) ne sonne pas.
  bool take_chime(NoticeKind &kind);
  // Message plein écran de l'hôte : affiché tant qu'il ne le retire pas
  // (`message` à `null`), qu'un autre ne le remplace pas, ou jusqu'au tap.
  bool has_host_message() const { return hasHostMessage_; }
  const HostMessage &host_message() const { return hostMessage_; }
  void dismiss_host_message();

  // Augmente à chaque changement d'état : permet à l'interface de ne
  // redessiner que si nécessaire.
  uint32_t revision() const { return revision_; }

 private:
  void forget_everything();
  void add_notice(Provider provider, const Notice &notice, uint32_t nowMs);
  void remove_notice(uint32_t seq);

  uint32_t linkTimeoutMs_;
  bool connected_ = false;
  uint32_t lastMessageMs_ = 0;
  ProviderQuotas quotas_[kProviderCount];
  PendingMeasure pending_[kProviderCount];
  AgentCount agents_[kProviderCount];
  QueuedNotice notices_[kNoticeQueueSize];
  size_t noticeCount_ = 0;
  bool hasHostMessage_ = false;
  HostMessage hostMessage_;
  bool chimePending_ = false;
  NoticeKind chimeKind_ = NoticeKind::Done;
  uint32_t revision_ = 0;
};

}  // namespace beacon
