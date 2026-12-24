package b2pro

import (
	"bytes"
	"image"
	"image/color"
	"math/bits"
)

// Bitmap is a one-bit image, one row per feed step. A set bit is a black dot
// and the most significant bit is leftmost.
type Bitmap struct {
	W, H   int
	Stride int
	Bits   []byte
	Red    []byte // red dots, laid out like Bits; nil if only black is printed
}

// NewBitmap returns an all-white bitmap.
func NewBitmap(w, h int) *Bitmap {
	stride := (w + 7) / 8
	return &Bitmap{W: w, H: h, Stride: stride, Bits: make([]byte, stride*h)}
}

// NewColorBitmap returns an all-white bitmap for labels that print in black and
// red.
func NewColorBitmap(w, h int) *Bitmap {
	b := NewBitmap(w, h)
	b.Red = make([]byte, len(b.Bits))
	return b
}

// FromGray converts an image, treating anything darker than mid-grey as black.
func FromGray(img *image.Gray) *Bitmap {
	r := img.Bounds()
	b := NewBitmap(r.Dx(), r.Dy())
	for y := range b.H {
		for x := range b.W {
			if img.GrayAt(r.Min.X+x, r.Min.Y+y).Y < 128 {
				b.Set(x, y)
			}
		}
	}
	return b
}

// minRedness is how much stronger red must be than green and blue to print red.
// It is far above the colour noise of a photo of black text.
const minRedness = 96

// FromColor converts an image for black and red labels. Dots that are clearly red
// are red. The rest are black or white, as with FromGray.
func FromColor(img *image.RGBA) *Bitmap {
	r := img.Bounds()
	b := NewColorBitmap(r.Dx(), r.Dy())
	for y := range b.H {
		for x := range b.W {
			c := img.RGBAAt(r.Min.X+x, r.Min.Y+y)
			if int(c.R)-int(max(c.G, c.B)) >= minRedness {
				b.SetRed(x, y)
			} else if color.GrayModel.Convert(c).(color.Gray).Y < 128 {
				b.Set(x, y)
			}
		}
	}
	return b
}

// Set makes a dot black.
func (b *Bitmap) Set(x, y int) { b.Bits[y*b.Stride+x/8] |= 0x80 >> (x % 8) }

// SetRed makes a white dot red. Only a color bitmap has red dots.
func (b *Bitmap) SetRed(x, y int) { b.Red[y*b.Stride+x/8] |= 0x80 >> (x % 8) }

// IsRed reports whether a dot is red.
func (b *Bitmap) IsRed(x, y int) bool {
	return b.Red != nil && b.Red[y*b.Stride+x/8]&(0x80>>(x%8)) != 0
}

// Black reports whether a dot is black.
func (b *Bitmap) Black(x, y int) bool { return b.Bits[y*b.Stride+x/8]&(0x80>>(x%8)) != 0 }

// Row returns the packed dots of one row.
func (b *Bitmap) Row(y int) []byte { return b.Bits[y*b.Stride : (y+1)*b.Stride] }

// redRow returns the packed red dots of one row, or nil without color.
func (b *Bitmap) redRow(y int) []byte {
	if b.Red == nil {
		return nil
	}
	return b.Red[y*b.Stride : (y+1)*b.Stride]
}

// Empty reports whether nothing would be printed.
func (b *Bitmap) Empty() bool { return countDots(b.Bits) == 0 && countDots(b.Red) == 0 }

// Image returns the bitmap as a black, white and, with color, red image.
func (b *Bitmap) Image() image.Image {
	palette := color.Palette{color.White, color.Black}
	if b.Red != nil {
		palette = append(palette, color.RGBA{R: 255, A: 255})
	}
	img := image.NewPaletted(image.Rect(0, 0, b.W, b.H), palette)
	for y := range b.H {
		for x := range b.W {
			if b.Black(x, y) {
				img.Pix[y*img.Stride+x] = 1
			} else if b.IsRed(x, y) {
				img.Pix[y*img.Stride+x] = 2
			}
		}
	}
	return img
}

func countDots(row []byte) int {
	n := 0
	for _, v := range row {
		n += bits.OnesCount8(v)
	}
	return n
}

const maxRowRepeat = 200

// rowPackets encodes the bitmap, merging runs of identical rows.
func rowPackets(b *Bitmap) []Packet {
	var out []Packet
	for y := 0; y < b.H; {
		row, red := b.Row(y), b.redRow(y)
		n := 1
		for n < maxRowRepeat && y+n < b.H && bytes.Equal(row, b.Row(y+n)) && bytes.Equal(red, b.redRow(y+n)) {
			n++
		}
		hi, lo := u16(y)
		if b.Red != nil {
			out = append(out, Packet{cmdColorRow, colorRow(row, red, hi, lo, byte(n))})
		} else if total := countDots(row); total == 0 {
			out = append(out, Packet{cmdEmptyRow, []byte{hi, lo, byte(n)}})
		} else {
			totalHi, totalLo := u16(total)
			data := append([]byte{hi, lo, 0, totalLo, totalHi, byte(n)}, row...)
			out = append(out, Packet{cmdBitmapRow, data})
		}
		y += n
	}
	return out
}

// How a color row is sent.
const (
	rowEmpty = 0
	rowRed   = 1
	rowBlack = 2
	rowMixed = 3
)

// colorRow encodes one row, repeated n times, of a black and red label.
func colorRow(black, red []byte, hi, lo, n byte) []byte {
	hasBlack, hasRed := countDots(black) > 0, countDots(red) > 0
	switch {
	case !hasBlack && !hasRed:
		return []byte{rowEmpty, cmdEmptyRow, hi, lo, n}
	case !hasRed:
		return append([]byte{rowBlack, cmdBitmapRow, hi, lo, n}, black...)
	case !hasBlack:
		return append([]byte{rowRed, cmdBitmapRow, hi, lo, n}, red...)
	}
	// All dots of either color, then for each byte that has any, which are red.
	out := []byte{rowMixed, hi, lo, n}
	var reds []byte
	for i := range black {
		dots := black[i] | red[i]
		out = append(out, dots)
		if dots != 0 {
			reds = append(reds, red[i])
		}
	}
	return append(out, reds...)
}
