# 仓库 Codex 准则

本文件是仓库入口守则，只保留执行边界。本仓库目标是数学题目存档，不是复刻高考卷原始版式。

- 正文排版细则见 [docs/排版规则.md](docs/排版规则.md)。
- 题图裁切细则见 [docs/裁图规则.md](docs/裁图规则.md)。
- 若本文件与 `docs/` 下规则文件冲突，以 `docs/` 为准。

## 角色边界（硬红线）

- **主线程（Root）只做调度**：生成清单、机械批量派发上下文隔离的工作线程、回收结果、派发复审、跑机械扫描和全书编译。**主线程不得亲手改 TeX 正文、不得亲手裁图、不得亲手做内容复核。**
- **工作线程做全部内容工作**：复核试卷并当场修改不合规矩之处、裁切题图并验证完整性。工作线程的任务范围必须是整份试卷或整卷题图的全量处理，不得缩小范围。
- 主线程不能照搬工作线程结果而不复核调度层面的验收（机械扫描、编译）。

## 调度与队列

### 持久化文件

排版域和裁图域的工具和持久化文件按域分目录，全部在 `tools/` 下，**禁止手改任何 TSV**：

`.codex/precision/` 下同名或旧版 TSV 仅是历史快照，不参与当前队列；不得把它们作为状态源。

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
├── precision_event.go            ← 旧精排队列兼容事件工具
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

`agent_id` 和 `active_agent_id` 是历史字段名，实际必须记录 `create_thread` 返回的原始 `threadId`。不得记录标题、`clientThreadId`、自拟名称或其他派生值；不得自行猜测、复用或改写标识。需协调或归档时，同时在主线程内保存平台返回的 `hostId`，但 `hostId` 不写入 TSV。

### 上下文隔离工作线程（硬红线）

- 内容工作只允许通过 Codex `create_thread` 创建新的独立任务线程；禁止使用 `spawn_agent`、`followup_task`、`send_message` 等 subagent 接口。
- 禁止用 `fork_thread` 派发内容工作，因为 fork 会继承已完成历史，不能满足上下文隔离要求。
- `create_thread` 必须使用本项目和 `environment={type:"local"}`，直接在仓库根目录工作；提示词必须自包含，写明目标、整卷范围、可改/不可改文件、规则读取、输出和验证要求。
- 主线程使用 `wait_threads`、`read_thread` 和 `send_message_to_thread` 协调工作线程。工作线程报告已吸收且对应队列事件成功落盘后，必须立即调用 `set_thread_archived(archived=true)` 回收；归档是可恢复回收，不删除历史。
- 未取得可用 `threadId` 的创建结果不得写 `activate`。返回 `clientThreadId` 表示仍在准备，必须等待取得真实 `threadId` 后再登记。

### 机械批量派发（硬红线）

- 禁止主线程逐卷手工调用 `create_thread`。候选读取、提示词生成、批量 `create_thread` 和逐条 `activate` 登记必须由同一次机械批处理完成。
- 机械批处理必须直接解析对应 `queue.go` 的 stdout 候选行，按固定模板为每卷生成自包含提示词，并在同一批处理中并发调用 `create_thread`；不得复制粘贴候选或手写路径、来源 PDF、线程标题和登记事件。
- 每个成功返回真实 `threadId` 的线程，机械批处理必须立即通过对应域 `queue.go -append-event activate` 登记；创建失败或仅返回 `clientThreadId` 的项不得登记，留在候选队列等待下一轮。
- 机械调度器必须常驻监控 active 队列；初始补池和多空位补派可并发创建，但创建过程不得阻塞回报监听。任一线程回报后立即处理，不得等待同批其他线程结束。
- 回收必须由同一机械调度器事件驱动执行：`wait_threads` 任一回报即唤醒，立即调用 `go run tools/crop/thread_report.go` 解析报告首词，按结论调用 `queue.go` 追加 `complete/pass/block/risk`，确认事件落盘后立即归档该线程，并立即按 `queue.go` stdout 机械补派空位。禁止 Root 逐条手工判断、逐条派发、逐条改状态，禁止批量攒回报后再统一回收。
- 裁图线程最终回报的第一个非空白词必须且只能是以下大写协议词之一；首词前禁止标题、列表符、Markdown 围栏或其他文字：
  - `PASS`：仅限全新复审线程，整卷无任何修改且全部验收通过；解析为 `pass`。
  - `CHANGED`：本轮改过任一文件；解析为 `complete`，必须再开全新复审。
  - `CHECKED`：首轮全量检查但无需修改；解析为 `complete`，必须再开全新复审。
  - `BLOCKED`：缺页、缺源或其他无法继续的硬阻塞；解析为 `block`。
  - `RISK`：存在不能终审通过的残留风险；机械回收器先记 `risk`，再记 `complete`。
