# Dashboard

The dashboard is a web page that shows one host: its GPUs, its servers and
their speed. It is a view of the CLI. It does not hold logic of its own.

Spec: [../docs/spec.md §11](../docs/spec.md#11-dashboard) is the contract for
the API. This page is the contract for the UI. Rules for agents are in
[AGENTS.md](AGENTS.md). Rules for contributors are in
[CONTRIBUTING.md](CONTRIBUTING.md).

Status: draft 1. We revisit this page when the UI changes.

## Run it

```bash
bernie dash                       # http://127.0.0.1:7860, this machine only
bernie dash --listen 0.0.0.0:7860 # other machines: a token is required
bernie up                         # starts it at the end of the setup path
```

On a non-loopback address the server prints a token. Open the page with
`/?token=<token>`. The details of the auth rules are in spec §11.

## How it works

```mermaid
flowchart LR
  subgraph Browser
    UI["web/js + web/components<br/>+ web/views/<tab>/<br/>5 tabs"]
  end
  subgraph "package dashboard"
    API["internal/api<br/>JSON + SSE"]
    HUB["internal/telemetry<br/>one sampler, many viewers"]
    AUTH["internal/auth<br/>token, Host, CSRF"]
  end
  subgraph "domain packages"
    D["host, gpu, topo, doctor,<br/>recipe, runner, bench"]
  end
  UI -->|fetch / EventSource| AUTH --> API
  API --> D
  HUB --> D
  API --> HUB
```

- The UI calls the JSON API. It never reads the host directly.
- Each endpoint calls the same Go function as the matching CLI command. It
  returns the same JSON as `--json`.
- One sampler reads GPU and server data once per second. The hub sends it to
  every open page (server-sent events). Ten open tabs cost the same as one.
- The page is plain HTML, CSS and JavaScript. It is embedded in the binary.
  There is no build step, no npm and no framework.

For embedded use, `dashboard.Start` waits for `Options.Ready` to finish before
returning. `Handle.Wait` reports shutdown even if cancellation happens inside
the readiness callback.

## Files

| Path | Job |
|---|---|
| `server.go` | `Serve`: listener, routes, graceful stop. `/mcp` is MCP over HTTP (`internal/mcp`, spec §13.10) with its own guard |
| `doc.go` | The package contract: what the dashboard is and what it is not |
| `internal/api/` | One file per domain, one handler per endpoint in spec §11. `api.go` holds the routes |
| `internal/api/onboarding.go` | The onboarding endpoints: the checklist, the jobs and their event stream (spec §3.3) |
| `internal/auth/` | Token, loopback Host check, `X-Bernie` header on writes |
| `internal/telemetry/` | The 1 Hz sampler and the hub that shares it with every viewer |
| `internal/sse/` | The server-sent event writer and its line framing |
| `internal/httpjson/` | The JSON response shapes (the `--json` error shape, redaction) |
| `internal/support/redact` | Removes secrets from anything the API returns |
| `web/index.html` | Page shell: the rail, the tab bar, one section per tab |
| `web/js/core.js` | The DOM and formatting primitives: `h()`, `put()`, `bytes()`, `num()` |
| `web/js/theme.js` | The theme of the page: the choice of the reader (`Auto`, `Dark`, `Light`) and the palette it puts on `<html>`. Loaded in the head, before the first paint |
| `web/js/shell.js` | The page-wide controls: the toast, the copy handler, the Advanced panels, the run status pill and the tab counts |
| `web/js/data.js` | The only place that fetches: `api()`, `apiText()`, the shared state, the SSE streams and the one poller |
| `web/js/boot.js` | The router, the old-hash aliases, the keyboard shortcuts and the manifest of the files of a tab. Loaded last. |
| `web/components/` | The shared widgets: cards, command block, charts, metrics, comparison, GPU table |
| `web/views/<tab>/` | One file per concern of a view: `dashboard/` (`viewDashboard`), `check/` (`viewCheck`), `chat/` (`viewChat`), `benchmark/` (`viewBenchmark`, including `tools.js` and `tools_viz.js`), `recipes/` (`viewRecipes`), plus shared sub-views in `quality/`, `logs/`, `topology/`, `fleet/`, and `advanced/` |
| `web/views/topology/topology.css` | Topology matrix, legend, tree, and P2P checklist styles used in Dashboard and Host Check |
| `web/views/chat/chat.css` | Chat tab only: the prompt box, the answer and the numbers of the answer |
| `web/views/fleet/fleet.css` | Fleet section styles inside Dashboard (`#dashboard/fleet`): rows of other hosts and the add form |
| `web/fonts/` | The self-hosted fonts (Latin subsets, OFL): Montserrat, Inter, JetBrains Mono. No CDN. |
| `web/css/tokens.css` | The two palettes (dark and light), the type, the fonts, the spacing and the radii |
| `web/css/layout.css` | The shell, the rail, the grids and the state headline |
| `web/css/components.css` | The buttons, the pills, the cards, the tables, the meters, the tiles and the states every card can be in |
| `web/css/overlays.css` | The toast, the tooltip and the spinner: the parts of the page that come and go |
| `web/css/views.css` | View-specific styles for recipes, doctor checks, logs, tiles, and rings |
| `web/css/bench.css` | Benchmarks tab only (including external harnesses and quality evals) |
| `web/css/advanced.css` | Host Check and Recipes & Tuning views: doctor report, power controls, jobs, preferences, and raw documents |
| `dashboard_test.go` | API, auth and stream tests |

## Published globals

Every file in `web/` is a classic script loaded in the order of
`web/index.html`. It publishes its top-level names. The table below lists
them. `scripts/check-web.sh` fails when the tree and this table disagree.

Regenerate the table rows with `scripts/check-web.sh --print-globals`.

| File | Published globals |
|---|---|
| `dashboard/web/components/cards.js` | `jsonLink`, `cardHead`, `stateHead`, `setHead`, `factRow`, `tableHead`, `tableCaption`, `emptyState`, `sectionLabel`, `PILL_ICON`, `statePill`, `loading`, `failed` |
| `dashboard/web/components/charts.js` | `chartMinMax`, `chartNumbers`, `chartSame`, `chartPaths`, `chartPointer`, `chartNice`, `sparkDomain`, `chartDataTable`, `spark`, `areaChart` |
| `dashboard/web/components/command.js` | `copyBtn`, `cmdBlock`, `connectEndpoint`, `connectSnippet` |
| `dashboard/web/components/compare.js` | `NO_VERDICT`, `svgEl`, `compareCellName`, `compareSpread`, `compareBandText`, `compareSpreadText`, `compareChipText`, `compareChipWidth`, `compareChip`, `compareBlock`, `compareScale`, `compareTable`, `compareChart` |
| `dashboard/web/components/gputable.js` | `gpuValueTable` |
| `dashboard/web/components/metrics.js` | `METRIC_HELP`, `VERDICTS`, `COMPARE_METRICS`, `benchNum`, `benchDigits`, `SPREAD_STEADY`, `cellFlags`, `verdictChip` |
| `dashboard/web/js/boot.js` | `VIEWS`, `OLD_ROUTES`, `TAB_SCRIPTS`, `TAB_CSS`, `tabReady`, `tabLoading`, `loadedScripts`, `loadScript`, `loadedStyles`, `loadStyle`, `openTab`, `parseHash`, `route`, `preparePanel`, `focusSection`, `tabsKey`, `pendingG`, `shortcutsKey`, `boot` |
| `dashboard/web/js/core.js` | `h`, `add`, `put`, `$`, `GiB`, `bytes`, `num`, `ago`, `badge`, `sh`, `serverSlug`, `SVG_NS`, `chartSvg` |
| `dashboard/web/js/data.js` | `HISTORY`, `RUN_POLL_MS`, `MAX_POLL_MS`, `STALE_MS`, `state`, `request`, `api`, `loadHW`, `runsOf`, `runURL`, `refreshHost`, `pushHist`, `slowAgeNote`, `openTelemetry`, `openRunLogs`, `openJobEvents`, `openBenchEvents`, `JOB_POLL_MS`, `watchBenchJob`, `apiText`, `frameJobs`, `frameHandle`, `frameFallback`, `FRAME_FALLBACK_MS`, `runFrameJobs`, `onFrame`, `frameSubs`, `onTabFrame`, `telemetryStream`, `pollTimer`, `pollDelay`, `pollCycle`, `presentTelemetry`, `setLivePaused`, `startTelemetry`, `pollRuns`, `pollCounts`, `schedulePoll`, `startPolling` |
| `dashboard/web/js/shell.js` | `ADVANCED_KEY`, `toastTimer`, `toast`, `copyText`, `copy`, `copySource`, `tipPanel`, `tipAnchor`, `openTip`, `tooltip`, `closeTip`, `setTabCount`, `SHORTCUT_KEY`, `SHORTCUTS`, `shortcutsOn`, `setShortcuts`, `shortcutsText`, `advancedOn`, `applyAdvanced`, `toggleAdvanced`, `setRunPill`, `setPillAge`, `phaseSentence`, `demoBanner` |
| `dashboard/web/js/theme.js` | `THEME_KEY`, `THEME_CHOICES`, `themeChoice`, `systemDark`, `applyTheme`, `setTheme`, `watchSystemTheme` |
| `dashboard/web/views/advanced/doctor.js` | `advDoctorReport`, `advToolsCard`, `advDoctorCheck` |
| `dashboard/web/views/advanced/documents.js` | `advDocuments`, `advLoadDocuments`, `advDocument` |
| `dashboard/web/views/advanced/jobs.js` | `advJobList`, `advJobState` |
| `dashboard/web/views/advanced/power.js` | `advPowerCard`, `advPaintPower`, `advPowerRow`, `advSavePower` |
| `dashboard/web/views/advanced/prefs.js` | `advPrefsCard`, `prefsList`, `prefRow`, `setResolved`, `savePref` |
| `dashboard/web/views/advanced/report.js` | `advReportCard`, `advReportText`, `advCopyReport`, `advDownloadReport` |
| `dashboard/web/views/benchmark/benchmark.js` | `benchState`, `benchSection`, `benchFailed`, `benchResults`, `benchSuiteLine`, `benchHeadline`, `benchCopy`, `benchReceipt`, `benchStartError`, `cancelBench`, `deleteBenchResult`, `viewBenchmark` |
| `dashboard/web/views/benchmark/report.js` | `benchCtx`, `benchCtxName`, `benchRefName`, `benchKpis`, `benchAggPrefill`, `BENCH_CHARTS`, `benchGrid`, `benchChart`, `benchCharts`, `benchCellState`, `benchServer`, `BENCH_COLS`, `benchRow`, `benchMatrix`, `benchReport` |
| `dashboard/web/views/benchmark/suites.js` | `benchSuiteCells`, `benchSuiteEstS`, `benchMinutes`, `benchSuiteCard`, `benchSuiteCards`, `benchSentence`, `benchProgress`, `benchBest`, `benchSuiteOf`, `benchHistoryRow`, `benchHistory`, `benchAB`, `benchAdvanced` |
| `dashboard/web/views/benchmark/tools.js` | `benchToolsPanel` |
| `dashboard/web/views/benchmark/tools_viz.js` | `harnessBarChart`, `harnessRunViz`, `harnessCompareView` |
| `dashboard/web/views/chat/chat.js` | `chatState`, `viewChat` |
| `dashboard/web/views/check/check.js` | `viewCheck` |
| `dashboard/web/views/dashboard/attach.js` | `dashEngineLabel`, `dashRunSourceLabel`, `dashLiveEnginesStrip`, `dashEngineConfig`, `dashAttachPanel`, `dashLiveFacts`, `dashQuickFound` |
| `dashboard/web/views/dashboard/dashboard.js` | `dash`, `dashGroup`, `dashSection`, `dashInfo`, `dashPush`, `dashAgg`, `dashSeries`, `dashPickRun`, `dashLiveRun`, `dashRunStatus`, `dashPhase`, `dashLoad`, `dashScanEngines`, `dashUpdateSimple`, `dashHistory`, `dashWindowSeries`, `viewDashboard`, `dashSample` |
| `dashboard/web/views/dashboard/details.js` | `DASH_DETAIL_WINDOWS`, `dashDetails`, `dashLoadDetails`, `dashDetailsRead`, `dashDetailsWindow`, `dashWindowMinutes`, `dashDetailsPower`, `dashDetailsDocuments` |
| `dashboard/web/views/dashboard/gpus.js` | `dashTile`, `dashEcc`, `dashGPUOverview`, `renderGPUs`, `dashSubscribe` |
| `dashboard/web/views/dashboard/needed.js` | `DASH_HOST_CHECK_STEPS`, `dashHostIssues`, `dashSetupNeeded` |
| `dashboard/web/views/dashboard/plx.js` | `dashPLXSection`, `dashFleetSection` |
| `dashboard/web/views/dashboard/simple.js` | `dashSimpleHero`, `runRemote`, `dashStopRun`, `dashMeaning`, `dashSimpleTiles`, `dashSimpleCharts`, `dashSimpleMachine`, `dashBuildSimple`, `dashSimpleConnect` |
| `dashboard/web/views/fleet/fleet.js` | `FLEET_STATE_WORD`, `fleetStatePill`, `fleetGPUs`, `fleetRow`, `fleetShare`, `viewFleet` |
| `dashboard/web/views/logs/advanced.js` | `logsJsonLink`, `logsAdvanced` |
| `dashboard/web/views/logs/findings.js` | `logPill`, `logSeverityPill`, `logFixIsCommand`, `logFinding`, `logFindings` |
| `dashboard/web/views/logs/levels.js` | `LOG_ERROR_MARKS`, `LOG_WARN_MARKS`, `LOG_LEVEL_WORDS`, `logLevel`, `logLevelWord` |
| `dashboard/web/views/logs/logs.js` | `logsTail`, `logsRun`, `stopLogs`, `logSection`, `logRuns`, `viewLogs`, `followLogs`, `stopRun` |
| `dashboard/web/views/logs/picker.js` | `logRunState`, `logRunPicker` |
| `dashboard/web/views/logs/tail.js` | `LOG_MAX_LINES`, `LOG_FILTER_LEVELS`, `logCount`, `logTail` |
| `dashboard/web/views/quality/quality.js` | `quality`, `qPct`, `qLabel`, `qSame`, `qScores`, `qRing`, `qHeat`, `qSpeed`, `qWhy`, `qCase`, `qReport`, `viewQuality` |
| `dashboard/web/views/recipes/recipes_tab.js` | `viewRecipes` |
| `dashboard/web/views/topology/advanced.js` | `topoBandwidth` |
| `dashboard/web/views/topology/checklist.js` | `topoChecklist` |
| `dashboard/web/views/topology/links.js` | `topoLegend`, `topoTree` |
| `dashboard/web/views/topology/matrix.js` | `TOPO_CLASS_WORD`, `TOPO_CLASS_ORDER`, `topoClassWords`, `topoMatrix`, `topoBandwidthMatrix`, `topoPairTable` |

## The layout

```text
dashboard/
├── server.go            the server and the small public surface
├── doc.go               the package contract
├── internal/
│   ├── api/             one file per domain: hardware, topology, doctor,
│   │                    recipes, runs, onboarding, bench, power, telemetry
│   ├── auth/            the token, the Host check, the CSRF guard
│   ├── telemetry/       the sampler and the hub
│   ├── sse/             the event writer
│   └── httpjson/        the JSON response shapes
└── web/
    ├── index.html       the shell markup and the script order
    ├── css/             tokens, layout, components, overlays, views, bench, advanced
    ├── fonts/           the self-hosted fonts and their licences
    ├── js/              core, theme, shell, data, boot
    ├── components/      the shared widgets
    └── views/           dashboard/, check/, chat/, benchmark/, quality/,
                         recipes/, logs/, topology/, fleet/, advanced/
```

The rule is the role, not the count: one package owns one thing, one file
owns one concern, and a directory holds the files of one role. Split a
directory when it holds two roles you can tell apart, not when it reaches a
number.

## Add a tab

1. Add the question the tab answers to the table below.
2. Add a `<section id="tab-<name>" data-tab-panel="<name>">` to
   `web/index.html` and a link with `data-tab="<name>"`.
3. Put the view in `web/views/<name>/`: one file per concern. The entry
   point is `view<Name>(root)`.
4. Register the view in the `views` map of `web/js/boot.js`. Keep the old
   hash names as aliases in the same map.
5. Add the endpoint it needs: spec §11, a handler in
   `dashboard/internal/api/<domain>.go`, the route in
   `dashboard/internal/api/api.go` and a test.

## Add a widget

1. Write the widget in `web/components/` when two tabs use it. Keep it in
   the view folder when only that tab uses it.
2. Build the DOM with `h()` from `web/js/core.js`. Never use `innerHTML`.
3. Read the data through `api()` from `web/js/data.js`. A view never calls
   `fetch` or opens an `EventSource` itself.
4. Take the colours from the `--` variables of `web/css/tokens.css`.
5. Show the unit and the range of every number. Show `–` when a number is
   missing.

## The five tabs

Each tab answers one question. Legacy hashes alias into these five menus in
`web/js/boot.js`:

- **Dashboard** (`#dashboard`): `#home`, `#overview`, `#gpus` (`#dashboard/gpus`), `#runs`, `#topology` (`#dashboard/topology`), `#fleet` (`#dashboard/fleet`)
- **Host Check** (`#check`): `#setup`
- **Chat** (`#chat`): no legacy aliases
- **Benchmarks** (`#benchmark`): `#bench`, `#quality` (`#benchmark/quality`)
- **Recipes & Tuning** (`#recipes`): `#engines` (`#recipes/engines`), `#logs` (`#recipes/logs`), `#advanced` (`#recipes/tuning`), `#classic` (`#recipes/tuning`)

| Tab | Question it answers | Data | Actions |
|---|---|---|---|
| Dashboard | What is running, how fast is it, and how are the GPUs and PLX links behaving? | `/api/telemetry`, `/api/hw`, `/api/runs`, `/api/discover`, `/api/topo`, `/api/topo/check`, `/api/glossary`, `/api/gpus/history`, `/api/fleet` | scan/attach engines, copy URL, stop/detach run, inspect GPU clocks/temps & PLX P2P matrix, open Fleet |
| Host Check | Does this machine have everything needed (ROCm, Docker, GPUs, P2P)? | `/api/onboarding`, `/api/hw`, `/api/doctor`, `/api/topo/check`, `/api/report` | re-check host, copy root fix commands, copy redacted host report |
| Chat | Do the running endpoints answer properly? | `/api/chat`, `/api/smoke`, `/api/runs`, `/api/discover`, `/api/models` | switch target endpoint, one-click smoke test (`2+2`), attach discovered server, stream one prompt |
| Benchmarks | How fast and accurate are the engines across suites and harnesses? | `/api/harness/*`, `/api/bench/*`, `/api/eval/*`, `/api/runs` | run external harnesses (BetterBench, LIL Bench, SpecBench, BroodBench, QualityBench), browse/compare results & SVG charts, run built-in suites & evals |
| Recipes & Tuning | Which engine should I attach, launch, inspect or tune? | `/api/discover`, `/api/runs`, `/api/recipes`, `.../plan`, `/api/runs/{name}/logs`, `/api/power`, `/api/tuning`, `/api/doctor`, `/api/jobs` | auto-detect/attach/stop engines, preview plan & launch recipes, read logs & findings, edit power caps, inspect TunableOp profiles |

The **Dashboard** (`#dashboard`) leads with the server identity, health and
recorded launch settings: TP/PP, context limit, precision and quantization.
Missing settings say “Not recorded”; GPU count is never used to infer
parallelism. Output speed, prompt processing, active/queued requests,
first-token latency and KV-cache use remain visible in Regular mode. GPU load
and VRAM meters accompany exact per-device readings. On small screens, the
same comparison rows become labeled cards; Inspect adds architecture, PCIe
link, clocks and secondary temperatures without repeating the primary
comparison. The PLX/PCIe matrix (`#dashboard/topology`) and Fleet rows
(`#dashboard/fleet`) live as sections on Dashboard.

**Host Check** (`#check`) checks whether this machine is ready to serve. It
opens with machine readiness (hardware, GPU access, ROCm runtime, container
runtime, and P2P readiness), the full doctor report, the redacted host report,
and an optional disclosure for host-mode Python/vLLM setup. Every step that
needs root shows the exact command and a copy button; bernie never runs root
commands.

**Chat** (`#chat`) lets you switch target endpoints, attach a discovered
server, run a one-click smoke test (`2+2`), and stream one prompt to verify
answers directly.

**Benchmarks** (`#benchmark`) compares engine speed and accuracy. It includes
the external harness runner (`views/benchmark/tools.js`) and result/comparison
charts (`views/benchmark/tools_viz.js`) for BetterBench, LIL Bench, SpecBench,
BroodBench, QualityBench and custom YAML harnesses, plus the built-in suite
cards, BroodBench-style headline/charts/matrix report, A/B visits, history,
and quality evaluations (`#benchmark/quality`). A number that was not
measured shows `–`.

**Recipes & Tuning** (`#recipes`) gathers auto-detected engines and active
runs (`#recipes/engines`), recipe browsing and plan preview (`#recipes/launch`),
run logs with failure findings (`#recipes/logs`), and engine/GPU tuning
(`#recipes/tuning`). The tuning section holds power caps (the host write of
the page), TunableOp status, host diagnostic tools, preferences, background
jobs, and raw documents of the endpoints it reads. Automatic plan adjustments
stay visible beside compatibility warnings before launch, and startup status
includes the runner's reason for waiting on readiness.

### Regular and Advanced interface modes

The rail has an explicit **Regular / Advanced** control, independent of theme.
Regular is the default. The choice reuses `bernie.advanced` in local storage;
the page still works when storage is unavailable. Disclosures can be opened in
either mode and keep their state when the mode changes, including during plan
loading. Advanced exposes expert controls; it does not expand logs or JSON.

Regular leads with the next action, compact host facts, progress and warnings.
Host Check keeps re-check and root fix commands outside disclosures. Raw
errors, commands and saved output remain expandable.

Dashboard shows the named server's readiness, output speed, prompt processing,
active requests and first-token wait. Health and metrics are independent;
missing metrics are not a startup state. Chat tests the oldest active server,
matching the backend; multiple-server and unavailable-status messages explain
that selection. Stop names the server; detaching an attached server leaves its
process running. Advanced adds prefix-cache/speculation values and host-wide
charts; recovery actions and explicit detail disclosures remain available in
Regular.

GPU comparison follows the engine metrics. Each visible GPU shows activity,
used/total VRAM, temperature, power and warnings. Inspect opens its architecture,
PCIe link, clocks, secondary temperatures, ECC evidence and activity history.
Single-GPU inspection opens initially; multi-GPU inspection is on demand.
Rows retain physical-device order, selection and keyboard focus during updates;
removal or PCI identity replacement clears selection instead of retargeting it.
The same component supplies the full Tools table; no parallel GPU-card renderer.

Detected GPUs (GPU links), visible GPUs (inventory) and configured plan selection
are separate scopes. Activity includes other host workloads, not exclusive server
ownership. Mixed capacities are reported per GPU; unknown capacity is not zero.
Inventory size does not imply a valid tensor-parallel size: recipes still choose
model-supported layouts. Browser fixtures cover counts 1–10 at 1440, 1365, 390 and
320 px in both modes and themes. Important readings stay 16 px; desktop tables
scroll locally, while mobile uses labeled cards without a separate renderer.

**Pause live values / Resume live values** freezes shared GPU/server metric
refresh, not serving. Server health, Stop/Detach and background job/log streams
continue. A timestamped banner identifies the snapshot. The preference is
session-only; resume renders the latest shared sample without a new stream.

`gpuValueTable` retains its three-argument full-table API. Its optional fourth
construction argument selects `{compact, controls, onInspect}`. `update` accepts
optional freshness metadata `{stale, paused, slowNote, inventoryKnown}`; the
overview also uses `items()`, `select(key)` and `selected()` for one inspector.

**GPU links** (`#dashboard/topology`) separates reported connectivity,
readiness and measured speed. **Tuning** (`#recipes/tuning`) groups host work
into Diagnose, Inspect, Change and Share, with blocking checks first. Both
sections remain reachable in either mode.

Headlines use non-italic Inter at 28–42 px; body text is 16 px and secondary
text 14 px. Mobile keeps the mode controls and all five menus reachable.

`up` starts the dashboard before the server is healthy. Recipes & Tuning
(`#recipes/logs`) then shows the run as `starting`, says in words that the
server is loading the model, and follows the log of that run. Dashboard shows
the same state in words.

## UI and UX rules

The rules live in [AGENTS.md](AGENTS.md): the hard rules, the structure
rules, the UI and UX rules, the Setup rules, the data display rules and the
front-end rules — each one with the check that proves it. This page keeps
the layout of the folder, the file table and the recipes.

## Copy and raw JSON

Every command on the page has a copy button. The button copies the exact
text of the command, so it can be pasted into a terminal as it is. The
button is `type="button"`, so it never submits a form next to it.

Every card has a `json` link in its header. It opens the raw JSON of the
endpoint behind the card in a new tab: the same document an agent gets
from the API. A card that shows no data has no link.

## The palette

The colours live in `web/css/tokens.css`, one block for the light palette and
one for the dark palette. The dark palette is the base of the stylesheet;
the light one is the override. Every pair is at or above WCAG AA: 4.5:1 for
text, 3:1 for large text and for the edges of the controls.

The tokens are `--bg`, `--surface`, `--surface-2`, `--surface-3`,
`--border`, `--border-strong`, `--text`, `--text-2`, `--muted`, `--accent`,
`--on-accent`, `--key`, `--ok`, `--warn`, `--fail`, `--skip`, `--info` and
the five `--series-1` to `--series-5`.

The old single stylesheet used `--panel`, `--fg`, `--line`, `--code`,
`--bar` and `--spark`. They are gone: the files use the new names.

What changed on purpose when the palette was rebuilt:

| What | Before | Now | Why |
|---|---|---|---|
| The accent, light | `#c8102e` | `#b3122c` | A little darker, so white text on it stays above AA. |
| The accent, dark | `#ff5c6c` | `#ff5c6c` | Unchanged. |
| The text on the accent, dark | white | `--on-accent` (`#16181c`) | White on the light red was 2.6:1. Dark text on it is 5.9:1. |
| The muted text, light | `#667085` | `#5f6874` | The old value was 4.2:1 on the tinted surface of a command block. |
| The skip colour | `#8c959f` / `#6e7681` | `#5f6874` / `#7d8590` | The word carries the meaning; the colour only helps. |
| The warning, light | `#9a6700` | `#8a6100` | A little darker, so it stays above AA on white. |
| The failure, light | `#cf222e` | `#b42318` | The same. |
| The topology classes | four fixed colours | `--series-1` to `--series-5` | The four classes now use the same series as the charts. |

## The theme

The rail holds the three choices of the theme, in words: `Auto`, `Dark` and
`Light`. `Auto` is the default: the page follows the system
(`prefers-color-scheme`) and follows it live, so a laptop that changes its
palette at sunset changes the page with it. `Dark` and `Light` are the two
palettes of the reference, as overrides. The choice is remembered in
`localStorage` (`bernie.theme`) and the palette goes on `<html>` as
`data-theme="dark"` or `data-theme="light"`.

`web/js/theme.js` is loaded in the head of the page: the palette is set
before the stylesheets paint, so the page never shows the other one for a
moment. The three buttons carry `aria-pressed`, and the choice is said out
loud in a live region (`role="status"`): `The theme follows the system.` or
`The theme is dark.`

## The budget of the page

Two numbers matter. The **first paint** is what the reader waits for: it
holds the shell, and each tab fetches its own bundle when first opened. The
**whole tree** is what the binary carries: the code of the closed menus arrives
when the reader asks for it.

The first paint is measured by the browser against the built binary
(2026-10-29, the tree of `a3bd238`):

| What | Before | Now |
|---|---|---|
| Requests | 43 | **21** (1 HTML + 4 CSS + 12 scripts + 4 fonts) |
| Text | 341.8 KB | **147.4 KB** |
| Text, gzipped | 110.3 KB | **46.4 KB** |

A tab that opens for the first time brings its own files (6–8 requests,
once). The manifest that names them is in `web/js/boot.js`.

The server answers the endpoints that read the host from one cache with a
short time to live (`dashboard/internal/api/cache.go`). On the 10 GPU box
the first read of `/api/doctor` costs 348 ms and every read inside the
time to live costs 10 ms.

The telemetry stream is the one thing that costs while the page is open:
the sampler reads the cards of the host once per second, and every read of
an amdgpu attribute waits for its card. The attributes are read in two
tiers (the load, the memory and the power every second; the
temperatures, the caps and the clocks every four seconds), the cards are
read in parallel, and the hwmon node and the sensor labels are remembered.
On the 10 GPU box that is **46 reads of `/sys` per second** and **6.4 % of
one core** of `bernie dash` while a page watches `/api/telemetry` (it was
16.7 % before the tiers). The dashboard with no page open costs nothing:
the sampler runs only while a page watches the stream, and three pages
cost the same as one (the hub shares the sample).

The rules and the numbers are in [AGENTS.md](AGENTS.md) (the budget table)
and in [../docs/design-dashboard.md §8.3](../docs/design-dashboard.md#83-performance)
(the measured before and after).

## Safe by default

- Loopback only unless you pass `--listen`. Non-loopback needs a token.
- Writes need the `X-Bernie: 1` header. A form on another site cannot send it.
- The page builds DOM with `h()` and never uses `innerHTML`. Server data is
  text, never markup.
- `internal/support/redact` removes tokens and keys from every response.

## Known gaps (revisit)

| Gap | Idea |
|---|---|
| Mobile layout is basic | Check each menu at 390 px wide |
| No screenshot tests | Add a headless-browser smoke test for the five menus |
