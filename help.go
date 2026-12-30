package main

import (
	_ "embed"
	"fmt"
	"io"
	"strings"
)

//go:embed skills/nbcli/SKILL.md
var skill string

// guide returns the agent skill without its header, which is only for the
// programs that load skills.
func guide() string {
	_, text, _ := strings.Cut(skill, "\n---\n")
	return strings.TrimLeft(text, "\n")
}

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
  guide      show how to use these commands together, written for AI agents
  version    show the version of nbcli
  help       show this page, or the details of one command

Run "nbcli help COMMAND" for its options, output and examples.
AI agents: run "nbcli guide" before you print.

Getting started:
  nbcli scan                                  find your printer's name
  nbcli config --printer "B2 Pro-XXXXXXXXXX"  save it as the default
  nbcli print --text "Hello"                  print a label

Output:
  Results are JSON on stdout. Errors are text on stderr, with exit code 1.
`

const printerOptions = `  --printer NAME   the printer to use: a name or address from "nbcli scan", or
                   "usb" for the one on a USB cable; default: the saved printer,
                   or else the only one that is on, of those on USB or paired
                   with this computer (Windows only)
  --timeout SEC    if several printers have to be tried to find that one, the
                   longest to wait for each to answer; default: the saved
                   timeout, or else no fixed limit
  --debug          log the traffic with the printer to stderr
`

const labelOptions = `INPUT is a PNG, JPEG, GIF, BMP or WebP file, or "-" to read an image or text from
stdin.
Each input becomes one sheet, which is one label on most rolls: see "Label size".
Instead of inputs, use --text, --qr or both.

Content, for simple labels. For any other font or layout, draw an image:
  --text TEXT      text, made as large as fits; line breaks are kept
  --lines          make each line of the text its own sheet; empty lines are
                   skipped, and any --qr is repeated on every sheet
  --qr TEXT        QR code, placed beside or above any text

Images:
  Images are scaled to fit the sheet. One that already has the sheet's exact size
  in dots is printed unchanged, which is the sharpest. The printer has 300 dots
  per inch and is 576 dots (48.8 mm) wide.
  --rotate DEG     turn the image clockwise by 90, 180 or 270 degrees
  --dither         turn greys into dot patterns, for photos

Black and red labels:
  --color          print in black and red. Use it for everything on such a roll:
                   without it the printer runs too fast for these labels. Red
                   parts of an image print red. It has no use on other rolls, and
                   nbcli cannot tell which kind is loaded
  --red            print the text in red, and any QR code in black; this turns on
                   --color

