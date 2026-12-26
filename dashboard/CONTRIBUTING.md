# Contributing to the dashboard

Thank you for helping. General rules are in
[../CONTRIBUTING.md](../CONTRIBUTING.md). This page adds what is specific to
the dashboard. Read and preserve the [UI/UX contract](README.md#uiux-contract).

## Set up

You need Go 1.26 or later. You do not need Node. You do not need a GPU: the
page shows empty states without one.

```bash
git clone https://github.com/opengfx1030/bernie && cd bernie
make build
./bin/bernie dash          # open http://127.0.0.1:7860
```

The files in `web/` are embedded at build time. After you edit them, run
`make build` again and reload the page.

## Make a change

1. Open an issue or comment on one. Say which tab and which question it
   serves.
2. If the change needs data that the CLI does not give, change the CLI and
   its spec section first (see [../AGENTS.md](../AGENTS.md), "Spec first").
3. Make the smallest change. Use the existing helpers (`h()`, `badge()`,
   `bytes()`, `num()`, `toast()`) and the CSS variables.
4. Run `make check`.
5. Open the page and test the change by hand (list below).
6. Open a pull request. Add a screenshot of each changed tab, light and dark.

## Add a tab

1. Add the question it answers to the table in [README.md](README.md).
2. Add a link with `data-tab="<name>"` and a
   `<section id="tab-<name>" data-tab-panel="<name>">` in `web/index.html`.
3. Add `view<Name>(root)` in `web/views/<name>/`, add its script tag in
   `web/index.html`, and register it in the `views` map in `web/js/boot.js`.
4. Add the endpoint it needs (spec §11, a handler in
   `dashboard/internal/api/`, the route in `dashboard/internal/api/api.go`,
   a test).

## Add a card or a column

Use `h()`. Show the value with its unit and its limit. Show `–` when it is
missing. If the value can be a problem, show the fix next to it.

## Hand test list

Complete the [acceptance checks](README.md#acceptance-checks) for every affected
tab, or all eight when changing the shell/navigation. That contract defines
the required widths, short-window case, themes, modes, data states and
interaction checks. Record what you exercised and what remains unverified
in the pull request; screenshots do not replace working controls.

## Review checklist

A reviewer asks:

- Does the tab still answer one question?
- Does each value exist in the CLI `--json` with the same name?
- Does a problem show its fix and a copy button?
- Is there any `innerHTML`, dependency or network call to another host?
- Is every write guarded, and is every response redacted?
- Is the spec §11 updated?

## UX changes

The [UI/UX contract](README.md#uiux-contract) can change deliberately. Describe
the observed problem and supply screenshots/evidence. Update the contract,
agent guidance and implementation together, not the UI alone.
