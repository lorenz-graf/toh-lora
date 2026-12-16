// TOH LoRa listen test (RP2040-Zero + Waveshare Core1262-868M "SX1262 LoRa Node (HF)").
//
// Listens on the two common EU mesh settings and prints every packet it hears. It transmits ONLY when the phone
// asks for it (the app's Ping: a packet the phone builds, sent on the Meshtastic setting). Prints every
// packet it hears over USB serial (115200), and flashes the Zero's RGB LED:
//   Meshtastic EU_868 LongFast  869.525 MHz, BW 250 kHz, SF11, CR 4/5, sync word 0x2B   -> green flash
//   MeshCore   EU/UK (Narrow)   869.618 MHz, BW 62.5 kHz, SF8,  CR 4/8, sync word 0x12   -> blue flash
//   packet with CRC error (something heard, but damaged)                                 -> yellow flash
//   radio not found / init failed                                                        -> red blinking
//   sending a ping for the phone                                                         -> magenta
// While listening the LED glows dim in the colour of the current setting (green / blue).
// Once a valid packet was heard, it adds a heartbeat (double blink every 1.5 s) until reset: green = Meshtastic
// heard, blue = MeshCore heard, cyan = both. So a glance shows the test worked, even without serial.
//
// Default: Meshtastic only (the phone app can switch to MeshCore or alternating). Serial commands (send a single letter):
//   m = Meshtastic only, c = MeshCore only, a = alternate, s = summary now, h = help
//
// Wiring (Zero label -> module back label): 1 CS, 2 CLK, 3 MOSI, 4 MISO, 5 RESET, 6 BUSY, 27 RXEN, 14 DIO1,
// jumper TXEN <-> DIO2 on the module (DIO2 drives the TX side of the antenna switch, as on Waveshare's RP2040-LoRa),
// Zero 3V3 -> 3V3, GND -> all four GND pads. ANT empty; GP0, 7, 8 unused. Antenna on the u.FL socket BEFORE power.
// Layout drawing: renders/breadboard.png (Zero rows 1-9, module rows 11-18, labels up, turned 180 degrees).
// TOH bus (the DevKit's wiring): SDA -> 26, SCL -> 15, plus 28 -> 26 and 29 -> 15 (second I2C block answers 0x50
// with the memory-chip image toh_image.h from scripts/make_toh_image.py: vendor 0x0002, product 0x0003, PO = true,
// so the phone keeps the 5 V on and the radio keeps listening while the app is closed).
//
// I2C registers (address 0x42): write [reg, data...] / write [reg] then read; the pointer auto-increments, except
// on the record port 0x22.
//   0x00-0x05  R   "TOHL", firmware version major, minor
//   0x06-0x09  R   uptime in ms (uint32 LE, snapshot when the pointer is set to 0x00-0x09)
//   0x10       R   current setting: 0 Meshtastic LongFast, 1 MeshCore EU Narrow
//   0x11       R   mode: 0 alternate every 5 min, 1 Meshtastic only, 2 MeshCore only
//   0x12-0x13  R   records written since start (uint16 LE, wraps); record n = packet n (0-based)
//   0x14       R   radio: 1 OK (TCXO 1.8 V), 2 OK (crystal), 0x80 init failed, 0 starting
//   0x18       W   command: 1 Meshtastic only, 2 MeshCore only, 3 alternate, 4 reset TX buffer,
//                   5 send the TX buffer (switches to the Meshtastic setting first and listens there for echoes;
//                     in "MeshCore only" mode it goes back to MeshCore ECHO_MS after sending)
//   0x19       RW  transmit power, dBm (int8, -9..22, default 10)
//   0x1A       R   transmit state: 0 never sent, 1 sending, 2 sent, 0x80 failed
//   0x1B-0x1C  R   bytes in the TX buffer (uint16 LE);  0x1D-0x1E  R  their sum (uint16 LE)
//   0x30       W   TX port: appends bytes to the TX buffer (max 255)
//   0x20-0x21  W   select record n (uint16 LE); rewinds the port
//   0x22       R   record port: the selected record's bytes, then zeros. The last RING records are kept.
// Record: n u16, setting u8, flags u8 (bit0 CRC error), RSSI i16 dBm, SNR i8 (dB x4), 0, time u32 (uptime ms),
//         payload length u8, payload, checksum u8 (sum of all previous bytes mod 256).
//
// Build: arduino-cli lib install RadioLib "Adafruit NeoPixel"
//        arduino-cli compile --fqbn rp2040:rp2040:waveshare_rp2040_zero --output-dir ../../build/fw listen-fw

