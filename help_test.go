package main

import (
	"flag"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/szfate/nbcli/internal/b2pro"
	"github.com/szfate/nbcli/internal/ble"
	"github.com/szfate/nbcli/internal/classic"
	"github.com/szfate/nbcli/internal/config"
	"github.com/szfate/nbcli/internal/label"
	"github.com/szfate/nbcli/internal/usb"
)

func TestStockSizesInDots(t *testing.T) {
	rows := regexp.MustCompile(`(\d+x\d+) +(\d+x\d+)`).FindAllStringSubmatch(commandHelp["labels"], -1)
	if len(rows) == 0 {
		t.Fatal("no label sizes in the help")
	}
	for _, row := range rows {
		size, err := label.ParseSize(row[1])
		if err != nil {
			t.Fatal(err)
		}
		w, h := size.Dots()
		if want := fmt.Sprintf("%dx%d", w, h); row[2] != want {
			t.Errorf("%s: help says %s dots, want %s", row[1], row[2], want)
		}
	}
}

func TestHelpListsJoinedLabels(t *testing.T) {
	rows := regexp.MustCompile(`(?m)^  (\d+x\d+) ((?:\dL)?(?:\dR)?) +(\d+x\d+) `).FindAllStringSubmatch(commandHelp["labels"], -1)
	joined := 0
	for _, row := range rows {
		if row[2] == "" {
			continue // ordinary labels
		}
		joined++
		small, err := label.ParseSize(row[1])
		if err != nil {
			t.Fatal(err)
		}
		c, status := label.FindSheet("unknown", small)
		layout := ""
		if c.Columns > 1 {
			layout += fmt.Sprintf("%dL", c.Columns)
		}
		if c.Rows > 1 {
			layout += fmt.Sprintf("%dR", c.Rows)
		}
		if status != label.Unknown || c.Label != small || layout != row[2] || c.Size().String() != row[3] {
			t.Errorf("help says %q, but the sheet is %+v (%s)", row[0], c, status)
		}
	}
	if joined != 8 {
		t.Errorf("%d kinds of joined labels in the help", joined)
	}
}

func TestHelpCoversEveryOption(t *testing.T) {
	documented := regexp.MustCompile(`(?m)^  --?([a-z]+) `)
	for cmd, text := range commandHelp {
		fs, _ := newFlags(cmd, &options{})
		if fs == nil {
			t.Errorf("help for unknown command %q", cmd)
			continue
		}
		listed := map[string]bool{}
		for _, m := range documented.FindAllStringSubmatch(text, -1) {
			listed[m[1]] = true
			if fs.Lookup(m[1]) == nil {
				t.Errorf("%s: help lists unknown option %s", cmd, m[1])
			}
		}
		fs.VisitAll(func(f *flag.Flag) {
			if !listed[f.Name] {
				t.Errorf("%s: option %s is not in the help", cmd, f.Name)
			}
		})
		if !strings.Contains(overview, "\n  "+cmd+" ") {
			t.Errorf("%s is not in the overview", cmd)
		}
		for _, args := range [][]string{{"help", cmd}, {cmd, "--help"}, {cmd, "-h"}} {
			if out, err := cli("", args...); err != nil || out != text {
				t.Errorf("%v: err = %v, output %.40q", args, err, out)
			}
		}
	}
	for _, args := range [][]string{{"help"}, {"--help"}, {"help", "help"}} {
		if out, err := cli("", args...); err != nil || out != overview {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func TestGuide(t *testing.T) {
	setup(t, nil)
	out, err := cli("", "guide")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "# Printing labels with nbcli\n") {
		t.Errorf("guide starts with %.60q", out)
	}
	if !strings.HasSuffix(skill, out) {
		t.Error("guide is not the end of the skill")
	}
	for _, m := range regexp.MustCompile("`nbcli ([a-z]+)").FindAllStringSubmatch(out, -1) {
		if m[1] != "help" && commandHelp[m[1]] == "" {
			t.Errorf("guide names unknown command %q", m[1])
		}
	}
}

func TestHelpFitsTerminal(t *testing.T) {
	texts := []string{overview}
	for _, text := range commandHelp {
		texts = append(texts, text)
	}
	for _, text := range texts {
		for line := range strings.Lines(text) {
			if n := utf8.RuneCountInString(strings.TrimRight(line, "\n")); n > 82 {
				t.Errorf("%d characters: %s", n, line)
			}
		}
	}
}

func TestHelpCoversEveryField(t *testing.T) {
	for cmd, values := range map[string][]any{
		"scan":    {usb.Port{}, classic.Device{}, ble.Device{}},
		"labels":  {loadedLabels{}, arrangement{}, sheet{}, cell{}, report{}},
		"status":  {printerStatus{}, b2pro.Label{}, b2pro.Roll{}},
		"config":  {config.Config{}},
		"preview": {previewFile{}},
		"print":   {b2pro.Result{}},
	} {
		_, output, _ := strings.Cut(commandHelp[cmd], "\nOutput")
		for _, v := range values {
			for _, f := range reflect.VisibleFields(reflect.TypeOf(v)) {
				name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				if name != "" && !regexp.MustCompile(`\b`+name+`\b`).MatchString(output) {
					t.Errorf("help %s does not explain %s", cmd, name)
				}
			}
		}
	}
}
