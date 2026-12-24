package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/bmp"

	"github.com/szfate/nbcli/internal/b2pro"
	"github.com/szfate/nbcli/internal/simprinter"
)

func TestMain(m *testing.M) {
	b2pro.PacketInterval = 0 // The simulated printer keeps up.
	os.Exit(m.Run())
}

// setup isolates the config and replaces Bluetooth with a simulated printer.
func setup(t *testing.T, sim *simprinter.Printer) {
	t.Helper()
	t.Setenv("NBCLI_CONFIG", filepath.Join(t.TempDir(), "sub", "config.json"))
	fakeFind(t, func() (b2pro.Transport, error) { return sim, nil })
	fakeMine(t)
}

// fakeMine sets which printers are on USB or paired with this computer.
func fakeMine(t *testing.T, names ...string) {
	t.Helper()
	old := myPrinters
	t.Cleanup(func() { myPrinters = old })
	myPrinters = func() ([]string, error) { return names, nil }
}

func fakeFind(t *testing.T, dial func() (b2pro.Transport, error)) {
	t.Helper()
	oldFind, oldPause := find, retryPause
	t.Cleanup(func() { find, retryPause = oldFind, oldPause })
	retryPause = 0
	find = func(_ context.Context, name string) (func() (b2pro.Transport, error), error) {
		if name != "B2 Pro-TEST" {
			t.Errorf("connected to %q", name)
		}
		return dial, nil
	}
}

func cli(stdin string, args ...string) (string, error) {
	var out, errOut bytes.Buffer
	err := run(context.Background(), args, strings.NewReader(stdin), &out, &errOut)
	return out.String(), err
}

func TestPreviewMatchesPrint(t *testing.T) {
	sim := &simprinter.Printer{}
	setup(t, sim)
	if _, err := cli("", "config", "--printer", "B2 Pro-TEST", "--size", "50x30", "--density", "2"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "p.png")
	if _, err := cli("", "preview", "--text", "Shelf 4", "--qr", "https://example.com/4", "-o", file); err != nil {
		t.Fatal(err)
	}
	out, err := cli("", "print", "--text", "Shelf 4", "--qr", "https://example.com/4", "--copies", "2")
	if err != nil {
		t.Fatal(err)
	}
	var res b2pro.Result
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Printed != 2 {
		t.Fatalf("output %s (%v)", out, err)
	}
	if len(sim.Problems) > 0 || len(sim.Labels) != 2 || sim.Density != 2 {
		t.Fatalf("problems %v, %d labels, density %d", sim.Problems, len(sim.Labels), sim.Density)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := sim.Labels[0]
	if img.Bounds() != image.Rect(0, 0, b.W, b.H) {
		t.Fatalf("preview is %v, print is %dx%d", img.Bounds(), b.W, b.H)
	}
	for y := range b.H {
		for x := range b.W {
			if r, _, _, _ := img.At(x, y).RGBA(); (r == 0) != b.Black(x, y) {
				t.Fatalf("dot %d,%d differs between preview and print", x, y)
			}
		}
	}
}

func TestStdin(t *testing.T) {
	sim := &simprinter.Printer{}
	setup(t, sim)
	args := []string{"print", "-", "--size", "50x30", "--printer", "B2 Pro-TEST"} // flags after input
	if _, err := cli("\ufeffShelf 4\r\n", args...); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 20, 10))); err != nil {
		t.Fatal(err)
	}
	if _, err := cli(buf.String(), args...); err != nil {
		t.Fatal(err)
	}
	if len(sim.Labels) != 2 || len(sim.Problems) > 0 {
		t.Fatalf("%d labels, problems %v", len(sim.Labels), sim.Problems)
	}
}

