const SOURCE = "/api/snapshot";
const AUTO_REFRESH_MS = 2_000;
const OVERDUE_SECONDS = 30 * 60;

const state = {
  snapshot: null,
  query: "",
  phase: "all",
  sort: "year",
  autoRefresh: true,
  timer: null,
};

function escapeHTML(value) {
  return String(value ?? "").replace(/[&<>"']/g, (character) => ({
    "&": "&amp;",
    "<": "&lt;",
    ">": "&gt;",
    '"': "&quot;",
    "'": "&#39;",
  })[character]);
}

function paperLabel(contentPath) {
  const parts = contentPath.split("/");
  const file = (parts.at(-1) || contentPath)
    .replace(/\.tex$/, "")
    .replace(/[_-]+/g, " ");
  const year = parts.find((part) => /^(19|20)\d{2}$/.test(part)) || "";
  return year ? `${year} · ${file}` : file;
}

function threadLabel(threadId) {
  return threadId ? threadId.slice(-12) : "未知线程";
}

function formatDuration(seconds) {
  if (seconds == null || !Number.isFinite(seconds)) return "未知";
  const total = Math.max(0, Math.floor(seconds));
  if (total < 60) return `${total} 秒`;
  const minutes = Math.floor(total / 60);
  const remainder = total % 60;
  if (minutes < 60) return `${minutes} 分 ${String(remainder).padStart(2, "0")} 秒`;
  const hours = Math.floor(minutes / 60);
  return `${hours} 小时 ${String(minutes % 60).padStart(2, "0")} 分`;
}

function formatRound(row) {
  const round = Number(row.round) || 1;
  const attempt = Number(row.attempt) || round;
  const unacceptedRetries = Number(
    row.unacceptedRetries ?? row.technicalRetries,
  ) || 0;
  const validationRetries = Number(row.validationRetries) || 0;
  const operationalRetries = Number(row.operationalRetries) || 0;
  if (!unacceptedRetries && attempt === round) return String(round);
  return `${round}（尝试 ${attempt}，未验收 ${unacceptedRetries}：验收 ${validationRetries} / 协议·运行 ${operationalRetries}）`;
}

function filterAndSortActive(rows, controls) {
  const query = controls.query.trim().toLowerCase();
  let result = rows.filter((row) => {
    const matchesQuery = !query || [
      row.threadId,
      row.contentPath,
      row.sourcePdf,
      row.year,
    ].join(" ").toLowerCase().includes(query);
    const matchesPhase = controls.phase === "all" || row.phase === controls.phase;
    return matchesQuery && matchesPhase;
  });

  const sorters = {
    year: (a, b) => b.year - a.year || a.contentPath.localeCompare(b.contentPath),
    age: (a, b) => (b.ageSeconds ?? -1) - (a.ageSeconds ?? -1),
    round: (a, b) => b.round - a.round || b.year - a.year,
    path: (a, b) => a.contentPath.localeCompare(b.contentPath),
    id: (a, b) => a.threadId.localeCompare(b.threadId),
  };
  result = [...result];
  result.sort(sorters[controls.sort] || sorters.year);
  return result;
}

function shouldPoll(autoRefresh, _visibilityState = "visible") {
  return Boolean(autoRefresh);
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = {
    AUTO_REFRESH_MS,
    escapeHTML,
    filterAndSortActive,
    formatDuration,
    formatRound,
    paperLabel,
    shouldPoll,
  };
}

