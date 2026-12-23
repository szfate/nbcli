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
}

// NewBitmap returns an all-white bitmap.
func NewBitmap(w, h int) *Bitmap {
	stride := (w + 7) / 8
	return &Bitmap{W: w, H: h, Stride: stride, Bits: make([]byte, stride*h)}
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

// Set makes a dot black.
func (b *Bitmap) Set(x, y int) { b.Bits[y*b.Stride+x/8] |= 0x80 >> (x % 8) }

// Black reports whether a dot is black.
func (b *Bitmap) Black(x, y int) bool { return b.Bits[y*b.Stride+x/8]&(0x80>>(x%8)) != 0 }

// Row returns the packed dots of one row.
func (b *Bitmap) Row(y int) []byte { return b.Bits[y*b.Stride : (y+1)*b.Stride] }

// Empty reports whether nothing would be printed.
func (b *Bitmap) Empty() bool { return blackDots(b.Bits) == 0 }

// Image returns the bitmap as a black and white image.
func (b *Bitmap) Image() image.Image {
	img := image.NewPaletted(image.Rect(0, 0, b.W, b.H), color.Palette{color.White, color.Black})
	for y := range b.H {
		for x := range b.W {
			if b.Black(x, y) {
				img.Pix[y*img.Stride+x] = 1
			}
		}
	}
	return img
}

func blackDots(row []byte) int {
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
		row := b.Row(y)
		n := 1
		for n < maxRowRepeat && y+n < b.H && bytes.Equal(row, b.Row(y+n)) {
			n++
		}
		hi, lo := u16(y)
		if total := blackDots(row); total == 0 {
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
