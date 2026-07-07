const DATASETS = [
  {
    kind: "figure",
    label: "figure_adjust",
    events: "../../.codex/precision/figure_adjust_events.tsv",
    activeKnown: "",
    manifest: "../../.codex/precision/figure_adjust_manifest.tsv",
  },
  {
    kind: "precision",
    label: "precision",
    events: "../../.codex/precision/precision_events.tsv",
    activeKnown: "../../.codex/precision/precision_active_known.tsv",
    manifest: "../../.codex/precision/precision_manifest.tsv",
  },
];

const COMMON_SOURCES = {
  agentNames: "../../.codex/precision/precision_agent_names.tsv",
  hookActions: "../../.codex/precision/precision_hook_actions.md",
  rules: "../../AGENTS.md",
};

const FALLBACK_RULES = {
  maxThreads: 32,
  model: "mimo-v2.5",
  effort: "high",
};

const state = {
  rows: [],
  stats: null,
  query: "",
  status: "all",
  sort: "age",
};

const nodes = {
  refreshBtn: document.getElementById("refreshBtn"),
  copyBtn: document.getElementById("copyBtn"),
  searchInput: document.getElementById("searchInput"),
  statusFilter: document.getElementById("statusFilter"),
  sortMode: document.getElementById("sortMode"),
  activeCount: document.getElementById("activeCount"),
  freeSlots: document.getElementById("freeSlots"),
  overdueCount: document.getElementById("overdueCount"),
  duplicateCount: document.getElementById("duplicateCount"),
  progressTotal: document.getElementById("progressTotal"),
  processedCount: document.getElementById("processedCount"),
  processingCount: document.getElementById("processingCount"),
  pendingCount: document.getElementById("pendingCount"),
  processedBar: document.getElementById("processedBar"),
  processingBar: document.getElementById("processingBar"),
  pendingBar: document.getElementById("pendingBar"),
  loadStatus: document.getElementById("loadStatus"),
  ruleStatus: document.getElementById("ruleStatus"),
  agentRows: document.getElementById("agentRows"),
  eventsActiveCount: document.getElementById("eventsActiveCount"),
  knownActiveCount: document.getElementById("knownActiveCount"),
  eventRowCount: document.getElementById("eventRowCount"),
  catalogCount: document.getElementById("catalogCount"),
  loadedAt: document.getElementById("loadedAt"),
  hookSummary: document.getElementById("hookSummary"),
  diffSummary: document.getElementById("diffSummary"),
};

function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

async function fetchText(path, optional = false) {
  try {
    const response = await fetch(`${path}?v=${Date.now()}`, { cache: "no-store" });
    if (!response.ok) {
      throw new Error(`${response.status} ${response.statusText}`);
    }
    return await response.text();
  } catch (error) {
    if (optional) {
      return "";
    }
    throw new Error(`${path}: ${error.message}`);
  }
}

function parseRules(text) {
  const modelEffort =
    text.match(/`(gpt-[^`]+)`[^`]+`reasoning_effort=([^`]+)`/) ||
    text.match(/`(gpt-[^`]+)`\s*xhigh/);
  const maxThreads = text.match(/agents\.max_threads\s*=\s*(\d+)/);

  return {
    maxThreads: maxThreads ? Number(maxThreads[1]) : FALLBACK_RULES.maxThreads,
    model: modelEffort?.[1] || FALLBACK_RULES.model,
    effort: modelEffort?.[2] || FALLBACK_RULES.effort,
  };
}

function parseKnownActive(text) {
  const known = new Map();
  text.split(/\r?\n/).forEach((line) => {
    const trimmed = line.trim();
    if (!trimmed) {
      return;
    }
    const fields = trimmed.split("\t");
    if (fields.length >= 2) {
      known.set(fields[0], fields[1]);
    }
  });
  return known;
}

function parseAgentNames(text) {
  const names = new Map();
  text.split(/\r?\n/).forEach((line) => {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) {
      return;
    }
    const fields = trimmed.split("\t");
    if (fields.length >= 2) {
      names.set(fields[0], fields[1]);
    }
  });
  return names;
}

