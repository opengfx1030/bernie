"use strict";
// The panel that attaches an inference server bernie did not start: one found
// on this host (hix2, radiance, strata, tensorfold, vLLM, llama.cpp,
// OpenAI-compatible) or one on another host (spec §8.4, §8.5).

/** dashEngineLabel maps an engine id to its display name. */
function dashEngineLabel(eng) {
  return {
    hix2: "hix2",
    radiance: "radiance",
    strata: "Strata",
    tensorfold: "TensorFold",
    vllm: "vLLM",
    "llama.cpp": "llama.cpp",
  }[eng] || "Inference engine";
}

/** dashRunSourceLabel returns an honest label describing where a run came from. */
function dashRunSourceLabel(run) {
  if (!run) return "";
  if (run.discovered) {
    if (run.source === "docker") return run.container ? "Docker · " + run.container : "Docker";
    if (run.source === "podman") return run.container ? "Podman · " + run.container : "Podman";
    if (run.source === "process") return run.pid ? "Host process · PID " + run.pid : "Host process";
    let port = run.port;
    if (!port && run.url) {
      try { port = new URL(run.url).port; } catch (e) { /* keep empty */ }
    }
    return port ? "Auto-detected · port " + port : "Auto-detected";
  }
  if (run.foreign) {
    const remote = typeof runRemote === "function"
      ? runRemote(run)
      : !/^(127\.|localhost$|::1$|0\.0\.0\.0$|$)/.test(run.host || "");
    return "Attached server" + (remote ? " on " + run.host : "");
  }
  return run.mode === "container"
    ? (run.engine || "Container") + " deployment"
    : run.mode === "host" ? "Host process" : "Deployment not recorded";
}

/** dashLiveEnginesStrip renders selectable chips for all live engines. */
function dashLiveEnginesStrip() {
  const el = h("div.dash-engines-strip", { hidden: true, role: "group", "aria-label": "Live inference engines" });
  const chips = new Map();
  let orderKey = "";
  const badgeText = (r) => {
    if (r.discovered) return r.source === "docker" ? "docker" : r.source === "podman" ? "podman" : r.source === "process" ? "host" : "port";
    return r.foreign ? "attached" : "managed";
  };
  const rateText = (r) => {
    if (r.state === "running" && r.gen_tok_s != null) {
      if (r.gen_tok_s === 0 && r.stats && r.stats.requests_running === 0 && !r.stats.requests_waiting) return "idle";
      return num(r.gen_tok_s) + " tok/s";
    }
    return r.state === "running" ? "idle" : "starting";
  };
  const update = (runs, selectedName) => {
    const live = Array.isArray(runs) ? runs.filter((r) => r && r.state !== "exited") : [];
    el.hidden = live.length < 1;
    if (!live.length) return;
    const key = live.map((r) => r.name).join("\n");
    if (key !== orderKey) {
      orderKey = key;
      chips.clear();
      el.replaceChildren(...live.map((r) => {
        const engEl = h("span.dash-engine-chip-eng");
        const modelEl = h("span.dash-engine-chip-name");
        const tagEl = h("span.dash-engine-chip-tag");
        const rateEl = h("span.dash-engine-chip-rate");
        const btn = h("button.dash-engine-chip", { type: "button", "aria-pressed": "false" }, engEl, modelEl, tagEl, rateEl);
        btn.addEventListener("click", () => {
          dashPickRun(r.name);
          dashUpdateSimple();
        });
        chips.set(r.name, { btn, engEl, modelEl, tagEl, rateEl });
        return btn;
      }));
    }
    for (const r of live) {
      const c = chips.get(r.name);
      if (!c) continue;
      const engName = dashEngineLabel(r.engine || (r.stats && r.stats.engine) || r.server_engine || "");
      const modelName = (r.plan && (r.plan.served_name || r.plan.model)) || r.model || r.name;
      const tag = badgeText(r);
      const rate = rateText(r);
      c.btn.setAttribute("aria-pressed", String(r.name === selectedName));
      if (c.engEl.textContent !== engName) c.engEl.textContent = engName;
      if (c.modelEl.textContent !== modelName) c.modelEl.textContent = modelName;
      if (c.tagEl.textContent !== tag) c.tagEl.textContent = tag;
      if (c.rateEl.textContent !== rate) c.rateEl.textContent = rate;
    }
  };
  return { el, update };
}

