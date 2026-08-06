const SOURCE = "../../../tmp/condition-tail-dashboard.json";
const AUTO_REFRESH_MS = 10_000;
const STALE_AFTER_SECONDS = 15 * 60;

const state = {
  snapshot: null,
  rows: [],
  query: "",
  sort: "year",
  status: "all",
  autoRefresh: true,
  timer: null,
};

const $ = (id) => document.getElementById(id);
const setText = (id, value) => {
  const element = $(id);
  if (element) element.textContent = value;
};
const setHTML = (id, value) => {
  const element = $(id);
  if (element) element.innerHTML = value;
};
const escapeHTML = (value) => String(value ?? "").replace(/[&<>"']/g, (character) => ({
  "&": "&amp;",
  "<": "&lt;",
  ">": "&gt;",
  '"': "&quot;",
  "'": "&#39;",
}[character]));

function paperLabel(contentPath) {
  const parts = contentPath.split("/");
  const file = (parts.at(-1) || contentPath).replace(/\.tex$/, "");
  const year = parts.length > 1 ? parts[1] : "";
  return year ? `${year} · ${file}` : file;
}

function threadLabel(threadId) {
  return threadId ? threadId.slice(-12) : "未知线程";
}

function statusMeta(row) {
  return {
    first_round: ["首轮处理中", "active"],
    review_after_change: ["修改后复审", "review"],
    awaiting_second_pass: ["等待第二次 PASS", "pass1"],
  }[row.state] || ["状态未知", "unknown"];
}

function render() {
  if (!state.snapshot) return;

  const { job, counts } = state.snapshot;
  const total = counts.total || 1;
  const completionPercent = (counts.terminal / total) * 100;
  const capacityPercent = Math.round((counts.active / job.maxActive) * 100);

  setText("activeCount", counts.active);
  setText("maxActive", job.maxActive);
  setText("freeSlots", Math.max(0, job.maxActive - counts.active));
  setText("capacityPercent", `${capacityPercent}%`);
  setText("progressPercent", `${completionPercent.toFixed(1)}%`);
  setText("progressTotal", `共 ${counts.total} 份`);
  setText("processedCount", counts.terminal);
  setText("processingCount", counts.active);
  setText("pendingCount", counts.pending);

  $("processedBar").style.width = `${(counts.terminal / total) * 100}%`;
  $("processingBar").style.width = `${(counts.active / total) * 100}%`;
  $("pendingBar").style.width = `${(counts.pending / total) * 100}%`;

  let rows = [...state.rows];
  const query = state.query.toLowerCase();
  if (query) {
    rows = rows.filter((row) =>
      `${row.threadId} ${row.contentPath} ${row.year}`.toLowerCase().includes(query));
  }
  if (state.status !== "all") rows = rows.filter((row) => row.state === state.status);

  const sorters = {
    year: (a, b) => b.year - a.year || a.contentPath.localeCompare(b.contentPath),
    pass: (a, b) => b.consecutivePasses - a.consecutivePasses || b.year - a.year,
    round: (a, b) => b.round - a.round || b.year - a.year,
    path: (a, b) => a.contentPath.localeCompare(b.contentPath),
    id: (a, b) => a.threadId.localeCompare(b.threadId),
  };
  rows.sort(sorters[state.sort] || sorters.year);

  setText("visibleCount", `${rows.length} / ${state.rows.length}`);
  setHTML("agentRows", rows.length
    ? rows.map((row) => renderRow(row, job.requiredConsecutivePasses)).join("")
    : '<tr><td colspan="5" class="empty-cell">没有匹配的活跃线程</td></tr>');
}

function renderRow(row, requiredPasses) {
  const [statusLabel, badgeClass] = statusMeta(row);
  const passMarks = Array.from(
    { length: requiredPasses },
    (_, index) => index < row.consecutivePasses ? "●" : "○",
  ).join("");

  return `<tr>
    <td class="agent-cell">
      <span class="agent-name" title="${escapeHTML(row.threadId)}">${escapeHTML(threadLabel(row.threadId))}</span>
      <span class="agent-id">${escapeHTML(row.threadId)}</span>
    </td>
    <td class="paper-cell">
      <span class="paper-name">${escapeHTML(paperLabel(row.contentPath))}</span>
      <span class="paper-path">${escapeHTML(row.contentPath)}</span>
    </td>
    <td class="round-cell">${row.round}</td>
    <td class="age-cell"><span class="pass-streak" aria-label="连续 PASS ${row.consecutivePasses}">${passMarks}</span></td>
    <td class="status-cell"><span class="badge badge--${badgeClass}">${statusLabel}</span></td>
  </tr>`;
}

