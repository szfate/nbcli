// Command nbcli prints labels on a B2 Pro label printer over USB or Bluetooth.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/szfate/nbcli/internal/b2pro"
	"github.com/szfate/nbcli/internal/ble"
	"github.com/szfate/nbcli/internal/classic"
	"github.com/szfate/nbcli/internal/config"
	"github.com/szfate/nbcli/internal/label"
	"github.com/szfate/nbcli/internal/usb"
)

// find locates the named printer and returns a function that connects to it. Both
// may give up when ctx ends.
// Tests replace it.
var find = func(ctx context.Context, name string) (func() (b2pro.Transport, error), error) {
	if strings.EqualFold(name, "usb") {
		port, err := usb.Find()
		if err != nil {
			return nil, err
		}
		return func() (b2pro.Transport, error) {
			c, err := usb.Connect(port)
			if err != nil {
				return nil, err
			}
			return c, nil
		}, nil
	}
	// A printer paired with Windows is reached over Bluetooth Classic, which is
	// steadier there than Low Energy.
	paired, ok, err := classic.Find(name)
	if err != nil {
		return nil, err
	}
	if ok {
		return func() (b2pro.Transport, error) { return classic.Connect(ctx, paired) }, nil
	}
	d, err := ble.Find(ctx, name)
	if err != nil {
		return nil, err
	}
	return func() (b2pro.Transport, error) {
		c, err := ble.Connect(d)
		if err != nil {
			return nil, err
		}
		return c, nil
	}, nil
}

// Bluetooth links can drop, mostly soon after connecting, so commands that have
// not begun printing are retried.
const maxAttempts = 3

const maxTimeout = 300 // seconds

// myPrinters lists printers that belong to this computer: those on USB and those
// paired with it. Others in range may be someone else's. Tests replace it.
var myPrinters = func() ([]string, error) {
	var names []string
	ports, usbErr := usb.List()
	if len(ports) > 0 {
		names = append(names, "usb")
	}
	paired, pairedErr := classic.Paired()
	for _, d := range paired {
		names = append(names, d.Name)
	}
	return names, errors.Join(usbErr, pairedErr)
}

var retryPause = time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// version is set when a release is built: see .github/package.sh.
var version string

// currentVersion returns the version without the tag's "v". Programs built with
// go install or go build take it from what Go recorded.
func currentVersion() string {
	v := version
	if info, ok := debug.ReadBuildInfo(); v == "" && ok {
		v = info.Main.Version
	}
	if v == "" || v == "(devel)" {
		return "unknown"
	}
	return strings.TrimPrefix(v, "v")
}

type options struct {
	printer, size, text, qr, out string
	density, copies, rotate      int
	attempts                     int           // to reach the printer; 0 means maxAttempts
	timeout                      int           // seconds to reach each of several printers; 0 means no limit
	limit                        time.Duration // to reach this printer; 0 means none
	dither, debug, lines         bool
	color, red                   bool
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("no command given: see nbcli help")
	}
	cmd, args := args[0], args[1:]

	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		return writeHelp(stdout, args)
	}
	if cmd == "--version" {
		cmd = "version"
	}
	var o options
	fs, maxInputs := newFlags(cmd, &o)
	if fs == nil {
		return fmt.Errorf("unknown command %q: see nbcli help", cmd)
	}
	inputs, err := parse(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return writeHelp(stdout, []string{cmd})
	}
	if err != nil {
		return fmt.Errorf("%w: see nbcli help %s", err, cmd)
	}
	if len(inputs) > maxInputs {
		return fmt.Errorf("unexpected argument %q: see nbcli help %s", inputs[maxInputs], cmd)
	}

	if cmd == "guide" {
		_, err := io.WriteString(stdout, guide())
		return err
	}
	if cmd == "version" {
		_, err := fmt.Fprintln(stdout, "nbcli", currentVersion())
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if !set["timeout"] {
		o.timeout = cfg.Timeout
	}
	if o.timeout < 0 || o.timeout > maxTimeout {
		return fmt.Errorf("timeout must be between 0 and %d seconds, where 0 means no limit", maxTimeout)
	}

	switch cmd {
	case "scan":
		return runScan(ctx, stdout)
	case "labels":
		return runLabels(ctx, inputs, cfg.Printer, o, stdout, stderr)
	case "config":
		return runConfig(cfg, o, set, stdout)
	}

	if !set["printer"] {
		o.printer = cfg.Printer
	}
	if !set["density"] {
		o.density = cfg.Density
		if o.density == 0 {
			o.density = 3
		}
	}

	if cmd == "status" {
		var s b2pro.Status
		err := withPrinter(ctx, o, stderr, func(p *b2pro.Printer) (err error) {
			s, err = p.Status(ctx)
			return err
		})
		if err != nil {
			return err
		}
		return writeJSON(stdout, describeStatus(s))
	}

	contents, err := readContents(o, inputs, stdin)
	if err != nil {
		return err
	}
	if cmd == "preview" {
		return runPreview(ctx, contents, o, cfg.Size, stdout, stderr)
	}
	return runPrint(ctx, contents, o, cfg.Size, stdout, stderr)
}

