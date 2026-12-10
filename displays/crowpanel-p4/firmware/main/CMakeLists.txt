# Code de la carte (main/) + mise en page (displays/crowpanel-p4/ui) + code
# commun (displays/common, sans host/ : pty et scénarios sont du poste).
# Même ordre d'inclusion que displays/sim.mk : l'écran, puis le commun.
get_filename_component(ECRAN "${CMAKE_CURRENT_LIST_DIR}/../.." ABSOLUTE)
get_filename_component(COMMUN "${ECRAN}/../common" ABSOLUTE)
file(GLOB UI_SRC "${ECRAN}/ui/*.cpp" "${ECRAN}/ui/fonts/*.c")
file(GLOB COMMUN_SRC "${COMMUN}/*.cpp" "${COMMUN}/ui/*.cpp")

idf_component_register(
    SRCS "main.cpp" "board.cpp" "serial.cpp" "audio.cpp" ${UI_SRC} ${COMMUN_SRC}
    INCLUDE_DIRS "." "${ECRAN}" "${COMMUN}"
    REQUIRES esp_lcd esp_driver_gpio esp_driver_ledc esp_driver_i2c esp_driver_uart esp_driver_i2s
             esp_psram esp_timer efuse log)

# La macro ESP_LCD_TOUCH_IO_I2C_GT911_CONFIG du composant n'initialise pas
# tous les champs : avertissement d'IDF changé en erreur en C++.
set_source_files_properties(board.cpp audio.cpp PROPERTIES COMPILE_OPTIONS "-Wno-missing-field-initializers")
