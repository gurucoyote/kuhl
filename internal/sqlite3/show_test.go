package sqlite3

import (
	"strings"
	"testing"
)

// .show is compared line for line against 3.50.2 (docs/measurements.md).

func TestShowModeLineForTableModes(t *testing.T) {
	out, _, _ := run(t, []string{":memory:"}, ".mode table\n.show\n")
	if !strings.Contains(out, "        mode: table --wrap 60 --wordwrap off --noquote\n") {
		t.Fatalf("out=%q", out)
	}
	// The command line flag leaves the wrap at 0 and the headers off.
	out, _, _ = run(t, []string{"-table", ":memory:", ".show"}, "")
	if !strings.Contains(out, "        mode: table --wrap 0 --wordwrap off --noquote\n") {
		t.Fatalf("out=%q", out)
	}
	if !strings.Contains(out, "     headers: off\n") {
		t.Fatalf("out=%q", out)
	}
}

// The reference reports tabs as the list mode with a tab separator.
func TestShowModeLineTabs(t *testing.T) {
	out, _, _ := run(t, []string{":memory:"}, ".mode tabs\n.show\n")
	if !strings.Contains(out, "        mode: list\n") {
		t.Fatalf("out=%q", out)
	}
	if !strings.Contains(out, "colseparator: \"\\t\"\n") {
		t.Fatalf("out=%q", out)
	}
}

// .mode column switches the headers on, and that survives a later mode.
func TestShowColumnSetsHeaders(t *testing.T) {
	out, _, _ := run(t, []string{":memory:"}, ".mode column\n.mode table\n.show\n")
	if !strings.Contains(out, "     headers: on\n") {
		t.Fatalf("out=%q", out)
	}
}

func TestShowAsciiSeparators(t *testing.T) {
	out, _, _ := run(t, []string{":memory:"}, ".mode ascii\n.show\n")
	if !strings.Contains(out, `colseparator: "\037"`+"\n") || !strings.Contains(out, `rowseparator: "\036"`+"\n") {
		t.Fatalf("out=%q", out)
	}
}

func TestShowWidthLineHasTrailingSpace(t *testing.T) {
	out, _, _ := run(t, []string{":memory:"}, ".width 5 7\n.show\n")
	if !strings.Contains(out, "       width: 5 7 \n") {
		t.Fatalf("out=%q", out)
	}
}

func TestQuoteCStringControlCharacters(t *testing.T) {
	cases := map[string]string{
		"":       `""`,
		"a\tb":   `"a\tb"`,
		"a\nb":   `"a\nb"`,
		"a\rb":   `"a\rb"`,
		"a\fb":   `"a\fb"`,
		"a\\b":   `"a\\b"`,
		`a"b`:    `"a\"b"`,
		"\x01":   `"\001"`,
		"\x7f":   `"\177"`,
		"a\x0bb": `"a\013b"`,
		"Ümlaut": `"Ümlaut"`,
	}
	for in, want := range cases {
		if got := quoteCString(in); got != want {
			t.Fatalf("quoteCString(%q)=%q want %q", in, got, want)
		}
	}
}
