"use strict";
// SVG bar charts, KPI summary, row table and comparison UI for external harnesses.

/** harnessBarChart draws a horizontal SVG bar chart (single or grouped paired series). */
function harnessBarChart(title, unit, items, labelA, labelB) {
  const rows = (items || []).filter((it) => it && (it.a != null || it.b != null));
  if (!rows.length) return null;
  const paired = labelB != null || rows.some((it) => it.b != null);
  let maxVal = 0;
  for (const it of rows) {
    if (typeof it.a === "number" && isFinite(it.a) && it.a > maxVal) maxVal = it.a;
    if (typeof it.b === "number" && isFinite(it.b) && it.b > maxVal) maxVal = it.b;
  }
  const scale = maxVal > 0 ? maxVal : 1;
  const digits = scale >= 500 ? 0 : 1;
  const width = 680, labelW = 148, valW = 68, plotW = width - labelW - valW - 10;
  const barH = paired ? 11 : 15, rowH = paired ? 34 : 26, padY = 8;
  const height = padY * 2 + rows.length * rowH;
  const svg = svgEl("svg", {
    class: "bench-bars", viewBox: "0 0 " + width + " " + height, role: "img",
    "aria-label": title + " (" + unit + ")",
  });
  svg.appendChild(svgEl("line", { class: "bar-index", x1: labelW, x2: labelW, y1: padY - 2, y2: height - padY + 2 }));

  const drawBar = (y, val, cls) => {
    if (typeof val !== "number" || !isFinite(val)) {
      svg.appendChild(svgEl("line", { class: "bar-missing", x1: labelW, x2: labelW + 24, y1: y + barH / 2, y2: y + barH / 2 }));
      svg.appendChild(svgEl("text", { class: "bar-value", x: labelW + 30, y: y + barH - 1 }, "–"));
      return;
    }
    const w = val > 0 ? Math.max(2, (val / scale) * plotW) : 0;
    svg.appendChild(svgEl("rect", { class: "bar-rect " + cls, x: labelW, y: y, width: w, height: barH, rx: 3 }));
    svg.appendChild(svgEl("text", { class: "bar-value", x: labelW + w + 6, y: y + barH - 1 }, num(val, digits)));
  };

  rows.forEach((it, i) => {
    const y = padY + i * rowH;
    const raw = String(it.label || "–");
    const short = raw.length > 20 ? raw.slice(0, 19) + "…" : raw;
    const lbl = svgEl("text", { class: "bar-label", x: 0, y: y + (paired ? 20 : 12) }, short);
    if (short !== raw) lbl.appendChild(svgEl("title", {}, raw));
    svg.appendChild(lbl);
    if (paired) {
      drawBar(y + 2, it.a, "s1");
      drawBar(y + barH + 5, it.b, "s2");
    } else {
      drawBar(y + 2, it.a, "s1");
    }
  });

  const legend = paired ? h("div.bench-legend",
    h("span", h("i.key.s1"), labelA || "base"),
    h("span", h("i.key.s2"), labelB || "candidate")) : null;
  return h("figure.bench-chart", h("figcaption", title + " (" + unit + ")"), legend, svg);
}

/** harnessRunViz renders KPIs, SVG bar charts, exact numeric table and log tail. */
function harnessRunViz(run, lines) {
  const s = (run && run.summary) || {};
  const rows = s.rows || [];
  const kpiDefs = [
    ["Decode c=1", "decode_c1_tok_s", "tok/s", 1],
    ["Peak agg", "peak_agg_tok_s", "tok/s", 1],
    ["Prefill max", "prefill_max_tok_s", "tok/s", 0],
    ["TTFT p50", "ttft_p50_ms", "ms", 1],
    ["Spec accept", "spec_accept_pct", "%", 1],
    ["Accuracy", "accuracy_pct", "%", 1],
  ];
  const kpis = kpiDefs.filter((k) => s[k[1]] != null)
    .map(([label, key, unit, d]) => factRow(label, num(s[key], d) + " " + unit));
  const chartDefs = [
    ["Decode", "decode_tok_s", "tok/s"],
    ["Aggregate", "agg_tok_s", "tok/s"],
    ["Prefill", "prefill_tok_s", "tok/s"],
    ["Spec accept", "accept_pct", "%"],
  ];
  const charts = chartDefs.map(([title, key, unit]) =>
    harnessBarChart(title, unit, rows.map((r) => ({ label: r.group, a: r[key] })))).filter(Boolean);
  const tail = (lines || []).slice(-40);
  if (!kpis.length && !rows.length && !tail.length) {
    return h("p.small.muted", "No rows or log output yet.");
  }
  const kids = [];
  if (kpis.length) kids.push(h("dl.facts.bench-kpis", kpis));
  if (charts.length) kids.push(h("div.bench-charts", charts));
  if (rows.length) {
    kids.push(h("div.scroll", h("table.bench-table",
      h("thead", h("tr",
        h("th", "Group"), h("th.num", "Decode tok/s"), h("th.num", "Agg tok/s"),
        h("th.num", "Prefill tok/s"), h("th.num", "TTFT ms"), h("th.num", "Accept %"), h("th", "Notes"))),
      h("tbody", rows.map((r) => h("tr",
        h("td", r.group || "–"),
        h("td.num", num(r.decode_tok_s, 1)),
        h("td.num", num(r.agg_tok_s, 1)),
        h("td.num", num(r.prefill_tok_s, 0)),
        h("td.num", num(r.ttft_ms, 1)),
        h("td.num", num(r.accept_pct, 1)),
        h("td", r.extra || "–")))))));
  }
  if (tail.length) {
    kids.push(h("details.bench-fallback",
      h("summary", "Log tail (" + tail.length + " lines)"),
      h("pre.log-lines", tail.join("\n"))));
  }
  return h("div.harness-viz", kids);
}

