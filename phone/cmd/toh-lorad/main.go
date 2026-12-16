// toh-lorad: session D-Bus service between the TOH LoRa app and the LoRa firmware on the cover (I2C 0x42,
// register map at the top of firmware/listen-fw/listen-fw.ino). Started on demand by D-Bus activation.
// While it runs it polls the cover every few seconds, decodes every packet the radio heard and
// appends it to ~/.local/share/toh-lora/packets.jsonl, so a drive is recorded even with the screen off.
// It exits after 10 minutes without app calls and without a cover.
//
// Interface io.github.lorenz_graf.TohLora at /io/github/lorenz_graf/TohLora (results are JSON strings):
//
//	State() -> s        {cover, radio, version, setting, mode, uptime, total, nodes:[...], packets:[...]}
//	                    cover: "" if the cover answers, else the error
//	SetMode(s mode)     "alternate", "meshtastic" or "meshcore"
//	Ping()              sends one Meshtastic "who's there" (our node info, want_response, hop limit 1)
//	SetAutoPing(b on)   ping every minute while on (off after a restart of the service; paused in MeshCore-only mode)
//	SetPower(s power)   "low" (10 dBm) or "high" (20 dBm) for pings
//	Clear()             forgets all nodes and packets (deletes packets.jsonl)
//
// CLI for testing (same binary): toh-lorad state | toh-lorad poll
package main

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	"toh-lora/internal/meshtastic"
	"toh-lora/internal/tohbus"
)

const (
	busName   = "io.github.lorenz_graf.TohLora"
	objPath   = "/io/github/lorenz_graf/TohLora"
	addr      = 0x42
	pollFor   = 3 * time.Second
	idleFor   = 10 * time.Minute
	ring      = 32 // records the firmware keeps
	chunk     = 32 // bytes per read on the record port
	keepShow  = 200
	regSel    = 0x20
	regPort   = 0x22
	regCmd    = 0x18
	regTxPow  = 0x19
	regTxSt   = 0x1A
	regTxLen  = 0x1B
	regTxPrt  = 0x30
	cmdTxRst  = 4
	cmdSend   = 5
	autoEvery = time.Minute
)

var settingName = []string{"meshtastic", "meshcore"}

type packet struct {
	T       int64   `json:"t"` // unix ms (phone clock)
	Net     string  `json:"net"`
	CRC     bool    `json:"crc,omitempty"` // damaged packet
	RSSI    int     `json:"rssi"`
	SNR     float64 `json:"snr"`
	Len     int     `json:"len"`
	Node    string  `json:"node,omitempty"` // key into nodes
	Summary string  `json:"summary"`
	Hex     string  `json:"hex"`
	Port    string  `json:"port,omitempty"`  // Meshtastic: what it is (decrypted on the default channel)
	Echo    bool    `json:"echo,omitempty"`  // our own ping, passed on by a node in range
	Reply   bool    `json:"reply,omitempty"` // addressed to us (answer to a ping)
	Sent    bool    `json:"sent,omitempty"`  // a ping we sent
	// filled from the decoder for the node table
	name, kind string
}

type node struct {
	Key      string  `json:"key"`
	Net      string  `json:"net"`
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Count    int     `json:"count"`
	BestRSSI int     `json:"bestRssi"`
	LastRSSI int     `json:"lastRssi"`
	LastSNR  float64 `json:"lastSnr"`
	First    int64   `json:"first"`
	Last     int64   `json:"last"`
}

type service struct {
	mu       sync.Mutex
	sys      *dbus.Conn
	file     string
	packets  []packet
	nodes    map[string]*node
	cover    string
	radio    int
	version  string
	setting  int
	mode     int
	uptime   uint32
	next     int    // next record number to read (uint16 range)
	known    bool   // next is valid for the running firmware
	lastUp   uint32 // uptime at the previous poll (restart detection)
	lastOK   time.Time
	last     time.Time // last D-Bus call
	self     identity
	auto     bool
	power    int
	lastPing time.Time
	pingErr  string
	busMu    sync.Mutex // one bus user at a time (poll vs ping)
}

