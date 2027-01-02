# bernie (Blood Implementation)

Pure-Blood single-binary implementation of `bernie` (`blood 0.0.30`).
Go remains available alongside it as the reference build during transition.

## Dependencies

Only **2** verified pure-Blood dependencies (zero FFI, zero `awslc`, zero external HTTP/MCP stacks):
- `tar`
- `yaml`

All networking, streaming SSE, SHA-256, JSON, gzip, concurrency (`std.tasks` + `std.sync.Channel` + `std.sync.Shared`), and filesystem safety use the Blood standard library.

## Single-Binary Web Assets

All 65 files under `dashboard/web/` are gzip-compressed (`mtime=0`, deterministic level 9) and embedded in [blood/web_assets.blood](web_assets.blood) by [scripts/gen-blood-web-assets.py](../scripts/gen-blood-web-assets.py).

- Default `bernie-blood dash` serves the embedded dashboard with zero external files.
- Pass `--web-dir DIR` only when live-reloading assets from disk during UI development.
- `scripts/check-blood.sh` runs `scripts/gen-blood-web-assets.py --check` to prevent stale embedded assets.

## Build & Test

Requires Blood `0.0.30` on `PATH` (`~/.blood/bin`).

```bash
scripts/check-blood.sh --build   # web asset freshness + hygiene + check + lint + 132 tests + build
scripts/test-dash-blood.sh       # 12 live daemon, 0600 token, and embedded-HTML checks
```

Or via `Makefile`:

```bash
make blood-check
make blood-lint
make blood-test
make blood-build
```

Container image: [deploy/docker/Dockerfile.blood](../deploy/docker/Dockerfile.blood).

## CLI Commands

```text
bernie-blood status [--root R] [--json]
bernie-blood version [--json]
bernie-blood hw [--root R] [--json]
bernie-blood topo [--root R] [--json]
bernie-blood doctor [--root R] [--venv V] [--json]
bernie-blood discover [--json]
bernie-blood recipe list [--all] [--json]
bernie-blood recipe show <id> [--json]
bernie-blood recipe validate [--json]
bernie-blood recipe plan <id> [--mode M] [--variant V] [--latest] [--set K=V] [--json]
bernie-blood recipe sync [--source URL] [--json]
bernie-blood recipe export <id> [--qualify ID] [--format v2|env]
bernie-blood serve <id> [--mode M] [--variant V] [--name N] [--venv V] [--engine E] [--set K=V]
bernie-blood ps [--json]
bernie-blood stop [name] [--json]
bernie-blood logs <name> [--tail N] [--findings] [--json]
bernie-blood attach <url> [--name N] [--model M] [--json]
bernie-blood compose <id> [--variant V] [--set K=V]
bernie-blood smoke [url] [--model M] [--json]
bernie-blood chat <prompt> [--url U] [--model M] [--max-tokens N] [--json]
bernie-blood config [show | set <key> <value> | unset <key>] [--json]
bernie-blood connect [openai|opencode|openwebui] [--name N] [--url U] [--model M] [--json]
bernie-blood models [--json]
bernie-blood setup [--root R] [--json]
bernie-blood fleet [list | add <name> <url> [--token T] | remove <name>] [--json]
bernie-blood up [recipe] [--root R] [--mode M] [--variant V] [--set K=V] [--json]
bernie-blood tune [status | power [status | set W | apply [--file F] | units]] [--json]
bernie-blood bench [tools | run [TOOL] | runs [list|show|logs|compare|delete] | ab URL_A URL_B | list | show ID | compare A B | suites | delete ID | qualify [run | list | show ID]] [--json]
bernie-blood dash [start | status | stop | serve] [--listen 127.0.0.1:7860] [--host] [--token T | --token-file F] [--rotate-token] [--show-token] [--web-dir DIR] [--root R]
bernie-blood mcp [--root R]
```

## Modules

