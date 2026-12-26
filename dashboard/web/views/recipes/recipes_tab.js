"use strict";
// Recipes & Tuning view: discovered engines, runs, recipe planning, inline logs and tuning.
async function viewRecipes(root) {
  if (typeof adv === "undefined") window.adv = { errors: {} };
  const st = {
    discovered: null, runs: [], recipes: [], recipeErrors: [],
    selectedId: "", mode: "container", overrideText: "",
    plan: null, planKey: "", planError: "",
    tuning: null, doctor: null, jobs: [], errors: {},
  };
  const refreshBtn = h("button.primary", { type: "button" }, "Refresh engines & recipes");
  const head = stateHead("Recipes & Tuning", refreshBtn);
  const enginesBox = h("div.card", loading("Scanning running engines…"));
  const runsBox = h("div.card", loading("Reading active runs…"));
  const attachPanel = dashAttachPanel(() => load(false));
  const recipeListBox = h("div.card", loading("Loading recipes…"));
  const planBox = h("div.card");
  const logsHost = h("div.recipes-logs-host");
  const powerCard = advPowerCard();
  const tuningBox = h("div.card", loading("Reading TunableOp status…"));
  const toolsCard = advToolsCard();
  const prefsCard = advPrefsCard();
  const jobsCard = advJobList();
  const extraTuning = h("details.advanced",
    h("summary", "Preferences, background jobs and raw host documents"),
    prefsCard.el, jobsCard.el, advDocuments());
  const section = (id, title, ...kids) => h("section.section", {
    id: "recipes-" + id, "data-section": id,
  }, sectionLabel(title), h("div.recipes-stack", ...kids));

  put(root, head,
    section("engines", "Auto-detected & running engines", enginesBox, runsBox, attachPanel),
    section("launch", "Launch from recipes", recipeListBox, planBox),
    section("logs", "Run logs & failure findings", logsHost),
    section("tuning", "Engine & GPU tuning", powerCard.el, tuningBox, toolsCard.el, extraTuning));

  const parseSets = (raw) => String(raw || "").split(/[\s,]+/).map((s) => s.trim()).filter((s) => s.includes("="));
  const currentPlanKey = () => [st.selectedId, st.mode, parseSets(st.overrideText).join(",")].join("|");
  const fitStatus = (r) => (r && r.fit && r.fit.status) || "unknown";
  const fitPill = (s) => statePill({ fits: "ok", tight: "warn", no: "fail" }[s] || "skip",
    { fits: "Fits", tight: "Tight", no: "No fit" }[s] || "Unknown");
  const runPill = (w) => statePill(
    w === "running" ? "ok" : w === "starting" ? "running" : (w === "exited" || w === "stopped") ? "fail" : "skip",
    { running: "Running", starting: "Starting" }[w] || w || "Unknown");
  const archLabel = (r) => {
    const a = (r && r.arch) || (r && r.requires && r.requires.arch);
    return Array.isArray(a) ? (a.join(", ") || "–") : (a ? String(a) : "–");
  };
  const serverName = (srv) => {
    const fb = srv.engine && srv.engine !== "openai" ? srv.engine : "server-" + srv.port;
    const raw = srv.container || (srv.model || "").split("/").pop() || fb;
    return raw.toLowerCase().replace(/[^a-z0-9._-]+/g, "-").replace(/^[^a-z0-9]+/, "") || "attached";
  };
  const planCommand = (plan) => {
    if (plan && plan.command) return plan.command;
    const argv = plan && plan.exec && Array.isArray(plan.exec.argv) ? plan.exec.argv : [];
    if (argv.length) return argv.map((a) => sh(String(a))).join(" ");
    return "bernie serve " + ((plan && plan.recipe) || st.selectedId) + " --mode " + ((plan && plan.mode) || st.mode);
  };

  function paintHead() {
    const disc = (st.discovered && Array.isArray(st.discovered.servers)) ? st.discovered.servers : [];
    const free = disc.filter((s) => s.healthy && !s.run);
    const active = st.runs.filter((r) => r.state === "running" || r.state === "starting");
    const fitting = st.recipes.filter((r) => fitStatus(r) === "fits" || fitStatus(r) === "tight");
    if (st.errors["/api/runs"] && st.errors["/api/recipes"]) {
      setHead(head, "Engines and recipes could not be read.", "Check API connectivity and press Refresh engines & recipes.");
      return;
    }
    const title = active.length
      ? active.length + (active.length === 1 ? " active run. " : " active runs. ") + fitting.length + " compatible recipes."
      : free.length
        ? free.length + (free.length === 1 ? " running engine ready to attach." : " running engines ready to attach.")
        : fitting.length
          ? fitting.length + (fitting.length === 1 ? " recipe fits this host." : " recipes fit this host.")
          : "No active runs or fitting recipes found.";
    const note = st.errors["/api/discover"] ? " Auto-discovery failed." : "";
    setHead(head, title, "Preview a launch plan before starting a server, or attach an already running endpoint." + note);
  }

  function paintEngines() {
    const err = st.errors["/api/discover"];
    const servers = (st.discovered && Array.isArray(st.discovered.servers)) ? st.discovered.servers : [];
    const free = servers.filter((s) => s.healthy && !s.run);
    if (err) {
      put(enginesBox, cardHead("Auto-detected engines", "/api/discover"),
        h("p.err", "Engine scan failed: " + err),
        emptyState("Could not scan this host for running engines.",
          "Press Refresh engines & recipes or attach a known endpoint below.", "bernie discover"));
    } else if (!free.length) {
      put(enginesBox, cardHead("Auto-detected engines", "/api/discover"),
        emptyState("No unattached healthy engines found.",
          "Start a server from a recipe below, or attach a remote hix2, radiance, vllm-rdna or llama.cpp endpoint.",
          "bernie attach http://127.0.0.1:8000"));
    } else {
      const rows = free.map((srv) => {
        const btn = h("button.small", { type: "button" }, "Attach");
        btn.addEventListener("click", async () => {
          btn.disabled = true;
          try {
            const res = await api("/api/attach", { method: "POST", body: { url: srv.url, name: serverName(srv) } });
            toast((res && res.note) || ("Attached " + srv.url + "."), true);
            await load(false);
          } catch (e) { toast("Attach failed: " + ((e && e.message) || e), false); btn.disabled = false; }
        });
        const src = [srv.source, srv.container, srv.pid ? "pid " + srv.pid : ""].filter(Boolean).join(" · ") || "–";
        return h("tr", h("td", srv.engine || "openai"), h("td", srv.model || "–"),
          h("td", srv.url || (srv.port ? "port " + srv.port : "–")), h("td", src),
          h("td", srv.metrics ? statePill("ok", "Yes") : statePill("skip", "No")), h("td", btn));
      });
      put(enginesBox, cardHead("Auto-detected engines", "/api/discover"),
        h("div.scroll", h("table", tableHead(["Engine", "Model", "URL", "Source", "/metrics", "Action"]), h("tbody", rows))));
    }

    if (st.errors["/api/runs"]) {
      put(runsBox, cardHead("Active & recorded runs", "/api/runs"), h("p.err", "Runs could not be read: " + st.errors["/api/runs"]));
      return;
    }
    if (!st.runs.length) {
      put(runsBox, cardHead("Active & recorded runs", "/api/runs"),
        emptyState("No runs recorded on this host.",
          "Preview a recipe below and start a server, or attach an existing endpoint.", "bernie ps"));
      return;
    }
    const runRows = st.runs.map((r) => {
      const stopBtn = h("button.small", { type: "button" }, "Stop / Detach");
      stopBtn.addEventListener("click", async () => {
        if (!confirm("Stop or detach run " + r.name + "?")) return;
        stopBtn.disabled = true;
        try {
          await api("/api/runs/" + encodeURIComponent(r.name), { method: "DELETE" });
          toast("Stopped or detached " + r.name + ".", true);
          await load(false);
        } catch (e) { toast("Stop failed: " + ((e && e.message) || e), false); stopBtn.disabled = false; }
      });
      return h("tr", h("td", runPill(r.state)), h("td", r.name || "–"), h("td", r.engine || r.mode || "–"),
        h("td", r.model || r.recipe || "–"), h("td", r.url || (r.port ? runURL(r) : "–")),
        h("td", h("div.row", stopBtn, h("a.small", { href: "#recipes/logs" }, "View logs"))));
    });
    put(runsBox, cardHead("Active & recorded runs", "/api/runs"),
      h("div.scroll", h("table", tableHead(["State", "Name", "Engine", "Model", "URL", "Actions"]), h("tbody", runRows))));
  }

  function paintRecipes() {
    if (st.errors["/api/recipes"]) {
      put(recipeListBox, cardHead("Recipes", "/api/recipes"),
        h("p.err", "Recipes could not be read: " + st.errors["/api/recipes"]),
        emptyState("Recipe catalog is unavailable.",
          "Press Refresh engines & recipes or inspect recipes from a terminal.", "bernie recipe list --all"));
      paintPlanControls();
      return;
    }
    if (!st.recipes.length) {
      put(recipeListBox, cardHead("Recipes", "/api/recipes"),
        emptyState("No recipes returned.", "Add or inspect recipes before launching a server.", "bernie recipe list --all"));
      paintPlanControls();
      return;
    }
    const rows = st.recipes.map((r) => {
      const selected = r.id === st.selectedId;
      const btn = h("button.small", { type: "button", "aria-pressed": String(selected) }, selected ? "Selected" : "Select");
      btn.addEventListener("click", () => {
        st.selectedId = r.id; st.plan = null; st.planKey = ""; st.planError = ""; paintRecipes();
      });
      return h("tr", { class: selected ? "recipes-selected" : "" }, h("td", fitPill(fitStatus(r))),
        h("td", h("b", r.name || r.id), r.name && r.name !== r.id ? h("div.small.muted", r.id) : null),
        h("td", r.engine || (r.entrypoint === "command" ? "command" : "vllm")), h("td", archLabel(r)), h("td", r.description || "–"), h("td", btn));
    });
    put(recipeListBox, cardHead("Recipes", "/api/recipes"),
      st.recipeErrors.length ? h("p.small.muted", st.recipeErrors.length + " recipe file(s) had load errors.") : null,
      h("div.scroll", h("table", tableHead(["Fit", "Recipe", "Engine", "Arch", "Description", "Action"]), h("tbody", rows))));
    paintPlanControls();
  }

  async function previewPlan(previewBtn, startBtn) {
    if (!st.selectedId) { toast("Select a recipe first.", false); return; }
    const key = currentPlanKey();
    const qs = new URLSearchParams({ mode: st.mode });
    for (const s of parseSets(st.overrideText)) qs.append("set", s);
    previewBtn.disabled = true; startBtn.disabled = true; st.planError = "";
    try {
      st.plan = await api("/api/recipes/" + encodeURIComponent(st.selectedId) + "/plan?" + qs.toString());
      st.planKey = key;
      toast("Plan previewed for " + st.selectedId + ".", true);
    } catch (e) {
      st.plan = null; st.planKey = ""; st.planError = (e && e.message) || String(e);
    } finally { previewBtn.disabled = false; paintPlanControls(); }
  }

  function paintPlanControls() {
    const modeSel = h("select", { "aria-label": "Launch mode" },
      h("option", { value: "container", selected: st.mode === "container" }, "container"),
      h("option", { value: "host", selected: st.mode === "host" }, "host"));
    const overrideInput = h("input", {
      type: "text", value: st.overrideText,
      placeholder: "args.port=8000 args.max-model-len=32768",
      "aria-label": "Recipe overrides as K=V pairs",
    });
    const previewBtn = h("button", { type: "button", disabled: !st.selectedId }, "Preview plan");
    const ready = !!(st.plan && st.planKey === currentPlanKey());
    const startBtn = h("button", { type: "button", disabled: !ready }, "Start server");
    const invalidate = () => { st.plan = null; st.planKey = ""; startBtn.disabled = true; };

    modeSel.addEventListener("change", () => { st.mode = modeSel.value; invalidate(); });
    overrideInput.addEventListener("input", () => { st.overrideText = overrideInput.value; invalidate(); });
    previewBtn.addEventListener("click", () => previewPlan(previewBtn, startBtn));
    startBtn.addEventListener("click", async () => {
      if (!st.plan || st.planKey !== currentPlanKey()) return;
      startBtn.disabled = true;
      try {
        const res = await api("/api/runs", {
          method: "POST", body: { recipe: st.selectedId, mode: st.mode, set: parseSets(st.overrideText) },
        });
        toast("Started " + ((res && res.name) || st.selectedId) + ".", true);
        await load(false);
      } catch (e) { toast("Start failed: " + ((e && e.message) || e), false); startBtn.disabled = false; }
    });

    const detail = st.planError
      ? h("p.err", "Plan failed: " + st.planError)
      : ready
        ? h("div.recipe-plan",
            h("dl", factRow("Mode", st.plan.mode || st.mode),
              factRow("GPUs", (st.plan.gpus || []).length ? st.plan.gpus.join(", ") : "–"),
              factRow("Port", st.plan.port != null ? String(st.plan.port) : "–"),
              st.plan.tunableop_profile ? factRow("TunableOp profile", st.plan.tunableop_profile) : null),
            cmdBlock(planCommand(st.plan), "Copy the launch command"),
            (st.plan.adjustments || []).length
              ? h("div", h("h3", "Adjustments"),
                  st.plan.adjustments.map((a) => h("p.small", a.setting + ": " + a.from + " → " + a.to + (a.reason ? " — " + a.reason : ""))))
              : null,
            (st.plan.warnings || []).map((w) => h("p.small.muted", w)))
        : h("p.small.muted", st.selectedId
            ? "Preview the plan for " + st.selectedId + " (" + st.mode + ") before starting the server."
            : "Select a recipe above, then preview its plan.");

    put(planBox, cardHead("Launch plan", st.selectedId ? "/api/recipes/" + encodeURIComponent(st.selectedId) + "/plan" : ""),
      h("div.recipes-plan-controls", modeSel, overrideInput, previewBtn, startBtn), detail);
  }

  function paintTuning() {
    const err = st.errors["/api/tuning"];
    const status = (st.tuning && st.tuning.status) || null;
    const profiles = (st.tuning && Array.isArray(st.tuning.profiles)) ? st.tuning.profiles : [];
    if (err || !status) {
      put(tuningBox, cardHead("TunableOp & rocBLAS profiles", "/api/tuning"),
        err ? h("p.err", "Tuning status unavailable: " + err) : null,
        emptyState("TunableOp status could not be read.",
          "Inspect the active rocBLAS build and TunableOp environment from a terminal.", "bernie tune tunableop env"));
      return;
    }
    const rows = profiles.map((p) => h("tr",
      h("td", p.name || "–"), h("td", Array.isArray(p.arch) ? p.arch.join(", ") : "–"),
      h("td", p.rocblas || "–"), h("td", p.rocm || "–"), h("td", p.torch || "–"),
      h("td", p.lib_sha256 ? p.lib_sha256.slice(0, 12) : "–"), h("td", p.status || "–"),
      h("td.num", p.rows_per_rank != null ? String(p.rows_per_rank) : "–")));
    put(tuningBox, cardHead("TunableOp & rocBLAS profiles", "/api/tuning"),
      h("dl.recipes-facts", factRow("Active profile", status.profile || "none (per-user fallback)"),
        factRow("rocBLAS path", status.rocblas || "not found"),
        factRow("SHA-256 prefix", status.sha256 ? status.sha256.slice(0, 12) : "–"),
        factRow("GPU archs", Array.isArray(status.archs) && status.archs.length ? status.archs.join(", ") : "–"),
        factRow("Rows path", status.rows_dir || status.per_user_file || "–")),
      cmdBlock("bernie tune tunableop env", "Copy the command"),
      profiles.length
        ? h("div.scroll", h("table",
            tableHead(["Profile", "Arch", "rocBLAS", "ROCm", "Torch", "SHA-256", "Status", { label: "Rows/rank", num: true }]),
            h("tbody", rows)))
        : emptyState("No built-in TunableOp profiles found.",
            "Run online tuning or check the embedded profile catalog.", "bernie tune tunableop env"));
  }

  async function load(dropCache) {
    refreshBtn.disabled = true; refreshBtn.textContent = "Refreshing…"; st.errors = {};
    if (dropCache) { try { await refreshHost(); } catch (e) { /* cache drop is best-effort */ } }
    const read = async (path) => {
      try { return await api(path); } catch (e) { st.errors[path] = (e && e.message) || String(e); return null; }
    };
    const [disc, runsDoc, recipesDoc, tuningDoc, doctorDoc, jobsDoc] = await Promise.all([
      read("/api/discover"), read("/api/runs"), read("/api/recipes"),
      read("/api/tuning"), read("/api/doctor"), read("/api/jobs"),
    ]);
    st.discovered = disc;
    st.runs = runsDoc ? runsOf(runsDoc) : [];
    st.recipes = recipesDoc && Array.isArray(recipesDoc.recipes) ? recipesDoc.recipes : (Array.isArray(recipesDoc) ? recipesDoc : []);
    st.recipeErrors = (recipesDoc && Array.isArray(recipesDoc.errors)) ? recipesDoc.errors : [];
    if (!st.selectedId && st.recipes.length) {
      const best = st.recipes.find((r) => fitStatus(r) === "fits") || st.recipes[0];
      st.selectedId = best.id;
    } else if (st.selectedId && !st.recipes.some((r) => r.id === st.selectedId)) {
      st.selectedId = st.recipes[0] ? st.recipes[0].id : ""; st.plan = null; st.planKey = "";
    }
    st.tuning = tuningDoc; st.doctor = doctorDoc; st.jobs = Array.isArray(jobsDoc) ? jobsDoc : [];
    if (typeof adv === "object" && adv) {
      adv.errors = adv.errors || {};
      if (st.errors["/api/jobs"]) adv.errors["/api/jobs"] = st.errors["/api/jobs"];
      else delete adv.errors["/api/jobs"];
    }
    paintHead(); paintEngines(); paintRecipes(); paintTuning();
    toolsCard.update(st.doctor); jobsCard.update(st.jobs);
    await Promise.all([powerCard.reload(), prefsCard.reload()]);
    if (typeof viewLogs === "function") await viewLogs(logsHost);
    refreshBtn.disabled = false; refreshBtn.textContent = "Refresh engines & recipes";
    if (dropCache) toast("Engines and recipes refreshed.", Object.keys(st.errors).length === 0);
  }

  refreshBtn.addEventListener("click", () => load(true));
  await load(false);
}
