# 网上答案与解析补全 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为全库无 `answer`/`solution` 的试题补入网上可靠现成答案或获准原样转载的完整解析，并留下逐卷可审计来源。

**Architecture:** 一个测试驱动的 Go 工具生成只读缺口 worklist；既有 `queue.go` 继续作为唯一持久状态入口。Root 启动 `tools/typeset/solution_scheduler.py` 常驻机械进程，直接驱动 Codex app-server，批量创建、回收、复审和归档隔离内容线程；禁止另建调度线程，Root 不逐卷操作。

**Tech Stack:** Go、TeX/LaTeX、Codex `create_thread`/`wait_threads`、既有 typeset queue。

## Global Constraints

- 不独立推导，不根据答案补造解析。
- 完整解析只从用户提供、公版、开放许可或明确允许完整转载的材料原样移植；不删减步骤，只规范 LaTeX 排版。
- 许可不充分的普通第三方资料只补短答案。
- 正文不放 URL；逐卷来源写入 `provenance/solutions/<year>/<paper>.md`。
- 内容任务必须整卷全量审核，先读 `AGENTS.md`，再读 `docs/排版规则.md` 第二部，不读第一部。
- 内容任务使用 `gpt-5.6-luna`、`reasoning_effort=high`、同一项目 `environment={type:"local"}`。
- 最多 64 个内容线程并发；有修改必须全新线程复审，零修改复审才能 `pass`。
- 不手改 manifest/events；不提交 Git。

---

### Task 1: 缺口扫描器

**Files:**
- Create: `tools/typeset/solution_gap_test.go`
- Create: `tools/typeset/solution_gap.go`
- Modify: `.gitignore`

**Interfaces:**
- Consumes: 全库精排 worklist 的 `content_path`、`source_pdf` 列。
- Produces: `scanSolutionGapFile(path string, data []byte) solutionGapPaper`、`buildSolutionGapWorklist(contentRoot, precisionWorklist string) ([]solutionGapPaper, error)` 和四列 TSV。

- [ ] **Step 1: 写“answer 或 solution 均覆盖题目”的失败测试**

测试 fixture 含三个 `problem`：第一个跟 `answer`，第二个跟 `solution`，第三个两者皆无；断言只记录第三题。

- [ ] **Step 2: 运行测试确认 RED**

Run:

```bash
go test tools/typeset/solution_gap.go tools/typeset/solution_gap_test.go
```

Expected: FAIL，因为 `solution_gap.go` 尚不存在或接口未定义。

- [ ] **Step 3: 实现最小 token 扫描**

按出现顺序处理 `\begin{problem}`、`\begin{answer}`、`\answer{`、`\begin{solution}`、`\solution{`；遇到新 `problem` 或 EOF 时结算上一题。

- [ ] **Step 4: 写并验证注释、顺序和 TSV 测试**

新增 fixture 覆盖 `% \begin{answer}` 不计入、转义 `\%` 不截断、精排 worklist 旧到新顺序不变、输出精确为：

```text
content_path	source_pdf	gap_count	provenance_path
content/1977/a.tex	source/a.pdf	1	provenance/solutions/1977/a.md
```

- [ ] **Step 5: 运行 GREEN 与格式化**

Run:

```bash
gofmt -w tools/typeset/solution_gap.go tools/typeset/solution_gap_test.go
go test tools/typeset/solution_gap.go tools/typeset/solution_gap_test.go
```

Expected: PASS。

### Task 2: 来源记录契约

**Files:**
- Create: `provenance/solutions/README.md`

**Interfaces:**
- Consumes: 设计文档的版权边界。
- Produces: 每个内容任务都能复用的逐卷来源记录格式。

- [ ] **Step 1: 写固定模板**

模板必须含 `Paper`、`Sources`、`Blocked`，每条来源含 `url`、`title`、`accessed`、`source_kind`、`reuse_basis`、`coverage`。明确来源记录不得粘贴大段正文。

- [ ] **Step 2: 人工自审契约**

确认完整解析的 `reuse_basis` 只允许用户提供、公版、开放许可或明确转载许可；`official` 和 `reliable_third_party` 在无转载许可时只能支持短答案。

### Task 3: 生成清单并同步队列

**Files:**
- Create temporarily: `tmp/precision_scan_full.jsonl`
- Create temporarily: `tmp/precision_worklist_old_to_new.tsv`
- Create temporarily: `tmp/solution_gap_worklist_old_to_new.tsv`
- Modify only through tool: `tools/typeset/manifest.tsv`
- Append only through tool: `tools/typeset/events.tsv`

**Interfaces:**
- Consumes: Task 1 的 scanner 输出。
- Produces: 776 条全库 manifest，以及仅含缺口卷的旧到新候选清单。

- [ ] **Step 1: 重建全库清单**

Run:

```bash
go run tools/typeset/scan_tex_state.go -root content -max 500 -jsonl > tmp/precision_scan_full.jsonl
go run tools/build_precision_worklist.go \
  -content content -source source \
  -scan-jsonl tmp/precision_scan_full.jsonl \
  -out tmp/precision_worklist_old_to_new.tsv
```

- [ ] **Step 2: 同步遗漏 manifest 行**

Run:

```bash
go run tools/typeset/queue.go \
  -manifest tools/typeset/manifest.tsv \
  -events tools/typeset/events.tsv \
  -worklist tmp/precision_worklist_old_to_new.tsv \
  -sync-worklist -max-active 64 -stale-min 30
```