func TestImageFormats(t *testing.T) {
	// The left half is black in each 20x10 image.
	img := image.NewGray(image.Rect(0, 0, 20, 10))
	for i := range img.Pix {
		if i%20 >= 10 {
			img.Pix[i] = 0xff
		}
	}
	var bmpData bytes.Buffer
	if err := bmp.Encode(&bmpData, img); err != nil {
		t.Fatal(err)
	}
	decode := func(s string) []byte {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for name, data := range map[string][]byte{
		"bmp":           bmpData.Bytes(),
		"webp-lossless": decode("UklGRigAAABXRUJQVlA4TBsAAAAvE0ACAA8w//M///MfeBAIEA78vxpwENH/IBcA"),
		"webp-lossy":    decode("UklGRj4AAABXRUJQVlA4IDIAAAAQAwCdASoUAAoAPm0skkWkIqGYBABABsS0gAAuHBkDBwAA/v6HpP//1S9f/AAK4mAAAA=="),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out.png")
			if err := os.WriteFile(in, data, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, input := range []string{in, "-"} {
				if _, err := cli(string(data), "preview", input, "--size", "40x20", "-o", out); err != nil {
					t.Fatalf("input %s: %v", input, err)
				}
				b, err := os.ReadFile(out)
				if err != nil {
					t.Fatal(err)
				}
				got, err := png.Decode(bytes.NewReader(b))
				if err != nil {
					t.Fatal(err)
				}
				w, h := got.Bounds().Dx(), got.Bounds().Dy()
				left, _, _, _ := got.At(w/4, h/2).RGBA()
				right, _, _, _ := got.At(w*3/4, h/2).RGBA()
				if left != 0 || right != 0xffff {
					t.Errorf("input %s: left %#x, right %#x, want black and white", input, left, right)
				}
			}
		})
	}
}