function parsePrecisionManifest(text) {
  const rows = [];
  text.split(/\r?\n/).forEach((line, index) => {
    const trimmed = line.trim();
    if (!trimmed) {
      return;
    }
    const fields = trimmed.split("\t");
    if (index === 0 && fields[0] === "content_path") {
      return;
    }
    if (fields.length < 3) {
      return;
    }
    rows.push({
      contentPath: fields[0],
      sourcePdf: fields[1],
      status: fields[2],
      reason: fields[3] || "",
      agentId: fields[4] === "-" ? "" : fields[4] || "",
    });
  });
  return rows;
}

function progressStatusFromFigureTaskStatus(taskStatus) {
  if (["completed", "processing", "unprocessed"].includes(taskStatus)) {
    return taskStatus;
  }
  if (/^done_/.test(taskStatus)) {
    return "completed";
  }
  if (/^active_/.test(taskStatus)) {
    return "processing";
  }
  return "unprocessed";
}

function parseFigureAdjustManifest(text) {
  const rows = [];
  text.split(/\r?\n/).forEach((line, index) => {
    const trimmed = line.trim();
    if (!trimmed) {
      return;
    }
    const fields = trimmed.split("\t");
    if (index === 0 && fields[0] === "year") {
      return;
    }
    if (fields.length < 11) {
      return;
    }
    const taskStatus = fields[10] || "";
    rows.push({
      year: fields[0],
      order: fields[1],
      contentPath: fields[2],
      sourcePdf: fields[3],
      title: fields[4],
      figureCount: Number(fields[5] || 0),
      sourceStatus: fields[9] || "",
      taskStatus,
      nextAction: fields[11] || "",
      status: progressStatusFromFigureTaskStatus(taskStatus),
      reason: [taskStatus, fields[9] || "", fields[11] || ""].filter(Boolean).join(" "),
      agentId: "",
    });
  });
  return rows;
}

function parseManifest(kind, text) {
  if (kind === "figure") {
    return parseFigureAdjustManifest(text);
  }
  return parsePrecisionManifest(text);
}

function uuidV7Date(agentId) {
  const hex = String(agentId).replaceAll("-", "");
  if (hex.length < 12) {
    return null;
  }
  const millis = Number.parseInt(hex.slice(0, 12), 16);
  if (!Number.isFinite(millis) || millis < 1_600_000_000_000) {
    return null;
  }
  return new Date(millis);
}

function formatAge(startedAt) {
  if (!startedAt) {
    return "-";
  }
  const minutes = Math.max(0, Math.floor((Date.now() - startedAt.getTime()) / 60_000));
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours > 0) {
    return `${hours}h ${rest}m`;
  }
  return `${minutes}m`;
}

function compactPaperName(contentPath) {
  const parts = contentPath.split("/");
  const file = parts.at(-1)?.replace(/\.tex$/, "") || contentPath;
  const year = parts.length >= 2 ? parts[1] : "";
  return year ? `${year} / ${file}` : file;
}

function isRateLimitRetry(kind, reason) {
  if (kind === "pass") {
    return false;
  }
  return /(^|[^0-9])429([^0-9]|$)|rate[_\s-]*limit|too many requests/i.test(reason);
}

function parseEvents(text, rules) {
  const active = new Map();
  const activations = [];
  const lastActivationByPath = new Map();
  const roundsByPath = new Map();
  const statusByPath = new Map();
  const eventRows = [];

  text.split(/\r?\n/).forEach((line, index) => {
    const trimmed = line.trim();
    if (!trimmed) {
      return;
    }
    const fields = trimmed.split("\t");
    eventRows.push(fields);
    const [kind] = fields;

    if (kind === "activate" && fields.length >= 3) {
      const agentId = fields[1];
      const contentPath = fields[2];
      const startedAt = uuidV7Date(agentId);
      const activation = {
        agentId,
        contentPath,
        paperName: compactPaperName(contentPath),
        round: 0,
        model: rules.model,
        effort: rules.effort,
        startedAt,
        eventIndex: index,
        countableRound: true,
      };
      activations.push(activation);
      lastActivationByPath.set(contentPath, activation);
      active.set(agentId, activation);
      return;
    }

    if (kind === "close" && fields.length >= 2) {
      active.delete(fields[1]);
      return;
    }

    if (["fresh", "pass", "risk", "block", "error", "errored"].includes(kind) && fields.length >= 3) {
      const contentPath = fields[1];
      const reason = fields.slice(2).join("\t");
      statusByPath.set(contentPath, { kind, reason });
      if (isRateLimitRetry(kind, reason)) {
        const lastActivation = lastActivationByPath.get(contentPath);
        if (lastActivation) {
          lastActivation.countableRound = false;
        }
      }
      return;
    }
  });

  activations.forEach((activation) => {
    if (activation.countableRound) {
      const round = (roundsByPath.get(activation.contentPath) || 0) + 1;
      roundsByPath.set(activation.contentPath, round);
      activation.round = round;
      return;
    }
    activation.round = roundsByPath.get(activation.contentPath) || 0;
  });

  return {
    rows: Array.from(active.values()),
    eventRowCount: eventRows.length,
    roundsByPath,
    statusByPath,
  };
}

