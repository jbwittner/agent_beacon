// hello.h — ce que le CrowPanel annonce au serveur dans son hello, le même
// sur la carte et dans le simulateur fenêtre : rubriques qu'il sait
// afficher (pas quota_history depuis S32 : les courbes restent sur le Mac),
// 32 768 octets par instantané (≈ 2,8 s à 115 200 bauds), peut répondre aux
// permissions, joue des sons. Seuls l'identifiant (tiré de
// l'adresse MAC sur la carte) et la version du firmware changent.
#pragma once

#include <string>
#include <utility>

#include "protocol.h"

namespace beacon::crowpanel {

constexpr size_t kMaxBytes = 32768;

inline Hello hello(std::string id, std::string firmware) {
  return Hello{std::move(id),
               "crowpanel-p4",
               std::move(firmware),
               true,
               true,
               {"quotas", "agents", "tools", "notifications", "requests", "sessions", "session_focus"},
               kMaxBytes};
}

}  // namespace beacon::crowpanel
