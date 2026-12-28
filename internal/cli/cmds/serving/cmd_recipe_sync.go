package serving

import (
	"fmt"
	"io"
	"strings"

	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/cli"
	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/bench/qualify"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
)

type exportFile struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

type exportResult struct {
	ID     string       `json:"id"`
	Format string       `json:"format"`
	Files  []exportFile `json:"files"`
}

func newRecipeSyncCmd() *cli.Command {
	syncCmd := &cli.Command{
		Name:    "sync",
		Summary: "Sync community recipes from opengfx1030/recipes or a local source",
		Usage:   "[--source URL|PATH]",
	}
	syncCmd.Run = func(c *cli.Context, args []string) error {
		fs := c.Flags(syncCmd)
		source := fs.String("source", "", "tarball URL, local .tar.gz file, or directory containing recipes/")
		if _, err := cli.Parse(fs, args); err != nil {
			return err
		}
		st, err := app.RecipeSync(c.Ctx, *source)
		if err != nil {
			return err
		}
		return c.Emit(st, func(w io.Writer) { printRecipeSync(w, st) })
	}
	return syncCmd
}

func printRecipeSync(w io.Writer, st recipe.SyncStatus) {
	engines := "-"
	if len(st.Engines) > 0 {
		engines = strings.Join(st.Engines, ", ")
	}
	sha := "-"
	if len(st.SHA256) > 12 {
		sha = st.SHA256[:12]
	} else if st.SHA256 != "" {
		sha = st.SHA256
	}
	note := ""
	if st.NotModified {
		note = " (up to date)"
	}
	fmt.Fprintf(w, "source:  %s%s\n", cli.OrDash(st.Source), note)
	fmt.Fprintf(w, "recipes: %d\n", st.RecipeCount)
	fmt.Fprintf(w, "engines: %s\n", engines)
	fmt.Fprintf(w, "sha256:  %s\n", sha)
	if st.SyncedAt != "" {
		fmt.Fprintf(w, "synced:  %s\n", st.SyncedAt)
	}
	if len(st.Errors) > 0 {
		fmt.Fprintln(w, "errors:")
		for _, e := range st.Errors {
			fmt.Fprintf(w, "  %s\n", e)
		}
	}
}

func newRecipeExportCmd() *cli.Command {
	exportCmd := &cli.Command{
		Name:    "export",
		Summary: "Export a resolved recipe as schema-2 YAML, schema-1 YAML, or an env bundle",
		Usage:   "[<id>] [--from-run NAME] [--bench ID] [--qualify ID] [--format v2|yaml|env] [--out DIR]",
	}
	exportCmd.Run = func(c *cli.Context, args []string) error {
		fs := c.Flags(exportCmd)
		format := fs.String("format", "yaml", "export format: v2, yaml or env")
		fromRun := fs.String("from-run", "", "build recipe from a recorded run (env vars are scrubbed)")
		benchID := fs.String("bench", "", "attach a partial receipt from a saved benchmark id")
		qualifyID := fs.String("qualify", "", "attach a receipt from a saved qualification result id")
		outDir := fs.String("out", "", "write exported files into DIR instead of stdout")
		pos, err := cli.Parse(fs, args)
		if err != nil {
			return err
		}
		fmtName := strings.ToLower(strings.TrimSpace(*format))
		if fmtName != "yaml" && fmtName != "v2" && fmtName != "env" {
			return cli.Usagef("export format must be v2, yaml or env, not %q", *format)
		}
		r, rec, err := loadExportRecipe(pos, *fromRun)
		if err != nil {
			return err
		}
		if *benchID != "" {
			br, err := bench.Get(*benchID)
			if err != nil {
				return err
			}
			r.Receipts = append(r.Receipts, receiptFromBench(br, rec))
		}
		if *qualifyID != "" {
			if fmtName != "v2" {
				c.Logf("warning: --qualify receipts are only emitted with --format v2 (format %q omits receipts)", fmtName)
			}
			qr, err := qualify.Get(*qualifyID)
			if err != nil {
				return err
			}
			applyQualifyReceipt(r, qr)
		}
		var files []exportFile
		switch fmtName {
		case "v2":
			b, err := recipe.ExportV2YAML(r)
			if err != nil {
				return err
			}
			files = []exportFile{{Name: r.ID + ".recipe.yaml", Content: string(b)}}
		case "yaml":
			b, err := recipe.ExportYAML(r)
			if err != nil {
				return err
			}
			files = []exportFile{{Name: r.ID + ".yaml", Content: string(b)}}
		case "env":
			envText, sideExt, sideText := recipe.ExportEnvBundle(r)
			files = []exportFile{
				{Name: r.ID + ".env", Content: envText},
				{Name: r.ID + sideExt, Content: sideText},
			}
		}
		if *outDir != "" {
			if err := writeExportFiles(*outDir, r.ID, files); err != nil {
				return err
			}
		}
		res := exportResult{ID: r.ID, Format: fmtName, Files: files}
		return c.Emit(res, func(w io.Writer) {
			if *outDir != "" {
				for _, f := range files {
					fmt.Fprintf(w, "wrote %s\n", f.Path)
				}
				return
			}
			if fmtName == "yaml" || fmtName == "v2" {
				_, _ = io.WriteString(w, files[0].Content)
				return
			}
			for i, f := range files {
				if i > 0 {
					fmt.Fprintln(w)
				}
				fmt.Fprintf(w, "# %s\n%s", f.Name, f.Content)
				if f.Content != "" && !strings.HasSuffix(f.Content, "\n") {
					fmt.Fprintln(w)
				}
			}
		})
	}
	return exportCmd
}
