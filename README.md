# nbcli

A small command-line tool that prints labels. Made to be scripted: results are
JSON, errors are plain text with a non-zero exit code.

It works with one label printer, the B2 Pro, over USB or Bluetooth. See
[Supported printer](#supported-printer).

## Setup

On macOS, with [Homebrew](https://brew.sh):

```
brew tap szfate/nbcli https://github.com/szfate/nbcli
brew install szfate/nbcli/nbcli
```

On Windows, with [Scoop](https://scoop.sh):

```
scoop bucket add nbcli https://github.com/szfate/nbcli
scoop install nbcli/nbcli
```

On Linux, download the `.deb` or `.rpm` for your processor from the
[releases](https://github.com/szfate/nbcli/releases) and install it. To update,
install the newer file the same way:

```
sudo apt install ./nbcli_*.deb
sudo dnf install ./nbcli-*.rpm
```

With Go 1.25 or newer, on any system:

```
go install github.com/szfate/nbcli@latest
```

Or download the archive for your system from the releases, unpack it and put
`nbcli` in a folder that is on your PATH. The downloads are not signed, so Windows
and macOS may warn about them. On macOS, `xattr -d com.apple.quarantine nbcli` lets
it run.

Then find your printer and save it as the default:

```
nbcli scan
nbcli config --printer "B2 Pro-XXXXXXXXXX"
```

With a USB cable, use `--printer usb` instead of the name.

Without a saved printer, `nbcli` uses the one on USB or paired with Windows. If there
are several, it uses the only one that is on, or asks you to choose. Saving one is
faster, since `nbcli` then does not have to try them all. `nbcli config --timeout 5`
limits the wait for each to 5 seconds, also in `nbcli labels`. Other printers in range
are never used unless you name them.
Close the printer's own app first: the printer accepts one connection at a time.

## Use

```
nbcli status
nbcli preview --text "Shelf 4" --qr https://example.com/4 -o preview.png
nbcli print --text "Shelf 4" --qr https://example.com/4 --copies 2
nbcli print label.png
nbcli print a.png b.png c.png
echo "Shelf 4" | nbcli print -
nbcli print - --lines < names.txt
```

Several inputs, or `--lines` for one sheet per line of text, print in order as
one job of up to 100 sheets. A sheet is what prints in one go, which is one label on
most rolls. `--copies` applies to each sheet.

`--text` and `--qr` are for simple labels, in one built-in font. For any other font or
layout, draw the label as an image, or let an AI agent do it: `nbcli guide` tells it
how.

Run `nbcli help` for an overview, and `nbcli help print` for every option of a
command, with examples.

The label size is read from the chip in the loaded roll. `--size 50x30` overrides
it, with a warning in the result if the two differ. For rolls without a chip,
save a size with `nbcli config --size 50x30`.

`nbcli labels` keeps two sizes apart: `label_size` is one label, and `sheet` is what
prints in one go. They differ on rolls with joined labels, such as 50x15 2R: two rows
of 50x15 labels on a 50x30 sheet. The chip gives only the size of one label, so
`nbcli` knows the arrangement by the roll's barcode, and says if it is `known`,
`assumed` or `unknown`. If it is unknown, printing needs `--size` with the size of the
sheet.

To have a roll added, send the `report` that `nbcli status` shows for it. Its `message`
already has the roll's data, without serial numbers, and its `github` link opens the
same text as an issue. `nbcli` itself sends nothing. The rolls are listed in
[internal/label/rolls.go](internal/label/rolls.go). Which way up a label is read is not
known for any roll.

With several printers, `nbcli labels` shows which labels each one has loaded, so
you can pass the right one to `--printer`. It connects to printers that are paired
with Windows, on USB, saved as the default or named in the command, but not to
others that happen to be in range. `nbcli help labels` also lists the label sizes in
stock.

Images can be PNG, JPEG, GIF, BMP or WebP, and are scaled to fit the label. For the
sharpest result, draw them at the exact size in dots, which `nbcli labels` shows as
the `width_dots` and `height_dots` of the `sheet`. At 300 dpi, a 30x20 mm label is
354x236. The print head is 576 dots wide, so a 50x30 mm label is 576x354.

For labels that print in black and red, add `--color`: red parts of an image then
print red. Use it for everything on such a roll, also black text, as `nbcli` cannot
tell which kind is loaded and otherwise prints too fast for it. `--red` prints the
text in red:

```
nbcli print warning.png --color --density 4
nbcli print --text "Fragile" --red
```

On the roll tried, `--density 4` gave a darker red than the default 3.

No margin is added to images, so they can print to the label's edges. Labels wider
than the print head (48.8 mm) stay white at the sides, about 1.2 mm in total on a
50 mm label.

If a print fails after it has started, the error says how many sheets were
confirmed. Check the printer before retrying, or you may print duplicates. The last
label on a roll can end with "no paper" and not be confirmed, even if it printed
well.

### Dropped connections

Use `--debug` to see the traffic. If Bluetooth keeps dropping, disconnect other
devices, such as headphones, from the same adapter, or use USB.

## Use with AI agents

[skills/nbcli](skills/nbcli/SKILL.md) is an [agent skill](https://agentskills.io)
that teaches coding agents to check the printer, preview labels and print them.
Agents normally load only its short description until a label is needed.

`nbcli guide` prints the same text without any setup, always for the installed
version. To use it instead of the skill, tell your agent to run it before printing.

The packages include the skill but do not turn it on. Link it into your skills
folder once, and it is updated together with `nbcli`. Many agents, such as Codex,
Cursor, Gemini CLI, GitHub Copilot and OpenCode, read `~/.agents/skills`. For Claude
Code, use `~/.claude/skills` instead in the commands below. For others, check their
documentation.

Homebrew:

```
mkdir -p ~/.agents/skills
ln -s "$(brew --prefix)/share/nbcli/skills/nbcli" ~/.agents/skills/nbcli
```

`.deb` or `.rpm`:

```
mkdir -p ~/.agents/skills
ln -s /usr/share/nbcli/skills/nbcli ~/.agents/skills/nbcli
```

Scoop, in PowerShell:

```
mkdir -Force ~\.agents\skills
New-Item -ItemType Junction -Path "$HOME\.agents\skills\nbcli" -Target "$(scoop prefix nbcli)\skills\nbcli"
```

If you copied the skill there before, remove that copy first. With `go install` or a
downloaded archive, copy the [skills/nbcli](skills/nbcli) folder there instead of
linking it, and copy it again when you update `nbcli`.

## Build

```
go test ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/nbcli.exe .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o dist/nbcli .
```

macOS builds need a Mac with the Xcode Command Line Tools, because Bluetooth
access there goes through cgo. On first use, macOS asks to allow Bluetooth for
your terminal.

## Status

Printing works on Windows with a real B2 Pro over Bluetooth Classic, including
copies, jobs with several labels and reading the label size. On macOS, single
labels have been printed over Bluetooth Low Energy. Everything else has only been
tried against a simulated printer. To test a computer with a 30x20 mm roll, print
a ruler that also shows any offset in millimetres:

```
nbcli print testdata/ruler-30x20.png --size 30x20 --debug
```

| System  | Builds     | Bluetooth Classic | Bluetooth Low Energy | USB        |
|---------|------------|-------------------|----------------------|------------|
| Windows | yes        | prints            | connects, can drop   | not tested |
| Linux   | yes        | not supported     | not tested           | not tested |
| macOS   | yes        | not supported     | prints               | not tested |

On Windows, pair the printer in the Bluetooth settings first. `nbcli` then uses
Bluetooth Classic, and falls back to Low Energy only if the printer is not paired.
On the one PC tried, Low Energy often failed or dropped, also with an unrelated
Bluetooth library (bleak).

## Supported printer

Only the NIIMBOT B2 Pro. `nbcli` reads the model number as soon as it connects and
refuses every other printer, including the similar B2 and B1 Pro, before sending it
anything to print.

This is an unofficial project, not affiliated with or endorsed by NIIMBOT, which is
a trademark of its owner. Use it at your own risk.

## Credits

`nbcli` would not exist without the people who worked out the printer's protocol:

- [niimbluelib](https://github.com/MultiMote/niimbluelib) by MultiMote (MIT)
- [niimbot-web-bluetooth](https://github.com/iscarelli/niimbot-web-bluetooth) by
  iscarelli (MIT)
- [NIIMBOT Community Wiki](https://printers.niim.blue/) (CC BY-SA 4.0)

It is built with [tinygo bluetooth](https://github.com/tinygo-org/bluetooth),
[go.bug.st/serial](https://github.com/bugst/go-serial),
[go-qrcode](https://github.com/skip2/go-qrcode), the
[Go image libraries](https://pkg.go.dev/golang.org/x/image) and the Go Bold font by
Bigelow & Holmes. Their licences, and those of the libraries they use, are in
[THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt). Include that file if you share
a built program.

## License

[MIT](LICENSE)