type identity struct {
	Node  uint32 `json:"node"`
	Long  string `json:"long"`
	Short string `json:"short"`
}

// ---------------- decoding (same rules as the firmware's serial output) ----------------

func (s *service) decode(p *packet, b []byte) {
	if p.CRC {
		p.Summary = "damaged packet (CRC error)"
		return
	}
	if p.Net == "meshtastic" {
		if len(b) < 16 {
			p.Summary = fmt.Sprintf("short packet (%d bytes)", len(b))
			return
		}
		to, from, id := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:]), binary.LittleEndian.Uint32(b[8:])
		flags := b[12]
		hopLimit, hopStart := int(flags&7), int(flags>>5&7)
		hops := 0
		if hopStart >= hopLimit {
			hops = hopStart - hopLimit
		}
		dst := "all"
		if to != 0xFFFFFFFF {
			dst = fmt.Sprintf("!%08x", to)
		}
		p.Node = fmt.Sprintf("mt:%08x", from)
		p.Summary = fmt.Sprintf("!%08x → %s, %d hops", from, dst, hops)
		if flags&0x10 != 0 {
			p.Summary += ", via MQTT"
		}
		if relay := b[15]; relay != byte(from) && relay != 0 {
			p.Summary += ", passed on by " + s.relayName(relay)
		}
		if d, ok := meshtastic.Decrypt(b); ok {
			p.Port = meshtastic.PortName(d.Port)
			switch d.Port {
			case meshtastic.PortText:
				p.Summary = "\"" + d.Text + "\"  " + p.Summary
			case meshtastic.PortNodeInfo:
				p.name = d.LongName
				if d.ShortName != "" {
					p.name += " (" + d.ShortName + ")"
				}
				p.Summary = "node info \"" + p.name + "\"  " + p.Summary
			case meshtastic.PortPosition:
				if d.HasPos {
					p.Summary = fmt.Sprintf("position %.4f, %.4f  ", d.Lat, d.Lon) + p.Summary
				} else {
					p.Summary = "position (hidden)  " + p.Summary
				}
			default:
				p.Summary = p.Port + "  " + p.Summary
			}
		} else {
			p.Summary = "encrypted  " + p.Summary
		}
		if s.self.Node != 0 && from == s.self.Node {
			p.Echo, p.Node = true, ""
			p.Summary = "our ping, passed on by " + s.relayName(b[15])
		} else if s.self.Node != 0 && to == s.self.Node {
			p.Reply = true
			p.Summary = "answer to our ping: " + p.Summary
		}
		_ = id
		return
	}
	route := []string{"transport-flood", "flood", "direct", "transport-direct"}
	types := []string{"request", "response", "text message", "ack", "advert", "group text", "group data", "anon request",
		"path", "trace", "multipart", "control", "type 12", "type 13", "type 14", "raw custom"}
	if len(b) < 2 {
		p.Summary = fmt.Sprintf("short packet (%d bytes)", len(b))
		return
	}
	h := b[0]
	rt, ty := int(h&3), int(h>>2&15)
	i := 1
	if rt == 0 || rt == 3 {
		i += 4
	}
	if i >= len(b) {
		p.Summary = types[ty] + ", " + route[rt] + " (truncated)"
		return
	}
	pl := int(b[i])
	i++
	hops, pathBytes := pl&0x3F, (pl&0x3F)*((pl>>6)+1)
	if i+pathBytes > len(b) {
		hops, pathBytes = pl, pl
	}
	p.Summary = fmt.Sprintf("%s, %s, %d hops", types[ty], route[rt], hops)
	i += pathBytes
	if ty != 4 || i+32+4+64+1 > len(b) {
		return
	}
	key := b[i : i+32]
	a := i + 32 + 4 + 64
	flags := b[a]
	a++
	kinds := []string{"", "companion", "repeater", "room server", "sensor"}
	if k := int(flags & 0x0F); k < len(kinds) {
		p.kind = kinds[k]
	}
	loc := ""
	if flags&0x10 != 0 && a+8 <= len(b) {
		lat := int32(binary.LittleEndian.Uint32(b[a:]))
		lon := int32(binary.LittleEndian.Uint32(b[a+4:]))
		if lat != 0 || lon != 0 {
			loc = fmt.Sprintf(", at %.4f, %.4f", float64(lat)/1e6, float64(lon)/1e6)
		}
		a += 8
	}
	if flags&0x20 != 0 {
		a += 2
	}
	if flags&0x40 != 0 {
		a += 2
	}
	if flags&0x80 != 0 && a < len(b) {
		r := []rune{}
		for _, c := range b[a:] {
			if c >= 32 && c < 127 {
				r = append(r, rune(c))
			}
		}
		p.name = string(r)
	}
	p.Node = "mc:" + hex.EncodeToString(key[:4])
	p.Summary = fmt.Sprintf("advert from %s \"%s\" (key %s…)%s, %s, %d hops", p.kind, p.name, hex.EncodeToString(key[:4]), loc, route[rt], hops)
}

