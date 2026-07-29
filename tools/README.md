# tools 使用说明

工具和持久化文件按域分目录。运行命令的工作目录始终是项目根。

当前唯一状态源是 `tools/typeset/{manifest,events}.tsv` 和 `tools/crop/{manifest,events}.tsv`；`.codex/precision/` 下旧 TSV 仅作历史快照。

## 目录

```
tools/
├── typeset/          ← 排版域：工具 + manifest.tsv + events.tsv
├── crop/             ← 裁图域：工具 + manifest.tsv + events.tsv
├── build_precision_worklist.go  ← 共用：生成全库试卷清单
└── precision_event.go           ← 旧精排队列兼容事件工具
```

## 排版域 (typeset/)

排版点修、选项图、虚数单位和频率分布直方图的固定验收标准见
[点修与统计图标准](typeset/点修与统计图标准.md)。

### queue.go

队列管理。初始化或运行队列，输出候选试卷列表。

```bash
# 初始化（仅首次；manifest 和 events 都必须不存在）
go run tools/typeset/queue.go -init -worklist tmp/worklist.tsv

# 日常运行（旧→新排序）
go run tools/typeset/queue.go -worklist tmp/worklist.tsv

# 日常运行 + 自定义并发和超时
go run tools/typeset/queue.go -worklist tmp/worklist.tsv -max-active 32 -stale-min 30

# 追加事件（禁止手改 TSV）
go run tools/typeset/queue.go -append-event activate \
  -content-path content/1952/national.tex -agent-id AGENT_ID -reason initial_review
```

参数：`-manifest`（默认 `tools/typeset/manifest.tsv`）、`-events`、`-worklist`（日常运行必选）、`-max-active`（32）、`-stale-min`（30）、`-init`、`-sync-worklist`、`-sort`（默认 asc）、`-append-event`。

正常运行 stderr：`active_count=N free_slots=M candidates=K stale=S`。超时年龄来自该 active 任务最近一次 `activate` 事件时间，不依赖 agent ID 格式。

### scan_tex_state.go

扫描 TeX 源文件中的格式问题。

```bash
go run tools/typeset/scan_tex_state.go -root content/2024 -max 500
```

### scan_tex_linebreaks.go

扫描换行和分段问题。

```bash
go run tools/typeset/scan_tex_linebreaks.go -root content/2024
```

### scan_pdf_pages.go

扫描编译后 PDF 的稀疏页和边距问题。

```bash
go run tools/typeset/scan_pdf_pages.go -pdf Compilation.pdf -min-body-lines 2
```

### rewrite_tex_state.go

批量自动改写 TeX（先 dry-run，确认后再落盘）。

```bash
go run tools/typeset/rewrite_tex_state.go -root content/2024 -dry-run
```

### check_tex_env_balance.go

检查 `\begin{}` / `\end{}` 配对。

```bash
go run tools/typeset/check_tex_env_balance.go -root content/2024
```

### index_order.go

按行政区划码排序年度索引。

```bash
go run tools/typeset/index_order.go -index index/2024.tex
```

## 裁图域 (crop/)

### queue.go

队列管理。初始化或运行队列，裁图域默认新→旧排序。

```bash
# 初始化（manifest 和 events 都必须不存在）
go run tools/crop/queue.go -init -worklist tmp/worklist.tsv

# 日常运行（新→旧排序）
go run tools/crop/queue.go -worklist tmp/worklist.tsv

# 追加事件（禁止手改 TSV）
go run tools/crop/queue.go -append-event activate \
  -content-path content/2026/beijing.tex -agent-id AGENT_ID -reason initial_crop
```

参数同排版域（裁图域暂无 `-sync-worklist`），默认排序为 desc。

### crop_grid.go

题图网格预览和裁切。两步：先加网格定位，再从原图裁切。

```bash
# 生成网格预览
go run tools/crop/crop_grid.go grid -in page.png -out page_grid100.jpg -step 100

# 裁切
go run tools/crop/crop_grid.go crop -in page.png -out final.png -box x1,y1,x2,y2
```

## 共用

### build_precision_worklist.go

扫描 `content/` 和 `source/`，生成按年份排序的全库试卷清单。

```bash
go run tools/build_precision_worklist.go -content content -source source -out tmp/worklist.tsv
```

### precision_event.go

旧精排队列的事件写入工具；当前 `typeset/queue.go` 和 `crop/queue.go` 均已自带 `-append-event`，日常流程不直接运行本工具。

## 迁移与兼容工具

以下工具包含一次性迁移脚本和仍在使用的交付工具。删除前必须先确认无规则、hook 或命令引用。

| 文件 | 用途 | 状态 |
|------|------|------|
| `typeset/migrate_img_dirs.go` | 图片目录重命名 | 已完成 |
| `typeset/migrate_tex_envs.go` | TeX 环境迁移 | 已完成 |
| `typeset/move_condition_figures.go` | 题图位置调整 | 已完成 |
| `typeset/rename_content_files.go` | content 文件重命名 | 已完成 |
| `typeset/repaint_harness.go` | 重绘交付卡口 | 规则仍在使用，保留 |
| `typeset/nvidia_precision_batch.go` | 批量精排 | 按需保留 |
| `precision_queue.go` | 旧精排队列工具 | 兼容旧 hook，确认迁移完成后再删 |
| `crop/crop_tall_pages.ps1` | PowerShell 裁页脚本 | 可删 |
