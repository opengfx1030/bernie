"use strict";
// The panel that attaches an inference server bernie did not start: one found
// on this host (hix2, radiance, vLLM, llama.cpp, OpenAI-compatible) or one on
// another host (spec §8.4, §8.5).

/** dashAttachPanel is the "Use a server that is already running" panel. */
function dashAttachPanel() {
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
      await dashLoad();
    } catch (err) { toast("Attach failed: " + (err.message || err)); } finally { attachBtn.disabled = false; }
  });
  return attach;
}