#include <SPI.h>
#include <RadioLib.h>
#include <Adafruit_NeoPixel.h>
#include <hardware/i2c.h>
#include <hardware/gpio.h>
#include "toh_image.h"

const char *FW_VERSION = "0.1";
const uint8_t VER_MAJOR = 0, VER_MINOR = 1;

const uint8_t PIN_CS = 1, PIN_SCK = 2, PIN_MOSI = 3, PIN_MISO = 4, PIN_RESET = 5, PIN_BUSY = 6,
              PIN_RXEN = 27, PIN_DIO1 = 14, PIN_LED = 16;

SX1262 radio = new Module(PIN_CS, PIN_DIO1, PIN_RESET, PIN_BUSY, SPI);
Adafruit_NeoPixel led(1, PIN_LED, NEO_RGB + NEO_KHZ800);

// ---------------- I2C target for the phone (core 1), copied from the TOH IR firmware ----------------
const uint8_t ADDR = 0x42, PIN_SDA = 26, PIN_SCL = 15, CHIP_ADDR = 0x50, PIN_CHIP_SDA = 28, PIN_CHIP_SCL = 29;
#define I2C_HW i2c1
#define I2C_CHIP i2c0
const uint8_t REG_UPTIME = 0x06, REG_SETTING = 0x10, REG_MODE = 0x11, REG_HEAD = 0x12, REG_RADIO = 0x14,
              REG_CMD = 0x18, REG_TXPOWER = 0x19, REG_TXSTATE = 0x1A, REG_TXLEN = 0x1B, REG_TXSUM = 0x1D,
              REG_SEL = 0x20, REG_PORT = 0x22, REG_TXPORT = 0x30;
const uint8_t CMD_TXRESET = 4, CMD_SEND = 5;
const int RING = 32, REC_MAX = 272;
volatile uint8_t regs[256];
volatile uint8_t recs[RING][REC_MAX];
volatile uint16_t recLen[RING];
volatile uint16_t selRec = 0, recPos = 0;
volatile uint8_t pendingMode = 0, pendingSend = 0;   // separate, so a mode change and a ping can't overwrite each other
volatile uint8_t txBuf[255];
volatile uint16_t txLen = 0, txSum = 0;