func TestTextThatStartsLikeAnImage(t *testing.T) {
	for _, text := range []string{"BMW parts", "GIF89a", "BMÜ 4"} {
		out := filepath.Join(t.TempDir(), "out.png")
		if _, err := cli(text, "preview", "-", "--size", "50x30", "-o", out); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestNotReady(t *testing.T) {
	for want, sim := range map[string]*simprinter.Printer{"lid is open": {LidOpen: true}, "no paper": {NoPaper: true}} {
		setup(t, sim)
		_, err := cli("", "print", "--text", "x", "--size", "50x30", "--printer", "B2 Pro-TEST")
		if err == nil || !strings.Contains(err.Error(), want) || bytes.Contains(sim.Commands, []byte{0x01}) {
			t.Errorf("err = %v, commands %x", err, sim.Commands)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	setup(t, &simprinter.Printer{})
	for want, args := range map[string][]string{
		"no command":        {},
		"unknown command":   {"frobnicate"},
		"command \"frob\"":  {"help", "frob"},
		"nbcli help scan":   {"scan", "--copies", "2"},
		"size is unknown":   {"print", "--text", "x", "--printer", "B2 Pro-TEST"},
		"add --size":        {"preview", "--text", "x", "-o", "x.png"},
		"at most 100":       {"print", "--text", "a\nb", "--lines", "--copies", "51"},
		"--lines needs":     {"print", "--qr", "x", "--lines"},
		"only be used once": {"print", "-", "-"},
		"no printer chosen": {"print", "--text", "x", "--size", "50x30"},
		"no output file":    {"preview", "--text", "x", "--size", "50x30"},
		"copies must":       {"print", "--text", "x", "--size", "50x30", "--copies", "101"},
		"unexpected":        {"status", "a.png"},
		"only apply to":     {"print", "--text", "x", "--size", "50x30", "--rotate", "90"},
		"density must":      {"config", "--density", "9"},
		"timeout must":      {"config", "--timeout", "301"},
	} {
		if _, err := cli("", args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v, want %q", args, err, want)
		}
	}
}

func TestVersion(t *testing.T) {
	setup(t, nil)
	old := version
	t.Cleanup(func() { version = old })
	version = "v1.2.3"
	for _, arg := range []string{"version", "--version"} {
		if out, err := cli("", arg); err != nil || out != "nbcli 1.2.3\n" {
			t.Errorf("%s: %q, %v", arg, out, err)
		}
	}
	version = ""
	if out, err := cli("", "version"); err != nil || len(strings.Fields(out)) != 2 {
		t.Errorf("not a release: %q, %v", out, err)
	}
}

func TestConnectIsRetried(t *testing.T) {
	setup(t, nil)
	for failures, wantErr := range map[int]bool{2: false, 3: true} {
		dials := 0
		fakeFind(t, func() (b2pro.Transport, error) {
			if dials++; dials <= failures {
				return nil, errors.New("link dropped")
			}
			return &simprinter.Printer{}, nil
		})
		if _, err := cli("", "status", "--printer", "B2 Pro-TEST"); (err != nil) != wantErr || dials != 3 {
			t.Errorf("%d failures: err = %v after %d attempts", failures, err, dials)
		}
	}
}

func TestOtherModelNeverPrints(t *testing.T) {
	sim := &simprinter.Printer{Model: 4096}
	setup(t, sim)
	_, err := cli("", "print", "--text", "x", "--size", "30x20", "--printer", "B2 Pro-TEST")
	if !errors.Is(err, b2pro.ErrUnsupportedModel) || len(sim.Labels) != 0 || !bytes.Equal(sim.Commands, []byte{0xC1, 0x40}) {
		t.Errorf("err = %v, commands %x", err, sim.Commands)
	}
}

func TestOtherModelIsNotRetried(t *testing.T) {
	setup(t, nil)
	dials := 0
	fakeFind(t, func() (b2pro.Transport, error) { dials++; return &simprinter.Printer{Model: 4096}, nil })
	if _, err := cli("", "status", "--printer", "B2 Pro-TEST"); !errors.Is(err, b2pro.ErrUnsupportedModel) || dials != 1 {
		t.Errorf("err = %v after %d attempts", err, dials)
	}
}

func TestFailedPrintIsNotRetried(t *testing.T) {
	sim := &simprinter.Printer{StatusFault: 0x02}
	setup(t, sim)
	if _, err := cli("", "print", "--text", "x", "--size", "50x30", "--printer", "B2 Pro-TEST"); err == nil {
		t.Fatal("no error")
	}
	if n := bytes.Count(sim.Commands, []byte{0x01}); n != 1 {
		t.Errorf("print started %d times", n)
	}
}

func TestLinkLostDuringPrint(t *testing.T) {
	setup(t, nil)
	for _, c := range []struct {
		dropOn byte
		dials  int
		ok     bool
	}{
		{0x21, 2, true},  // setting density: nothing has begun, so try again
		{0x13, 2, true},  // setting the size: still no image data
		{0x85, 1, false}, // image row
		{0xE3, 1, false}, // end of the image
	} {
		sims := []*simprinter.Printer{{DropOn: c.dropOn}, {}}
		dials := 0
		fakeFind(t, func() (b2pro.Transport, error) { dials++; return sims[dials-1], nil })
		_, err := cli("", "print", "--text", "x", "--size", "30x20", "--printer", "B2 Pro-TEST")
		if (err == nil) != c.ok || dials != c.dials {
			t.Errorf("drop on %#x: err = %v after %d attempts", c.dropOn, err, dials)
		}
		if n := len(sims[0].Labels) + len(sims[1].Labels); c.ok && n != 1 {
			t.Errorf("drop on %#x: printed %d labels", c.dropOn, n)
		}
	}
}

// paper returns the printer's reply for a roll of w x h mm labels.
func paper(w, h int) []byte {
	b := make([]byte, 18)
	binary.BigEndian.PutUint16(b[5:], 60) // gap; sizes are in tenths of a mm
	binary.BigEndian.PutUint16(b[7:], uint16(h*10))
	binary.BigEndian.PutUint16(b[11:], uint16(w*10))
	return b
}

func TestLabelSizeChoice(t *testing.T) {
	for name, c := range map[string]struct {
		paper             []byte
		saved, flag       string
		wantSize, warning string
	}{
		"roll":               {paper(30, 20), "", "", "30x20", ""},
		"roll beats saved":   {paper(30, 20), "50x15", "", "30x20", ""},
		"saved as fallback":  {nil, "50x15", "", "50x15", "saved size was used"},
		"flag beats roll":    {paper(30, 20), "", "40x15", "40x15", "loaded labels are 30x20"},
		"flag matching roll": {paper(30, 20), "", "30x20", "30x20", ""},
	} {
		sim := &simprinter.Printer{Paper: c.paper}
		setup(t, sim)
		args := []string{"config", "--printer", "B2 Pro-TEST"}
		if c.saved != "" {
			args = append(args, "--size", c.saved)
		}
		if _, err := cli("", args...); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "p.png")
		for _, args := range [][]string{{"print", "--text", "x"}, {"preview", "--text", "x", "-o", file}} {
			if c.flag != "" {
				args = append(args, "--size", c.flag)
			}
			out, err := cli("", args...)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var got struct{ Size, Warning string }
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			wantWarning := c.warning
			if args[0] == "preview" && c.flag != "" {
				wantWarning = "" // The printer is not asked.
			}
			if got.Size != c.wantSize || (got.Warning == "") != (wantWarning == "") || !strings.Contains(got.Warning, wantWarning) {
				t.Errorf("%s: %s gave %+v", name, args[0], got)
			}
		}
		if len(sim.Problems) > 0 {
			t.Errorf("%s: %v", name, sim.Problems)
		}
	}
}

func TestLinesPrintInOneJob(t *testing.T) {
	sim := &simprinter.Printer{Paper: paper(30, 20)}
	setup(t, sim)
	out, err := cli("One\r\n\r\n  Two\nThree", "print", "-", "--lines", "--printer", "B2 Pro-TEST")
	if err != nil || !strings.Contains(out, `"printed": 3`) {
		t.Fatalf("%s (%v)", out, err)
	}
	if len(sim.Labels) != 3 || bytes.Count(sim.Commands, []byte{0x01}) != 1 || len(sim.Problems) > 0 {
		t.Fatalf("%d labels, commands %x, problems %v", len(sim.Labels), sim.Commands, sim.Problems)
	}
	if bytes.Equal(sim.Labels[0].Bits, sim.Labels[1].Bits) {
		t.Error("labels are identical")
	}
}

func TestSeveralInputs(t *testing.T) {
	setup(t, nil)
	dir := t.TempDir()
	var args []string
	for _, name := range []string{"a.png", "b.png"} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(png.Encode(f, image.NewGray(image.Rect(0, 0, 20, 10))), f.Close()); err != nil {
			t.Fatal(err)
		}
		args = append(args, f.Name())
	}
	if _, err := cli("", append([]string{"preview", "--size", "30x20", "-o", filepath.Join(dir, "p.png")}, args...)...); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"p-1.png", "p-2.png"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Error(err)
		}
	}
	// The second label is blank, so nothing may print.
	blank := filepath.Join(dir, "blank.png")
	white := image.NewGray(image.Rect(0, 0, 20, 10))
	for i := range white.Pix {
		white.Pix[i] = 255
	}
	var buf bytes.Buffer
	if err := errors.Join(png.Encode(&buf, white), os.WriteFile(blank, buf.Bytes(), 0o600)); err != nil {
		t.Fatal(err)
	}
	dials := 0
	sim := &simprinter.Printer{Paper: paper(30, 20)}
	fakeFind(t, func() (b2pro.Transport, error) { dials++; return sim, nil })
	_, err := cli("", "print", args[0], blank, "--printer", "B2 Pro-TEST")
	if err == nil || !strings.Contains(err.Error(), "label 2: the label is blank") || dials != 1 || bytes.Contains(sim.Commands, []byte{0x01}) {
		t.Errorf("err = %v after %d attempts, commands %x", err, dials, sim.Commands)
	}
}

