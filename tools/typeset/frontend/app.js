// Domain: "typeset" or "crop" — set per frontend directory
const DOMAIN = document.title.includes("裁图") ? "crop" : "typeset";

const SOURCES = {
  manifest: "../manifest.tsv",
  events: "../events.tsv",
  rules: "../../../AGENTS.md",
};

const FALLBACK = { maxThreads: 32, model: "mimo-v2.5", effort: "high" };

const state = { rows: [], stats: null, query: "", status: "all", sort: "age" };

const $ = (id) => document.getElementById(id);

// ---- parsers ----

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
  const active = new Map();
  const roundsByPath = new Map();
  const statusByPath = new Map();
  let eventCount = 0;

  text.split(/\r?\n/).forEach((line) => {
    const f = line.trim().split("\t");
    if (!f[0] || f[0] === "timestamp") return;
    eventCount++;
    const [event, contentPath, agentId, reason] = [f[1], f[2], f[3], f[4] || ""];

    if (event === "activate" && agentId) {
      const startedAt = uuidV7Date(agentId);
      const round = (roundsByPath.get(contentPath) || 0) + 1;
      roundsByPath.set(contentPath, round);
      active.set(agentId, { agentId, contentPath, round, startedAt, reason });
      return;
    }

    if (event === "complete" && agentId) {
      active.delete(agentId);
      return;
    }

    if (event === "pass" && contentPath) {
      active.forEach((a, id) => { if (a.contentPath === contentPath) active.delete(id); });
      statusByPath.set(contentPath, "completed");
      return;
    }

    if (["block", "risk"].includes(event) && contentPath) {
      statusByPath.set(contentPath, event);
    }
  });

  return { rows: Array.from(active.values()), eventCount, roundsByPath, statusByPath };
}

function uuidV7Date(id) {
  const hex = String(id).replaceAll("-", "");
  if (hex.length < 12) return null;
  const ms = Number.parseInt(hex.slice(0, 12), 16);
  return Number.isFinite(ms) && ms > 1_600_000_000_000 ? new Date(ms) : null;
}

function parseRules(text) {
  const max = text.match(/32/) ? 32 : FALLBACK.maxThreads;
  return { maxThreads: max, model: FALLBACK.model, effort: FALLBACK.effort };
}

// ---- progress ----

function buildProgress(manifestRows, statusByPath) {
  const counts = { completed: 0, processing: 0, unprocessed: 0 };
  manifestRows.forEach((row) => {
    const s = statusByPath.get(row.contentPath) || row.status;
    if (counts.hasOwnProperty(s)) counts[s]++;
  });
  return { ...counts, total: counts.completed + counts.processing + counts.unprocessed };
}

// ---- render ----

function fmtAge(d) {
  if (!d) return "-";
  const m = Math.max(0, Math.floor((Date.now() - d.getTime()) / 60000));
  return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : `${m}m`;
}

function compactPath(p) {
  const parts = p.split("/");
  return parts.length >= 2 ? `${parts[1]} / ${parts.at(-1).replace(/\.tex$/, "")}` : p;
}