// newFlags defines a command's options and how many inputs it takes. It returns
// nil for an unknown command. The options are described in help.go.
func newFlags(cmd string, o *options) (fs *flag.FlagSet, maxInputs int) {
	fs = flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	labelFlags := func() {
		fs.StringVar(&o.size, "size", "", "")
		fs.StringVar(&o.text, "text", "", "")
		fs.BoolVar(&o.lines, "lines", false, "")
		fs.StringVar(&o.qr, "qr", "", "")
		fs.IntVar(&o.rotate, "rotate", 0, "")
		fs.BoolVar(&o.dither, "dither", false, "")
		fs.BoolVar(&o.color, "color", false, "")
		fs.BoolVar(&o.red, "red", false, "")
	}
	printerFlags := func() {
		fs.StringVar(&o.printer, "printer", "", "")
		fs.IntVar(&o.timeout, "timeout", 0, "")
		fs.BoolVar(&o.debug, "debug", false, "")
	}
	switch cmd {
	case "scan", "guide", "version":
	case "status":
		printerFlags()
	case "labels":
		fs.IntVar(&o.timeout, "timeout", 0, "")
		fs.BoolVar(&o.debug, "debug", false, "")
		maxInputs = math.MaxInt
	case "config":
		fs.StringVar(&o.printer, "printer", "", "")
		fs.StringVar(&o.size, "size", "", "")
		fs.IntVar(&o.density, "density", 0, "")
		fs.IntVar(&o.timeout, "timeout", 0, "")
	case "preview":
		labelFlags()
		printerFlags()
		fs.StringVar(&o.out, "o", "", "")
		maxInputs = math.MaxInt
	case "print":
		labelFlags()
		printerFlags()
		fs.IntVar(&o.density, "density", 0, "")
		fs.IntVar(&o.copies, "copies", 1, "")
		maxInputs = math.MaxInt
	default:
		return nil, 0
	}
	return fs, maxInputs
}

// runScan lists printers on every connection. Some may be unavailable, for
// example on a computer without Bluetooth.
func runScan(ctx context.Context, stdout io.Writer) error {
	ports, usbErr := usb.List()
	paired, pairedErr := classic.Paired()
	devices, bleErr := ble.Scan(ctx, "")
	bluetoothErr := errors.Join(pairedErr, bleErr)
	if usbErr != nil && pairedErr != nil && bleErr != nil {
		return errors.Join(usbErr, bluetoothErr)
	}
	out := struct {
		USB            []usb.Port       `json:"usb"`
		Paired         []classic.Device `json:"paired"`
		Bluetooth      []ble.Device     `json:"bluetooth"`
		USBError       string           `json:"usb_error,omitempty"`
		BluetoothError string           `json:"bluetooth_error,omitempty"`
	}{USB: ports, Paired: paired, Bluetooth: devices}
	if usbErr != nil {
		out.USBError = usbErr.Error()
	}
	if bluetoothErr != nil {
		out.BluetoothError = bluetoothErr.Error()
	}
	return writeJSON(stdout, out)
}

// loadedLabels keeps apart the size of one label, how the labels are arranged, and
// the sheet that is printed in one go.
type loadedLabels struct {
	Printer     string       `json:"printer"`
	LabelSize   string       `json:"label_size,omitempty"`
	Arrangement *arrangement `json:"arrangement,omitempty"`
	Sheet       *sheet       `json:"sheet,omitempty"` // nil if the arrangement is unknown
	DPI         int          `json:"dpi,omitempty"`
	LabelsLeft  *int         `json:"labels_left,omitempty"`
	SheetsLeft  *int         `json:"sheets_left,omitempty"`
	Problem     string       `json:"problem,omitempty"`
	Report      *report      `json:"report,omitempty"`
}

