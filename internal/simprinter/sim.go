// Package simprinter is an in-memory B2 Pro for tests. It decodes what the
// client sends, answers like the real printer and rebuilds the printed image.
package simprinter

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"math/bits"
	"sync"

	"github.com/szfate/nbcli/internal/b2pro"
)

// Printer implements b2pro.Transport. Set the fault fields before use.
type Printer struct {
	Model       int    // defaults to the B2 Pro
	Serial      string // defaults to SIM0000001
	LidOpen     bool   // reported in the heartbeat
	NoPaper     bool   // reported in the heartbeat
	StatusFault byte   // error code reported while printing
	FirstFault  byte   // reported once before StatusFault
	FaultAfter  int    // labels printed before StatusFault
	Paper       []byte // payload of the paper info reply; nil is unsupported
	Roll        []byte // payload of the roll's tag; nil is no tag
	Mute        byte   // command that never gets a reply
	LostHellos  int    // number of greetings to ignore
	DropOn      byte   // command that makes the link drop

	mu        sync.Mutex
	dec       b2pro.Decoder
	recv      func([]byte)
	Commands  []byte // every command received except rows, in order
	Density   int
	LabelType byte
	Labels    []*b2pro.Bitmap // finished labels
	Problems  []string        // protocol violations seen
	page      *b2pro.Bitmap
	nextRow   int
	printing  bool
	Color     bool // the last job was in black and red
	total     int
	copies    int
	queue     []*b2pro.Bitmap // labels received but not yet printed
	counter   int
	dropped   bool
}

func (s *Printer) Listen(f func([]byte)) error { s.recv = f; return nil }
func (s *Printer) Close() error                { return nil }

func (s *Printer) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.dropped
}

func (s *Printer) Write(b []byte) error {
	s.mu.Lock()
	var replies []byte
	for _, p := range s.dec.Feed(b) {
		if s.dropped = s.dropped || (s.DropOn != 0 && p.Cmd == s.DropOn); s.dropped {
			break // Real writes are unacknowledged, so the sender sees no error.
		}
		replies = append(replies, s.handle(p)...)
	}
	s.mu.Unlock()
	// Split replies mid-packet, as a real link may.
	for len(replies) > 0 {
		n := min(5, len(replies))
		s.recv(replies[:n])
		replies = replies[n:]
	}
	return nil
}

func (s *Printer) problem(format string, a ...any) {
	s.Problems = append(s.Problems, fmt.Sprintf(format, a...))
}

func reply(cmd byte, data ...byte) []byte { return b2pro.Packet{Cmd: cmd, Data: data}.Encode() }

func (s *Printer) handle(p b2pro.Packet) []byte {
	d := p.Data
	if p.Cmd == 0x84 || p.Cmd == 0x85 || p.Cmd == 0x8A {
		s.row(p)
		return nil
	}
	s.Commands = append(s.Commands, p.Cmd)
	if p.Cmd == s.Mute {
		return nil
	}
	flag := func(b bool) byte {
		if b {
			return 1
		}
		return 0
	}
	switch p.Cmd {
	case 0xC1:
		if s.LostHellos > 0 {
			s.LostHellos--
			return nil
		}
		return reply(0xC2, 3)
	case 0x40:
		switch d[0] {
		case 0x08:
			model := s.Model
			if model == 0 {
				model = b2pro.ModelB2Pro
			}
			return reply(0x48, byte(model>>8), byte(model))
		case 0x0B:
			return reply(0x4B, []byte(cmp.Or(s.Serial, "SIM0000001"))...)
		case 0x09:
			return reply(0x49, 2, 13)
		case 0x0C:
			return reply(0x4C, 2, 1)
		}
		return reply(0x00, 1)
	case 0xDC:
		return reply(0xD9, 0x1e, 0x58, 60, 0x53, flag(s.LidOpen), flag(s.NoPaper), 1, 0, 0, 0, 0, 0, 0)
	case 0xAF:
		return reply(0xBF, 0x03, 1, 0, 0x04, 2, 0x01, 0x2C, 0x0A, 2, 0x02, 0x40)
	case 0x59:
		if s.Paper == nil {
			return reply(0x00, 1)
		}
		return reply(0x69, s.Paper...)
	case 0x1A:
		if s.Roll != nil {
			return reply(0x1B, s.Roll...)
		}
		return reply(0x1B, 0) // no tag
	case 0x21:
		s.Density = int(d[0])
		return reply(0x31, 1)
	case 0x23:
		s.LabelType = d[0]
		return reply(0x33, 1)
	case 0x01:
		if len(d) != 9 {
			s.problem("PrintStart has %d bytes, want 9", len(d))
			return nil
		}
		s.printing, s.queue, s.counter = true, nil, 0
		s.total = int(binary.BigEndian.Uint16(d))
		s.Color = d[6] == 1
		return reply(0x02, 1)
	case 0x13:
		if len(d) != 13 {
			s.problem("SetPageSize has %d bytes, want 13", len(d))
			return nil
		}
		newPage := b2pro.NewBitmap
		if s.Color {
			newPage = b2pro.NewColorBitmap
		}
		s.page = newPage(int(binary.BigEndian.Uint16(d[2:])), int(binary.BigEndian.Uint16(d)))
		s.copies = int(binary.BigEndian.Uint16(d[4:]))
		s.nextRow = 0
		return reply(0x14, 1)
	case 0xE3:
		if s.page == nil || s.nextRow != s.page.H {
			s.problem("page ended after %d rows", s.nextRow)
			return nil
		}
		for range s.copies {
			s.queue = append(s.queue, s.page)
		}
		if n := s.counter + len(s.queue); n > s.total {
			s.problem("received %d labels in a job of %d", n, s.total)
		}
		s.page = nil
		last := s.nextRow - 1
		return append(reply(0xD3, byte(last>>8), byte(last), 1), reply(0xE4, 1)...)
	case 0xA3:
		if len(s.queue) > 0 && s.StatusFault != 0 && s.counter >= s.FaultAfter {
			fault := s.StatusFault
			if s.FirstFault != 0 {
				fault, s.FirstFault = s.FirstFault, 0
			}
			return reply(0xB3, 0, byte(s.counter), 0, 0, 0, 0, fault, 0, 0, 0, 0)
		}
		if len(s.queue) > 0 {
			s.counter++
			s.Labels = append(s.Labels, s.queue[0])
			s.queue = s.queue[1:]
		}
		// Feed progress deliberately never reaches 100.
		return reply(0xB3, 0, byte(s.counter), 100, 7, 0, 0, 0, 0, 0, 0, 0)
	case 0xF3:
		if s.printing && len(s.queue) > 0 && s.StatusFault == 0 {
			s.problem("job ended after %d of %d labels", s.counter, s.total)
		}
		s.printing = false
		return reply(0xF4, 1)
	}
	s.problem("unknown command %#02x", p.Cmd)
	return reply(0x00, 1)
}

