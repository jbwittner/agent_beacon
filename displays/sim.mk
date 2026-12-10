# sim.mk — compilation d'un simulateur graphique d'écran (LVGL + SDL2) sur le
# poste, appelée par ./dev.sh (sim, captures) : jamais à la main, jamais pour
# une carte (les firmwares passent par idf.py).
#
# Variables données par dev.sh :
#   ECRAN       dossier de l'écran (displays/crowpanel-p4) : lv_conf.h, ui/, sim/
#   LVGL        sources de LVGL (.cache/lvgl/lvgl-<version>, téléchargées par dev.sh)
#   SORTIE      dossier de compilation (.build/sim-<écran>) ; dev.sh y écrit
#               version.h (version du dépôt, réécrit seulement s'il change)
#   PROGRAMME   exécutable produit
#   SDL_CFLAGS, SDL_LIBS   sortie de sdl2-config
#
# LVGL est compilé une fois en bibliothèque (recompilée si lv_conf.h change),
# sans avertissements : ce n'est pas notre code. Notre code (écran, commun,
# simulateur) l'est avec -Wall -Wextra -Werror, comme les tests de
# displays/common. Dépendances des en-têtes suivies par -MMD.

CC ?= cc
CXX ?= c++

LV_CONF := $(ECRAN)/lv_conf.h
COMMUN := displays/common

DEFINES := -DLV_CONF_INCLUDE_SIMPLE -DBEACON_SIM
INCLUDES := -I$(ECRAN) -I$(LVGL) -I$(COMMUN) -I$(SORTIE)

LVGL_SRC := $(shell find $(LVGL)/src -name '*.c')
LVGL_OBJ := $(patsubst $(LVGL)/%.c,$(SORTIE)/lvgl/%.o,$(LVGL_SRC))
LVGL_LIB := $(SORTIE)/liblvgl.a

APP_C := $(wildcard $(ECRAN)/ui/fonts/*.c)
APP_CXX := $(wildcard $(ECRAN)/ui/*.cpp) $(wildcard $(ECRAN)/sim/*.cpp) \
	$(COMMUN)/json.cpp $(COMMUN)/protocol.cpp $(COMMUN)/link.cpp $(COMMUN)/pager.cpp $(COMMUN)/mascot_pose.cpp $(COMMUN)/owl_pose.cpp $(COMMUN)/saver.cpp $(COMMUN)/detail_state.cpp $(COMMUN)/clock.cpp $(COMMUN)/beeps.cpp $(COMMUN)/tui_text.cpp $(COMMUN)/alert.cpp \
	$(COMMUN)/host/pty_port.cpp $(COMMUN)/host/scenario.cpp $(COMMUN)/host/lvgl_sim.cpp $(wildcard $(COMMUN)/ui/*.cpp)
APP_OBJ := $(patsubst %.c,$(SORTIE)/app/%.o,$(APP_C)) $(patsubst %.cpp,$(SORTIE)/app/%.o,$(APP_CXX))

$(PROGRAMME): $(APP_OBJ) $(LVGL_LIB)
	$(CXX) -o $@ $(APP_OBJ) $(LVGL_LIB) $(SDL_LIBS)

$(LVGL_LIB): $(LVGL_OBJ)
	@rm -f $@
	@ar rcs $@ $(LVGL_OBJ)

$(SORTIE)/lvgl/%.o: $(LVGL)/%.c $(LV_CONF)
	@mkdir -p $(@D)
	@$(CC) -O2 -w $(DEFINES) $(INCLUDES) $(SDL_CFLAGS) -c $< -o $@

$(SORTIE)/app/%.o: %.c $(LV_CONF)
	@mkdir -p $(@D)
	$(CC) -O2 -w $(DEFINES) $(INCLUDES) -c $< -o $@

$(SORTIE)/app/%.o: %.cpp $(LV_CONF)
	@mkdir -p $(@D)
	$(CXX) -std=c++17 -O1 -Wall -Wextra -Werror -MMD -MP $(DEFINES) $(INCLUDES) $(SDL_CFLAGS) -c $< -o $@

-include $(APP_OBJ:.o=.d)
