"use strict";
// External benchmark harness runner and stored-run visualizer (BetterBench,
// LIL Bench, SpecBench, BroodBench, QualityBench and custom YAML harnesses).

function benchToolsPanel() {
  const el = h("section.section", sectionLabel("External harnesses"));
  const toolsBox = h("div.bench-tools-box");
  const runsBox = h("div.bench-runs-box");
  const quickInput = h("input", { type: "checkbox", id: "harness-quick" });
  const refreshBtn = h("button.small", { type: "button" }, "Refresh");
  const controls = h("div.bench-pickers",
    h("label", { for: "harness-quick" }, quickInput, " Quick mode"),
    refreshBtn);
  const body = h("div.card.bench-card", controls, toolsBox, runsBox);
  el.append(body);

  let tools = [];
  let runs = [];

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
      put(runsBox, h("p.small.muted", "No stored harness runs yet."));
      return;
    }
    const rtbl = h("table.table",
      h("thead", h("tr", h("th", "Run"), h("th", "Tool"), h("th", "Model"), h("th", "Status"), h("th", "Summary"), h("th", "Action"))),
      h("tbody", runs.map((r) => {
        const pillKind = r.status === "done" ? "ok" : r.status === "running" ? "running" : r.status === "cancelled" ? "warn" : "fail";
        const act = r.status === "running"
          ? h("button.small", { type: "button", onclick: () => cancel(r.id) }, "Cancel")
          : h("button.small", { type: "button", onclick: () => remove(r.id) }, "Delete");
        const detail = h("button.small", { type: "button", onclick: () => inspect(r.id, detailOut) }, "Details");
        const detailOut = h("div.small.muted");
        const summary = r.summary && r.summary.headline ? r.summary.headline : (r.error || "–");
        return h("tr",
          h("td", h("code", r.id.slice(0, 18))),
          h("td", r.tool_name || r.tool),
          h("td", r.model || "–"),
          h("td", statePill(pillKind, r.status), r.duration_s ? h("div.small.muted", num(r.duration_s, 1) + " s") : null),
          h("td", summary, detailOut),
          h("td", detail, " ", act));
      })));
    put(runsBox, sectionLabel("Stored harness runs"), rtbl);
  }

  async function start(toolID, btn) {
    btn.disabled = true;
    try {
      await api("/api/harness/runs", { method: "POST", body: { tool: toolID, quick: quickInput.checked } });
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
      toast("Deleted run.", true);
      await load();
    } catch (e) {
      toast("Delete failed: " + (e.message || e), false);
    }
  }

  async function inspect(id, out) {
    try {
      const doc = await api("/api/harness/runs/" + encodeURIComponent(id));
      const rows = (doc.run && doc.run.summary && doc.run.summary.rows) || [];
      const lines = (doc.lines || []).slice(-12);
      const kids = [];
      if (rows.length) {
        kids.push(h("table.table",
          h("thead", h("tr", h("th", "Group"), h("th", "Decode"), h("th", "Agg"), h("th", "Prefill"), h("th", "Accept%"))),
          h("tbody", rows.map((row) => h("tr",
            h("td", row.group),
            h("td", row.decode_tok_s != null ? num(row.decode_tok_s, 1) : "–"),
            h("td", row.agg_tok_s != null ? num(row.agg_tok_s, 1) : "–"),
            h("td", row.prefill_tok_s != null ? num(row.prefill_tok_s, 0) : "–"),
            h("td", row.accept_pct != null ? num(row.accept_pct, 1) : (row.extra || "–")))))));
      }
      if (lines.length) kids.push(h("pre.log-lines", lines.join("\n")));
      put(out, kids.length ? kids : h("p.small.muted", "No rows or log output yet."));
    } catch (e) {
      put(out, h("p.small", String(e.message || e)));
    }
  }

  refreshBtn.addEventListener("click", load);
  load();
  return el;
}