type arrangement struct {
	Status  label.Certainty `json:"status"`
	Columns int             `json:"columns,omitempty"`
	Rows    int             `json:"rows,omitempty"`
}

type sheet struct {
	Size   string `json:"size"`
	Width  int    `json:"width_dots"`
	Height int    `json:"height_dots"`
	Labels []cell `json:"labels"`
}

// cell is where one label is on the sheet.
type cell struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width_dots"`
	Height int `json:"height_dots"`
}

func describeSheet(c label.Sheet, status label.Certainty) (*arrangement, *sheet) {
	if status == label.Unknown {
		return &arrangement{Status: status}, nil
	}
	w, h := c.Size().Dots()
	out := &sheet{Size: c.Size().String(), Width: w, Height: h}
	for _, b := range c.Cells() {
		out.Labels = append(out.Labels, cell{b.Min.X, b.Min.Y, b.Dx(), b.Dy()})
	}
	return &arrangement{status, c.Columns, c.Rows}, out
}

// loadedSheet tells how the loaded labels are arranged. The error is set if that is
// unknown. The size must have been read.
func loadedSheet(loaded *b2pro.Label, tag *b2pro.Roll) (label.Sheet, label.Certainty, error) {
	barcode := ""
	if tag != nil {
		barcode = tag.Barcode
	}
	c, status := label.FindSheet(barcode, label.Size{W: loaded.Width, H: loaded.Height})
	if status == label.Unknown {
		hint := ""
		if barcode != "" {
			hint = `. To have this roll added to nbcli, send the "report" that "nbcli status" shows`
		}
		return c, status, fmt.Errorf("the arrangement of the labels is unknown: one label is %s mm, but nbcli does not know this roll (barcode %q), and labels of this size are also sold joined, %d across and %d down. Look at the roll, then add --size %s if they are joined like that, or --size %s if each is separate%s",
			c.Label, barcode, c.Columns, c.Rows, c.Size(), c.Label, hint)
	}
	return c, status, nil
}

// printerStatus is what the printer reports, and what nbcli knows about the roll.
type printerStatus struct {
	b2pro.Status
	Arrangement *arrangement `json:"arrangement,omitempty"`
	Sheet       *sheet       `json:"sheet,omitempty"`
	Warning     string       `json:"warning,omitempty"`
	Report      *report      `json:"report,omitempty"`
}

func describeStatus(s b2pro.Status) printerStatus {
	out := printerStatus{Status: s}
	if s.Label == nil {
		out.Report = newReport(s)
		return out
	}
	c, status, err := loadedSheet(s.Label, s.Roll)
	out.Arrangement, out.Sheet = describeSheet(c, status)
	if err != nil {
		out.Warning = err.Error()
	}
	if status != label.Known {
		out.Report = newReport(s)
	}
	return out
}

// report is a message that asks the developer to add the loaded roll.
type report struct {
	Message string `json:"message"`
	GitHub  string `json:"github"` // opens an issue with the message filled in
}

// newReport leaves out all serial numbers, as the message may be made public. It
// returns nil for a roll without a barcode, which could not be recognised anyway.
func newReport(s b2pro.Status) *report {
	if s.Roll == nil || s.Roll.Barcode == "" {
		return nil
	}
	size, gap := "could not be read", "could not be read"
	if s.Label != nil {
		size = label.Size{W: s.Label.Width, H: s.Label.Height}.String() + " mm"
		gap = fmt.Sprintf("%g mm", s.Label.Gap)
	}
	message := fmt.Sprintf(`Please add this label roll to nbcli.

What I see on the roll:

- Labels side by side:
- Labels below each other, before the gap:
- Name on the packaging, such as T50*15/2R-460:
- Barcode on the packaging:

Read from the roll by nbcli:

- Barcode in the chip: %s
- Size of one label: %s
- Gap: %s
- Label type: %d
- Labels on a new roll: %d
- nbcli %s, %s with firmware %s
`, s.Roll.Barcode, size, gap, s.Roll.LabelType, s.Roll.Capacity, currentVersion(), s.Model, s.Firmware)
	q := url.Values{"title": {"Add label roll " + s.Roll.Barcode}, "body": {message}}
	return &report{message, "https://github.com/szfate/nbcli/issues/new?" + q.Encode()}
}