function initDashboard() {
  const $ = (id) => document.getElementById(id);
  const setText = (id, value) => {
    const element = $(id);
    if (element) element.textContent = value;
  };
  const setHTML = (id, value) => {
    const element = $(id);
    if (element) element.innerHTML = value;
  };

  function phaseMeta(phase) {
    return phase === "fresh_review"
      ? ["全新复审", "review"]
      : ["首轮撰写", "active"];
  }

  function eventMeta(event) {
    return {
      activate: ["派发", "active"],
      complete: ["待复审", "review"],
      pass: ["通过", "pass"],
      block: ["阻塞", "block"],
      risk: ["风险", "risk"],
    }[event] || [event, "unknown"];
  }

  function eventTime(timestamp) {
    const value = new Date(timestamp);
    if (Number.isNaN(value.getTime())) return timestamp || "未知时间";
    return value.toLocaleString("zh-CN", {
      hour12: false,
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    });
  }

  function renderActiveRow(row) {
    const [phaseLabel, badgeClass] = phaseMeta(row.phase);
    const overdue = row.ageSeconds != null && row.ageSeconds >= OVERDUE_SECONDS;
    return `<tr>
      <td class="agent-cell">
        <span class="agent-name" title="${escapeHTML(row.threadId)}">${escapeHTML(threadLabel(row.threadId))}</span>
        <span class="agent-id">${escapeHTML(row.threadId)}</span>
      </td>
      <td class="paper-cell">
        <span class="paper-name">${escapeHTML(paperLabel(row.contentPath))}</span>
        <span class="paper-path">${escapeHTML(row.contentPath)}</span>
      </td>
      <td class="number-cell">${row.gapCount}</td>
      <td class="number-cell">${escapeHTML(formatRound(row))}</td>
      <td class="status-cell"><span class="badge badge--${badgeClass}">${phaseLabel}</span></td>
      <td class="duration-cell ${overdue ? "duration-cell--overdue" : ""}">
        <span>${escapeHTML(formatDuration(row.ageSeconds))}</span>
        ${overdue ? '<small>超过 30 分钟</small>' : ""}
      </td>
    </tr>`;
  }

  function renderBlockedRow(row) {
    return `<li>
      <div>
        <strong>${escapeHTML(paperLabel(row.contentPath))}</strong>
        <span>${escapeHTML(row.contentPath)}</span>
      </div>
      <div class="blocked-meta">
        <span>${row.gapCount} 题缺口</span>
        <time>${escapeHTML(eventTime(row.timestamp))}</time>
      </div>
      <code>${escapeHTML(row.reason)}</code>
    </li>`;
  }

  function renderEventRow(row) {
    const [label, badgeClass] = eventMeta(row.event);
    return `<li>
      <time>${escapeHTML(eventTime(row.timestamp))}</time>
      <span class="event-mark event-mark--${badgeClass}"></span>
      <span class="badge badge--${badgeClass}">${escapeHTML(label)}</span>
      <strong title="${escapeHTML(row.contentPath)}">${escapeHTML(paperLabel(row.contentPath))}</strong>
      <code>${escapeHTML(row.reason)}</code>
    </li>`;
  }

  function renderSummary() {
    const { campaign, counts } = state.snapshot;
    const papers = counts.papers;
    const total = papers.total || 1;
    const resolvedPercent = (papers.resolved / total) * 100;
    const capacityPercent = Math.round((papers.active / campaign.maxActive) * 100);

    setText("campaignTitle", campaign.title);
    document.title = `${campaign.title} · 实时控制台`;
    setText("activeCount", papers.active);
    setText("maxActive", campaign.maxActive);
    setText("freeSlots", Math.max(0, campaign.maxActive - papers.active));
    setText("capacityPercent", `${capacityPercent}%`);
    setText("resolutionPercent", `${resolvedPercent.toFixed(1)}%`);
    setText("progressTotal", `${papers.resolved} / ${papers.total} 份已有结论`);
    setText("completedCount", papers.completed);
    setText("blockedCount", papers.blocked);
    setText("activeLegendCount", papers.active);
    setText("queuedCount", papers.queued);
    setText("gapCount", papers.gaps.toLocaleString("zh-CN"));
    setText("provenanceCount", papers.provenanceFiles);
    setText("completeEventCount", counts.events.complete);

    [
      ["completedBar", papers.completed],
      ["blockedBar", papers.blocked],
      ["activeBar", papers.active],
      ["queuedBar", papers.queued],
    ].forEach(([id, count]) => {
      $(id).style.width = `${(count / total) * 100}%`;
    });
  }

  function renderActive() {
    const rows = filterAndSortActive(state.snapshot.active, state);
    setText("visibleCount", `${rows.length} / ${state.snapshot.active.length}`);
    setHTML(
      "agentRows",
      rows.length
        ? rows.map(renderActiveRow).join("")
        : '<tr><td colspan="6" class="empty-cell">没有匹配的活动线程</td></tr>',
    );
  }

  function renderSecondaryPanels() {
    const blocked = state.snapshot.blocked;
    const recent = state.snapshot.recentEvents.slice(0, 18);
    setText("blockedPanelCount", `${blocked.length} 份`);
    setHTML(
      "blockedRows",
      blocked.length
        ? blocked.slice(0, 16).map(renderBlockedRow).join("")
        : '<li class="empty-list">暂无阻塞卷</li>',
    );
    setText("eventPanelCount", `最近 ${recent.length} 条`);
    setHTML(
      "eventRows",
      recent.length
        ? recent.map(renderEventRow).join("")
        : '<li class="empty-list">暂无 campaign 事件</li>',
    );
  }

  function renderDiagnostics(loadedAt) {
    const { campaign, counts } = state.snapshot;
    setText("originalWorklist", counts.worklists.original);
    setText("filteredWorklist", counts.worklists.filtered);
    setText("activateEvents", counts.events.activate);
    setText("passEvents", counts.events.pass);
    setText("blockEvents", counts.events.block);
    setText("loadedAt", loadedAt.toLocaleString("zh-CN", { hour12: false }));
    setText("diagnosticSummary", `事件截止 ${eventTime(campaign.lastEventAt)}`);
    setText("diffSummary", [
      `原始缺口清单：${campaign.worklistPath}`,
      `过滤后清单：${campaign.filteredWorklistPath}`,
      `状态源：${campaign.manifestPath}`,
      `审计日志：${campaign.eventsPath}`,
      `campaign 前缀：${campaign.eventPrefix}`,
      `任务模型：${campaign.model || "未知"} / ${campaign.reasoningEffort || "未知"}`,
      `直接详细解答：${campaign.directSolutions ? "已授权" : "未启用"}`,
      "模式：实时读取、只读、不生成状态副本",
    ].join("\n"));
  }

  function renderNotice() {
    const papers = state.snapshot.counts.papers;
    const notice = $("syncNotice");
    if (papers.active > 0) {
      notice.className = "sync-notice sync-notice--ok";
      setText(
        "syncMessage",
        `详细解答撰写中 · ${papers.active} 个 Luna/${state.snapshot.campaign.reasoningEffort} 活动线程 · ${papers.blocked} 份客观硬阻塞`,
      );
    } else if (papers.queued > 0) {
      notice.className = "sync-notice";
      setText("syncMessage", `当前无活动线程 · ${papers.queued} 份等待机械派发`);
    } else if (papers.blocked > 0) {
      notice.className = "sync-notice sync-notice--error";
      setText("syncMessage", `可推进队列已收敛 · 仍有 ${papers.blocked} 份客观硬阻塞`);
    } else {
      notice.className = "sync-notice sync-notice--ok";
      setText("syncMessage", `全部 ${papers.total} 份已通过全新复审`);
    }
  }

  function render(loadedAt) {
    renderSummary();
    renderActive();
    renderSecondaryPanels();
    renderDiagnostics(loadedAt);
    renderNotice();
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
      if (
        snapshot.schemaVersion !== 2
        || !snapshot.campaign
        || !snapshot.counts?.papers
        || !Array.isArray(snapshot.active)
        || !Array.isArray(snapshot.blocked)
        || !Array.isArray(snapshot.recentEvents)
      ) {
        throw new Error("快照格式不正确");
      }

      state.snapshot = snapshot;
      const loadedAt = new Date();
      render(loadedAt);
      liveState.className = "live-state live-state--ok";
      setText(
        "loadStatus",
        loadedAt.toLocaleTimeString("zh-CN", {
          hour12: false,
          hour: "2-digit",
          minute: "2-digit",
          second: "2-digit",
        }),
      );
    } catch (error) {
      liveState.className = "live-state live-state--error";
      setText("loadStatus", `读取失败：${error.message}`);
      $("syncNotice").className = "sync-notice sync-notice--error";
      setText("syncMessage", `无法读取实时队列：${error.message}`);
    } finally {
      button.disabled = false;
    }
  }

  function scheduleAutoRefresh() {
    clearInterval(state.timer);
    if (!state.autoRefresh) return;
    state.timer = setInterval(() => {
      if (shouldPoll(state.autoRefresh, document.visibilityState)) load();
    }, AUTO_REFRESH_MS);
  }

  $("refreshBtn").addEventListener("click", load);
  $("copyBtn").addEventListener("click", async () => {
    if (!state.snapshot) return;
    const { campaign, counts, active } = state.snapshot;
    const papers = counts.papers;
    const summary = [
      `${campaign.title} active=${papers.active}/${campaign.maxActive} completed=${papers.completed}/${papers.total}`,
      `blocked=${papers.blocked} queued=${papers.queued} gaps=${papers.gaps} provenance=${papers.provenanceFiles}`,
      ...active.map((row) => (
        `${row.threadId}\t${row.contentPath}\tcontent_round=${row.round}\t`
        + `attempt=${row.attempt}\ttechnical_retries=${row.technicalRetries}\t`
        + `phase=${row.phase}\tage=${row.ageSeconds}`
      )),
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
    if (state.snapshot) renderActive();
  });
  $("phaseMode").addEventListener("change", (event) => {
    state.phase = event.target.value;
    if (state.snapshot) renderActive();
  });
  $("sortMode").addEventListener("change", (event) => {
    state.sort = event.target.value;
    if (state.snapshot) renderActive();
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
}

if (typeof document !== "undefined") {
  initDashboard();
}
