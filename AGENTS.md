# 仓库 Codex 准则

本文件是仓库入口守则，只保留执行边界。本仓库目标是数学题目存档，不是复刻高考卷原始版式。

- 正文排版细则见 [docs/排版规则.md](docs/排版规则.md)。
- 题图裁切细则见 [docs/裁图规则.md](docs/裁图规则.md)。
- 若本文件与 `docs/` 下规则文件冲突，以 `docs/` 为准。

## 角色边界（硬红线）

- **主线程（Root）只做调度**：生成清单、派发子代理、回收结果、派发复审、跑机械扫描和全书编译。**主线程不得亲手改 TeX 正文、不得亲手裁图、不得亲手做内容复核。**
- **子代理做全部内容工作**：复核试卷并当场修改不合规矩之处、裁切题图并验证完整性。子代理的任务范围必须是整份试卷或整卷题图的全量处理，不得缩小范围。
- 主线程不能照搬子代理结果而不复核调度层面的验收（机械扫描、编译）。

## 调度与队列

### 持久化文件

排版域和裁图域的工具和持久化文件按域分目录，全部在 `tools/` 下，**禁止手改任何 TSV**：

```
tools/
├── typeset/                      ← 排版域
│   ├── manifest.tsv              ← 唯一状态源（4 列）
│   ├── events.tsv                ← 追加审计日志
│   ├── queue.go                  ← 队列管理
│   ├── scan_tex_state.go         ← 机械扫描
│   └── ...（其他排版工具）
├── crop/                         ← 裁图域
│   ├── manifest.tsv              ← 唯一状态源（4 列）
│   ├── events.tsv                ← 追加审计日志
│   ├── queue.go                  ← 队列管理
│   ├── crop_grid.go              ← 网格预览与裁切
│   └── crop_tall_pages.ps1
├── build_precision_worklist.go   ← 共用：生成全库清单
├── precision_event.go            ← 共用：事件解析
└── ...（其他共用工具）
```

Manifest 格式（4 列，无 reason，极简）：

```
content_path	source_pdf	status	active_agent_id
```

事件格式（5 列，追加；reason 仅在事件中记录，不入 manifest）：

```
timestamp	event	content_path	agent_id	reason
```

### 队列工具用法

两个 `queue.go` 是主线程操作持久化文件的**唯一入口**。禁止手改 manifest，禁止手改 events。

#### 命令行

```bash
# 排版域（旧→新）
go run tools/typeset/queue.go \
  -manifest .codex/precision/typeset_manifest.tsv \
  -events  .codex/precision/typeset_events.tsv \
  -worklist tmp/precision_worklist_old_to_new.tsv \
  -max-active 32 \
  -stale-min 30

# 裁图域（新→旧）
go run tools/crop/queue.go \
  -manifest .codex/precision/crop_manifest.tsv \
  -events  .codex/precision/crop_events.tsv \
  -worklist tmp/precision_worklist_old_to_new.tsv \
  -max-active 32 \
  -stale-min 30
```

| 参数 | 必选 | 说明 |
|------|------|------|
| `-manifest` | 是 | manifest 文件路径（读写） |
| `-events` | 是 | events 文件路径（只读，读完不删） |
| `-worklist` | 是 | 全库清单 TSV（只读，`build_precision_worklist.go` 产出） |
| `-max-active` | 否 | 最大并发数，默认 32 |
| `-stale-min` | 否 | stale 超时分钟数，默认 30，0 禁用 |
| `-init` | 否 | 从 worklist 初始化 manifest（仅在 manifest 不存在时使用） |

#### 工具做了什么

每次运行按顺序执行三步：

1. **Apply events**：读取 events 文件，逐条应用到 manifest 的行上（不写回 events，events 只追加不删除）。
2. **选候选**：从 manifest 中选出 `status != 'completed' AND active_agent_id = '-'` 的行，按 worklist 顺序排序（排版 ASC、裁图 DESC），取前 `free_slots = max_active - active_count` 条。
3. **输出**：
   - stderr：`active_count=N free_slots=M candidates=K stale=N` 及逐条 stale 警告
   - stdout：候选试卷列表，每行 `content_path \t source_pdf`
   - 写入更新后的 manifest

#### 事件类型

主线程通过向 events 文件追加行来触发状态变更。每行 5 列（TSV）：

