package main

import (
	"fmt"
	"io"
)

const overview = `nbcli prints labels over USB or Bluetooth.
The NIIMBOT B2 Pro is the only supported printer. Others are refused.

Usage:
  nbcli COMMAND [OPTIONS]

Commands:
  scan       list printers in range
  labels     show which labels are loaded in each of your printers
  status     show one printer's battery, lid, paper and label roll
  config     show or save the default printer, label size and density
  preview    save an image of exactly what would be printed
  print      print labels
  help       show this page, or the details of one command

Run "nbcli help COMMAND" for its options, output and examples.

Getting started:
  nbcli scan                                  find your printer's name
  nbcli config --printer "B2 Pro-XXXXXXXXXX"  save it as the default
  nbcli print --text "Hello"                  print a label

Output:
  Results are JSON on stdout. Errors are text on stderr, with exit code 1.
`

const printerOptions = `  --printer NAME   the printer to use: a name or address from "nbcli scan", or
                   "usb" for the one on a USB cable; default: the saved printer
  --debug          log the traffic with the printer to stderr
`

const labelOptions = `INPUT is a PNG, JPEG, GIF, BMP or WebP file, or "-" to read an image or text from
stdin.
Each input becomes one label. Instead of inputs, use --text, --qr or both.

Content:
  --text TEXT      text, made as large as fits; line breaks are kept
  --lines          make each line of the text its own label; empty lines are
                   skipped, and any --qr is repeated on every label
  --qr TEXT        QR code, placed beside or above any text
  --font FILE      TrueType or OpenType font for text; default: Go Bold

Images:
  Images are scaled to fit the label. One that already has the label's exact size
  in dots is printed unchanged, which is the sharpest. The printer has 300 dots
  per inch and is 576 dots (48.8 mm) wide.
  --rotate DEG     turn the image clockwise by 90, 180 or 270 degrees
  --dither         turn greys into dot patterns, for photos

Good to know when drawing an image:
  - No margin is added: an image of the exact size prints to the label's edges.
  - The position seems accurate to about 2 dots (0.2 mm). On a 15x8 2L3R roll,
    prints came out that much too low, and moving the image up 2 dots fixed it.
  - Labels wider than the print head stay white at the sides, about 1.2 mm in
    total on a 50 mm label. Draw those 576 dots wide: a wider image is
    shrunk to fit.
  - Dots are black or white. Without --dither, anything darker than mid-grey turns
    black and the rest white.
  - Text in a font size under 20 dots (1.7 mm) is hard to read.
  - A QR code needs at least 3 dots per square, and a white border 4 squares wide.

Label size:
  --size WxH       size in mm, with the width across the print head; default: read
                   from the loaded roll, or else the saved size

`