static void __not_in_flash_func(snapshotUptime)() {
  uint32_t t = millis();
  for (int i = 0; i < 4; i++) regs[REG_UPTIME + i] = (t >> (8 * i)) & 0xFF;
}
static uint8_t chipImage[256];
static void __not_in_flash_func(chipPoll)(i2c_hw_t *c, uint8_t &cptr) {
  uint32_t raw = c->raw_intr_stat;
  if (raw & I2C_IC_RAW_INTR_STAT_TX_ABRT_BITS) (void)c->clr_tx_abrt;
  if (raw & I2C_IC_RAW_INTR_STAT_RD_REQ_BITS) { c->data_cmd = chipImage[cptr++]; (void)c->clr_rd_req; }
  while (c->status & I2C_IC_STATUS_RFNE_BITS) {
    uint32_t dc = c->data_cmd;
    if (dc & I2C_IC_DATA_CMD_FIRST_DATA_BYTE_BITS) cptr = dc & 0xFF;
  }
  if (raw & I2C_IC_RAW_INTR_STAT_STOP_DET_BITS) (void)c->clr_stop_det;
  if (raw & I2C_IC_RAW_INTR_STAT_START_DET_BITS) (void)c->clr_start_det;
  if (raw & I2C_IC_RAW_INTR_STAT_RESTART_DET_BITS) (void)c->clr_restart_det;
}
static void __not_in_flash_func(i2cTargetLoop)() {
  i2c_hw_t *h = I2C_HW->hw, *c = I2C_CHIP->hw;
  uint8_t ptr = 0, cptr = 0;
  for (;;) {
    chipPoll(c, cptr);
    uint32_t raw = h->raw_intr_stat;
    if (raw & I2C_IC_RAW_INTR_STAT_TX_ABRT_BITS) (void)h->clr_tx_abrt;   // first: see the IR firmware's header
    if (raw & I2C_IC_RAW_INTR_STAT_RD_REQ_BITS) {
      uint8_t v;
      if (ptr == REG_PORT) { int sl = selRec % RING; v = recPos < recLen[sl] ? recs[sl][recPos++] : 0; }
      else v = regs[ptr++];
      h->data_cmd = v;
      (void)h->clr_rd_req;
    }
    while (h->status & I2C_IC_STATUS_RFNE_BITS) {
      uint32_t dc = h->data_cmd;
      uint8_t v = dc & 0xFF;
      if (dc & I2C_IC_DATA_CMD_FIRST_DATA_BYTE_BITS) {
        ptr = v;
        if (ptr <= REG_UPTIME + 3) snapshotUptime();
      } else {
        if (ptr == REG_SEL) { selRec = (selRec & 0xFF00) | v; recPos = 0; }
        else if (ptr == REG_SEL + 1) { selRec = (selRec & 0x00FF) | (uint16_t)v << 8; recPos = 0; }
        else if (ptr == REG_CMD) {
          if (v == CMD_TXRESET) { txLen = 0; txSum = 0; regs[REG_TXLEN] = regs[REG_TXLEN + 1] = regs[REG_TXSUM] = regs[REG_TXSUM + 1] = 0; }
          else if (v == CMD_SEND) pendingSend = 1;
          else pendingMode = v;
        }
        else if (ptr == REG_TXPOWER) regs[REG_TXPOWER] = v;
        else if (ptr == REG_TXPORT) {
          if (txLen < sizeof txBuf) { txBuf[txLen++] = v; txSum += v; }
          regs[REG_TXLEN] = txLen & 0xFF; regs[REG_TXLEN + 1] = txLen >> 8;
          regs[REG_TXSUM] = txSum & 0xFF; regs[REG_TXSUM + 1] = txSum >> 8;
        }
        if (ptr != REG_PORT && ptr != REG_TXPORT) ptr++;
      }
    }
    if (raw & I2C_IC_RAW_INTR_STAT_STOP_DET_BITS) (void)h->clr_stop_det;
    if (raw & I2C_IC_RAW_INTR_STAT_START_DET_BITS) (void)h->clr_start_det;
    if (raw & I2C_IC_RAW_INTR_STAT_RESTART_DET_BITS) (void)h->clr_restart_det;
  }
}
void setup1() {
  memcpy(chipImage, TOH_IMAGE, sizeof chipImage);   // into RAM: the poll loop must not wait on flash
  i2c_init(I2C_CHIP, 1000000);
  i2c_set_slave_mode(I2C_CHIP, true, CHIP_ADDR);
  gpio_set_function(PIN_CHIP_SDA, GPIO_FUNC_I2C);
  gpio_set_function(PIN_CHIP_SCL, GPIO_FUNC_I2C);
  i2c_init(I2C_HW, 1000000);
  i2c_set_slave_mode(I2C_HW, true, ADDR);
  gpio_set_function(PIN_SDA, GPIO_FUNC_I2C);
  gpio_set_function(PIN_SCL, GPIO_FUNC_I2C);
  gpio_pull_up(PIN_SDA);
  gpio_pull_up(PIN_SCL);
  i2cTargetLoop();
}
void loop1() {}

