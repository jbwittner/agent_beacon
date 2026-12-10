# Code de la carte (main/) + mise en page (displays/round-s3/ui) + code
# commun (displays/common, sans host/ : pty et scénarios sont du poste).
# Même ordre d'inclusion que displays/sim.mk : l'écran, puis le commun.
get_filename_component(ECRAN "${CMAKE_CURRENT_LIST_DIR}/../.." ABSOLUTE)
get_filename_component(COMMUN "${ECRAN}/../common" ABSOLUTE)
file(GLOB UI_SRC "${ECRAN}/ui/*.cpp" "${ECRAN}/ui/fonts/*.c")
file(GLOB COMMUN_SRC "${COMMUN}/*.cpp" "${COMMUN}/ui/*.cpp")

idf_component_register(
    SRCS "main.cpp" "board.cpp" "serial.cpp" ${UI_SRC} ${COMMUN_SRC}
    INCLUDE_DIRS "." "${ECRAN}" "${COMMUN}"
    REQUIRES esp_lcd esp_driver_gpio esp_driver_ledc esp_driver_i2c esp_driver_spi esp_driver_usb_serial_jtag
             esp_psram esp_timer efuse log)
