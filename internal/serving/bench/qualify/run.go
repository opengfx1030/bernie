package qualify

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/machine/host"
	"github.com/opengfx1030/bernie/internal/machine/rocm"
	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
	"github.com/opengfx1030/bernie/internal/serving/vllm"
	"github.com/opengfx1030/bernie/internal/support/hostroot"
	"github.com/opengfx1030/bernie/internal/support/netx"
)

// Run executes the qualification workload suite against o.URL and returns a
// Result carrying the generated recipe.Receipt and gate outcomes.
func Run(ctx context.Context, o Options, progress io.Writer) (*Result, error) {
	if progress == nil {
		progress = io.Discard
	}
	if o.URL == "" {
		o.URL = bench.DefaultURL()
	}
	if o.MaxSeqLen <= 0 {
		o.MaxSeqLen = DefaultMaxSeqLen
	}
	if o.MaxSeqs <= 0 {
		o.MaxSeqs = DefaultMaxSeqs
	}
	if o.Mode == "" {
		o.Mode = "bare"
	}

	loopback := netx.Loopback(o.URL)
	if !loopback && !o.AllowRemote {
		return nil, fmt.Errorf("refusing non-loopback target %q without allow_remote", o.URL)
	}

	client := vllm.New(o.URL)
	o.URL = client.BaseURL()
	if err := client.Health(ctx); err != nil && !errors.Is(err, vllm.ErrUnsupported) {
		return nil, fmt.Errorf("server %s not ready: %w", o.URL, err)
	}
	if o.Model == "" {
		ids, err := client.Models(ctx)
		if err != nil {
			return nil, fmt.Errorf("list models: %w", err)
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("server %s serves no models", o.URL)
		}
		o.Model = ids[0]
	}

	root := hostroot.Root()
	kfdBefore, kfdBeforeOK := sampleKFD(root, o.ServerPID)
	gpus, _ := gpu.List(root)
	hostInfo, _ := host.Probe(ctx, root)
	env := buildEnvelope(o, gpus, gpu.Telemetry(root, gpus), hostInfo, rocm.Probe(ctx, root))

	var nonceBytes [4]byte
	_, _ = rand.Read(nonceBytes[:])
	nonce := binary.BigEndian.Uint32(nonceBytes[:])
	gen := promptGen{seed: o.Seed, nonce: nonce}
	var seq atomic.Int64
	nextSeq := func() int { return int(seq.Add(1)) }
	hc := &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment, MaxIdleConns: max(o.MaxSeqs, 4),
			MaxIdleConnsPerHost: max(o.MaxSeqs, 4), IdleConnTimeout: 90 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !o.AllowRemote && !netx.Loopback(req.URL.String()) {
				return fmt.Errorf("refusing redirect to non-loopback target %q", req.URL.String())
			}
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return nil
		},
	}
	defer hc.CloseIdleConnections()

	zeroNaNs := true
	coldPoints, cachedCold, needleAllPass, coldOK, err := runColdTiers(ctx, client, hc, o, gen, nextSeq, progress)
	if err != nil {
		return nil, err
	}
	zeroNaNs = zeroNaNs && coldOK

	decIn, decOut := 256, 512
	concIn, concOut := 4096, 256
	fgIn, fgOut, bgIn, mixLabel := 4096, 256, 16384, "1dec_4k+1cold_16k"
	if o.Quick {
		decOut, concIn, concOut = 64, 256, 64
		fgIn, fgOut, bgIn, mixLabel = 256, 64, 1024, "1dec_256+1cold_1024"
	}
	fmt.Fprintf(progress, "qualify: decode_c1 warmup + math512 + code512\n")
	warmGen := promptGen{seed: o.Seed + 997, nonce: nonce ^ 0x5a5a5a5a}
	warmWords, _ := calibrateWords(ctx, client, o.Model, decIn, false, progress, func(w int) string { return warmGen.build(0, w, "Warmup sequence:", "") })
	_ = streamCompletion(ctx, hc, o.URL, o.Model, reqSpec{prompt: warmGen.build(nextSeq(), warmWords, "Warmup sequence:", ""), maxTokens: min(32, decOut), ignoreEOS: true}, time.Now())
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mathCell, mathOK := runDecodeCell(ctx, client, hc, o.URL, o.Model, gen, nextSeq(), decIn, decOut, "Solve step by step:", progress)
	codeCell, codeOK := runDecodeCell(ctx, client, hc, o.URL, o.Model, gen, nextSeq(), decIn, decOut, "Write clean Go code:", progress)
	fmt.Fprintf(progress, "qualify: concurrent c=4 (%d in / %d out)\n", concIn, concOut)
	concPt, concOK := runConcurrent(ctx, client, hc, o.URL, o.Model, gen, nextSeq, 4, concIn, concOut, progress)
	fmt.Fprintf(progress, "qualify: mixed %s\n", mixLabel)
	mixed, mixOK := runMixed(ctx, client, hc, o.URL, o.Model, gen, nextSeq, mixLabel, fgIn, fgOut, bgIn, progress)
	zeroNaNs = zeroNaNs && mathOK && codeOK && concOK && mixOK

	// Post-window telemetry.
	kfdAfter, kfdAfterOK := sampleKFD(root, o.ServerPID)
	gates := &recipe.ReceiptGates{
		LoopbackOnly:     &loopback,
		CachedTokensCold: &cachedCold,
		ZeroNaNs:         &zeroNaNs,
		NeedleAllPass:    &needleAllPass,
	}
	if kfdBeforeOK && kfdAfterOK && kfdAfter >= kfdBefore {
		delta := int(kfdAfter - kfdBefore)
		gates.KFDEvictedMSDelta = &delta
	}
	if o.ServerPID > 0 {
		if zeroMaps, ok := gpu.ZeroROCmMaps(root, o.ServerPID); ok {
			gates.ZeroROCmMaps = &zeroMaps
		}
	}

	stage := "B"
	if o.Quick {
		stage = "partial"
	}
	now := time.Now().UTC()
	rc := recipe.Receipt{
		Date:          now.Format("2006-01-02"),
		Stage:         stage,
		HostGPU:       env.GPU,
		GPUs:          env.GPUs,
		Mode:          o.Mode,
		Engine:        "vllm",
		EngineCommit:  o.EngineCommit,
		ImageDigest:   o.ImageDigest,
		ROCm:          env.ROCm,
		PowerCapW:     env.PowerCapW,
		VRAMPerGPUGiB: env.ResidentVRAMGiBPerGPU,
		Envelope:      env,
		Gates:         gates,
		ColdPrefill:   coldPoints,
		DecodeC1:      &recipe.DecodeC1Spec{Math512: mathCell, Code512: codeCell},
		Concurrent:    []recipe.ConcurrentPoint{concPt},
		Mixed:         mixed,
	}

	var failures []string
	if stage == "B" {
		failures = recipe.ValidateReceiptForStageB(rc, o.MaxSeqLen)
	} else {
		failures = partialGateFailures(rc)
	}
	return &Result{
		ID:           newResultID(now, o.URL, o.Model, nonce),
		Time:         now,
		URL:          o.URL,
		Model:        o.Model,
		RecipeID:     o.RecipeID,
		RunName:      o.RunName,
		Stage:        stage,
		Pass:         len(failures) == 0,
		GateFailures: failures,
		Receipt:      rc,
	}, nil
}

