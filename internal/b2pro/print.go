package b2pro

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	labelWithGaps = 1
	speedNormal   = 1

	colorBlack    = 0
	colorBlackRed = 1 // the printer slows down by itself

	// MaxLabels limits one job, so that a mistake cannot empty a roll.
	MaxLabels = 100

	pageTimeout  = 15 * time.Second
	labelTime    = 3 * time.Second  // generous time to print one label
	colorRowTime = time.Second / 60 // generous extra time per row in color, seen to be about 1/120
	stallTimeout = 20 * time.Second
	pollInterval = 300 * time.Millisecond

	// When the roll ends, the printer first says that the paper did not come out,
	// and within a second that there is no paper.
	faultPaperStuck = 0x08
	faultSettleTime = time.Second
)

// Job is one or more label designs and how to print them.
type Job struct {
	Pages   []*Bitmap
	Copies  int // of each page
	Density int
}

// color reports whether the job prints in black and red. Validate checks that all
// pages agree.
func (j Job) color() bool { return j.Pages[0].Red != nil }

// timeToPrint is a generous time to print one label.
func timeToPrint(b *Bitmap) time.Duration {
	if b.Red == nil {
		return labelTime
	}
	return labelTime + time.Duration(b.H)*colorRowTime
}

// CheckSettings reports why a job with this many designs cannot be printed, or
// nil. It lets callers fail before rendering.
func CheckSettings(pages, copies, density int) error {
	switch {
	case pages < 1:
		return errors.New("there are no labels to print")
	case copies < 1 || copies > MaxLabels:
		return fmt.Errorf("copies must be between 1 and %d", MaxLabels)
	case pages > MaxLabels/copies:
		return fmt.Errorf("that is %d sheets, but one job can print at most %d", pages*copies, MaxLabels)
	case density < MinDensity || density > MaxDensity:
		return fmt.Errorf("density must be between %d and %d", MinDensity, MaxDensity)
	}
	return nil
}

// Validate reports why a job cannot be printed, or nil.
func (j Job) Validate() error {
	if err := CheckSettings(len(j.Pages), j.Copies, j.Density); err != nil {
		return err
	}
	for i, b := range j.Pages {
		if err := checkPage(b); err != nil {
			if len(j.Pages) > 1 {
				return fmt.Errorf("label %d: %w", i+1, err)
			}
			return err
		}
		if (b.Red != nil) != j.color() {
			return errors.New("one job cannot mix labels with and without color")
		}
	}
	return nil
}

func checkPage(b *Bitmap) error {
	switch {
	case b == nil || b.H < 1 || b.W < 1:
		return errors.New("the label has no size")
	case b.W > HeadDots:
		return fmt.Errorf("the label is %d dots wide but the print head has %d", b.W, HeadDots)
	case b.H > 0xFFFF:
		return errors.New("the label is too long")
	case b.Empty():
		return errors.New("the label is blank")
	}
	return nil
}

func (j Job) total() int { return len(j.Pages) * j.Copies }

// Result describes a finished job.
type Result struct {
	Printed int `json:"sheets_printed"`
	Rows    int `json:"rows"`
	// RowsReceived is the printer's own count, or 0 if it reported none.
	RowsReceived int `json:"rows_received,omitempty"`
}

// StartedError wraps a failure that happened after image data was sent, when
// labels may already have come out. Retrying could print duplicates.
type StartedError struct {
	Printed int // sheets the printer had confirmed, in job order
	Total   int // labels in the job
	Err     error
}

func (e *StartedError) Error() string {
	return fmt.Sprintf("printing was interrupted: %v (%d of %d sheets confirmed printed, in order; check the printer before retrying)", e.Err, e.Printed, e.Total)
}

func (e *StartedError) Unwrap() error { return e.Err }

// Print runs a job and returns once the printer confirms every label. Copies of a
// page come out together.
func (p *Printer) Print(ctx context.Context, j Job) (Result, error) {
	if err := j.Validate(); err != nil {
		return Result{}, err
	}
	var res Result
	if _, err := p.request(ctx, cmdSetDensity, []byte{byte(j.Density)}, respSetDensity, replyTimeout); err != nil {
		return res, fmt.Errorf("set density: %w", err)
	}
	if _, err := p.request(ctx, cmdSetLabelType, []byte{p.labelType(ctx)}, respSetLabelType, replyTimeout); err != nil {
		return res, fmt.Errorf("set label type: %w", err)
	}
	rowsSent, err := p.runJob(ctx, j, &res)
	if err == nil {
		return res, nil
	}
	// Leave the printer idle even if ctx was cancelled, and find out how far it
	// got.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*replyTimeout)
	defer cancel()
	if rowsSent && p.t.Connected() {
		if b, err := p.request(cleanup, cmdPrintStatus, []byte{1}, respPrintStatus, time.Second); err == nil && len(b) >= 2 {
			res.Printed = max(res.Printed, min(beInt(b[:2]), j.total()))
		}
	}
	_, _ = p.request(cleanup, cmdPrintEnd, []byte{1}, respPrintEnd, replyTimeout)
	if !rowsSent {
		return res, err
	}
	return res, &StartedError{Printed: res.Printed, Total: j.total(), Err: err}
}

