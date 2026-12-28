package app

import (
	"context"
	"io"
	"strconv"
	"strings"

	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/bench/qualify"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
	"github.com/opengfx1030/bernie/internal/serving/runner"
)

// BenchQualify runs the qualification suite against a server, compares the
// resulting receipt to the target recipe when known, and saves the result
// under <state>/bench/qualify. A second concurrent benchmark returns
// ErrBenchBusy.
func BenchQualify(ctx context.Context, o qualify.Options, progress io.Writer) (*qualify.Result, string, error) {
	if !benchMu.TryLock() {
		return nil, "", ErrBenchBusy
	}
	defer benchMu.Unlock()

	fillQualifyFromRunner(ctx, &o)

	res, err := qualify.Run(ctx, o, progress)
	if err != nil {
		return nil, "", err
	}
	if o.RecipeID != "" {
		if r, err := recipe.Load().Resolve(o.RecipeID); err == nil && r != nil {
			res.Regression = qualify.CompareToRecipe(res.Receipt, r)
		}
	}
	path, err := qualify.Save(res)
	if err != nil {
		return res, "", &SaveError{err}
	}
	return res, path, nil
}

// BenchQualifyList returns every saved qualification result, never null.
func BenchQualifyList() ([]qualify.Result, error) {
	rs, err := qualify.List()
	if rs == nil {
		rs = []qualify.Result{}
	}
	return rs, err
}

// BenchQualifyGet returns one saved qualification result by id.
func BenchQualifyGet(id string) (*qualify.Result, error) {
	return qualify.Get(id)
}

func fillQualifyFromRunner(ctx context.Context, o *qualify.Options) {
	var rec *runner.Record
	if o.RunName != "" {
		if r, err := runner.Get(o.RunName); err == nil {
			rec = r
		}
	} else if runs, err := runner.List(ctx); err == nil {
		var running []runner.Record
		for i := range runs {
			if runs[i].State == runner.StateRunning {
				running = append(running, runs[i].Record)
			}
		}
		want := strings.TrimRight(o.URL, "/")
		if want == "" && len(running) == 1 {
			rec = &running[0]
		} else {
			if want == "" {
				want = strings.TrimRight(bench.DefaultURL(), "/")
			}
			for i := range running {
				if strings.TrimRight(running[i].URL(), "/") == want {
					rec = &running[i]
					break
				}
			}
		}
	}
	if rec == nil {
		return
	}
	if o.RunName == "" {
		o.RunName = rec.Name
	}
	if o.URL == "" {
		o.URL = rec.URL()
	}
	if o.RecipeID == "" {
		o.RecipeID = rec.Recipe
	}
	if o.Mode == "" {
		if rec.Mode == recipe.ModeContainer {
			o.Mode = "docker"
		} else {
			o.Mode = "bare"
		}
	}
	if o.ImageDigest == "" {
		if rec.ImageDigest != "" {
			o.ImageDigest = rec.ImageDigest
		} else if rec.Plan != nil {
			o.ImageDigest = rec.Plan.ImageDigest
		}
	}
	if o.ServerPID == 0 && rec.PID > 0 {
		o.ServerPID = rec.PID
	}
	if rec.Plan != nil {
		if o.MaxSeqLen <= 0 {
			o.MaxSeqLen = planArgInt(rec.Plan.Args, "max-model-len")
		}
		if o.MaxSeqs <= 0 {
			o.MaxSeqs = planArgInt(rec.Plan.Args, "max-num-seqs")
		}
	}
}

func planArgInt(args []string, flag string) int {
	want := "--" + flag
	prefix := want + "="
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if strings.HasPrefix(tok, prefix) {
			if n, err := strconv.Atoi(strings.TrimPrefix(tok, prefix)); err == nil && n > 0 {
				return n
			}
		} else if tok == want && i+1 < len(args) {
			if n, err := strconv.Atoi(args[i+1]); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}