// relayName: Meshtastic only puts the last byte of the relaying node in the header; name it if one known node fits.
func (s *service) relayName(b byte) string {
	var hit []string
	for k, n := range s.nodes {
		if n.Net == "meshtastic" && len(k) == 11 && k[9:] == fmt.Sprintf("%02x", b) {
			if n.Name != "" {
				hit = append(hit, n.Name)
			} else {
				hit = append(hit, n.ID)
			}
		}
	}
	if len(hit) == 1 {
		return hit[0]
	}
	return fmt.Sprintf("node …%02x", b)
}

// ---------------- state ----------------

func (s *service) note(p packet) {
	if p.Node == "" {
		return
	}
	n := s.nodes[p.Node]
	if n == nil {
		n = &node{Key: p.Node, Net: p.Net, BestRSSI: p.RSSI, First: p.T}
		if p.Net == "meshtastic" {
			n.ID = "!" + p.Node[3:]
		} else {
			n.ID = "key " + p.Node[3:] + "…"
		}
		s.nodes[p.Node] = n
	}
	n.Count++
	if p.RSSI > n.BestRSSI {
		n.BestRSSI = p.RSSI
	}
	n.LastRSSI, n.LastSNR, n.Last = p.RSSI, p.SNR, p.T
	if p.name != "" {
		n.Name = p.name
	}
	if p.kind != "" {
		n.Kind = p.kind
	}
}

func (s *service) add(p packet) {
	s.packets = append(s.packets, p)
	if len(s.packets) > keepShow {
		s.packets = s.packets[len(s.packets)-keepShow:]
	}
	s.note(p)
}

// seen: the same packet is already stored (the daemon restarted while the board kept running)
func (s *service) seen(p packet) bool {
	for i := len(s.packets) - 1; i >= 0 && i >= len(s.packets)-2*ring; i-- {
		q := s.packets[i]
		if q.Hex == p.Hex && q.Net == p.Net && q.T-p.T < 3000 && p.T-q.T < 3000 {
			return true
		}
	}
	return false
}

func (s *service) load() {
	f, err := os.Open(s.file)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var p packet
		if json.Unmarshal(sc.Bytes(), &p) != nil {
			continue
		}
		if b, err := hex.DecodeString(p.Hex); err == nil && !p.Sent {
			s.decode(&p, b) // fills name/kind again (not stored)
		}
		s.add(p)
	}
}