function parseFigureEvents(text, rules) {
  const active = new Map();
  const activations = [];
  const activeByPath = new Map();
  const roundsByPath = new Map();
  const statusByPath = new Map();
  const eventRows = [];
  const pathFinalEvents = new Set([
    "pass_no_change",
    "fresh_pass",
    "edited_needs_review",
    "blocked",
    "closed_duplicate_scope",
    "requeue",
    "unblocked",
  ]);
  const statusRank = {
    unprocessed: 0,
    processing: 1,
    completed: 2,
  };
  const statusForFigureEvent = (kind) => {
    if (["pass", "fresh_pass", "pass_no_change"].includes(kind)) {
      return "completed";
    }
    if (kind === "event") {
      return "";
    }
    return "processing";
  };
  const trackPathStatus = (contentPath, kind, reason) => {
    const status = statusForFigureEvent(kind);
    if (!contentPath || !status) {
      return;
    }
    const previous = statusByPath.get(contentPath);
    if (!previous || statusRank[status] > statusRank[previous.status]) {
      statusByPath.set(contentPath, { kind, status, reason });
    }
  };

  const discardAgent = (agentId) => {
    if (!agentId || !active.has(agentId)) {
      return;
    }
    const activation = active.get(agentId);
    active.delete(agentId);
    const pathAgents = activeByPath.get(activation.contentPath);
    if (pathAgents) {
      pathAgents.delete(agentId);
      if (!pathAgents.size) {
        activeByPath.delete(activation.contentPath);
      }
    }
  };

  const discardPathAgents = (contentPath) => {
    const pathAgents = activeByPath.get(contentPath);
    if (!pathAgents) {
      return;
    }
    pathAgents.forEach((agentId) => active.delete(agentId));
    activeByPath.delete(contentPath);
  };

  const trackAgent = (activation) => {
    active.set(activation.agentId, activation);
    if (!activeByPath.has(activation.contentPath)) {
      activeByPath.set(activation.contentPath, new Set());
    }
    activeByPath.get(activation.contentPath).add(activation.agentId);
  };

  text.split(/\r?\n/).forEach((line, index) => {
    const trimmed = line.trim();
    if (!trimmed) {
      return;
    }
    const fields = trimmed.split("\t");
    if (index === 0 && fields[0] === "event" && fields[1] === "content_path") {
      return;
    }
    eventRows.push(fields);
    const [kind] = fields;

    if (kind.startsWith("active_") && fields.length >= 3) {
      const contentPath = fields[1];
      const agentId = fields[2];
      const note = fields.slice(3).join("\t");
      const startedAt = uuidV7Date(agentId);
      const round = (roundsByPath.get(contentPath) || 0) + 1;
      roundsByPath.set(contentPath, round);
      const activation = {
        agentId,
        contentPath,
        paperName: compactPaperName(contentPath),
        round,
        model: rules.model,
        effort: rules.effort,
        startedAt,
        eventIndex: index,
        countableRound: true,
        note,
      };
      activations.push(activation);
      trackAgent(activation);
      trackPathStatus(contentPath, kind, note);
      return;
    }

    if (fields.length >= 2) {
      const contentPath = fields[1];
      const reason = fields.slice(3).join("\t");
      trackPathStatus(contentPath, kind, reason);
      if (pathFinalEvents.has(kind) && !fields[2]) {
        discardPathAgents(contentPath);
      }
    }
    if (fields.length >= 3) {
      discardAgent(fields[2]);
    }
  });

  return {
    rows: Array.from(active.values()),
    eventRowCount: eventRows.length,
    roundsByPath,
    statusByPath,
  };
}

