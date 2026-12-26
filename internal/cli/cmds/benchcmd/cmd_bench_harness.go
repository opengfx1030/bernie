package benchcmd

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/cli"
	"github.com/opengfx1030/bernie/internal/serving/bench/harness"
)

func benchToolsCommand() *cli.Command {
	cmd := &cli.Command{
		Name:    "tools",
		Summary: "List external benchmark harnesses (BetterBench, LIL Bench, SpecBench, BroodBench, QualityBench)",
	}
	cmd.Run = func(c *cli.Context, args []string) error {
		if _, err := cli.Parse(c.Flags(cmd), args); err != nil {
			return err
		}
		tools := app.HarnessTools(c.Ctx)
		return c.Emit(tools, func(w io.Writer) {
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tKIND\tSOURCE\tSTATUS\tBINARY / INSTALL")
			for _, t := range tools {
				status, where := "missing", t.InstallHint
				if t.Available {
					status, where = "ready", t.ResolvedBin
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Kind, t.Source, status, where)
			}
			tw.Flush()
		})
	}
	return cmd
}

func benchRunCommand() *cli.Command {
	cmd := &cli.Command{
		Name:    "run",
		Summary: "Launch an external benchmark harness and store the run",
		Usage:   "<tool> [--url U] [--model M] [--tag T] [--quick] [-- <extra-args>...]",
	}
	cmd.Run = func(c *cli.Context, args []string) error {
		fs := c.Flags(cmd)
		var o harness.RunOptions
		fs.StringVar(&o.URL, "url", "", "server base URL (default: the only run, else http://127.0.0.1:8000)")
		fs.StringVar(&o.Model, "model", "", "model id (default: first id of /v1/models)")
		fs.StringVar(&o.Tag, "tag", "", "free label stored with the run")
		fs.BoolVar(&o.Quick, "quick", false, "pass the tool's quick/smoke arguments")
		pos, err := cli.Parse(fs, args)
		if err != nil {
			return err
		}
		if len(pos) < 1 {
			return cli.Usagef("bench run needs a harness id (run: bernie bench tools)")
		}
		o.Tool = pos[0]
		o.ExtraArgs = pos[1:]
		if !c.JSON {
			o.OnLine = func(line string) { fmt.Fprintln(c.Err, line) }
		}
		rec, err := app.HarnessRun(c.Ctx, o)
		if rec == nil {
			return err
		}
		emitErr := c.Emit(rec, func(w io.Writer) { printHarnessRecord(w, rec) })
		if err != nil {
			return err
		}
		return emitErr
	}
	return cmd
}

func benchRunsCommand() *cli.Command {
	cmd := &cli.Command{
		Name:    "runs",
		Summary: "List, inspect or delete stored external benchmark runs",
	}
	cmd.Run = func(c *cli.Context, args []string) error {
		if _, err := cli.Parse(c.Flags(cmd), args); err != nil {
			return err
		}
		runs, err := app.HarnessRuns()
		if err != nil {
			return err
		}
		return c.Emit(runs, func(w io.Writer) {
			if len(runs) == 0 {
				fmt.Fprintln(w, "no stored harness runs")
				return
			}
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tTOOL\tMODEL\tSTATUS\tDURATION\tHEADLINE")
			for _, r := range runs {
				hl := ""
				if r.Summary != nil {
					hl = r.Summary.Headline
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%.1fs\t%s\n", r.ID, r.Tool, cli.OrDash(r.Model), r.Status, r.DurationS, cli.OrDash(hl))
			}
			tw.Flush()
		})
	}

	show := &cli.Command{Name: "show", Summary: "Show a stored harness run", Usage: "<id>"}
	show.Run = func(c *cli.Context, args []string) error {
		pos, err := cli.Parse(c.Flags(show), args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return cli.Usagef("bench runs show needs one run id")
		}
		rec, _, _, err := app.HarnessGet(pos[0], 0)
		if err != nil {
			return err
		}
		return c.Emit(rec, func(w io.Writer) { printHarnessRecord(w, rec) })
	}

	logs := &cli.Command{Name: "logs", Summary: "Show the output log of a stored harness run", Usage: "<id> [--tail N]"}
	logs.Run = func(c *cli.Context, args []string) error {
		fs := c.Flags(logs)
		tail := fs.Int("tail", 200, "last N lines (0 = all)")
		pos, err := cli.Parse(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return cli.Usagef("bench runs logs needs one run id")
		}
		rec, lines, trunc, err := app.HarnessGet(pos[0], *tail)
		if err != nil {
			return err
		}
		return c.Emit(map[string]any{"id": rec.ID, "lines": lines, "truncated": trunc}, func(w io.Writer) {
			for _, l := range lines {
				fmt.Fprintln(w, l)
			}
		})
	}

	del := &cli.Command{Name: "delete", Summary: "Delete a finished harness run", Usage: "<id>"}
	del.Run = func(c *cli.Context, args []string) error {
		pos, err := cli.Parse(c.Flags(del), args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return cli.Usagef("bench runs delete needs one run id")
		}
		id, err := app.HarnessDelete(pos[0])
		if err != nil {
			return err
		}
		return c.Emit(map[string]string{"deleted": id}, func(w io.Writer) {
			fmt.Fprintf(w, "deleted %s\n", id)
		})
	}

	cmd.Subs = []*cli.Command{show, logs, del}
	return cmd
}

func printHarnessRecord(w io.Writer, r *harness.RunRecord) {
	fmt.Fprintf(w, "run      %s\n", r.ID)
	fmt.Fprintf(w, "tool     %s (%s)\n", r.ToolName, r.Tool)
	fmt.Fprintf(w, "status   %s (%.1fs)\n", r.Status, r.DurationS)
	if r.Model != "" {
		fmt.Fprintf(w, "model    %s\n", r.Model)
	}
	if r.Error != "" {
		fmt.Fprintf(w, "error    %s\n", r.Error)
	}
	if r.Summary != nil && r.Summary.Headline != "" {
		fmt.Fprintf(w, "summary  %s\n", r.Summary.Headline)
	}
	if r.Summary != nil && len(r.Summary.Rows) > 0 {
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "GROUP\tDECODE\tAGG\tPREFILL\tTTFT_MS\tACCEPT%\tEXTRA")
		for _, row := range r.Summary.Rows {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				row.Group, fmtOpt(row.DecodeTokS, "%.1f"), fmtOpt(row.AggTokS, "%.1f"),
				fmtOpt(row.PrefillTPS, "%.0f"), fmtOpt(row.TTFTMS, "%.1f"), fmtOpt(row.AcceptPct, "%.1f"), row.Extra)
		}
		tw.Flush()
	}
}

func fmtOpt(p *float64, format string) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf(format, *p)
}
