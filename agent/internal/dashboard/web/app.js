const view = document.querySelector("#view");
const status = document.querySelector("#status");
const text = (v) =>
  String(v ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
const number = (n, digits = 2) =>
  n == null
    ? "Unavailable"
    : Number(n).toLocaleString("en-US", { maximumFractionDigits: digits });
const gib = (n) => (n == null ? "Unavailable" : number(n / 2 ** 30) + " GiB");
const mib = (n) => (n == null ? "Unavailable" : number(n / 2 ** 20) + " MiB");
const pct = (n) => (n == null ? "Unavailable" : number(n * 100, 1) + "%");
function observedWindow(seconds) {
  if (seconds == null) return "Unavailable";
  for (const [scale, unit] of [
    [86400, "day"],
    [3600, "hour"],
    [60, "minute"],
    [1, "second"],
  ]) {
    if (seconds >= scale || scale === 1) {
      const amount = number(seconds / scale);
      return amount + " " + unit + (amount === "1" ? "" : "s");
    }
  }
}
const stamp = (t) =>
  t
    ? new Date(t).toISOString().replace("T", " ").slice(0, 19) + " UTC"
    : "Unavailable";
const time = (t) => stamp(t).slice(11, 19);
const params = () => new URLSearchParams(location.search);
const sections = {
  overview: "Overview",
  sizing: "Sizing evidence",
  timeline: "Memory timeline",
  flow: "Decision flow",
  candidate: "Candidate check",
  plans: "Plan comparison",
  fixes: "Fix history",
};
const directions = {
  smaller_size_fits: "A smaller size fits the observed load.",
  keep_watching: "Keep watching before changing plans.",
  investigate_pressure: "Investigate memory pressure first.",
  needs_more_memory: "More memory or a fix is needed.",
  keep_plan: "Keep the current plan.",
};
const verdicts = {
  ruled_out: "Candidate ruled out",
  supported: "Candidate supported",
  more_observation_needed: "More observation needed",
};
const scenarios = {
  backup_shortfall: "Sunday backup",
  backup_unobserved: "Unobserved backup",
  covered: "Covered workload",
  coarse_shortfall: "Older evidence",
  oom: "Recorded OOM",
};
const periods = {
  current: "Full backup window",
  backup: "Backup minute",
  "before-backup": "Before backup",
  peak: "Two-workload peak",
};
const mode = await fetch("./mode.json")
  .then((r) => r.json())
  .catch(() => ({ sample: false }));
const token = new URLSearchParams(location.hash.slice(1)).get("key");
if (token) {
  sessionStorage.setItem("snugbox.session", token);
  history.replaceState(null, "", location.pathname + location.search);
}
let request,
  audit,
  lastGood,
  sequence = 0;
const cache = new Map();
const link = (changes) => {
  const query = params();
  for (const [k, v] of Object.entries(changes)) {
    if (v == null) query.delete(k);
    else query.set(k, v);
  }
  return "?" + query.toString();
};
const anchor = (label, changes, cls = "") =>
  `<a class="${cls}" href="${text(link(changes))}">${text(label)}</a>`;
const metric = (label, value, detail, changes) =>
  `<a class="metric" href="${text(link(changes))}"><span>${text(label)}</span><strong>${text(value)}</strong><small>${text(detail)} ↗</small></a>`;
const panel = (title, body, id = "") =>
  `<section class="panel" id="${text(id)}"><h2>${text(title)}</h2>${body}</section>`;
const table = (heads, rows) =>
  `<div class="tablewrap"><table><thead><tr>${heads.map((h) => `<th scope="col">${text(h)}</th>`).join("")}</tr></thead><tbody>${rows.map((row) => "<tr>" + row.map((x) => "<td>" + x + "</td>").join("") + "</tr>").join("")}</tbody></table></div>`;
const simpleRows = (rows) =>
  table(
    ["Measurement", "Value"],
    rows.map((row) => row.map(text)),
  );
const controls = (label, key, options, value) =>
  `<label>${text(label)}<select data-param="${key}">${Object.entries(options)
    .map(
      ([k, v]) =>
        `<option value="${text(k)}" ${k === value ? "selected" : ""}>${text(v)}</option>`,
    )
    .join("")}</select></label>`;
const iso = (t) => new Date(t).toISOString().replace(".000Z", "Z");
function nav(changes) {
  history.pushState(null, "", link(changes));
  render();
}
async function read(path, signal, plain = false) {
  const res = await fetch(path, {
    signal,
    cache: "no-store",
    headers: mode.sample
      ? {}
      : {
          Authorization:
            "Bearer " + (sessionStorage.getItem("snugbox.session") || ""),
        },
  });
  if (!res.ok)
    throw new Error((await res.text()).trim() || "Local data unavailable.");
  return plain ? res.text() : res.json();
}
async function sample(name, signal) {
  if (!cache.has(name))
    cache.set(name, await read("./sample/" + name + ".json", signal));
  return cache.get(name);
}
const dir = (a) =>
  a.direction ||
  (a.advice?.withheld
    ? "investigate_pressure"
    : a.estimate?.confidence === "low"
      ? "keep_watching"
      : "");
const confidence = (a) =>
  a.estimate?.confidence_reason ||
  (a.estimate?.confidence === "low"
    ? "Early estimate. Keep watching before changing plans."
    : "This saved report omits the confidence explanation.");
function headline(a) {
  return (
    directions[dir(a)] ||
    a.headline ||
    "Inspect the saved audit before changing plans."
  );
}
function overview(a) {
  const e = a.estimate,
    change =
      dir(a) === "investigate_pressure"
        ? "Review the triggering evidence"
        : "Trace the sizing decision";
  const chooser = mode.sample
    ? `<div class="controls row">${controls("Sample audit", "audit", { baseline: "Covered baseline", blocked: "Recent OOM" }, params().get("audit") || "baseline")}</div>`
    : "";
  return `<h1>Can this server use a smaller plan?</h1><p class="lede">${text(a.host || "Local server")} · Collected ${stamp(a.ended)}</p>${chooser}
 <div class="banner ${a.advice.withheld ? "danger" : ""}"><h2>${text(headline(a))}</h2><p>${text(
   a.advice.withheld
     ? (a.risks || [])
         .filter((x) => ["kills", "pressure", "swapping"].includes(x.kind))
         .map((x) => x.text)
         .join(" ") || a.headline
     : confidence(a),
 )}</p><div class="actions">${anchor(change, { view: "flow", stage: a.advice.withheld ? "guards" : "size" }, "button")}</div></div>
 <div class="grid">${metric("Snug size", gib(e.snug_bytes), "Need, headroom and cache", { view: "sizing" })}${metric("Observed window", observedWindow(a.window_seconds), number(a.samples) + " samples", { view: "timeline" })}${metric("Confidence", e.confidence, pct(e.coverage) + " coverage", { view: "sizing", part: "confidence" })}</div>
 ${panel("Would this plan cover the next backup?", `<p>Compare the frozen estimate with the later workload, down to the deciding minute.</p>${anchor("Open candidate check", { view: "candidate" }, "button secondary")}`)}`;
}
function sizing(a) {
  const e = a.estimate,
    i = e.inputs || {},
    part = params().get("part") || "need";
  const labels = {
    need: "Memory need",
    headroom: "Burst headroom",
    cache: "Cache allowance",
    confidence: "Confidence",
  };
  const amounts = {
    need: e.need_bytes,
    headroom: e.headroom_bytes,
    cache: e.cache_bytes,
  };
  const detail = {
    need: [
      ["Highest hard memory", gib(i.hard_max_bytes)],
      ["99.9th percentile working set", gib(i.working_set_q999_bytes)],
      [
        "Winning input",
        e.need_from_hard
          ? "Highest hard memory"
          : "99.9th percentile working set",
      ],
    ],
    headroom: [
      [
        "Winning rule",
        {
          share: "10% of need",
          burst: "1.2 × largest 60-second rise",
          minimum: "256 MiB floor",
        }[e.headroom_rule] || "Unavailable",
      ],
      ["Largest 60-second rise", gib(i.max_rise_bytes)],
      ["Base headroom", gib(i.base_headroom_bytes)],
      ["Kernel peak sum", gib(i.kernel_peak_sum_bytes)],
      ["Kernel comparison", gib(i.kernel_peak_sampled_bytes)],
      ["Kernel addition already included", gib(e.peak_addition_bytes)],
    ],
    cache: [
      ["Hot cache, 99th percentile", gib(i.hot_file_q99_bytes)],
      ["Rule", "Half the hot-cache percentile with a 256 MiB floor"],
      ["Applied allowance", gib(e.cache_bytes)],
    ],
    confidence: [
      ["Observation", stamp(a.started) + " to " + stamp(a.ended)],
      ["Coverage", pct(e.coverage)],
      ["Reason", confidence(a)],
    ],
  };
  return `<h1>Sizing evidence</h1><p class="lede">${text(headline(a))}</p><div class="grid">${["need", "headroom", "cache"].map((k) => metric(labels[k], gib(amounts[k]), number(amounts[k]) + " bytes", { part: k })).join("")}</div><div class="banner"><h2>${gib(e.snug_bytes)} snug size</h2><p>${number(e.need_bytes)} + ${number(e.headroom_bytes)} + ${number(e.cache_bytes)} = ${number(e.snug_bytes)} bytes</p></div>
 <div class="controls row">${controls("Inspect component", "part", labels, part)}</div>${panel(labels[part] || labels.need, simpleRows(detail[part] || detail.need))}${panel("Observation quality", "<p>" + text(confidence(a)) + "</p>" + (a.data_quality?.unread || []).map((g) => "<p>" + text(g.what) + " · " + text(g.why) + "</p>").join(""))}`;
}
function flow(a) {
  const stage = params().get("stage") || "size",
    u = a.estimate.upward || {};
  const stages = [
    ["window", "Observed window"],
    ["size", "Sizing rule"],
    ["guards", "Pressure guards"],
    ["decision", "Plan decision"],
  ];
  const details = {
    window: text(confidence(a)),
    size: text(
      gib(a.estimate.snug_bytes) +
        " including headroom from the " +
        a.estimate.headroom_rule +
        " rule.",
    ),
    guards:
      simpleRows([
        [
          "Full pressure",
          u.pressure_available === false || u.pressure_available == null
            ? "Unavailable"
            : pct(u.pressure_full_share),
        ],
        [
          "Dated / undated OOM kills",
          u.oom_available !== true
            ? "Unavailable"
            : number(u.recent_kills) + " / " + number(u.undated_kills),
        ],
        [
          "Swap-in intervals",
          u.swap_available !== true
            ? "Unavailable"
            : number(u.swap_in_intervals) + " of " + number(u.intervals),
        ],
      ]) + (a.risks || []).map((k) => "<p>" + text(k.text) + "</p>").join(""),
    decision: text(headline(a)),
  };
  return `<h1>Decision flow</h1><p class="lede">Follow the observations and rules behind this audit.</p><div class="panel flow" aria-label="Decision stages">${stages.map(([k, v]) => anchor(v, { stage: k })).join('<span aria-hidden="true">→</span>')}</div>${panel(stages.find((s) => s[0] === stage)?.[1] || "Evidence", details[stage] || details.size)}<details><summary>Stages as a list</summary><ol>${stages.map(([k, v]) => "<li>" + anchor(v, { stage: k }) + "</li>").join("")}</ol></details>${anchor("Inspect plan constraints", { view: "plans" }, "button secondary")}`;
}
function chart(cur, prior) {
  const W = 760,
    H = 180,
    L = 70,
    R = 18,
    T = 15,
    B = 33,
    points = cur.points || [],
    before = prior?.points || [];
  if (!points.length)
    return "<p>No samples were retained in this time range.</p>";
  const yMax = Math.max(
    1,
    ...points.concat(before).map((p) => p.host_hard_bytes),
  );
  const x = (v, w) =>
    L +
    ((Date.parse(v) - Date.parse(w.from)) /
      (Date.parse(w.to) - Date.parse(w.from))) *
      (W - L - R);
  const y = (v) => T + (1 - v / yMax) * (H - T - B);
  const paths = (series, w) => {
    let d = "",
      prev;
    for (const p of series) {
      const gap =
        prev &&
        (w.gaps || []).some(
          (g) =>
            Date.parse(g.from) < Date.parse(p.time) &&
            Date.parse(g.to) > Date.parse(prev.time),
        );
      d +=
        (prev && !gap ? "L" : "M") +
        x(p.time, w).toFixed(2) +
        " " +
        y(p.host_hard_bytes).toFixed(2) +
        " ";
      prev = p;
    }
    return d;
  };
  const selected = cur.selected;
  return `<svg class="plot" viewBox="0 0 ${W} ${H}" role="group" aria-label="Host hard memory in MiB by UTC time. Select a sample or use the table below.">
 ${[0, 0.5, 1].map((v) => `<line x1="${L}" x2="${W - R}" y1="${y(v * yMax)}" y2="${y(v * yMax)}" stroke="#cbd4cf"/><text x="2" y="${y(v * yMax) + 4}">${number((yMax * v) / 2 ** 20, 0)}</text>`).join("")}
 ${before.length ? `<path d="${paths(before, prior)}" stroke="#557482" stroke-dasharray="6 4" stroke-width="3" fill="none"/>` : ""}
 <path d="${paths(points, cur)}" stroke="#94600c" stroke-width="3" fill="none"/>
 ${points.map((p) => `<a href="${text(link({ at: p.time, work: null }))}" aria-label="Select ${time(p.time)} UTC, ${mib(p.host_hard_bytes)}"><circle cx="${x(p.time, cur)}" cy="${y(p.host_hard_bytes)}" r="${p.time === selected?.time ? 6 : 3.5}" fill="${p.time === selected?.time ? "#193b48" : "#94600c"}"/></a>`).join("")}
 <text x="${L}" y="${H - 7}">${time(cur.from)} UTC</text><text text-anchor="end" x="${W - R}" y="${H - 7}">${time(cur.to)} UTC</text></svg>`;
}
function timelineData(a, q) {
  let to = q.get("to") || iso(Math.floor(Date.parse(a.ended) / 1000) * 1000),
    from = q.get("from") || iso(Date.parse(to) - 15 * 60000);
  return { from, to };
}
async function timeline(a, q, signal) {
  let cur,
    prior,
    details,
    sel,
    period = q.get("period") || "current",
    compare = q.get("compare") === "1",
    at = q.get("at");
  if (mode.sample) {
    const caseMinutes = Object.keys(scenarios).map((k) => k + "-minute");
    const data = await sample(
      Object.hasOwn(periods, period) || caseMinutes.includes(period)
        ? period
        : "current",
      signal,
    );
    cur = { ...data.timeline };
    details = data.details;
    if (at) cur.selected = (details || []).find((s) => s.time === at) || null;
    if (compare && ["backup", "current"].includes(period)) {
      const before = await sample(
        period === "backup" ? "before-backup" : "previous",
        signal,
      );
      prior = before.timeline;
    }
  } else {
    const w = timelineData(a, q),
      url = new URLSearchParams(w);
    if (at) url.set("at", at);
    cur = await read("./api/timeline?" + url, signal);
    if (compare) {
      const d = Date.parse(w.to) - Date.parse(w.from),
        p = new URLSearchParams({
          from: iso(Date.parse(w.from) - d),
          to: w.from,
        });
      if (at) p.set("at", iso(Date.parse(at) - d));
      prior = await read("./api/timeline?" + p, signal);
    }
  }
  sel = cur.selected;
  const cs = sel?.contributors || [],
    id = q.get("work"),
    work = cs.find((c) => c.id === id);
  const recorded = (a.workloads || []).find((w) => w.id === work?.id);
  const range = mode.sample
    ? controls(
        "Observation window",
        "period",
        period.endsWith("-minute")
          ? { ...periods, [period]: "Deciding interval" }
          : periods,
        period,
      )
    : `<form id="range" class="controls row"><label>From (UTC)<input required name="from" type="datetime-local" step="1" value="${cur.from.slice(0, 19)}"></label><label>To (UTC)<input required name="to" type="datetime-local" step="1" value="${cur.to.slice(0, 19)}"></label><button>Apply range</button></form>`;
  const summary = sel
    ? `<p>${stamp(sel.time)} · Host hard memory <strong>${mib(sel.host_hard_bytes)}</strong> · Combined workload hard memory <strong>${mib(sel.workload_hard_bytes)}</strong></p><p class="meta">${text(sel.attribution)}</p>`
    : "<p>No observation at the selected timestamp.</p>";
  const rows = cs.map((c) => [
    anchor(c.name || c.id, { work: c.id, at: sel.time }),
    text(c.kind),
    mib(c.hard_bytes),
    mib(c.working_set_bytes),
  ]);
  const points = table(
    ["Time (UTC)", "Host hard", "Workload hard"],
    (cur.points || []).map((p) => [
      anchor(time(p.time), { at: p.time, work: null }),
      mib(p.host_hard_bytes),
      mib(p.workload_hard_bytes),
    ]),
  );
  const aligned =
    prior && sel
      ? at && mode.sample
        ? (prior.points || []).find(
            (p) =>
              Date.parse(p.time) - Date.parse(prior.from) ===
              Date.parse(sel.time) - Date.parse(cur.from),
          )
        : prior.selected
      : null;
  return `<h1>Memory timeline</h1><p class="lede">Select an observation to see the workloads measured with it.</p><div class="controls row">${range}${!mode.sample || ["backup", "current"].includes(period) ? anchor(compare ? "Hide comparison" : "Compare prior window", { compare: compare ? null : "1" }, "button secondary") : ""}</div>
 ${panel("Host hard memory", `<div class="legend"><span><i class="current-key"></i>Selected window</span>${prior ? '<span><i class="prior-key"></i>Prior window, aligned to start</span>' : ""}</div>${chart(cur, prior)}<p class="meta">MiB · UTC · ${number(cur.resolution_seconds)} s source resolution · ${number(cur.display_bucket_seconds)} s chart buckets · ${number(cur.samples)}/${number(cur.expected_samples)} expected samples · ${pct(cur.coverage)} coverage · ${(cur.gaps || []).length} gaps</p>${prior ? `<p>Prior window ${stamp(prior.from)} to ${time(prior.to)} UTC · ${pct(prior.coverage)} coverage · ${prior.resolution_seconds} s resolution. ${aligned ? "Selected host demand change " + mib(sel.host_hard_bytes - aligned.host_hard_bytes) + "." : "No comparable observation."}</p>` : ""}<details><summary>Accessible sample table</summary>${points}</details>`)}
 ${panel("Workloads at the selection", summary + (rows.length ? table(["Workload", "Kind", "Hard memory", "Working set"], rows) : ""))}
 ${
   work
     ? panel(
         work.name || work.id,
         simpleRows([
           ["Timestamp", stamp(sel.time)],
           ["Recorded identity", work.id],
           ["Kind", work.kind],
           ["Hard memory", mib(work.hard_bytes)],
           ["Hot file cache", mib(work.hot_file_bytes)],
           ["Current memory", mib(work.current_bytes)],
           ["Interval pressure", "Unavailable at this point"],
           [
             "Audit-window pressure",
             recorded?.pressured ? "Observed" : "No positive evidence recorded",
           ],
           ["Audit-window OOM kills", number(recorded?.oom_kills_in_window)],
         ]) + anchor("Inspect audit findings", { view: "fixes" }),
       )
     : ""
 }`;
}
async function candidateView(q, signal) {
  const chosen = Object.hasOwn(scenarios, q.get("case"))
    ? q.get("case")
    : "backup_shortfall";
  const r = mode.sample
    ? await sample(chosen, signal)
    : await read("./api/candidate", signal);
  const m = r.decisive_minute,
    bad = r.verdict === "ruled_out",
    w = r.decision_window || m,
    margin = r.worst_margin_bytes;
  const href = w
    ? {
        view: "timeline",
        period: mode.sample ? chosen + "-minute" : null,
        from: w.from,
        to: w.to,
        at:
          r.contributor_time &&
          r.contributor_time >= w.from &&
          r.contributor_time < w.to
            ? r.contributor_time
            : null,
        work: null,
      }
    : null;
  return `<h1>Would the smaller plan cover the backup?</h1><p class="lede">${text(r.candidate)} · ${text(r.mode)} · ${text(r.timezone)}</p>${mode.sample ? `<div class="controls row">${controls("Follow-up evidence", "case", scenarios, chosen)}</div>` : ""}
 <div class="banner ${bad ? "danger" : ""}"><div class="eyebrow">Follow-up verdict</div><h2>${text(verdicts[r.verdict] || r.verdict)}</h2><p>${text(r.reason)} ${text(r.next_action)}</p></div>
 <div class="grid">${metric("Frozen requirement", mib(r.baseline_required_bytes), "At proposal cutoff", { view: "sizing" })}${metric("Candidate usable RAM", mib(r.usable_bytes), r.usable_estimated ? "Catalogue estimate" : "Measured capacity", { view: "plans" })}${metric("Worst supported margin", mib(margin), margin < 0 ? "Shortfall" : "Candidate minus required", href || { view: "candidate" })}</div>
 ${panel(
   "Deciding observation",
   simpleRows([
     [
       "Critical window",
       stamp(r.critical_window.from) + " to " + stamp(r.critical_window.to),
     ],
     [
       "Worst minute",
       m ? stamp(m.from) + " to " + time(m.to) + " UTC" : "Unavailable",
     ],
     ["Required RAM in that minute", mib(m?.required_bytes)],
     [
       "Coverage",
       number(r.samples) +
         " of " +
         number(r.expected_samples) +
         " samples · " +
         pct(r.coverage),
     ],
     ["Workload evidence", r.workload_evidence],
   ]) + (href ? anchor("Inspect deciding interval", href, "button") : ""),
 )}
 ${panel(
   "Frozen proposal",
   simpleRows([
     [
       "Baseline window",
       stamp(r.baseline.from) + " to " + stamp(r.baseline.to),
     ],
     ["Cutoff", stamp(r.cutoff)],
     [
       "Baseline confidence",
       r.baseline_confidence + " · " + pct(r.baseline_coverage),
     ],
     ["Model", r.model],
     ["Bundled catalogue date", r.catalogue_checked],
     [
       "Estimated monthly savings",
       r.estimated_saving_cents == null
         ? "Unknown"
         : number(r.estimated_saving_cents / 100) + " " + r.currency,
     ],
   ]),
 )}
 ${panel("Local change-ticket report", "<p>" + text((r.unknowns || []).join(" ")) + '</p><div class="actions"><button data-export="md">Download Markdown</button><button data-export="json">Download JSON</button></div>')}`;
}
async function plans(a, q, signal) {
  let list;
  try {
    list = mode.sample
      ? await sample("plans", signal)
      : await read("./api/plans", signal);
  } catch (err) {
    if (signal.aborted) throw err;
    list = [];
  }
  if (!list.length)
    return (
      "<h1>Plan comparison</h1>" +
      panel(
        "Saved catalogue options",
        table(
          ["Plan", "Usable RAM", "Bundled monthly price"],
          (a.advice.plans || []).map((p) => [
            text(p.label),
            mib(p.usable_bytes),
            number(p.monthly_cents / 100) + " " + text(a.advice.currency),
          ]),
        ) + "<p>Full exclusion details are unavailable in this report.</p>",
      )
    );
  const entry =
      list.find((p) => p.provider + "/" + p.id === q.get("plan")) || list[0],
    opts = Object.fromEntries(
      list.map((p) => [p.provider + "/" + p.id, p.provider + " / " + p.label]),
    );
  const checks = [
    ["RAM", mib(entry.required.ram_bytes), mib(entry.usable_bytes), "ram"],
    [
      "CPU",
      number(entry.required.cpu_cores) + " cores",
      number(entry.vcpus) + " vCPU",
      "cpu",
    ],
    [
      "Disk with margin",
      mib(entry.required.disk_bytes),
      mib(entry.disk_bytes),
      "disk",
    ],
    [
      "Monthly transfer with margin",
      mib(entry.required.transfer_bytes),
      mib(entry.transfer_bytes),
      "transfer",
    ],
  ];
  return `<h1>Plan comparison</h1><p class="lede">Bundled catalogue checked ${text(entry.catalogue_checked)} · ${text(entry.region_assumption)}</p><div class="controls row">${controls("Catalogue candidate", "plan", opts, entry.provider + "/" + entry.id)}</div>${panel(
    entry.label,
    table(
      ["Constraint", "Observed requirement", "Candidate", "Result"],
      checks.map(([n, req, cap, k]) => [
        n,
        req,
        cap,
        entry.failed?.includes(k) ? "Excluded" : "Fits observed input",
      ]),
    ) +
      `<p>${text((entry.failed || []).length ? "Excluded by " + entry.failed.join(", ") : "Qualifies for the measured constraints.")} ${entry.usable_measured ? "Usable RAM measured on the host." : "Usable RAM is estimated."}</p>`,
  )}${panel(
    "Price and assumptions",
    simpleRows([
      [
        "Bundled monthly price",
        number(entry.monthly_cents / 100) + " " + entry.currency,
      ],
      [
        "Estimated monthly savings",
        entry.estimated_saving_cents == null
          ? "Unknown"
          : number(entry.estimated_saving_cents / 100) + " " + entry.currency,
      ],
      ["Unmeasured inputs", (entry.unknown || []).join(", ") || "None listed"],
    ]),
  )}`;
}
async function fixes(a, q, signal) {
  let journal;
  try {
    journal = mode.sample
      ? await sample("changes", signal)
      : mode.saved
        ? { error: "This saved audit has no attached helper journal." }
        : await read("./api/changes", signal);
  } catch (err) {
    if (signal.aborted) throw err;
    journal = { error: err.message };
  }
  const proposals = a.fixes || [];
  const display = (c) =>
    c.state === "undone"
      ? {
          root: "Manually undone",
          snugboxd: "Automatically rolled back",
          helper: "Rolled back by the helper",
        }[c.undo_actor] || "Undone � actor unrecorded"
      : c.state;
  const records = (journal.changes || []).map((c) => {
    const values = (c.changes || []).map((x) => [
      text(x.target),
      text(x.old || (x.file ? "No prior contents recorded" : "Unavailable")),
      text(x.new || "Unavailable"),
    ]);
    const timing = [
      ["Applied transaction", c.id],
      ["Verification began", stamp(c.verify_started)],
      ["Last journal transition", stamp(c.since)],
    ];
    if (c.verify_ends)
      timing.push(["Scheduled verification end", stamp(c.verify_ends)]);
    const observed =
      mode.sample && c.kernel_readback
        ? table(
            ["Kernel setting", "Saved", "Applied", "After rollback"],
            c.kernel_readback.map((x) => x.map(text)),
          )
        : "";
    return `<details><summary>${text(c.kind)} � ${text(display(c))} � ${stamp(c.started)}</summary><p>${text(c.reason || c.trouble || "")}</p>${simpleRows(timing)}${table(["Target", "Before", "Applied change"], values)}${observed}</details>`;
  });
  return (
    "<h1>Fix history</h1><p class='lede'>Review findings, dry-run previews and the helper�s recorded outcomes.</p>" +
    panel(
      "Proposed fixes",
      proposals.length
        ? table(
            ["Finding", "Preview from the CLI"],
            proposals.map((f, i) => [
              text(f.title || f.kind),
              "<code>snugbox fit --dry-run " +
                number(f.number || i + 1) +
                "</code>",
            ]),
          )
        : "<p>No proposals in this audit.</p>",
    ) +
    panel(
      "Helper journal",
      records.join("") ||
        "<p>" + text(journal.error || "No changes recorded.") + "</p>",
    ) +
    "<p>Inspect the current local journal with <code>snugbox fit --status</code>.</p>"
  );
}
async function render() {
  const id = ++sequence;
  request?.abort();
  const ctl = new AbortController();
  request = ctl;
  const timeout = setTimeout(() => ctl.abort("timeout"), 12000);
  const q = params(),
    name = Object.hasOwn(sections, q.get("view")) ? q.get("view") : "overview";
  document.title = sections[name] + " · Snugbox";
  document.querySelector("#breadcrumb").textContent =
    "Investigation / " + sections[name];
  document.querySelector("#scope").textContent = mode.sample
    ? "Local demonstration"
    : mode.saved
      ? "Saved audit"
      : "Local watcher";
  for (const a of document.querySelectorAll("nav a")) {
    a.href = link({ view: a.dataset.view });
    if (a.dataset.view === name) a.setAttribute("aria-current", "page");
    else a.removeAttribute("aria-current");
  }
  view.setAttribute("aria-busy", "true");
  status.textContent = "";
  try {
    let warning = "",
      state;
    if (!mode.sample && !mode.saved) {
      try {
        state = await read("./api/status", ctl.signal);
      } catch (err) {
        if (ctl.signal.aborted) throw err;
        warning = err.message;
      }
    }
    if (
      state?.last_sample &&
      Date.now() - Date.parse(state.last_sample) >
        Math.max(60e3, (3 * state.interval) / 1e6)
    )
      warning =
        "Watcher samples are stale. Last reading " +
        stamp(state.last_sample) +
        ".";
    const a = mode.sample
      ? await sample(
          q.get("audit") === "blocked" ? "blocked-audit" : "audit",
          ctl.signal,
        )
      : await read("./api/audit", ctl.signal);
    const body = await {
      overview: () => overview(a),
      sizing: () => sizing(a),
      flow: () => flow(a),
      timeline: () => timeline(a, q, ctl.signal),
      candidate: () => candidateView(q, ctl.signal),
      plans: () => plans(a, q, ctl.signal),
      fixes: () => fixes(a, q, ctl.signal),
    }[name]();
    if (id !== sequence) return;
    audit = a;
    lastGood = { selection: location.search, body, read: Date.now() };
    view.innerHTML = body;
    document.querySelector("#session").textContent = mode.sample
      ? "Demonstration data · stored locally"
      : a.host || "Local server";
    if (warning)
      status.innerHTML = '<p class="notice">' + text(warning) + "</p>";
  } catch (err) {
    if (id !== sequence) return;
    const msg = ctl.signal.aborted
      ? "The refresh timed out. Retry when the watcher responds."
      : err.message;
    const cached = lastGood && lastGood.selection === location.search;
    const stale = cached ? " Showing the last successful reading from " + stamp(lastGood.read) + "." : "";
    status.innerHTML = '<p class="notice">' + text(msg + stale) + "</p>";
    view.innerHTML =
      cached
        ? lastGood.body
        : `<h1>${text(sections[name])}</h1>${panel("Evidence unavailable", "<p>Start the watcher with <code>sudo snugbox watch install</code> or open a saved audit. Refresh after a sample arrives.</p>")}`;
  } finally {
    clearTimeout(timeout);
    if (id === sequence) view.setAttribute("aria-busy", "false");
  }
}
document.addEventListener("click", async (e) => {
  const a = e.target.closest("a");
  if (
    a &&
    a.origin === location.origin &&
    a.pathname === location.pathname &&
    a.search &&
    !e.ctrlKey &&
    !e.metaKey &&
    !e.shiftKey
  ) {
    e.preventDefault();
    history.pushState(null, "", a.href);
    render();
    return;
  }
  const btn = e.target.closest("[data-export]");
  if (!btn) return;
  try {
    const ext = btn.dataset.export,
      choice = params().get("case"),
      scenario = Object.hasOwn(scenarios, choice) ? choice : "backup_shortfall";
    const data = await read(
      mode.sample
        ? "./sample/" + scenario + "." + ext
        : ext === "md"
          ? "./api/report.md"
          : "./api/candidate",
      undefined,
      true,
    );
    const url = URL.createObjectURL(
      new Blob([data], {
        type: ext === "md" ? "text/markdown" : "application/json",
      }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = "snugbox-candidate." + ext;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  } catch (err) {
    status.textContent = err.message;
  }
});
document.addEventListener("change", (e) => {
  const k = e.target.dataset.param;
  if (k)
    nav({
      [k]: e.target.value,
      ...(k === "period" ? { at: null, work: null, from: null, to: null } : {}),
    });
});
document.addEventListener("submit", (e) => {
  if (e.target.id === "range") {
    e.preventDefault();
    const data = new FormData(e.target);
    nav({
      from: iso(data.get("from") + "Z"),
      to: iso(data.get("to") + "Z"),
      at: null,
      work: null,
    });
  }
});
document.querySelector("#refresh").addEventListener("click", render);
addEventListener("popstate", render);
render();
