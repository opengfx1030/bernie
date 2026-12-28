package benchcmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"gopkg.in/yaml.v3"

	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/cli"
	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/bench/qualify"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
)

func benchQualifyCommand() *cli.Command {
	cmd := &cli.Command{
		Name:    "qualify",
		Summary: "Run the recipe qualification suite and save the receipt",
		Usage:   "[--url U] [--model M] [--recipe ID] [--run NAME] [--mode bare|docker] [--engine-commit SHA] [--image-digest SHA256] [--kv-dtype D] [--speculator S] [--max-seq-len N] [--max-seqs N] [--tiers 64K,128K,200K,262K] [--quick] [--allow-remote] [--seed N] [--tag T] [--export-yaml]",
	}
	cmd.Run = func(c *cli.Context, args []string) error { return runQualify(c, cmd, args) }

	list := &cli.Command{Name: "list", Summary: "List saved qualification results"}
	list.Run = func(c *cli.Context, args []string) error {
		if _, err := cli.Parse(c.Flags(list), args); err != nil {
			return err
		}
		rs, err := app.BenchQualifyList()
		if err != nil {
			return err
		}
		return c.Emit(rs, func(w io.Writer) { printQualifyList(w, rs) })
	}

	show := &cli.Command{
		Name:    "show",
		Summary: "Show a saved qualification result",
		Usage:   "<id> [--export-yaml]",
	}
	show.Run = func(c *cli.Context, args []string) error {
		fs := c.Flags(show)
		exportYAML := fs.Bool("export-yaml", false, "print the receipt as recipe v2 YAML")
		pos, err := cli.Parse(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return cli.Usagef("bench qualify show needs exactly one result id")
		}
		res, err := app.BenchQualifyGet(pos[0])
		if err != nil {
			return err
		}
		return emitQualifyResult(c, res, *exportYAML)
	}

	cmd.Subs = []*cli.Command{list, show}
	return cmd
}

func runQualify(c *cli.Context, cmd *cli.Command, args []string) error {
	fs := c.Flags(cmd)
	var o qualify.Options
	var tiersRaw string
	var exportYAML bool
	fs.StringVar(&o.URL, "url", "", "server base URL")
	fs.StringVar(&o.Model, "model", "", "model name (default: first id of /v1/models)")
	fs.StringVar(&o.RecipeID, "recipe", "", "recipe id to compare and record")
	fs.StringVar(&o.RunName, "run", "", "recorded run name (auto-fills url, recipe, mode, image digest, pid)")
	fs.StringVar(&o.Mode, "mode", "", "runtime mode: bare or docker")
	fs.StringVar(&o.EngineCommit, "engine-commit", "", "engine git commit SHA")
	fs.StringVar(&o.ImageDigest, "image-digest", "", "container image SHA256 digest")
	fs.StringVar(&o.KVDtype, "kv-dtype", "", "KV cache dtype label")
	fs.StringVar(&o.Speculator, "speculator", "", "speculative decoding label")
	fs.IntVar(&o.MaxSeqLen, "max-seq-len", 0, "configured max sequence length")
	fs.IntVar(&o.MaxSeqs, "max-seqs", 0, "configured max concurrent sequences")
	fs.StringVar(&tiersRaw, "tiers", "", "comma-separated context tiers (e.g. 64K,128K,200K,262K)")
	fs.BoolVar(&o.Quick, "quick", false, "run the quick qualification subset")
	fs.BoolVar(&o.AllowRemote, "allow-remote", false, "allow non-loopback server URLs")
	fs.Int64Var(&o.Seed, "seed", 0, "prompt seed")
	fs.StringVar(&o.Tag, "tag", "", "free label stored with the result")
	fs.BoolVar(&exportYAML, "export-yaml", false, "print the receipt as recipe v2 YAML")
	pos, err := cli.Parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return cli.Usagef("unexpected argument %q (subcommands: list, show)", pos[0])
	}
	if o.Mode != "" && o.Mode != "bare" && o.Mode != "docker" {
		return cli.Usagef("--mode must be bare or docker, not %q", o.Mode)
	}
	if o.MaxSeqLen < 0 || o.MaxSeqs < 0 {
		return cli.Usagef("--max-seq-len and --max-seqs must not be negative")
	}
	if exportYAML && c.JSON {
		return cli.Usagef("--export-yaml and --json are two formats; pick one")
	}
	if tiersRaw != "" {
		tiers, err := parseQualifyTiers(tiersRaw)
		if err != nil {
			return cli.Usagef("--tiers: %v", err)
		}
		o.Tiers = tiers
	}

	res, path, err := app.BenchQualify(c.Ctx, o, c.Err)
	if err != nil {
		return err
	}
	c.Logf("qualify: saved %s", path)
	return emitQualifyResult(c, res, exportYAML)
}

func emitQualifyResult(c *cli.Context, res *qualify.Result, exportYAML bool) error {
	if exportYAML && c.JSON {
		return cli.Usagef("--export-yaml and --json are two formats; pick one")
	}
	var yamlBytes []byte
	if exportYAML {
		var err error
		yamlBytes, err = renderReceiptYAML(res.Receipt)
		if err != nil {
			return err
		}
	}
	return c.Emit(res, func(w io.Writer) {
		if exportYAML {
			_, _ = w.Write(yamlBytes)
			return
		}
		printQualifyResult(w, res)
	})
}

