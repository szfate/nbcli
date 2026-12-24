package b2pro_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/szfate/nbcli/internal/b2pro"
	"github.com/szfate/nbcli/internal/simprinter"
)

func TestMain(m *testing.M) {
	b2pro.PacketInterval = 0 // The simulated printer keeps up.
	os.Exit(m.Run())
}

func open(t *testing.T, sim *simprinter.Printer) *b2pro.Printer {
	t.Helper()
	p, err := b2pro.Open(context.Background(), sim, nil)
	if err != nil {
		t.Fatal(err)
	}
	sim.Commands = nil
	return p
}

// testBitmap mixes noise, long blank stretches and long repeated runs.
func testBitmap() *b2pro.Bitmap {
	b := b2pro.NewBitmap(b2pro.HeadDots, 900)
	r := rand.New(rand.NewSource(1))
	for y := range 100 {
		r.Read(b.Row(y))
	}
	for y := 500; y < 900; y++ {
		b.Row(y)[3] = 0x81
	}
	return b
}

func TestPrint(t *testing.T) {
	sim := &simprinter.Printer{}
	p := open(t, sim)
	b := testBitmap()
	res, err := p.Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{b}, Copies: 3, Density: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(sim.Problems) > 0 {
		t.Fatalf("protocol problems: %v", sim.Problems)
	}
	if res != (b2pro.Result{Printed: 3, Rows: 900, RowsReceived: 900}) {
		t.Errorf("result = %+v", res)
	}
	if len(sim.Labels) != 3 || sim.Density != 4 {
		t.Fatalf("printed %d labels at density %d", len(sim.Labels), sim.Density)
	}
	if got := sim.Labels[0]; got.W != b.W || got.H != b.H || !bytes.Equal(got.Bits, b.Bits) {
		t.Error("the printed image differs from the one sent")
	}
	want := []byte{0x21, 0x1A, 0x23, 0x01, 0xA3, 0x13, 0xE3, 0xA3, 0xA3, 0xA3, 0xF3}
	if !bytes.Equal(sim.Commands, want) {
		t.Errorf("commands = %x, want %x", sim.Commands, want)
	}
}

func TestLabelTypeComesFromTheRoll(t *testing.T) {
	tag := func(labelType byte) []byte { // UID, barcode, serial, limit, used, type, capacity
		return []byte{1, 2, 3, 4, 5, 6, 7, 8, 1, '0', 1, 'P', 2, 0xF4, 0, 2, labelType, 2, 0x76}
	}
	for name, c := range map[string]struct {
		roll []byte
		want byte
	}{
		"with gaps":   {tag(1), 1},
		"transparent": {tag(5), 5},
		"not given":   {tag(0), 1},
		"no tag":      {nil, 1},
	} {
		sim := &simprinter.Printer{Roll: c.roll}
		_, err := open(t, sim).Print(context.Background(), b2pro.Job{Pages: pages(1), Copies: 1, Density: 3})
		if err != nil || sim.LabelType != c.want {
			t.Errorf("%s: sent type %d, want %d, err = %v", name, sim.LabelType, c.want, err)
		}
	}
}

// pages returns n different designs of different heights.
func pages(n int) []*b2pro.Bitmap {
	var out []*b2pro.Bitmap
	for i := range n {
		b := b2pro.NewBitmap(354, 50+i)
		b.Set(i, i)
		out = append(out, b)
	}
	return out
}

func TestSeveralPages(t *testing.T) {
	sim := &simprinter.Printer{}
	in := pages(3)
	res, err := open(t, sim).Print(context.Background(), b2pro.Job{Pages: in, Copies: 2, Density: 3})
	if err != nil || len(sim.Problems) > 0 {
		t.Fatalf("err = %v, problems %v", err, sim.Problems)
	}
	if rows := 50 + 51 + 52; res != (b2pro.Result{Printed: 6, Rows: rows, RowsReceived: rows}) {
		t.Errorf("result = %+v", res)
	}
	if len(sim.Labels) != 6 {
		t.Fatalf("printed %d labels", len(sim.Labels))
	}
	for i, got := range sim.Labels {
		if want := in[i/2]; got.H != want.H || !bytes.Equal(got.Bits, want.Bits) {
			t.Errorf("label %d is not page %d", i+1, i/2+1)
		}
	}
	if n := bytes.Count(sim.Commands, []byte{0x01}); n != 1 {
		t.Errorf("used %d jobs", n)
	}
}

func TestInterruptedJobSaysHowFarItGot(t *testing.T) {
	sim := &simprinter.Printer{StatusFault: 0x02, FaultAfter: 2}
	_, err := open(t, sim).Print(context.Background(), b2pro.Job{Pages: pages(4), Copies: 1, Density: 3})
	var started *b2pro.StartedError
	if !errors.As(err, &started) || started.Printed != 2 || started.Total != 4 || len(sim.Labels) != 2 {
		t.Fatalf("err = %v, %d labels printed", err, len(sim.Labels))
	}
}

