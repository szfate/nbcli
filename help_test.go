package main

import (
	"flag"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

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
