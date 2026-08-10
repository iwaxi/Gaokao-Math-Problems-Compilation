const test = require("node:test");
const assert = require("node:assert/strict");

const {
  clampBox,
  adjacentRecord,
  adjacentPage,
  boxFromTrim,
  moveBox,
  nextLowConfidence,
  normalizeBox,
  progressPercent,
  progressLabels,
  recordTagType,
  recordStatusLabel,
  screenToImage,
  statusLabel,
} = require("./app.js");

test("screenToImage respects canvas scale and image offset", () => {
  assert.deepEqual(
    screenToImage({ x: 210, y: 120 }, { x: 10, y: 20, scale: 2 }),
    { x: 100, y: 50 },
  );
});

test("normalizeBox turns a reverse drag into a half-open integer box", () => {
  assert.deepEqual(
    normalizeBox({ x1: 80.8, y1: 60.2, x2: 10.1, y2: 20.9 }),
    { x1: 10, y1: 20, x2: 81, y2: 61 },
  );
});

test("clampBox keeps every edge inside the original image", () => {
  assert.deepEqual(
    clampBox({ x1: -4, y1: 2, x2: 105, y2: 90 }, 100, 70),
    { x1: 0, y1: 2, x2: 100, y2: 70 },
  );
});

test("moveBox preserves size while clamping one and ten pixel moves", () => {
  const box = { x1: 2, y1: 3, x2: 12, y2: 13 };
  assert.deepEqual(moveBox(box, 1, 0, 20, 20), { x1: 3, y1: 3, x2: 13, y2: 13 });
  assert.deepEqual(moveBox(box, -10, 10, 20, 20), { x1: 0, y1: 10, x2: 10, y2: 20 });
});

test("nextLowConfidence advances after current and wraps", () => {
  const items = [
    { id: "mapped", status: "mapped" },
    { id: "trim-only", status: "trim-only", trim: "2bp 0bp 0bp 0bp" },
    { id: "low-a", status: "skipped", reason: "low_detector_confidence" },
    { id: "passed-background", status: "skipped", reason: "nonuniform_or_photographic_background" },
    { id: "low-b", status: "skipped", reason: "decode_error" },
  ];
  assert.equal(nextLowConfidence(items, "low-a").id, "low-b");
  assert.equal(nextLowConfidence(items, "low-b").id, "low-a");
});

test("progressPercent clamps incomplete and finished batches", () => {
  assert.equal(progressPercent(1, 4), 25);
  assert.equal(progressPercent(7, 4), 100);
  assert.equal(progressPercent(0, 0), 0);
});

test("progressLabels names the active scale review campaign", () => {
  assert.deepEqual(progressLabels("scale-review"), {
    overline: "LUNA SCALE REVIEW · LIVE",
    title: "字号待定点修进度",
  });
});

test("adjacentRecord stops at page boundaries", () => {
  const items = [{ id: "a" }, { id: "b" }, { id: "c" }];
  assert.equal(adjacentRecord(items, "b", 1).id, "c");
  assert.equal(adjacentRecord(items, "a", -1), null);
  assert.equal(adjacentRecord(items, "c", 1), null);
});

test("adjacentPage crosses pages and wraps only at the global boundary", () => {
  assert.deepEqual(adjacentPage(1, 3, 1), { page: 2, edge: "first" });
  assert.deepEqual(adjacentPage(2, 3, -1), { page: 1, edge: "last" });
  assert.deepEqual(adjacentPage(3, 3, 1), { page: 1, edge: "first" });
  assert.deepEqual(adjacentPage(1, 3, -1), { page: 3, edge: "last" });
});

test("statusLabel exposes detector states in Chinese", () => {
  assert.equal(statusLabel("mapped"), "可靠映射");
  assert.equal(statusLabel("trim-only"), "仅裁边");
  assert.equal(statusLabel("skipped"), "待人工");
});

test("recordStatusLabel distinguishes policy skips from real manual work", () => {
  assert.equal(recordStatusLabel({ status: "pending", reason: "awaiting_detection" }), "等待检测");
  assert.equal(recordStatusLabel({ status: "skipped", reason: "choice_size_rule" }), "规则跳过");
  assert.equal(recordStatusLabel({ status: "skipped", reason: "manual_crop_options" }), "已有裁边参数");
  assert.equal(recordStatusLabel({ status: "skipped", reason: "nonuniform_or_photographic_background" }), "直接通过");
  assert.equal(recordStatusLabel({ status: "trim-only", trim: "2bp 0bp 0bp 0bp" }), "裁边已通过（字号待定）");
  assert.equal(recordStatusLabel({ status: "trim-only", trim: "0bp 0bp 0bp 0bp" }), "裁边已通过（字号待定）");
});

test("recordTagType renders directly passed trim-only records as okay", () => {
  assert.equal(recordTagType({ status: "trim-only" }), "ok");
  assert.equal(recordTagType({ status: "skipped", reason: "low_detector_confidence" }), "risk");
  assert.equal(recordTagType({ status: "skipped", reason: "nonuniform_or_photographic_background" }), "ok");
  assert.equal(recordTagType({ status: "skipped", reason: "choice_size_rule" }), "manual");
});

test("boxFromTrim converts TeX bp order into a pixel crop box", () => {
  assert.deepEqual(
    boxFromTrim({ trim: "32bp 84bp 74bp 28bp", density_x: 72, density_y: 72 }, 610, 620),
    { x1: 32, y1: 28, x2: 536, y2: 536 },
  );
  assert.equal(boxFromTrim({ trim: "0bp 0bp 0bp 0bp", density_x: 72, density_y: 72 }, 610, 620), null);
});
