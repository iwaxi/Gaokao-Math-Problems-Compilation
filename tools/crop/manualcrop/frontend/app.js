function screenToImage(point, view) {
  return {
    x: (point.x - view.x) / view.scale,
    y: (point.y - view.y) / view.scale,
  };
}

function normalizeBox(box) {
  return {
    x1: Math.floor(Math.min(box.x1, box.x2)),
    y1: Math.floor(Math.min(box.y1, box.y2)),
    x2: Math.ceil(Math.max(box.x1, box.x2)),
    y2: Math.ceil(Math.max(box.y1, box.y2)),
  };
}

function clampBox(box, width, height) {
  const normalized = normalizeBox(box);
  return {
    x1: Math.max(0, Math.min(width, normalized.x1)),
    y1: Math.max(0, Math.min(height, normalized.y1)),
    x2: Math.max(0, Math.min(width, normalized.x2)),
    y2: Math.max(0, Math.min(height, normalized.y2)),
  };
}

function moveBox(box, dx, dy, width, height) {
  const boxWidth = box.x2 - box.x1;
  const boxHeight = box.y2 - box.y1;
  const x1 = Math.max(0, Math.min(width - boxWidth, box.x1 + dx));
  const y1 = Math.max(0, Math.min(height - boxHeight, box.y1 + dy));
  return { x1, y1, x2: x1 + boxWidth, y2: y1 + boxHeight };
}

function nextLowConfidence(items, currentID) {
  if (!Array.isArray(items) || items.length === 0) return null;
  const current = Math.max(-1, items.findIndex((item) => item.id === currentID));
  for (let offset = 1; offset <= items.length; offset += 1) {
    const item = items[(current + offset) % items.length];
    if (recordLowConfidence(item)) return item;
  }
  return null;
}

function recordDirectPass(record) {
  return record?.status === "skipped" && [
    "nonuniform_or_photographic_background",
    "photographic_color_variation",
  ].includes(record.reason);
}

function recordPolicySkip(record) {
  return record?.status === "skipped" && ["choice_size_rule", "manual_crop_options"].includes(record.reason);
}

function recordNeedsManual(record) {
  return record?.status === "skipped" && !recordDirectPass(record) && !recordPolicySkip(record);
}

function trimValues(trim) {
  if (typeof trim !== "string") return null;
  const values = trim.trim().split(/\s+/).map((value) => Number.parseFloat(value.replace(/bp$/, "")));
  return values.length === 4 && values.every(Number.isFinite) ? values : null;
}

function recordNeedsCropReview(record) {
  return recordNeedsManual(record);
}

function recordLowConfidence(record) {
  return recordNeedsManual(record);
}

function boxFromTrim(record, width, height) {
  const values = trimValues(record?.trim);
  if (!values || !values.some((value) => value > 0.0005)) return null;
  const [leftBP, bottomBP, rightBP, topBP] = values;
  const densityX = record?.density_x > 0 ? record.density_x : 72;
  const densityY = record?.density_y > 0 ? record.density_y : densityX;
  return clampBox({
    x1: Math.round(leftBP * densityX / 72),
    y1: Math.round(topBP * densityY / 72),
    x2: width - Math.round(rightBP * densityX / 72),
    y2: height - Math.round(bottomBP * densityY / 72),
  }, width, height);
}

function adjacentRecord(items, currentID, direction) {
  if (!Array.isArray(items) || items.length === 0) return null;
  const current = items.findIndex((item) => item.id === currentID);
  if (current < 0) return items[0];
  const offset = direction < 0 ? -1 : 1;
  const index = current + offset;
  return index >= 0 && index < items.length ? items[index] : null;
}

function adjacentPage(page, pageCount, direction) {
  if (!Number.isInteger(pageCount) || pageCount <= 0) return null;
  if (direction < 0) {
    return { page: page > 1 ? page - 1 : pageCount, edge: "last" };
  }
  return { page: page < pageCount ? page + 1 : 1, edge: "first" };
}

function statusLabel(status) {
  const labels = {
    mapped: "可靠映射",
    "trim-only": "仅裁边",
    skipped: "待人工",
    pending: "等待检测",
  };
  return labels[status] || "未知状态";
}

function recordStatusLabel(record) {
  if (record?.trim_passed) return "仅裁边已通过";
  if (record?.status === "trim-only") return "裁边已通过（字号待定）";
  if (record?.status === "skipped" && record.reason === "choice_size_rule") return "规则跳过";
  if (record?.status === "skipped" && record.reason === "manual_crop_options") return "已有裁边参数";
  if (recordDirectPass(record)) return "直接通过";
  if (recordNeedsManual(record)) return "待人工";
  return statusLabel(record?.status);
}

function recordTagType(record) {
  if (record?.status === "mapped" || record?.status === "trim-only" || record?.trim_passed || recordDirectPass(record)) return "ok";
  if (record?.status === "pending" || ["choice_size_rule", "manual_crop_options"].includes(record?.reason)) return "manual";
  return "risk";
}

