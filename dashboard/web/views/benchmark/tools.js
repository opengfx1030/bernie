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
  const refreshBtn = h("button.small", { type: "button" }, "Refresh");
  const controls = h("div.bench-pickers",
    h("label", { for: "harness-quick" }, quickInput, " Quick mode"),
    h("label", { for: "harness-tag" }, "Tag"), tagInput,
    refreshBtn);
  const body = h("div.card.bench-card", controls, toolsBox, runsBox, detailBox, cmpSection);
  el.append(body);

  let tools = [];
  let runs = [];
  let openRunID = "";

  const runOptLabel = (r) => (r.tag ? r.tag + " · " : "") + (r.tool_name || r.tool) + " · " + r.id.slice(0, 12);

  async function load() {
    try {
      const [td, rd] = await Promise.all([api("/api/harness/tools"), api("/api/harness/runs")]);
      tools = (td && td.tools) || [];
      runs = (rd && rd.runs) || [];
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
      put(toolsBox, tbl);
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
    const rtbl = h("table.table",
      h("thead", h("tr", h("th", "Run"), h("th", "Tool"), h("th", "Model"), h("th", "Status"), h("th", "Summary"), h("th", "Action"))),
      h("tbody", runs.map((r) => {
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
    put(runsBox, sectionLabel("Stored harness runs"), rtbl);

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
      cmpSection.hidden = true;
      put(cmpBox, null);
    }
  }

  async function start(toolID, btn) {
    btn.disabled = true;
    try {
      const body = { tool: toolID, quick: quickInput.checked };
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
