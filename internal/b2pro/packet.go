// Package b2pro implements the label printer protocol as spoken by the
// B2 Pro. It performs no I/O of its own: bytes go through a Transport.
//
// The protocol was worked out by the niimbluelib and niimbot-web-bluetooth
// projects and the NIIMBOT Community Wiki.
package b2pro

import "bytes"

// Request commands.
const (
	cmdPrintStart    = 0x01
	cmdSetPageSize   = 0x13
	cmdRfidInfo      = 0x1A
	cmdSetDensity    = 0x21
	cmdSetLabelType  = 0x23
	cmdPrinterInfo   = 0x40
	cmdPaperInfo     = 0x59
	cmdEmptyRow      = 0x84
	cmdBitmapRow     = 0x85
	cmdColorRow      = 0x8A
	cmdPrintStatus   = 0xA3
	cmdPrinterStatus = 0xA5
	cmdCapabilities  = 0xAF
	cmdConnect       = 0xC1
	cmdHeartbeat     = 0xDC
	cmdPageEnd       = 0xE3
	cmdPrintEnd      = 0xF3
)

// Response commands.
const (
	respNotSupported  = 0x00
	respPrintStart    = 0x02
	respSetPageSize   = 0x14
	respRfidInfo      = 0x1B
	respSetDensity    = 0x31
	respSetLabelType  = 0x33
	respPaperInfo     = 0x69
	respPrintStatus   = 0xB3
	respPrinterStatus = 0xB5
	respCapabilities  = 0xBF
	respConnect       = 0xC2
	respRowsReceived  = 0xD3
	respHeartbeat     = 0xD9
	respPrintError    = 0xDB
	respPageEnd       = 0xE4
	respPrintEnd      = 0xF4
)

// Packet is one decoded protocol frame.
type Packet struct {
	Cmd  byte
	Data []byte
}

func checksum(cmd byte, data []byte) byte {
	c := cmd ^ byte(len(data))
	for _, b := range data {
		c ^= b
	}
	return c
}

// Encode frames the packet: 55 55 cmd len data crc AA AA. The connect packet
// additionally carries a leading 0x03.
func (p Packet) Encode() []byte {
	out := make([]byte, 0, len(p.Data)+8)
	if p.Cmd == cmdConnect {
		out = append(out, 0x03)
	}
	out = append(out, 0x55, 0x55, p.Cmd, byte(len(p.Data)))
	out = append(out, p.Data...)
	return append(out, checksum(p.Cmd, p.Data), 0xAA, 0xAA)
}

// Decoder reassembles packets from a byte stream. One notification may carry
// several packets, and one packet may span several notifications.
type Decoder struct{ buf []byte }

// Feed appends received bytes and returns every packet completed by them.
// Bytes that cannot belong to a valid packet are skipped.
func (d *Decoder) Feed(b []byte) []Packet {
	d.buf = append(d.buf, b...)
	var out []Packet
	for {
		i := bytes.Index(d.buf, []byte{0x55, 0x55})
		if i < 0 {
			// Keep a trailing 0x55: it may be the first half of a header.
			if n := len(d.buf); n > 0 && d.buf[n-1] == 0x55 {
				d.buf = d.buf[n-1:]
			} else {
				d.buf = nil
			}
			return out
		}
		d.buf = d.buf[i:]
		if len(d.buf) < 4 {
			return out
		}
		if d.buf[2] == 0x55 { // A stray 0x55 before the header; no reply uses this command.
			d.buf = d.buf[1:]
			continue
		}
		n := int(d.buf[3])
		if len(d.buf) < n+7 {
			return out
		}
		data := d.buf[4 : 4+n]
		if d.buf[4+n] != checksum(d.buf[2], data) || d.buf[5+n] != 0xAA || d.buf[6+n] != 0xAA {
			d.buf = d.buf[1:]
			continue
		}
		out = append(out, Packet{Cmd: d.buf[2], Data: bytes.Clone(data)})
		d.buf = d.buf[n+7:]
	}
}

func u16(v int) (hi, lo byte) { return byte(v >> 8), byte(v) }