Good to know when drawing an image:
  - No margin is added: an image of the exact size prints to the label's edges.
  - The position seems accurate to about 2 dots (0.2 mm). On a 15x8 2L3R roll,
    prints came out that much too low, and moving the image up 2 dots fixed it.
  - Labels wider than the print head stay white at the sides, about 1.2 mm in
    total on a 50 mm label. Draw those 576 dots wide: a wider image is
    shrunk to fit.
  - Dots are black or white. Without --dither, anything darker than mid-grey turns
    black and the rest white. With --color, clear reds print red, best drawn as
    pure red (#ff0000); other colors turn black or white.
  - Text in a font size under 20 dots (1.7 mm) is hard to read.
  - A QR code needs at least 3 dots per square, and a white border 4 squares wide.

Label size:
  --size WxH       size of the sheet in mm, with the width across the print head;
                   default: read from the loaded roll, or else the saved size

The sheet is what prints in one go: one label, or several that are joined on the
roll. If there are several:
  - Draw all of its labels in one image. "nbcli labels" gives the size of the
    sheet and where each label is on it.
  - Text and QR codes are repeated on each label. With --size they are drawn once,
    as nbcli then takes the sheet to be a single label.
  - Labels may be meant to be read upright or turned by 90 degrees. The chip does
    not say which. Text is drawn across the print head: to turn it, draw an image.

`

var commandHelp = map[string]string{
	"scan": `List printers in range. This does not connect to any of them.

Usage:
  nbcli scan

Output:
  usb               printers on a USB cable: port and serial number
  paired            printers paired with this computer (Windows only), even if
                    they are switched off: name and address
  bluetooth         printers in Bluetooth range: name, address and rssi, the
                    signal strength, where a value closer to 0 is stronger
  usb_error         why USB could not be searched, if so
  bluetooth_error   why Bluetooth could not be searched, if so

A printer that is on can be missed, so scan again if yours is not listed. Others
in range may belong to someone else.
`,

	"labels": `Show which labels are loaded in each of your printers, to pick the right one.

Usage:
  nbcli labels [PRINTER...] [OPTIONS]

This connects to each printer that is on USB, paired with this computer (Windows
only) or saved as the default, and to any PRINTER you name. Others in range are
left alone. A printer that is switched off can take several seconds.

Options:
  --timeout SEC    the longest to wait for each printer to answer, up to 300; 0 is
                   no fixed limit; default: the saved timeout, or else 0. If it is
                   too short, a printer that is on can be missed
  --debug          log the traffic with the printers to stderr

Output, for each printer:
  printer       the name to pass to --printer
  label_size    size of one label in mm, with the width across the print head
  arrangement   how labels are joined on the roll:
    status        known: nbcli knows this roll by its barcode
                  assumed: it does not, but knows of no joined labels of this
                  size, so it takes them to be separate
                  unknown: it does not, and this size is also sold joined, so
                  there are no columns, rows or sheet
    columns       labels side by side
    rows          labels below each other
  sheet         what prints in one go, with all the labels that are joined:
    size          size in mm, with the width across the print head
    width_dots    image width that prints without scaling, limited to the print
                  head
    height_dots   image height that prints without scaling
    labels        where each label is on the sheet, row by row: x and y of its
                  top left corner, width_dots and height_dots
  dpi           print resolution in dots per inch, as the printer reports it
  labels_left   the printer's estimate for the loaded roll, in single labels
  sheets_left   the same in sheets, which is what --copies counts
  problem       why it cannot print or be read, if so. If the arrangement is
                unknown, it says which --size to give
  report        only if the size or the arrangement is unknown: a message that
                asks the developer to add the roll. nbcli does not send it. It has
                the barcode and data of this kind of roll, but no serial numbers:
    message       the text, to send in any way after filling in the first lines
    github        a link that opens it as a GitHub issue, which is public and
                  needs an account

Which way up a label is read is not known. A 12x22 label may be meant for upright
text, or for text turned by 90 degrees: let what is on it decide.

Label sizes in stock, to choose from when another roll can be loaded. Each size in
mm is followed by its dots:

  20x8    236x94        30x20   354x236       30x30   354x354
  30x60   354x709       30x90   354x1063      38x70   449x827
  40x30   472x354       40x40   472x472       40x60   472x709
  40x100  472x1181      50x30   576x354       50x40   576x472

Labels joined side by side (L) or in rows (R), with no gap between them. The size
of one label, then of the sheet:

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

	"guide": `Show a short manual for AI agents, as Markdown: how to choose a printer, check the
labels, preview and then print. It is the text of the nbcli agent skill, for this
version of nbcli.

Usage:
  nbcli guide
`,

	"version": `Show the version of nbcli, as text: "nbcli 1.2.3".

Usage:
  nbcli version
`,

	"status": `Show the state of one printer. This does not move the paper.

Usage:
  nbcli status [OPTIONS]

Options:
` + printerOptions + `
Output:
  model             the printer's model
  serial            its serial number
  firmware          its software version
  hardware          its hardware version
  dpi               print resolution in dots per inch
  battery_percent   battery charge
  lid_closed        whether the lid is closed
  paper_loaded      whether labels are loaded
  label             one label, in mm, as given by the chip:
    width_mm          width across the print head
    height_mm         height
    gap_mm            gap between labels
  roll              from the chip in the roll:
    barcode           product code of the roll
    serial            serial number of the roll
    label_type        kind of labels: 1 is with gaps, 2 black marks, 3 continuous,
                      4 perforated, 5 transparent
    used              labels printed from the roll, as counted by the printer; it
                      counts sheets, so joined labels count as one
    capacity          labels on a new roll, counting each one
    limit             a second total on the chip, seen to be 20% above capacity,
                      probably to allow for misprints; nbcli does not use it
  arrangement       how the labels are joined: see "nbcli help labels"
  sheet             what prints in one go: see "nbcli help labels"
  warning           set if the arrangement is unknown
  report            a message to have the roll added, if its arrangement is
                    unknown or only assumed: see "nbcli help labels"

label, roll, arrangement and sheet are missing if the roll has no chip that the
printer can read. For the labels left, run "nbcli labels".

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
  --timeout SEC    the longest to wait for each printer to answer when several are
                   tried, up to 300; 0 is no fixed limit

Output:
  path      where the settings are saved. To keep the file elsewhere, set the
            environment variable NBCLI_CONFIG to its full path
  printer, size, density, timeout
            the saved values; those not set are left out

Examples:
  nbcli config
  nbcli config --printer "B2 Pro-XXXXXXXXXX"
  nbcli config --size 50x30 --density 4
  nbcli config --timeout 5
`,

	"preview": `Save an image of exactly what "nbcli print" would print. Uses no labels.

Usage:
  nbcli preview [INPUT...] -o FILE.png [OPTIONS]

` + labelOptions + `Options:
  -o FILE.png      where to save the image (required); several sheets are saved as
                   FILE-1.png, FILE-2.png and so on
` + printerOptions + `
The printer is only contacted to read the label size, so not if --size is given.

Output:
  sheet_size    size used for each image, in mm
  warning       set if the size may be wrong
  images        for each sheet: file, width_dots, height_dots, and blank, which is
                true if nothing would be printed on it

Examples:
  nbcli preview --text "Shelf 4" -o preview.png
  nbcli preview label.png --size 50x30 -o preview.png
`,

	"print": `Print labels. All are checked first, so a mistake in one means none are printed.

Usage:
  nbcli print [INPUT...] [OPTIONS]

` + labelOptions + `Options:
  --copies N       copies of each sheet, printed together; default 1. To get 10
                   labels from sheets of 6, print 2 copies: 2 labels are spare
  --density 1-5    darkness; default: the saved density, or else 3
` + printerOptions + `
All sheets are printed in order as one job, of at most 100 sheets.

Output:
  sheets_printed  sheets the printer confirmed
  labels_printed  labels on those sheets; left out if the size is not read from
                  the roll, as nbcli then does not know how many are on a sheet
  rows            rows of dots sent
  rows_received   rows of dots the printer says it received
  sheet_size      size used for each sheet, in mm
  warning         set if the size may be wrong

If the connection fails before any label data is sent, it is tried again. After
that nothing is sent twice: the error says how many sheets were confirmed. Check
the printer before you print again, or you may get duplicates.

The last label on a roll can end with the error "no paper" and not be confirmed,
even if it printed well. It can also stick to the roll and print badly: loosen it
by hand first.

On black and red labels, --density 4 gives a darker red than the default 3.

Examples:
  nbcli print --text "Shelf 4"
  nbcli print --text "Shelf 4" --qr https://example.com/4 --copies 2
  nbcli print a.png b.png c.png
  nbcli print photo.jpg --dither --rotate 90
  nbcli print warning.png --color --density 4
  nbcli print --text "Fragile" --red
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