func parseQualifyTiers(raw string) ([]qualify.TierSpec, error) {
	var out []qualify.TierSpec
	for _, tok := range strings.Split(raw, ",") {
		t := strings.TrimSpace(tok)
		if t == "" {
			return nil, fmt.Errorf("empty tier token in %q", raw)
		}
		name := strings.ToUpper(t)
		var tokens int
		switch name {
		case "16K":
			tokens = 16384
		case "64K":
			tokens = 65536
		case "128K":
			tokens = 131072
		case "200K":
			tokens = 204800
		case "262K":
			tokens = 262144
		default:
			if strings.HasSuffix(name, "K") {
				n, err := strconv.Atoi(strings.TrimSuffix(name, "K"))
				if err != nil || n < 1 {
					return nil, fmt.Errorf("invalid tier %q", t)
				}
				tokens = n * 1024
			} else {
				n, err := strconv.Atoi(t)
				if err != nil || n < 1 {
					return nil, fmt.Errorf("invalid tier %q", t)
				}
				tokens = n
				name = recipe.ContextTier(tokens)
				if name == "" {
					if tokens%1024 == 0 {
						name = fmt.Sprintf("%dK", tokens/1024)
					} else {
						name = strconv.Itoa(tokens)
					}
				}
			}
		}
		out = append(out, qualify.TierSpec{Name: name, PromptTokens: tokens})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one tier is required")
	}
	return out, nil
}

func renderReceiptYAML(rc recipe.Receipt) ([]byte, error) {
	b, err := json.Marshal(struct {
		Receipts []recipe.Receipt `json:"receipts"`
	}{
		Receipts: []recipe.Receipt{rc},
	})
	if err != nil {
		return nil, err
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	return yaml.Marshal(doc)
}

func printQualifyList(w io.Writer, rs []qualify.Result) {
	if len(rs) == 0 {
		fmt.Fprintln(w, "no qualification results (run `bernie bench qualify`)")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tTIME\tSTAGE\tPASS\tMODEL\tRECIPE\tRUN")
	for _, r := range rs {
		pass := "no"
		if r.Pass {
			pass = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.ID, r.Time.Local().Format("2006-01-02 15:04"),
			cli.OrDash(r.Stage), pass, cli.OrDash(r.Model), cli.OrDash(r.RecipeID), cli.OrDash(r.RunName))
	}
	tw.Flush()
}

func printQualifyResult(w io.Writer, r *qualify.Result) {
	verdict := "FAIL"
	if r.Pass {
		verdict = "PASS"
	}
	fmt.Fprintf(w, "%s  stage %s  %s  %s\n", r.ID, cli.OrDash(r.Stage), verdict, r.Model)
	if r.URL != "" {
		fmt.Fprintf(w, "url: %s", r.URL)
		if r.RecipeID != "" {
			fmt.Fprintf(w, ", recipe %s", r.RecipeID)
		}
		if r.RunName != "" {
			fmt.Fprintf(w, ", run %s", r.RunName)
		}
		fmt.Fprintln(w)
	}
	if len(r.GateFailures) > 0 {
		fmt.Fprintln(w, "gate failures:")
		for _, f := range r.GateFailures {
			fmt.Fprintf(w, "  - %s\n", f)
		}
	}
	if len(r.Receipt.ColdPrefill) > 0 {
		fmt.Fprintln(w, "cold prefill:")
		for _, p := range r.Receipt.ColdPrefill {
			tok := p.PromptTok
			if tok == 0 {
				tok = p.PromptTokens
			}
			rate := p.EffPFTokS
			if rate == 0 {
				rate = p.TokS
			}
			fmt.Fprintf(w, "  %-5s %7d tok  %7.1f tok/s  ttft %.2f s", cli.OrDash(p.Tier), tok, rate, p.TTFTS)
			if p.Needle != "" {
				fmt.Fprintf(w, "  needle %s", p.Needle)
			}
			fmt.Fprintln(w)
		}
	}
	if r.Receipt.DecodeC1 != nil {
		printDecodeC1Line(w, "decode c=1 (math512)", r.Receipt.DecodeC1.Math512)
		printDecodeC1Line(w, "decode c=1 (code512)", r.Receipt.DecodeC1.Code512)
	}
	if len(r.Receipt.Concurrent) > 0 {
		fmt.Fprintln(w, "concurrent:")
		for _, c := range r.Receipt.Concurrent {
			lvl := c.C
			if lvl == 0 {
				lvl = c.Concurrency
			}
			fmt.Fprintf(w, "  c=%-3d  agg %.1f tok/s  per-req %.1f tok/s\n", lvl, c.AggTokS, c.PerReqTokS)
		}
	}
	printRegressionReport(w, r.Regression)
}

func printDecodeC1Line(w io.Writer, label string, d *recipe.DecodeCell) {
	if d == nil {
		return
	}
	rate := d.DecTokS
	if rate == 0 {
		rate = d.TokS
	}
	fmt.Fprintf(w, "%s: %.1f tok/s, ttft %.1f ms, itl p50 %.2f ms\n", label, rate, d.TTFTMS, d.ITLP50MS)
}

func printRegressionReport(w io.Writer, rep *qualify.RegressionReport) {
	if rep == nil || len(rep.Items) == 0 {
		return
	}
	parts := make([]string, 0, len(rep.Items))
	for _, it := range rep.Items {
		parts = append(parts, fmt.Sprintf("%s %.1f vs %.1f (%+.1f%%)", it.Metric, it.Actual, it.Expected, it.DeltaPct))
	}
	fmt.Fprintf(w, "vs recipe %s: %s (%s)\n", rep.RecipeID, rep.Status, strings.Join(parts, ", "))
}

func printBenchRegression(w io.Writer, r *bench.Result) {
	recipeID := r.Fingerprint["recipe"]
	if recipeID == "" {
		return
	}
	target, err := recipe.Load().Resolve(recipeID)
	if err != nil || target == nil {
		return
	}
	printRegressionReport(w, qualify.CompareBenchToRecipe(r, target))
}
