"use strict";
// Host check view: machine readiness, doctor checks, P2P readiness and redacted report.
async function viewCheck(root) {
  if (typeof adv === "undefined") window.adv = { errors: {} };
  if (typeof topo === "undefined") window.topo = { data: null, errors: {} };

  const recheckBtn = h("button.primary", { type: "button" }, "Re-check host");
  const head = stateHead("Host check", recheckBtn);
  const readinessBox = h("div.card", loading("Reading machine readiness…"));
  const doctorCard = advDoctorReport();
  const doctorErr = h("p.err");
  doctorErr.hidden = true;
  const p2pBox = h("div.card", cardHead("P2P readiness", "/api/topo/check"), loading("Reading P2P readiness…"));
  const reportCard = advReportCard();

  const hostSetup = h("details.advanced",
    h("summary", "Optional host-mode Python/vLLM setup"),
    h("p.small", "Container mode and hix2, radiance or llama.cpp servers do not require a local Python virtual environment on this host."),
    h("p.small.muted", "Only plan or build a local Python environment if you want to run vLLM directly on the host."),
    cmdBlock("bernie setup plan --mode host", "Copy the command"));

  const section = (id, title, ...kids) => h("section.section", {
    id: "check-" + id, "data-section": id,
  }, sectionLabel(title), ...kids);

  put(root, head,
    section("readiness", "Machine readiness", readinessBox),
    section("doctor", "Doctor checks", doctorErr, doctorCard.el),
    section("p2p", "P2P readiness", p2pBox),
    section("report", "Redacted host report", reportCard.el),
    section("host-setup", "Optional host-mode Python/vLLM setup", hostSetup));

  function stepPill(stepState) {
    if (stepState === "done") return statePill("ok", "Ready");
    if (stepState === "blocked") return statePill("fail", "Needs root");
    if (stepState === "todo") return statePill("warn", "Action needed");
    if (stepState === "running") return statePill("running", "Running");
    if (stepState === "skipped") return statePill("skip", "Not needed");
    return statePill("skip", "Unknown");
  }

  function p2pPill(checkDoc) {
    if (!checkDoc || !(checkDoc.checklist || []).length) return statePill("skip", "Unknown");
    const sum = checkDoc.summary || {};
    if (sum.fail) return statePill("fail", "Blocked");
    if (sum.warn) return statePill("warn", "Warning");
    if (sum.skip) return statePill("skip", "Unverified");
    return statePill("ok", "Ready");
  }

  function p2pSummary(checkDoc, err) {
    if (err) return "Readiness check failed: " + err;
    if (!checkDoc || !(checkDoc.checklist || []).length) {
      return "P2P checklist is unavailable or empty. An empty result is not a pass.";
    }
    const sum = checkDoc.summary || {};
    const fail = sum.fail || 0, warn = sum.warn || 0, skip = sum.skip || 0;
    if (fail > 0) return "Blocked: " + fail + (fail === 1 ? " check failed." : " checks failed.");
    const parts = [];
    if (warn > 0) parts.push(warn + (warn === 1 ? " warning" : " warnings"));
    if (skip > 0) parts.push(skip + " unverified");
    return parts.length ? parts.join(" · ") + "." : "Direct copies ready.";
  }

  function readinessCommands(step) {
    if (!step || step.state === "done" || step.state === "skipped") return null;
    const cmds = Array.isArray(step.root_commands) && step.root_commands.length
      ? step.root_commands
      : (step.command ? [step.command] : []);
    if (!cmds.length) return null;
    return h("div.check-cmds", cmds.map((cmd) => cmdBlock(cmd, "Copy the command")));
  }

  function readinessRow(title, pill, summary, cmds, kind) {
    return h("div.check-tile", { class: kind ? "check-" + kind : "" },
      h("div.check-tile-head", h("b", title), pill),
      h("p.small.muted", summary || "Status unavailable."),
      cmds);
  }

  function paintReadiness(onboard, topoCheck, errors) {
    const steps = (onboard && Array.isArray(onboard.steps)) ? onboard.steps : [];
    const byId = new Map(steps.map((s) => [s.id, s]));
    const defs = [
      ["hardware", "Hardware"],
      ["access", "GPU access"],
      ["rocm", "ROCm runtime"],
      ["container", "Container runtime"],
    ];
    const kindOf = (s) => (s === "done" ? "ok" : s === "blocked" ? "fail" : s === "todo" ? "warn" : "skip");
    const rows = defs.map(([id, label]) => {
      const step = byId.get(id);
      if (!step) {
        const msg = errors["/api/onboarding"]
          ? "Onboarding status unavailable: " + errors["/api/onboarding"]
          : "Step result not returned. Missing data is not a pass.";
        return readinessRow(label, statePill("skip", "Unknown"), msg,
          cmdBlock("bernie status --steps", "Copy the command"), "skip");
      }
      const desc = step.summary || step.detail || step.title || "No detail reported.";
      return readinessRow(step.title || label, stepPill(step.state), desc, readinessCommands(step), kindOf(step.state));
    });

    const p2pErr = errors["/api/topo/check"];
    const p2pSum = (topoCheck && topoCheck.summary) || {};
    const p2pKind = !topoCheck || !(topoCheck.checklist || []).length ? "skip" : p2pSum.fail ? "fail" : p2pSum.warn ? "warn" : p2pSum.skip ? "skip" : "ok";
    const p2pFailCmd = (!topoCheck && p2pErr) || p2pSum.fail
      ? cmdBlock("bernie topo --check", "Copy the command")
      : null;
    rows.push(readinessRow("P2P / PCIe links", p2pPill(topoCheck), p2pSummary(topoCheck, p2pErr), p2pFailCmd, p2pKind));

    put(readinessBox, cardHead("Machine readiness", "/api/onboarding"),
      h("p.small.muted", "Core checks from onboarding and topology readiness. Copy root commands and run them in a terminal; bernie never runs sudo."),
      h("div.check-grid", rows));
  }

  function doctorCounts(doc) {
    const checks = (doc && Array.isArray(doc.checks)) ? doc.checks : [];
    const sum = (doc && doc.summary) || {};
    const count = (k) => (typeof sum[k] === "number" ? sum[k] : checks.filter((c) => c.status === k).length);
    return { total: checks.length, ok: count("ok"), warn: count("warn"), fail: count("fail"), skip: count("skip") };
  }

  function paintHead(doc, hw, errors) {
    const counts = doctorCounts(doc);
    const errKeys = Object.keys(errors);
    const gpuCount = hw && Array.isArray(hw.gpus) ? hw.gpus.length : null;
    const hostNote = hw && hw.host && hw.host.hostname
      ? hw.host.hostname + (gpuCount == null ? "" : " · " + gpuCount + (gpuCount === 1 ? " GPU" : " GPUs")) + ". "
      : "";
    if (!doc || !counts.total) {
      const msg = errors["/api/doctor"]
        ? "Doctor endpoint failed: " + errors["/api/doctor"] + ". Missing data is not a pass."
        : "Doctor checks are unavailable or empty. Missing data is not a pass.";
      setHead(head, "Host health has not been verified.",
        hostNote + msg + " Press Re-check host or run bernie doctor.");
      return;
    }
    const title = counts.fail > 0
      ? counts.fail + (counts.fail === 1 ? " issue needs fixing before serving." : " issues need fixing before serving.")
      : counts.warn > 0
        ? "Ready with " + counts.warn + (counts.warn === 1 ? " warning to review." : " warnings to review.")
        : counts.skip > 0
          ? "No blockers found (" + counts.skip + (counts.skip === 1 ? " check unverified)." : " checks unverified).")
          : "This machine is ready to serve.";
    const summaryLine = counts.ok + " ok, " + counts.warn + " warn, " + counts.fail + " fail, " + counts.skip + " skip.";
    const next = counts.fail
      ? "Resolve blocking checks first, then press Re-check host."
      : counts.warn
        ? "Review warnings below before launching a demanding workload."
        : counts.skip
          ? "Skipped checks remain unverified."
          : "All reported doctor checks passed.";
    const partial = errKeys.length ? " Unavailable endpoints: " + errKeys.join(", ") + "." : "";
    setHead(head, title, hostNote + summaryLine + " " + next + partial);
  }

  async function load(dropCache) {
    recheckBtn.disabled = true;
    recheckBtn.textContent = "Checking…";
    const errors = {};
    if (dropCache) {
      try { await refreshHost(); } catch (e) { /* cache drop is best-effort */ }
    }
    const read = async (path) => {
      try { return await api(path); } catch (e) {
        errors[path] = (e && e.message) || String(e);
        return null;
      }
    };
    const [hw, doctor, onboard, topoCheck] = await Promise.all([
      read("/api/hw"),
      read("/api/doctor"),
      read("/api/onboarding"),
      read("/api/topo/check"),
    ]);

    if (typeof adv === "object" && adv) {
      adv.errors = adv.errors || {};
      if (errors["/api/doctor"]) adv.errors["/api/doctor"] = errors["/api/doctor"];
      else delete adv.errors["/api/doctor"];
    }
    if (typeof topo === "object" && topo) {
      topo.errors = topo.errors || {};
      if (errors["/api/topo/check"]) topo.errors["/api/topo/check"] = errors["/api/topo/check"];
      else delete topo.errors["/api/topo/check"];
    }

    paintHead(doctor, hw, errors);
    paintReadiness(onboard, topoCheck, errors);

    doctorErr.hidden = !errors["/api/doctor"];
    doctorErr.textContent = errors["/api/doctor"] ? "Doctor checks failed: " + errors["/api/doctor"] : "";
    doctorCard.update(doctor);

    put(p2pBox, cardHead("P2P readiness", "/api/topo/check"),
      errors["/api/topo/check"] ? h("p.err", "Topology check failed: " + errors["/api/topo/check"]) : null,
      topoChecklist(topoCheck));

    await reportCard.reload();
    recheckBtn.disabled = false;
    recheckBtn.textContent = "Re-check host";
    if (dropCache) toast("Host re-check finished.", Object.keys(errors).length === 0);
  }

  recheckBtn.addEventListener("click", () => load(true));
  await load(false);
}
