# Firmware du CrowPanel 10.1" (ESP32-P4) : ESP-IDF 6.1.1, LVGL 9.5.
# Compilé par ./dev.sh firmware crowpanel-p4 (dossier de build et sdkconfig
# dans .build/firmware-crowpanel-p4). La mise en page (../ui) et le code
# commun (../../common) sont ceux du simulateur, compilés tels quels.
cmake_minimum_required(VERSION 3.16)

# Une seule configuration de LVGL, partagée avec le simulateur : lv_conf.h de
# l'écran plutôt que le Kconfig du composant (CONFIG_LV_CONF_SKIP=n).
get_filename_component(ECRAN "${CMAKE_CURRENT_LIST_DIR}/.." ABSOLUTE)

include($ENV{IDF_PATH}/tools/cmake/project.cmake)
idf_build_set_property(COMPILE_DEFINITIONS "LV_CONF_PATH=\"${ECRAN}/lv_conf.h\"" APPEND)
# Mesure des performances : BEACON_PERF=1 ./dev.sh firmware|flash crowpanel-p4
# (dev.sh passe toujours -D BEACON_PERF=0 ou 1 : le cache cmake ne garde pas
# l'ancien réglage). Moniteur de LVGL en mode journal, voir lv_conf.h.
if(BEACON_PERF)
  idf_build_set_property(COMPILE_DEFINITIONS "BEACON_PERF" APPEND)
endif()
project(agent_beacon_crowpanel_p4)
