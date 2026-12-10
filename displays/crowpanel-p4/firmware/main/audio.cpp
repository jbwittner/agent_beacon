// audio.cpp — voir audio.h. Broches V1.2/V1.3 (bsp_audio.h d'Elecrow) :
// LRCK 21, BCLK 22, DOUT 23, pas de MCLK ; commande de l'ampli GPIO 30.
#include "audio.h"

#include <cstring>

#include "chime.h"
#include "driver/gpio.h"
#include "driver/i2s_std.h"
#include "esp_err.h"
#include "freertos/FreeRTOS.h"
#include "freertos/queue.h"
#include "freertos/task.h"

namespace audio {

namespace {

constexpr gpio_num_t kPinWs = GPIO_NUM_21;
constexpr gpio_num_t kPinBclk = GPIO_NUM_22;
constexpr gpio_num_t kPinDout = GPIO_NUM_23;
constexpr gpio_num_t kPinAmp = GPIO_NUM_30;
// Niveau qui allume l'ampli : bas d'après bsp_audio.c (set_Audio_ctrl(true)
// écrit 0), vérifié à l'oreille sur la carte.
constexpr int kAmpOnLevel = 0;
constexpr uint32_t kRate = 16000;
// Volume fixe modéré (pleine échelle : 32767), réglé à l'oreille.
constexpr int16_t kAmplitude = 6000;
constexpr size_t kChunk = 256;  // échantillons mono par écriture (16 ms)

struct Request {
  char kind[16];
};

QueueHandle_t g_queue = nullptr;
i2s_chan_handle_t g_tx = nullptr;

void amp(bool on) { gpio_set_level(kPinAmp, on ? kAmpOnLevel : !kAmpOnLevel); }

// write_stereo : n échantillons mono, recopiés sur les deux voies.
void write_stereo(const int16_t* mono, size_t n) {
  int16_t stereo[kChunk * 2];
  for (size_t i = 0; i < n; ++i) stereo[2 * i] = stereo[2 * i + 1] = mono[i];
  size_t written = 0;
  i2s_channel_write(g_tx, stereo, n * 2 * sizeof(int16_t), &written, portMAX_DELAY);
}

void task(void*) {
  beacon::ChimePlayer player(kRate, kAmplitude);
  int16_t mono[kChunk];
  Request r;
  for (;;) {
    if (xQueueReceive(g_queue, &r, portMAX_DELAY) != pdTRUE) continue;
    player.start(r.kind);
    if (!player.playing()) continue;
    ESP_ERROR_CHECK(i2s_channel_enable(g_tx));
    amp(true);
    size_t n;
    while ((n = player.fill(mono, kChunk)) > 0) write_stereo(mono, n);
    // Silence pour pousser les derniers échantillons hors des tampons DMA
    // avant d'éteindre l'ampli (sinon la fin du carillon est coupée).
    std::memset(mono, 0, sizeof mono);
    for (int i = 0; i < 4; ++i) write_stereo(mono, kChunk);
    amp(false);
    ESP_ERROR_CHECK(i2s_channel_disable(g_tx));
  }
}

}  // namespace

void start() {
  gpio_config_t io = {};
  io.pin_bit_mask = 1ULL << kPinAmp;
  io.mode = GPIO_MODE_OUTPUT;
  ESP_ERROR_CHECK(gpio_config(&io));
  amp(false);

  i2s_chan_config_t chan = I2S_CHANNEL_DEFAULT_CONFIG(I2S_NUM_1, I2S_ROLE_MASTER);
  ESP_ERROR_CHECK(i2s_new_channel(&chan, &g_tx, nullptr));
  i2s_std_config_t cfg = {};
  cfg.clk_cfg = I2S_STD_CLK_DEFAULT_CONFIG(kRate);
  cfg.slot_cfg = I2S_STD_PHILIPS_SLOT_DEFAULT_CONFIG(I2S_DATA_BIT_WIDTH_16BIT, I2S_SLOT_MODE_STEREO);
  cfg.gpio_cfg.mclk = I2S_GPIO_UNUSED;
  cfg.gpio_cfg.bclk = kPinBclk;
  cfg.gpio_cfg.ws = kPinWs;
  cfg.gpio_cfg.dout = kPinDout;
  cfg.gpio_cfg.din = I2S_GPIO_UNUSED;
  ESP_ERROR_CHECK(i2s_channel_init_std_mode(g_tx, &cfg));

  g_queue = xQueueCreate(2, sizeof(Request));
  xTaskCreate(task, "audio", 6144, nullptr, 5, nullptr);
}

bool play(std::string_view kind) {
  if (!g_queue) return false;
  Request r = {};
  std::memcpy(r.kind, kind.data(), kind.size() < sizeof r.kind - 1 ? kind.size() : sizeof r.kind - 1);
  return xQueueSend(g_queue, &r, 0) == pdTRUE;
}

}  // namespace audio