```
{timestamp}	{event}	{content_path}	{agent_id}	{reason}
```

| event | 何时写 | manifest 变化 | 说明 |
|-------|--------|--------------|------|
| `activate` | 派发子代理后 | `active_agent_id = agent_id`，`status = processing` | |
| `complete` | 子代理结束且**有改动** | `active_agent_id = -`，`status` 保持 `processing` | → inactive |
| `pass` | 子代理复审确认**无任何改动** | `status = completed`，`active_agent_id = -` | 终态，只能从 active 发出 |
| `block` | 试卷无法继续处理 | `active_agent_id = -`，`status` 保持 `processing` | reason 写阻塞原因 |
| `risk` | 有结构性风险但不阻塞 | 不改变 manifest（仅 reason 记入 events） | 用于标记需关注的试卷 |

#### 主线程调用流程

```
循环：
  1. go run tools/typeset/queue.go ... → 获得 candidates 列表 + free_slots
  2. 检查 stderr 的 stale 警告 → 对超时 agent 写 complete 事件 + close
  3. 对每个 candidate：
     a. 派生子代理
     b. 向 events 追加 activate 行
     c. manifest 中的 active_agent_id 变为该 agent UUID
  4. 等待子代理回报：
     a. 有改动 → 向 events 追加 complete 行 → 该行变 inactive
     b. 无改动（复审通过）→ 向 events 追加 pass 行 → 该行变 completed
     c. 超时无回报 → 向 events 追加 complete 行（reason=stale_timeout）
  5. 回到步骤 1
```

> **注意**：events 文件只追加不删除。manifest 由工具在步骤 1 中根据 events 自动更新。主线程只需要向 events 追加行，不需要操作 manifest。

### 清单推进

- 精排按旧到新清单推进。先运行 `go run tools/build_precision_worklist.go` 生成清单，再按年份从旧到新逐份派发。
- 裁图按新到旧清单推进。
- 不得按扫描命中数或人工方便程度跳排，除非用户临时点名插队。

### 子代理并发

- 并发上限按 32 个 open agent threads 执行。
- 巡检发现活跃数少于 32 且仍有可安全并行任务时，立即回收 completed/stale agent 并补派。
- 只有平台返回线程上限、spawn 失败或无可安全任务时，才允许少于 32。

### 精排/裁图循环

每份试卷进入"全新子代理循环"：

```
开新子代理 → 审核并修改 → 回收关闭 → 开全新子代理复审 → 直到某个复审确认通过
```

- 子代理汇报最终结果后，主线程必须立刻关闭回收；不得等同批。
- 单轮超过 30 分钟视为 overdue，主线程必须单独检查；超过 45-60 分钟无进展则关闭并重新入队。

### Manifest 状态机

每份试卷在 manifest 中的核心状态只有三值，单调推进，永不回退：

```
unprocessed → processing → completed
```

`processing` 通过 `active_agent_id` 列细分为两种子状态：

| status | active_agent_id | 含义 | 从何而来 |
|--------|----------------|------|----------|
| `unprocessed` | `-` | 从未派发 | 初始状态 |
| `processing` | 非 `-`（agent UUID） | **active**：子代理正在处理 | `activate`（从 unprocessed 或 inactive） |
| `processing` | `-` | **inactive**：子代理已结束且有改动，等待重新派发复审 | `complete`（从 active，子代理做了改动） |
| `completed` | `-` | 终态，不得再动 | `pass`（**只能从 active**，子代理复审确认无任何改动） |

状态转换规则（关键：`completed` 只能从 `active` 直达）：

```
unprocessed ──activate→ processing (active)
                              │
              子代理完成      │   子代理复审通过
              且有改动        │   且无任何改动
                              ↓              ↓
                       processing        completed
                       (inactive)         (终态)
                           │
                     activate│（重新派发复审）
                           ↓
                    processing (active)
                           │
                           │  block/risk
                           ↓
                    processing (inactive)
                    （阻塞/风险记入 events）
```

- `pass` 只能在子代理 active 期间发出：子代理回报"复审通过，无需任何修改" → `completed`。
- 子代理做了任何修改 → 必须先 `complete` 退到 `inactive`，再由主线程 `activate` 新子代理复审。
- `blocked`/`risk` 不改变 `status`——仅在 events 中记录，manifest 退到 `inactive`。