- 机械回收器解析失败时不得猜测结论：写 `complete`（reason=`report_protocol_error`），归档该线程并重新入队。

### 事件驱动补派（硬红线）

- 批处理启动后，机械监督器按 `wait_threads` 每组最多 8 个目标等待；任一线程回报即唤醒，不等待同批全部结束。
- 每次唤醒必须由同一次机械批处理完成：读取完整回报 → 协议解析 → 追加事件 → 应用 events 更新 manifest → 归档已吸收线程 → 重新运行对应 `queue.go` → 按全部空闲槽位立即补派下一批。
- 只要仍有候选或 active 线程，Root 不得改为手工逐条循环，不得因同批尚有慢线程而空置已释放槽位。
- 实时进度展示只读 `manifest.tsv`、`events.tsv` 和本批机械生成的候选 worklist；不得另建可变状态源，不得让前端反写队列状态。

### 队列工具用法

两个 `queue.go` 是主线程操作持久化文件的**唯一入口**。禁止手改 manifest，禁止手改 events。

#### 命令行

```bash
# 排版域（旧→新）
go run tools/typeset/queue.go \
  -manifest tools/typeset/manifest.tsv \
  -events  tools/typeset/events.tsv \
  -worklist tmp/precision_worklist_old_to_new.tsv \
  -max-active 64 \
  -stale-min 30

# 裁图域（新→旧）
go run tools/crop/queue.go \
  -manifest tools/crop/manifest.tsv \
  -events  tools/crop/events.tsv \
  -worklist tmp/precision_worklist_old_to_new.tsv \
  -max-active 64 \
  -stale-min 30
```

| 参数 | 必选 | 说明 |
|------|------|------|
| `-manifest` | 是 | manifest 文件路径（读写） |
| `-events` | 是 | events 文件路径（只追加，不覆盖、不删除） |
| `-worklist` | 日常运行和初始化必选 | 全库清单 TSV（只读，`build_precision_worklist.go` 产出） |
| `-max-active` | 否 | 最大并发数，默认 64 |
| `-stale-min` | 否 | stale 超时分钟数，默认 30，0 禁用 |
| `-init` | 否 | 从 worklist 初始化一对新 manifest/events；任一文件已存在都会拒绝，禁止丢下旧 events 单独重建 manifest |
| `-sync-worklist` | 否 | 读取既有 manifest，仅追加 worklist 中缺失行（`unprocessed`/`-`），不删除、覆盖或重置现有状态 |
| `-sort` | 否 | 排版默认 `asc`，裁图默认 `desc` |
| `-append-event` | 否 | 通过 queue.go 追加 `activate/complete/pass/block/risk/reopen/retire/restore/reassign` 事件 |

#### 工具做了什么

每次运行按顺序执行三步：