uint16_t recCount = 0;
// Store one received packet for the phone. The head register changes last, so a record is complete once listed.
void storeRecord(int setting, bool crcErr, float rssi, float snr, const uint8_t *b, size_t n) {
  if (n > 255) n = 255;
  int sl = recCount % RING;
  uint8_t tmp[REC_MAX];
  int16_t r = (int16_t)lroundf(rssi);
  int q = (int)lroundf(snr * 4); if (q > 127) q = 127; if (q < -128) q = -128;
  uint32_t t = millis();
  size_t k = 0;
  tmp[k++] = recCount & 0xFF; tmp[k++] = recCount >> 8;
  tmp[k++] = setting; tmp[k++] = crcErr ? 1 : 0;
  tmp[k++] = r & 0xFF; tmp[k++] = (uint16_t)r >> 8;
  tmp[k++] = (uint8_t)(int8_t)q; tmp[k++] = 0;
  for (int i = 0; i < 4; i++) tmp[k++] = (t >> (8 * i)) & 0xFF;
  tmp[k++] = n;
  for (size_t i = 0; i < n; i++) tmp[k++] = b[i];
  uint8_t sum = 0;
  for (size_t i = 0; i < k; i++) sum += tmp[i];
  tmp[k++] = sum;
  recLen[sl] = 0;                                   // reader sees zeros while the slot is rewritten
  for (size_t i = 0; i < k; i++) recs[sl][i] = tmp[i];
  recLen[sl] = k;
  recCount++;
  regs[REG_HEAD] = recCount & 0xFF; regs[REG_HEAD + 1] = recCount >> 8;
}

struct Profile {
  const char *name;
  uint32_t freqHz, bwHz;
  uint8_t sf, cr, sync;
  uint16_t preamble;
  uint8_t r, g, b;       // LED colour
};
const Profile PROFILES[2] = {
  {"Meshtastic LongFast", 869525000, 250000, 11, 5, 0x2B, 16, 0, 255, 0},
  {"MeshCore EU Narrow",  869618000,  62500,  8, 8, 0x12, 16, 0, 60, 255},
};
const uint32_t ECHO_MS = 15000;   // after a ping: stay on Meshtastic this long to hear echoes
uint32_t echoUntil = 0;
enum Mode { ALTERNATE, ONLY_MESHTASTIC, ONLY_MESHCORE };
Mode mode = ONLY_MESHTASTIC;   // default: Meshtastic, the more common mesh in the EU
int cur = 0;
const uint32_t DWELL_MS = 5UL * 60 * 1000, SUMMARY_MS = 10UL * 60 * 1000;
uint32_t profileSince = 0, lastSummary = 0, flashUntil = 0;

volatile bool rxFlag = false;
void onIrq(void) { rxFlag = true; }

// statistics
uint32_t pkts[2] = {0, 0}, crcErrs[2] = {0, 0}, listenMs[2] = {0, 0};
const int MAX_NODES = 64;
struct Node { uint8_t proto; uint32_t id; uint32_t count; float bestRssi; char name[24]; };
Node nodes[MAX_NODES];
int nNodes = 0;

void setLed(uint8_t r, uint8_t g, uint8_t b) { led.setPixelColor(0, led.Color(r, g, b)); led.show(); }
void idleLed() { const Profile &p = PROFILES[cur]; setLed(p.r / 25, p.g / 25, p.b / 25); }
bool heard[2] = {false, false};      // a valid packet was received on this setting since reset
int8_t beatState = -1;               // last heartbeat LED state, to update the LED only on changes
void heartbeat() {
  if (!heard[0] && !heard[1]) return;
  uint32_t t = millis() % 1500;
  int8_t on = (t < 90 || (t >= 220 && t < 310)) ? 1 : 0;
  if (on == beatState) return;
  beatState = on;
  if (!on) idleLed();
  else if (heard[0] && heard[1]) setLed(0, 160, 160);   // cyan: both
  else if (heard[0]) setLed(0, 180, 0);                  // green: Meshtastic
  else setLed(0, 40, 200);                               // blue: MeshCore
}
void flash(uint8_t r, uint8_t g, uint8_t b) { setLed(r, g, b); flashUntil = millis() + 300; }

