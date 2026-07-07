# tools 使用说明

工具和持久化文件按域分目录。运行命令的工作目录始终是项目根。

## 目录

```
tools/
├── typeset/          ← 排版域：工具 + manifest.tsv + events.tsv
├── crop/             ← 裁图域：工具 + manifest.tsv + events.tsv
├── build_precision_worklist.go  ← 共用：生成全库试卷清单
└── precision_event.go           ← 共用：事件解析
```

## 排版域 (typeset/)

### queue.go

队列管理。初始化或运行队列，输出候选试卷列表。

```bash
# 初始化（仅首次，manifest 不存在时）
go run tools/typeset/queue.go -init -worklist tmp/worklist.tsv

# 日常运行（旧→新排序）
go run tools/typeset/queue.go -worklist tmp/worklist.tsv

# 日常运行 + 自定义并发和超时
go run tools/typeset/queue.go -worklist tmp/worklist.tsv -max-active 32 -stale-min 30
```

参数：`-manifest`（默认 `tools/typeset/manifest.tsv`）、`-events`、`-worklist`、`-max-active`（32）、`-stale-min`（30）、`-init`、`-sort`（asc）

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
# 初始化
go run tools/crop/queue.go -init -worklist tmp/worklist.tsv

# 日常运行（新→旧排序）
go run tools/crop/queue.go -worklist tmp/worklist.tsv
```

参数同排版域，默认排序为 desc。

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

事件类型定义和解析。由 queue.go 引用，不直接运行。

## 待清理

以下工具为一次性迁移脚本，任务完成后可删除：

| 文件 | 用途 | 状态 |
|------|------|------|
| `typeset/migrate_img_dirs.go` | 图片目录重命名 | 已完成 |
| `typeset/migrate_tex_envs.go` | TeX 环境迁移 | 已完成 |
| `typeset/move_condition_figures.go` | 题图位置调整 | 已完成 |
| `typeset/rename_content_files.go` | content 文件重命名 | 已完成 |
| `typeset/repaint_harness.go` | TikZ 重绘（已弃用） | 可删 |
| `typeset/nvidia_precision_batch.go` | 批量精排 | 按需保留 |
| `precision_queue.go` | 旧队列工具 | 待 queue.go 替换后删除 |
| `crop/crop_tall_pages.ps1` | PowerShell 裁页脚本 | 可删 |
