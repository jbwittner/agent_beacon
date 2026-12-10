// serial.cpp — voir serial.h.
#include "serial.h"

#include <cstdarg>
#include <cstdio>

#include "driver/usb_serial_jtag.h"
#include "esp_log.h"
#include "freertos/FreeRTOS.h"
#include "freertos/semphr.h"
#include "line_out.h"

namespace serial {

namespace {

constexpr uint32_t kRxBuffer = 32 * 1024;
constexpr uint32_t kTxBuffer = 16 * 1024;
constexpr size_t kMaxLogLine = 512;
// Une ligne du protocole attend un peu de place dans le tampon d'émission ;
// le journal jamais (sans lecteur, il serait perdu de toute façon).
constexpr TickType_t kLineWait = pdMS_TO_TICKS(50);

SemaphoreHandle_t g_lock = nullptr;
beacon::LineOut g_log(kMaxLogLine);  // journal d'ESP-IDF et log() : lignes entières

// emit (verrou tenu) : une ligne de journal, tout ou rien, sans attendre.
void emit(std::string_view line) { usb_serial_jtag_write_bytes(line.data(), line.size(), 0); }

// log_vprintf : remplace la sortie du journal d'ESP-IDF ; les morceaux
// d'une même ligne sont rassemblés avant d'être écrits.
int log_vprintf(const char* format, va_list args) {
  char buf[kMaxLogLine];
  int n = std::vsnprintf(buf, sizeof buf, format, args);
  if (n <= 0) return n;
  size_t len = size_t(n) < sizeof buf ? size_t(n) : sizeof buf - 1;
  if (xSemaphoreTake(g_lock, portMAX_DELAY) == pdTRUE) {
    g_log.add(std::string_view(buf, len), emit);
    xSemaphoreGive(g_lock);
  }
  return n;
}

}  // namespace

void start() {
  g_lock = xSemaphoreCreateMutex();
  usb_serial_jtag_driver_config_t cfg = USB_SERIAL_JTAG_DRIVER_CONFIG_DEFAULT();
  cfg.rx_buffer_size = kRxBuffer;
  cfg.tx_buffer_size = kTxBuffer;
  ESP_ERROR_CHECK(usb_serial_jtag_driver_install(&cfg));
  esp_log_set_vprintf(log_vprintf);
}

size_t read(char* buf, size_t n) {
  int got = usb_serial_jtag_read_bytes(buf, n, 0);
  return got > 0 ? size_t(got) : 0;
}

bool write_line(std::string_view line) {
  if (xSemaphoreTake(g_lock, portMAX_DELAY) != pdTRUE) return false;
  int n = usb_serial_jtag_write_bytes(line.data(), line.size(), kLineWait);
  xSemaphoreGive(g_lock);
  return n == int(line.size());
}

void log(const char* format, ...) {
  char buf[kMaxLogLine];
  buf[0] = '#';
  buf[1] = ' ';
  va_list args;
  va_start(args, format);
  int n = std::vsnprintf(buf + 2, sizeof buf - 3, format, args);
  va_end(args);
  if (n < 0) return;
  size_t len = 2 + (size_t(n) < sizeof buf - 3 ? size_t(n) : sizeof buf - 4);
  buf[len++] = '\n';
  if (xSemaphoreTake(g_lock, portMAX_DELAY) == pdTRUE) {
    g_log.add(std::string_view(buf, len), emit);
    xSemaphoreGive(g_lock);
  }
}

}  // namespace serial
