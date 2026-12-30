// Package label turns images, text and QR codes into printable bitmaps.
package label

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	stddraw "image/draw"
	"math"
	"strconv"
	"strings"
	"unicode"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/szfate/nbcli/internal/b2pro"
)

const (
	marginMM  = 1.5
	minMM     = 5
	maxMM     = 300
	minFontPx = 20 // about 1.7 mm: smaller text does not print legibly
)

// Size is the label's size in millimetres, width across the print head.
type Size struct{ W, H float64 }

// ParseSize reads a size such as "50x30".
func ParseSize(s string) (Size, error) {
	w, h, ok := strings.Cut(strings.ToLower(s), "x")
	wmm, err1 := strconv.ParseFloat(strings.TrimSpace(w), 64)
	hmm, err2 := strconv.ParseFloat(strings.TrimSpace(h), 64)
	if !ok || err1 != nil || err2 != nil {
		return Size{}, fmt.Errorf("invalid label size %q: use width x height in mm, for example 50x30", s)
	}
	size := Size{wmm, hmm}
	return size, size.Validate()
}

// Validate reports why labels of this size cannot be printed, or nil.
func (s Size) Validate() error {
	if !(s.W >= minMM && s.W <= maxMM && s.H >= minMM && s.H <= maxMM) {
		return fmt.Errorf("invalid label size %q: sides must be %d to %d mm", s, minMM, maxMM)
	}
	return nil
}

func (s Size) String() string { return fmt.Sprintf("%gx%g", s.W, s.H) }

// Matches reports whether two sizes are the same label, allowing for rounding.
func (s Size) Matches(o Size) bool {
	return math.Abs(s.W-o.W) <= 0.5 && math.Abs(s.H-o.H) <= 0.5
}

func dots(mm float64) int { return int(math.Round(mm * b2pro.DPI / 25.4)) }

// Dots returns the printable area. Labels wider than the print head keep an
// unprinted edge.
func (s Size) Dots() (w, h int) { return min(dots(s.W), b2pro.HeadDots), dots(s.H) }

// Content is what to draw: either an image, or text and/or a QR code.
type Content struct {
	Image  image.Image
	Rotate int  // clockwise degrees applied to Image: 0, 90, 180 or 270
	Dither bool // approximate greys in Image with dot patterns
	Text   string
	QR     string
	Color  bool // print in black and red, for labels that can
	Red    bool // print Text in red; needs Color
}

// Render draws the content to fill a label.
func Render(size Size, c Content) (*b2pro.Bitmap, error) {
	return RenderSheet(Sheet{size, 1, 1}, c)
}

// RenderSheet draws the content on a sheet. An image fills all of it. Text and QR
// codes are repeated on every label, so that none runs across two of them.
func RenderSheet(on Sheet, c Content) (*b2pro.Bitmap, error) {
	w, h := on.Size().Dots()
	var canvas stddraw.Image = image.NewGray(image.Rect(0, 0, w, h))
	if c.Color {
		canvas = image.NewRGBA(canvas.Bounds())
	}
	stddraw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, stddraw.Src)

	text := strings.TrimSpace(strings.ReplaceAll(c.Text, "\r\n", "\n"))
	if c.Image != nil {
		if text != "" || c.QR != "" {
			return nil, errors.New("an image cannot be combined with text or a QR code")
		}
		return renderImage(canvas, on, c)
	}
	if text == "" && c.QR == "" {
		return nil, errors.New("nothing to print: give an image, text or a QR code")
	}

	for _, cell := range on.Cells() {
		if err := drawContent(canvas, cell, text, c); err != nil {
			return nil, err
		}
	}
	return toBitmap(canvas), nil
}

// drawContent draws text, a QR code or both on the part of the canvas in box.
func drawContent(canvas stddraw.Image, box image.Rectangle, text string, c Content) error {
	area := box.Inset(dots(marginMM))
	if c.QR != "" {
		if text != "" { // Code first, text in the space that is left.
			if w, h := box.Dx(), box.Dy(); w >= h {
				box.Max.X = box.Min.X + min(h, w*6/10)
				area.Min.X = box.Max.X
			} else {
				box.Max.Y = box.Min.Y + min(w, h*6/10)
				area.Min.Y = box.Max.Y
			}
		}
		if err := drawQR(canvas, box, c.QR); err != nil {
			return err
		}
	}
	if text == "" {
		return nil
	}
	ink := image.Black
	if c.Color && c.Red {
		ink = image.NewUniform(red)
	}
	return drawText(canvas, area, text, ink)
}

