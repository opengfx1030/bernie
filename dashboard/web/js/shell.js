// bernie dashboard: the page-wide behaviour.
// Adapted from vllm-rdna-dash by CrispyGinger (Apache-2.0).
// The toast, the copy button, the tooltip, the theme, the Advanced panels and
// the run status pill. The views only call these.
"use strict";

const ADVANCED_KEY = "bernie.advanced";

/* ---------- the toast ---------- */

let toastTimer;

/** toast says what happened. One toast at a time; a click dismisses it. */
function toast(msg, ok) {
  const t = $("#toast");
  if (!t) return;
  t.textContent = msg;
  t.className = ok === false ? "bad" : (ok ? "ok" : "");
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (t.hidden = true), 2600);
}

/* ---------- the copy ---------- */

/** copyText puts a text on the clipboard. It falls back to a hidden text area
 *  when the page is not a secure context (a plain http address on the LAN). */
async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch (e) { /* fall through to the text area */ }
  try {
    const area = h("textarea");
    // The CSP forbids a style attribute; the CSSOM it allows.
    area.style.position = "fixed";
    area.style.left = "-9999px";
    area.style.top = "0";
    area.value = text;
    document.body.append(area);
    area.select();
    const ok = document.execCommand("copy");
    area.remove();
    return ok;
  } catch (e) { return false; }
}

/** copy puts a text on the clipboard and says so. */
async function copy(text, what) {
  const ok = await copyText(text);
  if (ok) toast(what ? "Copied the " + what + "." : "Copied.");
  else toast("Copy failed — select the text and press Ctrl-C.", false);
  return ok;
}

// One handler for every copy button: the text is in data-copy, or in the
// command block the button sits in.
document.addEventListener("click", async (ev) => {
  const target = ev.target instanceof Element ? ev.target : null;
  const btn = target && target.closest("[data-copy]");
  if (!btn) return;
  const text = btn.getAttribute("data-copy") || copySource(btn);
  if (!text) { toast("There is nothing to copy."); return; }
  const ok = await copyText(text);
  toast(ok ? "Copied." : "Copy failed — select the text and press Ctrl-C.", ok);
  if (ok) {
    const label = btn.textContent;
    btn.textContent = "Copied";
    setTimeout(() => { btn.textContent = label; }, 1200);
  }
});

// The Settings button folds the display controls of the rail. The skip link
// focuses #main itself: the fragment would open the router's default tab.
document.addEventListener("click", (ev) => {
  const target = ev.target instanceof Element ? ev.target : null;
  const more = target && target.closest("#railMoreBtn");
  if (more) {
    const open = more.getAttribute("aria-expanded") !== "true";
    more.setAttribute("aria-expanded", String(open));
    more.parentElement.classList.toggle("open", open);
    if (open) $("#railMore").scrollIntoView({ block: "nearest" });
  } else if (target && target.closest(".skip-link")) {
    ev.preventDefault();
    $("#main").focus();
  }
});

/** copySource reads the text a copy button belongs to: the code of the command
 *  block around it. */
function copySource(btn) {
  const box = btn.closest(".cmd") || btn.parentElement;
  const code = box && box.querySelector("code, pre");
  return code ? code.textContent.trim() : "";
}

/* ---------- the tooltip ---------- */

let tipPanel = null;
let tipAnchor = null;

/** openTip opens a panel next to a mark, below it or above it when the window
 *  ends there. A text is a tooltip; a node (the `?` panel) holds controls, so
 *  it is a dialog that takes the focus and gives it back. */
function openTip(anchor, text) {
  closeTip();
  const dialog = typeof text !== "string";
  const panel = h("div.tip-panel", { id: "tip-panel", role: dialog ? "dialog" : "tooltip",
    "aria-label": dialog ? anchor.getAttribute("aria-label") : null }, text);
  document.body.append(panel);
  tipPanel = panel;
  tipAnchor = anchor;
  const box = anchor.getBoundingClientRect();
  const below = panel.offsetHeight <= window.innerHeight - box.bottom - 14;
  panel.style.left = Math.max(8, Math.min(window.innerWidth - panel.offsetWidth - 8, box.left)) + "px";
  panel.style.top = (below ? box.bottom + 6 : Math.max(8, box.top - panel.offsetHeight - 6)) + "px";
  anchor.setAttribute(dialog ? "aria-expanded" : "aria-describedby", dialog ? "true" : "tip-panel");
  const first = dialog && panel.querySelector("button");
  if (first) first.focus();
}

