package nodejs

// fs.glob: the pattern matcher Node ships since 22, built on the walk instead of
// filepath.Glob because a glob is more than a pattern per directory: ** crosses
// directories, {a,b} alternatives are expanded first, and [..]/[!..] classes are
// part of the segment language. The answers were taken from node itself
// (fs.globSync on 22.20 and 24.18): "**/*.js" lists top-level and nested files
// relative to cwd, "*" does not cross a directory, a pattern with a leading
// slash or cwd answers absolute paths.

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// globHit is one match: the path as the caller sees it plus what it is.
type globHit struct {
	path   string
	isDir  bool
	isLink bool
}

// globMatch expands braces, then walks the filesystem for every alternative.
func globMatch(pattern, cwd string, exclude func(string) bool) ([]globHit, error) {
	var hits []globHit
	seen := map[string]bool{}
	for _, alt := range expandBraces(pattern) {
		found, err := globWalk(alt, cwd)
		if err != nil {
			return nil, err
		}
		for _, h := range found {
			if exclude != nil && exclude(h.path) {
				continue
			}
			if seen[h.path] {
				continue
			}
			seen[h.path] = true
			hits = append(hits, h)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].path < hits[j].path })
	return hits, nil
}

// expandBraces turns "a{b,c}d" into "abd", "acd"; nested braces work because
// the first closing brace found at depth zero ends the current group.
func expandBraces(pattern string) []string {
	open := -1
	depth := 0
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '{':
			if depth == 0 {
				open = i
			}
			depth++
		case '}':
			if depth == 0 {
				continue
			}
			depth--
			if depth == 0 && open >= 0 {
				head, body, tail := pattern[:open], pattern[open+1:i], pattern[i+1:]
				var out []string
				for _, part := range splitTopLevel(body) {
					for _, rest := range expandBraces(tail) {
						out = append(out, head+part+rest)
					}
				}
				return out
			}
		}
	}
	if open >= 0 {
		// An unbalanced brace is literal text, as in node.
		return []string{pattern}
	}
	return []string{pattern}
}

// splitTopLevel splits a brace body on commas that are not inside braces.
func splitTopLevel(body string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, body[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, body[start:])
}

// globWalk matches one brace-free pattern against the tree.
func globWalk(pattern, cwd string) ([]globHit, error) {
	pattern = strings.ReplaceAll(pattern, "\\", "/")
	abs := strings.HasPrefix(pattern, "/")
	root := "/"
	// A Windows absolute pattern starts with the drive ("C:/..."), not a slash:
	// without this it would be joined onto cwd and match nothing.
	if len(pattern) >= 3 && pattern[1] == ':' && pattern[2] == '/' && isASCIILetter(pattern[0]) {
		abs = true
		root = pattern[:3]
		pattern = pattern[3:]
	} else if abs {
		pattern = strings.TrimPrefix(pattern, "/")
	}
	sep := string(filepath.Separator)
	display := pattern
	segs := strings.Split(pattern, "/")
	// Leading segments without a wildcard are the base; everything after is
	// matched while walking.
	base := cwd
	if abs {
		base = root
	}
	at := 0
	for at < len(segs)-1 && !hasMagic(segs[at]) {
		base = filepath.Join(base, segs[at])
		at++
	}
	rest := segs[at:]
	if len(rest) == 0 {
		return nil, nil
	}

	var hits []globHit
	// A bare "**" also answers with ".": it matches the directory it started in.
	if display == "**" || display == "./**" {
		hits = append(hits, globHit{path: ".", isDir: true})
	}
	var walk func(dir, shown string, rest []string) error
	walk = func(dir, shown string, rest []string) error {
		if len(rest) == 0 {
			return nil
		}
		seg := rest[0]
		last := len(rest) == 1
		if seg == "**" {
			// ** may match no directory at all ...
			if err := walk(dir, shown, rest[1:]); err != nil {
				return err
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil
			}
			for _, e := range entries {
				child := filepath.Join(dir, e.Name())
				childShown := e.Name()
				if shown != "" {
					childShown = shown + sep + e.Name()
				}
				// ... or one entry below, and then itself again: a bare ** reports
				// what is there, a ** with more segments only walks through
				// directories and lets the next segment decide.
				if last {
					hits = append(hits, globHit{path: childShown, isDir: e.IsDir(), isLink: e.Type()&os.ModeSymlink != 0})
				}
				if e.IsDir() {
					if err := walk(child, childShown, rest); err != nil {
						return err
					}
				}
			}
			return nil
		}
		re, err := segmentRegexp(seg)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if !re.MatchString(e.Name()) {
				continue
			}
			child := filepath.Join(dir, e.Name())
			childShown := e.Name()
			if shown != "" {
				childShown = shown + sep + e.Name()
			}
			if last {
				hits = append(hits, globHit{path: childShown, isDir: e.IsDir(), isLink: e.Type()&os.ModeSymlink != 0})
				continue
			}
			if e.IsDir() {
				if err := walk(child, childShown, rest[1:]); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(base, "", rest); err != nil {
		return nil, err
	}
	// An absolute pattern answers absolute paths, as node does.
	if abs {
		for i := range hits {
			hits[i].path = filepath.Join(base, hits[i].path)
		}
	}
	return hits, nil
}

func isASCIILetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func hasMagic(seg string) bool {
	return strings.ContainsAny(seg, "*?[{")
}

// segmentRegexp turns one path segment into a regular expression: * is anything
// inside the segment, ? one character, [..] a class, [!..] a negated class.
func segmentRegexp(seg string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		switch c {
		case '*':
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(seg[i:], ']')
			if end <= 1 {
				b.WriteString(`\[`)
				continue
			}
			class := seg[i+1 : i+end]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			class = strings.ReplaceAll(class, `\`, `\\`)
			b.WriteString("[" + class + "]")
			i += end
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}
