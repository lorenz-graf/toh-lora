# TOH LoRa

LoRa for the Jolla Phone 2026: an SX1262 radio on a TOH ("The Other Half") back cover, and the **LoRa** app that shows the Meshtastic and MeshCore nodes the cover hears and can ping the mesh.

> [!NOTE]
> **Prototype, receiving works.** Built on the breadboard of the [TOH DevKit](https://github.com/lorenz-graf/toh-devkit); there is no cover model yet. On a drive the cover heard 106 Meshtastic packets in about 40 minutes: 73 intact ones from 48 different nodes, decoded on the phone (names, positions, telemetry, traceroutes). Sending works on the cover's side (the radio reports the ping as sent), but no other node has confirmed hearing it yet. MeshCore listening is built in but not tested yet. Use at your own risk.

## What it does

- **Listens** on Meshtastic EU_868 LongFast (869.525 MHz, 250 kHz, SF11) or MeshCore EU/UK Narrow (869.618 MHz, 62.5 kHz, SF8), or alternates between the two every 5 minutes. Default: Meshtastic only
- **Nodes heard:** every sender with name (when it sent one), signal strength and when it was last heard
- **Packets:** newest first, with RSSI/SNR, hops and the relaying node. Meshtastic packets on the default channel (public key) are decrypted: text messages, node info (names), positions, telemetry, traceroutes. Other channels and direct messages stay encrypted
- **Recording:** every packet and ping goes to `~/.local/share/toh-lora/packets.jsonl` (time, signal, decoded summary, raw bytes), also with the screen off, as long as the phone is on and the cover attached
- **Ping (Meshtastic):** sends a node info ("TOH LoRa test", a random node ID kept in `~/.local/share/toh-lora/identity.json`) with "want response" and hop limit 1. A node in direct range passes it on once, and the cover hears that **echo**, which proves the ping got out. Once or every minute, at low (10 mW) or high (100 mW) power
- **Field guide** (pull-down menu): what the LED colours mean, how to test in the field, what the numbers mean, what to do when nothing shows up
- **The radio only sends when you ping.** It doesn't relay other nodes' packets

## Privacy

- Pings have Meshtastic's `ok_to_mqtt` bit off, so gateways that forward the mesh to public internet servers drop them. Nearby Meshtastic users see a node named "TOH LoRa test" with a random ID, nothing else
- No position is ever sent. Nothing leaves the phone except the radio packets you send with Ping

## Hardware

On the TOH DevKit's breadboard, with its RP2040-Zero (pin numbers as printed on the Zero) and a Waveshare **Core1262-868M** ("SX1262 LoRa Node (HF)", castellated pads, u.FL). Pin names as printed on the module's back:

| Module | Zero |
|---|---|
| CS | 1 |
| CLK | 2 |
| MOSI | 3 |
| MISO | 4 |
| RESET | 5 |
| BUSY | 6 |
| RXEN | 27 |
| DIO1 | 14 |
| TXEN | jumper to the module's own DIO2 |
| 3V3 | 3V3 |
| GND (all four pads) | GND |

Drawings: [renders/wiring.png](renders/wiring.png) (`scripts/wiring.py`) and the breadboard layout [renders/breadboard.png](renders/breadboard.png) (`scripts/breadboard.py`).

- **Antenna before power.** Sending without an antenna can damage the SX1262. An 868 MHz stick antenna on a u.FL→SMA cable works; a coax soldered straight to the module's ANT pad (core) and the GND pad next to it (shield) works too
- **Power** comes from the Zero's 3V3 pin (its regulator is rated 800 mA; the SX1262 draws about 5 mA listening and up to ~120 mA sending at full power). Never from 5V
- **Antenna switch:** RXEN is switched by the firmware (high while listening), TXEN by the SX1262's DIO2 through the jumper
- **CHIP mode** (the phone recognises the cover): also wire **28 → 26** and **29 → 15**, DevKit ID jumper on **CHIP (10 kΩ)**. The Zero's second I²C block then answers at 0x50 like the memory chip of a real cover: "TOH LoRa", vendor 0x0002, product 0x0003 (vendor 0x0002 is assigned to me in the [TOH docs](https://docs.sailfishos.org/Develop/Hardware/JP2601-TOH/)), "leave power on" = **true**, so the phone keeps the cover powered and it keeps listening while the app is closed
- The module's TCXO runs at 1.8 V; the firmware falls back to crystal mode if the radio doesn't start that way
- The cover is unpowered while the phone is off

## Firmware (`firmware/listen-fw/`)

Arduino sketch for the RP2040-Zero (core: Earle Philhower `rp2040:rp2040`, libraries: RadioLib, Adafruit NeoPixel). The radio runs on core 0, the I²C target for the phone on core 1 (copied from the [TOH IR](https://github.com/lorenz-graf/toh-ir) firmware, including its fix for the DevKit's I²C lock-up).

- **I²C registers at 0x42** (map at the top of `listen-fw.ino`): status, listen mode, a ring of the last 32 packets (with RSSI, SNR, CRC flag and a checksum), a TX buffer and a send command for pings, transmit power
- **Memory-chip image at 0x50:** generated into `toh_image.h` by `scripts/make_toh_image.py`
- **LED:** dim green / blue = listening on Meshtastic / MeshCore; a flash per packet (green / blue), yellow = damaged packet (CRC error), magenta = sending, red = radio didn't start. After the first intact packet a double blink every 1.5 s (green, blue, cyan = both)
- **USB serial console** (115200): prints every packet; `m` Meshtastic only, `c` MeshCore only, `a` alternate, `s` summary, `h` help

Build:

```
arduino-cli lib install RadioLib "Adafruit NeoPixel"
arduino-cli compile --fqbn rp2040:rp2040:waveshare_rp2040_zero --output-dir ../build/fw listen-fw
```

Flash: hold **BOOT** while plugging the Zero into the PC, copy `build/fw/listen-fw.ino.uf2` onto the RPI-RP2 drive.

## Phone package (`phone/`)

`./build-rpm.sh` builds `build/toh-lora-<version>-<release>.aarch64.rpm` (needs Go, Python 3 + Pillow, `rpmbuild`). Contents:

- **LoRa** app (pure QML, `app/toh-lora.qml`)
- **toh-lorad** (Go): session D-Bus service `io.github.lorenz_graf.TohLora`, started on demand by the app. It polls the cover every few seconds, decodes and records packets, and builds and encrypts the pings. It exits after 10 minutes without app calls and without a cover. The method list is at the top of `cmd/toh-lorad/main.go`. Command line for testing: `toh-lorad state`, `toh-lorad poll`
- **symbiosis config:** `toh-lora-cover.yaml` → `/usr/share/tohd-1/tohs/0002/0003/toh-lora.yaml` (CHIP mode; allows `toh-lorad` and the DevKit's `toh-i2c`, addresses 0x42 and 0x50)

Install: tap the RPM in the file manager, then take the cover off and put it back on (symbiosis reads the cover's config on attach). Uninstall: `devel-su pkcon remove toh-lora`.

Tests (on the PC): `go test ./...` in `phone/` (packet decoding, ping encryption round trip, echo detection).

`scripts/sender_map.py` draws a map of where the senders in a `packets.jsonl` said they were (from their position packets), on a Natural Earth basemap.

## Licences

- This repo: BSD-3-Clause ([LICENSE](LICENSE))
- Meshtastic's default channel key and packet format are public ([meshtastic.org](https://meshtastic.org)); nothing from the Meshtastic firmware is included

Made with the help of Claude.
