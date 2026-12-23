package b2pro

import "fmt"

// PrinterError is a fault the printer itself reported.
type PrinterError struct{ Code byte }

// errorText describes the codes named in the NIIMBOT Community Wiki.
var errorText = map[byte]string{
	0x01: "the lid is open",
	0x02: "no paper",
	0x03: "low battery",
	0x04: "battery problem",
	0x05: "cancelled by the user",
	0x06: "bad image data",
	0x07: "overheated",
	0x08: "the paper did not come out correctly",
	0x09: "busy with something else",
	0x0A: "no print head",
	0x0B: "low temperature",
	0x0C: "loose print head",
	0x10: "wrong paper",
	0x11: "setting the paper type failed",
	0x12: "setting the print mode failed",
	0x13: "setting the density failed",
	0x14: "writing to the chip in the roll failed",
	0x16: "communication failed",
	0x17: "disconnected",
	0x1C: "check the paper",
	0x1D: "the chip in the roll was not updated",
	0x1E: "unsupported density",
	0x32: "invalid page",
	0x34: "no data arrived in time",
}

func (e *PrinterError) Error() string {
	if s, ok := errorText[e.Code]; ok {
		return fmt.Sprintf("%s (printer error 0x%02x)", s, e.Code)
	}
	return fmt.Sprintf("printer error 0x%02x", e.Code)
}
