// hello.h — ce que le rond annonce au serveur dans son hello, le même sur la
// carte et dans le simulateur fenêtre : rubriques qu'il sait afficher
// (quotas, agents, notifications ; sessions pour la page Agents, demandes
// pour leurs comptes à rebours), 16 384 octets par instantané, ne répond pas
// aux permissions, joue des sons. Seuls l'identifiant (tiré de l'adresse MAC
// sur la carte) et la version du firmware changent.
#pragma once

#include <string>
#include <utility>

#include "protocol.h"

namespace beacon::round_s3 {

constexpr size_t kMaxBytes = 16384;

inline Hello hello(std::string id, std::string firmware) {
  return Hello{std::move(id),
               "round-s3",
               std::move(firmware),
               false,
               true,
               {"quotas", "agents", "notifications", "requests", "sessions"},
               kMaxBytes};
}

}  // namespace beacon::round_s3
