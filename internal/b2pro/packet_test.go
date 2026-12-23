package b2pro

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEncode(t *testing.T) {
	for _, c := range []struct {
		p    Packet
		want string
	}{
		{Packet{cmdConnect, []byte{1}}, "03 5555 c1 01 01 c1 aaaa"},
		{Packet{cmdPrinterInfo, []byte{8}}, "5555 40 01 08 49 aaaa"},
		{Packet{cmdHeartbeat, []byte{4}}, "5555 dc 01 04 d9 aaaa"},
	} {
		if got := c.p.Encode(); !bytes.Equal(got, unhex(t, c.want)) {
			t.Errorf("got %x, want %s", got, c.want)
		}
	}
}

func TestDecoder(t *testing.T) {
	a := Packet{0xB3, []byte{0, 1, 100, 7}}
	b := Packet{0xE4, []byte{0x55}} // data that looks like half a header
	bad := a.Encode()
	bad[5] ^= 0xFF
	stream := bytes.Join([][]byte{{0x00, 0x55}, a.Encode(), bad, b.Encode()}, nil)
	for size := 1; size <= len(stream); size++ {
		var d Decoder
		var got []Packet
		for i := 0; i < len(stream); i += size {
			got = append(got, d.Feed(stream[i:min(i+size, len(stream))])...)
		}
		if len(got) != 2 || got[0].Cmd != a.Cmd || !bytes.Equal(got[0].Data, a.Data) || got[1].Cmd != b.Cmd || !bytes.Equal(got[1].Data, b.Data) {
			t.Fatalf("chunks of %d: got %v", size, got)
		}
	}
}

// replay answers requests from a recorded session.
type replay struct {
	answers map[string][]byte
	recv    func([]byte)
}

func (r *replay) Listen(f func([]byte)) error { r.recv = f; return nil }
func (r *replay) Close() error                { return nil }
func (r *replay) Connected() bool             { return true }
func (r *replay) Write(b []byte) error {
	if a, ok := r.answers[string(b)]; ok {
		r.recv(a)
	}
	return nil
}

// A session recorded from a B2 Pro with a 30x20 mm roll. The serial numbers and
// the roll's identity are made up.
var b2ProSession = [][2]string{
	{"03 5555 c1 01 01 c1 aaaa", "5555 c2 01 03 c0 aaaa"},
	{"5555 40 01 08 49 aaaa", "5555 48 02 1b00 51 aaaa"},
	{"5555 dc 01 04 d9 aaaa", "5555 d9 0d 2016644c000001000000000000 cb aaaa"},
	{"5555 40 01 0b 4a aaaa", "5555 4b 0a 49303030303030303031 39 aaaa"},
	{"5555 40 01 09 48 aaaa", "5555 49 02 020d 44 aaaa"},
	{"5555 40 01 0c 4d aaaa", "5555 4c 02 0201 4d aaaa"},
	{"5555 59 01 01 59 aaaa", "5555 69 12 004600ec01003c00c80162012c0000000000 6a aaaa"},
	{"5555 af 01 01 af aaaa", "5555bf7d0101000201010301000402012c0501010602640007020501080205010904000000170a0202400b0210250c01010d01020e01010f010310010711020401120100130200001401031501001601001701011805010f0000001901011a010f1b01001c01001d01001e02000020020fdc2101032201012304000038002401073aaaaa"},
	{"5555 1a 01 01 1a aaaa", "5555 1b 2e 01020304050607080d30313233343536373839303132105043304830303030303030303030303101800058010140 e1 aaaa"},
}

func TestStatusFromRecordedB2Pro(t *testing.T) {
	r := &replay{answers: map[string][]byte{}}
	for _, x := range b2ProSession {
		r.answers[string(unhex(t, x[0]))] = unhex(t, x[1])
	}
	p, err := Open(context.Background(), r, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Label == nil || *s.Label != (Label{Width: 30, Height: 20, Gap: 6}) {
		t.Errorf("label = %+v", s.Label)
	}
	roll := s.Roll
	s.Roll, s.Label = nil, nil
	want := Status{Model: "B2 Pro", Serial: "I000000001", Firmware: "2.13", Hardware: "2.01", DPI: 300, BatteryPercent: 100, LidClosed: true, PaperLoaded: true}
	if s != want {
		t.Errorf("got %+v, want %+v", s, want)
	}
	if roll == nil || *roll != (Roll{Barcode: "0123456789012", Serial: "PC0H000000000001", LabelType: 1, Used: 88, Limit: 384, Capacity: 320}) {
		t.Errorf("roll = %+v", roll)
	}
}

func TestParseRollRejectsUnknownLayouts(t *testing.T) {
	good := unhex(t, "01020304050607080d30313233343536373839303132105043304830303030303030303030303101800058010140")
	if parseRoll(good) == nil {
		t.Fatal("valid roll rejected")
	}
	for n := range good {
		if n == len(good)-2 {
			continue // The capacity field is optional.
		}
		if r := parseRoll(good[:n]); r != nil {
			t.Errorf("%d bytes: got %+v", n, r)
		}
	}
}

func TestParseDPI(t *testing.T) {
	for in, want := range map[string]int{
		"04 02 012c":          300,
		"01 01 00 04 02 00cb": 203,
		"":                    0,
		"01 01 00":            0,
		"04 02 01":            0, // cut off
		"04 01 2c 04 02 012c": 300,
		"ff":                  0,
	} {
		if got := parseDPI(unhex(t, in)); got != want {
			t.Errorf("%q: got %d, want %d", in, got, want)
		}
	}
}

func TestPrintErrorWithoutCode(t *testing.T) {
	var pe *PrinterError
	if !errors.As(printError(Packet{Cmd: respPrintError}), &pe) {
		t.Fatal("not a PrinterError")
	}
}
