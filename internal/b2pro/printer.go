package b2pro

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Hardware constants for the B2 Pro.
const (
	ModelB2Pro = 6912
	HeadDots   = 576
	DPI        = 300
	MinDensity = 1
	MaxDensity = 5
)

const (
	replyTimeout      = 5 * time.Second // replies can stall on a weak link
	handshakeAttempts = 3
)

// PacketInterval is the pause after each packet. The printer drops packets that
// arrive faster than it can take them. Tests set it to zero.
var PacketInterval = 10 * time.Millisecond

// Transport carries raw bytes to and from a printer.
type Transport interface {
	// Write sends one encoded packet.
	Write([]byte) error
	// Listen registers the receiver for incoming bytes.
	Listen(func([]byte)) error
	// Connected reports whether the link is still up.
	Connected() bool
	Close() error
}

var (
	// ErrNoReply means the printer did not answer in time.
	ErrNoReply = errors.New("the printer did not reply")
	// ErrLinkLost means the connection dropped.
	ErrLinkLost = errors.New("the connection to the printer dropped")
	// ErrUnsupportedModel means the device is not a B2 Pro.
	ErrUnsupportedModel = errors.New("this printer is not a B2 Pro")
)

// Printer is a connected printer session. It is not safe for concurrent use.
type Printer struct {
	t       Transport
	log     func(string)
	packets chan Packet

	mu       sync.Mutex
	dec      Decoder
	rowsSeen int
}

// Open performs the handshake and checks that the printer is a B2 Pro. The
// caller still owns the transport if Open fails. log may be nil.
func Open(ctx context.Context, t Transport, log func(string)) (*Printer, error) {
	if log == nil {
		log = func(string) {}
	}
	p := &Printer{t: t, log: log, packets: make(chan Packet, 256)}
	if err := t.Listen(p.receive); err != nil {
		return nil, fmt.Errorf("listen to printer: %w", err)
	}
	if err := p.handshake(ctx); err != nil {
		return nil, fmt.Errorf("handshake: %w", err)
	}
	id, err := p.info(ctx, 0x08)
	if err != nil {
		return nil, fmt.Errorf("read model: %w", err)
	}
	if got := beInt(id); got != ModelB2Pro {
		return nil, fmt.Errorf("%w, the only model nbcli supports (it reports model %d)", ErrUnsupportedModel, got)
	}
	return p, nil
}

// handshake greets the printer. The first packet after connecting is sometimes
// lost, and greeting again is harmless.
func (p *Printer) handshake(ctx context.Context) error {
	var err error
	for range handshakeAttempts {
		if _, err = p.request(ctx, cmdConnect, []byte{1}, respConnect, replyTimeout); !errors.Is(err, ErrNoReply) {
			return err
		}
	}
	return err
}

// Close disconnects from the printer.
func (p *Printer) Close() error { return p.t.Close() }

func (p *Printer) receive(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.log("<- " + hex.EncodeToString(b))
	for _, pkt := range p.dec.Feed(b) {
		if pkt.Cmd == respRowsReceived {
			if len(pkt.Data) >= 2 {
				p.rowsSeen = max(p.rowsSeen, beInt(pkt.Data[:2])+1)
			}
			continue
		}
		select {
		case p.packets <- pkt:
		default: // Nobody is waiting; dropping beats blocking the Bluetooth stack.
		}
	}
}

func (p *Printer) send(cmd byte, data []byte) error {
	b := Packet{cmd, data}.Encode()
	p.log("-> " + hex.EncodeToString(b))
	if err := p.t.Write(b); err != nil {
		if !p.t.Connected() {
			return ErrLinkLost
		}
		return err
	}
	time.Sleep(PacketInterval)
	return nil
}

