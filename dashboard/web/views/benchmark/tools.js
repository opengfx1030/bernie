"use strict";
// External benchmark harness runner and stored-run visualizer (BetterBench,
// LIL Bench, SpecBench, BroodBench, QualityBench and custom YAML harnesses).

function benchToolsPanel() {
  const el = h("section.section", sectionLabel("External harnesses"));
  const toolsBox = h("div.bench-tools-box");
  const runsBox = h("div.bench-runs-box");
  const detailBox = h("div.harness-detail", { hidden: true });
  const cmpSection = h("div.harness-compare", { hidden: true });
  const baseSel = h("select", { id: "harness-cmp-base", "aria-label": "Baseline harness run" });
  const candSel = h("select", { id: "harness-cmp-cand", "aria-label": "Candidate harness run" });
  const cmpBtn = h("button.small", { type: "button" }, "Compare");
  const cmpBox = h("div.harness-cmp-out");
  put(cmpSection, sectionLabel("Compare harness runs"),
    h("div.bench-pickers",
      h("label", { for: "harness-cmp-base" }, "Baseline"), baseSel,
      h("label", { for: "harness-cmp-cand" }, "Candidate"), candSel,
      cmpBtn),
    cmpBox);

  const quickInput = h("input", { type: "checkbox", id: "harness-quick" });
  const tagInput = h("input.harness-tag", { type: "text", id: "harness-tag", placeholder: "optional tag", "aria-label": "Run tag" });
  const targetSel = h("select", { id: "harness-target", "aria-label": "Target server" },
    h("option", { value: "" }, "Auto (active server)"));
  const refreshBtn = h("button.small", { type: "button" }, "Refresh");
  const controls = h("div.bench-pickers.harness-toolbar",
    h("label", { for: "harness-quick" }, quickInput, " Quick mode"),
    h("label", { for: "harness-target" }, "Target"), targetSel,
    h("label", { for: "harness-tag" }, "Tag"), tagInput,
    refreshBtn);
  const intro = h("p.small.muted",
    "Run BetterBench, LIL Bench, SpecBench, BroodBench, or QualityBench against the active server and compare runs side by side.");
  const body = h("div.card.bench-card", intro, controls, toolsBox, runsBox, detailBox, cmpSection);
  el.append(body);

  let tools = [];
  let runs = [];
  let servers = [];
  let openRunID = "";
  let kindFilter = "";

  const kindSeg = h("div.segmented-control", { role: "group", "aria-label": "Filter stored harness runs by kind" });
  const kindBtns = [["", "All"], ["speed", "Speed"], ["spec", "Spec"], ["quality", "Quality"]].map(([val, label]) => {
    const b = h("button", { type: "button", "aria-pressed": String(val === kindFilter) }, label);
    b.addEventListener("click", () => {
      kindFilter = val;
      for (const [k, btn] of kindBtns) btn.setAttribute("aria-pressed", String(k === kindFilter));
      paint();
    });
    return [val, b];
  });
  for (const [, b] of kindBtns) kindSeg.append(b);

  const runOptLabel = (r) => (r.tag ? r.tag + " · " : "") + (r.tool_name || r.tool) + " · " + r.id.slice(0, 12);

  async function load() {
    try {
      const [td, rd, sr] = await Promise.all([
        api("/api/harness/tools"),
        api("/api/harness/runs"),
        api("/api/runs").catch(() => []),
      ]);
      tools = (td && td.tools) || [];
      runs = (rd && rd.runs) || [];
      servers = runsOf(sr).filter((r) => r && r.state !== "exited" && r.port);
      paint();
    } catch (e) {
      put(toolsBox, benchFailed("External harnesses could not be loaded.", e, load));
    }
  }

  function closeDetail() {
    openRunID = "";
    detailBox.hidden = true;
    put(detailBox, null);
  }

  function paint() {
    const busy = runs.some((r) => r.status === "running");
    const prevTarget = targetSel.value;
    put(targetSel,
      h("option", { value: "" }, "Auto (active server)"),
      servers.map((r) => {
        const url = runURL(r);
        return h("option", { value: url }, [r.name || r.engine || "server", r.model || "", url].filter(Boolean).join(" · "));
      }));
    targetSel.value = servers.some((r) => runURL(r) === prevTarget) ? prevTarget : "";
    if (!tools.length) {
      put(toolsBox, h("p.small.muted", "No external harnesses configured."));
    } else {
      const tbl = h("table.table",
        h("thead", h("tr", h("th", "Tool"), h("th", "Kind"), h("th", "Status"), h("th", "Action"))),
        h("tbody", tools.map((t) => {
          const btn = h("button.small", { type: "button", disabled: !t.available || busy },
            t.available ? "Run" : "Missing");
          btn.addEventListener("click", () => start(t.id, btn));
          return h("tr",
            h("td", h("b", t.name), h("div.small.muted", t.description || t.id)),
            h("td", t.kind || "–"),
            h("td", statePill(t.available ? "ok" : "skip", t.available ? "ready" : "missing"),
              h("div.small.muted", t.available ? (t.resolved_bin || "") : (t.install_hint || ""))),
            h("td", btn));
        })));
      put(toolsBox, h("div.scroll", tbl));
    }

    if (!runs.length) {
      closeDetail();
      cmpSection.hidden = true;
      put(cmpBox, null);
      put(runsBox, emptyState("No stored harness runs yet.",
        "Run an external benchmark above or from the CLI to store and chart results here.",
        "bernie bench run betterbench --quick"));
      return;
    }
    if (openRunID && !runs.some((r) => r.id === openRunID)) closeDetail();
    const shown = kindFilter ? runs.filter((r) => r.kind === kindFilter) : runs;
    if (!shown.length) {
      put(runsBox, sectionLabel("Stored harness runs"), kindSeg,
        h("p.small.muted", "No " + kindFilter + " harness runs yet."));
    } else {
      const rtbl = h("table.table",
        h("thead", h("tr", h("th", "Run"), h("th", "Tool"), h("th", "Model"), h("th", "Status"), h("th", "Summary"), h("th", "Action"))),
        h("tbody", shown.map((r) => {
          const pillKind = r.status === "done" ? "ok" : r.status === "running" ? "running" : r.status === "cancelled" ? "warn" : "fail";
          const act = h("button.small", { type: "button" }, r.status === "running" ? "Cancel" : "Delete");
          act.addEventListener("click", () => (r.status === "running" ? cancel(r.id) : remove(r.id)));
          const detail = h("button.small", { type: "button" }, openRunID === r.id ? "Hide" : "Details");
          detail.addEventListener("click", () => inspect(r.id));
          const summary = r.summary && r.summary.headline ? r.summary.headline : (r.error || "–");
          return h("tr",
            h("td", h("code", r.id.slice(0, 18)), r.tag ? h("div.small.muted", r.tag) : null),
            h("td", r.tool_name || r.tool),
            h("td", r.model || "–"),
            h("td", statePill(pillKind, r.status), r.duration_s ? h("div.small.muted", num(r.duration_s, 1) + " s") : null),
            h("td", summary),
            h("td", detail, " ", act));
        })));
      put(runsBox, sectionLabel("Stored harness runs"), kindSeg, rtbl);
    }

    const done = runs.filter((r) => r.status === "done");
    if (done.length >= 2) {
      const prevA = baseSel.value, prevB = candSel.value;
      put(baseSel, done.map((r) => h("option", { value: r.id }, runOptLabel(r))));
      put(candSel, done.map((r) => h("option", { value: r.id }, runOptLabel(r))));
      const keepA = done.some((r) => r.id === prevA);
      const keepB = done.some((r) => r.id === prevB);
      let nextA = keepA ? prevA : done[1].id;
      let nextB = keepB ? prevB : done[0].id;
      if (nextA === nextB) {
        const alt = done.find((r) => r.id !== nextA);
        if (alt) nextB = alt.id;
      }
      baseSel.value = nextA;
      candSel.value = nextB;
      if ((prevA && !keepA) || (prevB && !keepB)) put(cmpBox, null);
      cmpSection.hidden = false;
    } else {
      put(baseSel, null);
      put(candSel, null);
      cmpSection.hidden = true;
      put(cmpBox, null);
    }
  }

  async function start(toolID, btn) {
    btn.disabled = true;
    try {
      const body = { tool: toolID, quick: quickInput.checked };
      const target = targetSel.value;
      if (target) {
        const hit = servers.find((r) => runURL(r) === target);
        body.url = target;
        if (hit && hit.model) body.model = hit.model;
      }
      const tag = tagInput.value.trim();
      if (tag) body.tag = tag;
      await api("/api/harness/runs", { method: "POST", body: body });
      toast("Started " + toolID + ".", true);
      await load();
    } catch (e) {
      toast("Start failed: " + (e.message || e), false);
      btn.disabled = false;
    }
  }

  async function cancel(id) {
    try {
      await api("/api/harness/runs/" + encodeURIComponent(id) + "/cancel", { method: "POST", body: {} });
      toast("Cancel requested.", true);
      await load();
    } catch (e) {
      toast("Cancel failed: " + (e.message || e), false);
    }
  }

  async function remove(id) {
    try {
      await api("/api/harness/runs/" + encodeURIComponent(id), { method: "DELETE" });
      if (openRunID === id) closeDetail();
      toast("Deleted run.", true);
      await load();
    } catch (e) {
      toast("Delete failed: " + (e.message || e), false);
    }
  }

  async function inspect(id) {
    if (openRunID === id) {
      closeDetail();
      paint();
      return;
    }
    openRunID = id;
    detailBox.hidden = false;
    put(detailBox, loading("Loading run details…"));
    paint();
    try {
      const doc = await api("/api/harness/runs/" + encodeURIComponent(id));
      if (openRunID !== id) return;
      const closeBtn = h("button.small", { type: "button" }, "Close");
      closeBtn.addEventListener("click", () => { closeDetail(); paint(); });
      const title = (doc.run && (doc.run.tool_name || doc.run.tool) || "Run") + " · " + id.slice(0, 18);
      put(detailBox, h("div.harness-detail-head", h("b", title), closeBtn), harnessRunViz(doc.run, doc.lines));
    } catch (e) {
      if (openRunID !== id) return;
      put(detailBox, h("p.small.err", String(e.message || e)));
    }
  }

  async function compare() {
    const a = baseSel.value, b = candSel.value;
    if (!a || !b || a === b) {
      put(cmpBox, h("p.small.muted", "Pick two different runs to compare."));
      return;
    }
    cmpBtn.disabled = true;
    put(cmpBox, loading("Comparing runs…"));
    try {
      const cmp = await api("/api/harness/compare?a=" + encodeURIComponent(a) + "&b=" + encodeURIComponent(b));
      put(cmpBox, harnessCompareView(cmp));
    } catch (e) {
      put(cmpBox, h("p.small.err", "Comparison failed: " + String(e.message || e)));
    }
    cmpBtn.disabled = false;
  }

  cmpBtn.addEventListener("click", compare);
  refreshBtn.addEventListener("click", load);
  load();
  return el;
}
