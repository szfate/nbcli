package label

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestParseSize(t *testing.T) {
	for in, want := range map[string]Size{"50x30": {50, 30}, "12.5X74": {12.5, 74}, " 40 x 60 ": {40, 60}} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("%q: got %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "50", "50x", "axb", "0x30", "50x9999", "NaNx30", "50x30x2"} {
		if got, err := ParseSize(in); err == nil {
			t.Errorf("%q accepted as %v", in, got)
		}
	}
	if w, h := (Size{50, 30}).Dots(); w != 576 || h != 354 {
		t.Errorf("50x30 is %dx%d dots", w, h)
	}
}

func TestExactImageIsUnchanged(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 576, 354))
	for i := range src.Pix {
		src.Pix[i] = 255
		if i%7 == 0 {
			src.Pix[i] = 0
		}
	}
	b, err := Render(Size{50, 30}, Content{Image: src})
	if err != nil {
		t.Fatal(err)
	}
	for y := range 354 {
		for x := range 576 {
			if b.Black(x, y) != (src.GrayAt(x, y).Y == 0) {
				t.Fatalf("dot %d,%d changed", x, y)
			}
		}
	}
}

func TestTransparentImageIsWhite(t *testing.T) {
	b, err := Render(Size{50, 30}, Content{Image: image.NewNRGBA(image.Rect(0, 0, 10, 10))})
	if err != nil || !b.Empty() {
		t.Fatalf("transparent image printed black (%v)", err)
	}
}

func TestRotateIsClockwise(t *testing.T) {
	src := image.NewGray(image.Rect(5, 5, 8, 7)) // 3x2, marked top left
	src.SetGray(5, 5, color.Gray{Y: 200})
	for deg, want := range map[int]image.Point{0: {0, 0}, 90: {1, 0}, 180: {2, 1}, 270: {0, 2}} {
		img, err := rotate(src, deg)
		if err != nil {
			t.Fatal(err)
		}
		at := img.Bounds().Min.Add(want)
		if r, _, _, _ := img.At(at.X, at.Y).RGBA(); r>>8 != 200 {
			t.Errorf("%d degrees: mark is not at %v", deg, want)
		}
	}
	if _, err := rotate(src, 45); err == nil {
		t.Error("45 degrees accepted")
	}
}

func TestDither(t *testing.T) {
	src := image.NewUniform(color.Gray{Y: 160})
	img := image.NewGray(image.Rect(0, 0, 576, 354))
	for i := range img.Pix {
		img.Pix[i] = src.C.(color.Gray).Y
	}
	plain, _ := Render(Size{50, 30}, Content{Image: img})
	dithered, err := Render(Size{50, 30}, Content{Image: img, Dither: true})
	if err != nil || !plain.Empty() || dithered.Empty() {
		t.Fatalf("plain empty %v, dithered empty %v, %v", plain.Empty(), dithered.Empty(), err)
	}
}

func TestTextStaysInsideMargins(t *testing.T) {
	m := dots(marginMM)
	for _, text := range []string{"A", "Kõrvits & öö", "Line one\nLine two", strings.Repeat("many words here ", 12)} {
		b, err := Render(Size{50, 30}, Content{Text: text})
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if b.Empty() {
			t.Errorf("%q printed nothing", text)
		}
		for y := range b.H {
			for x := range b.W {
				if b.Black(x, y) && (x < m-2 || x >= b.W-m+2 || y < m || y >= b.H-m) {
					t.Fatalf("%q: dot at %d,%d is in the margin", text, x, y)
				}
			}
		}
	}
}

func TestRenderErrors(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 1, 1))
	for name, c := range map[string]Content{
		"nothing":        {},
		"image and text": {Image: img, Text: "x"},
		"missing glyph":  {Text: "漢字"},
		"too much text":  {Text: strings.Repeat("word ", 2000)},
		"too much QR":    {QR: strings.Repeat("x", 2000)},
		"bad font":       {Text: "x", Font: []byte("nope")},
	} {
		if _, err := Render(Size{50, 30}, c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