func TestLabelsListsEachPrinterOnce(t *testing.T) {
	setup(t, nil)
	oldFind, oldMine := find, myPrinters
	t.Cleanup(func() { find, myPrinters = oldFind, oldMine })
	small := &simprinter.Printer{Serial: "A", Paper: paper(30, 20)}
	large := &simprinter.Printer{Serial: "B", Paper: paper(40, 30), LidOpen: true}
	sims := map[string]*simprinter.Printer{"usb": small, "small": small, "large": large, "untagged": {Serial: "C"}}
	dials := map[string]int{}
	find = func(_ context.Context, name string) (func() (b2pro.Transport, error), error) {
		return func() (b2pro.Transport, error) {
			dials[name]++
			if sims[name] == nil {
				return nil, errors.New("it is off")
			}
			return sims[name], nil
		}, nil
	}
	myPrinters = func() ([]string, error) { return []string{"usb", "small", "off", "large"}, nil }
	if _, err := cli("", "config", "--printer", "LARGE"); err != nil {
		t.Fatal(err)
	}
	out, err := cli("", "labels", "untagged")
	if err != nil {
		t.Fatal(err)
	}
	var got []loadedLabels
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	want := []struct{ printer, size, problem string }{
		{"usb", "30x20", ""}, {"off", "", "it is off"}, {"large", "40x30", "lid is open"}, {"untagged", "", "could not be read"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %s", out)
	}
	for i, w := range want {
		if g := got[i]; g.Printer != w.printer || g.Size != w.size || (g.Problem == "") != (w.problem == "") || !strings.Contains(g.Problem, w.problem) {
			t.Errorf("got %+v, want %+v", g, w)
		}
	}
	if g := got[0]; g.DPI != 300 || g.Width != 354 || g.Height != 236 {
		t.Errorf("image size: %+v", g)
	}
	if dials["off"] != 2 || dials["large"] != 1 {
		t.Errorf("connection attempts: %v", dials)
	}

	myPrinters = func() ([]string, error) { return nil, nil }
	t.Setenv("NBCLI_CONFIG", filepath.Join(t.TempDir(), "none.json"))
	if _, err := cli("", "labels"); err == nil || !strings.Contains(err.Error(), "no printers to check") {
		t.Errorf("err = %v", err)
	}
}

func TestPrinterIsPicked(t *testing.T) {
	for name, c := range map[string]struct {
		mine    []string
		on      map[string]string // name to serial number
		saved   string
		want    string // the printer that prints
		wantErr string
	}{
		"only one":              {[]string{"a"}, map[string]string{"a": "A"}, "", "a", ""},
		"two, one on":           {[]string{"a", "b"}, map[string]string{"b": "B"}, "", "b", ""},
		"two, both on":          {[]string{"a", "b"}, map[string]string{"a": "A", "b": "B"}, "", "", "several of your printers are on (a, b)"},
		"two, both off":         {[]string{"a", "b"}, nil, "", "", "none of your printers answered"},
		"one, reached two ways": {[]string{"usb", "a"}, map[string]string{"usb": "A", "a": "A"}, "", "usb", ""},
		"saved is off":          {[]string{"a", "b"}, map[string]string{"b": "B"}, "a", "", "it is off"},
		"none":                  {nil, map[string]string{"stranger": "S"}, "", "", "no printer chosen"},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t, nil)
			fakeMine(t, c.mine...)
			sims := map[string]*simprinter.Printer{}
			for name, serial := range c.on {
				sims[name] = &simprinter.Printer{Serial: serial, Paper: paper(30, 20)}
			}
			find = func(_ context.Context, name string) (func() (b2pro.Transport, error), error) {
				return func() (b2pro.Transport, error) {
					if sims[name] == nil {
						return nil, errors.New("it is off")
					}
					return sims[name], nil
				}, nil
			}
			if c.saved != "" {
				if _, err := cli("", "config", "--printer", c.saved); err != nil {
					t.Fatal(err)
				}
			}
			_, err := cli("", "print", "--text", "x")
			if c.wantErr == "" && err != nil || c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
				t.Errorf("err = %v, want %q", err, c.wantErr)
			}
			for name, sim := range sims {
				if printed := len(sim.Labels) == 1; printed != (name == c.want) {
					t.Errorf("%s printed %d labels", name, len(sim.Labels))
				}
			}
		})
	}
}