1. **Apply events**：读取 events 文件，逐条应用到 manifest 的行上（不写回 events，events 只追加不删除）。
2. **选候选**：从 manifest 中选出全部 `status != 'completed' AND active_agent_id = '-'` 的行，先按 worklist 顺序排序（排版 ASC、裁图 DESC），再取前 `free_slots = max_active - active_count` 条。
3. **输出**：
   - stderr：`active_count=N free_slots=M candidates=K stale=N` 及逐条 `queue_warning` stale 警告
   - stdout：候选试卷列表，每行 `content_path \t source_pdf`
   - 写入更新后的 manifest

#### 事件类型

主线程通过对应域 `queue.go -append-event` 追加事件；禁止直接编辑 events。落盘格式仍为 5 列 TSV：

```
{timestamp}	{event}	{content_path}	{agent_id}	{reason}
```

| event | 何时写 | manifest 变化 | 说明 |
|-------|--------|--------------|------|
| `activate` | 机械批量创建工作线程后 | `active_agent_id = agent_id`，`status = processing` | `agent_id` 为真实 `threadId` |
| `complete` | 工作线程结束但不能终审 `pass`（首轮、做过改动、回报不完整或超时） | `active_agent_id = -`，`status` 保持 `processing` | → inactive |
| `pass` | 工作线程复审确认**无任何改动** | `status = completed`，`active_agent_id = -` | 终态，只能从 active 发出 |
| `block` | 试卷无法继续处理 | `active_agent_id = -`，`status` 保持 `processing` | reason 写阻塞原因 |
| `risk` | 有结构性风险但不阻塞 | 不改变 manifest（仅 reason 记入 events） | 用于标记需关注的试卷 |
| `reopen` | 新的全库硬规范使旧 `completed` 验收失效 | `status = processing`，`active_agent_id = -` | reason 必填；只由主线程机械批量发出，随后重新走首轮与全新复审 |
| `retire` | 清理重复或废弃条目 | 从 manifest 移除对应行；后续同路径事件不得复活 | reason 必填，事件永久保留 |
| `restore` | 纠正错误的 `retire` | 解除同路径 retire tombstone；以 `status=unprocessed`、`active_agent_id=-`、`source_pdf=reason` 恢复或创建 manifest 行，后续事件正常生效 | 仅用于纠错；reason 必须是新的 source_pdf，事件永久保留 |
| `reassign` | 更正来源 PDF 路径 | 将 `source_pdf` 改为 reason；保留 status 与 active_agent_id | reason 必填；retire 后无效 |

#### 主线程调用流程

```
循环：
  1. go run tools/typeset/queue.go ... → 获得 candidates 列表 + free_slots
  2. 检查 stderr 的 stale 警告 → 对超时 thread 写 complete 事件 + archive
  3. 启动同一机械调度器内的两个并行循环，Root 不参与逐项操作：
     a. 补池循环直接解析 queue.go stdout、生成提示词、并发 create_thread，并逐个登记真实 threadId
     b. 回报循环用 wait_threads 常驻监听 active 线程；任一回报即立即解析并落盘 complete/pass/block/risk
     c. 每个回报事件成功落盘后立即归档该线程，并唤醒补池循环补派空位
     d. 首轮结束、做过改动或不能终审 → complete；全新复审零修改通过 → pass
     e. 超时无回报 → complete（reason=stale_timeout）并归档
  4. 两个循环持续到候选、active 和待归档线程同时为空
```

> **注意**：events 文件只追加不删除。manifest 由工具根据 events 更新。主线程只调用 `queue.go`，不直接编辑两个 TSV。

### 清单推进

- 精排按旧到新清单推进。先运行 `go run tools/build_precision_worklist.go` 生成清单，再按年份从旧到新逐份派发。
- 裁图按新到旧清单推进。
- 不得按扫描命中数或人工方便程度跳排，除非用户临时点名插队。

### 工作线程并发

- 并发上限按 64 个未归档工作线程执行。
- 巡检发现活跃数少于 64 且仍有可安全并行任务时，立即机械回收 completed/stale thread 并批量补派。
- 只有平台返回线程上限、`create_thread` 失败或无可安全任务时，才允许少于 64。

