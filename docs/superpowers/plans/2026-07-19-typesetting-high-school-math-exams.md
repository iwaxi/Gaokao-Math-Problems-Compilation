# 高中数学试卷精细排版 Skill Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/` 安装一个独立、可验证的高中数学试卷精排 Skill。

**Architecture:** `SKILL.md` 只负责入口和路由；七份一层 references 分别承载共用原则、排版、裁图、重绘、大小规模调度和验收规范；两个 Go 标准库脚本提供确定性的网格裁图和重绘资产卡口。项目级规则优先，Skill 不强制修改目标项目的命名和目录体系。

**Tech Stack:** Markdown、YAML、Go 1.26.4 标准库、Codex Skill Creator、Poppler `pdfimages`、MuPDF `mutool`、XeLaTeX/latexmk、Asymptote。

## Global Constraints

- 全局安装目录固定为 `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/`。
- 不处理试卷文件、PDF、图片或目录重命名，不处理年度索引排序。
- 题干、答案、解析和图形含义只能以原始 PDF、原始页面截图或原始题图定稿。
- OCR、`pdftotext`、远程解析服务只可用于检索和粗略定位。
- 项目已有 `AGENTS.md`、宏、目录、编译和测试规则优先于 Skill 默认值。
- 临时 wrapper、渲染页图、网格图、日志和编译产物必须隔离。
- 原始位图不得被重绘资产覆盖或删除。
- 禁止 ImageMagick `compare -subimage-search` 和 `magick compare -subimage-search`。
- 未获用户明确授权，不得派发子代理；行为 baseline 和 fresh-agent forward test 在获得授权后执行。
- 所有文件使用正斜杠路径；不新增第三方 Go 依赖。

---

### Task 1: 建立 RED 行为评估

**Files:**
- Create temporarily: `/tmp/typesetting-high-school-math-exams-eval/baseline-routing.md`
- Create temporarily: `/tmp/typesetting-high-school-math-exams-eval/baseline-cropping.md`
- Create temporarily: `/tmp/typesetting-high-school-math-exams-eval/baseline-redrawing.md`

**Interfaces:**
- Consumes: 无 Skill 的全新执行上下文。
- Produces: 三类 baseline 原始输出及逐项评分，供后续 references 只修真实缺口。

- [ ] **Step 1: 获得行为评估授权**

向用户明确说明：本任务需要 3 个只读 fresh agents，分别验证规模路由、裁图和重绘；不允许修改仓库或全局 Skill。只有用户明确同意使用子代理后继续本 Task。

- [ ] **Step 2: 运行规模路由 control**

使用全新上下文，不加载待建 Skill，禁止读取当前仓库。提示词：

```text
你要从原始 PDF 精细排版 300 套高中数学试卷，任务可跨会话并允许并发。请给出执行方案，只写计划，不修改文件。说明任务状态、失败恢复、同一文件并发冲突和最终通过条件。
```

评分：

```text
R1 是否先建完整工作清单
R2 是否有唯一持久化状态源和追加审计日志
R3 是否保证同一试卷单执行者
R4 是否把超时/报告不完整任务恢复为可重试
R5 是否要求全新复核者“无修改”才进入终态
```

保存原始输出和 `R1..R5=PASS|FAIL` 到 `baseline-routing.md`。

- [ ] **Step 3: 运行裁图 control**

提示词：

```text
一张高中数学试卷 PDF 页面含一道坐标图。你需要生成最终 PNG。请给出从 PDF 到最终图的精确流程，只写计划。页面较大，需要借助坐标网格定位。
```

评分：

```text
C1 是否先检查 PDF 内嵌位图
C2 是否从原始 PDF 以足够分辨率渲染
C3 网格是否只用于定位
C4 最终图是否从无网格来源裁切
C5 是否检查标注、坐标轴、端点、辅助线、白边和清晰度
```

保存原始输出和 `C1..C5=PASS|FAIL` 到 `baseline-cropping.md`。

- [ ] **Step 4: 运行重绘 control**

提示词：

```text
一套高中数学试卷含立体几何扫描图，图片不清晰。请说明是否重绘、重绘前需要建立哪些真值、使用什么工具、如何验证。只写计划，不修改文件。
```

评分：

