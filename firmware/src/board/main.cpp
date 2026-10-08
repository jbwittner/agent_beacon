/* Agent Beacon – point d'entrée de la carte Waveshare ESP32-S3-Touch-LCD-2.1.
 *
 * Ce fichier ne fait que démarrer le matériel et brancher le port série USB
 * sur l'application (app/). Les pilotes de board/drivers/ viennent de la démo
 * 01_LVGL_Arduino de Waveshare et restent inchangés.
 *
 * Fils d'exécution :
 *  - loop() (cœur 1) : port série, application et LVGL. Tout appel LVGL doit
 *    rester sur cette tâche.
 *  - Driver_Loop (cœur 0) : IMU, RTC et batterie, hérités de la démo.
 *  - Buzzer_Loop (cœur 0) : joue les bips des notifications sur EXIO8.
 */
#include <Arduino.h>
#include <esp_app_desc.h>
#include "app/app.h"
#include "app/platform.h"
#include "drivers/BAT_Driver.h"
#include "drivers/Gyro_QMI8658.h"
#include "drivers/LVGL_Driver.h"
#include "drivers/RTC_PCF85063.h"
#include "drivers/SD_Card.h"
#include "drivers/TCA9554PWR.h"

// ---------------------------------------------------------------------------
// Services fournis à l'application
// ---------------------------------------------------------------------------

namespace beacon {

uint32_t platform_now_ms() {
  return millis();
}

void platform_send_line(const char *line) {
  Serial.println(line);
}

// Motifs en attente du buzzer : au-delà, les suivants sont ignorés.
static QueueHandle_t gChimes = nullptr;

void platform_chime(const Chime &chime) {
  if (gChimes != nullptr) xQueueSend(gChimes, &chime, 0);
}

}  // namespace beacon

// ---------------------------------------------------------------------------
// Pilotes de la démo Waveshare
// ---------------------------------------------------------------------------

// Buzzer (EXIO8, marche/arrêt) : sa propre tâche sur le cœur 0, pour que la
// durée des bips ne dépende pas du rendu LVGL du cœur 1. Elle est seule à
// écrire sur l'extension d'E/S après le démarrage ; Wire sérialise ses
// échanges avec ceux de Driver_Loop.
static void Buzzer_Loop(void *parameter) {
  beacon::Chime chime;
  while (1) {
    if (xQueueReceive(beacon::gChimes, &chime, portMAX_DELAY) != pdTRUE) continue;
    for (uint8_t i = 0; i < chime.count && i < beacon::kChimeMaxBeeps; i++) {
      if (i > 0) vTaskDelay(pdMS_TO_TICKS(beacon::kChimeGapMs));
      Set_EXIO(EXIO_PIN8, High);
      vTaskDelay(pdMS_TO_TICKS(chime.onMs[i]));
      Set_EXIO(EXIO_PIN8, Low);
    }
    vTaskDelay(pdMS_TO_TICKS(beacon::kChimeGapMs));  // deux motifs restent distincts
  }
}

static void Driver_Loop(void *parameter) {
  while (1) {
    QMI8658_Loop();
    RTC_Loop();
    BAT_Get_Volts();
    vTaskDelay(pdMS_TO_TICKS(100));
  }
}

// L'extension d'E/S TCA9554PWR pilote les lignes de contrôle de l'écran, du
// tactile, de la carte SD et le buzzer : elle doit être prête avant eux.
static void Driver_Init() {
  Flash_test();
  BAT_Init();
  I2C_Init();
  TCA9554PWR_Init(0x00);
  Set_EXIO(EXIO_PIN8, Low);  // buzzer éteint
  PCF85063_Init();
  QMI8658_Init();

  xTaskCreatePinnedToCore(Driver_Loop, "Other Driver task", 4096, NULL, 3, NULL, 0);
  beacon::gChimes = xQueueCreate(4, sizeof(beacon::Chime));
  xTaskCreatePinnedToCore(Buzzer_Loop, "Buzzer task", 2048, NULL, 3, NULL, 0);
}

// Annonce la fin du démarrage, avec l'empreinte du firmware : elle change à
// chaque modification du code, ce qui permet de vérifier que la carte tourne
// bien la dernière version téléversée (comparer avec ./dev.sh version).
static void announce_ready() {
  char sha[9];
  esp_app_get_elf_sha256(sha, sizeof(sha));
  char line[48];
  snprintf(line, sizeof(line), "# pret (protocole 5, firmware %s)", sha);
  beacon::platform_send_line(line);
}

// ---------------------------------------------------------------------------
// Arduino
// ---------------------------------------------------------------------------

// Tampon de réception USB : 256 octets par défaut. L'hôte envoie une ligne
// par fournisseur d'un coup (jusqu'à 1 535 octets chacune) pendant que loop()
// dessine l'écran : au-delà, les octets sont perdus et la ligne tronquée est
// ignorée (« InvalidInput »).
constexpr size_t kSerialRxBufferSize = 8192;

void setup() {
  Serial.setRxBufferSize(kSerialRxBufferSize);  // avant begin()
  Serial.begin(115200);
  Driver_Init();
  LCD_Init();  // si l'écran est réinitialisé plus tard, réinitialiser aussi la carte SD
  SD_Init();   // doit être appelé après LCD_Init()
  Lvgl_Init();

  beacon::app_init();
  announce_ready();
}

void loop() {
  while (Serial.available()) {
    beacon::app_feed((char)Serial.read());
  }
  beacon::app_tick();
  Lvgl_Loop();
  vTaskDelay(pdMS_TO_TICKS(5));
}
