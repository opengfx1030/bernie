# Quick start

From a bare Linux host to a model that answers.

## 1. One line, then browser

```bash
curl -fsSL https://raw.githubusercontent.com/opengfx1030/bernie/main/scripts/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
bernie
```

`bernie` (no command) shows the host in one screen and opens the
dashboard in the foreground. The URL is printed, for example
`http://127.0.0.1:7860/`. To reach it from another machine, start
the dashboard on the LAN: `bernie dash --listen 0.0.0.0:7860` (the
URL then carries a token; keep it private).

## 2. Or run the whole path

```bash
bernie up
```

`bernie up` checks the host, builds what is missing, picks the recipe
that fits, starts the server and opens the dashboard. It stops at the
first step that needs root and prints that command: run it as root,
then run `bernie up` again.

```
up: stopped: No AMD GPU is visible to bernie.
  sudo modprobe amdgpu
```

## 3. The dashboard

The dashboard binds to `127.0.0.1:7860` by default; the URL is printed
when it is up. On a host that is not only yours the address carries a
token (`http://host:7860/?token=…`). Keep it to yourself.

The dashboard has five menus:

| Menu | What it shows |
|---|---|
| `Dashboard` (`#dashboard`) | Running engines, live throughput, GPU health, PLX topology (`#dashboard/topology`), and Fleet (`#dashboard/fleet`). |
| `Host Check` (`#check`) | Machine readiness (hardware, GPU access, ROCm, containers, P2P), doctor checks, and redacted host report. |
| `Chat` (`#chat`) | Endpoint picker, one-click smoke test, and streaming prompt tester. |
| `Benchmarks` (`#benchmark`) | External harnesses (BetterBench, LIL Bench, SpecBench, BroodBench, QualityBench), run comparisons, built-in suites, and quality evals. |
| `Recipes & Tuning` (`#recipes`) | Auto-detected engines, multi-engine recipes (`vllm`, `hix2`, `radiance`, `llama.cpp`), inline run logs with failure findings, power caps, and TunableOp profiles. |

`bernie setup report` prints the record of the last setup run: every step,
the time it took, its log, and the evidence of the venv check. On Host Check,
each readiness step shows its state and command:

| The step says | What it means | What you do |
|---|---|---|
| `Needs root` | Only you can fix it | Copy the command, run it as root, press `Re-check host` |
| `Action needed` | Host or config needs work | Run the printed command or use `bernie setup apply` |
| `Running` | It is working now | Check status again after the step finishes |
| `Ready` | It is finished | Nothing |
| `Not needed` | Skipped for this setup | Nothing |
| `Unknown` | Data was not returned | Press `Re-check host` or run `bernie status --steps` |

## 4. Discover, serve and benchmark

Scan for running inference engines without recording them, or attach one:

```bash
bernie attach --scan                  # discover hix2, radiance, vllm, llama.cpp, OpenAI-compatible servers
bernie attach http://127.0.0.1:8000   # attach a running server
```

Launch a built-in recipe (including `vllm` and native `hix2`, `radiance`, or
`llama.cpp` command recipes such as `hix2-serve`, `radiance-serve`, and
`llamacpp-serve`):

```bash
bernie recipe list
bernie recipe plan hix2-serve --set MODEL_PATH=/models/my-model
bernie serve hix2-serve --set MODEL_PATH=/models/my-model
```

Run and compare external benchmark harnesses:

```bash
bernie bench tools
bernie bench run betterbench --quick
bernie bench runs
bernie bench runs compare <base-id> <cand-id>
```

## 5. First success

```bash
bernie smoke
```

It sends one prompt to the server and prints the URL, the model and the answer. Then `bernie bench` (how fast is this host? it prints the time to the first token, the number of tokens and the output speed), `bernie logs <name>` (what is the server saying?) and `bernie stop <name>`.

When something is wrong, the page and the terminal name the command that fixes it: `bernie status --steps`, `bernie status --json`, `bernie doctor`. `bernie --root DIR` reads another host tree (a captured host): use it for a demo or a test. `BERNIE_ROOT=DIR` does the same for a process that cannot take a flag (the MCP server, a service); the CLI, the dashboard and the MCP server all read that tree.