function render() {
  const stats = state.stats;
  if (!stats) return;

  $("activeCount").textContent = stats.active;
  $("freeSlots").textContent = stats.free;
  $("overdueCount").textContent = stats.overdue;
  $("duplicateCount").textContent = stats.dup;
  $("progressTotal").textContent = `${stats.progress.total} 份`;
  $("processedCount").textContent = stats.progress.completed;
  $("processingCount").textContent = stats.progress.processing;
  $("pendingCount").textContent = stats.progress.unprocessed;
  $("processedBar").style.width = `${(stats.progress.completed / (stats.progress.total || 1)) * 100}%`;
  $("processingBar").style.width = `${(stats.progress.processing / (stats.progress.total || 1)) * 100}%`;
  $("pendingBar").style.width = `${(stats.progress.unprocessed / (stats.progress.total || 1)) * 100}%`;
  $("loadStatus").textContent = `loaded ${DOMAIN} @ ${stats.loadedAt}`;

  const q = state.query.toLowerCase();
  let rows = state.rows.filter((r) => {
    if (state.status === "overdue" && !r.overdue) return false;
    if (state.status === "duplicate" && !r.duplicate) return false;
    if (q && !(`${r.agentId} ${r.contentPath}`.toLowerCase().includes(q))) return false;
    return true;
  });

  if (state.sort === "path") rows.sort((a, b) => a.contentPath.localeCompare(b.contentPath));
  else if (state.sort === "id") rows.sort((a, b) => a.agentId.localeCompare(b.agentId));
  else rows.sort((a, b) => (b.ageM ?? -1) - (a.ageM ?? -1));

  $("agentRows").innerHTML = rows.length
    ? rows
        .map((r) => {
          const badge = r.overdue ? "overdue" : r.duplicate ? "duplicate" : "active";
          return `<tr>
            <td><strong title="${r.agentId}">${r.agentId.slice(0, 12)}…</strong></td>
            <td>${compactPath(r.contentPath)}</td>
            <td>round ${r.round}</td>
            <td>${fmtAge(r.startedAt)}</td>
            <td><span class="badge badge--${badge}">${badge}</span></td>
          </tr>`;
        })
        .join("")
    : `<tr><td colspan="5" class="empty-cell">no active agents</td></tr>`;
}

// ---- load ----

async function load() {
  $("loadStatus").textContent = "loading";
  $("refreshBtn").disabled = true;
  try {
    const [manifestText, eventsText, rulesText] = await Promise.all([
      fetch(`${SOURCES.manifest}?v=${Date.now()}`, { cache: "no-store" }).then((r) => r.text()),
      fetch(`${SOURCES.events}?v=${Date.now()}`, { cache: "no-store" }).then((r) => r.text()),
      fetch(`${SOURCES.rules}?v=${Date.now()}`, { cache: "no-store" }).then((r) => r.text()).catch(() => ""),
    ]);

    const rules = parseRules(rulesText);
    const manifestRows = parseManifest(manifestText);
    const parsed = parseEvents(eventsText);

    const rows = parsed.rows.map((r) => {
      const ageM = r.startedAt ? Math.floor((Date.now() - r.startedAt.getTime()) / 60000) : null;
      return { ...r, ageM, overdue: ageM != null && ageM >= 30, duplicate: false };
    });

    const dupPaths = new Set();
    const seen = new Set();
    rows.forEach((r) => {
      if (seen.has(r.contentPath)) dupPaths.add(r.contentPath);
      seen.add(r.contentPath);
    });
    rows.forEach((r) => { r.duplicate = dupPaths.has(r.contentPath); });

    state.rows = rows;
    state.stats = {
      active: rows.length,
      free: Math.max(0, rules.maxThreads - rows.length),
      overdue: rows.filter((r) => r.overdue).length,
      dup: dupPaths.size,
      progress: buildProgress(manifestRows, parsed.statusByPath),
      loadedAt: new Date().toLocaleString(),
    };
    render();
  } catch (e) {
    $("loadStatus").textContent = `failed: ${e.message}`;
  } finally {
    $("refreshBtn").disabled = false;
  }
}

$("refreshBtn").addEventListener("click", load);
$("searchInput").addEventListener("input", (e) => { state.query = e.target.value; render(); });
$("statusFilter").addEventListener("change", (e) => { state.status = e.target.value; render(); });
$("sortMode").addEventListener("change", (e) => { state.sort = e.target.value; render(); });
$("copyBtn").addEventListener("click", async () => {
  if (!state.stats) return;
  const text = [
    `domain=${DOMAIN}`,
    `active=${state.stats.active}`,
    `free=${state.stats.free}`,
    `overdue=${state.stats.overdue}`,
    `completed=${state.stats.progress.completed}`,
    `processing=${state.stats.progress.processing}`,
    `unprocessed=${state.stats.progress.unprocessed}`,
    ...state.rows.map((r) => `${r.agentId}\t${r.contentPath}\tround=${r.round}\tage=${fmtAge(r.startedAt)}`),
  ].join("\n");
  try { await navigator.clipboard.writeText(text); $("loadStatus").textContent = "copied"; } catch (_) {}
});

load();
