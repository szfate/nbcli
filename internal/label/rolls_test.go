package label

import (
	"image"
	"testing"
)

func TestFindSheet(t *testing.T) {
	for _, c := range []struct {
		barcode string
		label   Size
		sheet   string
		count   int
		status  Certainty
	}{
		{"6971501227910", Size{50, 15}, "50x30", 2, Known},
		{"060624056", Size{6, 12}, "24x12", 4, Known},
		{"081524059", Size{30, 10}, "30x20", 2, Known},
		{"030526251", Size{50, 10}, "50x20", 2, Known},
		{"6975746632591", Size{10, 20}, "40x20", 4, Known},
		{"6978642800651", Size{15, 8}, "30x24", 6, Known},
		{"6978061954928", Size{22, 6}, "22x12", 2, Known},
		{"051625106", Size{12, 22}, "48x22", 4, Known},
		{"6971501227910", Size{15, 8}, "30x24", 6, Unknown}, // the barcode of another size
		{"", Size{50, 15}, "50x30", 2, Unknown},
		{"6971501227699", Size{30, 20}, "30x20", 1, Known},
		{"1234", Size{30, 20}, "30x20", 1, Assumed},
		{"6971501227910", Size{40, 30}, "40x30", 1, Assumed},
		{"", Size{22, 12}, "22x12", 1, Assumed}, // not 12x22
	} {
		got, status := FindSheet(c.barcode, c.label)
		if got.Size().String() != c.sheet || got.Count() != c.count || status != c.status {
			t.Errorf("%q %s: got %+v, %s", c.barcode, c.label, got, status)
		}
	}
}

func TestRollsAreListedOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range rolls {
		for _, key := range append([]string{r.Label.String()}, r.barcodes...) {
			if seen[key] {
				t.Errorf("%s is listed twice", key)
			}
			seen[key] = true
		}
	}
}

func TestCellsCoverTheSheet(t *testing.T) {
	for _, r := range rolls {
		w, h := r.Size().Dots()
		cells, area := r.Cells(), 0
		var all image.Rectangle
		for i, c := range cells {
			area += c.Dx() * c.Dy()
			all = all.Union(c)
			for _, d := range cells[:i] {
				if c.Overlaps(d) {
					t.Errorf("%s: %v overlaps %v", r.Label, c, d)
				}
			}
		}
		if len(cells) != r.Count() || all != image.Rect(0, 0, w, h) || area != w*h {
			t.Errorf("%s: cells %v do not cover %dx%d", r.Label, cells, w, h)
		}
	}
	if got := (Sheet{Size{15, 8}, 2, 3}).Cells()[1].Min; got.X == 0 || got.Y != 0 {
		t.Errorf("the second cell is at %v, not to the right of the first", got)
	}
}

func TestTextIsRepeatedOnEachLabel(t *testing.T) {
	on := Sheet{Size{15, 8}, 2, 3}
	b, err := RenderSheet(on, Content{Text: "A1"})
	if err != nil {
		t.Fatal(err)
	}
	margin := dots(marginMM)
	for _, c := range on.Cells() {
		n := 0
		for y := c.Min.Y; y < c.Max.Y; y++ {
			for x := c.Min.X; x < c.Max.X; x++ {
				if !b.Black(x, y) {
					continue
				}
				n++
				if !image.Pt(x, y).In(c.Inset(margin - 2)) {
					t.Fatalf("dot %d,%d is too close to the edge of %v", x, y, c)
				}
			}
		}
		if n == 0 {
			t.Errorf("nothing on the label at %v", c)
		}
	}
	// A code with text beside it has to stay in its own cell too.
	if _, err := RenderSheet(Sheet{Size{50, 15}, 1, 2}, Content{Text: "A1", QR: "x"}); err != nil {
		t.Error(err)
	}
}
