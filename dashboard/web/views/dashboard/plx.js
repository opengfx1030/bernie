"use strict";
// Inline PCIe/PLX & P2P links section and collapsible Fleet section for Dashboard.

function dashPLXSection() {
  const summary = h("div.row");
  const matrixBox = h("div");
  const treeBox = h("div");
  const checkBox = h("div");
  const bwBox = h("div");
  const pairBox = h("div");
  const recheckBtn = h("button.small", { type: "button" }, "Re-check links");
  const card = h("div.card",
    cardHead("Direct copy matrix", "/api/topo", recheckBtn),
    summary,
    h("div.scroll", matrixBox),
    h("details.advanced", h("summary", "PCIe / PLX switch tree"), treeBox),
    h("details.advanced", h("summary", "P2P readiness checklist"), checkBox),
    h("details.advanced", h("summary", "Measured transfer speed"), bwBox),
    h("details.advanced", h("summary", "Every GPU pair"), pairBox));
  const el = h("section.section", { id: "dashboard-topology", "data-section": "topology" },
    sectionLabel("PCIe / PLX & P2P links"), card);
  let data = null, check = null;
  const errs = {};

  function syncTopoGlobal() {
    if (typeof topo === "undefined" || !topo) return;
    topo.data = data;
    topo.check = check;
    topo.errors = topo.errors || {};
    if (errs["/api/topo"]) topo.errors["/api/topo"] = errs["/api/topo"];
    else delete topo.errors["/api/topo"];
    if (errs["/api/topo/check"]) topo.errors["/api/topo/check"] = errs["/api/topo/check"];
    else delete topo.errors["/api/topo/check"];
  }

  function paint() {
    const nodes = (data && data.nodes) || [];
    const pairs = (data && data.pairs) || [];
    const direct = pairs.filter((p) => p.p2p).length;
    const expected = nodes.length > 1 ? nodes.length * (nodes.length - 1) / 2 : 0;
    const pairText = !data ? "Topology unavailable"
      : nodes.length < 2 ? (nodes.length ? "Single GPU detected · no P2P pairs" : "No GPUs detected")
        : direct + " / " + expected + " direct P2P pairs";
    const sum = (check && check.summary) || {};
    const hasCheck = !!(check && Array.isArray(check.checklist) && check.checklist.length);
    const kind = !hasCheck ? "skip" : sum.fail ? "fail" : sum.warn ? "warn" : sum.skip ? "skip" : "ok";
    const word = { ok: "Ready", warn: "Needs review", fail: "Blocked", skip: "Unverified" }[kind];
    put(summary, h("span.small.muted", pairText), statePill(kind, word));

    if (errs["/api/topo"]) {
      const errEl = failed({ message: errs["/api/topo"], path: "/api/topo" });
      put(matrixBox, errEl);
      put(treeBox, failed({ message: errs["/api/topo"], path: "/api/topo" }));
      put(pairBox, failed({ message: errs["/api/topo"], path: "/api/topo" }));
    } else {
      put(matrixBox, topoMatrix(data));
      put(treeBox, topoTree(data));
      put(pairBox, topoPairTable(data));
    }
    put(checkBox, errs["/api/topo/check"]
      ? failed({ message: errs["/api/topo/check"], path: "/api/topo/check" })
      : topoChecklist(check));
    put(bwBox, topoBandwidth(data));
  }

  async function load() {
    const read = async (path, assign) => {
      try { assign(await api(path)); delete errs[path]; }
      catch (e) { assign(null); errs[path] = (e && e.message) || String(e); }
    };
    put(summary, h("span.small.muted", "Reading PCIe / PLX links…"));
    await Promise.all([
      read("/api/topo", (v) => { data = v; }),
      read("/api/topo/check", (v) => { check = v; }),
    ]);
    syncTopoGlobal();
    paint();
  }

  recheckBtn.addEventListener("click", async () => {
    recheckBtn.disabled = true;
    recheckBtn.textContent = "Checking…";
    try {
      try { await refreshHost(); } catch { /* best-effort cache drop */ }
      await load();
    } finally {
      recheckBtn.disabled = false;
      recheckBtn.textContent = "Re-check links";
    }
  });

  return { el, load };
}

function dashFleetSection() {
  const body = h("div", h("p.small.muted", "Open to read configured peer hosts."));
  const det = h("details.advanced", h("summary", "Fleet (other hosts)"), body);
  const el = h("section.section", { id: "dashboard-fleet", "data-section": "fleet" },
    sectionLabel("Fleet (other hosts)"), det);
  let loaded = false;

  async function load() {
    if (typeof viewFleet !== "function") {
      put(body, emptyState("Fleet view is unavailable.",
        "Run bernie fleet list to inspect configured peer hosts.", "bernie fleet list"));
      return;
    }
    loaded = true;
    await viewFleet(body);
    for (const btn of body.querySelectorAll("button.primary")) btn.classList.remove("primary");
  }

  det.addEventListener("toggle", () => {
    if (det.open && !loaded) load();
  });

  return { el, load };
}
