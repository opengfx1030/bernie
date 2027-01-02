# bernie

Check your AMD ROCm host, detect and monitor running inference engines, and
keep benchmarks modular.

bernie is one static binary. It verifies GPU, driver, topology and ROCm
readiness without forcing a vLLM build from scratch. It discovers and attaches
running servers (`hix2`, `radiance` via `opengfx1030/radiance`, the `gfx1030`
fork of `StillDeadcode/radiance`, `vllm-rdna`, `llama.cpp`, or any
OpenAI-compatible endpoint) with native Prometheus metrics prioritized for
`hix2` and `radiance`. It also launches and manages external benchmark tools
(`betterbench`, `lil-bench`, `specbench`, `broodbench`, `qualitybench`, plus
custom YAML harnesses) and visualizes everything in a web dashboard. Every
feature is a CLI command with `--json` output, so scripts and AI agents can
drive it.

What happens on `bernie up`:

```mermaid
flowchart LR
  A["bernie up"] --> B{"GPUs usable?<br/>doctor: gpu, kernel"}
  B -- no --> X1["stop: print the fixes"]
  B -- yes --> C["pick the best recipe<br/>that fits this host"]
  C --> D{"root step<br/>pending?"}
  D -- yes --> X2["stop: print the commands"]
  D -- no --> E["confirm once<br/>(--yes skips)"]
  E --> F["setup: non-root steps<br/>venv, wheels, image, model"]
  F --> G["serve: host process<br/>or container"]
  G --> H["wait for /health"]
  H --> I["dashboard<br/>127.0.0.1:7860"]
```

## Quick start

One command on the GPU host (Linux). It installs bernie, then runs `bernie up`:

```bash
curl -fsSL https://raw.githubusercontent.com/opengfx1030/bernie/main/scripts/install.sh | sh -s -- --up
```

It asks once before it changes anything, and it needs no root. When no release
exists it builds bernie from source, and it fetches Go if yours is missing or too
old. It stops at a step that needs root and prints the command to run.

To start only the dashboard:

```bash
curl -fsSL https://raw.githubusercontent.com/opengfx1030/bernie/main/scripts/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
bernie          # status of this host, then the dashboard at 127.0.0.1:7860
```

Bare `bernie` shows the host in one screen and opens the dashboard in the
foreground. The URL is printed; Ctrl-C stops the server. To reach the
dashboard from another machine: `bernie dash --listen 0.0.0.0:7860`
(the URL then carries a token; keep it private).

Or run the installer with `--start` and have the dashboard come up as a
background service that outlives the shell:

```bash
curl -fsSL https://raw.githubusercontent.com/opengfx1030/bernie/main/scripts/install.sh | sh -s -- --start
```

The full install + serve path in one command:

```bash
bernie up       # check → install (non-root steps) → best recipe → serve → dashboard
```

`bernie up` asks once before it changes anything. It stops at steps that
need root and prints the command to run. Then it serves the best recipe for
your GPUs and starts the dashboard on `http://127.0.0.1:7860`.

Prefer the dashboard in a container? Add `--container`:

```bash
curl -fsSL https://raw.githubusercontent.com/opengfx1030/bernie/main/scripts/install.sh | sh -s -- --container
```

That writes the compose file and a `.env` (mode 0600) with the token and
the GPU group ids of the host, and starts the container on
`http://127.0.0.1:7860`. The container mounts the GPU device nodes and
`/sys` (read-only); it does not mount the engine socket. See
[SECURITY.md](SECURITY.md).

