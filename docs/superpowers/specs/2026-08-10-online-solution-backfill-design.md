# 网上答案与解析补全设计

## 目标

机械找出 `content/**/*.tex` 中题后既无 `answer` 也无 `solution` 的试题，按旧到新逐卷联网查找可靠现成资料并补入仓库。不得独立推导。只有答案时先补答案；没有可用完整解析时不补造解析。所有 TeX 改动遵守 `docs/排版规则.md` 第二部并经过全新隔离线程复审。

当前基线为 776 份 TeX，其中 630 份、13,533 题存在上述缺口。`tools/typeset/manifest.tsv` 当前只有 775 条，实施前先由既有清单和 `queue.go -sync-worklist` 补入缺失条目。

## 来源与版权边界

来源优先级为官方答案或评分标准、开放许可资料、用户已提供资料、明确允许转载的资料、可公开访问的可信教育机构或教辅页面。匿名、无法核验、登录或付费后才可访问的来源不用；来源冲突时保持缺失并阻塞。

完整解析只有在以下任一条件成立时才能原样移植：用户已提供；材料属于公版；材料有开放许可；权利人明确允许本用途的完整转载。仅仅“官方”或“可信”不自动等于允许逐字转载。版权依据不充分的普通网页只用于核验和补入短答案，不复制其完整解析。

允许的内容改动只有：

- 对可原样移植的完整解析，保留全部文字、公式、推导步骤和结论，不合并、不删减、不改写；只调整 LaTeX 环境、仓库宏、标点、断行和图片接入。
- 对只能支持短答案的可靠来源，只补答案。
- 对有可靠依据的既有错误和排版问题，在整卷复核中直接修正。

禁止独立求解、根据答案反推解析、把搜索摘要或 OCR 当作正文、把多个来源拼成一份新解析。

## 溯源

每份处理过的试卷使用 `provenance/solutions/<年份>/<试卷名>.md` 记录来源。正文 TeX 不放 URL。来源记录只记元数据和覆盖范围，不复制大段来源正文。

每条来源必须记录：

- `url`
- `title`
- `accessed`，格式为 `YYYY-MM-DD`
- `source_kind`：`official`、`open_license`、`public_domain`、`user_provided`、`explicit_permission` 或 `reliable_third_party`
- `reuse_basis`：完整解析可原样移植的许可依据，或“仅核验短答案”
- `coverage`：按仓库当前 `problem` 顺序记录覆盖题号及 `answer`/`solution`

仍缺失的题在同文件 `Blocked` 小节逐题记录原因。不得用来源记录替代队列事件；队列状态仍只由 `tools/typeset/manifest.tsv` 和 `tools/typeset/events.tsv` 决定。

## 缺口清单

新增 `tools/typeset/solution_gap.go`。它按 TeX 中 token 顺序扫描每个 `problem`：在下一个 `problem` 或文件末尾之前出现 `answer` 或 `solution` 即视为已有内容，否则记一个缺口。扫描忽略注释中的伪 token，并同时接受环境形式与命令形式。

工具读取全库精排 worklist 取得稳定的旧到新顺序和 `source_pdf`，输出：

```text
content_path	source_pdf	gap_count	provenance_path
```

输出写入 `tmp/solution_gap_worklist_old_to_new.tsv`，只作为本轮机械候选清单，不作为可变状态源。

## 调度

Root 本线程是唯一调度与监控者，禁止另建调度线程。正式机械调度器放在 `tools/typeset/solution_scheduler.py`，由 Root 在仓库根目录启动并持续监控；`tmp/` 只保存机械生成的候选 worklist 和运行日志，不保存调度器源码或独立可变状态。

调度器直接使用 Codex app-server 的线程与 turn 协议，机械完成全部线程事项：读取 `queue.go` stdout、按固定模板生成提示词、并发创建最多 64 个 `gpt-5.6-luna`、`reasoning_effort=high`、本地仓库工作目录的隔离工作线程、立即登记真实 `threadId`、监听完成事件、读取完整回报、解析协议、追加队列事件、应用 events、归档和补池。Root 不逐卷调用线程工具，不逐条判断或改状态。

工作任务只处理一整份试卷及其对应来源记录；不得修改其他 TeX、其他试卷的来源记录、manifest 或 events。先读 `AGENTS.md`，再读 `docs/排版规则.md` 第二部，不读第一部。必须对照原 PDF 和在线来源，完成整卷全量审核，使用 `tmp/` 下隔离 wrapper 编译，清理本轮临时文件。

最终回报首词协议：

- `CHANGED`：本轮改过任一文件；监督任务记 `complete`，必须新开复审。
- `CHECKED`：首轮无改动但整卷已核查；记 `complete`，必须新开复审。
- `PASS`：仅限全新复审，零修改、无缺口、来源与许可记录完整；记 `pass`。
- `BLOCKED`：零修改且剩余缺口无可靠可用来源、来源冲突或许可不足；记 `block`，并加入从本轮 events 机械派生的阻塞集合。
- `RISK`：存在其他不能终审的问题；先记 `risk` 再记 `complete`。

任何改动优先于阻塞：本轮只要改过文件就必须回报 `CHANGED`。下一全新复审线程再处理或确认剩余缺口；只有零修改时才可回报 `BLOCKED`。

调度器持续读取 app-server 的 `turn/completed` 事件；崩溃恢复和 overdue 巡检按每组最多 8 个 active thread 调用线程读取接口。任一最终回报到达后立即读取、解析、写事件、应用 events、归档该线程并补满空位。协议解析失败记 `complete`，reason=`report_protocol_error`。超过 30 分钟只标为 overdue 并检查进展；超过 45–60 分钟且连续检查无有效进展才记 `complete`（reason=`stale_timeout`）、归档并重新入队。本轮 `BLOCKED` 路径只从 events 派生并在后续候选中过滤；派生 worklist 可原子写入 `tmp/`，但不得成为新的状态源。

## 验收

完成条件：

- 所有可可靠补全项已补全。
- 所有改动卷均经过全新隔离线程零修改复审。
- 剩余缺口逐卷、逐题有来源缺失、冲突或许可阻塞记录，且不标为 `completed`。
- `go run tools/typeset/solution_gap.go ...` 的剩余清单与本轮阻塞集合一致。
- 主任务运行 `scan_tex_state.go`、全书 `Compilation.tex` 与 `Compilation-answer.tex` 编译和 PDF 页级扫描。
- 本任务不提交 Git。
