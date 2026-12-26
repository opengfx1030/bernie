# Roadmap

Status: draft 2 (2026-10-28).

Rule: bernie stays lean and simple, and keeps what really helps users. A
feature earns a place if it gets a new user from a bare machine to a working
server and a connected client, or keeps results honest. One command does the
job. No wizard, no new product surface.

Each item has a spec section and one test that proves it.

## Next: make `up` work the first time

Every item of this group has shipped.

## Then: honest results and connected clients

Every item of this group has shipped.

## Shipped

- **Model file hashes.** A bench result stores `weights`: the files of the
  model the run loads with the SHA-256 of each, read from the blob names of
  the hub cache or hashed once for a local directory. Spec
  [§10](spec.md#10-benchmark).
- **Redacted report.** `doctor --report` cleans every line of the share
  report: the home path, the user name, the hostname and secrets by shape.
  `removed` lists each kind with the number of places it was taken out.
  Spec [§3.2](spec.md#32-rules).
- **Smoke chat.** `bernie chat [--run NAME] "PROMPT"` streams the answer of
  the run and prints the time to the first token and the tok/s. It refuses
  a run that is not ready. Spec [§3.2](spec.md#32-rules).
- **`connect <app>`.** `bernie connect openai|opencode|openwebui` prints
  the config of the app with the base URL and the model name the server
  answers to. It prints only. Spec [§3.2](spec.md#32-rules).
- **Next command in every state.** `status --json` has its own `next` for
  no GPU, no recipe fits, a recipe fits, a run starting and a run running.
  A starting run points at its log and says what it waits for; it is not
  benchmarked. Spec [§3.1](spec.md#31-the-default-run-the-binary).
- **Log doctor on failure.** When a run exits during startup, `serve` and
  `up` scan its log and print every matched rule: id, cause, fix, doc link
  and the line. `--json` carries them in `log_findings`. Spec
  [§5.3](spec.md#53-log-doctor).
- **Ready means answers.** A run is `running` only after `/health`
  answers and the server answered a one-token completion. The state name
  stays `running`, since `ps --json` is an API. A run that is still
  `starting` says why in `waiting`, and `up` and `serve --wait` fail with
  that reason at their limit. Spec [§8.3](spec.md#83-run-record).
- **Plan shrinks to fit.** `recipe plan` lowers `max-model-len` to 32K,
  16K or 8K when one request does not fit the KV budget, and records the
  change in `plan.adjustments[]` with its reason. `serve`, `compose` and
  `up` print it. An override of `max-model-len` is never changed; the
  plan warns when it does not fit. Spec
  [§7.10](spec.md#710-plan-adjustments).
- **Fit in recipe data.** A recipe may list `requires.download_gb` and a
  measured `requires.kv_bytes_per_token` next to `vram_gib` and `ram_gib`.
  `recipe list` gives every recipe `fits`, `tight: <reason>` or
  `no: <reason>` in `fit.status` (the field `--json` already had), and
  `fit.reasons` is empty only when the recipe fits. A recipe is tight when
  the download does not fit the free disk of the model cache, or when one
  request of `max-model-len` needs more KV cache than the budget. `up`
  picks a recipe that fits before one that is tight. Spec
  [§7.8](spec.md#78-fit).
- **Bench suites.** A suite is data: `bench/suites/*.yaml` holds the cells,
  the repetitions and the thresholds of a run. The loader is strict, and
  the digest of the suite pins the cells of a result. `bernie bench
  suites` lists them, `bernie bench --suite pr` runs the fixed pull
  request cells, and every cell keeps its group, its lens, its repetitions
  and the spread of its metrics. Spec
  [§10.2](spec.md#102-suites).
- **Repeated cells.** Every cell of a suite runs several times. The numbers
  of the cell are the medians over the repetitions, the repetitions
  themselves are in the result, and the spread says how well they agree. A
  cell that lost a request is `incomplete`: its numbers stay, but no
  verdict uses them. The result records the power cap and the clocks of
  the cards. Spec [§10.2](spec.md#102-suites).
- **Bench verdict.** `bernie bench compare` says, for every metric of every
  cell, whether the second run is better, the same or worse. The noise
  band comes from the suite and from the spread of the repetitions, and an
  arm whose repetitions disagree gets no verdict. A failed recall or an
  incomplete cell makes the whole comparison invalid. Spec
  [§10.3](spec.md#103-the-verdict).
- **Bench A/B run.** `bernie bench ab` runs a baseline and a candidate in
  the order base, cand, cand, base, so a drift of the machine hits both
  arms the same way. One server runs at a time, and every visit saves its
  own result. Spec [§10.4](spec.md#104-the-ab-run).
- **Measurement gates.** Every cell says whether its prompt was the size it
  asked for, whether its replies look like text and whether its stream
  arrived in more than one chunk. A cell that is off size or degenerate
  keeps its numbers, but they are labelled. The recall gate of a suite
  makes a comparison invalid when the server did not repeat the hidden
  fact. Spec [§10](spec.md#10-benchmark).
- **ECC check.** The doctor check `gpu.ecc.<hip index>` reads the RAS
  counters of every card: `ok` when ECC is on and the card counted no
  memory error, `warn` when ECC is off on a card that has it or when the
  card corrected errors, `fail` when the card counted uncorrectable ones.
  The counters come from sysfs, `amd-smi` is the fallback. Spec
  [§5.2](spec.md#52-required-checks).
- **Junction and memory temperature, clocks.** The telemetry sample carries
  the temperature of the memory junction, the temperature of the memory and
  the shader and memory clocks of every card. The GPUs tab shows them with
  their units and the word `hot` when a card reaches the limit of its
  device table. Spec [§11](spec.md#11-dashboard).
- **Progress words.** One function turns the tail of a setup or serve log into one
  sentence ("Loading the model weights, 2 of 5 shards"). `serve` and `up`
  print it when it changes, `ps --json` and `status --json` carry the phase
  of a live run, and the Logs tab shows the sentence under the state badge.
  Spec [§5.4](spec.md#54-log-phase).
- **P2P readiness checklist.** `bernie topo --check` and the doctor category
  `topo.p2p` answer whether multi-GPU peer-to-peer copies and the custom
  all-reduce work on this host, and say why when they do not. The Topology
  tab shows the same checklist. Spec
  [§4.5](spec.md#45-p2p-readiness-checklist).
- **MCP server.** `bernie mcp` on stdio and `POST /mcp` on the dashboard,
  read-only by default, write tools behind `--allow-write` and a confirm
  token. It reuses the `--json` code paths. Spec [§13](spec.md#13-model-context-protocol),
  how-to [mcp.md](mcp.md).
- **Pass key recall.** `bernie bench --recall` hides a short random fact in
  every prompt and checks the reply for it. A cell that misses the fact has
  broken attention, and its speed numbers mean nothing. Spec
  [§10](spec.md#10-benchmark).
- **Bench workload.** A result stores its `workload` (`protocol_id`,
  `corpus_sha256`, input, output, concurrency, recall) and `bernie bench
  compare` refuses two results of different workloads. Spec
  [§10](spec.md#10-benchmark).
- **Bench metrics.** Every cell reports five groups of numbers: the prefill
  and the decode speed (the rate of the whole cell and the distribution of
  the rates of its requests), the time to first token in seconds, the
  inter-token latency in milliseconds and the output rate. The server's own
  numbers from `/metrics` come next to them in `server_side`. The text, the
  dashboard and the MCP tools show the same numbers with their units.
  Spec [§10](spec.md#101-what-the-numbers-mean).
- **Numeric GPU group ids.** A container run adds the numeric ids of the
  GPU groups of the host, never their names: the image has no /etc/group to
  resolve a name in. The plan shows the ids and where they came from. Spec
  [§8.2](spec.md#82-container-mode).
- **Resumable model download.** The model step fetches the files of a
  Hugging Face repo into the cache itself: a partial file continues with a
  `Range` request, the checksum of every file is checked, and the progress
  is one line with a speed. Spec [§6.1](spec.md#61-the-model-download).
- **Power cap service.** `tune power set` writes the desired caps to
  `<config>/power.yaml`, `tune power apply` writes them to hwmon as root, and
  `tune power service` prints the systemd unit pair that applies the file at
  boot and on every change. The GPUs tab shows the cap, the allowed range,
  the desired value and the drift, and writes a new desired value. Spec
  [§9.2](spec.md#92-power).
- **Copy buttons and raw JSON links.** Every command the dashboard shows has
  a copy button that copies the command as it is written, and every card
  header carries a `json` link to the raw document behind it. Spec
  [§11](spec.md#11-dashboard).
- **Bench receipt.** `bernie bench compare <a> <b> --markdown` prints the
  comparison as a receipt: the scope of the two runs, their correctness,
  the numbers with the verdict of every metric, and the command that
  reproduces it. The pull request template has a Receipt block, and
  CONTRIBUTING.md says how to fill it with `bernie bench --suite pr` and
  `bernie bench ab`. Spec [§10.3](spec.md#103-the-verdict).
- **Bench suites in the dashboard.** The Bench tab runs a suite, shows the
  five metric groups of every cell, compares a result with a saved one and
  draws three charts by context as plain SVG. Spec
  [§11](spec.md#11-dashboard).
- **Check groups.** A suite group of kind `check` asserts a declared answer
  instead of a speed. Its verdict lands in the cell field `check`, separate
  from the suite-wide recall gate. Spec [§10.2](spec.md#102-suites).
- **Long-context ladder.** The built-in `long-context` suite measures one
  cell per prompt length, from 2048 to 16384 tokens. It shows how the
  prefill and the time to first token grow with the prompt, and the
  dashboard draws it in its charts by context. Spec
  [§10.2](spec.md#102-suites).

- **Dashboard structure.** The dashboard is one server package plus the
  internal packages `api`, `auth`, `telemetry`, `sse` and `httpjson`. The web
  tree is grouped by role: `web/css`, `web/js`, `web/components` and
  `web/views/<tab>` for the four tabs Setup, Dashboard, Benchmark and Logs.
  The old hash names still open their new tab.

## Direction: ROCm host check, multi-engine ops, modular benchmarks

- **Host ROCm readiness without forced vLLM builds.** `bernie doctor --rocm`
  verifies OS, GPU, kernel, topology/P2P and ROCm without requiring a local
  Python vLLM venv. Container mode is the default for recipes that ship an
  image.
- **Discovery-first multi-engine support.** `bernie attach [--scan]`,
  `bernie status`, `bernie dash`, and `bernie up` detect already running
  `hix2`, `radiance`, `vllm-rdna`, `llama.cpp`, and generic OpenAI-compatible
  servers (processes, containers, and listening ports). `/metrics` is optional
  on attach.
- **Native `hix2` and `radiance` metrics priority.** Prometheus scraping
  checks `hix2_` and `radiance:` prefixes before `vllm:` compatibility
  metrics, surfaces live decode rates, KV blocks, radix hits, step breakdowns,
  and adaptive speculation in CLI and Dashboard.
- **External benchmark harness orchestration.** `bernie bench tools`,
  `bernie bench run <tool>`, `bernie bench runs` and `/api/harness/*` launch,
  store, cancel and visualize runs from external tools (`betterbench`,
  `lil-bench`, `specbench`, `broodbench`, `qualitybench`, and custom user
  YAML definitions in `<config>/harnesses/*.yaml`).

## Dashboard status

The dashboard lands on `#dashboard` and holds five menus (`Dashboard`,
`Host Check`, `Chat`, `Benchmarks`, `Recipes & Tuning`), with hash aliases
for all legacy routes (`#setup`, `#topology`, `#fleet`, `#quality`, `#logs`,
`#advanced`, `#classic`, `#bench`, `#engines`).
`dashboard/README.md` is the contract for the UI and its published globals.

The design of the dashboard and parts of its markup and CSS come from
[CrispyGinger's vllm-rdna-dash](https://github.com/crispyging/vllm-rdna-dash),
under its Apache-2.0 licence. Each adapted file says so in its header.

## Not planned

These add surface without helping first-run success. Reopen only with a
concrete user request.

- `connect --write` and self-check. Print-only first.
- "Did you mean" suggestions beyond what the flag parser prints.
- A separate privacy page. The spec's "files and paths" section covers it.
- Download byte counts in plans. Progress words cover the wait.
- Per-recipe `sources` field.

## What bernie keeps as its own

- Host GPU, ROCm, topology and P2P checks.
- Discovery, attach and live monitoring for `hix2`, `radiance`, `vllm-rdna`,
  `llama.cpp` and other OpenAI-compatible servers.
- Modular benchmark launching, importing and visualization.
- Recipes as plain YAML that anyone can add.
- CLI first. The dashboard and MCP server are views over the same Go packages.
- It never becomes an inference engine. Engine work stays in its own repo.
