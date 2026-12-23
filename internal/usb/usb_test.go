package usb

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"

	"github.com/szfate/nbcli/internal/b2pro"
	"github.com/szfate/nbcli/internal/simprinter"
)

func TestOnlyPrinterPortsAreUsed(t *testing.T) {
	got := printers([]*enumerator.PortDetails{
		{Name: "COM4"},
		{Name: "COM7", IsUSB: true, VID: "15A2", PID: "300A"},
		{Name: "COM9", IsUSB: true, VID: "3513", PID: "0002", SerialNumber: "X1"},
	})
	if len(got) != 1 || got[0] != (Port{Name: "COM9", Serial: "X1"}) {
		t.Fatalf("got %+v", got)
	}
	if _, err := only(nil); err == nil {
		t.Error("no ports accepted")
	}
	if _, err := only(append(got, got...)); err == nil {
		t.Error("two ports accepted")
	}
}

// fakePort is a serial port with a simulated printer behind it. It accepts only
// a few bytes per write, as a real port may.
type fakePort struct {
	serial.Port // unused methods panic
	sim         *simprinter.Printer
	mu          sync.Mutex
	in          []byte
	unplugged   bool
}

func (f *fakePort) SetReadTimeout(time.Duration) error { return nil }
func (f *fakePort) Close() error                       { return nil }

func (f *fakePort) Read(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unplugged {
		return 0, errors.New("unplugged")
	}
	if len(f.in) == 0 {
		time.Sleep(time.Millisecond)
	}
	n := copy(b, f.in)
	f.in = f.in[n:]
	return n, nil
}

func (f *fakePort) Write(b []byte) (int, error) {
	n := min(len(b), 20)
	return n, f.sim.Write(b[:n])
}

func newFake(sim *simprinter.Printer) *fakePort {
	f := &fakePort{sim: sim}
	_ = sim.Listen(func(b []byte) {
		f.mu.Lock()
		f.in = append(f.in, b...)
		f.mu.Unlock()
	})
	return f
}

func TestPrintOverSerial(t *testing.T) {
	sim := &simprinter.Printer{}
	c := newConn(newFake(sim))
	defer c.Close()
	p, err := b2pro.Open(context.Background(), c, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := b2pro.NewBitmap(354, 236)
	for y := range b.H {
		b.Set(y, y)
	}
	if _, err := p.Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{b}, Copies: 1, Density: 3}); err != nil {
		t.Fatal(err)
	}
	if len(sim.Labels) != 1 || len(sim.Problems) > 0 {
		t.Fatalf("%d labels, problems %v", len(sim.Labels), sim.Problems)
	}
}

func TestUnpluggingIsReported(t *testing.T) {
	f := newFake(&simprinter.Printer{})
	f.unplugged = true
	c := newConn(f)
	defer c.Close()
	if _, err := b2pro.Open(context.Background(), c, nil); !errors.Is(err, b2pro.ErrLinkLost) {
		t.Fatalf("err = %v", err)
	}
}
