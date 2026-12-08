idf_component_register(SRCS "main.c" INCLUDE_DIRS "."
    REQUIRES esp_lcd esp_driver_gpio esp_driver_ledc esp_driver_i2c esp_driver_uart esp_driver_usb_serial_jtag vfs esp_psram esp_timer)