// A click outside the `?` panel closes it; a click on its own mark toggles it.
document.addEventListener("pointerdown", (ev) => {
  if (tipPanel && tipPanel.getAttribute("role") === "dialog"
    && !tipPanel.contains(ev.target) && !tipAnchor.contains(ev.target)) closeTip();
});

/** tooltip is the small mark that opens a panel with an explanation. It opens
 *  on hover and on focus, and closes on Escape and on blur. */
function tooltip(text, label) {
  const mark = h("button", { type: "button", "aria-label": label || "What this means" }, "i");
  const wrap = h("span.tip", mark);
  const open = () => openTip(mark, text);
  const close = () => closeTip();
  mark.addEventListener("mouseenter", open);
  mark.addEventListener("focus", open);
  mark.addEventListener("mouseleave", close);
  mark.addEventListener("blur", close);
  wrap.addEventListener("keydown", (e) => { if (e.key === "Escape") { close(); mark.focus(); } });
  return wrap;
}

function closeTip() {
  if (!tipPanel) return;
  const back = tipPanel.contains(document.activeElement);
  tipAnchor.removeAttribute(tipPanel.getAttribute("role") === "dialog" ? "aria-expanded" : "aria-describedby");
  tipPanel.remove();
  tipPanel = null;
  if (back) tipAnchor.focus();
}

/* ---------- the counts on the tabs ---------- */

/** setTabCount shows the number of findings or of failed steps on a tab. The
 *  number is a shape and a word: the colour only helps. */
function setTabCount(tab, n) {
  const el = document.querySelector('[data-count="' + tab + '"]');
  if (!el) return;
  const count = Number(n) || 0;
  el.textContent = count ? String(count) : "";
  el.hidden = !count;
  el.setAttribute("title", count ? count + " to look at" : "");
  el.setAttribute("aria-label", count ? count + " to look at" : "");
}

/* ---------- the keyboard shortcuts ---------- */

const SHORTCUT_KEY = "bernie.shortcuts";

const SHORTCUTS = [
  ["Arrow keys", "move between the tabs"],
  ["Home and End", "the first and the last tab"],
  ["g then s", "the Setup tab"],
  ["g then d", "the Dashboard tab"],
  ["g then b", "the Benchmark tab"],
  ["g then q", "the Quality tab"],
  ["g then t", "the GPU links tab"],
  ["g then l", "the Logs tab"],
  ["g then c", "the Tools tab"],
];

/** shortcutsOn says whether the letter shortcuts are on. They are off until
 *  the reader turns them on (WCAG 2.1.4: a shortcut of letters must be
 *  disable-able). */
function shortcutsOn() {
  try { return localStorage.getItem(SHORTCUT_KEY) === "1"; } catch (e) { return false; }
}

/** setShortcuts remembers the choice of the reader. */
function setShortcuts(on) {
  try { localStorage.setItem(SHORTCUT_KEY, on ? "1" : "0"); } catch (e) { /* the page still works */ }
}

/** shortcutsText is the panel of the `?` mark: the keys of the page and the
 *  switch that turns the letter shortcuts on. */
function shortcutsText() {
  const on = shortcutsOn();
  const label = on ? "Turn the letter shortcuts off" : "Turn the letter shortcuts on";
  const toggle = h("button.small", {
    type: "button",
    "aria-pressed": String(on),
    onclick: (ev) => {
      const next = !shortcutsOn();
      setShortcuts(next);
      ev.target.setAttribute("aria-pressed", String(next));
      ev.target.textContent = next ? "Turn the letter shortcuts off" : "Turn the letter shortcuts on";
    },
  }, label);
  return h("div",
    h("b", "The keyboard"),
    h("dl", SHORTCUTS.flatMap(([k, v]) => [h("dt", h("kbd", k)), h("dd", v)])),
    h("div.row", toggle),
    h("p.small.muted", "The letter shortcuts are off until you turn them on."));
}

