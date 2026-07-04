const STORAGE_KEY = "comparison-review-desk:v2";
const STATUS_ORDER = ["unreviewed", "pass", "revise", "redo"];

const state = {
  manifest: null,
  reviews: {},
  filter: "all",
  query: "",
  filteredEntries: [],
  selectedId: null,
};

const nodes = {
  entryList: document.getElementById("entryList"),
  statusStats: document.getElementById("statusStats"),
  manifestStamp: document.getElementById("manifestStamp"),
  summaryCount: document.getElementById("summaryCount"),
  filteredCount: document.getElementById("filteredCount"),
  searchInput: document.getElementById("searchInput"),
  entryMeta: document.getElementById("entryMeta"),
  entryTitle: document.getElementById("entryTitle"),
  entryPath: document.getElementById("entryPath"),
  pdfFrame: document.getElementById("pdfFrame"),
  viewerFallback: document.getElementById("viewerFallback"),
  openPdfLink: document.getElementById("openPdfLink"),
  notesInput: document.getElementById("notesInput"),
  prevBtn: document.getElementById("prevBtn"),
  nextBtn: document.getElementById("nextBtn"),
  saveStamp: document.getElementById("saveStamp"),
  exportJsonBtn: document.getElementById("exportJsonBtn"),
  exportCsvBtn: document.getElementById("exportCsvBtn"),
  importJsonInput: document.getElementById("importJsonInput"),
  filterButtons: Array.from(document.querySelectorAll(".filter-chip")),
  statusButtons: Array.from(document.querySelectorAll(".status-pill")),
};

function escapeHtml(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function safeText(value, fallback = "") {
  return value == null ? fallback : String(value);
}

function getReview(entryId) {
  return state.reviews[entryId] || {
    status: "unreviewed",
    notes: "",
    updated_at: "",
  };
}

function formatStamp(value) {
  if (!value) {
    return "-";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return safeText(value, "-");
  }
  return date.toLocaleString();
}

function persistReviews() {
  localStorage.setItem(
    STORAGE_KEY,
    JSON.stringify({
      saved_at: new Date().toISOString(),
      reviews: state.reviews,
    }),
  );
}

function loadReviews() {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) {
      return;
    }
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object" || !parsed.reviews || typeof parsed.reviews !== "object") {
      return;
    }
    state.reviews = parsed.reviews;
  } catch (error) {
    console.warn("Failed to load local review data", error);
  }
}

function normalizeReview(review) {
  return {
    status: STATUS_ORDER.includes(review?.status) ? review.status : "unreviewed",
    notes: safeText(review?.notes, ""),
    updated_at: safeText(review?.updated_at, ""),
  };
}

function setReview(entryId, patch) {
  state.reviews[entryId] = {
    ...normalizeReview(getReview(entryId)),
    ...patch,
    updated_at: new Date().toISOString(),
  };
  persistReviews();
  render();
}

function statusCounts() {
  const counts = {
    total: state.manifest?.entries.length || 0,
    unreviewed: 0,
    pass: 0,
    revise: 0,
    redo: 0,
  };

  (state.manifest?.entries || []).forEach((entry) => {
    const status = normalizeReview(getReview(entry.id)).status;
    counts[status] += 1;
  });

  return counts;
}

function buildSearchText(entry) {
  return [
    entry.id,
    entry.repo_path,
    entry.pdf_path,
    entry.paper,
    entry.filename,
    entry.fragment_path,
    entry.year,
  ]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
}

function applyFilters() {
  const query = state.query.trim().toLowerCase();
  state.filteredEntries = (state.manifest?.entries || []).filter((entry) => {
    const review = normalizeReview(getReview(entry.id));
    if (state.filter !== "all" && review.status !== state.filter) {
      return false;
    }
    if (!query) {
      return true;
    }
    return buildSearchText(entry).includes(query);
  });

  if (!state.filteredEntries.some((entry) => entry.id === state.selectedId)) {
    state.selectedId = state.filteredEntries[0]?.id || null;
  }
}

function selectedEntry() {
  return state.filteredEntries.find((entry) => entry.id === state.selectedId) || null;
}

function groupKeyForEntry(entry) {
  return `${safeText(entry.year, "?")} / ${safeText(entry.paper, "unknown")}`;
}

function buildGroupedEntries(entries) {
  const groups = [];
  const groupMap = new Map();

  entries.forEach((entry, index) => {
    const key = groupKeyForEntry(entry);
    if (!groupMap.has(key)) {
      const group = {
        key,
        year: safeText(entry.year, "?"),
        paper: safeText(entry.paper, "unknown"),
        entries: [],
        reviewed: 0,
      };
      groupMap.set(key, group);
      groups.push(group);
    }

    const group = groupMap.get(key);
    const review = normalizeReview(getReview(entry.id));
    if (review.status !== "unreviewed") {
      group.reviewed += 1;
    }
    group.entries.push({
      entry,
      review,
      visibleIndex: index,
    });
  });

  return groups;
}

