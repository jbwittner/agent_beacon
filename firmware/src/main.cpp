/* Objet quotas – V1 pilotée par USB
 * Basé sur la démo 01_LVGL_Arduino de Waveshare (ESP32-S3-Touch-LCD-2.1).
 * Les pilotes de la démo (onglets .h/.cpp) restent inchangés.
 *
 * Interface et protocole : ui.cpp (partagé avec le simulateur, sim/).
 * Ici : initialisation de la carte et branchement du port série.
 */
#include <Arduino.h>
#include "Wireless.h"
#include "Gyro_QMI8658.h"
#include "RTC_PCF85063.h"
#include "SD_Card.h"
#include "LVGL_Driver.h"
#include "LVGL_Example.h"
#include "BAT_Driver.h"
#include "ui.h"

// ---------------------------------------------------------------------------
// Port série
// ---------------------------------------------------------------------------

uint32_t ui_now_ms() {
  return millis();
}

void ui_send(const char *line) {
  Serial.println(line);
}

// Lecture non bloquante
static void read_serial() {
  while (Serial.available()) {
    ui_feed((char)Serial.read());
  }
  ui_tick();
}

// ---------------------------------------------------------------------------
// Pilotes de la démo Waveshare (inchangés)
// ---------------------------------------------------------------------------

void Driver_Loop(void *parameter)
{
  while (1)
  {
    QMI8658_Loop();
    RTC_Loop();
    BAT_Get_Volts();
    vTaskDelay(pdMS_TO_TICKS(100));
  }
}

void Driver_Init()
{
  Flash_test();
  BAT_Init();
  I2C_Init();
  TCA9554PWR_Init(0x00);
  Set_EXIO(EXIO_PIN8, Low);   // buzzer éteint
  PCF85063_Init();
  QMI8658_Init();

  xTaskCreatePinnedToCore(Driver_Loop, "Other Driver task", 4096, NULL, 3, NULL, 0);
}

void setup()
{
  Serial.begin(115200);
  // Wireless_Test2();  // scan Wi-Fi de la démo : inutile ici
  Driver_Init();
  LCD_Init();   // si l'écran est réinitialisé plus tard, réinitialiser aussi la carte SD
  SD_Init();    // doit être appelé après LCD_Init()
  Lvgl_Init();

  ui_build();
  Serial.println("# pret");
}

void loop()
{
  read_serial();
  Lvgl_Loop();
  vTaskDelay(pdMS_TO_TICKS(5));
}