func (s *service) save(p packet) {
	os.MkdirAll(filepath.Dir(s.file), 0o755)
	f, err := os.OpenFile(s.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(p)
	f.Write(append(b, '\n'))
}

// ---------------- cover ----------------

func xfer(fd int, wr []byte, rd int) ([]byte, error) {
	var err error
	for i := 0; i < 5; i++ {
		var r []byte
		if r, err = tohbus.Xfer(fd, addr, wr, rd); err == nil {
			return r, nil
		}
		time.Sleep(time.Duration(5*(i+1)) * time.Millisecond)
	}
	return nil, err
}

type regs struct {
	version string
	uptime  uint32
	setting int
	mode    int
	head    int
	radio   int
}

func readRegs(fd int) (regs, error) {
	var last []byte
	for i := 0; i < 8; i++ {
		r, err := xfer(fd, []byte{0x00}, 0x15)
		if err != nil {
			return regs{}, fmt.Errorf("no answer from the cover's board: %v", err)
		}
		if string(r[0:4]) == "TOHL" && r[0x10] < 2 && r[0x11] < 3 {
			return regs{
				version: fmt.Sprintf("%d.%d", r[4], r[5]),
				uptime:  binary.LittleEndian.Uint32(r[6:]),
				setting: int(r[0x10]),
				mode:    int(r[0x11]),
				head:    int(binary.LittleEndian.Uint16(r[0x12:])),
				radio:   int(r[0x14]),
			}, nil
		}
		last = r
	}
	return regs{}, fmt.Errorf("the cover's board doesn't run the LoRa firmware (answer % x)", last[:6])
}

// readRecord reads record n; ok=false if it is gone (overwritten) or unreadable.
func readRecord(fd int, n int) (rec []byte, ok bool) {
	for try := 0; try < 4; try++ {
		if _, err := xfer(fd, []byte{regSel, byte(n), byte(n >> 8)}, 0); err != nil {
			return nil, false
		}
		var data []byte
		want := 13
		for len(data) < want {
			k := want - len(data)
			if k > chunk {
				k = chunk
			}
			p, err := xfer(fd, []byte{regPort}, k)
			if err != nil {
				return nil, false
			}
			data = append(data, p...)
			if len(data) >= 13 {
				want = 13 + int(data[12]) + 1
			}
		}
		var sum byte
		for _, v := range data[:len(data)-1] {
			sum += v
		}
		if sum == data[len(data)-1] && int(binary.LittleEndian.Uint16(data)) == n&0xFFFF {
			return data, true
		}
	}
	return nil, false
}

func (s *service) poll() {
	s.busMu.Lock()
	defer s.busMu.Unlock()
	fd, release, err := tohbus.Borrow(s.sys)
	if err != nil {
		s.mu.Lock()
		s.cover = "cover not found (attached? app package installed before attaching?)"
		s.mu.Unlock()
		return
	}
	defer release()
	r, err := readRegs(fd)
	s.mu.Lock()
	if err != nil {
		s.cover = err.Error()
		s.mu.Unlock()
		return
	}
	s.cover, s.radio, s.version, s.setting, s.mode, s.uptime = "", r.radio, r.version, r.setting, r.mode, r.uptime
	s.lastOK = time.Now()
	if !s.known || r.uptime < s.lastUp {
		// first contact or the board restarted: read everything it still holds (duplicates are skipped below)
		s.next = (r.head - ring) & 0xFFFF
		if r.uptime < s.lastUp || r.head < ring {
			s.next = 0
		}
		s.known = true
	}
	s.lastUp = r.uptime
	count := (r.head - s.next) & 0xFFFF // record numbers are uint16 and wrap
	if count > ring {
		s.next, count = (r.head-ring)&0xFFFF, ring
	}
	start := s.next
	s.mu.Unlock()

	now := time.Now()
	var got []packet
	for k := 0; k < count; k++ {
		rec, ok := readRecord(fd, (start+k)&0xFFFF)
		if !ok {
			continue
		}
		set := int(rec[2])
		if set > 1 {
			continue
		}
		t := binary.LittleEndian.Uint32(rec[8:])
		payload := rec[13 : 13+int(rec[12])]
		p := packet{
			T:    now.Add(-time.Duration(r.uptime-t) * time.Millisecond).UnixMilli(),
			Net:  settingName[set],
			CRC:  rec[3]&1 != 0,
			RSSI: int(int16(binary.LittleEndian.Uint16(rec[4:]))),
			SNR:  float64(int8(rec[6])) / 4,
			Len:  len(payload),
			Hex:  hex.EncodeToString(payload),
		}
		s.decode(&p, payload)
		got = append(got, p)
	}
	s.mu.Lock()
	for _, p := range got {
		if s.seen(p) {
			continue
		}
		s.add(p)
		s.save(p)
	}
	s.next = r.head
	s.mu.Unlock()
}

// ---------------- D-Bus ----------------

func (s *service) State() (string, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = time.Now()
	nodes := make([]*node, 0, len(s.nodes))
	for _, n := range s.nodes {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Last > nodes[j].Last })
	pk := make([]packet, len(s.packets))
	for i := range s.packets {
		pk[i] = s.packets[len(s.packets)-1-i] // newest first
	}
	modes := []string{"alternate", "meshtastic", "meshcore"}
	b, _ := json.Marshal(map[string]any{
		"cover": s.cover, "radio": s.radio, "version": s.version, "setting": settingName[s.setting],
		"mode": modes[s.mode], "uptime": s.uptime, "total": len(s.packets), "nodes": nodes, "packets": pk,
		"file": s.file, "auto": s.auto, "power": map[bool]string{true: "high", false: "low"}[s.power > 10],
		"self": fmt.Sprintf("!%08x", s.self.Node), "selfName": s.self.Long,
		"lastPing": s.lastPing.UnixMilli(), "pingError": s.pingErr,
	})
	return string(b), nil
}

