"use strict";
// Host GPU, access and ROCm checks shown when something needs attention.
const DASH_HOST_CHECK_STEPS = ["hardware", "access", "rocm"];

function dashHostIssues() {
  const doc = dash.onboarding;
  if (!doc || !Array.isArray(doc.steps)) return [];
  return doc.steps.filter((s) => DASH_HOST_CHECK_STEPS.includes(s.id) && s.state !== "done" && s.state !== "skipped");
}

function dashSetupNeeded() {
  const el = h("section.section.dash-setup-needed", { id: "dashboard-setup", hidden: true });
  const lede = h("p.lede");
  const list = h("div.needs-you-list");
  const recheck = h("button", { type: "button" }, "Re-check host");
  el.append(sectionLabel("ROCm & host check"), lede, list, h("div.needs-you-foot", recheck, h("a", { href: "#setup" }, "Full setup page")));
  recheck.addEventListener("click", refresh);

  function update() {
    const missing = dashHostIssues();
    const err = dash.errors && dash.errors["/api/onboarding"];
    if (!dash.onboarding && !err) { el.hidden = true; return; }
    if (!dash.onboarding) {
      el.hidden = false;
      lede.textContent = "The host ROCm checklist could not be read. Re-check the host.";
      put(list, h("div.needs-you-item", h("p.needs-you-summary", err)));
      recheck.className = "primary";
      return;
    }
    if (!missing.length) { el.hidden = true; return; }
    el.hidden = false;
    lede.textContent = "Some host GPU or ROCm checks need attention before running inference engines.";
    recheck.className = "";
    put(list, missing.map(row));
  }

  function row(step) {
    const actions = h("div.dash-needed-actions");
    const rowEl = h("div.needs-you-item", { "data-step": step.id },
      h("div.needs-you-head", statePill(step.state === "blocked" ? "warn" : "todo", step.state === "blocked" ? "needs you" : "check"), h("span.needs-you-title", step.title || step.id)),
      step.summary ? h("p.needs-you-summary", step.summary) : null, actions);
    if ((step.root_commands || []).length) {
      actions.append(h("details.advanced.needs-you-command", h("summary", "Show commands to run as root"),
        h("p.small.muted", "Run these as root in a terminal, then re-check."),
        step.root_commands.map((cmd) => cmdBlock(cmd, "Copy the command"))));
    } else if (step.command) actions.append(cmdBlock(step.command, "Copy the command"));
    return rowEl;
  }

  async function refresh() {
    try { await refreshHost(); } catch {}
    try {
      dash.onboarding = await api("/api/onboarding");
      if (dash.errors) delete dash.errors["/api/onboarding"];
    } catch (e) {
      dash.onboarding = null;
      dash.errors = dash.errors || {};
      dash.errors["/api/onboarding"] = e.message || String(e);
    }
    update();
    if (dash.live.simple) dash.live.simple.hero.update();
  }

  update();
  return { el, update };
}
