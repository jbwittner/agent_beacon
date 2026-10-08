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

  // Message plein écran : posé ou retiré par n'importe quelle ligne.
  if (message.clearHostMessage && hasHostMessage_) dismiss_host_message();
  if (message.hasHostMessage) {
    hostMessage_ = message.hostMessage;
    hasHostMessage_ = true;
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
    // Ses notifications : les événements de l'hôte s'appliquent à la file.
    for (size_t i = 0; i < message.cleared.count; i++) remove_notice(message.cleared.seqs[i]);
    for (size_t i = 0; i < message.notices.count; i++) add_notice(provider, message.notices.items[i], nowMs);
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

bool notice_before(const QueuedNotice &a, const QueuedNotice &b, uint32_t nowMs) {
  if (a.notice.kind != b.notice.kind) return a.notice.kind < b.notice.kind;
  return a.since_s(nowMs) > b.since_s(nowMs);
}

void BeaconState::add_notice(Provider provider, const Notice &notice, uint32_t nowMs) {
  for (size_t i = 0; i < noticeCount_; i++) {
    if (notices_[i].notice.seq == notice.seq) return;  // déjà en file
  }
  const QueuedNotice added = {provider, notice, nowMs};
  if (noticeCount_ < kNoticeQueueSize) {
    notices_[noticeCount_++] = added;
  } else {
    // File pleine : la dernière à s'afficher est oubliée, la nouvelle
    // comprise.
    size_t last = 0;
    for (size_t i = 1; i < noticeCount_; i++) {
      if (notice_before(notices_[last], notices_[i], nowMs)) last = i;
    }
    if (notice_before(notices_[last], added, nowMs)) return;
    notices_[last] = added;
  }
  if (!chimePending_ || notice.kind < chimeKind_) chimeKind_ = notice.kind;
  chimePending_ = true;
  revision_++;
}

void BeaconState::remove_notice(uint32_t seq) {
  for (size_t i = 0; i < noticeCount_; i++) {
    if (notices_[i].notice.seq != seq) continue;
    for (size_t j = i + 1; j < noticeCount_; j++) notices_[j - 1] = notices_[j];
    noticeCount_--;
    revision_++;
    return;
  }
}

void BeaconState::dismiss_notice(uint32_t seq) { remove_notice(seq); }

void BeaconState::dismiss_host_message() {
  if (!hasHostMessage_) return;
  hasHostMessage_ = false;
  revision_++;
}

bool BeaconState::take_chime(NoticeKind &kind) {
  if (!chimePending_) return false;
  kind = chimeKind_;
  chimePending_ = false;
  return true;
}

// #11 : après une perte de liaison, rien de ce qui a été reçu avant ne doit
// réapparaître comme actuel.
void BeaconState::forget_everything() {
  for (ProviderQuotas &q : quotas_) q = ProviderQuotas();
  for (PendingMeasure &p : pending_) p = PendingMeasure();
  for (AgentCount &a : agents_) a = AgentCount();
  // Les notifications aussi : l'hôte ne les renvoie pas.
  noticeCount_ = 0;
  hasHostMessage_ = false;
  chimePending_ = false;
  revision_++;
}

}  // namespace beacon
