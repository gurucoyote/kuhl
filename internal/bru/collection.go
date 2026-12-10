package bru

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"crypto/rand"
)

// Collection is a directory Bruno would open: bruno.json, .bru files, folders,
// and environments.
type Collection struct {
	Root     string
	Name     string
	Requests []Request
	// Vars are the collection-level variables (collection.bru, block "vars").
	Vars map[string]string
	// Envs maps an environment name to its variables (environments/*.bru).
	Envs map[string]map[string]string
	// Headers are the collection-level headers from collection.bru; a request's
	// own header of the same name wins.
	Headers map[string]string
	// missing collects names that no scope defines; they stay in the text, as
	// Bruno does, and the runner reports them.
	missing map[string]bool
	// FolderVars maps a folder (relative, slashes) to its variables from
	// folder.bru. They sit between environment and request variables.
	FolderVars map[string]map[string]string
	// Env is the selected environment, empty when none.
	Env string
	// Extra holds variables set on the command line, highest precedence.
	Extra map[string]string
	// Runtime holds variables scripts set (bru.setVar), above Extra. Their
	// values often come from a server's response, so they are used as they
	// are: a {{...}} inside one is never expanded, or the server under test
	// could ask for {{process.env.SECRET}} in the next request.
	Runtime map[string]string
}

// Request is one .bru file in the collection.
type Request struct {
	// Path is relative to the collection root, with slashes.
	Path string
	// Folder is the directory, relative to the root; empty at the top.
	Folder string
	// Seq is meta.seq; requests without one come last, ordered by name.
	Seq  int
	Name string
	File File
}

// OpenCollection reads a collection directory.
func OpenCollection(dir string) (*Collection, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	c := &Collection{Root: abs, Vars: map[string]string{}, Envs: map[string]map[string]string{},
		FolderVars: map[string]map[string]string{}, Extra: map[string]string{}, Runtime: map[string]string{},
		Headers: map[string]string{}, missing: map[string]bool{}}

	if raw, err := os.ReadFile(filepath.Join(abs, "bruno.json")); err == nil {
		var meta struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &meta); err != nil {
			return nil, fmt.Errorf("%s: %v", filepath.Join(abs, "bruno.json"), err)
		}
		c.Name = meta.Name
	}
	if c.Name == "" {
		c.Name = filepath.Base(abs)
	}

	// collection.bru carries collection-level variables.
	if f, err := ParseFile(filepath.Join(abs, "collection.bru")); err == nil {
		for _, name := range []string{"vars", "vars:pre-request"} {
			if b, ok := f.Block(name); ok {
				for _, e := range b.Entries {
					c.Vars[e.Key] = e.Value
				}
			}
		}
		if h, ok := f.Block("headers"); ok {
			for _, e := range h.Entries {
				c.Headers[e.Key] = e.Value
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	if err := c.readEnvironments(); err != nil {
		return nil, err
	}
	if err := c.readRequests(); err != nil {
		return nil, err
	}
	return c, nil
}

// readEnvironments loads environments/*.bru and, for compatibility, *.bru files
// directly in an environment directory.
func (c *Collection) readEnvironments() error {
	dir := filepath.Join(c.Root, "environments")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".bru") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := ParseFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(e.Name(), ".bru")
		vars := map[string]string{}
		if b, ok := f.Block("vars"); ok {
			for _, en := range b.Entries {
				vars[en.Key] = en.Value
			}
		}
		if b, ok := f.Block("meta"); ok {
			if v, ok := b.Value("name"); ok && v != "" {
				name = v
			}
		}
		c.Envs[name] = vars
	}
	return nil
}

// readRequests walks the collection. folders are visited in name order, and the
// requests of a folder in meta.seq order; a missing seq sorts after every
// request that has one, and ties are broken by path so the order is stable.
func (c *Collection) readRequests() error {
	var reqs []Request
	err := filepath.WalkDir(c.Root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			base := filepath.Base(path)
			// node_modules and .git are not part of a collection; environments
			// hold variables, not requests.
			if path != c.Root && (base == "node_modules" || base == ".git" || base == "environments") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "folder.bru" {
			rel, err := filepath.Rel(c.Root, filepath.Dir(path))
			if err != nil {
				return err
			}
			if rel == "." {
				rel = ""
			}
			f, err := ParseFile(path)
			if err != nil {
				return err
			}
			vs := map[string]string{}
			for _, name := range []string{"vars", "vars:pre-request"} {
				if b, ok := f.Block(name); ok {
					for _, e := range b.Entries {
						vs[e.Key] = e.Value
					}
				}
			}
			c.FolderVars[filepath.ToSlash(rel)] = vs
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".bru") || d.Name() == "collection.bru" {
			return nil
		}
		rel, err := filepath.Rel(c.Root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		f, err := ParseFile(path)
		if err != nil {
			return err
		}
		r := Request{Path: rel, Folder: pathDir(rel), Name: strings.TrimSuffix(d.Name(), ".bru"), File: f}
		if meta, ok := f.Block("meta"); ok {
			if v, ok := meta.Value("name"); ok && v != "" {
				r.Name = v
			}
			if v, ok := meta.Value("seq"); ok {
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
					r.Seq = n
				}
			}
		}
		reqs = append(reqs, r)
		return nil
	})
	if err != nil {
		return err
	}
	sort.SliceStable(reqs, func(i, j int) bool {
		a, b := reqs[i], reqs[j]
		if a.Seq != b.Seq {
			// seq 0 means "absent" only when the file really had none; keep it
			// simple and treat 0 as absent.
			if a.Seq == 0 {
				return false
			}
			if b.Seq == 0 {
				return true
			}
			return a.Seq < b.Seq
		}
		return a.Path < b.Path
	})
	c.Requests = reqs
	return nil
}