func renderImage(canvas stddraw.Image, on Sheet, c Content) (*b2pro.Bitmap, error) {
	src, err := rotate(c.Image, c.Rotate)
	if err != nil {
		return nil, err
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == 0 || sh == 0 {
		return nil, errors.New("the image is empty")
	}
	cw, ch := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	// Such an image was meant for one label, but would be put across several.
	if w, h := on.Label.Dots(); on.Count() > 1 && abs(sw-w) <= 1 && abs(sh-h) <= 1 {
		return nil, fmt.Errorf("the image is the size of one label, but the sheet has %d: draw all of them in one image of %dx%d dots", on.Count(), cw, ch)
	}
	scale := min(float64(cw)/float64(sw), float64(ch)/float64(sh))
	dw, dh := max(1, int(math.Round(float64(sw)*scale))), max(1, int(math.Round(float64(sh)*scale)))
	at := image.Pt((cw-dw)/2, (ch-dh)/2)
	dst := image.Rectangle{Min: at, Max: at.Add(image.Pt(dw, dh))}
	if dw == sw && dh == sh { // Exact size: keep every dot as drawn.
		stddraw.Draw(canvas, dst, src, src.Bounds().Min, stddraw.Over)
	} else {
		draw.CatmullRom.Scale(canvas, dst, src, src.Bounds(), draw.Over, nil)
	}
	if c.Dither {
		palette := color.Palette{color.White, color.Black}
		if c.Color {
			palette = append(palette, red)
		}
		p := image.NewPaletted(canvas.Bounds(), palette)
		stddraw.FloydSteinberg.Draw(p, p.Bounds(), canvas, image.Point{})
		stddraw.Draw(canvas, canvas.Bounds(), p, image.Point{}, stddraw.Src)
	}
	return toBitmap(canvas), nil
}

func abs(v int) int { return max(v, -v) }

var red = color.RGBA{R: 255, A: 255}

// toBitmap decides the color of each dot.
func toBitmap(canvas stddraw.Image) *b2pro.Bitmap {
	if c, ok := canvas.(*image.RGBA); ok {
		return b2pro.FromColor(c)
	}
	return b2pro.FromGray(canvas.(*image.Gray))
}

func rotate(src image.Image, degrees int) (image.Image, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.NRGBA
	var from func(x, y int) (int, int)
	switch degrees {
	case 0:
		return src, nil
	case 90:
		dst, from = image.NewNRGBA(image.Rect(0, 0, h, w)), func(x, y int) (int, int) { return y, h - 1 - x }
	case 180:
		dst, from = image.NewNRGBA(image.Rect(0, 0, w, h)), func(x, y int) (int, int) { return w - 1 - x, h - 1 - y }
	case 270:
		dst, from = image.NewNRGBA(image.Rect(0, 0, h, w)), func(x, y int) (int, int) { return w - 1 - y, x }
	default:
		return nil, fmt.Errorf("cannot rotate by %d degrees: use 0, 90, 180 or 270", degrees)
	}
	for y := range dst.Bounds().Dy() {
		for x := range dst.Bounds().Dx() {
			sx, sy := from(x, y)
			dst.Set(x, y, src.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst, nil
}

// drawQR centres a code in area, including the white border scanners need.
func drawQR(canvas stddraw.Image, area image.Rectangle, content string) error {
	q, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return fmt.Errorf("make QR code: %w", err)
	}
	m := q.Bitmap()
	// Whole dots per module keep the edges sharp enough to scan.
	scale := min(area.Dx(), area.Dy()) / len(m)
	if scale < 3 {
		return errors.New("the QR code has too much data for this label size")
	}
	side := scale * len(m)
	at := area.Min.Add(image.Pt((area.Dx()-side)/2, (area.Dy()-side)/2))
	for y, row := range m {
		for x, black := range row {
			if black {
				r := image.Rect(x*scale, y*scale, (x+1)*scale, (y+1)*scale).Add(at)
				stddraw.Draw(canvas, r, image.Black, image.Point{}, stddraw.Src)
			}
		}
	}
	return nil
}

// drawText centres the text at the largest size that fits, wrapping at spaces.
func drawText(canvas stddraw.Image, area image.Rectangle, text string, ink image.Image) error {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return fmt.Errorf("read font: %w", err)
	}
	if err := checkGlyphs(f, text); err != nil {
		return err
	}
	var face font.Face
	var lines []string
	lo, hi := minFontPx, max(minFontPx, area.Dy())
	for lo <= hi {
		size := (lo + hi) / 2
		candidate, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return fmt.Errorf("load font: %w", err)
		}
		if l, ok := wrap(candidate, text, area.Dx()); ok && len(l)*lineHeight(candidate) <= area.Dy() {
			face, lines, lo = candidate, l, size+1
		} else {
			hi = size - 1
		}
	}
	if face == nil {
		return errors.New("the text does not fit on this label size")
	}
	step := lineHeight(face)
	y := area.Min.Y + (area.Dy()-step*len(lines))/2 + face.Metrics().Ascent.Ceil()
	for _, line := range lines {
		x := area.Min.X + (area.Dx()-font.MeasureString(face, line).Ceil())/2
		d := font.Drawer{Dst: canvas, Src: ink, Face: face, Dot: fixed.P(x, y)}
		d.DrawString(line)
		y += step
	}
	return nil
}

func lineHeight(f font.Face) int { return (f.Metrics().Ascent + f.Metrics().Descent).Ceil() }

func wrap(face font.Face, text string, width int) ([]string, bool) {
	fits := func(s string) bool { return font.MeasureString(face, s).Ceil() <= width }
	var out []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			if !fits(word) {
				return nil, false
			}
			if line == "" {
				line = word
			} else if fits(line + " " + word) {
				line += " " + word
			} else {
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out, true
}

// checkGlyphs refuses text the font would print as empty boxes.
func checkGlyphs(f *sfnt.Font, text string) error {
	var buf sfnt.Buffer
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		if i, err := f.GlyphIndex(&buf, r); err != nil || i == 0 {
			return fmt.Errorf("the built-in font has no character %q: draw the label as an image instead", r)
		}
	}
	return nil
}
