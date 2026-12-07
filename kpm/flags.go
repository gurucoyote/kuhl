package kpm

// A tiny option parser: stdlib flag would print its own help before kpm can
// group the text, and the options here are few.

import (
	"fmt"
	"os"
	"strings"
)

type flags struct {
	cmd  string
	errw *os.File
	out  *os.File
	help bool // --help was given; the caller answers with exit code 0
	bad  bool // an option was not understood; the caller answers with exit code 2
}

func newFlags(cmd string, errw, out *os.File) *flags { return &flags{cmd: cmd, errw: errw, out: out} }

// parse reads the shared options and returns the positional arguments.
func (f *flags) parse(o *Options, args []string) []string {
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--dir" || a == "-C":
			if i+1 < len(args) {
				o.Dir = args[i+1]
				i++
			}
		case a == "--registry" || a == "-r":
			if i+1 < len(args) {
				o.Registry = args[i+1]
				i++
			}
		case a == "--store":
			if i+1 < len(args) {
				o.Store = args[i+1]
				i++
			}
		case a == "--help" || a == "-h":
			// A help text is an answer, not an exit: kpm is also a library,
			// and os.Exit here would end the host process.
			usage(f.out)
			f.help = true
			return rest
		case strings.HasPrefix(a, "--dir="):
			o.Dir = strings.TrimPrefix(a, "--dir=")
		case strings.HasPrefix(a, "--registry="):
			o.Registry = strings.TrimPrefix(a, "--registry=")
		case strings.HasPrefix(a, "--store="):
			o.Store = strings.TrimPrefix(a, "--store=")
		case strings.HasPrefix(a, "-"):
			// An option that is not understood is an error, not a warning: the
			// run would otherwise do something other than what was asked.
			fmt.Fprintf(f.errw, "kpm: unknown option %q for %s\n", a, f.cmd)
			f.bad = true
		default:
			rest = append(rest, a)
		}
	}
	return rest
}

// parseAdd is parse plus the one positional form add accepts.
func (f *flags) parseAdd(o *Options, args []string) []string {
	return f.parse(o, args)
}

// buildFlags is what kpm build needs on top of the shared options.
type buildFlags struct {
	Src       string
	Out       string
	Sourcemap bool
	ESMCompat bool
}

func (f *flags) parseBuild(o *Options, args []string) buildFlags {
	b := buildFlags{Src: "."}
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--src":
			if i+1 < len(args) {
				b.Src = args[i+1]
				i++
			}
		case a == "--out":
			if i+1 < len(args) {
				b.Out = args[i+1]
				i++
			}
		case a == "--sourcemap":
			b.Sourcemap = true
		case a == "--esm-compat":
			b.ESMCompat = true
		case strings.HasPrefix(a, "--src="):
			b.Src = strings.TrimPrefix(a, "--src=")
		case strings.HasPrefix(a, "--out="):
			b.Out = strings.TrimPrefix(a, "--out=")
		default:
			// Collect the rest and parse it in one piece: parse() reads the
			// value after --dir, which a one-element call could never see.
			rest = append(rest, a)
		}
	}
	if len(rest) > 0 {
		f.parse(o, rest)
	}
	return b
}

// transpileFlags is what kpm transpile needs: where from, where to, and which
// language level the runtime can parse.
// bundleFlags names one entry file and where the single output goes.
type bundleFlags struct {
	Entry  string
	Out    string
	Target string
	Minify bool
}

func (f *flags) parseBundle(o *Options, args []string) bundleFlags {
	var b bundleFlags
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--out":
			if i+1 < len(args) {
				b.Out = args[i+1]
				i++
			}
		case a == "--target":
			if i+1 < len(args) {
				b.Target = args[i+1]
				i++
			}
		case a == "--minify":
			b.Minify = true
		case strings.HasPrefix(a, "--out="):
			b.Out = strings.TrimPrefix(a, "--out=")
		case strings.HasPrefix(a, "--target="):
			b.Target = strings.TrimPrefix(a, "--target=")
		case strings.HasPrefix(a, "-"):
			// An unknown option is not something to guess about: --minify=true
			// silently ignored would produce a bundle nobody asked for.
			fmt.Fprintf(f.errw, "kpm: bundle: unknown option %s\n", a)
			f.bad = true
		default:
			if b.Entry == "" {
				b.Entry = a
			} else {
				rest = append(rest, a)
			}
		}
	}
	if len(rest) > 0 {
		fmt.Fprintf(f.errw, "kpm: bundle: takes one entry file, got extra arguments: %s\n", strings.Join(rest, " "))
		f.bad = true
	}
	return b
}

type transpileFlags struct {
	Src    string
	Out    string
	Target string
}

func (f *flags) parseTranspile(o *Options, args []string) transpileFlags {
	tf := transpileFlags{Src: "."}
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--src":
			if i+1 < len(args) {
				tf.Src = args[i+1]
				i++
			}
		case a == "--out":
			if i+1 < len(args) {
				tf.Out = args[i+1]
				i++
			}
		case a == "--target":
			if i+1 < len(args) {
				tf.Target = args[i+1]
				i++
			}
		case strings.HasPrefix(a, "--src="):
			tf.Src = strings.TrimPrefix(a, "--src=")
		case strings.HasPrefix(a, "--out="):
			tf.Out = strings.TrimPrefix(a, "--out=")
		case strings.HasPrefix(a, "--target="):
			tf.Target = strings.TrimPrefix(a, "--target=")
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) > 0 {
		f.parse(o, rest)
	}
	return tf
}