/** harnessCompareView renders warnings, headline deltas, grouped SVG chart and row deltas. */
function harnessCompareView(cmp) {
  const vKind = (v) => (v === "better" ? "ok" : v === "worse" ? "fail" : "skip");
  const fmtPct = (p) => (p == null ? "–" : (p > 0 ? "+" : "") + num(p, 1) + "%");
  const fmtDelta = (d, u) => (d == null ? "–" : (d > 0 ? "+" : "") + num(d, 1) + (u ? " " + u : ""));
  const name = (r, fb) => (r && (r.tag || (r.id || "").slice(0, 12))) || fb;
  const lbA = name(cmp && cmp.base, "base"), lbB = name(cmp && cmp.cand, "candidate");
  const kids = [];
  for (const w of (cmp && cmp.warnings) || []) kids.push(h("p.err", w));

  const heads = (cmp && cmp.headlines) || [];
  if (heads.length) {
    kids.push(h("div.scroll", h("table.bench-table",
      h("thead", h("tr",
        h("th", "Metric"), h("th.num", "Base"), h("th.num", "Candidate"),
        h("th.num", "Delta"), h("th.num", "%"), h("th", "Verdict"))),
      h("tbody", heads.map((d) => {
        const dec = d.metric === "prefill_max_tok_s" ? 0 : 1;
        return h("tr",
          h("td", d.label || d.metric),
          h("td.num", d.base != null ? num(d.base, dec) + (d.unit ? " " + d.unit : "") : "–"),
          h("td.num", d.cand != null ? num(d.cand, dec) + (d.unit ? " " + d.unit : "") : "–"),
          h("td.num", fmtDelta(d.delta, d.unit)),
          h("td.num", fmtPct(d.pct_change)),
          h("td", statePill(vKind(d.verdict), d.verdict || "na")));
      })) )));
  }

  const rows = (cmp && cmp.rows) || [];
  const metrics = [
    ["Decode", "decode", "tok/s", 1],
    ["Aggregate", "agg", "tok/s", 1],
    ["Prefill", "prefill", "tok/s", 0],
    ["TTFT", "ttft", "ms", 1],
    ["Accept", "accept", "%", 1],
  ];
  const chartMetric = metrics.find(([_, k]) => k !== "ttft" && rows.some((r) => r[k] != null)) ||
    metrics.find(([_, k]) => rows.some((r) => r[k] != null));
  if (chartMetric) {
    const [title, key, unit] = chartMetric;
    const items = rows.filter((r) => r[key] != null)
      .map((r) => ({ label: r.group, a: r[key].base, b: r[key].cand }));
    const chart = harnessBarChart(title, unit, items, lbA, lbB);
    if (chart) kids.push(chart);
  }

  const cols = metrics.filter(([_, k]) => rows.some((r) => r[k] != null));
  if (cols.length) {
    kids.push(h("div.scroll", h("table.bench-table",
      h("thead", h("tr", h("th", "Group"), cols.map(([t, _, u]) => h("th.num", t + " " + u)))),
      h("tbody", rows.map((r) => h("tr", h("td", r.group || "–"), cols.map(([_, k, __, d]) => {
        const m = r[k];
        if (!m) return h("td.num", "–");
        return h("td.num", num(m.base, d) + " → " + num(m.cand, d) + " (" + fmtPct(m.pct_change) + ")");
      })))))));
  }
  return h("div.harness-viz", kids.length ? kids : h("p.small.muted", "No comparable metrics found."));
}
