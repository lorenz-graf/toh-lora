// Package meshtastic builds and reads Meshtastic packets on the public default channel (LongFast with the
// published default key), following github.com/meshtastic/firmware: 16-byte header (to, from, id little-endian,
// flags, channel hash, next hop, relay), then the Data protobuf, AES-128-CTR encrypted with a nonce of
// packet id (uint64 LE) + sender (uint32 LE) + 4 zero bytes (src/mesh/CryptoEngine.cpp).
package meshtastic

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

// DefaultKey is the default channel key ("AQ==", key index 1), src/mesh/Channels.h defaultpsk.
var DefaultKey = []byte{0xd4, 0xf1, 0xbb, 0x3a, 0x20, 0x29, 0x07, 0x59, 0xf0, 0xbc, 0xff, 0xab, 0xcf, 0x4e, 0x69, 0x01}

const (
	Broadcast     = 0xFFFFFFFF
	PortText      = 1
	PortPosition  = 3
	PortNodeInfo  = 4
	PortRouting   = 5
	PortTelemetry = 67
	hwPrivate     = 255 // HardwareModel PRIVATE_HW
)

// ChannelHash is xor(channel name) ^ xor(key) (src/mesh/Channels.cpp hashFor).
func ChannelHash(name string, key []byte) byte {
	var h byte
	for i := 0; i < len(name); i++ {
		h ^= name[i]
	}
	for _, b := range key {
		h ^= b
	}
	return h
}

// DefaultHash is the hash of the default LongFast channel.
var DefaultHash = ChannelHash("LongFast", DefaultKey)

func crypt(from, id uint32, data []byte) []byte {
	block, _ := aes.NewCipher(DefaultKey)
	nonce := make([]byte, 16)
	binary.LittleEndian.PutUint64(nonce, uint64(id))
	binary.LittleEndian.PutUint32(nonce[8:], from)
	out := make([]byte, len(data))
	cipher.NewCTR(block, nonce).XORKeyStream(out, data)
	return out
}

// ---------------- minimal protobuf ----------------

func appendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}
func fieldVarint(b []byte, f int, v uint64) []byte {
	return appendVarint(appendVarint(b, uint64(f<<3)), v)
}
func fieldBytes(b []byte, f int, v []byte) []byte {
	b = appendVarint(b, uint64(f<<3|2))
	return append(appendVarint(b, uint64(len(v))), v...)
}

type field struct {
	num   int
	wire  int
	v     uint64 // varint, fixed32, fixed64
	bytes []byte // length-delimited
}

func parse(b []byte) ([]field, error) {
	var out []field
	readVarint := func() (uint64, error) {
		var v uint64
		for s := 0; s < 64; s += 7 {
			if len(b) == 0 {
				return 0, fmt.Errorf("truncated")
			}
			c := b[0]
			b = b[1:]
			v |= uint64(c&0x7F) << s
			if c < 0x80 {
				return v, nil
			}
		}
		return 0, fmt.Errorf("bad varint")
	}
	for len(b) > 0 {
		k, err := readVarint()
		if err != nil {
			return nil, err
		}
		f := field{num: int(k >> 3), wire: int(k & 7)}
		switch f.wire {
		case 0:
			if f.v, err = readVarint(); err != nil {
				return nil, err
			}
		case 1:
			if len(b) < 8 {
				return nil, fmt.Errorf("truncated")
			}
			f.v, b = binary.LittleEndian.Uint64(b), b[8:]
		case 2:
			n, err := readVarint()
			if err != nil || uint64(len(b)) < n {
				return nil, fmt.Errorf("truncated")
			}
			f.bytes, b = b[:n], b[n:]
		case 5:
			if len(b) < 4 {
				return nil, fmt.Errorf("truncated")
			}
			f.v, b = uint64(binary.LittleEndian.Uint32(b)), b[4:]
		default:
			return nil, fmt.Errorf("wire type %d", f.wire)
		}
		if f.num == 0 {
			return nil, fmt.Errorf("field 0")
		}
		out = append(out, f)
	}
	return out, nil
}

// ---------------- packets ----------------

// Header is the unencrypted over-the-air header.
type Header struct {
	To, From, ID       uint32
	HopLimit, HopStart int
	WantAck, ViaMQTT   bool
	Channel            byte
	NextHop, Relay     byte
}

func ParseHeader(b []byte) (Header, bool) {
	if len(b) < 16 {
		return Header{}, false
	}
	f := b[12]
	return Header{
		To: binary.LittleEndian.Uint32(b), From: binary.LittleEndian.Uint32(b[4:]), ID: binary.LittleEndian.Uint32(b[8:]),
		HopLimit: int(f & 7), WantAck: f&8 != 0, ViaMQTT: f&0x10 != 0, HopStart: int(f >> 5 & 7),
		Channel: b[13], NextHop: b[14], Relay: b[15],
	}, true
}

