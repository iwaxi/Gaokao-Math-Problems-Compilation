const DOMAIN = typeof document !== "undefined" && document.title.includes("裁图") ? "crop" : "typeset";
const SOURCES = { manifest: "../manifest.tsv", events: "../events.tsv" };
const MAX_ACTIVE = 32;
const OVERDUE_MINUTES = 30;
const AUTO_REFRESH_MS = 10_000;

const state = {
  rows: [],
  stats: null,
  query: "",
  sort: "age",
  status: "all",
  autoRefresh: true,
  timer: null,
};

const $ = (id) => document.getElementById(id);
const hasActiveAgent = (agentId) => Boolean(agentId && agentId !== "-");
const setText = (id, value) => { const el = $(id); if (el) el.textContent = value; };
const setHTML = (id, value) => { const el = $(id); if (el) el.innerHTML = value; };
const escapeHTML = (value) => String(value ?? "").replace(/[&<>"']/g, (ch) => ({
  "&": "&amp;", "<": "&lt;", ">": "&gt;", "\"": "&quot;", "'": "&#39;",
}[ch]));

function parseManifest(text) {
  const rows = [];
  text.split(/\r?\n/).forEach((line, index) => {
    const fields = line.split("\t");
    if (!fields[0] || (index === 0 && fields[0] === "content_path") || fields.length < 4) return;
    rows.push({
      contentPath: fields[0].trim(),
      sourcePdf: fields[1].trim(),
      status: fields[2].trim(),
      agentId: fields[3].trim() === "-" ? "" : fields[3].trim(),
    });
  });
  return rows;
}

function parseEvents(text) {
  const rows = [];
  let eventRows = 0;

  text.split(/\r?\n/).forEach((line) => {
    const fields = line.split("\t");
    if (!fields[0] || fields[0] === "timestamp" || fields.length < 5) return;
    eventRows++;
    rows.push({
      timestamp: fields[0],
      event: fields[1],
      contentPath: fields[2],
      agentId: fields[3],
      reason: fields[4] || "",
    });
  });

  return { rows, eventRows };
}

function replayQueue(manifest, eventLog) {
  const rows = manifest.map((row) => ({ ...row }));
  const events = Array.isArray(eventLog) ? eventLog : eventLog?.rows || [];
  const retired = new Set();
  const rounds = new Map();
  const activations = new Map();
  const keyFor = (contentPath, agentId) => `${contentPath}\u0000${agentId}`;
  const rebuildIndex = () => new Map(rows.map((row, index) => [row.contentPath, index]));
  let byPath = rebuildIndex();

  const dropActivations = (contentPath) => {
    for (const key of activations.keys()) {
      if (key.startsWith(`${contentPath}\u0000`)) activations.delete(key);
    }
  };

  for (const event of events) {
    const { contentPath, agentId, event: type } = event;
    const reason = String(event.reason ?? "");

    if (type === "restore") {
      if (!reason.trim()) continue;
      const restored = {
        contentPath,
        sourcePdf: reason,
        status: "unprocessed",
        agentId: "",
      };
      const index = byPath.get(contentPath);
      if (index == null) rows.push(restored);
      else rows[index] = restored;
      byPath = rebuildIndex();
      retired.delete(contentPath);
      dropActivations(contentPath);
      continue;
    }

    if (retired.has(contentPath)) continue;
    const index = byPath.get(contentPath);
    if (index == null) continue;
    const row = rows[index];

    switch (type) {
      case "retire":
        rows.splice(index, 1);
        byPath = rebuildIndex();
        retired.add(contentPath);
        dropActivations(contentPath);
        break;
      case "reassign":
        row.sourcePdf = reason;
        break;
      case "activate":
        if (row.status !== "completed") {
          row.status = "processing";
          row.agentId = agentId;
          const round = (rounds.get(contentPath) || 0) + 1;
          rounds.set(contentPath, round);
          activations.set(keyFor(contentPath, agentId), {
            round,
            startedAt: parseTimestamp(event.timestamp),
          });
        }
        break;
      case "complete":
        if (row.agentId === agentId || !agentId) row.agentId = "";
        break;
      case "pass":
        if (row.agentId === agentId) {
          row.status = "completed";
          row.agentId = "";
        }
        break;
      case "block":
        row.agentId = "";
        break;
      case "risk":
        break;
      default:
        break;
    }
  }

  const activeById = new Map();
  for (const row of rows) {
    if (!hasActiveAgent(row.agentId)) continue;
    const activation = activations.get(keyFor(row.contentPath, row.agentId));
    activeById.set(row.agentId, {
      agentId: row.agentId,
      contentPath: row.contentPath,
      round: activation?.round || rounds.get(row.contentPath) || 1,
      startedAt: activation?.startedAt || null,
    });
  }
  const latestStatus = new Map(rows.map((row) => [row.contentPath, row.status]));
  return {
    activeById,
    activations,
    rounds,
    latestStatus,
    eventRows: eventLog?.eventRows || events.length,
    manifest: rows,
  };
}