// request sends a command and waits for its reply, discarding stale packets.
func (p *Printer) request(ctx context.Context, cmd byte, data []byte, want byte, timeout time.Duration) ([]byte, error) {
drain:
	for {
		select {
		case pkt := <-p.packets:
			if pkt.Cmd == respPrintError {
				return nil, printError(pkt)
			}
		default:
			break drain
		}
	}
	if err := p.send(cmd, data); err != nil {
		return nil, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	linkCheck := time.NewTicker(500 * time.Millisecond)
	defer linkCheck.Stop()
	for {
		select {
		case pkt := <-p.packets:
			switch pkt.Cmd {
			case want:
				return pkt.Data, nil
			case respPrintError:
				return nil, printError(pkt)
			case respNotSupported:
				return nil, fmt.Errorf("the printer does not support command 0x%02x", cmd)
			}
		case <-timer.C:
			if !p.t.Connected() {
				return nil, ErrLinkLost
			}
			return nil, fmt.Errorf("command 0x%02x: %w", cmd, ErrNoReply)
		case <-linkCheck.C:
			if !p.t.Connected() {
				return nil, ErrLinkLost
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func printError(pkt Packet) error {
	if len(pkt.Data) == 0 {
		return &PrinterError{}
	}
	return &PrinterError{Code: pkt.Data[0]}
}

func (p *Printer) info(ctx context.Context, key byte) ([]byte, error) {
	return p.request(ctx, cmdPrinterInfo, []byte{key}, cmdPrinterInfo+key, replyTimeout)
}

// Status describes the printer and what is loaded in it.
type Status struct {
	Model          string `json:"model"`
	Serial         string `json:"serial,omitempty"`
	Firmware       string `json:"firmware,omitempty"`
	Hardware       string `json:"hardware,omitempty"`
	DPI            int    `json:"dpi,omitempty"`
	BatteryPercent int    `json:"battery_percent"`
	LidClosed      bool   `json:"lid_closed"`
	PaperLoaded    bool   `json:"paper_loaded"`
	Label          *Label `json:"label,omitempty"`
	Roll           *Roll  `json:"roll,omitempty"`
}

// Label is the size of the loaded labels in millimetres, width across the print
// head. If labels are joined, it is the size of one of them.
type Label struct {
	Width  float64 `json:"width_mm"`
	Height float64 `json:"height_mm"`
	Gap    float64 `json:"gap_mm"`
}

// Roll is the data read from a label roll's RFID tag.
type Roll struct {
	Barcode   string `json:"barcode"`
	Serial    string `json:"serial"`
	LabelType int    `json:"label_type"`
	Used      int    `json:"used"`
	Limit     int    `json:"limit"`
	Capacity  int    `json:"capacity,omitempty"`
}

// Ready reports why the printer cannot print, or nil.
func (s Status) Ready() error {
	if !s.LidClosed {
		return &PrinterError{Code: 0x01}
	}
	if !s.PaperLoaded {
		return &PrinterError{Code: 0x02}
	}
	return nil
}

// Check reports why the printer cannot print, or nil.
func (p *Printer) Check(ctx context.Context) error {
	s, err := p.heartbeat(ctx)
	if err != nil {
		return err
	}
	return s.Ready()
}

func (p *Printer) heartbeat(ctx context.Context) (Status, error) {
	s := Status{Model: "B2 Pro"}
	hb, err := p.request(ctx, cmdHeartbeat, []byte{4}, respHeartbeat, replyTimeout)
	if err != nil {
		return s, fmt.Errorf("read status: %w", err)
	}
	if len(hb) < 9 {
		return s, fmt.Errorf("read status: unexpected reply %x", hb)
	}
	s.BatteryPercent = int(hb[2])
	s.LidClosed = hb[4] == 0
	s.PaperLoaded = hb[5] == 0
	return s, nil
}

// Status queries the printer. It does not move paper.
func (p *Printer) Status(ctx context.Context) (Status, error) {
	s, err := p.heartbeat(ctx)
	if err != nil {
		return s, err
	}

	// Identity details are informational, so a missing one is not an error.
	if b, err := p.info(ctx, 0x0B); err == nil {
		s.Serial = strings.TrimRight(string(b), "\x00")
	}
	if b, err := p.info(ctx, 0x09); err == nil {
		s.Firmware = version(b)
	}
	if b, err := p.info(ctx, 0x0C); err == nil {
		s.Hardware = version(b)
	}
	if b, err := p.request(ctx, cmdCapabilities, []byte{1}, respCapabilities, replyTimeout); err == nil {
		s.DPI = parseDPI(b)
	}
	s.Label, _ = p.Label(ctx)
	s.Roll, _ = p.Roll(ctx)
	if !p.t.Connected() {
		return s, ErrLinkLost
	}
	return s, ctx.Err()
}

// parseDPI finds the print resolution in a list of capabilities, each a type, a
// length and a value. It returns 0 if it is missing.
func parseDPI(b []byte) int {
	const dpi = 0x04
	for len(b) >= 2 && len(b) >= 2+int(b[1]) {
		value := b[2 : 2+b[1]]
		if b[0] == dpi && len(value) == 2 {
			return beInt(value)
		}
		b = b[2+len(value):]
	}
	return 0
}

// Label reads the size of the loaded labels. It returns nil if the printer does
// not know, as with a roll that has no RFID tag.
func (p *Printer) Label(ctx context.Context) (*Label, error) {
	b, err := p.request(ctx, cmdPaperInfo, []byte{1}, respPaperInfo, replyTimeout)
	if err != nil {
		if ctx.Err() != nil || !p.t.Connected() {
			return nil, err
		}
		return nil, nil
	}
	return parseLabel(b), nil
}

// parseLabel returns nil when the size is missing or the layout is unknown.
func parseLabel(b []byte) *Label {
	if len(b) != 18 {
		return nil
	}
	// Sizes are in tenths of a millimetre. The rest repeats them in dots.
	tenths := func(i int) float64 { return float64(beInt(b[i:i+2])) / 10 }
	l := &Label{Width: tenths(11), Height: tenths(7), Gap: tenths(5)}
	if l.Width == 0 || l.Height == 0 {
		return nil
	}
	return l
}

func version(b []byte) string {
	if len(b) != 2 {
		return hex.EncodeToString(b)
	}
	return fmt.Sprintf("%d.%02d", b[0], b[1])
}

// Roll reads the roll's tag. It returns nil if there is none or it cannot be read.
func (p *Printer) Roll(ctx context.Context) (*Roll, error) {
	b, err := p.request(ctx, cmdRfidInfo, []byte{1}, respRfidInfo, replyTimeout)
	if err != nil {
		if ctx.Err() != nil || !p.t.Connected() {
			return nil, err
		}
		return nil, nil
	}
	return parseRoll(b), nil
}

// parseRoll returns nil when there is no tag or the layout is unknown.
func parseRoll(b []byte) *Roll {
	if len(b) < 8 {
		return nil
	}
	b = b[8:] // tag UID
	str := func() (string, bool) {
		if len(b) < 1 || len(b) < 1+int(b[0]) {
			return "", false
		}
		s := string(b[1 : 1+b[0]])
		b = b[1+b[0]:]
		return s, true
	}
	barcode, ok1 := str()
	serial, ok2 := str()
	if !ok1 || !ok2 || (len(b) != 5 && len(b) != 7) {
		return nil
	}
	r := &Roll{Barcode: barcode, Serial: serial, Limit: beInt(b[:2]), Used: beInt(b[2:4]), LabelType: int(b[4])}
	if len(b) == 7 {
		r.Capacity = beInt(b[5:7])
	}
	return r
}

func beInt(b []byte) int {
	v := 0
	for _, x := range b {
		v = v<<8 | int(x)
	}
	return v
}