No script? Docker can build the dashboard image from this repository, and you
run it yourself. See
[Container without the installer](docs/install.md#container-without-the-installer).
The container runs the dashboard and the checks. To start vLLM, use the host
binary.

### Step by step

Prefer control? Each stage is its own command:

```bash
bernie doctor                        # problems, each with the fix for your distro
bernie hw && bernie topo            # GPUs, PCIe switches, P2P
bernie setup apply --mode container  # install what is missing (root steps are printed)
bernie setup report                  # what the last setup did: every step, its time and its log
bernie recipe sync                    # pull community bundle (Worker URL, GitHub fallback, 304 cache)
bernie recipe list                   # recipes that fit this host (vllm, hix2, radiance, strata, tensorfold, llama.cpp)
bernie bench qualify --run <name> --quick # run qualification suite and save receipt
bernie recipe export 27b-awq --format v2 --from-run <name> --bench <id>    # export schema-2 YAML with bench receipt
bernie recipe export 27b-awq --format v2 --from-run <name> --qualify <id>  # export schema-2 YAML with qualification receipt
bernie recipe plan 27b-awq --variant <name>  # exact env + command (--latest uses mutable tag)
bernie serve 27b-awq                 # start it
bernie attach --scan                 # discover running servers without recording
bernie bench tools                   # list external benchmark harnesses
bernie bench run betterbench --quick # launch a quick external benchmark run
bernie bench runs compare <a> <b>    # compare two saved harness runs
bernie bench --concurrency 1,8       # measure with built-in suite
bernie dash                          # open the 5-menu web dashboard
```

Stop and inspect runs with `bernie ps`, `bernie logs -f`, `bernie stop`.

## Commands

| Command | What it does |
|---|---|
| `bernie` (`status`) | Overview of the host and the next command to type. |
| `up` | The whole path in one command, with one confirmation. |
| `doctor` | Checks GPU access, ROCm, libraries, Python venv, containers, resources, tuning. `--rocm` checks host GPU/ROCm readiness only. `--log`/`--run` explain a failed vLLM log. |
| `hw`, `topo` | GPU inventory; PCIe tree, link classes (PIX/PXB/PHB/SYS), P2P, bandwidth. |
| `attach` | Discover and attach running inference servers (`hix2`, `radiance`, `vllm`, `llama.cpp`, OpenAI-compatible). `attach --scan` lists them without recording. |
| `setup plan\|apply` | Ordered install steps for this host (container default). Never runs `sudo`. |
| `setup report\|log` | The record of the last setup run: every step, its time, its log and the evidence of the venv check. |
| `recipe list\|show\|plan\|validate\|sync\|export` | Schema v1/v2 multi-engine recipes (`vllm`, `hix2`, `radiance`, `llama.cpp`), `--variant`/`--latest`, sync (304 cache) and `--format v2` export (`--bench`, `--qualify`). |
| `serve`, `ps`, `logs`, `stop` | Run recipes (`--variant`, `--latest`) as a container or host process, and track attached servers. |
| `compose` | Write a `compose.yml` for a recipe (Docker and Podman). |
| `tune tunableop\|power` | TunableOp rows for your rocBLAS build; GPU power cap. |
| `bench` | Launch external harnesses (`bench tools`, `bench run`, `bench runs`), run recipe qualification (`bench qualify [--quick] [--export-yaml]`, `list`, `show`), built-in suites (with recipe regression check) and evals. |
| `dash` | Web dashboard with five menus: Dashboard, Host Check, Chat, Benchmarks, and Recipes & Tuning. |
| `mcp` | MCP server for AI agents on stdin and stdout; read-only unless you pass `--allow-write`. See [docs/mcp.md](docs/mcp.md). |

Add `--json` to any command for machine-readable output.

## Blood single-binary build

A pure-Blood single-binary implementation lives under [blood/](blood/) with all
65 `dashboard/web/` assets embedded, a concurrent HTTP/SSE dashboard, background
daemon (`dash start|status|stop`), external bench harnesses, 22 read-only MCP
tools, and full `opengfx1030/recipes` v1/v2 `extends` support:

```bash
make blood-check   # asset freshness, hygiene, check, lint, unit tests
make blood-build   # build bin/bernie-blood
```

See [blood/README.md](blood/README.md) and
[deploy/docker/Dockerfile.blood](deploy/docker/Dockerfile.blood).

## Repository layout

```text
cmd/bernie/        the entry point
internal/          the domain packages, by role: machine, serving, support
dashboard/         the web front end, with its own UI rules
recipes/           the built-in recipes, as YAML
docs/              the spec, the architecture, the package contracts
```

The layers, the table of the directories and the map from a feature to its
package are in [docs/architecture.md](docs/architecture.md) §2. The API of
each package is in [docs/packages.md](docs/packages.md).

## Documentation

- [docs/overview.html](docs/overview.html) — one-page visual tour (open in a browser).
- [docs/install.md](docs/install.md) — install: script, rpm/deb, container image, compose, source.
- [docs/rocm.md](docs/rocm.md) — ROCm on the host: the distributions, the versions, the packages, the loader path.
- [docs/spec.md](docs/spec.md) — the behavior contract: commands, JSON shapes, recipe schema, files.
- [docs/architecture.md](docs/architecture.md) — layers, the layout of the repository, dependency graph, flow of `up`, recipe resolution, run states, data per GPU arch.
- [docs/packages.md](docs/packages.md) — the API of each package.
- [docs/mcp.md](docs/mcp.md) — connect an AI agent (MCP): tools, write gate, client setup.
- [docs/extending.md](docs/extending.md) — where to change what; add a GPU generation.
- [docs/roadmap.md](docs/roadmap.md) — what we build next, and what we decided not to build.
- [dashboard/README.md](dashboard/README.md) — the web UI: tabs, UX rules, files. Also [dashboard/AGENTS.md](dashboard/AGENTS.md) and [dashboard/CONTRIBUTING.md](dashboard/CONTRIBUTING.md).
- [docs/recipes.md](docs/recipes.md) — how to write and share a recipe.
- [CONTRIBUTING.md](CONTRIBUTING.md) — build, test, pull requests.
- [AGENTS.md](AGENTS.md) — rules for AI coding agents working in this repo.
- [gfx1030 wiki](https://blivioniag.github.io/gfx1030-wiki/) — hardware and ROCm background.

## Status

Draft 1. Validated hardware: 8× Radeon PRO V620 + 2× W7800 (Fedora 43,
ROCm 7.14). Recipes come from the
[opengfx1030/vllm-rdna](https://github.com/opengfx1030/vllm-rdna) fork, where
they were benchmarked. Reports from other hosts are welcome: attach
`bernie doctor --json` and `bernie hw --json` to the issue.

## License

Apache-2.0. See [LICENSE](LICENSE).

The design of the dashboard and parts of its markup and CSS come from
[CrispyGinger's vllm-rdna-dash](https://github.com/crispyging/vllm-rdna-dash),
under its Apache-2.0 licence. The list of every third-party source is in
[docs/third-party.md](docs/third-party.md).