// runLabels reads what is loaded in each of the user's printers. A printer that
// cannot be read is listed with the reason.
func runLabels(ctx context.Context, named []string, saved string, o options, stdout, stderr io.Writer) error {
	mine, err := myPrinters()
	if err != nil {
		fmt.Fprintln(stderr, "warning:", err)
	}
	names := append(mine, named...)
	if saved != "" {
		names = append(names, saved)
	}
	if len(names) == 0 {
		return errors.New("no printers to check: run nbcli scan, then name yours, for example nbcli labels NAME")
	}
	replies, err := ask(ctx, names, o, stderr)
	if err != nil {
		return err
	}
	out := []loadedLabels{}
	for _, r := range replies {
		if r.err != nil {
			out = append(out, loadedLabels{Printer: r.name, Problem: r.err.Error()})
			continue
		}
		out = append(out, describe(r.name, r.status))
	}
	return writeJSON(stdout, out)
}

// reply is a printer's status, or the reason it could not be read.
type reply struct {
	name   string
	status b2pro.Status
	err    error
}

// ask reads the status of each named printer in turn. A printer that can be
// reached in several ways is included once.
func ask(ctx context.Context, names []string, o options, stderr io.Writer) ([]reply, error) {
	// A printer that is off should not hold up the others for long.
	o.attempts, o.limit = 2, time.Duration(o.timeout)*time.Second
	var out []reply
	tried, seen := map[string]bool{}, map[string]bool{}
	for _, name := range names {
		if key := strings.ToLower(name); tried[key] {
			continue
		} else {
			tried[key] = true
		}
		o.printer = name
		var s b2pro.Status
		err := withPrinter(ctx, o, stderr, func(p *b2pro.Printer) (err error) {
			s, err = p.Status(ctx)
			return err
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil && s.Serial != "" {
			if seen[s.Serial] {
				continue // The same printer, reached another way.
			}
			seen[s.Serial] = true
		}
		out = append(out, reply{name, s, err})
	}
	return out, nil
}

// choosePrinter picks the printer when none was named or saved: the only one of
// the user's own, or the only one of them that answers. Others in range are never
// considered, as they may be someone else's.
func choosePrinter(ctx context.Context, o options, stderr io.Writer) (string, error) {
	names, err := myPrinters()
	if err != nil {
		fmt.Fprintln(stderr, "warning:", err)
	}
	if len(names) == 0 {
		return "", errors.New("no printer chosen: run nbcli scan, then save yours with nbcli config --printer NAME")
	}
	if len(names) > 1 {
		replies, err := ask(ctx, names, o, stderr)
		if err != nil {
			return "", err
		}
		names = nil
		var failures []error
		for _, r := range replies {
			if r.err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", r.name, r.err))
				continue
			}
			names = append(names, r.name)
		}
		if len(names) == 0 {
			return "", fmt.Errorf("none of your printers answered:\n%w", errors.Join(failures...))
		}
		if len(names) > 1 {
			return "", fmt.Errorf("several of your printers are on (%s): choose one with --printer NAME, or save it with nbcli config --printer NAME", strings.Join(names, ", "))
		}
	}
	fmt.Fprintln(stderr, "using printer", names[0])
	return names[0], nil
}

func describe(name string, s b2pro.Status) loadedLabels {
	l := loadedLabels{Printer: name, DPI: s.DPI}
	unknown := errors.New("the label size could not be read from the roll")
	perSheet := 1
	if s.Label != nil {
		var c label.Sheet
		var status label.Certainty
		c, status, unknown = loadedSheet(s.Label, s.Roll)
		l.LabelSize, perSheet = c.Label.String(), c.Count()
		l.Arrangement, l.Sheet = describeSheet(c, status)
	}
	// The chip's capacity is in labels, but the printer counts the sheets it used.
	if s.Roll != nil && s.Roll.Capacity > 0 && (s.Label == nil || unknown == nil) {
		sheets := max(0, s.Roll.Capacity/perSheet-s.Roll.Used)
		labels := sheets * perSheet
		l.LabelsLeft, l.SheetsLeft = &labels, &sheets
	}
	if unknown != nil {
		l.Report = newReport(s)
	}
	if err := errors.Join(s.Ready(), unknown); err != nil {
		l.Problem = strings.ReplaceAll(err.Error(), "\n", "; ")
	}
	return l
}

// parse allows flags after positional arguments, which package flag does not.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func runConfig(cfg config.Config, o options, set map[string]bool, stdout io.Writer) error {
	if set["printer"] {
		cfg.Printer = o.printer
	}
	if set["size"] {
		if _, err := label.ParseSize(o.size); err != nil {
			return err
		}
		cfg.Size = o.size
	}
	if set["density"] {
		if o.density < b2pro.MinDensity || o.density > b2pro.MaxDensity {
			return fmt.Errorf("density must be between %d and %d", b2pro.MinDensity, b2pro.MaxDensity)
		}
		cfg.Density = o.density
	}
	if set["timeout"] {
		cfg.Timeout = o.timeout
	}
	if len(set) > 0 {
		if err := cfg.Save(); err != nil {
			return fmt.Errorf("save config: %w", err)
		}
	}
	path, err := config.Path()
	if err != nil {
		return err
	}
	return writeJSON(stdout, struct {
		Path string `json:"path"`
		config.Config
	}{path, cfg})
}