| Area | Files |
|---|---|
| Support | `support_paths.blood`, `support_config.blood`, `support_redact.blood`, `support_netx.blood` |
| Machine | `machine_devices.blood`, `machine_gpu.blood`, `machine_topo.blood`, `machine_host.blood` |
| Readiness | `doctor.blood` |
| Recipes v1/v2 | `recipe_types.blood`, `recipe_parse.blood`, `recipe_validate.blood`, `recipe_fit_plan.blood`, `recipe_sync.blood`, `recipe_export.blood` |
| Engines | `engines_discover.blood`, `engines_metrics.blood` |
| Streaming HTTP | `http_stream.blood` |
| Runner | `runner_types.blood`, `runner.blood` |
| Bench, Harnesses & Qualify | `bench.blood`, `bench_qualify.blood`, `bench_jobs.blood`, `bench_harness.blood` |
| Log Doctor & History | `logdoc.blood`, `telemetry_history.blood` |
| Tuning & Power | `tuning.blood` |
| Fleet & Models | `fleet.blood`, `models.blood` |
| Setup, Flow & Glossary | `setup_flow.blood`, `report_glossary.blood` |
| Embedded Assets | `web_assets.blood` (65 gzip+base64 files) |
| Dashboard, Service & MCP | `dash_server.blood`, `dash_api.blood`, `dash_svc.blood`, `mcp_server.blood`, `main.blood` (22 read-only MCP tools) |

## Concurrency & Live Architecture

- `serve_dashboard_opts` runs a bounded 8-worker HTTP pool (`std.sync.Channel<std.os.Fd>`) inside `std.tasks.scope(max_concurrency = 32)` with a frozen shareable `std.sys.Env.Fixed(std.sys.Env.snapshot())` layer.
- A background ticker task updates the `Shared<Mutex<HistoryRing>>` telemetry buffer every 2 seconds.
- `POST /api/bench/run`, `POST /api/bench/ab`, and `POST /api/harness/runs` enqueue work onto a dedicated background job queue and return `202 Accepted` immediately.
- Non-blocking client sockets use bounded `WouldBlock` retry loops (`5s` read deadline, `15s` write deadline) for reliable WAN / NetBird delivery, and switch to blocking mode for live chunked SSE chat streams.
- `dash start` creates `<state>/dashboard/` with mode `0700`, writes `token` and `startup.json` with mode `0600` under `umask 077`, and passes the token to the detached child via `--token-file` (never `argv`).

## Security Notes

- Never uses `/tmp` (`bernie.support.paths` only).
- Never executes `sudo` (prints single-quoted root commands only).
- Fleet tokens are persisted with `0600` permissions, sent via `0600` `curl -K` scratch files (never `argv`), scrubbed from errors, and never echoed in API/CLI/MCP responses.
- HF cache scanning uses `lstat` no-follow checks, rejects symlinks and non-hex `refs/main` SHAs.
- Harness store resolves run IDs safely, deletes using validated `real_id`, confines `read_logs_in` to the run directory, and scrubs `output.log` on write and read.
- `support_netx.is_loopback` rejects `@` userinfo and backslashes in URL authority segments.
- Bench CSV export sanitizes `Content-Disposition` filenames, neutralizes spreadsheet formula prefixes, and scrubs secrets.
- Redacts secrets in plans, `show --json`, `compose`, share reports, stderr, and persisted URLs.
- Dashboard enforces loopback `Host` validation when `--token` is empty, `HttpOnly; SameSite=Lax` cookie exchange on `GET /?token=`, `X-Bernie: 1` CSRF guard on `POST`/`PUT`/`DELETE`, live chunked SSE on `POST /api/chat`, SSRF guards on `POST /api/smoke`/`POST /api/chat`/`POST /api/bench`/`POST /api/bench/run`/`POST /api/bench/ab`/`POST /api/harness/runs`, and loopback-only `Origin` validation on `/mcp`.

## Verified Hardware

Verified on `par1-cs25` (8× `gfx1030` Radeon PRO V620 29 GiB, 28/28 same-switch PIX P2P, ROCm 7.14.1, 503.5 GiB RAM):
- `doctor` exit `0` (9 checks, 0 failures)
- `models`: 28 cached HF repos detected
- `recipe sync`: 59 community recipes synced (`vllm`, `radiance`, `hix2`, 0 errors)
- `recipe list`: 57 fitting recipes (`vllm: 45, hix2: 7, radiance: 5`, 0 errors)
- `recipe plan`: verified across `vllm`, `radiance`, and `hix2` with GPU selection and `exec.argv`
- `bench tools`: detected `betterbench`, `qualitybench`, and `broodbench` on host `PATH`
