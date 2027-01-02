# bernie (Blood Rewrite)

Pure-Blood rewrite of `bernie` on the `blood-rewrite` branch (`blood 0.0.30`).
Go `main` remains untouched as the reference implementation.

## Dependencies

Only **2** verified pure-Blood dependencies (zero FFI, zero `awslc`, zero external HTTP/MCP stacks):
- `tar`
- `yaml`

All networking, streaming SSE, SHA-256, JSON, gzip, concurrency (`std.tasks.all_n`), and filesystem safety use the Blood standard library.

## Build & Test

Requires Blood `0.0.30` on `PATH` (`~/.blood/bin`).

```bash
scripts/check-blood.sh --build   # hygiene + check + lint + test + build
```

Or via `Makefile`:

```bash
make blood-check
make blood-lint
make blood-test
make blood-build
```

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
bernie-blood bench [run | list | show ID | compare A B | suites | delete ID | qualify [run | list | show ID]] [--json]
bernie-blood dash [serve] [--listen 127.0.0.1:7860] [--web-dir ../dashboard/web] [--token T] [--root R]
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
| Bench & Qualify | `bench.blood`, `bench_qualify.blood`, `bench_jobs.blood` |
| Log Doctor & History | `logdoc.blood`, `telemetry_history.blood` |
| Tuning & Power | `tuning.blood` |
| Fleet & Models | `fleet.blood`, `models.blood` |
| Setup, Flow & Glossary | `setup_flow.blood`, `report_glossary.blood` |
| Dashboard & MCP | `dash_server.blood`, `dash_api.blood`, `mcp_server.blood`, `main.blood` (19 read-only MCP tools) |

## Security Notes

- Never uses `/tmp` (`bernie.support.paths` only).
- Never executes `sudo` (prints single-quoted root commands only).
- Fleet tokens are persisted with `0600` permissions, sent via `0600` `curl -K` scratch files (never `argv`), scrubbed from errors, and never echoed in API/CLI/MCP responses.
- HF cache scanning uses `lstat` no-follow checks, rejects symlinks and non-hex `refs/main` SHAs.
- Bench CSV export sanitizes `Content-Disposition` filenames, neutralizes spreadsheet formula prefixes, and scrubs secrets.
- Redacts secrets in plans, `show --json`, `compose`, share reports, stderr, and persisted URLs.
- Dashboard enforces loopback `Host` validation when `--token` is empty, `HttpOnly; SameSite=Lax` cookie exchange on `GET /?token=`, `X-Bernie: 1` CSRF guard on `POST`/`PUT`/`DELETE`, live chunked SSE on `POST /api/chat`, SSRF guards on `POST /api/smoke`/`POST /api/chat`/`POST /api/bench`/`POST /api/bench/run`/`POST /api/bench/ab`, and loopback-only `Origin` validation on `/mcp`.
- Known single-loop limitation: `POST /api/bench/run` and `POST /api/bench/ab` execute inside the single-threaded dashboard accept loop before returning `202` with the saved job document.
