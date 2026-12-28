package serving

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/opengfx1030/bernie/internal/cli"
	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/machine/rocm"
	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/bench/qualify"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
	"github.com/opengfx1030/bernie/internal/serving/runner"
	"github.com/opengfx1030/bernie/internal/support/hostroot"
)

func loadExportRecipe(pos []string, fromRun string) (*recipe.Recipe, *runner.Record, error) {
	if fromRun != "" {
		if len(pos) > 0 {
			return nil, nil, cli.Usagef("recipe export takes either <id> or --from-run, not both")
		}
		rec, err := runner.Get(fromRun)
		if err != nil {
			return nil, nil, err
		}
		return recipeFromRun(rec), rec, nil
	}
	if len(pos) != 1 {
		return nil, nil, cli.Usagef("recipe export needs exactly one recipe id (or --from-run NAME)")
	}
	r, err := recipe.Load().Resolve(pos[0])
	return r, nil, err
}

func recipeFromRun(rec *runner.Record) *recipe.Recipe {
	id := rec.Recipe
	if id == "" {
		id = rec.Name
	}
	r := &recipe.Recipe{
		ID: id,
		Spec: recipe.Spec{
			Schema: 2,
			Name:   rec.Name,
			Status: "experimental",
			Engine: rec.ServerEngine,
		},
	}
	if rec.Plan != nil {
		p := rec.Plan
		if r.Engine == "" {
			r.Engine = p.Engine
		}
		r.Model = recipe.Model{Source: p.Model, ServedName: p.ServedName}
		r.Entrypoint = p.Entrypoint
		r.Command = append([]string(nil), p.Command...)
		r.Requires.GPUs = len(p.GPUs)
		if r.Requires.GPUs == 0 {
			r.Requires.GPUs = 1
		}
		if scrubbed := recipe.ScrubEnv(p.Env); len(scrubbed) > 0 {
			r.Env = make(map[string]any, len(scrubbed))
			for k, v := range scrubbed {
				r.Env[k] = v
			}
		}
		if args := reconstructRunArgs(p); len(args) > 0 {
			r.Args = args
			if m, err := strconv.Atoi(fmt.Sprint(args["max-model-len"])); err == nil && m > 0 {
				r.Model.MaxSeqLen = m
			}
		}
		if p.Image != "" || rec.Image != "" {
			img := p.Image
			if img == "" {
				img = rec.Image
			}
			digest := p.ImageDigest
			if digest == "" {
				digest = rec.ImageDigest
			}
			r.Container = &recipe.Container{
				Image:            img,
				Digest:           digest,
				ShmSize:          p.ShmSize,
				DeviceAccess:     p.DeviceAccessRequest,
				TunableOpProfile: p.TunableOpProfile,
			}
		}
		if p.EngineCommit != "" {
			r.EnginePin = &recipe.EnginePin{Name: r.Engine, Commit: p.EngineCommit}
		}
	} else {
		r.Model = recipe.Model{Source: rec.Model}
		if rec.Image != "" {
			r.Container = &recipe.Container{Image: rec.Image, Digest: rec.ImageDigest}
		}
		r.Requires.GPUs = 1
	}
	if root := hostroot.Root(); root != "" {
		if gpus, err := gpu.List(root); err == nil && len(gpus) > 0 {
			var archs []string
			if rec.Plan != nil && len(rec.Plan.GPUs) > 0 {
				archs = gpu.Archs(gpus, rec.Plan.GPUs)
			} else if gpus[0].GFX != "" {
				archs = []string{gpus[0].GFX}
			}
			r.Requires.Arch = archs
		}
		if r.Engine != "hix2" {
			if inst := rocm.RuntimeInstall(root); inst.Version != "" {
				r.Requires.ROCmMin = inst.Version
			}
		}
	}
	return r
}