void stamp() {
  uint32_t s = millis() / 1000;
  Serial.printf("[%02lu:%02lu:%02lu] ", s / 3600, (s / 60) % 60, s % 60);
}

void fail(const char *what, int code) {
  regs[REG_RADIO] = 0x80;
  stamp(); Serial.printf("ERROR: %s failed, code %d\n", what, code);
  while (true) {                      // red blinking forever, keep reporting
    setLed(80, 0, 0); delay(300); setLed(0, 0, 0); delay(300);
    static uint32_t last = 0;
    if (millis() - last > 5000) { last = millis(); Serial.printf("ERROR: %s failed, code %d (check wiring)\n", what, code); }
  }
}

void applyProfile(int i) {
  uint32_t now = millis();
  listenMs[cur] += now - profileSince;
  cur = i; profileSince = now;
  regs[REG_SETTING] = i;
  const Profile &p = PROFILES[i];
  int st;
  radio.standby();
  if ((st = radio.setFrequency(p.freqHz)) != RADIOLIB_ERR_NONE) fail("setFrequency", st);
  if ((st = radio.setBandwidth(p.bwHz)) != RADIOLIB_ERR_NONE) fail("setBandwidth", st);
  if ((st = radio.setSpreadingFactor(p.sf)) != RADIOLIB_ERR_NONE) fail("setSpreadingFactor", st);
  if ((st = radio.setCodingRate(p.cr)) != RADIOLIB_ERR_NONE) fail("setCodingRate", st);
  if ((st = radio.setSyncWord(p.sync)) != RADIOLIB_ERR_NONE) fail("setSyncWord", st);
  if ((st = radio.setPreambleLength(p.preamble)) != RADIOLIB_ERR_NONE) fail("setPreambleLength", st);
  if ((st = radio.startReceive()) != RADIOLIB_ERR_NONE) fail("startReceive", st);
  stamp(); Serial.printf("listening: %s (%.3f MHz, BW %.1f kHz, SF%u, CR 4/%u)\n",
                         p.name, p.freqHz / 1e6, p.bwHz / 1e3, p.sf, p.cr);
  idleLed();
}

struct Node *noteNode(uint8_t proto, uint32_t id, float rssi, const char *name) {
  for (int i = 0; i < nNodes; i++)
    if (nodes[i].proto == proto && nodes[i].id == id) {
      nodes[i].count++;
      if (rssi > nodes[i].bestRssi) nodes[i].bestRssi = rssi;
      if (name && name[0]) strlcpy(nodes[i].name, name, sizeof nodes[i].name);
      return &nodes[i];
    }
  if (nNodes >= MAX_NODES) return nullptr;
  Node &n = nodes[nNodes++];
  n.proto = proto; n.id = id; n.count = 1; n.bestRssi = rssi;
  strlcpy(n.name, name ? name : "", sizeof n.name);
  return &n;
}

uint32_t le32(const uint8_t *b) { return b[0] | (uint32_t)b[1] << 8 | (uint32_t)b[2] << 16 | (uint32_t)b[3] << 24; }
uint32_t be32(const uint8_t *b) { return (uint32_t)b[0] << 24 | (uint32_t)b[1] << 16 | (uint32_t)b[2] << 8 | b[3]; }

// Meshtastic over-the-air header (16 bytes, not encrypted): to, from, id (all LE), flags, channel hash, next hop, relay.
void printMeshtastic(const uint8_t *b, size_t n, float rssi) {
  if (n < 16) { Serial.printf("short packet (%u bytes)", (unsigned)n); return; }
  uint32_t to = le32(b), from = le32(b + 4), id = le32(b + 8);
  uint8_t flags = b[12], hopLimit = flags & 7, hopStart = (flags >> 5) & 7;
  Serial.printf("from !%08lx to ", (unsigned long)from);
  if (to == 0xFFFFFFFF) Serial.print("all"); else Serial.printf("!%08lx", (unsigned long)to);
  Serial.printf("  id %08lx  hops %u", (unsigned long)id, hopStart >= hopLimit ? hopStart - hopLimit : 0);
  if (flags & 0x10) Serial.print("  via MQTT");
  Serial.printf("  ch %02x  relay %02x", b[13], b[15]);
  Node *nd = noteNode(0, from, rssi, nullptr);
  if (nd && nd->count == 1) Serial.print("  NEW NODE");
}