function progressPercent(completed, total) {
  if (!Number.isFinite(total) || total <= 0) return 0;
  const percent = Number(completed) * 100 / total;
  return Math.max(0, Math.min(100, Math.round(percent * 10) / 10));
}

function progressLabels(campaign) {
  if (campaign === "scale-review") {
    return { overline: "LUNA SCALE REVIEW · LIVE", title: "字号待定点修进度" };
  }
  return { overline: "LUNA CROP QUEUE · LIVE", title: "低置信度整卷进度" };
}

const cropMath = {
  adjacentRecord,
  adjacentPage,
  boxFromTrim,
  clampBox,
  moveBox,
  nextLowConfidence,
  normalizeBox,
  progressPercent,
  progressLabels,
  recordTagType,
  recordStatusLabel,
  screenToImage,
  statusLabel,
};

if (typeof module !== "undefined" && module.exports) {
  module.exports = cropMath;
}

if (typeof window !== "undefined") {
  window.ManualCropMath = cropMath;
}

if (typeof document !== "undefined") {
  const $ = (id) => document.getElementById(id);
  const state = {
    page: 1,
    pageSize: 36,
    pageCount: 0,
    items: [],
    selected: null,
    image: null,
    view: { x: 0, y: 0, scale: 1 },
    box: null,
    drag: null,
    spaceDown: false,
    catalogAbort: null,
    pollTimer: null,
    toastTimer: null,
    progressSource: null,
    progressRetry: null,
  };

  const eventLabels = {
    activate: "派发",
    complete: "待复审",
    pass: "通过",
    block: "阻塞",
    risk: "风险",
    reopen: "重开",
  };

  const reasonLabels = {
    low_detector_confidence: "检测器置信度不足",
    ocr_unavailable: "文字检测不可用",
    manual_crop_options: "已有人工裁切参数",
    choice_size_rule: "选择题尺寸规则",
    photo_or_scan: "照片或扫描稿",
    label_scale_exceeds_text_block: "建议宽度超出版心",
    no_repeated_label_height: "无法取得重复字号",
    cv_fallback_width_exceeds_safe_limit: "估算宽度超出安全范围",
    nonuniform_or_photographic_background: "背景不均匀或疑似照片",
    photographic_color_variation: "颜色变化疑似照片",
    detector_disagreement: "文字检测结果不一致",
    cached_trim_layout: "已缓存裁边",
    cached_generated_layout: "已缓存可靠映射",
    awaiting_detection: "等待完整检测",
  };

  async function apiJSON(path, options = {}) {
    const response = await fetch(path, {
      ...options,
      headers: { "Content-Type": "application/json", ...(options.headers || {}) },
      cache: "no-store",
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) {
      const error = new Error(data?.error?.message || `请求失败：${response.status}`);
      error.code = data?.error?.code || "request_failed";
      error.status = response.status;
      throw error;
    }
    return data;
  }

  function renderProgress(snapshot) {
    if (snapshot.error) {
      setProgressConnection("error", "状态读取失败");
      return;
    }
    const percent = progressPercent(snapshot.completed, snapshot.total);
    const labels = progressLabels(snapshot.campaign);
    $("batchOverline").textContent = labels.overline;
    $("batchTitle").textContent = labels.title;
    $("batchTotal").textContent = snapshot.total ?? 0;
    $("batchActive").textContent = snapshot.active ?? 0;
    $("batchQueued").textContent = snapshot.queued ?? 0;
    $("batchReview").textContent = snapshot.review ?? 0;
    $("batchCompleted").textContent = snapshot.completed ?? 0;
    $("batchBlocked").textContent = snapshot.blocked ?? 0;
    $("batchPercent").textContent = `${percent}%`;
    $("batchProgress").style.width = `${percent}%`;
    const updated = snapshot.updated_at ? new Date(snapshot.updated_at) : null;
    $("batchUpdated").textContent = updated && !Number.isNaN(updated.valueOf())
      ? `最后同步 ${updated.toLocaleTimeString("zh-CN", { hour12: false })}`
      : "等待队列状态";
    renderActiveThreads(snapshot.active_items || []);
    renderProgressEvents(snapshot.recent_events || []);
  }

  function renderActiveThreads(items) {
    const container = $("batchActiveList");
    container.replaceChildren();
    if (!items.length) {
      const empty = document.createElement("p");
      empty.textContent = "暂无活跃线程";
      container.append(empty);
      return;
    }
    items.slice(0, 6).forEach((item) => {
      const row = document.createElement("div");
      row.className = "batch-row";
      const path = document.createElement("code");
      path.textContent = item.content_path.replace(/^content\//, "").replace(/\.tex$/, "");
      path.title = item.content_path;
      const phase = document.createElement("span");
      phase.className = "batch-row__phase";
      phase.textContent = item.phase || "处理中";
      row.append(path, phase);
      container.append(row);
    });
  }

  function renderProgressEvents(events) {
    const container = $("batchEvents");
    container.replaceChildren();
    if (!events.length) {
      const empty = document.createElement("p");
      empty.textContent = "暂无事件";
      container.append(empty);
      return;
    }
    events.slice(0, 6).forEach((event) => {
      const row = document.createElement("div");
      row.className = `batch-row event--${event.event}`;
      const path = document.createElement("code");
      path.textContent = event.content_path.replace(/^content\//, "").replace(/\.tex$/, "");
      path.title = event.reason || event.content_path;
      const label = document.createElement("span");
      label.className = "batch-row__phase";
      label.textContent = eventLabels[event.event] || event.event;
      row.append(path, label);
      container.append(row);
    });
  }

  function setProgressConnection(status, label) {
    const chip = $("batchConnection");
    chip.className = `live-chip is-${status}`;
    chip.lastChild.textContent = label;
  }

  async function loadProgressFallback() {
    try {
      renderProgress(await apiJSON("/api/progress"));
    } catch (_) {
      setProgressConnection("error", "等待重连");
    }
  }

  function connectProgress() {
    if (state.progressSource) state.progressSource.close();
    setProgressConnection("connecting", "连接中");
    const source = new EventSource("/api/progress/stream");
    state.progressSource = source;
    source.addEventListener("open", () => setProgressConnection("live", "实时"));
    source.addEventListener("progress", (event) => {
      try {
        renderProgress(JSON.parse(event.data));
        setProgressConnection("live", "实时");
      } catch (_) {
        setProgressConnection("error", "数据异常");
      }
    });
    source.addEventListener("error", () => {
      setProgressConnection("error", "自动重连");
      loadProgressFallback();
    });
  }

  function currentFilters() {
    return {
      low_confidence: $("filterLow").checked ? "true" : "",
      confidence_kind: $("filterConfidenceKind").value,
      q: $("filterQuery").value.trim(),
      status: $("filterStatus").value,
      reason: $("filterReason").value,
      year: $("filterYear").value,
      paper: $("filterPaper").value,
      manual: $("filterManual").value,
      page: String(state.page),
      page_size: String(state.pageSize),
    };
  }

  async function loadCatalog(options = {}) {
    const selectedID = options.selectID || state.selected?.id || "";
    if (state.catalogAbort) state.catalogAbort.abort();
    state.catalogAbort = new AbortController();
    const query = new URLSearchParams();
    Object.entries(currentFilters()).forEach(([key, value]) => {
      if (value) query.set(key, value);
    });
    try {
      const response = await fetch(`/api/catalog?${query}`, {
        signal: state.catalogAbort.signal,
        cache: "no-store",
      });
      if (!response.ok) throw new Error(`读取目录失败：${response.status}`);
      const page = await response.json();
      state.items = page.items || [];
      state.page = page.page || 1;
      state.pageCount = page.page_count || 0;
      renderStats(page.stats || {});
      renderFacets(page.facets || {});
      renderCatalog(page.total || 0);
      renderScanStatus(page);
      let nextSelected;
      if (options.selectEdge === "last") {
        nextSelected = state.items.at(-1) || null;
      } else if (options.selectEdge === "first") {
        nextSelected = state.items[0] || null;
      } else {
        nextSelected = state.items.find((item) => item.id === selectedID) || state.items[0] || null;
      }
      if (nextSelected) {
        await selectRecord(nextSelected, state.selected?.id !== nextSelected.id || state.selected?.hash !== nextSelected.hash);
      } else {
        clearEditor();
      }
      if (page.scanning) scheduleCatalogPoll();
    } catch (error) {
      if (error.name !== "AbortError") {
        setScanStatus("error", error.message);
        showToast(error.message, true);
      }
    }
  }

  function renderStats(stats) {
    $("statTotal").textContent = stats.total ?? "—";
    $("statLow").textContent = stats.low_confidence ?? "—";
    $("statMapped").textContent = stats.mapped ?? "—";
    $("statManual").textContent = stats.manual ?? "—";
  }

  function renderFacets(facets) {
    updateSelectOptions($("filterStatus"), facets.statuses || [], "全部状态", statusLabel);
    updateSelectOptions($("filterReason"), facets.reasons || [], "全部原因", displayReason);
    updateSelectOptions($("filterYear"), facets.years || [], "全部", (value) => value);
    updateSelectOptions($("filterPaper"), facets.papers || [], "全部", (value) => value);
  }

  function updateSelectOptions(select, values, emptyLabel, labeler) {
    const previous = select.value;
    select.replaceChildren();
    const empty = document.createElement("option");
    empty.value = "";
    empty.textContent = emptyLabel;
    select.append(empty);
    values.forEach((value) => {
      const option = document.createElement("option");
      option.value = value;
      option.textContent = labeler(value);
      select.append(option);
    });
    if (values.includes(previous)) select.value = previous;
  }

  function renderCatalog(total) {
    const container = $("catalog");
    container.replaceChildren();
    $("resultCount").textContent = `${total} 张`;
    $("pageStatus").textContent = state.pageCount ? `${state.page} / ${state.pageCount}` : "0 / 0";
    $("previousPage").disabled = state.page <= 1;
    $("nextPage").disabled = state.pageCount === 0 || state.page >= state.pageCount;
    if (!state.items.length) {
      const empty = document.createElement("div");
      empty.className = "catalog-empty";
      empty.textContent = "当前筛选条件下没有图片";
      container.append(empty);
      return;
    }
    const fragment = document.createDocumentFragment();
    state.items.forEach((record) => fragment.append(createFigureRow(record)));
    container.append(fragment);
  }

  function createFigureRow(record) {
    const row = document.createElement("button");
    row.type = "button";
    row.className = `figure-row${state.selected?.id === record.id ? " is-selected" : ""}`;
    row.dataset.id = record.id;
    row.addEventListener("click", () => selectRecord(record, true));

    const thumb = document.createElement("span");
    thumb.className = "figure-thumb";
    const image = document.createElement("img");
    image.loading = "lazy";
    image.alt = "";
    image.src = `/api/images/${record.id}/thumbnail?v=${record.hash}`;
    thumb.append(image);

    const info = document.createElement("span");
    info.className = "figure-info";
    const path = document.createElement("span");
    path.className = "figure-path";
    path.textContent = record.path.split("/").at(-1);
    path.title = record.path;
    const paper = document.createElement("span");
    paper.className = "figure-paper";
    paper.textContent = `${record.year} · ${record.paper} · ${record.width}×${record.height}`;
    const tags = document.createElement("span");
    tags.className = "figure-tags";
    const directPass = recordDirectPass(record);
    const policyOrPending = record.status === "pending" || ["choice_size_rule", "manual_crop_options"].includes(record.reason);
    tags.append(createTag(recordStatusLabel(record), recordTagType(record), record.status));
    if (record.reason) tags.append(createTag(displayReason(record.reason), directPass ? "ok" : policyOrPending ? "manual" : "risk", record.reason));
    if (record.manual) tags.append(createTag("人工", "manual"));
    if (record.trim_passed) tags.append(createTag("仅裁边已通过", "ok"));
    info.append(path, paper, tags);
    row.append(thumb, info);
    return row;
  }

  function createTag(text, type, title = "") {
    const tag = document.createElement("span");
    tag.className = `tag tag--${type}`;
    tag.textContent = text;
    if (title) tag.title = title;
    return tag;
  }

  function displayReason(reason) {
    return reasonLabels[reason] || reason.replaceAll("_", " ");
  }

  function renderScanStatus(page) {
    if (page.scanning) {
      setScanStatus("scanning", "正在检测图片");
    } else if (page.scan_error) {
      setScanStatus("error", page.scan_error);
    } else {
      setScanStatus("ready", `目录已就绪 · ${page.stats?.total ?? 0} 张`);
    }
  }

  function setScanStatus(mode, message) {
    const element = $("scanStatus");
    element.className = `scan-status is-${mode}`;
    element.lastElementChild.textContent = message;
  }

  function scheduleCatalogPoll() {
    clearTimeout(state.pollTimer);
    state.pollTimer = setTimeout(() => loadCatalog(), 1500);
  }

  async function selectRecord(record, reloadImage) {
    state.selected = record;
    document.querySelectorAll(".figure-row").forEach((row) => row.classList.toggle("is-selected", row.dataset.id === record.id));
    $("editorTitle").textContent = record.path.split("/").at(-1);
    $("selectedPath").textContent = record.path;
    $("selectedMeta").textContent = `${record.year} / ${record.paper} · ${recordStatusLabel(record)}`;
    $("imageWarning").hidden = record.format !== "jpeg";
    $("imageWarning").textContent = record.format === "jpeg" ? "JPEG 裁切会以质量 100 重新编码；原始字节保存在撤销历史。" : "";
    $("widthCM").value = defaultWidth(record).toFixed(1);
    updateNavigationUI();
    updateTrimPassUI();
    if (reloadImage || !state.image) await loadSelectedImage(record);
    await refreshHistory(record);
  }

  function defaultWidth(record) {
    const known = record.manual_width_cm || record.width_cm || record.explicit_width_cm;
    if (known > 0) return known;
    const density = record.density_x > 0 ? record.density_x : 72;
    return Math.max(0.5, Math.min(17, Math.round((record.width * 2.54 / density) * 10) / 10));
  }

  function loadSelectedImage(record) {
    return new Promise((resolve, reject) => {
      const image = new Image();
      image.decoding = "async";
      image.onload = () => {
        if (state.selected?.id !== record.id) return resolve();
        state.image = image;
        state.box = boxFromTrim(record, image.naturalWidth, image.naturalHeight) || { x1: 0, y1: 0, x2: image.naturalWidth, y2: image.naturalHeight };
        $("canvasEmpty").hidden = true;
        fitImageToCanvas();
        updateCropUI();
        resolve();
      };
      image.onerror = () => {
        showToast("图片加载失败", true);
        reject(new Error("图片加载失败"));
      };
      image.src = `/api/images/${record.id}?v=${record.hash}`;
    });
  }

  function clearEditor() {
    state.selected = null;
    state.image = null;
    state.box = null;
    $("editorTitle").textContent = "选择一张题图开始";
    $("selectedMeta").textContent = "NO FIGURE SELECTED";
    $("selectedPath").textContent = "—";
    $("canvasEmpty").hidden = false;
    $("saveCrop").disabled = true;
    $("undoCrop").disabled = true;
    $("trimPass").disabled = true;
    $("previousImage").disabled = true;
    $("nextImage").disabled = true;
    drawCanvas();
  }

  function canvasSize() {
    const canvas = $("cropCanvas");
    const rect = canvas.getBoundingClientRect();
    const ratio = window.devicePixelRatio || 1;
    const width = Math.max(1, Math.round(rect.width));
    const height = Math.max(1, Math.round(rect.height));
    if (canvas.width !== Math.round(width * ratio) || canvas.height !== Math.round(height * ratio)) {
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(height * ratio);
    }
    return { canvas, width, height, ratio };
  }

  function fitImageToCanvas() {
    if (!state.image) return;
    const { width, height } = canvasSize();
    const padding = 28;
    state.view.scale = Math.min((width - padding * 2) / state.image.naturalWidth, (height - padding * 2) / state.image.naturalHeight);
    state.view.scale = Math.max(0.02, state.view.scale);
    state.view.x = (width - state.image.naturalWidth * state.view.scale) / 2;
    state.view.y = (height - state.image.naturalHeight * state.view.scale) / 2;
    drawCanvas();
  }

  function drawCanvas() {
    const { canvas, width, height, ratio } = canvasSize();
    const context = canvas.getContext("2d");
    context.setTransform(ratio, 0, 0, ratio, 0, 0);
    context.clearRect(0, 0, width, height);
    if (!state.image) return;
    const imageWidth = state.image.naturalWidth * state.view.scale;
    const imageHeight = state.image.naturalHeight * state.view.scale;
    context.imageSmoothingEnabled = true;
    context.imageSmoothingQuality = "high";
    context.drawImage(state.image, state.view.x, state.view.y, imageWidth, imageHeight);
    if (!state.box) return;
    const screen = boxToScreen(state.box);
    context.save();
    context.beginPath();
    context.rect(state.view.x, state.view.y, imageWidth, imageHeight);
    context.rect(screen.x, screen.y, screen.width, screen.height);
    context.fillStyle = "rgba(8, 10, 8, .70)";
    context.fill("evenodd");
    context.strokeStyle = "#f2a72b";
    context.lineWidth = 1.5;
    context.setLineDash([8, 5]);
    context.strokeRect(screen.x + 0.5, screen.y + 0.5, screen.width, screen.height);
    context.setLineDash([]);
    drawHandles(context, screen);
    context.restore();
  }

  function boxToScreen(box) {
    return {
      x: state.view.x + box.x1 * state.view.scale,
      y: state.view.y + box.y1 * state.view.scale,
      width: (box.x2 - box.x1) * state.view.scale,
      height: (box.y2 - box.y1) * state.view.scale,
    };
  }

  function handlePoints(screen) {
    const x = screen.x;
    const y = screen.y;
    const right = x + screen.width;
    const bottom = y + screen.height;
    const midX = x + screen.width / 2;
    const midY = y + screen.height / 2;
    return [
      ["nw", x, y], ["n", midX, y], ["ne", right, y], ["e", right, midY],
      ["se", right, bottom], ["s", midX, bottom], ["sw", x, bottom], ["w", x, midY],
    ];
  }

  function drawHandles(context, screen) {
    context.fillStyle = "#f2a72b";
    context.strokeStyle = "#17130a";
    handlePoints(screen).forEach(([, x, y]) => {
      context.fillRect(x - 4, y - 4, 8, 8);
      context.strokeRect(x - 4, y - 4, 8, 8);
    });
  }

  function drawPreview() {
    const canvas = $("cropPreview");
    const frame = canvas.parentElement.getBoundingClientRect();
    const ratio = window.devicePixelRatio || 1;
    const width = Math.max(1, Math.round(frame.width - 2));
    const height = Math.max(1, Math.round(frame.height - 2));
    canvas.width = Math.round(width * ratio);
    canvas.height = Math.round(height * ratio);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${height}px`;
    const context = canvas.getContext("2d");
    context.setTransform(ratio, 0, 0, ratio, 0, 0);
    context.clearRect(0, 0, width, height);
    if (!state.image || !state.box) return;
    const cropWidth = state.box.x2 - state.box.x1;
    const cropHeight = state.box.y2 - state.box.y1;
    const scale = Math.min(width / cropWidth, height / cropHeight);
    const outWidth = cropWidth * scale;
    const outHeight = cropHeight * scale;
    context.fillStyle = "#f2f0e7";
    context.fillRect(0, 0, width, height);
    context.drawImage(
      state.image,
      state.box.x1, state.box.y1, cropWidth, cropHeight,
      (width - outWidth) / 2, (height - outHeight) / 2, outWidth, outHeight,
    );
  }

  function updateCropUI() {
    if (!state.image || !state.box) return;
    const width = state.image.naturalWidth;
    const height = state.image.naturalHeight;
    state.box = clampBox(state.box, width, height);
    $("coordX1").value = state.box.x1;
    $("coordY1").value = state.box.y1;
    $("coordX2").value = state.box.x2;
    $("coordY2").value = state.box.y2;
    const cropWidth = state.box.x2 - state.box.x1;
    const cropHeight = state.box.y2 - state.box.y1;
    const percent = Math.max(0, (cropWidth * cropHeight / (width * height)) * 100);
    const fullImage = state.box.x1 === 0 && state.box.y1 === 0 && state.box.x2 === width && state.box.y2 === height;
    const invalid = cropWidth < 2 || cropHeight < 2;
    const narrowMargin = Math.min(state.box.x1, state.box.y1, width - state.box.x2, height - state.box.y2) < 3;
    const metrics = $("cropMetrics");
    metrics.textContent = `${cropWidth} × ${cropHeight} px · 保留 ${percent.toFixed(1)}%${fullImage ? " · 尚未裁切" : ""}`;
    metrics.classList.toggle("is-warning", invalid || (!fullImage && narrowMargin));
    const widthCM = Number.parseFloat($("widthCM").value);
    $("saveCrop").disabled = !state.selected || invalid || fullImage || !(widthCM >= 0.5 && widthCM <= 17);
    drawCanvas();
    drawPreview();
  }

  function canvasPoint(event) {
    const rect = $("cropCanvas").getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  }

  function findHandle(point) {
    if (!state.box) return "";
    const threshold = 10;
    for (const [name, x, y] of handlePoints(boxToScreen(state.box))) {
      if (Math.hypot(point.x - x, point.y - y) <= threshold) return name;
    }
    return "";
  }

  function pointInsideBox(point) {
    if (!state.box) return false;
    const imagePoint = screenToImage(point, state.view);
    return imagePoint.x >= state.box.x1 && imagePoint.x <= state.box.x2 && imagePoint.y >= state.box.y1 && imagePoint.y <= state.box.y2;
  }

  function pointerDown(event) {
    if (!state.image) return;
    const canvas = $("cropCanvas");
    const point = canvasPoint(event);
    if (event.button === 1 || state.spaceDown) {
      state.drag = { mode: "pan", screenStart: point, viewStart: { ...state.view } };
      canvas.classList.add("is-panning");
    } else if (event.button === 0) {
      const imagePoint = screenToImage(point, state.view);
      const handle = findHandle(point);
      state.drag = {
        mode: handle ? "resize" : pointInsideBox(point) ? "move" : "create",
        handle,
        imageStart: imagePoint,
        boxStart: state.box ? { ...state.box } : null,
      };
      if (state.drag.mode === "create") {
        state.box = clampBox({ x1: imagePoint.x, y1: imagePoint.y, x2: imagePoint.x, y2: imagePoint.y }, state.image.naturalWidth, state.image.naturalHeight);
      }
    }
    if (state.drag) {
      canvas.setPointerCapture(event.pointerId);
      event.preventDefault();
    }
  }

  function pointerMove(event) {
    if (!state.drag || !state.image) return;
    const point = canvasPoint(event);
    if (state.drag.mode === "pan") {
      state.view.x = state.drag.viewStart.x + point.x - state.drag.screenStart.x;
      state.view.y = state.drag.viewStart.y + point.y - state.drag.screenStart.y;
      drawCanvas();
      return;
    }
    const imagePoint = screenToImage(point, state.view);
    const width = state.image.naturalWidth;
    const height = state.image.naturalHeight;
    if (state.drag.mode === "create") {
      state.box = clampBox({ x1: state.drag.imageStart.x, y1: state.drag.imageStart.y, x2: imagePoint.x, y2: imagePoint.y }, width, height);
    } else if (state.drag.mode === "move") {
      const dx = Math.round(imagePoint.x - state.drag.imageStart.x);
      const dy = Math.round(imagePoint.y - state.drag.imageStart.y);
      state.box = moveBox(state.drag.boxStart, dx, dy, width, height);
    } else if (state.drag.mode === "resize") {
      state.box = resizeBox(state.drag.boxStart, state.drag.handle, imagePoint, width, height);
    }
    updateCropUI();
  }

  function pointerUp(event) {
    if (!state.drag) return;
    state.drag = null;
    $("cropCanvas").classList.remove("is-panning");
    if ($("cropCanvas").hasPointerCapture(event.pointerId)) $("cropCanvas").releasePointerCapture(event.pointerId);
    updateCropUI();
  }

  function resizeBox(box, handle, point, width, height) {
    const next = { ...box };
    if (handle.includes("w")) next.x1 = point.x;
    if (handle.includes("e")) next.x2 = point.x;
    if (handle.includes("n")) next.y1 = point.y;
    if (handle.includes("s")) next.y2 = point.y;
    return clampBox(next, width, height);
  }

  function wheelZoom(event) {
    if (!state.image) return;
    event.preventDefault();
    const point = canvasPoint(event);
    const anchor = screenToImage(point, state.view);
    const factor = event.deltaY < 0 ? 1.12 : 1 / 1.12;
    const nextScale = Math.max(0.02, Math.min(12, state.view.scale * factor));
    state.view.x = point.x - anchor.x * nextScale;
    state.view.y = point.y - anchor.y * nextScale;
    state.view.scale = nextScale;
    drawCanvas();
  }

  function nudgeBox(dx, dy) {
    if (!state.image || !state.box) return;
    state.box = moveBox(state.box, dx, dy, state.image.naturalWidth, state.image.naturalHeight);
    updateCropUI();
  }

  function resetBox() {
    if (!state.image) return;
    state.box = { x1: 0, y1: 0, x2: state.image.naturalWidth, y2: state.image.naturalHeight };
    updateCropUI();
  }

  function updateBoxFromInputs() {
    if (!state.image) return;
    state.box = clampBox({
      x1: Number($("coordX1").value),
      y1: Number($("coordY1").value),
      x2: Number($("coordX2").value),
      y2: Number($("coordY2").value),
    }, state.image.naturalWidth, state.image.naturalHeight);
    updateCropUI();
  }

  function showSaveDialog() {
    if ($("saveCrop").disabled || !state.selected) return;
    const details = $("confirmDetails");
    details.replaceChildren();
    const rows = [
      ["图片", state.selected.path],
      ["裁后尺寸", `${state.box.x2 - state.box.x1} × ${state.box.y2 - state.box.y1} px`],
      ["显示宽度", `${Number($("widthCM").value).toFixed(1)} cm`],
      ["坐标", `[${state.box.x1},${state.box.x2}) × [${state.box.y1},${state.box.y2})`],
    ];
    rows.forEach(([term, value]) => {
      const row = document.createElement("div");
      const dt = document.createElement("dt");
      const dd = document.createElement("dd");
      dt.textContent = term;
      dd.textContent = value;
      row.append(dt, dd);
      details.append(row);
    });
    $("confirmDialog").showModal();
  }

  async function saveCrop() {
    if (!state.selected || !state.box) return;
    const previousID = state.selected.id;
    const desiredNext = nextLowConfidence(state.items, previousID);
    $("confirmSave").disabled = true;
    try {
      const result = await apiJSON(`/api/images/${previousID}/crop`, {
        method: "POST",
        body: JSON.stringify({
          box: state.box,
          base_hash: state.selected.hash,
          width_cm: Number($("widthCM").value),
        }),
      });
      state.selected = result.record;
      showToast(`已保存 ${result.record.path}`);
      $("confirmDialog").close();
      await loadCatalog({ selectID: desiredNext?.id || previousID });
    } catch (error) {
      showToast(error.message, true);
    } finally {
      $("confirmSave").disabled = false;
    }
  }

  async function undoCrop() {
    if (!state.selected || $("undoCrop").disabled) return;
    $("undoCrop").disabled = true;
    try {
      const result = await apiJSON(`/api/images/${state.selected.id}/undo`, {
        method: "POST",
        body: JSON.stringify({ base_hash: state.selected.hash }),
      });
      state.selected = result.record;
      showToast("已恢复上一版图片");
      await loadCatalog({ selectID: result.record.id });
    } catch (error) {
      showToast(error.message, true);
      await refreshHistory(state.selected);
    }
  }

  function updateNavigationUI() {
    const disabled = !state.selected || (state.items.length < 2 && state.pageCount <= 1);
    $("previousImage").disabled = disabled;
    $("nextImage").disabled = disabled;
  }

  async function navigateImage(direction) {
    const record = adjacentRecord(state.items, state.selected?.id, direction);
    if (record) {
      await selectRecord(record, true);
      return;
    }
    const target = adjacentPage(state.page, state.pageCount, direction);
    if (!target) return;
    state.page = target.page;
    await loadCatalog({ selectEdge: target.edge });
  }

  function updateTrimPassUI() {
    const button = $("trimPass");
    const eligible = state.selected?.status === "trim-only";
    button.disabled = !eligible;
    button.textContent = state.selected?.trim_passed ? "撤销人工确认" : "确认无需再看";
    button.classList.toggle("is-revoke", Boolean(state.selected?.trim_passed));
  }

  async function toggleTrimPass() {
    if (state.selected?.status !== "trim-only") return;
    const previousID = state.selected.id;
    const desiredNext = adjacentRecord(state.items, previousID, 1);
    $("trimPass").disabled = true;
    try {
      const updated = await apiJSON(`/api/images/${previousID}/trim-pass`, {
        method: "POST",
        body: JSON.stringify({ base_hash: state.selected.hash, passed: !state.selected.trim_passed }),
      });
      state.selected = updated;
      showToast(updated.trim_passed ? "已标记无需再看" : "已撤销人工确认");
      await loadCatalog({ selectID: desiredNext?.id || previousID });
    } catch (error) {
      showToast(error.message, true);
      updateTrimPassUI();
    }
  }

  async function refreshHistory(record) {
    try {
      const history = await apiJSON(`/api/images/${record.id}/history`);
      if (state.selected?.id === record.id) $("undoCrop").disabled = !history.can_undo;
    } catch (_) {
      $("undoCrop").disabled = true;
    }
  }

  function showToast(message, isError = false) {
    const toast = $("toast");
    toast.textContent = message;
    toast.className = `toast is-visible${isError ? " is-error" : ""}`;
    clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(() => { toast.className = "toast"; }, 3200);
  }

  function bindEvents() {
    ["filterLow", "filterConfidenceKind", "filterStatus", "filterReason", "filterYear", "filterPaper", "filterManual"].forEach((id) => {
      $(id).addEventListener("change", () => { state.page = 1; loadCatalog(); });
    });
    let searchTimer;
    $("filterQuery").addEventListener("input", () => {
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => { state.page = 1; loadCatalog(); }, 180);
    });
    $("clearFilters").addEventListener("click", () => {
      $("filterLow").checked = false;
      $("filterQuery").value = "";
      $("filterConfidenceKind").value = "";
      $("filterStatus").value = "";
      $("filterReason").value = "";
      $("filterYear").value = "";
      $("filterPaper").value = "";
      $("filterManual").value = "";
      state.page = 1;
      loadCatalog();
    });
    $("previousPage").addEventListener("click", () => { if (state.page > 1) { state.page -= 1; loadCatalog(); } });
    $("nextPage").addEventListener("click", () => { if (state.page < state.pageCount) { state.page += 1; loadCatalog(); } });
    $("rescan").addEventListener("click", async () => {
      try {
        await apiJSON("/api/rescan", { method: "POST", body: "{}" });
        setScanStatus("scanning", "正在检测图片");
        scheduleCatalogPoll();
      } catch (error) { showToast(error.message, true); }
    });

    const canvas = $("cropCanvas");
    canvas.addEventListener("pointerdown", pointerDown);
    canvas.addEventListener("pointermove", pointerMove);
    canvas.addEventListener("pointerup", pointerUp);
    canvas.addEventListener("pointercancel", pointerUp);
    canvas.addEventListener("wheel", wheelZoom, { passive: false });
    $("fitImage").addEventListener("click", fitImageToCanvas);
    $("zoomIn").addEventListener("click", () => zoomFromCenter(1.2));
    $("zoomOut").addEventListener("click", () => zoomFromCenter(1 / 1.2));
    $("previousImage").addEventListener("click", () => navigateImage(-1));
    $("nextImage").addEventListener("click", () => navigateImage(1));
    $("resetCrop").addEventListener("click", resetBox);
    ["coordX1", "coordY1", "coordX2", "coordY2"].forEach((id) => $(id).addEventListener("change", updateBoxFromInputs));
    $("widthCM").addEventListener("input", updateCropUI);
    $("saveCrop").addEventListener("click", showSaveDialog);
    $("confirmSave").addEventListener("click", (event) => { event.preventDefault(); saveCrop(); });
    $("undoCrop").addEventListener("click", undoCrop);
    $("trimPass").addEventListener("click", toggleTrimPass);

    document.addEventListener("keydown", (event) => {
      if (event.code === "Space" && !isEditingTarget(event.target)) {
        state.spaceDown = true;
        event.preventDefault();
      }
      if (isEditingTarget(event.target)) return;
      const amount = event.shiftKey ? 10 : 1;
      const moves = { ArrowLeft: [-amount, 0], ArrowRight: [amount, 0], ArrowUp: [0, -amount], ArrowDown: [0, amount] };
      if (moves[event.key]) {
        nudgeBox(...moves[event.key]);
        event.preventDefault();
      } else if (event.key === "Enter") {
        showSaveDialog();
      } else if (event.key.toLowerCase() === "r") {
        resetBox();
      } else if (event.key.toLowerCase() === "z") {
        undoCrop();
      } else if (event.key === "Escape" && $("confirmDialog").open === false) {
        resetBox();
      }
    });
    document.addEventListener("keyup", (event) => { if (event.code === "Space") state.spaceDown = false; });
    new ResizeObserver(() => {
      if (state.image) fitImageToCanvas();
      else drawCanvas();
      drawPreview();
    }).observe($("canvasStage"));
  }

  function isEditingTarget(target) {
    return target instanceof HTMLInputElement || target instanceof HTMLSelectElement || target instanceof HTMLTextAreaElement;
  }

  function zoomFromCenter(factor) {
    if (!state.image) return;
    const { width, height } = canvasSize();
    const point = { x: width / 2, y: height / 2 };
    const anchor = screenToImage(point, state.view);
    state.view.scale = Math.max(0.02, Math.min(12, state.view.scale * factor));
    state.view.x = point.x - anchor.x * state.view.scale;
    state.view.y = point.y - anchor.y * state.view.scale;
    drawCanvas();
  }

  bindEvents();
  drawCanvas();
  connectProgress();
  loadCatalog();
}