function parseDatasetEvents(kind, text, rules) {
  if (kind === "figure") {
    return parseFigureEvents(text, rules);
  }
  return parseEvents(text, rules);
}

function progressStatusFromEvent(kind) {
  if (!kind) {
    return "";
  }
  if (kind.startsWith("active_")) {
    return "processing";
  }
  if (["pass", "fresh_pass", "pass_no_change"].includes(kind)) {
    return "completed";
  }
  if (["fresh", "risk", "block", "blocked", "error", "errored", "edited_needs_review", "requeue", "unblocked"].includes(kind)) {
    return "processing";
  }
  return "";
}

function buildProgress(manifestRows, statusByPath = new Map()) {
  const counts = {
    completed: 0,
    processing: 0,
    unprocessed: 0,
  };
  const isActionable = (row) => {
    return !/^source_pdf_mismatch|^title_filename_source_mismatch|^duplicate_/.test(row.reason);
  };
  manifestRows.forEach((row) => {
    if (!isActionable(row)) {
      return;
    }
    const eventStatus = statusByPath.get(row.contentPath)?.status || progressStatusFromEvent(statusByPath.get(row.contentPath)?.kind);
    const status = eventStatus || row.status;
    if (Object.prototype.hasOwnProperty.call(counts, status)) {
      counts[status] += 1;
    }
  });
  const total = counts.completed + counts.processing + counts.unprocessed;
  return {
    processed: counts.completed,
    processing: counts.processing,
    pending: counts.unprocessed,
    total,
    catalog: total,
  };
}

function enrichRows(rows, knownActive, agentNames) {
  const byPath = new Map();
  rows.forEach((row) => {
    byPath.set(row.contentPath, (byPath.get(row.contentPath) || 0) + 1);
  });

  return rows.map((row) => {
    const ageMinutes = row.startedAt
      ? Math.max(0, Math.floor((Date.now() - row.startedAt.getTime()) / 60_000))
      : null;
    const duplicate = (byPath.get(row.contentPath) || 0) > 1;
    const overdue = ageMinutes != null && ageMinutes >= 30;
    const knownPath = knownActive.get(row.agentId);
    const agentName = agentNames.get(row.agentId) || "";
    return {
      ...row,
      ageMinutes,
      duplicate,
      overdue,
      knownPath,
      agentName,
      agentLabel: agentName || row.agentId,
      knownMatch: !knownActive.size || knownPath === row.contentPath,
    };
  });
}

function buildDiff(rows, knownActive) {
  if (!knownActive.size) {
    return "active_known not configured for this data source";
  }
  const eventIds = new Map(rows.map((row) => [row.agentId, row.contentPath]));
  const knownOnly = [];
  const eventOnly = [];
  const mismatched = [];

  knownActive.forEach((path, agentId) => {
    if (!eventIds.has(agentId)) {
      knownOnly.push(`${agentId}\t${path}`);
      return;
    }
    const eventPath = eventIds.get(agentId);
    if (eventPath !== path) {
      mismatched.push(`${agentId}\tevents=${eventPath}\tknown=${path}`);
    }
  });

  eventIds.forEach((path, agentId) => {
    if (!knownActive.has(agentId)) {
      eventOnly.push(`${agentId}\t${path}`);
    }
  });

  const lines = [];
  lines.push(`known_only=${knownOnly.length}`);
  lines.push(...knownOnly.slice(0, 8).map((line) => `  ${line}`));
  if (knownOnly.length > 8) {
    lines.push(`  ... ${knownOnly.length - 8} more`);
  }
  lines.push(`event_only=${eventOnly.length}`);
  lines.push(...eventOnly.slice(0, 8).map((line) => `  ${line}`));
  if (eventOnly.length > 8) {
    lines.push(`  ... ${eventOnly.length - 8} more`);
  }
  lines.push(`path_mismatch=${mismatched.length}`);
  lines.push(...mismatched.slice(0, 8).map((line) => `  ${line}`));
  return lines.join("\n");
}