### 选卷逻辑

运行队列工具时，按以下规则选出下一批候选试卷：

```
从 manifest 中选出 status != 'completed' 且 active_agent_id = '-' 的行，
按 year 排序（排版 ASC 旧→新，裁图 DESC 新→旧），
取前 free_slots 条。
```

```bash
# 排版域
go run tools/typeset/queue.go -max-active 32 -stale-min 30

# 裁图域
go run tools/crop/queue.go -max-active 32 -stale-min 30
```

工具输出：
- stderr：`active_count=N free_slots=M candidates=K` 及 stale 警告
- stdout：候选试卷列表（每行 `content_path \t source_pdf`）
- 更新 manifest 文件（apply 未处理的 events）

### 禁止手改持久化文件

所有 manifest 和 events 文件只能通过对应域的 `queue.go` 写入。主线程通过向 events 文件追加事件行来触发状态变更，不得直接编辑 manifest TSV。手改极易破坏 TSV 格式导致机械工具解析失败。

## 子代理规范

### 模型与参数

- 排版审核、精排、对读、题图核查和裁图子代理使用 `mimo-v2.5`、`reasoning_effort=high`。

### 规则读取

- 排版子代理派发时：提示词必须要求先读 `AGENTS.md`，再读 `docs/排版规则.md` 第二部，不要读第一部。
- 裁图子代理派发时：提示词必须要求先读 `docs/裁图规则.md` 第二部，不要读第一部。
- 子代理回报中必须说明已按规则完成整卷全量自查；不得列局部核查清单。

### 任务范围

- 子代理只能接受"整份试卷/整文件全量审核"或"整卷全部题图裁切"任务。
- 不得指定只核某题、某答案、某公式、某处改动。
- 不得在提示词或回报中列局部核查对象、规则号清单或任何缩小任务范围的说法。

### 编译限制

- 子代理不得编译 `Compilation.tex`；验证只能用隔离 wrapper 编译单卷。
- 子代理和主线程的临时验证文件必须写入 `tmp/` 下；`latexmk`、`xelatex`、`pdftoppm`、`mutool draw` 等命令的输出目录必须指向 `tmp/` 下路径。
- 全书 PDF 编译只由主线程在仓库根目录按需执行。

### 裁图工具

- 网格预览和临时裁切图写入 `tmp/crop_grid/`。
- 最终题图只写入 `img/<年份>/<试卷代号>/`。
- 不得从带网格预览图裁最终成稿。

## 正文来源

- 题目、答案、解析和图形含义的定稿必须直接基于原始 PDF、页面截图或题图的模型多模态读取。
- 只有题干、答案、解析和图形含义等内容真值必须忠实原 PDF；题号、拆题方式、题型分区、环境结构和排版格式必须按仓库规则统一处理，不照搬原 PDF。
- 不得把外挂 OCR、远程解析 API、`mineru`、`marker`、`docling`、`ocr` 等服务产物作为正文来源。
- 本机工具如 `pdfinfo`、`pdftotext`、`mutool` 只可用于页数、尺寸、粗略摸底或切页辅助。

## 提交与工作目录

- 工作目录必须是本项目根目录 `/home/lenovo/Project/Notes/Gaokao Math Problems Compilation`。
- 提交必须是全库提交：清理根目录临时垃圾 → `git status --short` → 一次性暂存并提交全部应入仓改动。
- 禁止最小提交、选择性提交或遗漏相关工作树改动。

## 快速红线

- 正文来源、题型分区、宏用法、评分说明、数学公式、图片引用和编译检查 → 按 `docs/排版规则.md` 第二部执行。
- 题图裁切、网格预览、坐标框、验证完整性 → 按 `docs/裁图规则.md` 第二部执行。
- 调度、派发、回收、复审、机械扫描、全书编译 → 按 `docs/排版规则.md` 第一部执行。
- 题目、答案、解析的数学内容必须忠实原 PDF；不得省略、简写、留占位或擅自改写答案表述。
- 原卷页眉页码、分页行断、评分和考试组织说明不作为复刻目标。
- 连续推导的每一步都很短时，禁止用 `align`、`align*` 或 `aligned` 逐行排列；应合成一行行间公式，或在确实过宽时每行合并两三步。只有每步本身确实很长时才保留多行对齐。
