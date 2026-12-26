// Package cli is the command router. Each feature registers one top-level
// command from its own cmd_<name>.go file via Register in an init function,
// so features never edit a shared file.
//
// Output contract (agents and scripts rely on it):
//   - `--json` anywhere on the command line switches every command to a single
//     JSON document on stdout; human text otherwise.
//   - Diagnostics and progress go to stderr, never stdout. The exception is
//     explicit help (`--help`, `-h`, `help`): it is the requested output, so it
//     goes to stdout and exits 0. Usage errors print their message once on
//     stderr (as `bernie: ...`).
//   - Exit codes: 0 ok, 1 runtime failure, 2 usage error, 3 checks failed.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"syscall"

	"github.com/opengfx1030/bernie/internal/support/hostroot"
)

// Exit codes.
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 2
	ExitChecks  = 3
)

// Command is one top-level or nested subcommand.
type Command struct {
	Name    string
	Summary string
	// Usage is the argument synopsis shown after the command path, e.g.
	// "<recipe> [--set KEY=VALUE]...".
	Usage string
	// Run executes the command. Nil when the command only groups Subs.
	Run  func(c *Context, args []string) error
	Subs []*Command
}

// Context carries per-invocation state into commands.
type Context struct {
	Ctx  context.Context
	Out  io.Writer
	Err  io.Writer
	JSON bool
	// Venv is the global --venv value. It may be set before or after the
	// command.
	Venv string
	// Root is the global --root value: the root of the host tree bernie
	// reads. Empty means the real host ("/").
	Root string
	// Host is the global --host value: true when the operator asks for the
	// dashboard to listen on the network instead of the loopback address.
	// It is an explicit opt-in: the default stays closed.
	Host bool
	// Path is the command path, e.g. "bernie recipe show".
	Path string
	// root is the Context Main created; a --json parsed by a command's own
	// FlagSet (see splitJSON) is mirrored there so the error envelope matches.
	root *Context
}

// ExitError carries a specific exit code out of a command.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

// Usagef reports a usage error (exit 2).
func Usagef(format string, a ...any) error {
	return &ExitError{Code: ExitUsage, Err: fmt.Errorf(format, a...)}
}

// ChecksFailed reports failed checks (exit 3) after the report was printed.
func ChecksFailed(format string, a ...any) error {
	return &ExitError{Code: ExitChecks, Err: fmt.Errorf(format, a...)}
}

var registry = map[string]*Command{}

// Register adds a top-level command. Call from init().
func Register(c *Command) {
	if _, dup := registry[c.Name]; dup {
		panic("cli: duplicate command " + c.Name)
	}
	registry[c.Name] = c
}

// Main runs the CLI and returns the process exit code.
func Main(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := &Command{Name: "bernie", Subs: topLevel()}
	rest, jsonOut := splitJSON(args)
	if len(rest) == 0 || (len(rest) == 1 && rest[0] == "--host") {
		return defaultRun(ctx, os.Stdout, os.Stderr, root, jsonOut, rest)
	}
	return run(ctx, os.Stdout, os.Stderr, root, args)
}

// defaultCommands is what the binary runs with no command: the host in one
// screen, then the dashboard. Tests may override it.
var defaultCommands = []string{"status", "dash"}

// defaultRun is what the binary does when it is run with no command: the
// product surface. It shows the host in one screen and opens the dashboard
// (spec §3.2). With --json it prints the status document and stops: an
// agent reads data, it does not get a blocking server.
//
// extra holds the global flags the operator gave (e.g. --host). They go to
// the dashboard command, which is the one that binds an address.
func defaultRun(ctx context.Context, out, errw io.Writer, root *Command, jsonOut bool, extra []string) int {
	if jsonOut {
		return run(ctx, out, errw, root, []string{"status", "--json"})
	}
	for _, name := range defaultCommands {
		if registry[name] == nil {
			continue
		}
		args := []string{name}
		if name == "dash" {
			args = append(args, extra...)
		}
		// The host in one screen. Its exit code reports findings, not a
		// failure of the launch: a host that needs setup is the normal
		// case. The dashboard below absorbs the rest of the run.
		run(ctx, out, errw, root, args)
	}
	return ExitOK
}

func run(ctx context.Context, out, errw io.Writer, root *Command, args []string) int {
	rest, jsonOut := splitJSON(args)
	c := &Context{Ctx: ctx, Out: out, Err: errw, JSON: jsonOut, Path: "bernie"}
	c.root = c
	err := dispatch(c, root, rest)
	if err == nil {
		return ExitOK
	}
	var he *helpError
	switch {
	case errors.As(err, &he):
		he.fs.SetOutput(out)
		he.fs.Usage()
		return ExitOK
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	}
	code := ExitFailure
	var ee *ExitError
	if errors.As(err, &ee) {
		code = ee.Code
	}
	switch {
	case err.Error() == "":
		// The command already explained itself.
	case c.JSON && code != ExitChecks:
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(map[string]any{"error": err.Error(), "exit_code": code})
	default:
		fmt.Fprintf(errw, "bernie: %v\n", err)
	}
	return code
}

func topLevel() []*Command {
	out := make([]*Command, 0, len(registry))
	for _, c := range registry {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func dispatch(c *Context, cmd *Command, args []string) error {
	if len(cmd.Subs) > 0 {
		rest, host, err := takeHost(args)
		if err != nil {
			return err
		}
		if host {
			c.Host = true
			args = rest
		}
		rest, venv, err := takeVenv(args)
		if err != nil {
			return err
		}
		if venv != "" {
			c.Venv = venv
			args = rest
		}
		rest, root, err := takeRoot(args)
		if err != nil {
			return err
		}
		if root != "" {
			c.Root = root
			hostroot.Set(root)
			args = rest
		}
		if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
			if cmd.Run != nil && (len(args) == 0 || args[0] != "help") {
				return cmd.Run(c, args)
			}
			if len(args) == 0 {
				printHelp(c.Err, c.Path, cmd)
				return Usagef("missing subcommand")
			}
			printHelp(c.Out, c.Path, cmd)
			return flag.ErrHelp
		}
		for _, s := range cmd.Subs {
			if s.Name == args[0] {
				sub := *c
				sub.Path = c.Path + " " + s.Name
				return dispatch(&sub, s, args[1:])
			}
		}
		if cmd.Run == nil {
			printHelp(c.Err, c.Path, cmd)
			return Usagef("unknown command %q", args[0])
		}
	}
	if cmd.Run == nil {
		printHelp(c.Err, c.Path, cmd)
		return Usagef("missing subcommand")
	}
	return cmd.Run(c, args)
}

func printHelp(w io.Writer, path string, cmd *Command) {
	if cmd.Summary != "" {
		fmt.Fprintf(w, "%s\n\n", cmd.Summary)
	}
	fmt.Fprintf(w, "usage: %s <command> [args] [--json]\n\ncommands:\n", path)
	for _, s := range cmd.Subs {
		fmt.Fprintf(w, "  %-12s %s\n", s.Name, s.Summary)
	}
}

// Emit writes v as JSON when --json is set, otherwise calls human.
func (c *Context) Emit(v any, human func(w io.Writer)) error {
	if c.JSON {
		enc := json.NewEncoder(c.Out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	human(c.Out)
	return nil
}

// Logf writes a progress/diagnostic line to stderr.
func (c *Context) Logf(format string, a ...any) {
	fmt.Fprintf(c.Err, format+"\n", a...)
}

// OrDash renders an empty string as "-" in human tables.
func OrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
