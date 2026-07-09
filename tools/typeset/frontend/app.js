// Domain: "typeset" or "crop"
const DOMAIN = document.title.includes("裁图") ? "crop" : "typeset";
const SOURCES = { manifest: "../manifest.tsv", events: "../events.tsv" };
const MAX = 32;
const state = { rows: [], stats: null, query: "", sort: "age" };
const $ = (id) => document.getElementById(id);
const setText = (id, val) => { const el = $(id); if (el) el.textContent = val; };
const setHTML = (id, val) => { const el = $(id); if (el) el.innerHTML = val; };

function parseManifest(text) {
  const rows = [];
  text.split(/\r?\n/).forEach((line, idx) => {
    const f = line.trim().split("\t");
    if (!f[0] || (idx === 0 && f[0] === "content_path")) return;
    if (f.length < 4) return;
    rows.push({ contentPath: f[0], sourcePdf: f[1], status: f[2], agentId: f[3] === "-" ? "" : f[3] });
  });
  return rows;
}

function parseEvents(text) {
  const active = new Map(), rounds = new Map(), statuses = new Map();
  text.split(/\r?\n/).forEach((line) => {
    const f = line.trim().split("\t");
    if (!f[0] || f[0] === "timestamp") return;
    const [ev, p, id] = [f[1], f[2], f[3]];
    if (ev === "activate" && id) {
      rounds.set(p, (rounds.get(p) || 0) + 1);
      active.set(id, { agentId: id, contentPath: p, round: rounds.get(p), startedAt: uuidV7Date(id) });
    } else if (ev === "complete" && id) { active.delete(id); }
    else if (ev === "pass" && p) { active.forEach((a, k) => { if (a.contentPath === p) active.delete(k); }); statuses.set(p, "completed"); }
    else if (["block", "risk"].includes(ev) && p) statuses.set(p, ev);
  });
  return { rows: Array.from(active.values()), statuses };
}

function uuidV7Date(id) {
  const h = String(id).replaceAll("-", "");
  if (h.length < 12) return null;
  const ms = Number.parseInt(h.slice(0, 12), 16);
  return Number.isFinite(ms) && ms > 1_600_000_000_000 ? new Date(ms) : null;
}

function fmtAge(d) {
  if (!d) return "-";
  const m = Math.max(0, Math.floor((Date.now() - d) / 60000));
  return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : `${m}m`;
}

function compactPath(p) {
  const parts = p.split("/");
  return parts.length >= 2 ? `${parts[1]} / ${parts.at(-1).replace(/\.tex$/, "")}` : p;
}

function render() {
  const s = state.stats;
  if (!s) return;
  setText("activeCount", s.active);
  setText("freeSlots", s.free);
  setText("progressTotal", `${s.progress.total} 份`);
  setText("processedCount", s.progress.completed);
  setText("processingCount", s.progress.processing);
  setText("pendingCount", s.progress.unprocessed);
  ["processedBar","processingBar","pendingBar"].forEach(id => {
    const el = $(id); if (el) el.style.width = `${(s.progress[id.replace("Bar","")] / (s.progress.total || 1)) * 100}%`;
  });
  setText("loadStatus", `${DOMAIN} @ ${s.loadedAt}`);

  const q = state.query.toLowerCase();
  let rows = state.rows.filter(r => !q || `${r.agentId} ${r.contentPath}`.toLowerCase().includes(q));
  if (state.sort === "path") rows.sort((a, b) => a.contentPath.localeCompare(b.contentPath));
  else rows.sort((a, b) => (b.ageM ?? -1) - (a.ageM ?? -1));

  setHTML("agentRows", rows.length
    ? rows.map(r => `<tr>
        <td><strong title="${r.agentId}">${r.agentId.slice(0, 12)}…</strong></td>
        <td>${compactPath(r.contentPath)}</td>
        <td>round ${r.round}</td>
        <td>${fmtAge(r.startedAt)}</td>
      </tr>`).join("")
    : `<tr><td colspan="4" class="empty-cell">no active agents</td></tr>`);
}

async function load() {
  setText("loadStatus", "loading");
  const btn = $("refreshBtn"); if (btn) btn.disabled = true;
  try {
    const fetcher = (url) => fetch(`${url}?v=${Date.now()}`, { cache: "no-store" }).then(r => { if (!r.ok) throw new Error(`${r.status}`); return r.text(); });
    const [mt, et] = await Promise.all([fetcher(SOURCES.manifest), fetcher(SOURCES.events)]);
    const manifest = parseManifest(mt);
    const parsed = parseEvents(et);
    const rows = parsed.rows.map(r => ({ ...r, ageM: r.startedAt ? Math.floor((Date.now() - r.startedAt) / 60000) : null }));
    const counts = { completed: 0, processing: 0, unprocessed: 0 };
    manifest.forEach(r => { const s = parsed.statuses.get(r.contentPath) || r.status; if (s in counts) counts[s]++; });
    state.rows = rows;
    state.stats = { active: rows.length, free: Math.max(0, MAX - rows.length), progress: { ...counts, total: counts.completed + counts.processing + counts.unprocessed }, loadedAt: new Date().toLocaleString() };
    try { render(); } catch (e) { setText("loadStatus", `render: ${e.message}`); }
  } catch (e) {
    setText("loadStatus", `failed: ${e.message}`);
  } finally {
    const btn = $("refreshBtn"); if (btn) btn.disabled = false;
  }
}

["refreshBtn","copyBtn","searchInput","sortMode"].forEach(id => {
  const el = $(id); if (!el) return;
  if (id === "refreshBtn") el.addEventListener("click", load);
  if (id === "copyBtn") el.addEventListener("click", async () => {
    if (!state.stats) return;
    const t = [`${DOMAIN} active=${state.stats.active} free=${state.stats.free}`, `completed=${state.stats.progress.completed} processing=${state.stats.progress.processing} unprocessed=${state.stats.progress.unprocessed}`, ...state.rows.map(r => `${r.agentId}\t${r.contentPath}\tround=${r.round}\tage=${fmtAge(r.startedAt)}`)].join("\n");
    try { await navigator.clipboard.writeText(t); setText("loadStatus", "copied"); } catch (_) {}
  });
  if (id === "searchInput") el.addEventListener("input", e => { state.query = e.target.value; render(); });
  if (id === "sortMode") el.addEventListener("change", e => { state.sort = e.target.value; render(); });
});

load();
