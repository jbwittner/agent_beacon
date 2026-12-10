// chime.h — carillons des notifications, sans matériel : les notes de chaque
// sorte et un générateur d'échantillons 16 bits mono que le firmware écrit
// en I2S par morceaux. Même ordre d'urgence que les bips du rond v1.4.0 :
// permission la plus marquée (trois notes montantes), question un cran en
// dessous (deux notes montantes), échec grave (deux notes descendantes),
// fin brève et discrète (une note courte). Sorte inconnue : silence.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string_view>
#include <vector>

namespace beacon {

// Note : une note sinusoïdale de `ms` millisecondes, suivie de `gap_ms` de
// silence avant la note suivante (rien après la dernière).
struct Note {
  uint16_t hz;
  uint16_t ms;
  uint16_t gap_ms;
};

// Montée et descente de chaque note (rampe linéaire), pour ne pas claquer.
constexpr uint32_t kChimeRampMs = 5;

// chime_notes : le carillon d'une sorte de notification (« permission »,
// « question », « failed », « done ») ; vide pour une sorte inconnue.
std::vector<Note> chime_notes(std::string_view kind);

// ChimePlayer : échantillons d'un carillon, par morceaux, sans allocation
// dans fill (la tâche audio du firmware l'appelle en boucle).
class ChimePlayer {
 public:
  ChimePlayer(uint32_t sample_rate, int16_t amplitude);

  // start : commence le carillon de `kind` ; remplace celui en cours. Sorte
  // inconnue : rien à jouer.
  void start(std::string_view kind);
  // fill : écrit au plus n échantillons dans out, rend le nombre écrit ;
  // 0 quand le carillon est fini.
  size_t fill(int16_t* out, size_t n);
  bool playing() const { return note_ < notes_.size(); }

 private:
  uint32_t rate_;
  int16_t amplitude_;
  std::vector<Note> notes_;
  size_t note_ = 0;    // note en cours
  size_t pos_ = 0;     // échantillon dans la note (puis dans son silence)
  size_t len_ = 0;     // échantillons de la note
  size_t gap_ = 0;     // échantillons du silence qui suit
  double phase_ = 0;   // phase du sinus, en radians
  void enter(size_t i);
};

}  // namespace beacon
