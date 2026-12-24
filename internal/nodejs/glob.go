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
// exclude, when set, is asked about every hit and every directory above it:
// an excluded directory takes everything below it along, as in node.
func globMatch(pattern, cwd string, exclude func(globHit) bool) ([]globHit, error) {
	var hits []globHit
	seen := map[string]bool{}
	excluded := map[string]bool{}
	var isExcluded func(h globHit) bool
	isExcluded = func(h globHit) bool {
		if v, ok := excluded[h.path]; ok {
			return v
		}
		v := exclude(h)
		if parent := filepath.Dir(h.path); !v && parent != h.path && parent != "." {
			v = isExcluded(globHit{path: parent, isDir: true})
		}
		excluded[h.path] = v
		return v
	}
	for _, alt := range expandBraces(pattern) {
		found, err := globWalk(alt, cwd)
		if err != nil {
			return nil, err
		}
		for _, h := range found {
			if seen[h.path] || exclude != nil && isExcluded(h) {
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

// globWalk matches one brace-free pattern against the tree. Hits keep the
// literal leading segments of the pattern ("sub/*.txt" answers "sub/d.txt"),
// cleaned like path.join does.
func globWalk(pattern, cwd string) ([]globHit, error) {
	// node 22 reads a backslash as a separator on every platform, not as an escape.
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
	// A trailing slash asks for directories only.
	dirsOnly := strings.HasSuffix(pattern, "/")
	pattern = strings.TrimRight(pattern, "/")
	if pattern == "" {
		return nil, nil
	}
	sep := string(filepath.Separator)
	segs := strings.Split(pattern, "/")
	// Leading segments without a wildcard are the base; everything after is
	// matched while walking.
	base := cwd
	if abs {
		base = root
	}
	at := 0
	for at < len(segs)-1 && !hasMagic(segs[at]) {
		at++
	}
	prefix := filepath.Join(segs[:at]...)
	base = filepath.Join(base, prefix)
	if prefix == "." {
		prefix = ""
	}
	rest := segs[at:]

	var hits []globHit
	add := func(path string, isDir, isLink bool) {
		if isDir || !dirsOnly {
			hits = append(hits, globHit{path: path, isDir: isDir, isLink: isLink})
		}
	}
	join := func(shown, name string) string {
		if shown == "" {
			return name
		}
		return shown + sep + name
	}
	// afterGlobstar: node 22 lets neither ** nor the segment right after it
	// match a name that starts with a dot ("**/.d*" finds nothing).
	var walk func(dir, shown string, rest []string, afterGlobstar bool) error
	walk = func(dir, shown string, rest []string, afterGlobstar bool) error {
		if len(rest) == 0 {
			return nil
		}
		seg := rest[0]
		last := len(rest) == 1
		if seg == "**" {
			// ** may match no directory at all: at the end of the pattern that
			// answers the directory itself ("**" gives ".", "sub/**" gives "sub"),
			// otherwise the next segment is tried here ...
			if last {
				if shown == "" {
					add(".", true, false)
				} else {
					add(shown, true, false)
				}
			} else if err := walk(dir, shown, rest[1:], true); err != nil {
				return err
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil
			}
			// ... or one directory more, and then itself again.
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") {
					continue
				}
				childShown := join(shown, e.Name())
				if e.IsDir() {
					if err := walk(filepath.Join(dir, e.Name()), childShown, rest, false); err != nil {
						return err
					}
				} else if last {
					add(childShown, false, e.Type()&os.ModeSymlink != 0)
				}
			}
			return nil
		}
		re, err := segmentRegexp(seg)
		if err != nil {
			return err
		}
		// A dotfile needs the dot spelled out: "*" and "?" do not match it.
		hideDots := afterGlobstar || strings.HasPrefix(seg, "*") || strings.HasPrefix(seg, "?")
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if hideDots && strings.HasPrefix(e.Name(), ".") || !re.MatchString(e.Name()) {
				continue
			}
			childShown := join(shown, e.Name())
			if last {
				add(childShown, e.IsDir(), e.Type()&os.ModeSymlink != 0)
				continue
			}
			if e.IsDir() {
				if err := walk(filepath.Join(dir, e.Name()), childShown, rest[1:], false); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(base, prefix, rest, false); err != nil {
		return nil, err
	}
	// An absolute pattern answers absolute paths, as node does.
	if abs {
		for i := range hits {
			hits[i].path = filepath.Join(root, hits[i].path)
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
			// Copy the literal run whole: a byte at a time would split UTF-8.
			n := strings.IndexAny(seg[i:], "*?[")
			if n < 0 {
				n = len(seg) - i
			}
			b.WriteString(regexp.QuoteMeta(seg[i : i+n]))
			i += n - 1
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}
