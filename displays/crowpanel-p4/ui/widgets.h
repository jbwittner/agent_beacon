// widgets.h — petits outils de mise en page partagés par les pages du
// CrowPanel : conteneurs sans défilement (les glissements doivent atteindre
// l'écran), étiquettes, recherches dans l'instantané.
#pragma once

#include <lvgl.h>

#include <string>
#include <string_view>

#include "mascot_pose.h"
#include "protocol.h"

namespace beacon::crowpanel {

// box : conteneur nu (sans style, sans défilement, non cliquable).
lv_obj_t* box(lv_obj_t* parent);

// label : étiquette d'une police et d'une couleur ; width > 0 : une seule
// ligne de cette largeur, coupée par « … ».
lv_obj_t* label(lv_obj_t* parent, const lv_font_t* font, lv_color_t color, const std::string& text, int width = 0);

// join : parts non vides séparées par « · ».
std::string join(std::initializer_list<std::string_view> parts);

const Quota* quota_for(const Snapshot& s, std::string_view provider);
const Agent* agent_for(const Snapshot& s, std::string_view provider);
// mood_for : humeur de la mascotte d'un fournisseur.
Mood mood_for(const Snapshot& s, std::string_view provider);

// session_title : le titre d'une session, sinon son nom, sinon son id.
const std::string& session_title(const Session& x);

// state_color : couleur de l'état d'une session.
lv_color_t state_color(std::string_view state);

}  // namespace beacon::crowpanel