var commandHelp = map[string]string{
	"scan": `List printers in range. This does not connect to any of them.

Usage:
  nbcli scan

Output:
  usb         printers on a USB cable
  paired      printers paired with this computer (Windows only), even if they are
              switched off
  bluetooth   printers in Bluetooth range; rssi is the signal strength, and a
              value closer to 0 is stronger

A printer that is on can be missed, so scan again if yours is not listed. Others
in range may belong to someone else.
`,

	"labels": `Show which labels are loaded in each of your printers, to pick the right one.

Usage:
  nbcli labels [PRINTER...] [--debug]

This connects to each printer that is on USB, paired with this computer (Windows
only) or saved as the default, and to any PRINTER you name. Others in range are
left alone. A printer that is switched off can take several seconds.

Options:
  --debug          log the traffic with the printers to stderr

Output, for each printer:
  printer       the name to pass to --printer
  size          label size in mm, with the width across the print head
  dpi           print resolution in dots per inch, as the printer reports it
  width_dots    image width that prints without scaling, limited to the print head
  height_dots   image height that prints without scaling
  labels_left   the printer's estimate for the loaded roll
  problem       why it cannot print or be read, if so

Label sizes in stock, to choose from when another roll can be loaded. Each size in
mm is followed by its dots:

  20x8    236x94        30x20   354x236       30x30   354x354
  30x60   354x709       30x90   354x1063      38x70   449x827
  40x30   472x354       40x40   472x472       40x60   472x709
  40x100  472x1181      50x30   576x354       50x40   576x472

Several small labels side by side (L) or in rows (R), given as the size of one:

  6x12 4L     10x20 4L    12x22 4L    15x8 2L3R
  22x6 2R     30x10 2R    50x10 2R    50x15 2R

On these rolls, "nbcli labels" shows the size of one small label. To print the
whole group, draw it as one image and give its full size with --size. The warning
about the size is then expected. Each group counts as one in labels_left, which
makes that number too high.

The labels in a group touch, with no gap between them, so the whole group is:

  6x12 4L      24x12   283x142
  10x20 4L     40x20   472x236
  12x22 4L     48x22   567x260
  15x8 2L3R    30x24   354x283
  30x10 2R     30x20   354x236
  22x6 2R      22x12   260x142
  50x10 2R     50x20   576x236
  50x15 2R     50x30   576x354

Examples:
  nbcli labels
  nbcli labels "B2 Pro-XXXXXXXXXX"
`,

	"status": `Show the state of one printer. This does not move the paper.

Usage:
  nbcli status [OPTIONS]

Options:
` + printerOptions + `
Output:
  battery_percent, lid_closed, paper_loaded
  model, serial, firmware, hardware
  dpi      print resolution in dots per inch
  label    size of the loaded labels and the gap between them, in mm
  roll     from the chip in the roll: labels used, and capacity when new

label and roll are missing if the roll has no chip that the printer can read.

Examples:
  nbcli status
  nbcli status --printer usb
`,

	"config": `Show the saved defaults, or change those given as options.

Usage:
  nbcli config [OPTIONS]

Options:
  --printer NAME   default printer: a name or address from "nbcli scan", or
                   "usb"
  --size WxH       label size in mm for rolls whose size cannot be read
  --density 1-5    default darkness

Output:
  The path of the file and the saved values. To keep the file elsewhere, set the
  environment variable NBCLI_CONFIG to its full path.

Examples:
  nbcli config
  nbcli config --printer "B2 Pro-XXXXXXXXXX"
  nbcli config --size 50x30 --density 4
`,

	"preview": `Save an image of exactly what "nbcli print" would print. Uses no labels.

Usage:
  nbcli preview [INPUT...] -o FILE.png [OPTIONS]

` + labelOptions + `Options:
  -o FILE.png      where to save the image (required); several labels are saved as
                   FILE-1.png, FILE-2.png and so on
` + printerOptions + `
The printer is only contacted to read the label size, so not if --size is given.

Output:
  size      label size used, in mm
  warning   set if the size may be wrong
  labels    for each label: file, size in dots, and whether it is blank

Examples:
  nbcli preview --text "Shelf 4" -o preview.png
  nbcli preview label.png --size 50x30 -o preview.png
`,

	"print": `Print labels. All are checked first, so a mistake in one means none are printed.

Usage:
  nbcli print [INPUT...] [OPTIONS]

` + labelOptions + `Options:
  --copies N       copies of each label, printed together; default 1
  --density 1-5    darkness; default: the saved density, or else 3
` + printerOptions + `
All labels are printed in order as one job, of at most 100 labels.

Output:
  printed         labels the printer confirmed
  rows            rows of dots sent
  rows_received   rows of dots the printer says it received
  size            label size used, in mm
  warning         set if the size may be wrong

If the connection fails before any label data is sent, it is tried again. After
that nothing is sent twice: the error says how many labels were confirmed. Check
the printer before you print again, or you may get duplicates.

Examples:
  nbcli print --text "Shelf 4"
  nbcli print --text "Shelf 4" --qr https://example.com/4 --copies 2
  nbcli print a.png b.png c.png
  nbcli print photo.jpg --dither --rotate 90
  nbcli print --text "One label" --size 40x30 --printer usb
`,
}

// writeHelp shows the overview, or the help of one command.
func writeHelp(w io.Writer, topics []string) error {
	text := overview
	if len(topics) > 0 && topics[0] != "help" {
		var ok bool
		if text, ok = commandHelp[topics[0]]; !ok {
			return fmt.Errorf("unknown command %q: see nbcli help", topics[0])
		}
	}
	_, err := io.WriteString(w, text)
	return err
}