// These are recorded launch settings, never inferred from GPU count or model name.
function dashEngineConfig() {
  const el = h("div.dash-engine-config");
  const source = h("p.dash-engine-source");
  const facts = h("dl.dash-engine-facts");
  const labels = ["Parallelism", "Context limit", "Precision", "Quantization"].map((label) => {
    const row = factRow(label, "–");
    facts.append(row);
    return { dt: row.querySelector("dt"), dd: row.querySelector("dd") };
  });
  el.append(source, facts);
  return { el, update: (run, eng, agg) => {
    el.hidden = !run;
    const plan = run && run.plan;
    const live = !plan ? dashLiveFacts(eng, agg) : null;
    facts.hidden = !plan && !live;
    if (live) {
      source.textContent = live.source;
      labels.forEach((l, i) => {
        if (l.dt.textContent !== live.labels[i]) l.dt.textContent = live.labels[i];
        if (l.dd.textContent !== live.values[i]) l.dd.textContent = live.values[i];
      });
      return;
    }
    const defs = ["Parallelism", "Context limit", "Precision", "Quantization"];
    source.textContent = plan && plan.model ? "Model source · " + plan.model
      : "Model source and launch configuration were not recorded for this server.";
    const args = plan && Array.isArray(plan.args) ? plan.args : [];
    const option = (name) => {
      const flag = "--" + name;
      for (let i = 0; i < args.length; i++) {
        if (args[i] === flag && args[i + 1] && !args[i + 1].startsWith("--")) return args[i + 1];
        if (args[i].startsWith(flag + "=")) return args[i].slice(flag.length + 1);
      }
      return null;
    };
    const tp = option("tensor-parallel-size"), pp = option("pipeline-parallel-size"), context = option("max-model-len");
    const readings = [[tp ? "TP " + tp : "", pp ? "PP " + pp : ""].filter(Boolean).join(" · "),
      context && Number.isFinite(Number(context)) ? num(Number(context), 0) + " tokens" : context,
      option("dtype"), option("quantization")];
    readings.forEach((reading, i) => {
      const value = reading || "Not recorded";
      if (labels[i].dt.textContent !== defs[i]) labels[i].dt.textContent = defs[i];
      if (labels[i].dd.textContent !== value) labels[i].dd.textContent = value;
    });
  } };
}