async function loadDatasetFiles() {
  const errors = [];
  for (const dataset of DATASETS) {
    try {
      const [eventsText, manifestText] = await Promise.all([
        fetchText(dataset.events),
        fetchText(dataset.manifest),
      ]);
      return {
        ...dataset,
        eventsText,
        manifestText,
      };
    } catch (error) {
      errors.push(`${dataset.label}: ${error.message}`);
    }
  }
  throw new Error(errors.join("; "));
}

function summarizeHookActions(text) {
  const lines = text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  const queue = lines.filter((line) => line.includes("queue:") || line.includes("spawn_candidate:"));
  if (!queue.length) {
    return lines.slice(0, 8).join("\n") || "-";
  }
  return queue.slice(-10).join("\n");
}

function rowStatus(row) {
  if (row.overdue) {
    return "overdue";
  }
  if (row.duplicate) {
    return "duplicate";
  }
  return "active";
}

function statusBadge(row) {
  const status = rowStatus(row);
  const label = status === "overdue" ? "overdue" : status === "duplicate" ? "duplicate" : "active";
  return `<span class="badge badge--${status}">${label}</span>`;
}

function filteredRows() {
  const query = state.query.trim().toLowerCase();
  let rows = state.rows.filter((row) => {
    if (state.status !== "all" && rowStatus(row) !== state.status) {
      return false;
    }
    if (!query) {
      return true;
    }
    return [row.agentId, row.agentName, row.contentPath, row.paperName, row.model, row.effort]
      .join(" ")
      .toLowerCase()
      .includes(query);
  });

  rows = [...rows].sort((a, b) => {
    if (state.sort === "path") {
      return a.contentPath.localeCompare(b.contentPath);
    }
    if (state.sort === "round") {
      return b.round - a.round || a.contentPath.localeCompare(b.contentPath);
    }
    if (state.sort === "id") {
      return a.agentId.localeCompare(b.agentId);
    }
    return (b.ageMinutes ?? -1) - (a.ageMinutes ?? -1);
  });
  return rows;
}

function renderRows() {
  const rows = filteredRows();
  if (!rows.length) {
    nodes.agentRows.innerHTML = `<tr><td colspan="7" class="empty-cell">no matching active agents</td></tr>`;
    return;
  }

  nodes.agentRows.innerHTML = rows
    .map((row) => {
      const started = row.startedAt ? row.startedAt.toLocaleString() : "-";
      const knownBadge = row.knownMatch
        ? ""
        : `<span class="badge badge--source" title="active_known 与 events 不一致">diff</span>`;
      return `
        <tr>
          <td>
            <div class="agent-cell">
              <strong title="${escapeHtml(row.agentId)}">${escapeHtml(row.agentLabel)}</strong>
              ${row.agentName ? `<span>${escapeHtml(row.agentId)}</span>` : ""}
            </div>
          </td>
          <td>
            <div class="path-cell">
              <strong>${escapeHtml(row.paperName)}</strong>
              <span>${escapeHtml(row.contentPath)}</span>
            </div>
          </td>
          <td><span class="badge badge--source">round ${escapeHtml(row.round)}</span></td>
          <td>${escapeHtml(row.model)} <span class="badge badge--source">AGENTS</span></td>
          <td>${escapeHtml(row.effort)} <span class="badge badge--source">AGENTS</span></td>
          <td title="${escapeHtml(started)}">${escapeHtml(formatAge(row.startedAt))}</td>
          <td>${statusBadge(row)} ${knownBadge}</td>
        </tr>
      `;
    })
    .join("");
}

function renderStats() {
  const stats = state.stats;
  if (!stats) {
    return;
  }
  nodes.activeCount.textContent = stats.activeCount;
  nodes.freeSlots.textContent = stats.freeSlots;
  nodes.overdueCount.textContent = stats.overdueCount;
  nodes.duplicateCount.textContent = stats.duplicateCount;
  nodes.eventsActiveCount.textContent = stats.activeCount;
  nodes.knownActiveCount.textContent = stats.knownCount;
  nodes.eventRowCount.textContent = stats.eventRowCount;
  nodes.catalogCount.textContent = stats.progress.catalog;
  nodes.loadedAt.textContent = stats.loadedAt;
  nodes.ruleStatus.textContent = `model ${stats.rules.model} / effort ${stats.rules.effort} / max ${stats.rules.maxThreads}`;

  const progress = stats.progress;
  nodes.progressTotal.textContent = `${progress.total} 份`;
  nodes.processedCount.textContent = progress.processed;
  nodes.processingCount.textContent = progress.processing;
  nodes.pendingCount.textContent = progress.pending;
  const denominator = progress.total || 1;
  nodes.processedBar.style.width = `${(progress.processed / denominator) * 100}%`;
  nodes.processingBar.style.width = `${(progress.processing / denominator) * 100}%`;
  nodes.pendingBar.style.width = `${(progress.pending / denominator) * 100}%`;
}