// Replies measured on a B2 Pro with a 30x20 mm roll.
var paper30x20 = []byte{0x00, 0x46, 0x00, 0xEC, 0x01, 0x00, 0x3C, 0x00, 0xC8, 0x01, 0x62, 0x01, 0x2C, 0, 0, 0, 0, 0}

func TestLabelSize(t *testing.T) {
	for name, c := range map[string]struct {
		paper []byte
		want  *b2pro.Label
	}{
		"known":       {paper30x20, &b2pro.Label{Width: 30, Height: 20, Gap: 6}},
		"no tag":      {[]byte{0, 0, 0, 0}, nil},
		"zeros":       {make([]byte, 18), nil},
		"unsupported": {nil, nil},
	} {
		got, err := open(t, &simprinter.Printer{Paper: c.paper}).Label(context.Background())
		if err != nil || (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
	if _, err := open(t, &simprinter.Printer{DropOn: 0x59}).Label(context.Background()); !errors.Is(err, b2pro.ErrLinkLost) {
		t.Errorf("dropped link: err = %v", err)
	}
}

func TestPrintFaultIsReportedAndJobEnded(t *testing.T) {
	sim := &simprinter.Printer{StatusFault: 0x02}
	_, err := open(t, sim).Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{testBitmap()}, Copies: 1, Density: 3})
	var started *b2pro.StartedError
	var pe *b2pro.PrinterError
	if !errors.As(err, &started) || !errors.As(err, &pe) || pe.Code != 0x02 {
		t.Fatalf("err = %v", err)
	}
	if sim.Commands[len(sim.Commands)-1] != 0xF3 {
		t.Errorf("job not ended: %x", sim.Commands)
	}
}

func TestSilentPrinter(t *testing.T) {
	t.Parallel()
	t.Run("before start", func(t *testing.T) {
		t.Parallel()
		_, err := open(t, &simprinter.Printer{Mute: 0x21}).Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{testBitmap()}, Copies: 1, Density: 3})
		var started *b2pro.StartedError
		if !errors.Is(err, b2pro.ErrNoReply) || errors.As(err, &started) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("after image data", func(t *testing.T) {
		t.Parallel()
		_, err := open(t, &simprinter.Printer{Mute: 0xA3}).Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{testBitmap()}, Copies: 1, Density: 3})
		var started *b2pro.StartedError
		if !errors.Is(err, b2pro.ErrNoReply) || !errors.As(err, &started) {
			t.Errorf("err = %v", err)
		}
	})
}

// cancelOnRow cancels the job when the first image row is sent.
type cancelOnRow struct {
	*simprinter.Printer
	cancel func()
}

func (c cancelOnRow) Write(b []byte) error {
	if b[2] == 0x85 {
		c.cancel()
	}
	return c.Printer.Write(b)
}