function renderStats() {
  const counts = statusCounts();
  const reviewed = counts.total - counts.unreviewed;
  nodes.summaryCount.textContent = `${reviewed} / ${counts.total} reviewed`;
  nodes.statusStats.innerHTML = [
    ["all", counts.total],
    ["pass", counts.pass],
    ["revise", counts.revise],
    ["redo", counts.redo],
  ]
    .map(
      ([status, value]) => `
        <div class="stat-card" data-status="${escapeHtml(status)}">
          <strong>${value}</strong>
          <span class="panel-label">${escapeHtml(status)}</span>
        </div>
      `,
    )
    .join("");
}

function renderList() {
  if (!state.filteredEntries.length) {
    nodes.filteredCount.textContent = "0 visible";
    nodes.entryList.innerHTML = '<div class="empty-state">无匹配条目</div>';
    return;
  }

  const groups = buildGroupedEntries(state.filteredEntries);
  nodes.filteredCount.textContent = `${state.filteredEntries.length} visible / ${groups.length} groups`;

  nodes.entryList.innerHTML = groups
    .map((group) => {
      const groupItems = group.entries
        .map(({ entry, review, visibleIndex }) => {
          const selected = entry.id === state.selectedId ? " is-selected" : "";
          return `
            <button class="entry-item${selected}" type="button" data-entry-id="${escapeHtml(entry.id)}">
              <div class="entry-item__topline">
                <div>
                  <div class="entry-item__meta">${String(visibleIndex + 1).padStart(4, "0")} / ${escapeHtml(group.year)}</div>
                  <div class="entry-item__title">${escapeHtml(entry.filename)}</div>
                </div>
                <span class="status-badge" data-status="${escapeHtml(review.status)}">${escapeHtml(review.status)}</span>
              </div>
              <div class="entry-item__path">${escapeHtml(entry.repo_path)}</div>
            </button>
          `;
        })
        .join("");

      return `
        <section class="entry-group" data-group-key="${escapeHtml(group.key)}">
          <div class="entry-group__header">
            <div class="entry-group__topline">
              <div>
                <div class="panel-label">paper group</div>
                <div class="entry-group__title">${escapeHtml(group.key)}</div>
              </div>
              <div class="group-summary__value">${group.reviewed} / ${group.entries.length} reviewed</div>
            </div>
            <div class="group-summary">
              <div class="group-summary__meta">${escapeHtml(group.paper)}</div>
              <div class="group-summary__meta">${group.entries.length} items</div>
            </div>
          </div>
          <div class="entry-group__items">
            ${groupItems}
          </div>
        </section>
      `;
    })
    .join("");

  nodes.entryList.querySelectorAll("[data-entry-id]").forEach((button) => {
    button.addEventListener("click", () => {
      state.selectedId = button.dataset.entryId;
      render();
    });
  });
}

function setViewerHint(visible) {
  nodes.viewerFallback.hidden = !visible;
}

function renderViewer() {
  const entry = selectedEntry();
  if (!entry) {
    nodes.entryMeta.textContent = "No selection";
    nodes.entryTitle.textContent = "暂无条目";
    nodes.entryPath.textContent = "-";
    nodes.pdfFrame.removeAttribute("src");
    setViewerHint(false);
    nodes.openPdfLink.href = "#";
    nodes.notesInput.value = "";
    nodes.notesInput.disabled = true;
    nodes.prevBtn.disabled = true;
    nodes.nextBtn.disabled = true;
    nodes.saveStamp.textContent = "-";
    nodes.statusButtons.forEach((button) => {
      button.disabled = true;
      button.classList.toggle("is-active", button.dataset.status === "unreviewed");
    });
    return;
  }

  const review = normalizeReview(getReview(entry.id));
  const currentIndex = state.filteredEntries.findIndex((item) => item.id === entry.id);

  nodes.entryMeta.textContent = `${safeText(entry.year, "unknown")} / ${safeText(entry.paper, "-")} / ${safeText(entry.fragment_path, "-")}`;
  nodes.entryTitle.textContent = entry.repo_path;
  nodes.entryPath.textContent = entry.pdf_path;
  nodes.openPdfLink.href = entry.pdf_path;
  nodes.saveStamp.textContent = formatStamp(review.updated_at);
  setViewerHint(true);

  if (nodes.pdfFrame.getAttribute("src") !== entry.pdf_path) {
    nodes.pdfFrame.setAttribute("src", entry.pdf_path);
  }

  nodes.notesInput.disabled = false;
  if (document.activeElement !== nodes.notesInput) {
    nodes.notesInput.value = review.notes;
  }

  nodes.prevBtn.disabled = currentIndex <= 0;
  nodes.nextBtn.disabled = currentIndex === -1 || currentIndex >= state.filteredEntries.length - 1;

  nodes.statusButtons.forEach((button) => {
    button.disabled = false;
    button.classList.toggle("is-active", button.dataset.status === review.status);
  });
}