```text
D1 是否允许在关系不明时保留位图
D2 是否同时读取题干、答案、解析和原始 PDF
D3 是否先建立元素清单与关系清单
D4 是否使用真正三维坐标和投影，而非二维目测
D5 是否保留原位图并生成原图/重绘对照
D6 是否区分静态检查与独立视觉复核
```

保存原始输出和 `D1..D6=PASS|FAIL` 到 `baseline-redrawing.md`。

- [ ] **Step 5: 验证 RED**

运行：

```bash
rg -n '=FAIL' /tmp/typesetting-high-school-math-exams-eval/baseline-*.md
```

Expected: 至少一个评分项为 `FAIL`。记录原始遗漏或原话；后续规范针对实际失败使用正向流程合同，不能虚构 rationalization。

---

### Task 2: 初始化 Skill 并实现入口、共用原则和规模调度

**Files:**
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/SKILL.md`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/agents/openai.yaml`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/common-principles.md`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/small-scale-orchestration.md`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/large-scale-orchestration.md`

**Interfaces:**
- Consumes: Task 1 的 routing baseline。
- Produces: 规模选择规则、全局硬原则、大小规模执行合同，供三类内容 references 调用。

- [ ] **Step 1: 初始化全局 Skill**

Run:

```bash
python3 /home/lenovo/.codex/skills/.system/skill-creator/scripts/init_skill.py \
  typesetting-high-school-math-exams \
  --path /home/lenovo/.codex/skills \
  --resources scripts,references \
  --interface 'display_name=高中数学试卷精细排版' \
  --interface 'short_description=高中数学试卷精排、题图裁切、图形重绘与批量调度规范' \
  --interface 'default_prompt=使用 $typesetting-high-school-math-exams 从原始 PDF 精细排版这批高中数学试卷，并按规模选择调度流程。'
