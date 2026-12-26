package benchcmd

import (
	"fmt"
	"io"
	"os"

	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/cli"
)

func benchImportCommand() *cli.Command {
	cmd := &cli.Command{
		Name:    "import",
		Summary: "Import a benchmark result JSON file into the local store",
		Usage:   "<file.json|->",
	}
	cmd.Run = func(c *cli.Context, args []string) error {
		pos, err := cli.Parse(c.Flags(cmd), args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return cli.Usagef("bench import needs one file path or - for stdin")
		}
		data, err := readInput(pos[0], 8<<20)
		if err != nil {
			return err
		}
		r, path, err := app.BenchImport(data)
		if err != nil {
			return err
		}
		return c.Emit(map[string]any{"id": r.ID, "path": path, "result": r}, func(w io.Writer) {
			fmt.Fprintf(w, "imported %s (%d cells) -> %s\n", r.ID, len(r.Cells), path)
		})
	}
	return cmd
}

func evalImportCommand() *cli.Command {
	cmd := &cli.Command{
		Name:    "import",
		Summary: "Import an eval result JSON file into the local store",
		Usage:   "<file.json|->",
	}
	cmd.Run = func(c *cli.Context, args []string) error {
		pos, err := cli.Parse(c.Flags(cmd), args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return cli.Usagef("bench eval import needs one file path or - for stdin")
		}
		data, err := readInput(pos[0], 16<<20)
		if err != nil {
			return err
		}
		r, path, err := app.EvalImport(data)
		if err != nil {
			return err
		}
		return c.Emit(map[string]any{"id": r.ID, "path": path, "result": r}, func(w io.Writer) {
			fmt.Fprintf(w, "imported %s (%d cases) -> %s\n", r.ID, len(r.Cases), path)
		})
	}
	return cmd
}

func readInput(src string, maxBytes int64) ([]byte, error) {
	if src == "-" {
		return io.ReadAll(io.LimitReader(os.Stdin, maxBytes))
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}