/* ---------- the advanced panels ---------- */

/** advancedOn reads the current mode, falling back to the saved preference. */
function advancedOn() {
  if (document.body.dataset.advanced) return document.body.dataset.advanced === "on";
  try { return localStorage.getItem(ADVANCED_KEY) === "1"; } catch (e) { return false; }
}

/** Interface mode exposes capabilities; disclosures keep their own state. */
function applyAdvanced(on) {
  document.body.dataset.advanced = on ? "on" : "off";
  for (const btn of document.querySelectorAll("[data-ui-mode]")) {
    btn.setAttribute("aria-pressed", String((btn.dataset.uiMode === "advanced") === !!on));
  }
  const hint = $("#modeHint");
  if (hint) hint.textContent = on ? "Full controls, diagnostics and technical details." : "Guided actions and essential status.";
}


// Preserve reader-chosen disclosure state across serving-plan repaints.
document.addEventListener("click", (ev) => {
  const sum = ev.target && ev.target.closest ? ev.target.closest(".recipe-plan details.advanced > summary") : null;
  if (sum && sum.parentElement) sum.parentElement.dataset.local = "1";
});

function toggleAdvanced() {
  const next = !advancedOn();
  try { localStorage.setItem(ADVANCED_KEY, next ? "1" : "0"); } catch (e) { /* the page still works */ }
  applyAdvanced(next);
}

/* ---------- the run status pill ---------- */

/** setRunPill paints the answer to "is something serving?" in the rail. The
 *  word carries the meaning; the colour only helps. The pill changes only when
 *  the state changes: a live region that speaks every five seconds is a
 *  failure of its own. */
function setRunPill(runs) {
  const pill = $("#runpill");
  if (!pill) return;
  const list = Array.isArray(runs) ? runs : [];
  const live = list.filter((r) => r.state === "running");
  const starting = list.filter((r) => r.state === "starting");
  const exited = list.filter((r) => r.state === "exited");
  let word = "idle", tone = "skip", sentence = "No run is serving on this host.";
  if (starting.length) {
    word = "starting"; tone = "info";
    sentence = phaseSentence(starting[0], starting[0].waiting || "The server is loading the model.");
  } else if (live.length) {
    const answering = live.some((r) => r.answering !== false);
    if (answering) {
      word = "serving"; tone = "ok";
      sentence = phaseSentence(live[0], "The server answers requests.");
    } else {
      word = "not answering"; tone = "warn";
      sentence = phaseSentence(live[0], "The run exists but the server does not answer.");
    }
  } else if (exited.length) {
    word = "stopped"; tone = "fail";
    sentence = phaseSentence(exited[0], "The run has stopped.");
  }
  if (pill.dataset.state !== word) {
    pill.dataset.state = word;
    pill.className = "pill " + tone;
    pill.querySelector(".pill-icon").textContent = PILL_ICON[word] || "·";
    pill.querySelector(".pill-word").textContent = word;
    pill.setAttribute("title", word + " — " + sentence);
    pill.setAttribute("aria-label", word + " — " + sentence);
  }
  setPillAge();
}

/** setPillAge writes how old the numbers are. It sits outside the live
 *  region: the age moves every second and must not be announced. */
function setPillAge() {
  const age = $("#pillage");
  if (!age) return;
  const last = state.lastUpdate || 0;
  if (!last) {
    age.textContent = "no data yet";
    age.classList.add("stale");
    return;
  }
  const old = state.stale || (Date.now() - last) > STALE_MS;
  age.textContent = old ? "stale — updated " + ago(last) : "updated " + ago(last);
  age.classList.toggle("stale", old);
}

/** phaseSentence is the sentence of the phase of a run. */
function phaseSentence(run, fallback) {
  if (!run) return fallback;
  if (run.phase) {
    if (typeof run.phase === "string") return run.phase;
    if (run.phase.sentence) return run.phase.sentence;
  }
  return fallback;
}

/** demoBanner says on every tab that the page is the demo: a captured host
 *  and a fake run. Nothing here is real (ia.md §5 R38). */
function demoBanner(hw) {
  const banner = document.getElementById("demo-banner");
  if (banner) banner.hidden = !(hw && hw.demo);
}