function renderDiagnostics(loadedAt) {
  const { job, counts } = state.snapshot;
  setText("eventsActiveCount", counts.createdThreads);
  setText("knownActiveCount", counts.archivedThreads);
  setText("eventRowCount", counts.pass1Active);
  setText("catalogCount", counts.total);
  setText("loadedAt", loadedAt.toLocaleString("zh-CN", { hour12: false }));
  setText("diagnosticSummary", `快照 ${job.updatedAt}`);
  setText("diffSummary", [
    `任务：${job.title}`,
    `范围：${job.scope}`,
    `终结规则：${job.rule}`,
    `待补派：${counts.relaunchPending}`,
    `数据源：tmp/condition-tail-dashboard.json`,
  ].join("\n"));

  const heartbeatAt = new Date(job.heartbeatAt || job.updatedAt);
  const ageSeconds = Number.isNaN(heartbeatAt.getTime())
    ? null
    : Math.max(0, Math.floor((Date.now() - heartbeatAt.getTime()) / 1000));
  const fresh = ageSeconds != null && ageSeconds < STALE_AFTER_SECONDS;
  const complete = counts.terminal === counts.total && counts.active === 0 && counts.pending === 0;
  const notice = $("syncNotice");
  notice.className = `sync-notice ${complete || fresh ? "sync-notice--ok" : ""}`.trim();
  setText("syncMessage", complete
    ? `流水线已完成 · ${counts.terminal}/${counts.total} 份连续双 PASS`
    : fresh
      ? `流水线快照正常 · ${counts.active} 个活跃线程 · ${counts.pass1Active} 份已有 1 次 PASS`
      : "调度心跳超过 15 分钟未更新");
}

async function load() {
  const button = $("refreshBtn");
  const liveState = $("liveState");
  button.disabled = true;
  liveState.className = "live-state";
  setText("loadStatus", "正在刷新");

  try {
    const response = await fetch(`${SOURCE}?v=${Date.now()}`, { cache: "no-store" });
    if (!response.ok) throw new Error(`${SOURCE} ${response.status}`);
    const snapshot = await response.json();

    if (snapshot.schemaVersion !== 1 || !snapshot.job || !snapshot.counts || !Array.isArray(snapshot.active)) {
      throw new Error("快照格式不正确");
    }

    state.snapshot = snapshot;
    state.rows = snapshot.active;
    const loadedAt = new Date();
    render();
    renderDiagnostics(loadedAt);

    liveState.className = "live-state live-state--ok";
    setText("loadStatus", loadedAt.toLocaleTimeString("zh-CN", {
      hour12: false,
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    }));
  } catch (error) {
    liveState.className = "live-state live-state--error";
    setText("loadStatus", `读取失败：${error.message}`);
    $("syncNotice").className = "sync-notice sync-notice--error";
    setText("syncMessage", `无法读取流水线快照：${error.message}`);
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

$("refreshBtn").addEventListener("click", load);
$("copyBtn").addEventListener("click", async () => {
  if (!state.snapshot) return;
  const { job, counts } = state.snapshot;
  const summary = [
    `${job.title} active=${counts.active}/${job.maxActive} terminal=${counts.terminal}/${counts.total}`,
    `pending=${counts.pending} archived_threads=${counts.archivedThreads} pass1_active=${counts.pass1Active}`,
    ...state.rows.map((row) =>
      `${row.threadId}\t${row.contentPath}\tround=${row.round}\tpasses=${row.consecutivePasses}`),
  ].join("\n");

  try {
    await navigator.clipboard.writeText(summary);
    setText("loadStatus", "摘要已复制");
  } catch (_) {
    setText("loadStatus", "复制失败");
  }
});

$("searchInput").addEventListener("input", (event) => {
  state.query = event.target.value;
  render();
});
$("statusMode").addEventListener("change", (event) => {
  state.status = event.target.value;
  render();
});
$("sortMode").addEventListener("change", (event) => {
  state.sort = event.target.value;
  render();
});
$("autoRefresh").addEventListener("change", (event) => {
  state.autoRefresh = event.target.checked;
  scheduleAutoRefresh();
});

document.addEventListener("visibilitychange", () => {
  if (!document.hidden && state.autoRefresh) load();
});

load();
scheduleAutoRefresh();
