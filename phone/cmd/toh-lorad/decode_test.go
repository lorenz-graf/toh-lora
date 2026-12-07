package main

import (
	"strings"
	"testing"

	"toh-lora/internal/meshtastic"
)

func TestDecodeMeshtastic(t *testing.T) {
	b := []byte{0xff, 0xff, 0xff, 0xff, 0xc8, 0x70, 0x6f, 0x5e, 1, 2, 3, 4, 0x63, 0x08, 0, 0xc8, 0xaa}
	p := packet{Net: "meshtastic"}
	(&service{}).decode(&p, b)
	if p.Node != "mt:5e6f70c8" || !strings.Contains(p.Summary, "!5e6f70c8 → all, 0 hops") {
		t.Fatal(p.Node, p.Summary)
	}
}

func TestDecodeMeshCoreAdvert(t *testing.T) {
	b := []byte{0x11, 0} // advert (type 4), flood, no path
	key := make([]byte, 32)
	key[0], key[1], key[2], key[3] = 0xab, 0xcd, 0xef, 0x01
	b = append(b, key...)
	b = append(b, make([]byte, 4+64)...)
	b = append(b, 0x82) // repeater, has name
	b = append(b, []byte("Hill RPT")...)
	p := packet{Net: "meshcore"}
	(&service{}).decode(&p, b)
	if p.Node != "mc:abcdef01" || p.name != "Hill RPT" || p.kind != "repeater" {
		t.Fatal(p.Node, p.name, p.kind, p.Summary)
	}
}

func TestEchoAndReply(t *testing.T) {
	s := &service{nodes: map[string]*node{}, self: identity{Node: 0x7a1b2c3d}}
	ping := meshtastic.Ping(0x7a1b2c3d, 42, "TOH LoRa test", "TOHL", false)
	ping[15] = 0xc8 // passed on by !5e6f70c8
	s.nodes["mt:5e6f70c8"] = &node{Net: "meshtastic", ID: "!5e6f70c8", Name: "Hill node"}
	p := packet{Net: "meshtastic"}
	s.decode(&p, ping)
	if !p.Echo || !strings.Contains(p.Summary, "Hill node") {
		t.Fatal(p.Echo, p.Summary)
	}
	reply := meshtastic.Ping(0x5e6f70c8, 43, "Hill node", "HILL", false)
	reply[0], reply[1], reply[2], reply[3] = 0x3d, 0x2c, 0x1b, 0x7a // addressed to us (header is not encrypted)
	q := packet{Net: "meshtastic"}
	s.decode(&q, reply)
	if !q.Reply || q.name != "Hill node (HILL)" {
		t.Fatal(q.Reply, q.name, q.Summary)
	}
}