func sampleKFD(root string, pid int) (int64, bool) {
	if pid > 0 {
		return gpu.KFDEvictedMSForPID(root, pid)
	}
	return gpu.KFDEvictedMS(root)
}

func runColdTiers(ctx context.Context, client *vllm.Client, hc *http.Client, o Options, gen promptGen, nextSeq func() int, progress io.Writer) ([]recipe.ColdPrefillPoint, int, bool, bool, error) {
	tiers := resolveTiers(o)
	points := make([]recipe.ColdPrefillPoint, 0, len(tiers))
	cachedCold, needleAll, allOK := 0, true, true
	for _, tier := range tiers {
		fmt.Fprintf(progress, "qualify: cold prefill %s (%d tok)\n", tier.Name, tier.PromptTokens)
		sNum := nextSeq()
		key := gen.passKey(sNum)
		words, err := calibrateWords(ctx, client, o.Model, tier.PromptTokens, true, progress, func(w int) string {
			return gen.build(0, w, "", key)
		})
		if err != nil {
			return nil, 0, false, false, err
		}
		sample := streamCompletion(ctx, hc, o.URL, o.Model, reqSpec{
			prompt: gen.build(sNum, words, "", key), maxTokens: 32, collect: true,
		}, time.Now())
		if err := ctx.Err(); err != nil {
			return nil, 0, false, false, err
		}
		pt := recipe.ColdPrefillPoint{Tier: tier.Name, PromptTok: tier.PromptTokens, Needle: "fail"}
		if sample.err != nil {
			needleAll, allOK = false, false
		} else {
			if sample.promptTokens > 0 {
				pt.PromptTok = sample.promptTokens
			}
			pt.CachedTokens = sample.cachedTokens
			cachedCold += sample.cachedTokens
			ttftS, decTokS, _ := sampleMetrics(sample)
			pt.TTFTS, pt.TTFTMS, pt.DecTokS = ttftS, ttftS*1000, decTokS
			if ttftS > 0 && pt.PromptTok > 0 {
				pt.EffPFTokS = float64(pt.PromptTok) / ttftS
			}
			if isDegenerateOrNaN(sample.reply) {
				allOK = false
			}
			if strings.Contains(sample.reply, key) {
				pt.Needle = "pass"
			} else {
				needleAll = false
			}
		}
		points = append(points, pt)
	}
	return points, cachedCold, needleAll, allOK, nil
}