### 精排/裁图循环

每份试卷进入"全新工作线程循环"：

```
机械创建全新隔离线程 → 审核并修改 → 落盘事件并归档 → 机械创建全新隔离线程复审 → 直到某个复审确认通过
```

- 工作线程汇报最终结果后，主线程必须在机械回收批处理中立即落盘事件并归档；不得遗留到下一派发批次。
- 单轮超过 30 分钟视为 overdue，主线程必须单独检查；超过 45-60 分钟无进展则写 `complete`、归档并重新入队。

### Manifest 状态机

每份试卷在同一套验收规范下，manifest 核心状态只有三值并单调推进；只有新的全库硬规范使旧验收证据失效时，主线程才可用带 reason 的 `reopen` 重新进入审核：

```
unprocessed → processing → completed
```

`processing` 通过 `active_agent_id` 列细分为两种子状态：

| status | active_agent_id | 含义 | 从何而来 |
|--------|----------------|------|----------|
| `unprocessed` | `-` | 从未派发 | 初始状态 |
| `processing` | 非 `-`（thread ID） | **active**：工作线程正在处理 | `activate`（从 unprocessed 或 inactive） |
| `processing` | `-` | **inactive**：首轮已结束、做过改动或尚不能终审，等待全新隔离线程复审 | `complete`（从 active） |
| `completed` | `-` | 当前规范下的终态 | `pass`（**只能从 active**，工作线程复审确认无任何改动）；新规范可由 `reopen` 转为 inactive |

状态转换规则（关键：`completed` 只能从 `active` 直达）：

```
unprocessed ──activate→ processing (active)
                              │
              首轮完成/有改动 │   全新隔离线程复审通过
              /不能终审       │   且无任何改动
                              ↓              ↓
                       processing        completed
                       (inactive)         (终态)
                           │
                     activate│（重新派发复审）
                           ↓
                    processing (active)
                           │
                           │  block
                           ↓
                    processing (inactive)
                    （block 记入 events；risk 不触发转移）
```

- `pass` 只能在工作线程 active 期间发出：工作线程回报"复审通过，无需任何修改" → `completed`。
- 首轮结束、工作线程做了任何修改或当前不能终审 → 必须先 `complete` 退到 `inactive`，再由主线程机械批量 `activate` 全新隔离线程复审。
- `reopen` 只用于新的全库硬规范使旧 `completed` 验收失效；必须机械批量发出并写明 reason，不能代替普通复审循环。
- `block` 不改变 `status`，但清空 active_agent_id 使任务退到 inactive；`risk` 仅追加审计原因，不改变 manifest；`retire` 移除条目且后续事件不复活；`restore` 仅用于纠正错误 `retire`，按 reason 新 source_pdf 恢复或创建 unprocessed 行；`reassign` 仅更新来源 PDF，retire 后无效。

### 选卷逻辑

运行队列工具时，按以下规则选出下一批候选试卷：

```
从 manifest 中选出 status != 'completed' 且 active_agent_id = '-' 的行，
按 year 排序（排版 ASC 旧→新，裁图 DESC 新→旧），
取前 free_slots 条。
```

```bash
# 排版域
go run tools/typeset/queue.go -worklist tmp/precision_worklist_old_to_new.tsv -max-active 64 -stale-min 30

# 裁图域
go run tools/crop/queue.go -worklist tmp/precision_worklist_old_to_new.tsv -max-active 64 -stale-min 30
```

工具输出：
- stderr：`active_count=N free_slots=M candidates=K stale=S` 及 `queue_warning` stale 警告；超时年龄取该任务最近一次 `activate` 事件时间
- stdout：候选试卷列表（每行 `content_path \t source_pdf`）
- 更新 manifest 文件（apply 未处理的 events）

### 禁止手改持久化文件

