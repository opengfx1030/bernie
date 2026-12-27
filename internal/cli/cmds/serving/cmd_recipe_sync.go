package serving

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/cli"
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
	fmt.Fprintf(w, "source:  %s\n", cli.OrDash(st.Source))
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
		Summary: "Export a resolved recipe as schema-1 YAML or an env bundle",
		Usage:   "<id> [--format yaml|env] [--out DIR]",
	}
	exportCmd.Run = func(c *cli.Context, args []string) error {
		fs := c.Flags(exportCmd)
		format := fs.String("format", "yaml", "export format: yaml or env")
		outDir := fs.String("out", "", "write exported files into DIR instead of stdout")
		pos, err := cli.Parse(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return cli.Usagef("recipe export needs exactly one recipe id")
		}
		fmtName := strings.ToLower(strings.TrimSpace(*format))
		if fmtName != "yaml" && fmtName != "env" {
			return cli.Usagef("export format must be yaml or env, not %q", *format)
		}
		r, err := recipe.Load().Resolve(pos[0])
		if err != nil {
			return err
		}
		var files []exportFile
		switch fmtName {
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
			if fmtName == "yaml" {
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

func writeExportFiles(outDir, id string, files []exportFile) error {
	if filepath.Base(id) != id || id == "." || id == ".." {
		return fmt.Errorf("recipe id %q is not a safe filename", id)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	for i := range files {
		p := filepath.Join(outDir, files[i].Name)
		if err := os.WriteFile(p, []byte(files[i].Content), 0o644); err != nil {
			return err
		}
		files[i].Path = p
	}
	return nil
}
