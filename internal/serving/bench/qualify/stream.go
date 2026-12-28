package qualify

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/opengfx1030/bernie/internal/serving/vllm"
)

const (
	requestTimeout       = 30 * time.Minute
	passKeySpace         = 999983
	saltOverheadEstimate = 16
	recallOverhead       = 32
	recallQuestion       = " Question: what is the pass key mentioned above? Answer with the pass key only."
)

// All filler words are <= 7 bytes so tokenizers (including vllmtest) map them
// close to 1 token per word.
var fillerWords = strings.Fields(
	"alpha amber anchor angle apple arch arrow aspen atlas badge basin beacon bench birch blade block " +
		"bloom board boulder branch brick bridge brook cable canyon cedar chalk chart chord cliff cloud clover " +
		"cobalt comet copper coral crane creek crest crown delta depot drift eagle ember field flint flora " +
		"forest forge frost gable garden glade globe grain graph grove harbor hazel hedge heron ivory jewel " +
		"lantern larch ledge lemon linen lodge maple marsh meadow metal mist moss north notch oak orbit",
)

var nanMarkerRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:nan|-?inf)(?:$|[^a-z0-9_])`)

type streamChunk struct {
	Choices []struct {
		Text string `json:"text"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error json.RawMessage `json:"error"`
}

type chunkTiming struct {
	at  time.Duration // elapsed since request send
	abs time.Duration // elapsed since shared window origin
	cum int           // cumulative completion tokens, -1 if unavailable
}

type reqSample struct {
	chunks           []chunkTiming
	promptTokens     int
	completionTokens int
	cachedTokens     int
	started, first   time.Duration
	reply            string
	err              error
}

type reqSpec struct {
	prompt    string
	maxTokens int
	ignoreEOS bool
	collect   bool
}

type promptGen struct {
	seed  int64
	nonce uint32
}

func (g promptGen) salt(seq int) string { return fmt.Sprintf("[%010d.%06d]", g.nonce, seq) }

func (g promptGen) passKey(seq int) string {
	step := max(int64(g.nonce%passKeySpace), 1)
	base := int64(g.nonce/1_000_000) % passKeySpace
	return fmt.Sprintf("%06d", (base+int64(seq)*step)%passKeySpace)
}

func (g promptGen) build(seq, words int, header, key string) string {
	r := rand.New(rand.NewPCG(uint64(g.seed), uint64(seq)))
	var b strings.Builder
	b.Grow(64 + words*7)
	b.WriteString(g.salt(seq))
	if header != "" {
		b.WriteByte(' ')
		b.WriteString(header)
	}
	mid := words / 2
	if words < 4 {
		mid = words
	}
	for i := range words {
		if key != "" && i == mid {
			b.WriteString(" The pass key is ")
			b.WriteString(key)
			b.WriteString(". Remember it.")
		}
		b.WriteByte(' ')
		b.WriteString(fillerWords[r.IntN(len(fillerWords))])
	}
	if key != "" {
		b.WriteString(recallQuestion)
	}
	return b.String()
}

func calibrateWords(ctx context.Context, client *vllm.Client, model string, target int, hasKey bool, progress io.Writer, build func(words int) string) (int, error) {
	overhead := saltOverheadEstimate
	if hasKey {
		overhead += recallOverhead
	}
	if target <= 1 {
		return 1, nil
	}
	fallback := func(err error) (int, error) {
		est := max(1, target-overhead)
		if progress != nil {
			if errors.Is(err, vllm.ErrUnsupported) {
				fmt.Fprintf(progress, "qualify: /tokenize unsupported for %d tok, estimating %d words\n", target, est)
			} else {
				fmt.Fprintf(progress, "qualify: /tokenize failed for %d tok (%v), estimating %d words\n", target, err, est)
			}
		}
		return est, nil
	}
	n, err := client.Tokenize(ctx, model, build(target))
	if err != nil {
		return fallback(err)
	}
	lo, hi := 0, target
	if n <= target {
		lo, hi = target, 2*target
		for hi <= 8*target+64 {
			m, err := client.Tokenize(ctx, model, build(hi))
			if err != nil {
				return fallback(err)
			}
			if m > target {
				break
			}
			lo, hi = hi, hi*2
		}
	}
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		m, err := client.Tokenize(ctx, model, build(mid))
		if err != nil {
			break
		}
		if m <= target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return max(1, lo), nil
}

