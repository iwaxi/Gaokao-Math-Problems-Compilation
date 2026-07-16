const assert = require("node:assert/strict");
const test = require("node:test");

const {
  parseManifest,
  parseEvents,
  replayQueue,
  buildActiveRows,
  countProgress,
} = require("./app.js");

const manifestText = [
  "content_path\tsource_pdf\tstatus\tactive_agent_id",
  "content/2024/a.tex\told.pdf\tunprocessed\t-",
  "content/2024/b.tex\tb.pdf\tcompleted\t-",
  "content/2024/c.tex\tc.pdf\tunprocessed\t-",
].join("\n");

const eventsText = [
  "timestamp\tevent\tcontent_path\tagent_id\treason",
  "2026-07-15T00:00:00Z\tactivate\tcontent/2024/a.tex\told-agent\t",
  "2026-07-15T00:01:00Z\tretire\tcontent/2024/a.tex\tretiring\tduplicate",
  "2026-07-15T00:02:00Z\tactivate\tcontent/2024/a.tex\tignored-agent\t",
  "2026-07-15T00:03:00Z\trestore\tcontent/2024/a.tex\trestored-agent\trestored.pdf",
  "2026-07-15T00:04:00Z\tactivate\tcontent/2024/a.tex\tblocked-agent\t",
  "2026-07-15T00:05:00Z\tblock\tcontent/2024/a.tex\tblocked-agent\tinput missing",
  "2026-07-15T00:06:00Z\tactivate\tcontent/2024/c.tex\tfirst-agent\t",
  "2026-07-15T00:07:00Z\tactivate\tcontent/2024/c.tex\tsecond-agent\t",
].join("\n");

test("replays retire/restore/block and uses final manifest active state", () => {
  const replayed = replayQueue(parseManifest(manifestText), parseEvents(eventsText));

  assert.deepEqual(replayed.manifest, [
    {
      contentPath: "content/2024/b.tex",
      sourcePdf: "b.pdf",
      status: "completed",
      agentId: "",
    },
    {
      contentPath: "content/2024/c.tex",
      sourcePdf: "c.pdf",
      status: "processing",
      agentId: "second-agent",
    },
    {
      contentPath: "content/2024/a.tex",
      sourcePdf: "restored.pdf",
      status: "processing",
      agentId: "",
    },
  ]);

  const activeRows = buildActiveRows(replayed.manifest, replayed);
  assert.deepEqual(activeRows.map(({ agentId, contentPath }) => ({ agentId, contentPath })), [
    { agentId: "second-agent", contentPath: "content/2024/c.tex" },
  ]);
  assert.equal(replayed.activeById.size, 1);
  assert.deepEqual(countProgress(replayed.manifest, replayed), {
    completed: 1,
    processing: 2,
    unprocessed: 0,
    total: 3,
  });
});

test("does not show retired aliases from the event history as active", () => {
  const manifest = parseManifest([
    "content_path\tsource_pdf\tstatus\tactive_agent_id",
    "content/2005/beijing_liberal_autumn.tex\tbeijing.pdf\tprocessing\tcurrent-agent",
  ].join("\n"));
  const events = parseEvents([
    "timestamp\tevent\tcontent_path\tagent_id\treason",
    "2026-07-15T00:00:00Z\tactivate\tcontent/2005/beijing_liberal.tex\t85644\t",
    "2026-07-15T00:01:00Z\tretire\tcontent/2005/beijing_liberal.tex\t85644\tcanonicalized",
    "2026-07-15T00:02:00Z\tactivate\tcontent/2001/jing_hui_meng_science_spring.tex\t33940\t",
    "2026-07-15T00:03:00Z\tretire\tcontent/2001/jing_hui_meng_science_spring.tex\t33940\tcanonicalized",
    "2026-07-15T00:04:00Z\tactivate\tcontent/2005/beijing_liberal_autumn.tex\tcurrent-agent\t",
  ].join("\n"));

  const replayed = replayQueue(manifest, events);
  const activeRows = buildActiveRows(replayed.manifest, replayed);

  assert.deepEqual(activeRows.map(({ agentId, contentPath }) => ({ agentId, contentPath })), [
    {
      agentId: "current-agent",
      contentPath: "content/2005/beijing_liberal_autumn.tex",
    },
  ]);
});