/** dashAttachPanel is the "Use a server that is already running" panel. */
function dashAttachPanel(onAttach) {
  const attachURL = h("input", { inputmode: "url", placeholder: "http://chardis:8000", "aria-label": "Address of the running inference server" });
  const attachBtn = h("button", { type: "submit" }, "Attach");
  const attachForm = h("form.dash-attach-form", attachURL, attachBtn);
  const found = h("div.dash-found");
  const attach = h("details.dash-attach", h("summary", "Use a server that is already running"), found, attachForm);
  // Opening the panel scans this host for inference servers bernie does not know yet.
  attach.addEventListener("toggle", async () => {
    if (!attach.open) return;
    put(found, h("p.small.muted", "Looking for inference servers on this host…"));
    let doc = null;
    try { doc = await api("/api/discover"); } catch (e) { put(found, h("p.small.muted", "The scan failed: " + (e.message || e))); return; }
    const free = (doc.servers || []).filter((f) => f.healthy && !f.run);
    put(found, h("p.small.muted", free.length ? "Found on this host:" : "No other inference server answers on this host. Enter the address of one on another host."),
      ...free.map((f) => {
        const label = ["Attach " + f.url, f.engine || "", f.model || "", f.metrics ? "" : "no /metrics"].filter(Boolean).join(" · ");
        const b = h("button", { type: "button" }, label);
        b.addEventListener("click", () => {
          attachURL.value = f.url;
          attachURL.dataset.name = serverSlug(f);
          attachForm.requestSubmit();
        });
        return b;
      }));
  });
  // An attached server is named after its host: chardis for http://chardis:8000.
  const attachName = (raw) => {
    let host = "";
    try { host = new URL(raw.includes("://") ? raw : "http://" + raw).hostname; } catch (e) { /* the server checks the address */ }
    const name = /^\d+$/.test(raw.trim()) ? "" : host.toLowerCase().replace(/[^a-z0-9._-]+/g, "-").replace(/^[^a-z0-9]+/, "");
    return !name || /^(127\.|localhost$)/.test(name) ? "attached" : name;
  };
  attachForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    attachBtn.disabled = true;
    try {
      const res = await api("/api/attach", { method: "POST", body: { url: attachURL.value.trim(), name: attachURL.dataset.name || attachName(attachURL.value) } });
      toast(res.note, true);
      attachURL.value = attachURL.dataset.name = "";
      attach.open = false;
      if (typeof onAttach === "function") await onAttach();
      else if (typeof dashLoad === "function") await dashLoad();
    } catch (err) { toast("Attach failed: " + (err.message || err)); } finally { attachBtn.disabled = false; }
  });
  return attach;
}

function dashLiveFacts(eng, agg) {
  if (!agg) return null;
  if (eng === "hix2") {
    const kv = agg.kvBlocksTotal > 0 && agg.kvBlocksFree != null
      ? num(agg.kvBlocksTotal - agg.kvBlocksFree, 0) + " / " + num(agg.kvBlocksTotal, 0) : "–";
    const steps = [
      agg.decodeSteps != null ? num(agg.decodeSteps, 0) + " dec" : "",
      agg.raggedSteps ? num(agg.raggedSteps, 0) + " ragged" : "",
      agg.megaSteps ? num(agg.megaSteps, 0) + " mega" : "",
      agg.visionCalls ? num(agg.visionCalls, 0) + " vis" : "",
      agg.vcnDecodes ? num(agg.vcnDecodes, 0) + " vcn" : "",
      agg.kfdEvictedMS > 0 ? "kfd " + num(agg.kfdEvictedMS, 0) + " ms" : "",
      agg.moeOffloadVRAMMB > 0 || agg.moeOffloadHits > 0 || agg.moeOffloadMisses > 0
        ? "offload " + num(agg.moeOffloadHits || 0, 0) + "h/" + num(agg.moeOffloadMisses || 0, 0) + "m (" + num(agg.moeOffloadVRAMMB || 0, 0) + " MiB)"
        : "",
      agg.specSuffixHitRate > 0 ? "suffix " + num(agg.specSuffixHitRate * 100, 0) + "%" : "",
    ].filter(Boolean).join(" · ") || "–";
    return {
      source: "Live hix2 telemetry",
      labels: ["Parallelism", "KV blocks", "Radix cache", "Steps"],
      values: [
        agg.tpWorld ? "TP " + num(agg.tpWorld, 0) : "–",
        kv,
        num(agg.radixHits || 0, 0) + " hits · " + num(agg.prefixEvictions || 0, 0) + " evict",
        steps,
      ],
    };
  }
  if (eng === "radiance") {
    const step = agg.decodeStepRecentMS != null
      ? num(agg.decodeStepRecentMS, 1) + " ms" + (agg.decodeStepBestMS != null ? " · best " + num(agg.decodeStepBestMS, 1) + " ms" : "")
      : "–";
    const steps = [
      agg.prefillSteps != null ? num(agg.prefillSteps, 0) + " pre" : "",
      agg.mixedSteps != null ? num(agg.mixedSteps, 0) + " mix" : "",
      agg.decodeSteps != null ? num(agg.decodeSteps, 0) + " dec" : "",
    ].filter(Boolean).join(" / ") || "–";
    const extra = [
      agg.linearPrefixHitRate != null ? "linear " + num(agg.linearPrefixHitRate * 100, 0) + "%" : "",
      agg.draftDepth != null ? "depth " + num(agg.draftDepth, 1) : "",
    ].filter(Boolean).join(" · ") || "–";
    return {
      source: "Live radiance telemetry",
      labels: ["Decode step", "Steps", "KV capacity", "Cache & draft"],
      values: [step, steps, agg.kvMaxTokens ? num(agg.kvMaxTokens, 0) + " tok" : "–", extra],
    };
  }
  if (eng === "strata") {
    return {
      source: "Live Strata telemetry",
      labels: ["Context limit", "Expert cache", "Live decode", "Live prefill"],
      values: [
        agg.kvMaxTokens ? num(agg.kvMaxTokens, 0) + " tok" : "–",
        agg.expertCacheHitRate != null ? num(agg.expertCacheHitRate * 100, 1) + "%" : "–",
        agg.gen != null ? num(agg.gen) + " tok/s" : "–",
        agg.prompt != null ? num(agg.prompt) + " tok/s" : "–",
      ],
    };
  }
  if (eng === "tensorfold") {
    return {
      source: "Live TensorFold telemetry",
      labels: ["Decode rounds", "Device memory", "Peak memory", "Disconnects"],
      values: [
        agg.decodeSteps != null ? num(agg.decodeSteps, 0) : "–",
        agg.deviceMemoryBytes != null ? bytes(agg.deviceMemoryBytes) : "–",
        agg.deviceMemoryPeakBytes != null ? bytes(agg.deviceMemoryPeakBytes) : "–",
        agg.clientDisconnects != null ? num(agg.clientDisconnects, 0) : "–",
      ],
    };
  }
  return null;
}

