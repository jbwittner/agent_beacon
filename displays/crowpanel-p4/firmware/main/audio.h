// audio.h — haut-parleur du CrowPanel V1.3 : ampli I2S NS4168, sans codec
// (exemples Elecrow V1.2, bsp_audio). Les carillons des notifications
// (displays/common/chime.*) sont joués par une tâche à part : jamais
// d'attente dans la boucle de l'écran.
#pragma once

#include <string_view>

namespace audio {

// start : I2S1 maître, mode standard, 16 kHz, 16 bits stéréo (le mono
// recopié sur les deux voies), ampli éteint ; tâche de lecture. À appeler
// après board::start (LDO4, domaine analogique, alimenté).
void start();

// play : carillon de la sorte kind (« permission », « question »,
// « failed », « done ») ; ne bloque pas. File de 2 : pleine, le son est
// ignoré et play rend faux (une rafale ne s'accumule pas).
bool play(std::string_view kind);

}  // namespace audio