func (s *service) SetMode(mode string) *dbus.Error {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
	cmd := map[string]byte{"meshtastic": 1, "meshcore": 2, "alternate": 3}[mode]
	if cmd == 0 {
		return dbus.MakeFailedError(fmt.Errorf("unknown mode %q", mode))
	}
	if _, err := tohbus.Transfer(s.sys, addr, []byte{regCmd, cmd}, 0); err != nil {
		return dbus.MakeFailedError(err)
	}
	time.Sleep(50 * time.Millisecond)
	s.poll()
	return nil
}

func (s *service) loadIdentity() {
	f := filepath.Join(filepath.Dir(s.file), "identity.json")
	if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &s.self) == nil && s.self.Node != 0 {
		return
	}
	var r [4]byte
	for {
		rand.Read(r[:])
		n := binary.LittleEndian.Uint32(r[:])
		if n > 0xFF && n != meshtastic.Broadcast {
			s.self = identity{Node: n, Long: "TOH LoRa test", Short: "TOHL"}
			break
		}
	}
	os.MkdirAll(filepath.Dir(f), 0o755)
	b, _ := json.Marshal(s.self)
	os.WriteFile(f, b, 0o644)
}

// sendPing: build the packet, upload it to the cover's TX buffer (checked), send, wait until it went out.
func (s *service) sendPing(automation bool) error {
	start := time.Now() // echoes can arrive while we still wait for the send confirmation
	var r [4]byte
	rand.Read(r[:])
	id := binary.LittleEndian.Uint32(r[:]) | 1
	pkt := meshtastic.Ping(s.self.Node, id, s.self.Long, s.self.Short, automation)
	s.mu.Lock()
	power := s.power
	s.mu.Unlock()

	s.busMu.Lock()
	err := func() error {
		fd, release, err := tohbus.Borrow(s.sys)
		if err != nil {
			return err
		}
		defer release()
		if _, err := readRegs(fd); err != nil {
			return err
		}
		var sum uint16
		for _, v := range pkt {
			sum += uint16(v)
		}
		ok := false
		for try := 0; try < 4 && !ok; try++ {
			if _, err := xfer(fd, []byte{regCmd, cmdTxRst}, 0); err != nil {
				return err
			}
			for off := 0; off < len(pkt); off += chunk {
				end := off + chunk
				if end > len(pkt) {
					end = len(pkt)
				}
				if _, err := xfer(fd, append([]byte{regTxPrt}, pkt[off:end]...), 0); err != nil {
					return err
				}
			}
			rr, err := xfer(fd, []byte{regTxLen}, 4)
			if err != nil {
				return err
			}
			ok = int(binary.LittleEndian.Uint16(rr)) == len(pkt) && binary.LittleEndian.Uint16(rr[2:]) == sum
		}
		if !ok {
			return fmt.Errorf("upload to the cover failed (checksum)")
		}
		if _, err := xfer(fd, []byte{regTxPow, byte(int8(power))}, 0); err != nil {
			return err
		}
		if _, err := xfer(fd, []byte{regCmd, cmdSend}, 0); err != nil {
			return err
		}
		end := time.Now().Add(5 * time.Second)
		time.Sleep(300 * time.Millisecond)
		for time.Now().Before(end) {
			st, err := xfer(fd, []byte{regTxSt}, 1)
			if err == nil && st[0] == 2 {
				return nil
			}
			if err == nil && st[0] == 0x80 {
				return fmt.Errorf("the radio couldn't send")
			}
			time.Sleep(100 * time.Millisecond)
		}
		return fmt.Errorf("the cover didn't confirm sending")
	}()
	s.busMu.Unlock()

	s.mu.Lock()
	s.lastPing = start
	s.pingErr = ""
	if err != nil {
		s.pingErr = err.Error()
	} else {
		p := packet{T: start.UnixMilli(), Net: "meshtastic", Len: len(pkt), Sent: true, Port: "node info",
			Summary: fmt.Sprintf("ping sent as !%08x \"%s\" (%d dBm)", s.self.Node, s.self.Long, power), Hex: hex.EncodeToString(pkt)}
		s.add(p)
		s.save(p)
	}
	s.mu.Unlock()
	return err
}