func pathDir(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return ""
}

// SelectEnv makes an environment active; an unknown name is an error that lists
// what exists.
func (c *Collection) SelectEnv(name string) error {
	if name == "" {
		c.Env = ""
		return nil
	}
	if _, ok := c.Envs[name]; !ok {
		names := make([]string, 0, len(c.Envs))
		for n := range c.Envs {
			names = append(names, n)
		}
		sort.Strings(names)
		return fmt.Errorf("no environment %q in %s (have: %s)", name, c.Root, strings.Join(names, ", "))
	}
	c.Env = name
	return nil
}

var varPattern = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

// VarsFor returns the variables visible for one request following Bruno's
// precedence, weakest first: collection, environment, folder, request, and last
// the command line, which stands in for runtime variables.
// (docs.usebruno.com/variables/overview: Runtime > Request > Folder >
// Environment > Collection > Global.)
func (c *Collection) VarsFor(r Request) map[string]string {
	out := map[string]string{}
	for k, v := range c.Vars {
		out[k] = v
	}
	for k, v := range c.Envs[c.Env] {
		out[k] = v
	}
	for k, v := range c.FolderVars[r.Folder] {
		out[k] = v
	}
	for _, name := range []string{"vars", "vars:pre-request"} {
		if b, ok := r.File.Block(name); ok {
			for _, e := range b.Entries {
				out[e.Key] = e.Value
			}
		}
	}
	for k, v := range c.Extra {
		out[k] = v
	}
	for k, v := range c.Runtime {
		out[k] = v
	}
	return out
}

// Index finds a request by what a script would call it: the meta name, the file
// name with or without .bru, or the path inside the collection.
func (c *Collection) Index(name string) (int, bool) {
	name = strings.TrimSpace(name)
	for i, r := range c.Requests {
		base := filepath.Base(r.Path)
		if r.Name == name || base == name || strings.TrimSuffix(base, ".bru") == name || r.Path == name {
			return i, true
		}
	}
	return 0, false
}

// Undefined lists the names that interpolation could not define, sorted so a
// report reads the same on every run. They stay in the text, the way Bruno
// leaves them.
func (c *Collection) Undefined() []string {
	out := make([]string, 0, len(c.missing))
	for k := range c.missing {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Interpolate replaces {{name}} with its value. A name that no scope defines
// stays as written and is remembered in Undefined(); only a missing process
// environment variable is an error, because that silently changes the address.
// A variable may itself contain {{...}}, which is resolved, up to a small depth
// to stop a cycle.
func (c *Collection) Interpolate(where string, r Request, s string) (string, error) {
	vars := c.VarsFor(r)
	return interpolate(where, vars, c.Runtime, s, 0, c.missing)
}

func interpolate(where string, vars, literal map[string]string, s string, depth int, missing map[string]bool) (string, error) {
	if depth > 5 {
		return "", fmt.Errorf("%s: variable expansion does not settle (cycle?)", where)
	}
	var firstErr error
	out := varPattern.ReplaceAllStringFunc(s, func(m string) string {
		if firstErr != nil {
			return m
		}
		inner := strings.TrimSpace(m[2 : len(m)-2])
		val, err := resolve(where, vars, inner)
		if errors.Is(err, errUndefined) {
			// Left as written, and remembered so the runner can say which name
			// was not defined.
			if missing != nil {
				missing[inner] = true
			}
			return m
		}
		if err != nil {
			firstErr = err
			return m
		}
		if _, lit := literal[inner]; lit {
			return val
		}
		val, err = interpolate(where, vars, literal, val, depth+1, missing)
		if err != nil {
			firstErr = err
			return m
		}
		return val
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

// errUndefined marks a name that is simply not defined. Bruno leaves such a
// placeholder in the text instead of failing, and asserts.bru in Bruno's own
// collection relies on that: its body contains "{{foobar}}" as content.
var errUndefined = errors.New("undefined variable")

// resolve answers one name: a dynamic variable, a process environment variable
// or a plain collection variable.
func resolve(where string, vars map[string]string, name string) (string, error) {
	switch name {
	case "$timestamp":
		return strconv.FormatInt(time.Now().Unix(), 10), nil
	case "$guid":
		return newGUID(), nil
	case "$randomInt":
		return strconv.Itoa(randInt(1000)), nil
	}
	if strings.HasPrefix(name, "process.env.") {
		key := strings.TrimPrefix(name, "process.env.")
		val, ok := os.LookupEnv(key)
		if !ok {
			return "", fmt.Errorf("%s: {{process.env.%s}} is not set in the environment", where, key)
		}
		return val, nil
	}
	if strings.HasPrefix(name, "$processEnv ") {
		key := strings.TrimSpace(strings.TrimPrefix(name, "$processEnv "))
		val, ok := os.LookupEnv(key)
		if !ok {
			return "", fmt.Errorf("%s: {{$processEnv %s}} is not set in the environment", where, key)
		}
		return val, nil
	}
	if strings.HasPrefix(name, "$") {
		return "", fmt.Errorf("%s: unknown dynamic variable %q", where, name)
	}
	val, ok := vars[name]
	if !ok {
		return "", fmt.Errorf("%w: %s", errUndefined, name)
	}
	return val, nil
}

func randInt(n int) int {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	v := int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
	if v < 0 {
		v = -v
	}
	return v % n
}

// newGUID returns a version 4 UUID in the form Bruno scripts expect.
func newGUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
