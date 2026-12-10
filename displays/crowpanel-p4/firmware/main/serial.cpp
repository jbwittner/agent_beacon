// serial.cpp — voir serial.h.
#include "serial.h"

#include <cstdarg>
#include <cstdio>

#include "driver/uart.h"
#include "esp_log.h"
#include "freertos/FreeRTOS.h"
#include "freertos/semphr.h"
#include "line_out.h"

namespace serial {

namespace {

constexpr uart_port_t kPort = UART_NUM_0;
constexpr int kRxBuffer = 64 * 1024;
constexpr int kTxBuffer = 8 * 1024;
constexpr size_t kMaxLogLine = 512;

SemaphoreHandle_t g_lock = nullptr;
beacon::LineOut g_log(kMaxLogLine);  // journal d'ESP-IDF et log() : lignes entières

// emit (verrou tenu) : une ligne complète vers l'UART, sans attendre la fin
// de l'envoi (tampon d'émission).
void emit(std::string_view line) { uart_write_bytes(kPort, line.data(), line.size()); }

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
  // L'UART0 est déjà la console d'ESP-IDF (115 200 bauds) : on y pose le
  // pilote pour lire sans bloquer et écrire par un tampon.
  ESP_ERROR_CHECK(uart_driver_install(kPort, kRxBuffer, kTxBuffer, 0, nullptr, 0));
  esp_log_set_vprintf(log_vprintf);
}

size_t read(char* buf, size_t n) {
  int got = uart_read_bytes(kPort, buf, n, 0);
  return got > 0 ? size_t(got) : 0;
}

bool write_line(std::string_view line) {
  if (xSemaphoreTake(g_lock, portMAX_DELAY) != pdTRUE) return false;
  int n = uart_write_bytes(kPort, line.data(), line.size());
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