// MeshCore packet: header byte (route type bits 0-1, payload type bits 2-5), optional 4-byte transport codes,
// path length + path, payload. Adverts are not encrypted: public key, timestamp, signature, app data (flags, name).
// Best-effort decoding: if the layout doesn't fit, only the header is shown.
void printMeshCore(const uint8_t *b, size_t n, float rssi) {
  static const char *ROUTE[] = {"transport-flood", "flood", "direct", "transport-direct"};
  static const char *TYPE[] = {"REQ", "RESPONSE", "TXT_MSG", "ACK", "ADVERT", "GRP_TXT", "GRP_DATA", "ANON_REQ",
                               "PATH", "TRACE", "MULTIPART", "CONTROL", "type12", "type13", "type14", "RAW_CUSTOM"};
  if (n < 2) { Serial.printf("short packet (%u bytes)", (unsigned)n); return; }
  uint8_t h = b[0], route = h & 3, type = (h >> 2) & 15;
  size_t i = 1;
  if (route == 0 || route == 3) i += 4;
  if (i >= n) { Serial.printf("%s %s (truncated)", TYPE[type], ROUTE[route]); return; }
  uint8_t pl = b[i++];
  size_t hops = pl & 0x3F, pathBytes = hops * ((pl >> 6) + 1);
  if (i + pathBytes > n) { hops = pl; pathBytes = pl; }          // older encoding: plain byte count
  Serial.printf("%s  %s, %u hops", TYPE[type], ROUTE[route], (unsigned)hops);
  i += pathBytes;
  if (type != 4 || i + 32 + 4 + 64 + 1 > n) { noteNode(1, 0xFFFFFFFF, rssi, nullptr); return; }
  const uint8_t *key = b + i;
  size_t a = i + 32 + 4 + 64;
  uint8_t flags = b[a++];
  static const char *KIND[] = {"?", "companion", "repeater", "room server", "sensor"};
  uint8_t kind = flags & 0x0F;
  if (flags & 0x10) a += 8;          // location (not printed)
  if (flags & 0x20) a += 2;
  if (flags & 0x40) a += 2;
  char name[24] = "";
  if ((flags & 0x80) && a < n) {
    size_t len = n - a; if (len > sizeof name - 1) len = sizeof name - 1;
    for (size_t k = 0; k < len; k++) name[k] = (b[a + k] >= 32 && b[a + k] < 127) ? b[a + k] : '?';
    name[len] = 0;
  }
  uint32_t id = be32(key);
  Serial.printf("  %s \"%s\" key %08lx", kind <= 4 ? KIND[kind] : "?", name, (unsigned long)id);
  Node *nd = noteNode(1, id, rssi, name);
  if (nd && nd->count == 1) Serial.print("  NEW NODE");
}

// Send the packet the phone put in the TX buffer, on the Meshtastic setting, then listen again.
void sendTx() {
  uint8_t b[255];
  uint16_t n = txLen;
  if (n == 0 || n > sizeof b) return;
  for (int i = 0; i < n; i++) b[i] = txBuf[i];
  regs[REG_TXSTATE] = 1;
  if (cur != 0) applyProfile(0);                  // pings are Meshtastic; in alternate mode this restarts its 5 min
  int8_t p = (int8_t)regs[REG_TXPOWER];
  if (p < -9) p = -9;
  if (p > 22) p = 22;
  int st = radio.setOutputPower(p);
  if (st == RADIOLIB_ERR_NONE) {
    setLed(255, 0, 255);
    st = radio.transmit(b, n);
  }
  rxFlag = false;                                  // the TX-done interrupt is not a received packet
  radio.startReceive();
  echoUntil = millis() + ECHO_MS;                  // listen for echoes on Meshtastic, then back (MeshCore only mode)
  regs[REG_TXSTATE] = st == RADIOLIB_ERR_NONE ? 2 : 0x80;
  stamp(); Serial.printf("SENT %u bytes at %d dBm: %s\n", n, p, st == RADIOLIB_ERR_NONE ? "ok" : "FAILED");
  if (st != RADIOLIB_ERR_NONE) Serial.printf("  code %d\n", st);
  flash(255, 0, 255);
}