// labelType tells the printer how to find the start of each label. The roll's tag
// says which type it is, such as 5 for transparent labels.
func (p *Printer) labelType(ctx context.Context) byte {
	if r, _ := p.Roll(ctx); r != nil && r.LabelType != 0 {
		return byte(r.LabelType)
	}
	return labelWithGaps
}

// runJob reports whether any image data was sent. Until then nothing can print.
func (p *Printer) runJob(ctx context.Context, j Job, res *Result) (rowsSent bool, err error) {
	totalHi, totalLo := u16(j.total())
	color := byte(colorBlack)
	if j.color() {
		color = colorBlackRed
	}
	start := []byte{totalHi, totalLo, 0, 0, 0, 0, color, speedNormal, 0}
	if _, err := p.request(ctx, cmdPrintStart, start, respPrintStart, replyTimeout); err != nil {
		return false, fmt.Errorf("start: %w", err)
	}
	timeout := replyTimeout
	for _, b := range j.Pages {
		sent, err := p.sendPage(ctx, b, j.Copies, timeout, res)
		rowsSent = rowsSent || sent
		if err != nil {
			return rowsSent, err
		}
		// The printer may only take the next page once it has printed this one.
		timeout = pageTimeout + time.Duration(j.Copies)*timeToPrint(b)
	}
	if err := p.waitPrinted(ctx, j, res); err != nil {
		return rowsSent, err
	}
	if _, err := p.request(ctx, cmdPrintEnd, []byte{1}, respPrintEnd, replyTimeout); err != nil {
		return rowsSent, fmt.Errorf("end: %w", err)
	}
	return rowsSent, nil
}

// sendPage uploads one design. timeout is how long the printer may take to
// accept it.
func (p *Printer) sendPage(ctx context.Context, b *Bitmap, copies int, timeout time.Duration, res *Result) (rowsSent bool, err error) {
	p.mu.Lock()
	p.rowsSeen = 0
	p.mu.Unlock()

	// Printers of this family ignore the first packet after PrintStart, so send
	// one whose reply does not matter.
	if err := p.send(cmdPrintStatus, []byte{1}); err != nil {
		return false, err
	}
	rowsHi, rowsLo := u16(b.H)
	colsHi, colsLo := u16(b.W)
	copiesHi, copiesLo := u16(copies)
	size := []byte{rowsHi, rowsLo, colsHi, colsLo, copiesHi, copiesLo, 0, 0, 0, 0, 0, 0, 0}
	if _, err := p.request(ctx, cmdSetPageSize, size, respSetPageSize, timeout); err != nil {
		return false, fmt.Errorf("set label size: %w", err)
	}
	for _, pkt := range rowPackets(b) {
		if err := ctx.Err(); err != nil {
			return rowsSent, err
		}
		rowsSent = true // Even a failed write may have reached the printer.
		if err := p.send(pkt.Cmd, pkt.Data); err != nil {
			return rowsSent, err
		}
	}
	if _, err := p.request(ctx, cmdPageEnd, []byte{1}, respPageEnd, max(timeout, pageTimeout)); err != nil {
		return rowsSent, fmt.Errorf("finish sending: %w", err)
	}
	p.mu.Lock()
	res.RowsReceived += p.rowsSeen
	p.mu.Unlock()
	res.Rows += b.H
	return rowsSent, nil
}

// waitPrinted polls until the printer has counted every label. Ending the job
// earlier would cut the last label off. Only the page counter is trusted: the
// B2 Pro does not report feed progress as a percentage.
func (p *Printer) waitPrinted(ctx context.Context, j Job, res *Result) error {
	total := j.total()
	patience := stallTimeout
	for _, b := range j.Pages {
		patience = max(patience, stallTimeout-labelTime+timeToPrint(b))
	}
	var last string
	settled := false
	stalled := time.Now().Add(patience)
	for {
		b, err := p.request(ctx, cmdPrintStatus, []byte{1}, respPrintStatus, replyTimeout)
		if err != nil {
			return fmt.Errorf("check progress: %w", err)
		}
		if len(b) < 4 {
			return fmt.Errorf("check progress: unexpected reply %x", b)
		}
		// Firmware 2.13 sends 11 bytes.
		if len(b) >= 10 && b[6] != 0 {
			if b[6] != faultPaperStuck || settled {
				return &PrinterError{Code: b[6]}
			}
			settled = true
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(faultSettleTime):
			}
			continue
		}
		res.Printed = min(beInt(b[:2]), total)
		if res.Printed == total {
			return nil
		}
		if state := string(b[:4]); state != last {
			last = state
			stalled = time.Now().Add(patience)
		} else if time.Now().After(stalled) {
			return errors.New("the printer stopped making progress")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}
