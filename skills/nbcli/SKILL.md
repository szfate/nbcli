---
name: nbcli
description: Print labels on the user's B2 Pro label printer with the nbcli command. Use when the user asks to print, preview or design a label or sticker, or asks about the label printer or its label roll.
---

# Printing labels with nbcli

Run `nbcli help COMMAND`, for example `nbcli help print`, for every option. Results
are JSON on stdout; errors are text on stderr with exit code 1.

## Which printer

There may be several printers with different labels. Without `--printer`, the
saved one is used, or else the only one of theirs that is on. If the user asks for a label size or names a printer:

1. `nbcli labels` lists the `label_size` in each of their printers, how the labels are
   arranged, `labels_left`, and any `problem`. It can take a few seconds per printer.
2. Pick the printer whose `label_size` matches and pass `--printer NAME` to every command
   below. If several match, prefer the saved one (`nbcli config`).
3. If none matches, tell the user what is loaded and ask. Do not print on another
   size. A printer with a `problem` may still have the right labels, so say so.

Sizes are width x height, with width across the print head, so 40x30 and 30x40 are
different labels.

`nbcli help labels` lists the sizes the user has in stock, with their dots. If one
of them suits the job better than what is loaded, suggest it and let the user
change the roll. Only what `nbcli labels` shows is loaded.

## Steps

nbcli tells you what is loaded, and prints it. You design the label and draw it as an
image. Only for a very simple one, let nbcli draw it: see "Simple labels".

1. `nbcli labels` gives the size of one label, and the `sheet` to draw on. See "Label
   and sheet". `nbcli status` has more about one printer, such as its battery, lid
   and paper.
2. Draw a PNG of exactly the sheet's `width_dots` x `height_dots`, so that it is not
   scaled. See "Designing the label".
3. `nbcli preview label.png -o preview.png` saves exactly what will be printed. Look
   at it: check that the text is readable and nothing is cut off. Several sheets are
   saved as `preview-1.png`, `preview-2.png` and so on.
4. Labels are used up, so print only what the user asked for. If they did not state
   the content or the number of labels, show the preview and ask first.
5. `nbcli print label.png`, with the same options as the preview. Then report
   `labels_printed` and any `warning`.

```
nbcli print label.png
nbcli print label.png --copies 2
nbcli print a.png b.png c.png
```

Prefer one job with several sheets to several jobs. A job is at most 100 sheets.

## Label and sheet

`label_size` is one label. The `sheet` is what prints in one go: one label, or
several that are joined on the roll. `arrangement` says which, by its `status`:

- `known`: nbcli knows this roll. Rely on its `columns`, `rows` and `sheet`.
- `assumed`: nbcli does not know this roll, but knows of no joined labels of this
  size, so it takes them to be separate. Go ahead, unless the user says otherwise.
- `unknown`: labels of this size are sold both separate and joined, so there is no
  `sheet` and nbcli does not print without `--size`. Ask the user how the labels are
  joined. `problem` gives the `--size` for each case. Pass it to `preview` and `print`.

If the size is missing, the arrangement is `unknown`, or the user says that an
`assumed` one is wrong, offer them the `report` from `nbcli status` after the job, if
there is one. It asks the developer to add the roll, so that a later version knows it.
Show `message` as plain text, with the lines about how the labels look filled in from
what the user told you. They can copy it, or open the `github` link if they have an
account there. Let the user send it: do not send it yourself.

With several labels on the sheet:

- Draw them all in one image. `labels` in `sheet` gives the place of each in dots:
  `x`, `y`, `width_dots` and `height_dots`. Keep about 1 mm free inside each.
- Each can be different. A place left empty is wasted, so if there are more places than
  the user asked for, fill the rest with the same label. If the labels differ, ask what
  to put there.
- Users ask for labels, but `--copies` counts sheets. For 10 labels from sheets of 6,
  use `--copies 2`: that prints 12, so tell the user about the 2 spare. `--copies 10`
  would print 60.
- `sheets_printed` and `sheets_left` count sheets, `labels_printed` and `labels_left`
  single labels.

Nothing tells you which way a label is meant to be read. Sizes only say how it lies in
the printer, with the width across the print head. A 12x22 label can have upright text,
or text turned by 90 degrees, as on a 22x12 label. Choose what makes the text largest
and suits the use. If it matters, such as on a shape with a clear top, ask the user.
Turn the labels inside the sheet, not the sheet: its size is fixed.

## Simple labels

For a few words, a QR code or both, there is no need to draw an image:

```
nbcli print --text "Shelf 4"
nbcli print --text "Shelf 4" --qr "https://example.com/4"
```