func (s *Printer) row(p b2pro.Packet) {
	d := p.Data
	if s.page == nil || !s.printing {
		s.problem("row outside a page")
		return
	}
	if s.Color != (p.Cmd == 0x8A) {
		s.problem("row %#02x in a job with color %v", p.Cmd, s.Color)
		return
	}
	if s.Color {
		s.colorRow(d)
		return
	}
	pos := int(binary.BigEndian.Uint16(d))
	if pos != s.nextRow {
		s.problem("row %d arrived, expected %d", pos, s.nextRow)
	}
	repeat := int(d[2])
	if p.Cmd == 0x85 {
		repeat = int(d[5])
		bitsRow := d[6:]
		if len(bitsRow) != s.page.Stride {
			s.problem("row %d has %d bytes, want %d", pos, len(bitsRow), s.page.Stride)
			return
		}
		n := 0
		for _, b := range bitsRow {
			n += bits.OnesCount8(b)
		}
		if want := int(d[3]) | int(d[4])<<8; d[2] != 0 || want != n {
			s.problem("row %d claims %d dots, has %d", pos, want, n)
		}
		for i := range repeat {
			copy(s.page.Row(pos+i), bitsRow)
		}
	}
	s.nextRow = pos + repeat
}

// colorRow decodes a row of a black and red label.
func (s *Printer) colorRow(d []byte) {
	mode, d := d[0], d[1:]
	if mode != 3 { // All but mixed rows name the kind of row that follows.
		if want := map[byte]byte{0: 0x84, 1: 0x85, 2: 0x85}[mode]; want == 0 || d[0] != want {
			s.problem("color row of kind %d, %#02x", mode, d[0])
			return
		}
		d = d[1:]
	}
	pos, repeat, data := int(binary.BigEndian.Uint16(d)), int(d[2]), d[3:]
	if pos != s.nextRow {
		s.problem("row %d arrived, expected %d", pos, s.nextRow)
	}
	s.nextRow = pos + repeat
	stride := s.page.Stride
	black, red := make([]byte, stride), make([]byte, stride)
	switch {
	case mode == 0 && len(data) == 0:
	case mode == 1 && len(data) == stride:
		red = data
	case mode == 2 && len(data) == stride:
		black = data
	case mode == 3 && len(data) >= stride:
		dots, reds := data[:stride], data[stride:]
		for i, v := range dots {
			if v == 0 {
				continue
			}
			if len(reds) == 0 {
				s.problem("row %d lacks colors", pos)
				return
			}
			red[i], black[i] = v&reds[0], v&^reds[0]
			reds = reds[1:]
		}
		if len(reds) > 0 {
			s.problem("row %d has %d colors too many", pos, len(reds))
		}
	default:
		s.problem("color row %d of kind %d has %d bytes", pos, mode, len(data))
		return
	}
	for i := pos; i < pos+repeat; i++ {
		copy(s.page.Row(i), black)
		copy(s.page.Red[i*stride:], red)
	}
}
