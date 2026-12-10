// serial.h — la liaison série avec le serveur : UART0, relié au Mac par le
// pont CH340K (1A86:7522), 115 200 bauds. Le journal (ESP_LOG, log()) et
// les lignes du protocole partagent ce port : tout sort par lignes entières,
// sous un seul verrou (LineOut de displays/common), pour qu'une ligne du
// protocole ne soit jamais coupée par une ligne du journal.
#pragma once

#include <cstddef>
#include <string_view>

namespace serial {

// start : pilote UART (tampon de réception de 64 Kio : un instantané de
// 32 Kio met ≈ 2,8 s à arriver), journal d'ESP-IDF redirigé ici.
void start();

// read : octets reçus, sans attendre ; 0 si rien.
size_t read(char* buf, size_t n);

// write_line : une ligne du protocole (saut de ligne compris), d'un seul
// tenant ; faux si l'UART l'a refusée.
bool write_line(std::string_view line);

// log : une ligne de journal ASCII, préfixée « # » (format printf, saut de
// ligne ajouté).
void log(const char* format, ...) __attribute__((format(printf, 1, 2)));

}  // namespace serial