// readContents returns what to draw on each label, in order.
func readContents(o options, inputs []string, stdin io.Reader) ([]label.Content, error) {
	base := label.Content{Text: o.text, QR: o.qr, Rotate: o.rotate, Dither: o.dither, Color: o.color || o.red, Red: o.red}
	contents := []label.Content{base}
	if len(inputs) > 0 {
		contents = nil
		usedStdin := false
		for _, name := range inputs {
			if name == "-" && usedStdin {
				return nil, errors.New("stdin (-) can only be used once")
			}
			usedStdin = usedStdin || name == "-"
			c := base
			if err := readInput(name, stdin, &c); err != nil {
				return nil, err
			}
			contents = append(contents, c)
		}
	}
	var out []label.Content
	for _, c := range contents {
		if c.Image == nil && (o.rotate != 0 || o.dither) {
			return nil, errors.New("--rotate and --dither only apply to images")
		}
		if o.red && strings.TrimSpace(c.Text) == "" {
			return nil, errors.New("--red only applies to text: for images, use --color")
		}
		if !o.lines {
			out = append(out, c)
			continue
		}
		if c.Image != nil {
			return nil, errors.New("--lines only applies to text")
		}
		for line := range strings.Lines(c.Text) {
			if c.Text = strings.TrimSpace(line); c.Text != "" {
				out = append(out, c)
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("--lines needs text, from --text or stdin")
	}
	return out, nil
}

func render(sheet label.Sheet, contents []label.Content) ([]*b2pro.Bitmap, error) {
	var pages []*b2pro.Bitmap
	for i, c := range contents {
		b, err := label.RenderSheet(sheet, c)
		if err != nil {
			if len(contents) > 1 {
				return nil, fmt.Errorf("label %d: %w", i+1, err)
			}
			return nil, err
		}
		pages = append(pages, b)
	}
	return pages, nil
}

// chooseSheet picks what to print on: the size asked for, else the loaded roll's,
// else the saved size. The warning, if any, says why that may be wrong. Only for the
// loaded roll is it known how labels are arranged: a sheet of a size that was asked
// for or saved counts as one label.
func chooseSheet(asked, saved string, loaded *b2pro.Label, tag *b2pro.Roll) (c label.Sheet, warning string, err error) {
	one := func(s string) (label.Sheet, error) {
		size, err := label.ParseSize(s)
		return label.Sheet{Label: size, Columns: 1, Rows: 1}, err
	}
	var roll label.Sheet
	var unknown error // how the labels are arranged
	known := false
	if loaded != nil {
		roll, _, unknown = loadedSheet(loaded, tag)
		known = roll.Label.Validate() == nil
	}
	switch {
	case asked != "":
		if c, err = one(asked); err != nil {
			return c, "", err
		}
		size := c.Size()
		switch {
		case !known || size.Matches(roll.Size()):
		case size.Matches(roll.Label) && unknown != nil: // They have looked at the roll.
		case size.Matches(roll.Label):
			warning = fmt.Sprintf("the size given is one label, but %d are joined on this roll and print together: leave out --size to use the whole sheet, %s mm", roll.Count(), roll.Size())
		case unknown != nil:
			warning = fmt.Sprintf("the size given is %s mm, but the loaded labels are %s mm, or %s mm if they are joined", size, roll.Label, roll.Size())
		case roll.Count() > 1:
			warning = fmt.Sprintf("the size given is %s mm, but the sheet of the loaded roll is %s mm", size, roll.Size())
		default:
			warning = fmt.Sprintf("the size given is %s mm, but the loaded labels are %s mm", size, roll.Size())
		}
		return c, warning, nil
	case known:
		return roll, "", unknown
	case saved != "":
		c, err = one(saved)
		return c, "the label size could not be read from the roll, so the saved size was used", err
	}
	return c, "", errors.New("the label size is unknown: add --size 50x30, or save it with nbcli config --size 50x30")
}

// isImage tells images from text. Text can start like an image, as "BMW" does like
// a BMP, but only images have zero bytes or are not UTF-8.
func isImage(b []byte) bool {
	return strings.HasPrefix(http.DetectContentType(b), "image/") &&
		(bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b))
}

// readInput loads an image file, or an image or text from stdin.
func readInput(name string, stdin io.Reader, c *label.Content) error {
	var b []byte
	var err error
	if name == "-" {
		b, err = io.ReadAll(stdin)
	} else {
		b, err = os.ReadFile(name)
	}
	if err != nil {
		return err
	}
	if name == "-" && !isImage(b) {
		if !utf8.Valid(b) {
			return errors.New("stdin is neither an image nor UTF-8 text")
		}
		if c.Text != "" {
			return errors.New("use either --text or text on stdin, not both")
		}
		c.Text = strings.TrimPrefix(string(b), "\ufeff") // PowerShell may add a BOM.
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("read image %s: %w", name, err)
	}
	c.Image = img
	return nil
}

type previewFile struct {
	File   string `json:"file"`
	Width  int    `json:"width_dots"`
	Height int    `json:"height_dots"`
	Blank  bool   `json:"blank"`
}

// runPreview only contacts the printer to read the label size, and does without
// it if there is a saved size.
func runPreview(ctx context.Context, contents []label.Content, o options, saved string, stdout, stderr io.Writer) error {
	if o.out == "" {
		return errors.New("no output file: add -o preview.png")
	}
	if err := b2pro.CheckSettings(len(contents), 1, b2pro.MinDensity); err != nil {
		return err
	}
	var loaded *b2pro.Label
	var roll *b2pro.Roll
	if o.size == "" {
		err := withPrinter(ctx, o, stderr, func(p *b2pro.Printer) (err error) {
			if loaded, err = p.Label(ctx); err != nil {
				return err
			}
			roll, err = p.Roll(ctx)
			return err
		})
		if err != nil && (saved == "" || ctx.Err() != nil) {
			return fmt.Errorf("read the label size (or add --size): %w", err)
		}
	}
	on, warning, err := chooseSheet(o.size, saved, loaded, roll)
	if err != nil {
		return err
	}
	pages, err := render(on, contents)
	if err != nil {
		return err
	}
	files := []previewFile{}
	for i, b := range pages {
		name := o.out
		if len(pages) > 1 {
			ext := filepath.Ext(name)
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), i+1, ext)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, b.Image()); err != nil {
			return err
		}
		if err := os.WriteFile(name, buf.Bytes(), 0o644); err != nil {
			return err
		}
		files = append(files, previewFile{name, b.W, b.H, b.Empty()})
	}
	return writeJSON(stdout, struct {
		Size    string        `json:"sheet_size"`
		Warning string        `json:"warning,omitempty"`
		Images  []previewFile `json:"images"`
	}{on.Size().String(), warning, files})
}

