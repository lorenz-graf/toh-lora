package meshtastic

import "testing"

func TestDefaultHash(t *testing.T) {
	if DefaultHash != 0x08 { // the "ch 08" seen on the public LongFast channel
		t.Fatalf("hash %02x", DefaultHash)
	}
}

func TestPingRoundTrip(t *testing.T) {
	p := Ping(0x7a1b2c3d, 0x11223344, "TOH LoRa test", "TOHL", false)
	h, ok := ParseHeader(p)
	if !ok || h.To != Broadcast || h.From != 0x7a1b2c3d || h.HopLimit != 1 || h.HopStart != 1 || h.Relay != 0x3d {
		t.Fatalf("%+v", h)
	}
	d, ok := Decrypt(p)
	if !ok || d.Port != PortNodeInfo || !d.WantResponse || d.LongName != "TOH LoRa test" || d.ShortName != "TOHL" || d.UserID != "!7a1b2c3d" {
		t.Fatalf("%v %+v", ok, d)
	}
}

func TestPingNeverOkToMQTT(t *testing.T) {
	for _, auto := range []bool{false, true} {
		p := Ping(0x7a1b2c3d, 7, "TOH LoRa test", "TOHL", auto)
		fs, err := parse(crypt(0x7a1b2c3d, 7, p[16:]))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range fs {
			if f.num == 9 {
				found = true
				if f.v&1 != 0 || f.v&2 == 0 || (f.v&4 != 0) != auto {
					t.Fatalf("bitfield %b", f.v)
				}
			}
		}
		if !found {
			t.Fatal("no bitfield")
		}
	}
}