The text is made as large as fits, in one built-in bold font, and line breaks are
kept. If there are several labels on the sheet, it is repeated on each. `preview`
takes the same options. Pass text with `--text`: Windows PowerShell can
turn letters such as õ or ä into `?` when text is piped in. As soon as you want
another font, two text sizes or any other layout, draw an image.

## Designing the label

What the printer can do:

- Dots are black or white. Anything darker than mid-grey turns black and the rest
  white, so draw text without smoothed edges. Add `--dither` only for photos.
- No margin is added, so an image can print to the label's edges. The position seems
  accurate to about 2 dots (0.2 mm), so do not put text or codes right at the edge.
- Labels wider than the print head (48.8 mm) stay white at the sides, about 1.2 mm in
  total on a 50 mm label. The sheet's `width_dots` already leaves that out.
- To turn mm into dots: mm / 25.4 * dpi.
- Text in a font size under 20 dots (1.7 mm) is hard to read.
- A QR code needs at least 3 whole dots per square, and a white border 4 squares
  wide. Never scale a finished code to fit.

What makes a good label:

- Decide what it is read for, and from how far. Make that one thing, such as the name
  or part number, as large as fits, and the rest clearly smaller.
- Leave out what the user does not need. If it is crowded, cut words before you
  shrink the text.
- Leave about 1 mm (12 dots) free around the edges.
- Use bold text and solid shapes. Thin strokes and light greys print badly.
- Break lines where the meaning breaks, and never split a number from its unit.
- Give the labels in a set the same layout and font size: choose the size by the
  longest text.

For example, in Python with Pillow:

```python
from PIL import Image, ImageDraw, ImageFont

W, H, M = 472, 354, 12  # width_dots and height_dots of the sheet, margin
img = Image.new("RGB", (W, H), "white")
d = ImageDraw.Draw(img)
d.fontmode = "1"  # no smoothed edges

def fit(text, width, height):
    """The largest font in which the text fits."""
    for size in range(height, 19, -1):
        font = ImageFont.truetype("BarlowCondensed-Bold.ttf", size)
        l, t, r, b = d.multiline_textbbox((0, 0), text, font=font)
        if r - l <= width and b - t <= height:
            return font
    raise ValueError("does not fit: use fewer words")

d.text((W / 2, 130), "M3 x 12", font=fit("M3 x 12", W - 2 * M, 200), fill="black", anchor="mm")
d.text((W / 2, 290), "Shelf 4", font=fit("Shelf 4", W - 2 * M, 70), fill="black", anchor="mm")
img.save("label.png")
```

On a roll that prints in black and red, always add `--color`, also for an all-black
label. Draw the red parts in pure red (#ff0000). Add `--density 4` for a darker red.
nbcli cannot tell if such a roll is loaded, so if the user wants red but has not said
that it is, ask.

Leave out `--size`: it is read from the loaded roll. Give it only if nbcli says that
the size or the arrangement is unknown, and ask the user first.

## Fonts

Use a font the user already has, or one of these. They are free to use (SIL Open Font
License). Download the file once and keep it:

- Barlow Condensed: narrow, so long text can be larger. I and l look the same, so do
  not use it for codes. Regular is the thinner one.
  - `barlowcondensed/BarlowCondensed-Bold.ttf`
  - `barlowcondensed/BarlowCondensed-Regular.ttf`
- IBM Plex Sans Condensed: a little wider, and keeps I, l and 1 apart. No Ω.
  - `ibmplexsanscondensed/IBMPlexSansCondensed-Bold.ttf`
- IBM Plex Mono: every character has the same width, for codes and serial numbers.
  No Ω.
  - `ibmplexmono/IBMPlexMono-Bold.ttf`
- Atkinson Hyperlegible: wide and very easy to read.
  - `atkinsonhyperlegible/AtkinsonHyperlegible-Bold.ttf`

Put this in front of the file name to get its link:

```
https://raw.githubusercontent.com/google/fonts/d50d12f162efc7bde4ce60f64b03949c56c9f317/ofl/
```

A character that a font lacks is usually drawn as an empty box, so look for those in
the preview.

## When something fails

- "printing was interrupted": labels may already have come out. Never print
  again by yourself. Tell the user how many were confirmed and ask them to check.
- "several of your printers are on": run `nbcli labels` and pick one as described
  under "Which printer".
- "no printer chosen": run `nbcli scan` and ask the user which printer is
  theirs, even if only one is listed: others in range may be someone else's. Then
  save it with `nbcli config --printer NAME`.
- Cannot connect: it has already retried. Ask the user to check that the printer
  is on and that the printer's own app is closed on their phone and computer.
- "no paper" after printing started: the roll probably ran out. Its last label may
  have printed well without being confirmed, so ask the user to look at it before
  you print it again.
- Lid open or no paper: tell the user and wait.