func runPrint(ctx context.Context, contents []label.Content, o options, saved string, stdout, stderr io.Writer) error {
	if err := b2pro.CheckSettings(len(contents), o.copies, o.density); err != nil {
		return err
	}
	out := struct {
		b2pro.Result
		Labels  int    `json:"labels_printed,omitempty"`
		Size    string `json:"sheet_size"`
		Warning string `json:"warning,omitempty"`
	}{}
	perSheet := 0 // labels; 0 is unknown
	prepare := func(loaded *b2pro.Label, roll *b2pro.Roll) (b2pro.Job, error) {
		on, warning, err := chooseSheet(o.size, saved, loaded, roll)
		if err != nil {
			return b2pro.Job{}, err
		}
		out.Size, out.Warning = on.Size().String(), warning
		if o.size == "" && warning == "" { // read from the roll
			perSheet = on.Count()
		}
		pages, err := render(on, contents)
		if err != nil {
			return b2pro.Job{}, err
		}
		job := b2pro.Job{Pages: pages, Copies: o.copies, Density: o.density}
		return job, job.Validate()
	}
	if o.size != "" { // Report mistakes without needing the printer.
		if _, err := prepare(nil, nil); err != nil {
			return err
		}
	}
	err := withPrinter(ctx, o, stderr, func(p *b2pro.Printer) error {
		if err := p.Check(ctx); err != nil {
			return fmt.Errorf("cannot print: %w", err)
		}
		loaded, err := p.Label(ctx)
		if err != nil {
			return fmt.Errorf("read the label size: %w", err)
		}
		roll, err := p.Roll(ctx)
		if err != nil {
			return fmt.Errorf("read the label roll: %w", err)
		}
		job, err := prepare(loaded, roll)
		if err != nil {
			return inputError{err}
		}
		out.Result, err = p.Print(ctx, job)
		return err
	})
	if err != nil {
		return err
	}
	out.Labels = perSheet * out.Printed
	return writeJSON(stdout, out)
}

