package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/opengfx1030/bernie/internal/support/hostroot"
)

// splitJSON removes the global --json flag from args. Rule: scanning stops at
// "--" (everything after is positional and kept verbatim), and a --json that
// directly follows a flag-like token without "=" (-x, --name) is left alone.
// That token is either a boolean flag, so --json is still the global flag, or
// a value flag whose value is literally "--json"; only the command's own
// FlagSet knows which, and Context.Flags registers a boolean json flag there to
// settle it.
func splitJSON(args []string) (rest []string, jsonOut bool) {
	rest = make([]string, 0, len(args))
	for i, a := range args {
		if a == "--" {
			return append(rest, args[i:]...), jsonOut
		}
		if a == "--json" && !(i > 0 && strings.HasPrefix(args[i-1], "-") && args[i-1] != "--json" && !strings.Contains(args[i-1], "=")) {
			jsonOut = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, jsonOut
}

// takeValueFlag removes a leading global string flag (e.g. --venv, --root)
// from a group command.
func takeValueFlag(args []string, name string) (rest []string, val string, err error) {
	if len(args) == 0 {
		return args, "", nil
	}
	if args[0] == name {
		if len(args) < 2 || args[1] == "" {
			return nil, "", Usagef("%s needs a directory", name)
		}
		return args[2:], args[1], nil
	}
	if v, ok := strings.CutPrefix(args[0], name+"="); ok {
		if v == "" {
			return nil, "", Usagef("%s needs a directory", name)
		}
		return args[1:], v, nil
	}
	return args, "", nil
}

// takeVenv removes a leading global --venv flag from a group command.
func takeVenv(args []string) (rest []string, venv string, err error) {
	return takeValueFlag(args, "--venv")
}

// takeRoot removes a leading global --root flag from a group command.
func takeRoot(args []string) (rest []string, root string, err error) {
	return takeValueFlag(args, "--root")
}

// takeHost removes a leading global --host flag from a group command.
func takeHost(args []string) (rest []string, host bool, err error) {
	if len(args) == 0 {
		return args, false, nil
	}
	if args[0] == "--host" {
		return args[1:], true, nil
	}
	if v, ok := strings.CutPrefix(args[0], "--host="); ok {
		b, perr := strconv.ParseBool(v)
		if perr != nil {
			return nil, false, Usagef("--host must be true or false, not %q", v)
		}
		return args[1:], b, nil
	}
	return args, false, nil
}

// Flags returns a FlagSet for a leaf command with a consistent usage text. It
// also defines the boolean --json flag (see splitJSON). The FlagSet prints
// nothing itself: Parse returns the error, and Main prints a bad flag once on
// stderr or, for -h/--help, the usage on stdout.
func (c *Context) Flags(cmd *Command) *flag.FlagSet {
	fs := flag.NewFlagSet(c.Path, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Var(jsonFlag{c}, "json", "print one JSON document on stdout")
	fs.Var(venvFlag{c}, "venv", "host-mode venv directory")
	fs.Var(rootFlag{c}, "root", "root of the host tree to read (default /)")
	fs.Var(hostFlag{c}, "host", "let the dashboard listen on the network (default: loopback only)")
	fs.Usage = func() {
		w := fs.Output()
		if cmd.Summary != "" {
			fmt.Fprintf(w, "%s\n\n", cmd.Summary)
		}
		fmt.Fprintf(w, "usage: %s %s [--json]\n\nflags:\n", c.Path, cmd.Usage)
		fs.PrintDefaults()
	}
	return fs
}

// jsonFlag is the boolean --json flag of a command's FlagSet.
type jsonFlag struct{ c *Context }

func (jsonFlag) String() string   { return "" }
func (jsonFlag) IsBoolFlag() bool { return true }
func (j jsonFlag) Set(v string) error {
	b, err := strconv.ParseBool(v)
	if err != nil {
		return err
	}
	j.c.JSON = b
	if j.c.root != nil {
		j.c.root.JSON = b
	}
	return nil
}

// hostFlag is the global --host flag.
type hostFlag struct{ c *Context }

func (hostFlag) String() string   { return "" }
func (hostFlag) IsBoolFlag() bool { return true }
func (h hostFlag) Set(v string) error {
	b, err := strconv.ParseBool(v)
	if err != nil {
		return err
	}
	h.c.Host = b
	return nil
}

// venvFlag is the global --venv flag.
type venvFlag struct{ c *Context }

func (venvFlag) String() string   { return "" }
func (venvFlag) IsBoolFlag() bool { return false }
func (v venvFlag) Set(s string) error {
	if s == "" {
		return errors.New("venv path must not be empty")
	}
	v.c.Venv = s
	return nil
}

// rootFlag is the global --root flag: the root of the host tree bernie
// reads. It points bernie at a captured host snapshot.
type rootFlag struct{ c *Context }

func (rootFlag) String() string   { return "" }
func (rootFlag) IsBoolFlag() bool { return false }
func (r rootFlag) Set(s string) error {
	if s == "" {
		return errors.New("root path must not be empty")
	}
	r.c.Root = s
	hostroot.Set(s)
	return nil
}

// helpError is flag.ErrHelp from a command's FlagSet; Main prints its usage to
// stdout.
type helpError struct{ fs *flag.FlagSet }

func (*helpError) Error() string { return flag.ErrHelp.Error() }
func (*helpError) Unwrap() error { return flag.ErrHelp }

// Parse parses flags, allowing flags and positionals to interleave
// (`serve flashnext --set A=B` and `serve --set A=B flashnext` both work).
func Parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, &helpError{fs}
			}
			return nil, &ExitError{Code: ExitUsage, Err: err}
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		if args[0] == "--" {
			return append(pos, args[1:]...), nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// MultiFlag is a repeatable string flag (e.g. --set A=B --set C=D).
type MultiFlag []string

func (m *MultiFlag) String() string     { return strings.Join(*m, ",") }
func (m *MultiFlag) Set(v string) error { *m = append(*m, v); return nil }