func streamCompletion(ctx context.Context, hc *http.Client, baseURL, model string, spec reqSpec, origin time.Time) reqSample {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	body, _ := json.Marshal(map[string]any{
		"model": model, "prompt": spec.prompt, "max_tokens": spec.maxTokens,
		"temperature": 0, "ignore_eos": spec.ignoreEOS, "stream": true,
		"stream_options": map[string]bool{"include_usage": true, "continuous_usage_stats": true},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/completions", bytes.NewReader(body))
	if err != nil {
		return reqSample{err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	start := time.Now()
	started := start.Sub(origin)
	resp, err := hc.Do(req)
	if err != nil {
		return reqSample{err: err, started: started}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return reqSample{err: fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b))), started: started}
	}
	s := readSSEStream(resp.Body, start, origin, spec.collect)
	s.started = started
	if len(s.chunks) > 0 {
		s.first = s.chunks[0].abs
	}
	return s
}

func readSSEStream(r io.Reader, start, origin time.Time, collect bool) reqSample {
	var s reqSample
	var reply strings.Builder
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		now := time.Now()
		data := bytes.TrimSpace(line[len("data:"):])
		if string(data) == "[DONE]" {
			break
		}
		var ch streamChunk
		if err := json.Unmarshal(data, &ch); err != nil {
			s.err = fmt.Errorf("bad stream chunk: %w", err)
			return s
		}
		if len(ch.Error) > 0 && string(ch.Error) != "null" {
			s.err = fmt.Errorf("stream error: %s", strings.TrimSpace(string(data)))
			return s
		}
		cum := -1
		if ch.Usage != nil {
			s.promptTokens, s.completionTokens, cum = ch.Usage.PromptTokens, ch.Usage.CompletionTokens, ch.Usage.CompletionTokens
			if d := ch.Usage.PromptTokensDetails; d != nil {
				s.cachedTokens = d.CachedTokens
			}
		}
		hasText := false
		for _, c := range ch.Choices {
			if c.Text != "" {
				hasText = true
				if collect {
					reply.WriteString(c.Text)
				}
			}
		}
		if hasText {
			s.chunks = append(s.chunks, chunkTiming{at: now.Sub(start), abs: now.Sub(origin), cum: cum})
		}
	}
	if err := sc.Err(); err != nil {
		s.err = err
		return s
	}
	if len(s.chunks) == 0 {
		s.err = errors.New("no output tokens streamed")
	}
	s.reply = reply.String()
	return s
}

func isDegenerateOrNaN(text string) bool {
	trimmed := strings.TrimSpace(text)
	return trimmed == "" || strings.ContainsRune(trimmed, '\ufffd') || nanMarkerRe.MatchString(trimmed)
}

func sampleMetrics(s reqSample) (ttftS, decTokS float64, itlMS []float64) {
	if len(s.chunks) == 0 {
		return 0, 0, nil
	}
	ttftS = s.chunks[0].at.Seconds()
	comp := max(s.completionTokens, len(s.chunks))
	continuous := true
	for _, c := range s.chunks {
		if c.cum < 0 {
			continuous = false
			break
		}
	}
	first := 1
	if continuous {
		first = max(1, s.chunks[0].cum)
	}
	even := float64(comp) / float64(len(s.chunks))
	for i := 1; i < len(s.chunks); i++ {
		gap := float64(s.chunks[i].at-s.chunks[i-1].at) / float64(time.Millisecond)
		if !continuous {
			itlMS = append(itlMS, gap/even)
			continue
		}
		k := max(1, s.chunks[i].cum-s.chunks[i-1].cum)
		for range k {
			itlMS = append(itlMS, gap/float64(k))
		}
	}
	if rest, span := comp-first, s.chunks[len(s.chunks)-1].at-s.chunks[0].at; rest > 0 && span > 0 {
		decTokS = float64(rest) / span.Seconds()
	}
	return ttftS, decTokS, itlMS
}

// computeMixedStalls analyzes foreground decode chunk arrival times relative
// to the background cold prefill window [bgStart, bgFirst].
func computeMixedStalls(fgChunks []time.Duration, bgStart, bgFirst time.Duration) (p50, p95, maxGap float64, stalls250, stalls500 int) {
	var gaps []float64
	for i := 1; i < len(fgChunks); i++ {
		prev, cur := fgChunks[i-1], fgChunks[i]
		if cur < bgStart || prev > bgFirst {
			continue
		}
		gapMS := float64(cur-prev) / float64(time.Millisecond)
		gaps = append(gaps, gapMS)
		maxGap = max(maxGap, gapMS)
		if gapMS >= 250.0 {
			stalls250++
		}
		if gapMS >= 500.0 {
			stalls500++
		}
	}
	if len(gaps) == 0 {
		return 0, 0, 0, 0, 0
	}
	sort.Float64s(gaps)
	return percentile(gaps, 0.50), percentile(gaps, 0.95), maxGap, stalls250, stalls500
}

func percentile(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	rank := q * float64(n-1)
	lo := int(rank)
	if lo >= n-1 {
		return sorted[n-1]
	}
	return sorted[lo] + (rank-float64(lo))*(sorted[lo+1]-sorted[lo])
}

func meanFloat(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}