function renderAll() {
  renderStats();
  renderRows();
}

function buildCopyText() {
  const stats = state.stats;
  if (!stats) {
    return "";
  }
  const lines = [
    `source=${stats.sourceLabel}`,
    `active=${stats.activeCount}`,
    `free_slots=${stats.freeSlots}`,
    `overdue=${stats.overdueCount}`,
    `duplicates=${stats.duplicateCount}`,
    `processed=${stats.progress.processed}`,
    `processing=${stats.progress.processing}`,
    `pending=${stats.progress.pending}`,
    `model=${stats.rules.model}`,
    `reasoning_effort=${stats.rules.effort}`,
  ];
  state.rows.forEach((row) => {
    lines.push(`${row.agentLabel}\t${row.agentId}\t${row.contentPath}\tround=${row.round}\tage=${formatAge(row.startedAt)}`);
  });
  return lines.join("\n");
}

async function loadDashboard() {
  nodes.loadStatus.textContent = "loading";
  nodes.refreshBtn.disabled = true;

  try {
    const [rulesText, dataset, namesText, hookText] = await Promise.all([
      fetchText(COMMON_SOURCES.rules, true),
      loadDatasetFiles(),
      fetchText(COMMON_SOURCES.agentNames, true),
      fetchText(COMMON_SOURCES.hookActions, true),
    ]);
    const knownText = dataset.activeKnown ? await fetchText(dataset.activeKnown, true) : "";

    const rules = parseRules(rulesText);
    const knownActive = parseKnownActive(knownText);
    const manifestRows = parseManifest(dataset.kind, dataset.manifestText);
    const agentNames = parseAgentNames(namesText);
    const parsed = parseDatasetEvents(dataset.kind, dataset.eventsText, rules);
    const rows = enrichRows(parsed.rows, knownActive, agentNames);
    const duplicateCount = new Set(rows.filter((row) => row.duplicate).map((row) => row.contentPath)).size;
    const activeCount = rows.length;
    const freeSlots = Math.max(0, rules.maxThreads - activeCount);
    const progress = buildProgress(manifestRows, parsed.statusByPath);

    state.rows = rows;
    state.stats = {
      activeCount,
      freeSlots,
      overdueCount: rows.filter((row) => row.overdue).length,
      duplicateCount,
      knownCount: knownActive.size,
      eventRowCount: parsed.eventRowCount,
      progress,
      sourceLabel: dataset.label,
      loadedAt: new Date().toLocaleString(),
      rules,
    };

    nodes.hookSummary.textContent = summarizeHookActions(hookText);
    nodes.diffSummary.textContent = buildDiff(rows, knownActive);
    nodes.loadStatus.textContent = `loaded ${dataset.label} from .codex/precision`;
    renderAll();
  } catch (error) {
    nodes.loadStatus.textContent = `load failed: ${error.message}`;
    nodes.agentRows.innerHTML = `<tr><td colspan="7" class="empty-cell">${escapeHtml(error.message)}</td></tr>`;
  } finally {
    nodes.refreshBtn.disabled = false;
  }
}

nodes.refreshBtn.addEventListener("click", loadDashboard);
nodes.copyBtn.addEventListener("click", async () => {
  const text = buildCopyText();
  if (!text) {
    return;
  }
  try {
    await navigator.clipboard.writeText(text);
    nodes.loadStatus.textContent = "summary copied";
  } catch (error) {
    nodes.loadStatus.textContent = `copy failed: ${error.message}`;
  }
});
nodes.searchInput.addEventListener("input", (event) => {
  state.query = event.target.value;
  renderRows();
});
nodes.statusFilter.addEventListener("change", (event) => {
  state.status = event.target.value;
  renderRows();
});
nodes.sortMode.addEventListener("change", (event) => {
  state.sort = event.target.value;
  renderRows();
});

loadDashboard();
