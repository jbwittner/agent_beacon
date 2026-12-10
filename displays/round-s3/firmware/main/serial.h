// serial.h — la liaison série avec le serveur : l'USB natif de l'ESP32-S3
// (Serial/JTAG, 303A:1001), sans pont ni pilote sur le Mac. Le journal
// (ESP_LOG, log()) et les lignes du protocole partagent ce port : tout sort
// par lignes entières, sous un seul verrou (LineOut de displays/common), pour
// qu'une ligne du protocole ne soit jamais coupée par une ligne du journal.
#pragma once

#include <cstddef>
#include <string_view>

namespace serial {

// start : pilote USB Serial/JTAG (tampon de réception de 32 Kio : un
// instantané fait au plus 16 Kio), journal d'ESP-IDF redirigé ici.
void start();

// read : octets reçus, sans attendre ; 0 si rien.
size_t read(char* buf, size_t n);

// write_line : une ligne du protocole (saut de ligne compris), d'un seul
// tenant ; faux si elle n'a pas pu partir entière (personne ne lit le port :
// le tampon d'émission est plein).
bool write_line(std::string_view line);

// log : une ligne de journal ASCII, préfixée « # » (format printf, saut de
// ligne ajouté) ; perdue si personne ne lit le port.
void log(const char* format, ...) __attribute__((format(printf, 1, 2)));

}  // namespace serial