function parseTimestamp(value) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

function fmtAge(date) {
  if (!date) return "未知";
  const minutes = Math.max(0, Math.floor((Date.now() - date.getTime()) / 60_000));
  if (minutes >= 1440) return `${Math.floor(minutes / 1440)}d ${Math.floor((minutes % 1440) / 60)}h`;
  if (minutes >= 60) return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
  return `${minutes}m`;
}

function agentLabel(agentId) {
  return agentId.split("/").filter(Boolean).at(-1) || agentId;
}

function paperLabel(contentPath) {
  const parts = contentPath.split("/");
  const file = (parts.at(-1) || contentPath).replace(/\.tex$/, "");
  const year = parts.length > 1 ? parts[1] : "";
  return year ? `${year} · ${file}` : file;
}

function rowStatus(row) {
  if (row.ageM == null) return "unknown";
  return row.ageM >= OVERDUE_MINUTES ? "overdue" : "normal";
}

function buildActiveRows(manifest, events) {
  return manifest.filter((manifestRow) => hasActiveAgent(manifestRow.agentId)).map((manifestRow) => {
    const activation = events.activations?.get(`${manifestRow.contentPath}\u0000${manifestRow.agentId}`);
    const eventRow = events.activeById?.get(manifestRow.agentId);
    const startedAt = activation?.startedAt || eventRow?.startedAt || null;
    return {
      agentId: manifestRow.agentId,
      contentPath: manifestRow.contentPath,
      round: activation?.round || eventRow?.round || events.rounds.get(manifestRow.contentPath) || 1,
      startedAt,
      ageM: startedAt ? Math.max(0, Math.floor((Date.now() - startedAt.getTime()) / 60_000)) : null,
      source: eventRow ? "both" : "manifest",
    };
  });
}

function countProgress(manifest, events) {
  const counts = { completed: 0, processing: 0, unprocessed: 0 };
  manifest.forEach((row) => {
    const status = row.status;
    if (status in counts) counts[status]++;
  });
  return { ...counts, total: counts.completed + counts.processing + counts.unprocessed };
}

function render() {
  if (!state.stats) return;
  const stats = state.stats;
  const progress = stats.progress;
  const completionPercent = progress.total ? (progress.completed / progress.total) * 100 : 0;
  const capacityPercent = Math.round((stats.active / MAX_ACTIVE) * 100);

  setText("activeCount", stats.active);
  setText("freeSlots", Math.max(0, MAX_ACTIVE - stats.active));
  setText("capacityPercent", `${capacityPercent}%`);
  setText("progressPercent", `${completionPercent.toFixed(1)}%`);
  setText("progressTotal", `共 ${progress.total} 份`);
  setText("processedCount", progress.completed);
  setText("processingCount", progress.processing);
  setText("pendingCount", progress.unprocessed);

  $("processedBar").style.width = `${(progress.completed / (progress.total || 1)) * 100}%`;
  $("processingBar").style.width = `${(progress.processing / (progress.total || 1)) * 100}%`;
  $("pendingBar").style.width = `${(progress.unprocessed / (progress.total || 1)) * 100}%`;

  let rows = [...state.rows];
  const query = state.query.toLowerCase();
  if (query) rows = rows.filter((row) => `${row.agentId} ${row.contentPath}`.toLowerCase().includes(query));
  if (state.status !== "all") rows = rows.filter((row) => rowStatus(row) === state.status);

  const sorters = {
    age: (a, b) => (b.ageM ?? -1) - (a.ageM ?? -1),
    path: (a, b) => a.contentPath.localeCompare(b.contentPath),
    round: (a, b) => b.round - a.round || a.contentPath.localeCompare(b.contentPath),
    id: (a, b) => a.agentId.localeCompare(b.agentId),
  };
  rows.sort(sorters[state.sort] || sorters.age);

  setText("visibleCount", `${rows.length} / ${state.rows.length}`);
  setHTML("agentRows", rows.length ? rows.map(renderRow).join("") : '<tr><td colspan="5" class="empty-cell">没有匹配的活跃代理</td></tr>');
}

function renderRow(row) {
  const status = rowStatus(row);
  const statusMeta = {
    normal: ["运行中", "active"],
    overdue: ["已超时", "overdue"],
    unknown: ["年龄未知", "unknown"],
  }[status];

  return `<tr>
    <td class="agent-cell">
      <span class="agent-name" title="${escapeHTML(row.agentId)}">${escapeHTML(agentLabel(row.agentId))}</span>
      <span class="agent-id">${escapeHTML(row.agentId)}</span>
    </td>
    <td class="paper-cell">
      <span class="paper-name">${escapeHTML(paperLabel(row.contentPath))}</span>
      <span class="paper-path">${escapeHTML(row.contentPath)}</span>
    </td>
    <td class="round-cell">${row.round}</td>
    <td class="age-cell">${fmtAge(row.startedAt)}</td>
    <td class="status-cell"><span class="badge badge--${statusMeta[1]}">${statusMeta[0]}</span></td>
  </tr>`;
}