function dashQuickFound(box, active) {
  const latest = state.tele || dash.tele;
  const shownURLs = new Set();
  const shownPorts = new Set();
  const normURL = (u) => String(u || "").trim().replace(/\/+$/, "").toLowerCase();
  const portOf = (obj) => {
    if (obj && obj.port != null && obj.port !== "") return String(obj.port);
    if (obj && obj.url) {
      try {
        const u = new URL(obj.url);
        return u.port || (u.protocol === "https:" ? "443" : "80");
      } catch (e) { /* ignore invalid URL */ }
    }
    return "";
  };
  if (latest && Array.isArray(latest.runs)) {
    for (const r of latest.runs) {
      if (!r || !r.discovered || r.state === "exited") continue;
      if (r.url) shownURLs.add(normURL(r.url));
      const p = portOf(r);
      if (p) shownPorts.add(p);
    }
  }
  const free = dash.discovered && Array.isArray(dash.discovered.servers)
    ? dash.discovered.servers.filter((f) => {
      if (!f.healthy || f.run) return false;
      if (f.url && shownURLs.has(normURL(f.url))) return false;
      const p = portOf(f);
      if (p && shownPorts.has(p)) return false;
      return true;
    }) : [];
  box.hidden = !free.length;
  if (!free.length) return;
  put(box, h("span.small.muted", active ? "Unattached on this host:" : "Running on this host:"), ...free.map((f) => {
    const b = h("button.small", { type: "button" }, [f.engine || "server", f.url, f.model || ""].filter(Boolean).join(" · "));
    b.addEventListener("click", async () => {
      b.disabled = true;
      try {
        const res = await api("/api/attach", { method: "POST", body: { url: f.url, name: serverSlug(f) } });
        toast(res.note, true);
        if (typeof dashLoad === "function") await dashLoad();
      } catch (e) { toast("Attach failed: " + (e.message || e)); b.disabled = false; }
    });
    return b;
  }));
}
