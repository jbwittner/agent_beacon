// json.h — lecture et écriture JSON minimales pour le protocole des
// afficheurs (protocol/README.md), sans dépendance : même code sur le Mac
// (tests, simulateurs) et sur les cartes (ESP-IDF n'embarque plus cJSON).
//
// parse construit un arbre complet (un message du serveur fait au plus
// quelques dizaines de Kio) ; le JSON est lu strictement (texte invalide =
// message invalide), la tolérance du protocole (champs inconnus ignorés) est
// dans protocol.cpp. Les chaînes gardent leurs octets UTF-8 tels quels ; les
// échappements \uXXXX sont convertis en UTF-8 (paire de substitution
// comprise, une moitié seule devient U+FFFD).
#pragma once

#include <cstdint>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

namespace beacon::json {

enum class Type : uint8_t { Null, Bool, Number, String, Array, Object };

// Profondeur d'imbrication au-delà de laquelle parse refuse le texte (pile
// bornée sur la carte).
constexpr int kMaxDepth = 32;

// Value : une valeur JSON. Seul le membre de son type a un sens.
struct Value {
  Type type = Type::Null;
  bool boolean = false;
  double number = 0;
  std::string text;                                    // String
  std::vector<Value> items;                            // Array
  std::vector<std::pair<std::string, Value>> members;  // Object, dans l'ordre du texte

  // find : membre key d'un objet (le dernier si la clé est répétée, comme
  // le serveur en Go) ; nullptr si absent ou si la valeur n'est pas un objet.
  const Value* find(std::string_view key) const;

  // integer : vrai si la valeur est un nombre entier représentable sur 64
  // bits ; out reçoit sa valeur.
  bool integer(int64_t& out) const;
};

// parse : document JSON complet (espaces autour permis) dans out. Faux si le
// texte n'est pas du JSON valide ou dépasse kMaxDepth niveaux ; out est
// alors indéterminé.
bool parse(std::string_view text, Value& out);

// quote : ajoute à out la chaîne s entre guillemets, avec ", \ et les
// caractères de contrôle échappés ; le reste (UTF-8, <, >, &) tel quel.
void quote(std::string& out, std::string_view s);

}  // namespace beacon::json