// inputError is a mistake in what was asked for, which retrying cannot fix.
type inputError struct{ error }

func (e inputError) Unwrap() error { return e.error }

// withPrinter connects to the chosen printer, or picks one, and runs use. It
// starts over if the link fails, unless a print job had begun: repeating that
// could print duplicates. Any o.limit ends once the printer has answered.
func withPrinter(ctx context.Context, o options, stderr io.Writer, use func(*b2pro.Printer) error) error {
	if o.printer == "" {
		name, err := choosePrinter(ctx, o, stderr)
		if err != nil {
			return err
		}
		o.printer = name
	}
	log := func(string) {}
	if o.debug {
		start := time.Now()
		log = func(s string) { fmt.Fprintf(stderr, "%6dms %s\n", time.Since(start).Milliseconds(), s) }
	}
	attempts := o.attempts
	if attempts == 0 {
		attempts = maxAttempts
	}
	reach := ctx
	if o.limit > 0 {
		var cancel context.CancelFunc
		reach, cancel = context.WithTimeout(ctx, o.limit)
		defer cancel()
	}
	tooSlow := func(err error) bool {
		return errors.Is(err, context.DeadlineExceeded) && reach.Err() != nil && ctx.Err() == nil
	}
	errTooSlow := fmt.Errorf("no answer within %v", o.limit)
	dial, err := find(reach, o.printer)
	if tooSlow(err) {
		return errTooSlow
	}
	if err != nil {
		return err
	}
	log("found " + o.printer)
	for attempt := 1; ; attempt++ {
		err := try(reach, dial, log, use)
		if err == nil {
			return nil
		}
		if tooSlow(err) {
			return errTooSlow
		}
		log(fmt.Sprintf("attempt %d failed: %v", attempt, err))
		if attempt == attempts || !retryable(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryPause):
		}
	}
}

// try connects once and runs use. It gives up on connecting when reach ends.
func try(reach context.Context, dial func() (b2pro.Transport, error), log func(string), use func(*b2pro.Printer) error) error {
	t, err := dialWithin(reach, dial)
	if err != nil {
		return err
	}
	defer t.Close()
	p, err := b2pro.Open(reach, t, log)
	if err != nil {
		return err
	}
	return use(p)
}

// dialWithin runs dial, but stops waiting for it when ctx ends. A connection that
// is made after that is closed.
func dialWithin(ctx context.Context, dial func() (b2pro.Transport, error)) (b2pro.Transport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		t   b2pro.Transport
		err error
	}
	done := make(chan result, 1)
	go func() {
		t, err := dial()
		done <- result{t, err}
	}()
	select {
	case r := <-done:
		return r.t, r.err
	case <-ctx.Done():
		go func() {
			if r := <-done; r.err == nil {
				r.t.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func retryable(err error) bool {
	var started *b2pro.StartedError
	var fault *b2pro.PrinterError
	var input inputError
	return !errors.As(err, &input) && !errors.As(err, &started) && !errors.As(err, &fault) && !errors.Is(err, b2pro.ErrUnsupportedModel)
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false) // keep links as they are
	return enc.Encode(v)
}