func TestCancelEndsJob(t *testing.T) {
	sim := &simprinter.Printer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p, err := b2pro.Open(ctx, cancelOnRow{sim, cancel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Print(ctx, b2pro.Job{Pages: []*b2pro.Bitmap{testBitmap()}, Copies: 1, Density: 3})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if sim.Commands[len(sim.Commands)-1] != 0xF3 || len(sim.Labels) != 0 {
		t.Errorf("job not ended cleanly: %x, %d labels", sim.Commands, len(sim.Labels))
	}
}

func TestRejectsOtherModels(t *testing.T) {
	for _, model := range []int{4096, 6911, 6913, 1} {
		sim := &simprinter.Printer{Model: model}
		_, err := b2pro.Open(context.Background(), sim, nil)
		if !errors.Is(err, b2pro.ErrUnsupportedModel) || !strings.Contains(err.Error(), fmt.Sprint(model)) {
			t.Errorf("model %d: err = %v", model, err)
		}
		if want := []byte{0xC1, 0x40}; !bytes.Equal(sim.Commands, want) {
			t.Errorf("model %d was sent %x, want only %x", model, sim.Commands, want)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := b2pro.Job{Pages: []*b2pro.Bitmap{testBitmap()}, Copies: 1, Density: 3}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*b2pro.Job){
		"blank":    func(j *b2pro.Job) { j.Pages = []*b2pro.Bitmap{testBitmap(), b2pro.NewBitmap(100, 100)} },
		"too wide": func(j *b2pro.Job) { b := b2pro.NewBitmap(577, 10); b.Set(0, 0); j.Pages = []*b2pro.Bitmap{b} },
		"copies 0": func(j *b2pro.Job) { j.Copies = 0 },
		"copies":   func(j *b2pro.Job) { j.Copies = b2pro.MaxLabels + 1 },
		"total":    func(j *b2pro.Job) { j.Pages = append(j.Pages, j.Pages[0]); j.Copies = b2pro.MaxLabels/2 + 1 },
		"no pages": func(j *b2pro.Job) { j.Pages = nil },
		"density":  func(j *b2pro.Job) { j.Density = 6 },
	} {
		j := ok
		change(&j)
		if j.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestHandshakeSurvivesLostGreeting(t *testing.T) {
	t.Parallel()
	sim := &simprinter.Printer{LostHellos: 1}
	if _, err := b2pro.Open(context.Background(), sim, nil); err != nil {
		t.Fatal(err)
	}
}

func TestDroppedLinkIsReportedQuickly(t *testing.T) {
	t.Parallel()
	start := time.Now()
	_, err := open(t, &simprinter.Printer{DropOn: 0xE3}).Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{testBitmap()}, Copies: 1, Density: 3})
	var started *b2pro.StartedError
	if !errors.Is(err, b2pro.ErrLinkLost) || !errors.As(err, &started) {
		t.Errorf("err = %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

// keepRows records the image rows sent, as hex.
type keepRows struct {
	*simprinter.Printer
	rows []string
}

func (k *keepRows) Write(b []byte) error {
	if b[2] == 0x8A {
		k.rows = append(k.rows, hex.EncodeToString(b))
	}
	return k.Printer.Write(b)
}

// The expected packets were sent to a real printer by niimbluelib (issue 22).
func TestColorRowsMatchCapture(t *testing.T) {
	b := b2pro.NewColorBitmap(576, 266)
	fill := func(plane []byte, from, to int, dots string) {
		row, err := hex.DecodeString(dots)
		if err != nil {
			t.Fatal(err)
		}
		for y := from; y < to; y++ {
			copy(plane[y*b.Stride:], row)
		}
	}
	const zeros = "0000000000000000000000000000000000000000"
	sides := zeros + "0f8000000000000000000000000007c0"
	fill(b.Red, 148, 153, sides)
	for y := 148; y < 153; y++ {
		copy(b.Row(y)[42:], bytes.Repeat([]byte{0xff}, 15))
	}
	fill(b.Bits, 261, 266, zeros+zeros+"0000"+"fffffffffffffffffffffffffffffc")
	k := &keepRows{Printer: &simprinter.Printer{}}
	p, err := b2pro.Open(context.Background(), k, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{b}, Copies: 1, Density: 3}); err != nil || len(k.Problems) > 0 {
		t.Fatalf("err = %v, problems %v", err, k.Problems)
	}
	sent := strings.Join(k.rows, "\n")
	for _, want := range []string{
		"55558a0500840000" + "94", // blank rows
		"55558a4d0285010505" + zeros + zeros + "0000" + "fffffffffffffffffffffffffffffc",
		"55558a5f0300940500" + zeros[2:] + "0f8000000000000000000000000007c0",
	} {
		if !strings.Contains(sent, want) {
			t.Errorf("no packet starts with %s in\n%s", want, sent)
		}
	}
}

func TestPrintInColor(t *testing.T) {
	b := b2pro.NewColorBitmap(b2pro.HeadDots, 700)
	r := rand.New(rand.NewSource(1))
	r.Read(b.Bits[:300*b.Stride]) // rows 0-299 have black, 100-399 red, the rest neither
	r.Read(b.Red[100*b.Stride : 400*b.Stride])
	for i := range b.Red {
		b.Red[i] &^= b.Bits[i]
	}
	sim := &simprinter.Printer{}
	res, err := open(t, sim).Print(context.Background(), b2pro.Job{Pages: []*b2pro.Bitmap{b}, Copies: 2, Density: 3})
	if err != nil || len(sim.Problems) > 0 {
		t.Fatalf("err = %v, problems %v", err, sim.Problems)
	}
	if !sim.Color || res.Printed != 2 || len(sim.Labels) != 2 {
		t.Fatalf("color %v, result %+v, %d labels", sim.Color, res, len(sim.Labels))
	}
	if got := sim.Labels[1]; !bytes.Equal(got.Bits, b.Bits) || !bytes.Equal(got.Red, b.Red) {
		t.Error("the printed image differs from the one sent")
	}
	mixed := b2pro.Job{Pages: []*b2pro.Bitmap{b, testBitmap()}, Copies: 1, Density: 3}
	if mixed.Validate() == nil {
		t.Error("a job with and without color was accepted")
	}
}

func TestRollRunsOut(t *testing.T) {
	t.Parallel()
	for first, want := range map[byte]byte{0: 0x02, 0x08: 0x02} {
		sim := &simprinter.Printer{FirstFault: first, StatusFault: 0x02}
		_, err := open(t, sim).Print(context.Background(), b2pro.Job{Pages: pages(1), Copies: 1, Density: 3})
		var fault *b2pro.PrinterError
		if !errors.As(err, &fault) || fault.Code != want {
			t.Errorf("first fault %#x: err = %v, want code %#x", first, err, want)
		}
	}
}
