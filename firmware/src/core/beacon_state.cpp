#include "core/beacon_state.h"

namespace beacon {

uint32_t WindowState::reset_remaining_s(uint32_t nowMs) const {
  uint32_t elapsedS = (nowMs - receivedAtMs) / 1000;
  return elapsedS >= report.resetInS ? 0 : report.resetInS - elapsedS;
}

bool WindowState::reset_passed(uint32_t nowMs) const {
  return report.resetKnown && reset_remaining_s(nowMs) == 0;
}

void BeaconState::on_message(const Message &message, uint32_t nowMs) {
  lastMessageMs_ = nowMs;
  if (!connected_) {
    connected_ = true;  // (re)connexion : on passe en attente de données
    revision_++;
  }

  // Chaque ligne d'un fournisseur dit ce que l'hôte sait de ses agents (rien :
  // inconnu). Une ligne sans fournisseur lisible n'en dit rien.
  if (message.hasQuota || message.pendingValid) {
    const Provider provider = message.hasQuota ? message.quota.provider : message.pendingProvider;
    AgentCount &agents = agents_[(size_t)provider];
    if (message.agents.known != agents.known || message.agents.busy != agents.busy) {
      agents = message.agents;
      revision_++;
    }
  }

  if (message.hasQuota) {
    // Instantané complet : une fenêtre absente du message devient inconnue,
    // même si un message précédent l'avait fournie.
    ProviderQuotas &q = quotas_[(size_t)message.quota.provider];
    q.received = true;
    q.isTest = message.quota.isTest;
    q.status = message.quota.status;
    q.ageKnown = message.quota.ageKnown;
    q.ageS = message.quota.ageS;
    q.nextKnown = message.quota.nextKnown;
    q.nextInS = message.quota.nextInS;
    q.receivedAtMs = nowMs;
    q.fiveHour = {message.quota.fiveHour, nowMs};
    q.sevenDay = {message.quota.sevenDay, nowMs};
    q.month = {message.quota.month, nowMs};
    revision_++;
  } else if (message.pendingValid) {
    // Battement : il dit à chaque fois ce que l'hôte sait de la prochaine
    // mesure du fournisseur (rien pour `{}`). Révision seulement si
    // l'échéance bouge.
    PendingMeasure &pending = pending_[(size_t)message.pendingProvider];
    const bool visible = message.nextKnown != pending.known ||
                         (message.nextKnown && message.nextInS != pending.next_in_s(nowMs));
    pending = {message.nextKnown, message.nextInS, nowMs};
    if (visible) revision_++;
  }
}

bool BeaconState::tick(uint32_t nowMs) {
  if (!connected_ || nowMs - lastMessageMs_ <= linkTimeoutMs_) return false;
  connected_ = false;
  forget_everything();
  return true;
}

LinkStatus BeaconState::link() const {
  if (!connected_) return LinkStatus::Disconnected;
  for (const ProviderQuotas &q : quotas_) {
    if (q.received) return LinkStatus::Active;
  }
  return LinkStatus::WaitingData;
}

const ProviderQuotas &BeaconState::quotas(Provider provider) const {
  return quotas_[(size_t)provider];
}

// #11 : après une perte de liaison, rien de ce qui a été reçu avant ne doit
// réapparaître comme actuel.
void BeaconState::forget_everything() {
  for (ProviderQuotas &q : quotas_) q = ProviderQuotas();
  for (PendingMeasure &p : pending_) p = PendingMeasure();
  for (AgentCount &a : agents_) a = AgentCount();
  revision_++;
}

}  // namespace beacon