func reconstructRunArgs(p *recipe.Plan) map[string]any {
	args := map[string]any{}
	i := 0
	if len(p.Command) == 0 && len(p.Args) > 0 && !strings.HasPrefix(p.Args[0], "--") {
		i = 1
	}
	for i < len(p.Args) {
		tok := p.Args[i]
		i++
		if !strings.HasPrefix(tok, "--") {
			continue
		}
		flag := strings.TrimPrefix(tok, "--")
		var val any = true
		if k, v, hasEq := strings.Cut(flag, "="); hasEq {
			flag = k
			val = parseArgScalar(v)
		} else if i < len(p.Args) && !strings.HasPrefix(p.Args[i], "--") {
			val = parseArgScalar(p.Args[i])
			i++
		}
		if flag == "" || isSensitiveFlag(flag) {
			continue
		}
		args[flag] = val
	}
	if p.Host != "" {
		args["host"] = p.Host
	}
	if p.Port > 0 {
		args["port"] = p.Port
	}
	return args
}

func parseArgScalar(s string) any {
	if i, err := strconv.Atoi(s); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	if s == "true" {
		return true
	}
	if s == "false" {
		return false
	}
	return s
}

func isSensitiveFlag(flag string) bool {
	u := strings.ToUpper(strings.ReplaceAll(flag, "-", "_"))
	return recipe.IsSensitiveEnvKey(u) || strings.Contains(u, "API_KEY") || strings.Contains(u, "HF_TOKEN")
}

func receiptFromBench(br *bench.Result, rec *runner.Record) recipe.Receipt {
	mode := "bare"
	if rec != nil && rec.Mode == recipe.ModeContainer {
		mode = "docker"
	}
	env := &recipe.ReceiptEnvelope{}
	if rec != nil && rec.Plan != nil && len(rec.Plan.GPUs) > 0 {
		env.GPUs = len(rec.Plan.GPUs)
	}
	if root := hostroot.Root(); root != "" {
		if gpus, err := gpu.List(root); err == nil && len(gpus) > 0 {
			if rec != nil && rec.Plan != nil && len(rec.Plan.GPUs) > 0 {
				if archs := gpu.Archs(gpus, rec.Plan.GPUs); len(archs) == 1 {
					env.Arch = archs[0]
				}
				for _, g := range gpus {
					if g.HIPIndex == rec.Plan.GPUs[0] && g.PowerCapW > 0 {
						env.PowerCapW = g.PowerCapW
						env.GPU = g.Name
						break
					}
				}
			} else if gpus[0].PowerCapW > 0 {
				env.PowerCapW = gpus[0].PowerCapW
				env.Arch = gpus[0].GFX
				env.GPU = gpus[0].Name
			}
		}
	}
	rc := recipe.Receipt{
		Date:     br.Time.UTC().Format("2006-01-02"),
		Stage:    "partial",
		Mode:     mode,
		Envelope: env,
	}
	for _, c := range br.Cells {
		if c.Skipped != "" || c.Completed == 0 {
			continue
		}
		inLen := c.InputLen
		if inLen == 0 {
			inLen = br.Options.InputLen
		}
		if c.PrefillTokS > 0 {
			rc.ColdPrefill = append(rc.ColdPrefill, recipe.ColdPrefillPoint{
				Tier:      recipe.ContextTier(inLen),
				PromptTok: inLen,
				EffPFTokS: c.PrefillTokS,
				TTFTS:     c.TTFTP50 / 1000,
				DecTokS:   c.DecodeTokS,
			})
		}
		if c.Concurrency == 1 && rc.DecodeC1 == nil && c.DecodeTokS > 0 {
			rc.DecodeC1 = &recipe.DecodeC1Spec{
				Code512: &recipe.DecodeCell{
					DecTokS:  c.DecodeTokS,
					TTFTMS:   c.TTFTP50,
					ITLP50MS: c.ITLP50,
					ITLP95MS: c.ITLP95,
				},
			}
		}
		if c.Concurrency > 1 && c.OutputTokS > 0 {
			rc.Concurrent = append(rc.Concurrent, recipe.ConcurrentPoint{
				C:          c.Concurrency,
				PromptCtx:  inLen,
				AggTokS:    c.OutputTokS,
				PerReqTokS: c.DecodeTokS,
			})
		}
	}
	return rc
}

func applyQualifyReceipt(r *recipe.Recipe, q *qualify.Result) {
	r.Receipts = append(r.Receipts, q.Receipt)
	if q.Stage == "B" && q.Receipt.Stage == "B" && q.Pass && len(recipe.ValidateReceiptForStageB(q.Receipt, r.Model.MaxSeqLen)) == 0 {
		r.Status = "validated"
	} else if r.Status == "reference" && q.Pass {
		r.Status = "experimental"
	}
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
