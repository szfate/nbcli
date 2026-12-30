package label

import (
	"image"
	"slices"
)

// Sheet is what the printer prints in one go: one label, or several that are
// joined on the roll in columns and rows.
type Sheet struct {
	Label         Size // one label
	Columns, Rows int
}

// Count returns how many labels are on the sheet.
func (c Sheet) Count() int { return c.Columns * c.Rows }

// Size returns the size of the whole sheet. Joined labels touch, with no gap.
func (c Sheet) Size() Size {
	return Size{c.Label.W * float64(c.Columns), c.Label.H * float64(c.Rows)}
}

// Cells returns where each label is on the sheet, in dots, row by row from the
// top left.
func (c Sheet) Cells() []image.Rectangle {
	w, h := c.Size().Dots()
	var cells []image.Rectangle
	for row := range c.Rows {
		for col := range c.Columns {
			cells = append(cells, image.Rect(
				col*w/c.Columns, row*h/c.Rows, (col+1)*w/c.Columns, (row+1)*h/c.Rows))
		}
	}
	return cells
}

// rolls lists how the labels on known rolls are arranged. A roll's chip gives only
// its barcode and the size of one label, so the barcode has to be known.
//
// One kind of roll can have several barcodes: the one in the chip can differ from
// the one on the packaging and from the one in the maker's catalogue. All of them
// name the same layout, so all are listed.
var rolls = []struct {
	Sheet
	barcodes []string
}{
	// The first barcode of these was read from a chip.
	{Sheet{Size{50, 15}, 1, 2}, []string{"6971501227910", "090323016"}},
	{Sheet{Size{6, 12}, 4, 1}, []string{"060624056", "6978061954904", "100924266"}},
	{Sheet{Size{30, 10}, 1, 2}, []string{"081524059", "6978061954416", "043026269"}},
	{Sheet{Size{15, 8}, 2, 3}, []string{"022625159", "6978642800651"}},
	// These are only from the packaging and the catalogue: the chip may differ.
	{Sheet{Size{50, 10}, 1, 2}, []string{"030526251"}},
	{Sheet{Size{10, 20}, 4, 1}, []string{"6975746632591", "03252119"}},
	{Sheet{Size{22, 6}, 1, 2}, []string{"6978061954928", "100924270"}},
	{Sheet{Size{12, 22}, 4, 1}, []string{"051625106"}},
	// Ordinary labels, read from a chip.
	{Sheet{Size{30, 20}, 1, 1}, []string{"6971501227699"}},
	{Sheet{Size{40, 60}, 1, 1}, []string{"6971501227828", "022425184"}},
}

// Certainty is how sure it is that labels are arranged as given.
type Certainty string

const (
	Known   Certainty = "known"   // the roll's barcode is listed
	Assumed Certainty = "assumed" // not listed, and no labels of this size are known to be joined
	Unknown Certainty = "unknown" // not listed, and labels of this size are also sold joined
)

// FindSheet tells how the labels on a roll are arranged, from its barcode and the
// size of one label. If that is unknown, the sheet is only the likely one.
func FindSheet(barcode string, size Size) (Sheet, Certainty) {
	for _, r := range rolls {
		switch {
		case !r.Label.Matches(size):
		case slices.Contains(r.barcodes, barcode):
			return r.Sheet, Known
		case r.Count() > 1:
			return r.Sheet, Unknown
		}
	}
	return Sheet{size, 1, 1}, Assumed
}