function renderFilterButtons() {
  nodes.filterButtons.forEach((button) => {
    button.classList.toggle("is-active", button.dataset.filter === state.filter);
  });
}

function renderManifestMeta() {
  if (!state.manifest) {
    nodes.manifestStamp.textContent = "unavailable";
    return;
  }
  nodes.manifestStamp.textContent = formatStamp(state.manifest.generated_at);
}

function render() {
  applyFilters();
  renderManifestMeta();
  renderFilterButtons();
  renderStats();
  renderList();
  renderViewer();
}

function downloadBlob(name, content, type) {
  const blob = new Blob([content], { type });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = name;
  anchor.click();
  URL.revokeObjectURL(url);
}

function buildExportPayload() {
  return {
    exported_at: new Date().toISOString(),
    manifest_generated_at: safeText(state.manifest?.generated_at, ""),
    manifest_total: Number(state.manifest?.total || state.manifest?.entries?.length || 0),
    reviews: state.reviews,
  };
}

function exportJson() {
  downloadBlob(
    "comparison-review-export.json",
    JSON.stringify(buildExportPayload(), null, 2),
    "application/json",
  );
}

function csvEscape(value) {
  const text = String(value ?? "");
  if (/[",\n]/.test(text)) {
    return `"${text.replaceAll('"', '""')}"`;
  }
  return text;
}

function exportCsv() {
  const rows = [
    ["repo_path", "pdf_path", "status", "notes", "updated_at"],
    ...(state.manifest?.entries || []).map((entry) => {
      const review = normalizeReview(getReview(entry.id));
      return [entry.repo_path, entry.pdf_path, review.status, review.notes, review.updated_at];
    }),
  ];
  const csv = rows.map((row) => row.map(csvEscape).join(",")).join("\n");
  downloadBlob("comparison-review-export.csv", `${csv}\n`, "text/csv;charset=utf-8");
}

function importJson(file) {
  const reader = new FileReader();
  reader.onload = () => {
    try {
      const parsed = JSON.parse(String(reader.result || "{}"));
      if (!parsed || typeof parsed !== "object" || !parsed.reviews || typeof parsed.reviews !== "object") {
        throw new Error("missing reviews");
      }
      Object.entries(parsed.reviews).forEach(([entryId, review]) => {
        state.reviews[entryId] = normalizeReview(review);
      });
      persistReviews();
      render();
    } catch (error) {
      window.alert(`导入失败: ${error.message}`);
    } finally {
      nodes.importJsonInput.value = "";
    }
  };
  reader.readAsText(file, "utf-8");
}

function moveSelection(offset) {
  const currentIndex = state.filteredEntries.findIndex((entry) => entry.id === state.selectedId);
  const nextIndex = currentIndex + offset;
  if (nextIndex < 0 || nextIndex >= state.filteredEntries.length) {
    return;
  }
  state.selectedId = state.filteredEntries[nextIndex].id;
  render();
}

async function loadManifest() {
  const response = await fetch("./manifest.json", { cache: "no-store" });
  if (!response.ok) {
    throw new Error(`manifest load failed: ${response.status}`);
  }
  const manifest = await response.json();
  if (!manifest || !Array.isArray(manifest.entries)) {
    throw new Error("manifest format invalid");
  }
  state.manifest = manifest;
}

function bindEvents() {
  nodes.searchInput.addEventListener("input", (event) => {
    state.query = event.target.value;
    render();
  });

  nodes.filterButtons.forEach((button) => {
    button.addEventListener("click", () => {
      state.filter = button.dataset.filter;
      render();
    });
  });

  nodes.statusButtons.forEach((button) => {
    button.addEventListener("click", () => {
      const entry = selectedEntry();
      if (!entry) {
        return;
      }
      setReview(entry.id, { status: button.dataset.status });
    });
  });

  nodes.notesInput.addEventListener("input", (event) => {
    const entry = selectedEntry();
    if (!entry) {
      return;
    }
    setReview(entry.id, { notes: event.target.value });
  });

  nodes.prevBtn.addEventListener("click", () => moveSelection(-1));
  nodes.nextBtn.addEventListener("click", () => moveSelection(1));
  nodes.exportJsonBtn.addEventListener("click", exportJson);
  nodes.exportCsvBtn.addEventListener("click", exportCsv);
  nodes.importJsonInput.addEventListener("change", (event) => {
    const file = event.target.files?.[0];
    if (file) {
      importJson(file);
    }
  });

  window.addEventListener("keydown", (event) => {
    if (event.target === nodes.notesInput) {
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      moveSelection(-1);
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      moveSelection(1);
    }
  });
}

async function init() {
  loadReviews();
  bindEvents();
  try {
    await loadManifest();
    render();
  } catch (error) {
    nodes.entryList.innerHTML = `<div class="empty-state">${escapeHtml(error.message)}</div>`;
    nodes.manifestStamp.textContent = "failed";
    console.error(error);
  }
}

init();