func (s *service) Ping() *dbus.Error {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
	if err := s.sendPing(false); err != nil {
		return dbus.MakeFailedError(err)
	}
	return nil
}

func (s *service) SetAutoPing(on bool) *dbus.Error {
	s.mu.Lock()
	s.last = time.Now()
	s.auto = on
	s.mu.Unlock()
	return nil
}

func (s *service) SetPower(p string) *dbus.Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = time.Now()
	switch p {
	case "low":
		s.power = 10
	case "high":
		s.power = 20
	default:
		return dbus.MakeFailedError(fmt.Errorf("unknown power %q", p))
	}
	return nil
}

func (s *service) Clear() *dbus.Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = time.Now()
	s.packets = nil
	s.nodes = map[string]*node{}
	os.Remove(s.file)
	return nil
}

func newService(sys *dbus.Conn) *service {
	home, _ := os.UserHomeDir()
	s := &service{sys: sys, nodes: map[string]*node{}, last: time.Now(), cover: "connecting…", power: 10,
		file: filepath.Join(home, ".local/share/toh-lora/packets.jsonl")}
	s.loadIdentity()
	s.load()
	return s
}

func main() {
	sys, err := dbus.ConnectSystemBus()
	if err != nil {
		fmt.Fprintln(os.Stderr, "system bus:", err)
		os.Exit(1)
	}
	if len(os.Args) > 1 { // CLI
		s := newService(sys)
		switch os.Args[1] {
		case "poll":
			s.poll()
			fallthrough
		case "state":
			st, _ := s.State()
			fmt.Println(st)
		default:
			fmt.Fprintln(os.Stderr, "usage: toh-lorad [state|poll]")
			os.Exit(2)
		}
		return
	}
	ses, err := dbus.ConnectSessionBus()
	if err != nil {
		fmt.Fprintln(os.Stderr, "session bus:", err)
		os.Exit(1)
	}
	s := newService(sys)
	ses.Export(s, objPath, busName)
	node := &introspect.Node{Name: objPath, Interfaces: []introspect.Interface{
		introspect.IntrospectData,
		{Name: busName, Methods: introspect.Methods(s)},
	}}
	ses.Export(introspect.NewIntrospectable(node), objPath, "org.freedesktop.DBus.Introspectable")
	reply, err := ses.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		fmt.Fprintln(os.Stderr, "name taken")
		os.Exit(1)
	}
	for {
		s.poll()
		s.mu.Lock()
		// no auto pings while listening to MeshCore only: each ping takes the radio to Meshtastic for a while
		due := s.auto && s.mode != 2 && time.Since(s.lastPing) >= autoEvery
		s.mu.Unlock()
		if due {
			s.sendPing(true)
		}
		time.Sleep(pollFor)
		s.mu.Lock()
		idle := time.Since(s.last) > idleFor && time.Since(s.lastOK) > idleFor
		s.mu.Unlock()
		if idle {
			return
		}
	}
}