func runDecodeCell(ctx context.Context, client *vllm.Client, hc *http.Client, baseURL, model string, gen promptGen, seq, inLen, outLen int, header string, progress io.Writer) (*recipe.DecodeCell, bool) {
	words, _ := calibrateWords(ctx, client, model, inLen, false, progress, func(w int) string {
		return gen.build(0, w, header, "")
	})
	s := streamCompletion(ctx, hc, baseURL, model, reqSpec{
		prompt: gen.build(seq, words, header, ""), maxTokens: outLen, ignoreEOS: true, collect: true,
	}, time.Now())
	if s.err != nil {
		return &recipe.DecodeCell{}, false
	}
	ttftS, decTokS, itl := sampleMetrics(s)
	sort.Float64s(itl)
	return &recipe.DecodeCell{
		DecTokS:  decTokS,
		TTFTMS:   ttftS * 1000,
		ITLP50MS: percentile(itl, 0.50),
		ITLP95MS: percentile(itl, 0.95),
		ITLP99MS: percentile(itl, 0.99),
		Samples:  1,
	}, !isDegenerateOrNaN(s.reply)
}

func runConcurrent(ctx context.Context, client *vllm.Client, hc *http.Client, baseURL, model string, gen promptGen, nextSeq func() int, c, inLen, outLen int, progress io.Writer) (recipe.ConcurrentPoint, bool) {
	words, _ := calibrateWords(ctx, client, model, inLen, false, progress, func(w int) string {
		return gen.build(0, w, "Analyze:", "")
	})
	samples := make([]reqSample, c)
	origin := time.Now()
	var wg sync.WaitGroup
	for i := range c {
		wg.Add(1)
		go func(idx, sn int) {
			defer wg.Done()
			samples[idx] = streamCompletion(ctx, hc, baseURL, model, reqSpec{
				prompt: gen.build(sn, words, "Analyze:", ""), maxTokens: outLen, ignoreEOS: true, collect: true,
			}, origin)
		}(i, nextSeq())
	}
	wg.Wait()
	wall := time.Since(origin)
	var totalComp int
	var perReq, allITL []float64
	ok := true
	for _, s := range samples {
		if s.err != nil || isDegenerateOrNaN(s.reply) {
			ok = false
			continue
		}
		_, dec, itl := sampleMetrics(s)
		totalComp += max(s.completionTokens, len(s.chunks))
		if dec > 0 {
			perReq = append(perReq, dec)
		}
		allITL = append(allITL, itl...)
	}
	sort.Float64s(allITL)
	pt := recipe.ConcurrentPoint{
		C: c, PromptCtx: inLen, OutputToks: outLen,
		PerReqTokS: meanFloat(perReq), ITLP50MS: percentile(allITL, 0.50), ITLP95MS: percentile(allITL, 0.95),
	}
	if len(allITL) > 0 {
		pt.ITLMaxMS = allITL[len(allITL)-1]
	}
	if wall > 0 {
		pt.AggTokS = float64(totalComp) / wall.Seconds()
	}
	return pt, ok
}

func runMixed(ctx context.Context, client *vllm.Client, hc *http.Client, baseURL, model string, gen promptGen, nextSeq func() int, label string, fgIn, fgOut, bgIn int, progress io.Writer) (*recipe.MixedGuard, bool) {
	fgWords, _ := calibrateWords(ctx, client, model, fgIn, false, progress, func(w int) string { return gen.build(0, w, "Foreground:", "") })
	bgWords, _ := calibrateWords(ctx, client, model, bgIn, false, progress, func(w int) string { return gen.build(0, w, "Background:", "") })
	origin := time.Now()
	var fgSample, bgSample reqSample
	var wg sync.WaitGroup
	wg.Add(2)
	go func(sn int) {
		defer wg.Done()
		fgSample = streamCompletion(ctx, hc, baseURL, model, reqSpec{prompt: gen.build(sn, fgWords, "Foreground:", ""), maxTokens: fgOut, ignoreEOS: true, collect: true}, origin)
	}(nextSeq())
	go func(sn int) {
		defer wg.Done()
		bgSample = streamCompletion(ctx, hc, baseURL, model, reqSpec{prompt: gen.build(sn, bgWords, "Background:", ""), maxTokens: 16, collect: true}, origin)
	}(nextSeq())
	wg.Wait()
	ok := fgSample.err == nil && bgSample.err == nil && !isDegenerateOrNaN(fgSample.reply) && !isDegenerateOrNaN(bgSample.reply)
	_, fgDec, _ := sampleMetrics(fgSample)
	bgTTFT, _, _ := sampleMetrics(bgSample)
	var bgPFRate float64
	if bgTTFT > 0 && bgSample.promptTokens > 0 {
		bgPFRate = float64(bgSample.promptTokens) / bgTTFT
	}
	fgTimes := make([]time.Duration, len(fgSample.chunks))
	for i, ch := range fgSample.chunks {
		fgTimes[i] = ch.abs
	}
	p50, p95, maxGap, s250, s500 := computeMixedStalls(fgTimes, bgSample.started, bgSample.first)
	pass := ok && s250 == 0
	return &recipe.MixedGuard{
		Workload: label, BGPFTokS: bgPFRate, DecTokS: fgDec,
		DuringPFITLP50MS: p50, DuringPFITLP95MS: p95,
		Stalls250ms: &s250, Stalls500MS: &s500, MaxGapMS: maxGap, Pass: &pass,
	}, ok
}
