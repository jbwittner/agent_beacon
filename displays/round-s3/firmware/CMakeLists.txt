# Firmware de l'écran rond Waveshare ESP32-S3-Touch-LCD-2.1 : ESP-IDF 6.1.1,
# LVGL 9.5. Compilé par ./dev.sh firmware round-s3 (dossier de build et
# sdkconfig dans .build/firmware-round-s3). La mise en page (../ui) et le
# code commun (../../common) sont ceux du simulateur, compilés tels quels.
cmake_minimum_required(VERSION 3.16)

# Une seule configuration de LVGL, partagée avec le simulateur : lv_conf.h de
# l'écran plutôt que le Kconfig du composant (CONFIG_LV_CONF_SKIP=n).
get_filename_component(ECRAN "${CMAKE_CURRENT_LIST_DIR}/.." ABSOLUTE)

include($ENV{IDF_PATH}/tools/cmake/project.cmake)
idf_build_set_property(COMPILE_DEFINITIONS "LV_CONF_PATH=\"${ECRAN}/lv_conf.h\"" APPEND)
project(agent_beacon_round_s3)