所有 manifest 和 events 文件只能通过对应域的 `queue.go` 写入。主线程使用 `-append-event` 触发状态变更，不得直接编辑任何 TSV。手改极易破坏 TSV 格式导致机械工具解析失败。

## 工作线程规范

### 模型与参数

- 主线程（Root）必须使用 `gpt-5.6-sol`、`reasoning_effort=high`。
- 排版审核、精排、对读、题图核查和裁图工作线程必须使用 `gpt-5.6-luna`、`reasoning_effort=high`。

### 规则读取

- 排版工作线程派发时：提示词必须要求先读 `AGENTS.md`，再读 `docs/排版规则.md` 第二部，不要读第一部。
- 裁图工作线程派发时：提示词必须要求先读 `docs/裁图规则.md` 第二部，不要读第一部。
- 工作线程回报中必须说明已按规则完成整卷全量自查；不得列局部核查清单。

### 任务范围

- 工作线程只能接受"整份试卷/整文件全量审核"或"整卷全部题图裁切"任务。
- 不得指定只核某题、某答案、某公式、某处改动。
- 不得在提示词或回报中列局部核查对象、规则号清单或任何缩小任务范围的说法。

#### 用户点修例外（优先于整卷范围）

- 用户明确要求“点修”“只修命中项”或“不要扩大重审范围”时，机械工具必须生成精确目标路径清单；工作线程只允许修改和验证清单内文件，不得检查或改动同卷其他题图、TeX 正文或其他试卷。
- 低置信度批处理按试卷聚合目标图片以避免同文件并发冲突，但聚合不等于整卷复审；提示词必须逐路径注入机械生成的 `target_images`，禁止 Root 手抄路径。
- 点修后的全新复审仍为强制步骤，但复审范围只限同一 `target_images`；`PASS` 表示这些目标路径无需修改并通过，不代表整卷题图通过。

### 编译限制

- 工作线程不得编译 `Compilation.tex`；验证只能用隔离 wrapper 编译单卷。
- 工作线程和主线程的临时验证文件必须写入 `tmp/` 下；`latexmk`、`xelatex`、`pdftoppm`、`mutool draw` 等命令的输出目录必须指向 `tmp/` 下路径。
- 临时验证结束且结论已记录后，必须立即删除本次 wrapper、日志、中间文件、临时 PDF、渲染页、比对图及其专用临时目录；不得以“后续可能复用”为由在 `tmp/` 中积压。只有仓库明确指定的长期基准资产可以保留。
- 全书 PDF 编译只由主线程在仓库根目录按需执行。

### 裁图工具

- 网格预览和临时裁切图写入 `tmp/crop_grid/`。
- 最终题图只写入 `img/<年份>/<试卷代号>/`。
- **性能硬禁令：禁止运行 ImageMagick `compare -subimage-search` 或 `magick compare -subimage-search`。** 该模式会造成严重性能消耗；不得通过任何包装脚本或间接调用绕过禁令。需要比对时，改用明确坐标复现裁切、尺寸/content bbox、普通同尺寸像素比较、连通域或视觉核对。
- 裁切过程必须先借助网格预览定位，再从无网格原图按明确坐标裁切最终图；回报不得列出原图像素坐标（坐标仅作内部裁切记录）。
- 不得从带网格预览图裁最终成稿。

## 正文来源

- 题目、答案、解析和图形含义的定稿必须直接基于原始 PDF、页面截图或题图的模型多模态读取。
- 只有题干、答案、解析和图形含义等内容真值必须忠实原 PDF；题号、拆题方式、题型分区、环境结构和排版格式必须按仓库规则统一处理，不照搬原 PDF。
- 不得把外挂 OCR、远程解析 API、`mineru`、`marker`、`docling`、`ocr` 等服务产物作为正文来源。
- 本机工具如 `pdfinfo`、`pdftotext`、`mutool` 只可用于页数、尺寸、粗略摸底或切页辅助。
- 网上答案补全进入第 4 个及以后内容轮次时，如拟反转现有且已登记来源的短答案，或再次改动已经被前序复审改过的数字、区间、公式、表格数据等内容真值，不得仅凭同一来源图片的再次视觉读取直接覆盖；必须取得至少两个相互独立且结论一致的可靠来源，其中至少一个为原 PDF 清晰页面、官方答案、评分标准或权威程度明确更高的精确同题来源。短答案证据不足或来源无法消歧时，删除该答案并逐题登记来源冲突；其他内容真值证据不足时保持现稿并回报风险，禁止在两个值或两个文件状态之间反复覆盖。机械调度器一旦检测到授权文件哈希回到此前出现过的状态，下一轮提示词必须注入文件状态回环闸门。

