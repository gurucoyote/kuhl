// Package bru reads Bruno's .bru files: a request description made of blocks.
//
// A block starts with a line "name {" or "name:part {" and ends at the first
// line that is only "}". Everything between is kept as it was written, because
// a body block holds JSON and must survive byte for byte. Two views are offered:
// the raw text and the dictionary view (key: value lines), which is what meta,
// headers, params and vars need.
package bru

import (
	"fmt"
	"os"
	"strings"
)

// Entry is one "key: value" line of a block. Line is 1-based, so an error can
// point at the file the way an editor does.
type Entry struct {
	Key   string
	Value string
	Line  int
}

// Block is one block of a .bru file.
type Block struct {
	// Name is the part before the colon: meta, get, headers, body, params,
	// script, tests, ...
	Name string
	// Part is the part after the colon: json in body:json, pre-request in
	// script:pre-request. Empty when the name has no colon.
	Part string
	// Line is the line the block opens on.
	Line int
	// Text is the content as written, without the opening and closing lines,
	// with "\n" between lines. Empty lines are kept.
	Text string
	// Entries are the "key: value" lines in order, without comments and
	// without disabled lines.
	Entries []Entry
	// Disabled are the "~key: value" lines, kept so a reader can report them.
	Disabled []Entry
}

// FullName is the name as it was written, with the colon part.
func (b Block) FullName() string {
	if b.Part == "" {
		return b.Name
	}
	return b.Name + ":" + b.Part
}

// Value returns the first entry with this key, case-insensitively, because
// header names and Bruno's keys are written both ways.
func (b Block) Value(key string) (string, bool) {
	for _, e := range b.Entries {
		if strings.EqualFold(e.Key, key) {
			return e.Value, true
		}
	}
	return "", false
}

// File is a parsed .bru file.
type File struct {
	Path   string
	Blocks []Block
}

// Block finds the first block whose name matches, with or without its colon
// part: Block("body") finds body:json, Block("body:json") needs the part.
func (f File) Block(name string) (Block, bool) {
	for _, b := range f.Blocks {
		if b.FullName() == name || (b.Part != "" && b.Name == name) {
			return b, true
		}
	}
	return Block{}, false
}

// Must is Block for the case where the block has to exist; it returns an error
// naming the file instead of panicking.
func (f File) Must(name string) (Block, error) {
	if b, ok := f.Block(name); ok {
		return b, nil
	}
	return Block{}, fmt.Errorf("%s: no %q block", f.Path, name)
}

// ParseFile reads and parses a .bru file.
func ParseFile(path string) (File, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	f, err := Parse(path, src)
	if err != nil {
		return File{}, err
	}
	return f, nil
}

// Parse parses the content of a .bru file. path is used in error messages only.
func Parse(path string, src []byte) (File, error) {
	text := strings.TrimPrefix(string(src), "\uFEFF")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")

	f := File{Path: path}
	var cur *Block
	var raw []string
	openLine := 0

	flush := func() {
		if cur == nil {
			return
		}
		cur.Text = strings.Join(raw, "\n")
		for i, line := range raw {
			e, disabled, ok := splitEntry(line)
			if !ok {
				continue
			}
			e.Line = openLine + 1 + i
			if disabled {
				cur.Disabled = append(cur.Disabled, e)
			} else {
				cur.Entries = append(cur.Entries, e)
			}
		}
		f.Blocks = append(f.Blocks, *cur)
		cur, raw = nil, nil
	}

	for i, line := range lines {
		n := i + 1
		trimmed := strings.TrimSpace(line)

		if cur != nil {
			// The block ends at a "}" that starts in the first column. An
			// indented "}" belongs to the content: a JSON body has many of
			// them, and treating those as the end is exactly the mistake this
			// test fixture is built to catch.
			if endsBlock(line) {
				flush()
				continue
			}
			raw = append(raw, line)
			continue
		}

		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			continue
		}

		name, part, ok := openBlock(trimmed)
		if !ok {
			if trimmed == "}" {
				return File{}, fmt.Errorf("%s:%d: closing brace without an open block", path, n)
			}
			return File{}, fmt.Errorf("%s:%d: expected \"name {\" or \"name:part {\", got %q", path, n, trimmed)
		}
		cur = &Block{Name: name, Part: part, Line: n}
		openLine = n
	}

	if cur != nil {
		return File{}, fmt.Errorf("%s:%d: block %q is not closed", path, openLine, cur.FullName())
	}
	return f, nil
}

// endsBlock reports whether the line closes the current block: a "}" with no
// indentation. Trailing blanks are tolerated, leading ones are not.
func endsBlock(line string) bool {
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
		return false
	}
	return strings.TrimRight(line, " \t") == "}"
}

// openBlock recognises "name {" and "name:part {", with any spacing before the
// brace.
func openBlock(line string) (name, part string, ok bool) {
	if !strings.HasSuffix(line, "{") {
		return "", "", false
	}
	head := strings.TrimSpace(strings.TrimSuffix(line, "{"))
	if head == "" {
		return "", "", false
	}
	// A block header has no spaces: "meta", "params:query". A line with a space
	// is a dictionary entry such as "body: json" inside a method block.
	if strings.ContainsAny(head, " \t") {
		return "", "", false
	}
	if i := strings.Index(head, ":"); i >= 0 {
		return head[:i], head[i+1:], true
	}
	return head, "", true
}

// splitEntry reads one "key: value" line. A leading "~" marks it disabled. A
// comment line is not an entry.
func splitEntry(line string) (Entry, bool, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
		return Entry{}, false, false
	}
	disabled := false
	if strings.HasPrefix(trimmed, "~") {
		disabled = true
		trimmed = strings.TrimSpace(trimmed[1:])
	}
	i := strings.Index(trimmed, ":")
	if i <= 0 {
		return Entry{}, false, false
	}
	return Entry{
		Key:   strings.TrimSpace(trimmed[:i]),
		Value: strings.TrimSpace(trimmed[i+1:]),
	}, disabled, true
}
