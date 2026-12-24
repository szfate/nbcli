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

1. `nbcli labels` lists the `size` in each of their printers, the matching image
   size in dots, `labels_left`, and any `problem`. It can take a few seconds per printer.
2. Pick the printer whose size matches and pass `--printer NAME` to every command
   below. If several match, prefer the saved one (`nbcli config`).
3. If none matches, tell the user what is loaded and ask. Do not print on another
   size. A printer with a `problem` may still have the right labels, so say so.

Sizes are width x height, with width across the print head, so 40x30 and 30x40 are
different labels.

`nbcli help labels` lists the sizes the user has in stock, with their dots. If one
of them suits the job better than what is loaded, suggest it and let the user
change the roll. Only what `nbcli labels` shows is loaded.

## Steps

1. `nbcli status` shows whether the lid is closed, paper is loaded, the label
   size in mm, and labels `used` out of the roll's `capacity`.
2. `nbcli preview ... -o FILE.png` with the same options you will print with.
   Look at the image: check that the text is readable and nothing is cut off.
   Several labels are saved as `FILE-1.png`, `FILE-2.png` and so on.
3. Labels are used up, so print only what the user asked for. If they did not
   state the content or the number of labels, show the preview and ask first.
4. `nbcli print ...`, then report `printed` and any `warning`.

## Content

```
nbcli print --text "Shelf 4"
nbcli print --text "Shelf 4" --qr "https://example.com/4"
nbcli print a.png b.png c.png
nbcli print --text "..." --copies 2
```

- Text is sized to fill the label, so keep it short. Use line breaks to control
  the layout.
- `--lines` prints each line of the text as its own label, in one job. Any `--qr`
  is the same on all of them; for different codes, run `print` once per label.
- Pass text with `--text`. Windows PowerShell can turn letters such as õ or ä
  into `?` when text is piped in.
- On a roll that prints in black and red, always add `--color`, also for black
  text. `--red` prints the text in red, and turns on `--color`. In an image, draw
  the red parts in pure red (#ff0000). Add `--density 4` for a darker red. nbcli
  cannot tell if such a roll is loaded, so if the user wants red but has not said
  that it is, ask.
- For any other layout, draw a black and white PNG and print that. Make it exactly
  `width_dots` x `height_dots` from `nbcli labels`, so that it is not scaled. The
  same output has the `dpi`, to turn mm into dots: mm / 25.4 * dpi. Add `--dither`
  only for photos.
- The design of an image is up to you. What the printer can do:
  - No margin is added, so an image can print to the label's edges. The
    position seems accurate to about 2 dots (0.2 mm), so do not put text or codes
    right at the edge.
  - Labels wider than the print head (48.8 mm) stay white at the sides, about
    1.2 mm in total on a 50 mm label. `width_dots` already leaves that out.
  - Dots are black or white. Without `--dither`, anything darker than mid-grey
    turns black and the rest white (red needs `--color`), so draw text without
    smoothed edges.
  - Text in a font size under 20 dots (1.7 mm) is hard to read.
  - A QR code needs at least 3 whole dots per square, and a white border 4
    squares wide.
- Leave out `--size`: it is read from the loaded roll. Give it only if nbcli
  says the size is unknown, and ask the user for it, or for a roll with several
  small labels side by side or in rows. Those show up as one small label, such as
  6x12, and need the size of the whole group: see `nbcli help labels`.

Prefer one job with several labels to several jobs. A job is at most 100 labels.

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