### 用户授权的独立详细解答例外

- 对机械 campaign `direct_solution_backfill_2026-08-12:`，用户明确授权：网上无可靠现成答案或无完整解析转载许可时，内容工作线程可依据原 PDF/现稿题干独立推导并直接撰写完整 `solution`。本节仅覆盖该 campaign，并优先于上文“不得独立推导”和来源许可阻塞规则。
- 该 campaign 的内容工作线程和全新复审线程必须使用 `gpt-5.6-luna`、`reasoning_effort=xhigh`；仍由机械调度器通过 `create_thread` 创建上下文隔离任务，Root 不得直接改 TeX。
- 每道目标题都必须写出完整、尽量详细的推导和运算过程；不得只给最终答案，不得省略关键等价变形、分类讨论、边界条件、验根、计算步骤和结论。选择题、填空题同样必须给出完整理由。
- 不得依据现稿短答案反向拼凑解析。先不参考现稿结论独立求解，再逐步核对；发现答案明显错误时必须定位首个错误步骤并修正正文。
- 独立解答后必须由全新 Luna/xhigh 整卷线程重新独立核验。复审有任何修改记 `complete` 并继续全新复审；只有零修改、无缺口、隔离编译通过才可 `pass`。
- provenance 以 `source_kind: independent_derivation`、`reuse_basis: user_authorized_direct_solution`、`url: N/A`、`title: Luna xhigh independent derivation` 和实际覆盖题号登记，禁止伪造网址。只有原 PDF 缺页、题干残缺、关键图片缺失而无法确定题意，才可继续记 `Blocked`。

## 提交与工作目录

- 工作目录必须是本项目根目录 `/home/lenovo/Project/Notes/Gaokao Math Problems Compilation`。
- 所有暂存、提交和推送必须严格遵循仓库根目录 `.gitignore`：对其命中项，禁止使用 `git add -f`、`git add --force` 或其他方式绕过；操作前必须运行 `git ls-files -ci --exclude-from=.gitignore`，若有输出，先用 `git rm --cached` 取消跟踪并复查为零后再继续。仅由 `.git/info/exclude` 或全局 excludes 命中的本地排除项不在此规则范围内。
- 提交必须是全库提交：清理根目录临时垃圾 → `git status --short` → 一次性暂存并提交全部应入仓改动。
- 禁止最小提交、选择性提交或遗漏相关工作树改动。

## 快速红线

- 正文来源、题型分区、宏用法、评分说明、数学公式、图片引用和编译检查 → 按 `docs/排版规则.md` 第二部执行。
- 题图裁切、网格预览、坐标框、验证完整性 → 按 `docs/裁图规则.md` 第二部执行。
- 调度、派发、回收、复审、机械扫描、全书编译 → 按 `docs/排版规则.md` 第一部执行。
- 题目、答案、解析的数学内容必须忠实原 PDF；不得省略、简写、留占位或擅自改写答案表述。
- 原卷页眉页码、分页行断、评分和考试组织说明不作为复刻目标。
- 连续推导的每一步都很短时，禁止用 `align`、`align*` 或 `aligned` 逐行排列；应合成一行行间公式，或在确实过宽时每行合并两三步。只有每步本身确实很长时才保留多行对齐。