Expected: `added=1`，manifest 共 776 条数据。

- [ ] **Step 3: 生成缺口清单**

Run:

```bash
go run tools/typeset/solution_gap.go \
  -content content \
  -precision-worklist tmp/precision_worklist_old_to_new.tsv \
  -out tmp/solution_gap_worklist_old_to_new.tsv
```

Expected baseline: `papers=630 gaps=13533`。

- [ ] **Step 4: 机械批量 reopen**

同一 shell 批处理逐行读取缺口 worklist 的 `content_path`，对仍为 `completed` 的目标调用：

```bash
go run tools/typeset/queue.go \
  -events tools/typeset/events.tsv \
  -append-event reopen \
  -content-path "$content_path" \
  -agent-id root \
  -reason online_solution_backfill_2026-08-10
```

随后用 `queue.go` 应用 events；禁止直接编辑 TSV。

### Task 4: Root 常驻机械调度器

**Files:**
- Read: `AGENTS.md`
- Read: `docs/排版规则.md` 第一部
- Read: `docs/superpowers/specs/2026-08-10-online-solution-backfill-design.md`
- Read: `tmp/solution_gap_worklist_old_to_new.tsv`
- Create: `tools/typeset/solution_scheduler.py`
- Create: `tools/typeset/test_solution_scheduler.py`
- Modify only through tools: typeset manifest/events

**Interfaces:**
- Consumes: queue stdout、Codex app-server JSON-RPC、首词协议回报。
- Produces: 最多 64 个持续补池的隔离内容线程及审计事件。

- [ ] **Step 1: 测试先行实现机械候选与提示词生成**

失败测试覆盖：直接解析 queue stdout；从 events 派生 campaign `BLOCKED` 集合；原子生成 filtered worklist；按事件历史机械判定 `INITIAL`/`FRESH_REVIEW`；提示词只替换 `CONTENT_PATH`、`SOURCE_PDF`、`PROVENANCE_PATH`。

- [ ] **Step 2: 测试先行实现 Codex app-server 客户端**

失败测试覆盖 initialize、`thread/start`、`turn/start`、完整回报读取、`thread/archive`、通知分发、断线报错；正式客户端以 `codex app-server --stdio` 为子进程，不创建 Codex 调度线程。

- [ ] **Step 3: 内容线程使用固定整卷提示词**

提示词机械替换 `CONTENT_PATH`、`SOURCE_PDF`、`PROVENANCE_PATH`，要求整卷联网检索、原 PDF 对读、按第二部排版、隔离编译、清理 tmp、首词协议；不得注入局部题号清单。

- [ ] **Step 4: 测试先行实现事件驱动状态机**

失败测试覆盖：真实 `threadId` 返回后立即通过 `queue.go` 记 `activate`；`turn/start` 失败则 `complete` 并归档；完成回报经 `thread_report.go` 解析后记 `complete/pass/block/risk`；事件落盘和 manifest 应用成功后才归档；归档后立即重新读取 queue stdout 并补满 64。

- [ ] **Step 5: 实现 crash recovery 与 overdue 规则**

启动时以 manifest active IDs 为准，每组最多 8 个机械读取线程历史；已完成则走正常回收，30 分钟仅检查，45–60 分钟且连续无有效进展才记 `stale_timeout` 并归档重排。不得创建恢复状态文件。

- [ ] **Step 6: Root 启动并监控**

Root 在仓库根目录启动调度器 PTY并持续读取其结构化日志。循环到 queue 候选为空、active 为空，且所有本轮 `BLOCKED` 路径已在来源记录列明。不得把阻塞卷标为 `completed`。

### Task 5: 最终机械验收

**Files:**
- Read: 全库 `content/`
- Read: 全库 `provenance/solutions/`
- Create temporarily then delete: `tmp/full_verify*`
- Update requested artifacts only after successful build: `Compilation.pdf`、`Compilation-answer.pdf`

**Interfaces:**
- Consumes: 监督任务终态。
- Produces: 缺口/阻塞一致性、排版扫描和两份全书 PDF 验收结果。

- [ ] **Step 1: 重跑缺口扫描**

剩余 worklist 必须与本轮 events 派生的阻塞路径集合一致；已 `completed` 的卷不得仍有缺口。

- [ ] **Step 2: 运行 TeX 机械扫描**

Run:

```bash
go run tools/typeset/scan_tex_state.go -root content -max 500
```

- [ ] **Step 3: 编译两份全书**

Run:

```bash
latexmk -xelatex -interaction=nonstopmode -halt-on-error \
  -outdir=tmp/full_verify Compilation.tex
latexmk -xelatex -interaction=nonstopmode -halt-on-error \
  -outdir=tmp/full_verify_answer Compilation-answer.tex
```

- [ ] **Step 4: PDF 页级扫描并清理临时文件**

Run:

```bash
go run tools/typeset/scan_pdf_pages.go \
  -pdf tmp/full_verify/Compilation.pdf -min-body-lines 2
go run tools/typeset/scan_pdf_pages.go \
  -pdf tmp/full_verify_answer/Compilation-answer.pdf -min-body-lines 2
```

记录结论后删除本轮专用 wrapper、日志、中间文件、渲染页和临时目录。本任务不提交 Git。