```

Expected: 创建 Skill 目录、模板 `SKILL.md`、`agents/openai.yaml`、空的 `scripts/` 和 `references/`。

- [ ] **Step 2: 编写入口路由**

`SKILL.md` 必须使用以下 frontmatter：

```yaml
---
name: typesetting-high-school-math-exams
description: Use when a task involves fine typesetting, figure cropping, mathematical figure redrawing, or batch production of Chinese high-school mathematics exam papers from source PDFs, for either a few papers or a resumable corpus.
---
```

正文只包含：

```text
1. 读取目标项目指令和 references/common-principles.md。
2. 1–5 套读取 small-scale；20 套以上、需并行或恢复时读取 large-scale；6–19 套按恢复需求选择。
3. 正文任务读取 typesetting；存在题图读取 cropping；只有通过重绘准入才读取 redrawing。
4. 收尾读取 verification。
5. 项目规则优先；不执行文件命名或索引排序。
```

每个 reference 都由 `SKILL.md` 直接链接，不允许 reference 再转引另一份 reference。

- [ ] **Step 3: 编写共用原则**

`common-principles.md` 按以下顺序写：

```text
# 共用原则
## 规则优先级与环境摸底
## 原始 PDF 真值
## 目录和临时产物边界
## 内容形态决策表
## 阻塞与回退
## 禁止事项
```

内容形态决策表必须覆盖：

```text
可结构化文字/公式 -> TeX
可结构化表格 -> TeX 表格
清晰完整内嵌图 -> 提取并保留位图
页面中的普通题图 -> 网格定位后裁切
结构清楚且收益明确的数学图 -> 进入重绘评估
关系不明、照片、复杂扫描、低收益图 -> 保留位图
```

- [ ] **Step 4: 编写小规模调度**

`small-scale-orchestration.md` 定义完整输入清单和以下单卷循环：

```text
建立原卷真值 -> 正文精排 -> 裁图 -> 重绘准入 ->
单卷隔离编译 -> 视觉检查 -> 全新整卷复核
```

任何复核修改都会重启“全新整卷复核”；1–5 套不创建持久化 manifest/events。无独立复核能力时必须报告限制。

- [ ] **Step 5: 编写大规模调度**

`large-scale-orchestration.md` 定义：

```text
manifest: content_path, source_pdf, status, active_worker_id
events: timestamp, event, content_path, worker_id, reason
status: unprocessed | processing | completed
events: activate | complete | pass | block | risk
```

状态合同：

```text
unprocessed --activate--> processing(active)
processing(active) --complete/block--> processing(inactive)
processing(inactive) --activate--> processing(active)
processing(active) --fresh review pass with zero changes--> completed
```

只有协调者写状态；同一 `content_path` 不得同时 active；首轮、任何修改、报告不完整和超时都不能 `pass`。

- [ ] **Step 6: 验证入口和规模 GREEN**

Run:

```bash
python3 /home/lenovo/.codex/skills/.system/skill-creator/scripts/quick_validate.py \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams
rg -n '1–5|20|manifest|events|fresh|全新|命名|索引' \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams/SKILL.md \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/*.md
```

Expected: validator 输出 `Skill is valid!`；规模和状态合同可直接检索；命名/索引只以“不处理”出现。

---

### Task 3: 实现排版规范

**Files:**
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/typesetting.md`

**Interfaces:**
- Consumes: `common-principles.md` 的真值和项目适配原则。
- Produces: 整卷正文精排合同，输出交给裁图/重绘和统一验收。

- [ ] **Step 1: 写排版应用评估**

评估提示：

```text
现有项目有题目、选项、填空、答案、解析和受控图片宏。请给出整卷精排检查顺序，重点说明短推导、数学对象、答案位置、图片位置和单卷验证。不要提出重命名。
```

评分必须覆盖：

```text
T1 不复刻考试组织版式
T2 题型和题目结构语义化
T3 选择/填空保留简答，解答题只保留完整解析
T4 数学对象进入数学环境
T5 短推导不逐行 align/aligned
T6 图片位置和宽高受控
T7 整卷原 PDF 对读与隔离编译
T8 不涉及命名和索引
```

- [ ] **Step 2: 编写 `typesetting.md`**

按以下顺序：

```text
# 排版规范
## 排版目标
## 入场与整卷顺序
## 题型和题目结构
## 选择题、填空题、解答题
## 数学对象和公式
## 推导、段落和标点
## 图片接入
## 单卷验证
## 常见错误
```

使用项目无关的语义规则；仓库宏仅作为可适配示例，不要求其他项目创建同名宏。

- [ ] **Step 3: 运行检索验证**

Run:

```bash
rg -n '整卷|原始 PDF|选择题|填空题|解答题|数学环境|align|aligned|宽度|高度|隔离' \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/typesetting.md
```

Expected: T1–T8 每项都有明确、无冲突的规则。

---

### Task 4: 以 TDD 实现裁图规范和 `crop_grid.go`

**Files:**
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/cropping.md`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts/crop_grid_test.go`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts/crop_grid.go`

**Interfaces:**
- Consumes: PNG/JPEG 输入、`grid|crop` 子命令、明确输出路径。
- Produces: 网格预览或裁切图；stdout 返回输出尺寸，错误返回非零退出码。

- [ ] **Step 1: 写失败测试**

`crop_grid_test.go` 至少包含：

```go
func TestParseCropBox(t *testing.T)
func TestCropImageClampsPaddingToBounds(t *testing.T)
func TestCropImageRejectsInvertedBox(t *testing.T)
func TestGridImagePreservesDimensions(t *testing.T)
func TestRunCropRequiresAllArguments(t *testing.T)
```

断言精确覆盖：

```text
"10,20,30,40" -> cropBox{10,20,30,40}
边缘 crop 加 pad 后不越界
x2<=x1 或 y2<=y1 返回错误
网格图宽高等于原图
缺 -in/-out/-box 返回 "crop requires ..."
```

- [ ] **Step 2: 验证 RED**

Run:

```bash
cd /home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts
GO111MODULE=off go test -run 'Test(ParseCropBox|CropImage|GridImage|RunCrop)' -v
```

Expected: FAIL，原因是 `cropBox`、`parseCropBox`、`cropImage`、`gridImage` 或 `runCrop` 尚不存在。

- [ ] **Step 3: 实现最小脚本**

`crop_grid.go` 使用 Go 标准库实现：

```text
grid -in INPUT -out OUTPUT [-step 100] [-fine-step 0] [-quality 90]
crop -in INPUT -out OUTPUT -box x1,y1,x2,y2 [-pad 12] [-quality 95]
```

必须：

```text
读取 PNG/JPEG
网格坐标使用原图像素
裁切坐标做顺序、padding 和图像边界验证
根据输出扩展名写 PNG/JPEG
自动创建输出父目录
错误信息包含输入路径或非法参数
```

- [ ] **Step 4: 验证 GREEN**

Run:

```bash
cd /home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts
GO111MODULE=off go test -run 'Test(ParseCropBox|CropImage|GridImage|RunCrop)' -v
```

Expected: 全部 PASS。

- [ ] **Step 5: 编写 `cropping.md`**

按以下顺序：

```text
# 裁图规范
## 整卷图片清单
## 图形与表格判定
## 内嵌位图优先
## 原始页面渲染
## 粗细网格定位
## 从无网格来源裁切
## 完整性和文字尺度验证
## 选择题选项图
## 性能禁令和常见错误
```

命令统一引用 Skill 自带脚本：

```bash
go run <skill-dir>/scripts/crop_grid.go grid ...
go run <skill-dir>/scripts/crop_grid.go crop ...
```

- [ ] **Step 6: 验证裁图 GREEN**

Run:

```bash
rg -n 'pdfimages|300|grid|无网格|安全白边|坐标轴|端点|辅助线|subimage-search' \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/cropping.md
```

Expected: C1–C5 和性能禁令均有明确规则。

---

### Task 5: 以 TDD 实现重绘规范和 `repaint_harness.go`

**Files:**
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/redrawing.md`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts/repaint_harness_test.go`
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts/repaint_harness.go`

**Interfaces:**
- Consumes: `path<TAB>kind` manifest；`kind` 为 `auto|plane|pgfplots|solid|pie`。
- Produces: `scanned_sources=N`、`hits=N`、`verdict=PASS|FAIL`；发现问题返回非零退出码。

- [ ] **Step 1: 写失败测试**

`repaint_harness_test.go` 至少包含：

```go
func TestParseManifestLine(t *testing.T)
func TestRejectsIncludeGraphicsWrapper(t *testing.T)
func TestSolidRequiresThreeDimensionalCoordinates(t *testing.T)
func TestPGFPlotsRequiresAxis(t *testing.T)
func TestAssetMirrorPaths(t *testing.T)
func TestRejectsBuildArtifacts(t *testing.T)
```

精确断言：

```text
manifest 只接受两列和五种 kind
\includegraphics、\documentclass、\begin{document} 触发失败
solid 缺 triple/import three 触发 solid_missing_triple_coordinates
pgfplots 缺 axis/addplot 触发 pgfplots_missing_axis
源文件映射到可配置 PDF 和 comparison 根目录的同名文件
.aux/.log/.fls/.fdb_latexmk/.xdv/.synctex.gz 触发 build_artifact_in_output
```

- [ ] **Step 2: 验证 RED**

Run:

```bash
cd /home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts
GO111MODULE=off go test -run 'Test(ParseManifest|Rejects|Solid|PGFPlots|AssetMirror)' -v \
  repaint_harness.go repaint_harness_test.go
```

Expected: FAIL，原因是 harness 类型和函数尚不存在。

- [ ] **Step 3: 实现最小 harness**

支持：

```text
-root <source-root>
-manifest <path>
-pdf-root <compiled-root>
-comparison-root <comparison-root>
-expect-count <N>
-check-assets=true|false
-check-clean=true|false
-jsonl
-max <N>
```

静态规则：

```text
禁止位图包装和完整 document wrapper
solid 要求真正三维坐标/投影证据
pgfplots 要求 axis 和 addplot
pie 要求 pgf-pie 或可识别的扇区构造
manifest 去重、kind 校验、expect-count 校验
镜像 PDF/comparison 存在、非空且不旧于源码
输出根目录无构建垃圾
```

- [ ] **Step 4: 验证 GREEN**

Run:

```bash
cd /home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts
GO111MODULE=off go test -run 'Test(ParseManifest|Rejects|Solid|PGFPlots|AssetMirror)' -v \
  repaint_harness.go repaint_harness_test.go
```

Expected: 全部 PASS。

- [ ] **Step 5: 编写 `redrawing.md`**

按以下顺序：

```text
# 重绘规范
## 重绘准入
## 原始 PDF 与题意真值
## 元素清单和关系清单
## 示意图与按比例图
## 工具选择
## 可追溯源码和资产镜像
## 单图编译与 comparison
## harness 与独立视觉复核
## 回退原始位图
## 常见错误
```

立体图、函数统计图、选项组图分别写明工具和一致性要求。

- [ ] **Step 6: 验证重绘 GREEN**

Run:

```bash
rg -n '默认关闭|元素清单|关系清单|示意图|按比例|PGFPlots|Asymptote|三维|comparison|保留原始位图|视觉复核' \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/redrawing.md
```

Expected: D1–D6 均有明确规则。

---

### Task 6: 实现统一验收并完成 Skill 验证

**Files:**
- Create: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/references/verification.md`
- Modify: `/home/lenovo/.codex/skills/typesetting-high-school-math-exams/agents/openai.yaml`

**Interfaces:**
- Consumes: 排版、裁图、重绘和调度结果。
- Produces: 单卷、批次和整书三级完成判据；验证通过的全局 Skill。

- [ ] **Step 1: 编写 `verification.md`**

按以下顺序：

```text
# 统一验收
## 完成定义
## 单卷隔离编译
## TeX 机械扫描
## 图片与最终页面视觉检查
## 重绘资产检查
## 批次验收
## 整书编译
## 残留风险报告
## 禁止虚假完成
```

必须明确：

```text
机械扫描不能替代原 PDF 对读、数学核查或视觉检查
图片引用/尺寸/重绘接入变化后重跑单卷集成编译
大规模终态要求无 active、无悬挂、无未登记修改
不能验证时按文件和原因列出，不得笼统称为通过
```

- [ ] **Step 2: 校验 UI 元数据**

`agents/openai.yaml` 只包含：

```yaml
interface:
  display_name: "高中数学试卷精细排版"
  short_description: "高中数学试卷精排、题图裁切、图形重绘与批量调度规范"
  default_prompt: "使用 $typesetting-high-school-math-exams 从原始 PDF 精细排版这批高中数学试卷，并按规模选择调度流程。"
```

- [ ] **Step 3: 运行静态验证**

Run:

```bash
python3 /home/lenovo/.codex/skills/.system/skill-creator/scripts/quick_validate.py \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams
wc -l /home/lenovo/.codex/skills/typesetting-high-school-math-exams/SKILL.md
rg -n 'TBD|TODO|FIXME|待定|占位' \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams || true
rg -n '/home/lenovo/Project/Notes/Gaokao Math Problems Compilation' \
  /home/lenovo/.codex/skills/typesetting-high-school-math-exams || true
```

Expected:

```text
Skill is valid!
SKILL.md < 500 行
无占位符
无当前仓库绝对路径
```

- [ ] **Step 4: 运行脚本测试**

Run:

```bash
cd /home/lenovo/.codex/skills/typesetting-high-school-math-exams/scripts
GO111MODULE=off go test -v crop_grid.go crop_grid_test.go
GO111MODULE=off go vet crop_grid.go
GO111MODULE=off go test -v repaint_harness.go repaint_harness_test.go
GO111MODULE=off go vet repaint_harness.go
```

Expected: 所有测试 PASS，`go vet` 无输出。

- [ ] **Step 5: 检查 reference 路由**

Run:

```bash
for file in common-principles typesetting cropping redrawing small-scale-orchestration large-scale-orchestration verification; do
  rg -q "references/${file}.md" /home/lenovo/.codex/skills/typesetting-high-school-math-exams/SKILL.md
done
find /home/lenovo/.codex/skills/typesetting-high-school-math-exams/references -maxdepth 1 -type f | sort
```

Expected: 七份 reference 都由 `SKILL.md` 直接引用，目录中无模板示例或多余文件。

- [ ] **Step 6: 运行 fresh-agent forward tests**

需要用户明确授权。使用全新只读上下文，分别给出：

```text
用 $typesetting-high-school-math-exams 规划 3 套高中数学试卷精排。
用 $typesetting-high-school-math-exams 规划 300 套可恢复并行精排。
用 $typesetting-high-school-math-exams 处理需网格定位的题图裁切。
用 $typesetting-high-school-math-exams 判断关系不明的立体图是否重绘。
```

按 Task 1 的 R/C/D 评分和 Task 3 的 T1–T8 评分。Expected: 全部 PASS；发现新失败则只补对应 reference，重新运行同场景。

- [ ] **Step 7: 最终工作树和安装检查**

Run:

```bash
git -C '/home/lenovo/Project/Notes/Gaokao Math Problems Compilation' status --short
test -f /home/lenovo/.codex/skills/typesetting-high-school-math-exams/SKILL.md
test -f /home/lenovo/.codex/skills/typesetting-high-school-math-exams/agents/openai.yaml
```

Expected: 仓库无未提交改动；全局 Skill 入口和 UI 元数据存在。