void summary() {
  listenMs[cur] += millis() - profileSince; profileSince = millis();
  stamp(); Serial.println("---- summary ----");
  for (int p = 0; p < 2; p++)
    Serial.printf("  %-20s listened %3lu min, packets %lu, CRC errors %lu\n", PROFILES[p].name,
                  (unsigned long)(listenMs[p] / 60000), (unsigned long)pkts[p], (unsigned long)crcErrs[p]);
  if (!nNodes) Serial.println("  no nodes heard yet");
  for (int i = 0; i < nNodes; i++) {
    const Node &nd = nodes[i];
    if (nd.id == 0xFFFFFFFF) Serial.printf("  MeshCore (unidentified packets)  %lu packets, best RSSI %.0f dBm\n",
                                           (unsigned long)nd.count, nd.bestRssi);
    else Serial.printf("  %s %s%08lx  %-22s %lu packets, best RSSI %.0f dBm\n", nd.proto ? "MeshCore  " : "Meshtastic",
                       nd.proto ? "key " : "!", (unsigned long)nd.id, nd.name, (unsigned long)nd.count, nd.bestRssi);
  }
  Serial.println("-----------------");
}

void help() {
  Serial.printf("TOH LoRa listen test %s (transmits only when the phone pings)\n", FW_VERSION);
  Serial.println("commands: m = Meshtastic only, c = MeshCore only, a = alternate every 5 min, s = summary, h = help");
}

void setup() {
  // antenna switch: RX side off until RadioLib takes over (RXEN high while receiving; TX side = DIO2, never used here)
  pinMode(PIN_RXEN, OUTPUT); digitalWrite(PIN_RXEN, LOW);
  regs[0] = 'T'; regs[1] = 'O'; regs[2] = 'H'; regs[3] = 'L'; regs[4] = VER_MAJOR; regs[5] = VER_MINOR;
  regs[REG_TXPOWER] = 10;
  led.begin(); setLed(20, 20, 20);
  Serial.begin(115200);
  uint32_t t0 = millis();
  while (!Serial && millis() - t0 < 3000) delay(10);   // wait briefly for a serial monitor, then run anyway
  help();

  SPI.setSCK(PIN_SCK); SPI.setTX(PIN_MOSI); SPI.setRX(PIN_MISO);
  SPI.begin();
  radio.setRfSwitchPins(PIN_RXEN, RADIOLIB_NC);

  // The module has a TCXO powered from DIO3 (Waveshare wiki; Meshtastic's Core1262 variant uses 1.8 V).
  // If that fails, retry with the plain crystal setting.
  const Profile &p = PROFILES[0];
  ConfigLoRa_t cfg;
  cfg.frequency = p.freqHz; cfg.bandwidth = p.bwHz; cfg.spreadingFactor = p.sf; cfg.codingRate = p.cr;
  cfg.syncWord = p.sync; cfg.power = -9; cfg.preambleLength = p.preamble;   // power only matters for sending: never used
  radio.tcxoVoltage = RadioLibTCXOVoltage_t::Voltage1V8;
  int st = radio.begin(cfg);
  if (st != RADIOLIB_ERR_NONE) {
    stamp(); Serial.printf("init with TCXO 1.8 V failed (code %d), retrying without TCXO\n", st);
    radio.tcxoVoltage = RadioLibTCXOVoltage_t::VoltageNone;
    st = radio.begin(cfg);
    if (st != RADIOLIB_ERR_NONE) fail("radio init", st);
    stamp(); Serial.println("radio OK (without TCXO)"); regs[REG_RADIO] = 2;
  } else { stamp(); Serial.println("radio OK (TCXO 1.8 V)"); regs[REG_RADIO] = 1; }
  if ((st = radio.setCRC(2)) != RADIOLIB_ERR_NONE) fail("setCRC", st);
  if ((st = radio.setDio2AsRfSwitch(true)) != RADIOLIB_ERR_NONE) fail("setDio2AsRfSwitch", st);
  if ((st = radio.setCurrentLimit(140)) != RADIOLIB_ERR_NONE) fail("setCurrentLimit", st);   // enough for 22 dBm
  radio.setIrqAction(onIrq);
  profileSince = millis();
  applyProfile(0);
  lastSummary = millis();
}