function renderDiagnostics(manifest, events, rows, loadedAt) {
  const manifestActive = manifest.filter((row) => hasActiveAgent(row.agentId)).length;
  const eventsActive = events.activeById.size;
  const eventOnly = rows.filter((row) => row.source === "events");
  const manifestOnly = rows.filter((row) => row.source === "manifest");
  const inSync = eventOnly.length === 0 && manifestOnly.length === 0;

  setText("eventsActiveCount", eventsActive);
  setText("knownActiveCount", manifestActive);
  setText("eventRowCount", events.eventRows);
  setText("catalogCount", manifest.length);
  setText("loadedAt", loadedAt.toLocaleString("zh-CN", { hour12: false }));
  setText("diagnosticSummary", inSync ? "状态源一致" : `${eventOnly.length + manifestOnly.length} 项差异`);

  const lines = [];
  if (eventOnly.length) lines.push("仅 events:", ...eventOnly.map((row) => `  ${row.agentId}  ${row.contentPath}`));
  if (manifestOnly.length) lines.push("仅 manifest:", ...manifestOnly.map((row) => `  ${row.agentId}  ${row.contentPath}`));
  setText("diffSummary", lines.length ? lines.join("\n") : "manifest 与 events 的 active agent 一致。");

  const notice = $("syncNotice");
  notice.className = `sync-notice ${inSync ? "sync-notice--ok" : ""}`.trim();
  setText("syncMessage", inSync
    ? `状态源一致 · ${eventsActive} 个活跃代理`
    : `状态源存在差异 · events ${eventsActive} / manifest ${manifestActive}`);
}

async function load() {
  const button = $("refreshBtn");
  const liveState = $("liveState");
  button.disabled = true;
  liveState.className = "live-state";
  setText("loadStatus", "正在刷新");

  try {
    const fetchText = async (url) => {
      const response = await fetch(`${url}?v=${Date.now()}`, { cache: "no-store" });
      if (!response.ok) throw new Error(`${url} ${response.status}`);
      return response.text();
    };
    const [manifestText, eventsText] = await Promise.all([
      fetchText(SOURCES.manifest),
      fetchText(SOURCES.events),
    ]);

    const manifest = parseManifest(manifestText);
    const events = replayQueue(manifest, parseEvents(eventsText));
    const finalManifest = events.manifest;
    const rows = buildActiveRows(finalManifest, events);
    const loadedAt = new Date();

    state.rows = rows;
    state.stats = {
      active: finalManifest.filter((row) => hasActiveAgent(row.agentId)).length,
      progress: countProgress(finalManifest, events),
      loadedAt,
    };

    render();
    renderDiagnostics(finalManifest, events, rows, loadedAt);
    liveState.className = "live-state live-state--ok";
    setText("loadStatus", loadedAt.toLocaleTimeString("zh-CN", { hour12: false, hour: "2-digit", minute: "2-digit", second: "2-digit" }));
  } catch (error) {
    liveState.className = "live-state live-state--error";
    setText("loadStatus", `读取失败：${error.message}`);
    $("syncNotice").className = "sync-notice sync-notice--error";
    setText("syncMessage", `无法读取状态文件：${error.message}`);
  } finally {
    button.disabled = false;
  }
}

function scheduleAutoRefresh() {
  clearInterval(state.timer);
  if (!state.autoRefresh) return;
  state.timer = setInterval(() => {
    if (!document.hidden) load();
  }, AUTO_REFRESH_MS);
}

if (typeof module !== "undefined") {
  module.exports = {
    parseManifest,
    parseEvents,
    replayQueue,
    buildActiveRows,
    countProgress,
  };
}

if (typeof document !== "undefined") {
$("refreshBtn").addEventListener("click", load);
$("copyBtn").addEventListener("click", async () => {
  if (!state.stats) return;
  const progress = state.stats.progress;
  const summary = [
    `${DOMAIN} active=${state.stats.active} free=${Math.max(0, MAX_ACTIVE - state.stats.active)}`,
    `completed=${progress.completed} processing=${progress.processing} unprocessed=${progress.unprocessed}`,
    ...state.rows.map((row) => `${row.agentId}\t${row.contentPath}\tround=${row.round}\tage=${fmtAge(row.startedAt)}`),
  ].join("\n");
  try {
    await navigator.clipboard.writeText(summary);
    setText("loadStatus", "摘要已复制");
  } catch (_) {
    setText("loadStatus", "复制失败");
  }
});

$("searchInput").addEventListener("input", (event) => { state.query = event.target.value; render(); });
$("statusMode").addEventListener("change", (event) => { state.status = event.target.value; render(); });
$("sortMode").addEventListener("change", (event) => { state.sort = event.target.value; render(); });
$("autoRefresh").addEventListener("change", (event) => {
  state.autoRefresh = event.target.checked;
  scheduleAutoRefresh();
});

document.addEventListener("visibilitychange", () => {
  if (!document.hidden && state.autoRefresh) load();
});

load();
scheduleAutoRefresh();
}