// Decoded is what could be read from the encrypted part (only for the default channel).
type Decoded struct {
	Port         int
	WantResponse bool
	RequestID    uint32
	Text         string // PortText
	LongName     string // PortNodeInfo
	ShortName    string
	UserID       string
	HasPos       bool // PortPosition
	Lat, Lon     float64
}

// Decrypt reads the Data message of a packet on the default channel. ok=false: other channel or not readable.
func Decrypt(pkt []byte) (Decoded, bool) {
	h, ok := ParseHeader(pkt)
	if !ok || h.Channel != DefaultHash || len(pkt) == 16 {
		return Decoded{}, false
	}
	fs, err := parse(crypt(h.From, h.ID, pkt[16:]))
	if err != nil {
		return Decoded{}, false
	}
	var d Decoded
	var payload []byte
	for _, f := range fs {
		switch {
		case f.num == 1 && f.wire == 0:
			d.Port = int(f.v)
		case f.num == 2 && f.wire == 2:
			payload = f.bytes
		case f.num == 3 && f.wire == 0:
			d.WantResponse = f.v != 0
		case f.num == 6 && f.wire == 5:
			d.RequestID = uint32(f.v)
		}
	}
	if d.Port == 0 {
		return Decoded{}, false
	}
	switch d.Port {
	case PortText:
		d.Text = strings.ToValidUTF8(string(payload), "?")
	case PortNodeInfo:
		if us, err := parse(payload); err == nil {
			for _, f := range us {
				if f.wire != 2 {
					continue
				}
				switch f.num {
				case 1:
					d.UserID = strings.ToValidUTF8(string(f.bytes), "?")
				case 2:
					d.LongName = strings.ToValidUTF8(string(f.bytes), "?")
				case 3:
					d.ShortName = strings.ToValidUTF8(string(f.bytes), "?")
				}
			}
		}
	case PortPosition:
		if ps, err := parse(payload); err == nil {
			var lat, lon int32
			for _, f := range ps {
				if f.wire == 5 && f.num == 1 {
					lat = int32(uint32(f.v))
				}
				if f.wire == 5 && f.num == 2 {
					lon = int32(uint32(f.v))
				}
			}
			if lat != 0 || lon != 0 {
				d.HasPos, d.Lat, d.Lon = true, float64(lat)/1e7, float64(lon)/1e7
			}
		}
	}
	return d, true
}

// PortName names the common ports.
func PortName(p int) string {
	switch p {
	case PortText:
		return "text message"
	case PortPosition:
		return "position"
	case PortNodeInfo:
		return "node info"
	case PortRouting:
		return "routing"
	case 6:
		return "admin"
	case 8:
		return "waypoint"
	case 32:
		return "reply"
	case PortTelemetry:
		return "telemetry"
	case 70:
		return "traceroute"
	case 71:
		return "neighbour info"
	case 73:
		return "map report"
	}
	return fmt.Sprintf("port %d", p)
}

// Ping builds the "who's there" packet: our node info, broadcast on the default channel, asking for the nodes'
// info back (want_response), hop limit 1 so only nodes that hear us directly pass it on (once).
// Data.bitfield (mesh.proto field 9): bit 1 mirrors want_response, bit 2 is_automation (the every-minute ping).
// Bit 0 (ok_to_mqtt) stays 0 on purpose (user, 2026-12-06: nothing may leak to the internet): gateways on public
// MQTT servers then drop the packet (firmware src/mqtt/MQTT.cpp, "DontMqttMeBro").
func Ping(from, id uint32, longName, shortName string, automation bool) []byte {
	var user []byte
	user = fieldBytes(user, 1, []byte(fmt.Sprintf("!%08x", from)))
	user = fieldBytes(user, 2, []byte(longName))
	user = fieldBytes(user, 3, []byte(shortName))
	user = fieldVarint(user, 5, hwPrivate)
	var data []byte
	data = fieldVarint(data, 1, PortNodeInfo)
	data = fieldBytes(data, 2, user)
	data = fieldVarint(data, 3, 1)
	bits := uint64(2)
	if automation {
		bits |= 4
	}
	data = fieldVarint(data, 9, bits)
	hdr := make([]byte, 16)
	binary.LittleEndian.PutUint32(hdr, Broadcast)
	binary.LittleEndian.PutUint32(hdr[4:], from)
	binary.LittleEndian.PutUint32(hdr[8:], id)
	const hops = 1
	hdr[12] = hops | hops<<5
	hdr[13] = DefaultHash
	hdr[14] = 0          // no next-hop preference
	hdr[15] = byte(from) // relay: the last byte of whoever sent this copy (us)
	return append(hdr, crypt(from, id, data)...)
}

// RoundCoord avoids printing more precision than Meshtastic sends.
func RoundCoord(v float64) float64 { return math.Round(v*1e4) / 1e4 }
