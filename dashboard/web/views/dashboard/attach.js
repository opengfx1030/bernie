"use strict";
// The panel that attaches an inference server bernie did not start: one found
// on this host (hix2, radiance, vLLM, llama.cpp, OpenAI-compatible) or one on
// another host (spec §8.4, §8.5).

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
          const fallback = (f.engine && f.engine !== "openai" ? f.engine : "server-" + f.port);
          attachURL.dataset.name = (f.container || (f.model || "").split("/").pop() || fallback).toLowerCase().replace(/[^a-z0-9._-]+/g, "-");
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
  return null;
}

function dashQuickFound(box, active) {
  const free = dash.discovered && Array.isArray(dash.discovered.servers)
    ? dash.discovered.servers.filter((f) => f.healthy && !f.run) : [];
  box.hidden = !free.length;
  if (!free.length) return;
  put(box, h("span.small.muted", active ? "Unattached on this host:" : "Running on this host:"), ...free.map((f) => {
    const b = h("button.small", { type: "button" }, [f.engine || "server", f.url, f.model || ""].filter(Boolean).join(" · "));
    b.addEventListener("click", async () => {
      b.disabled = true;
      try {
        const fb = f.engine && f.engine !== "openai" ? f.engine : "server-" + f.port;
        const name = (f.container || (f.model || "").split("/").pop() || fb).toLowerCase().replace(/[^a-z0-9._-]+/g, "-");
        const res = await api("/api/attach", { method: "POST", body: { url: f.url, name } });
        toast(res.note, true);
        if (typeof dashLoad === "function") await dashLoad();
      } catch (e) { toast("Attach failed: " + (e.message || e)); b.disabled = false; }
    });
    return b;
  }));
}