type closeSignal struct {
	*simprinter.Printer
	closed chan struct{}
}

func (c closeSignal) Close() error { c.closed <- struct{}{}; return nil }

func TestTimeoutPerPrinter(t *testing.T) {
	setup(t, nil)
	fakeMine(t, "hangs", "on")
	release, closed := make(chan struct{}), make(chan struct{})
	find = func(_ context.Context, name string) (func() (b2pro.Transport, error), error) {
		return func() (b2pro.Transport, error) {
			if name == "hangs" {
				<-release
				return closeSignal{&simprinter.Printer{}, closed}, nil
			}
			return &simprinter.Printer{Paper: paper(30, 20)}, nil
		}, nil
	}
	if _, err := cli("", "config", "--timeout", "1"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, err := cli("", "labels")
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < time.Second || d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	var got []loadedLabels
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Problem != "no answer within 1s" || got[1].Size != "30x20" {
		t.Errorf("got %s", out)
	}
	if _, err := cli("", "print", "--text", "x"); err != nil {
		t.Errorf("print with one printer on: %v", err)
	}
	close(release)
	for range 2 { // Connections that came too late, for labels and print, are not left open.
		select {
		case <-closed:
		case <-time.After(3 * time.Second):
			t.Fatal("late connection left open")
		}
	}
}

func TestTimeoutEndsWhenConnected(t *testing.T) {
	setup(t, &simprinter.Printer{})
	o := options{printer: "B2 Pro-TEST", limit: 50 * time.Millisecond}
	err := withPrinter(context.Background(), o, io.Discard, func(p *b2pro.Printer) error {
		time.Sleep(100 * time.Millisecond)
		_, err := p.Status(context.Background())
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

func TestLabelsLeft(t *testing.T) {
	loaded := &b2pro.Label{Width: 30, Height: 20}
	for used, want := range map[int]int{93: 227, 330: 0} {
		s := b2pro.Status{LidClosed: true, PaperLoaded: true, Label: loaded, Roll: &b2pro.Roll{Used: used, Capacity: 320}}
		if l := describe("p", s); l.Left == nil || *l.Left != want || l.Problem != "" {
			t.Errorf("%d used: %+v", used, l)
		}
	}
	if l := describe("p", b2pro.Status{Label: loaded, Roll: &b2pro.Roll{}}); l.Left != nil {
		t.Errorf("unknown capacity: %d left", *l.Left)
	}
}

func TestColorOptions(t *testing.T) {
	sim := &simprinter.Printer{}
	setup(t, sim)
	dir := t.TempDir()
	red := image.NewRGBA(image.Rect(0, 0, 20, 10))
	for i := range red.Pix {
		red.Pix[i] = []byte{255, 0, 0, 255}[i%4]
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, red); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "red.png")
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	to := []string{"--size", "50x30", "--printer", "B2 Pro-TEST"}
	for i, args := range [][]string{{file, "--color"}, {"--text", "Hot", "--red"}, {"--text", "Hot"}} {
		if _, err := cli("", append(append([]string{"print"}, args...), to...)...); err != nil || len(sim.Problems) > 0 {
			t.Fatalf("%v: err = %v, problems %v", args, err, sim.Problems)
		}
		if want := i < 2; sim.Color != want || (sim.Labels[i].Red != nil) != want {
			t.Errorf("%v: color is %v", args, sim.Color)
		}
	}
	if b := sim.Labels[0]; !b.IsRed(b.W/2, b.H/2) || b.Black(b.W/2, b.H/2) {
		t.Error("the red image did not print red")
	}
	preview := filepath.Join(dir, "p.png")
	if _, err := cli("", "preview", file, "--color", "-o", preview, "--size", "50x30"); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(preview)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(288, 177).RGBA(); r != 0xffff || g != 0 || b != 0 {
		t.Errorf("the preview shows %x %x %x, want red", r, g, b)
	}
	if _, err := cli("", append([]string{"print", file, "--red"}, to...)...); err == nil || !strings.Contains(err.Error(), "--color") {
		t.Errorf("--red with an image: err = %v", err)
	}
}
