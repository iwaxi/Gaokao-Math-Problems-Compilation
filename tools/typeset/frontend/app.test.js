const test = require("node:test");
const assert = require("node:assert/strict");

const {
  AUTO_REFRESH_MS,
  escapeHTML,
  filterAndSortActive,
  formatDuration,
  paperLabel,
  shouldPoll,
} = require("./app.js");

test("auto refresh stays active while the dashboard is hidden", () => {
  assert.equal(AUTO_REFRESH_MS, 2_000);
  assert.equal(shouldPoll(true, "hidden"), true);
  assert.equal(shouldPoll(false, "visible"), false);
});

test("paperLabel keeps the year and readable paper name", () => {
  assert.equal(
    paperLabel("content/1977/jiangsu_nantong_city.tex"),
    "1977 · jiangsu nantong city",
  );
});

test("formatDuration handles missing, minute, and overdue ages", () => {
  assert.equal(formatDuration(null), "未知");
  assert.equal(formatDuration(65), "1 分 05 秒");
  assert.equal(formatDuration(3_661), "1 小时 01 分");
});

test("escapeHTML neutralizes strings rendered into table markup", () => {
  assert.equal(
    escapeHTML('<img src=x onerror="bad">&'),
    "&lt;img src=x onerror=&quot;bad&quot;&gt;&amp;",
  );
});

test("filterAndSortActive applies phase, query, and descending age", () => {
  const rows = [
    {
      threadId: "thread-new",
      contentPath: "content/1980/a.tex",
      year: 1980,
      phase: "initial",
      ageSeconds: 20,
      round: 1,
    },
    {
      threadId: "thread-review-old",
      contentPath: "content/1977/jiangsu.tex",
      year: 1977,
      phase: "fresh_review",
      ageSeconds: 300,
      round: 2,
    },
    {
      threadId: "thread-review-new",
      contentPath: "content/1978/jiangsu.tex",
      year: 1978,
      phase: "fresh_review",
      ageSeconds: 40,
      round: 3,
    },
  ];

  assert.deepEqual(
    filterAndSortActive(rows, {
      query: "jiangsu",
      phase: "fresh_review",
      sort: "age",
    }).map((row) => row.threadId),
    ["thread-review-old", "thread-review-new"],
  );
});

test("active row distinguishes accepted rounds from validation and operational retries", () => {
  const {
    formatRound,
  } = require("./app.js");

  assert.equal(
    formatRound({
      round: 4,
      attempt: 7,
      unacceptedRetries: 3,
      validationRetries: 1,
      operationalRetries: 2,
    }),
    "4（尝试 7，未验收 3：验收 1 / 协议·运行 2）",
  );
  assert.equal(
    formatRound({ round: 2, attempt: 2, unacceptedRetries: 0 }),
    "2",
  );
});
