# 项目长期记忆 — 高考数学题汇编（裁图流水线）

## 项目本质
- 仓库目标：数学题目存档（TeX），不是复刻高考卷版式。
- 入口守则：AGENTS.md。正文细则 docs/排版规则.md，裁图细则 docs/裁图规则.md（分两部：第一部主线程调度 / 第二部子代理执行）。
- 主线程只调度；子代理做全部内容工作（裁切、复核）。主线程不得亲手改 TeX/裁图/做内容复核（硬红线）。
- 运行环境：实际在 WSL Ubuntu（/home/lenovo/Project/Notes/Gaokao Math Problems Compilation）。Windows 侧无 go/mutool。所有命令走 `wsl -e bash -lc '...'`，go 在 $HOME/.local/bin/go，mutool/pdfimages/latexmk 在 /usr/bin。

## 裁图状态机（tools/crop/manifest.tsv + events.tsv）
- 4 列 manifest：content_path / source_pdf / status / active_agent_id。事件 5 列追加。
- 状态：unprocessed → processing(active,AgentID=uuid) → [complete→inactive,AgentID=-] → [activate→active 复审] → pass→completed。pass 只能从 active 发出。
- 选卷：queue.go `-sort asc`（旧→新）选 status!=completed 且 AgentID=- 的行。
- inactive(processing,AgentID=-) 行 = "裁切已完成、待复审"，恢复时应派【复审 agent】；unprocessed 行派【裁切 agent】。
- 严禁手改 manifest/events TSV；只通过 queue.go 和向 events.tsv 追加事件。

## 关键平台限制（务必遵守）
- Agent 工具**不能在单条消息内并行派发多个后台 agent**：第 2+ 个必报 "Cannot read properties of undefined (reading history)"。
- 一轮失败 burst 会把 Agent 子系统**整体卡死**（连单发/前台都报 history 错）。需重启 WorkBuddy 会话恢复。
- → "128 并行"在此环境不可行。安全模式：**每条消息最多派 3 个后台 agent**（实测 3 个/消息可稳定），跨消息累积并发。复审必须全新 agent（规则红线）。
- **429 too many requests 是请求速率限制（按消息窗口计）**：单消息内 >3 个必 429；同消息内"先派 3 个、紧接再派 3 个"第二个 3 批次也 429（预算按消息窗口消耗）。**跨消息（等下一轮用户消息）即视为冷却**，可再派 3 个。早期会话曾误判为"全局累计 hot"，实测冷启动单消息 3 个稳定、连发 6 个才 429。
- **应对**：单消息 ≤3 个；若某批次 429，立即把对应 slot 以 `complete`(reason=stale_429) 清除，**下一轮消息再重试**（不要在同一消息内紧接重试）。稳定并发靠"每消息 ≤3 + 已派 agent 持续后台运行"自然累积。
- 子代理模型用 `reasoning`（映射用户要求的 hy3 高推理）；裁切用预编译 `tmp/crop_grid_bin`；提示词须要求子代理额外搜索 `\bitmapinclude` 等非 `\bitmapfigure` 引用命令，避免"0 引用"误判。

## 当前进度（截至 2026-07-08 续）
- 清单 782 份；manifest 766 行（16 份无 source_pdf 未入库）。
- 裁图工具已预编译：tmp/crop_grid_bin（子代理用它代替 go run）。
- 状态：**18 completed / 8 processing(inactive 待复审) / 740 unprocessed**。
- 已完成早期卷（1952-1965，共 18）：1952,1953,1954,1955,1956,1957/finance,1957/national,1958/anhui,1958/hebei,1958/hunan,1958/beijing,1958/guangxi,1958/liaoning,1958/shanghai,1958/jiangsu,1959,1965。
- 待复审（inactive，早期卷重裁后需再过复审）：1958/hubei,1958/guangdong,1958/sichuan,1958/yunnan,1961,1962,1963,1964（共 8）。
- 早期卷系统性"错页/截断/残留正文/过度裁切"问题经强制多轮复审+重裁基本修复；1965 曾出现 q3 错页 + q5 复制文件（md5 相同），最终 md5 互异通过。
- 复审 uuid 映射存于 tmp/review_map.tsv（旧）与 tmp/review_redispatch_map.tsv（1953/54/55 新 uuid）。

## 恢复运行手册（重启后照此执行）
1. 跑 `queue.go -sort asc -max-active 16 -stale-min 30` 应用事件并取候选（旧→新）。
2. 对 inactive(processing,AgentID=-) 行 → 派【复审 agent】（全新，读第二部+A5），每消息 ≤3 个（之前误用 1-2，实测 3 稳定），遇 429 立即清 slot 并下一轮消息重试；返回 PASS 写 pass，有问题按其报告重裁后再次复审。
3. 对 unprocessed 行 → 派【裁图 agent】（读第二部，用 tmp/crop_grid_bin），返回写 complete，再派复审 agent。
4. **记账要点**：派发前先用 `cat /proc/sys/kernel/random/uuid` 生成 UUID，向 events.tsv 追加 `activate(新uuid)`，再派 Agent（background）；Agent 工具返回的 task_id 与 TSV 无关，pass/complete 一律用 manifest 中的 UUID。同卷不得并行两个 active agent。
5. 模板见 .workbuddy/memory/2026-07-08.md 与本对话历史。