void loop() {
  if (rxFlag) {
    rxFlag = false;
    uint8_t buf[256];
    size_t len = radio.getPacketLength();
    if (len > sizeof buf) len = sizeof buf;
    int st = radio.readData(buf, len);
    float rssi = radio.getRSSI(), snr = radio.getSNR();
    int32_t ferr = radio.getFrequencyError();
    stamp();
    if (st == RADIOLIB_ERR_NONE) {
      pkts[cur]++;
      heard[cur] = true;
      storeRecord(cur, false, rssi, snr, buf, len);
      Serial.print(cur == 0 ? "MESHTASTIC  " : "MESHCORE    ");
      if (cur == 0) printMeshtastic(buf, len, rssi); else printMeshCore(buf, len, rssi);
      Serial.printf("  len %u  RSSI %.0f dBm  SNR %.1f dB  freq err %ld Hz\n", (unsigned)len, rssi, snr, (long)ferr);
      if (cur == 0) flash(0, 255, 0); else flash(0, 60, 255);
    } else if (st == RADIOLIB_ERR_CRC_MISMATCH) {
      crcErrs[cur]++;
      storeRecord(cur, true, rssi, snr, buf, len);
      Serial.printf("%s  CRC error (damaged packet)  RSSI %.0f dBm  SNR %.1f dB\n", PROFILES[cur].name, rssi, snr);
      flash(255, 160, 0);
    } else {
      Serial.printf("read failed, code %d\n", st);
    }
  }

  if (flashUntil && (int32_t)(millis() - flashUntil) >= 0) { flashUntil = 0; idleLed(); beatState = -1; }
  if (!flashUntil) heartbeat();

  if (mode == ALTERNATE && millis() - profileSince >= DWELL_MS) applyProfile(cur ^ 1);
  if (millis() - lastSummary >= SUMMARY_MS) { lastSummary = millis(); summary(); }

  uint8_t pc = pendingMode;
  if (pc) {
    pendingMode = 0;
    echoUntil = 0;
    if (pc == 1) { mode = ONLY_MESHTASTIC; applyProfile(0); }
    else if (pc == 2) { mode = ONLY_MESHCORE; applyProfile(1); }
    else if (pc == 3) { mode = ALTERNATE; stamp(); Serial.println("alternating every 5 min"); }
  }
  if (pendingSend) { pendingSend = 0; sendTx(); }
  if (echoUntil && (int32_t)(millis() - echoUntil) >= 0) {
    echoUntil = 0;
    if (mode == ONLY_MESHCORE && cur != 1) applyProfile(1);
  }
  regs[REG_MODE] = mode == ALTERNATE ? 0 : mode == ONLY_MESHTASTIC ? 1 : 2;

  while (Serial.available()) {
    char c = Serial.read();
    if (c == 'm') { mode = ONLY_MESHTASTIC; applyProfile(0); }
    else if (c == 'c') { mode = ONLY_MESHCORE; applyProfile(1); }
    else if (c == 'a') { mode = ALTERNATE; stamp(); Serial.println("alternating every 5 min"); }
    else if (c == 's') summary();
    else if (c == 'h' || c == '?') help();
  }
}
