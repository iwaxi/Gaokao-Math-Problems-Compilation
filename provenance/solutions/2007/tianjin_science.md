# 2007 年天津卷（理）

- content_path: `content/2007/tianjin_science.tex`
- source_pdf: `source/普通高考/2007/2007天津理.pdf`
- accessed: `2026-08-11`

## Sources

### Source 1

- url: https://gaokao.eol.cn/huodong/shiti/200706/t20070609_237065.shtml
- title: 2007年高考理科数学参考答案（天津）
- accessed: 2026-08-11
- source_kind: official
- reuse_basis: 仅核验短答案；页面未授予完整解析转载许可，未复制完整解析
- coverage: 第1—16题短答案；用于核对本卷客观题答案与填空题答案

### Source 2

- url: https://gaokao.eol.cn/shiti/qt/200710/t20071010_258095.shtml
- title: 2007年高考理科数学试题及参考答案（天津卷）
- accessed: 2026-08-11
- source_kind: official
- reuse_basis: 仅核验题面、卷别和短答案；页面明确提示内容未经允许不得转载，未复制完整解析
- coverage: 整卷题面与参考答案资源；用于和原始 PDF 做整卷题面核验

### Source 3

- url: https://mip.21cnjy.com/P/155546.html
- title: 全国综合2007年全国各地高考数学试卷39份含答案
- accessed: 2026-08-11
- source_kind: reliable_third_party
- reuse_basis: 未发现开放许可或权利人明确允许完整转载；仅用于匹配天津理科卷题面、核查参考解答存在性，未复制其完整解析
- coverage: 整卷题面及第17—22题参考解答的检索核对；不作为完整解析转载依据

### Source 4

- url: N/A
- title: Luna xhigh independent derivation
- accessed: 2026-08-12
- source_kind: independent_derivation
- reuse_basis: user_authorized_direct_solution
- coverage: 第17—22题 solution

## Changes

- 修正第7题选项 D：原文误与选项 C 重复，按原始 PDF 改为“在区间 \([-2,-1]\) 上是减函数，在区间 \([3,4]\) 上是减函数”。
- 根据 Source 1 补入第1—10题选择题答案和第11—16题填空题答案。
- 依据用户授权的独立推导补入第17—22题完整 solution，并结合原 PDF 与可靠公开参考答案完成一致性核验。

## Blocked

无。

## Verification

- 隔离 wrapper：`tmp/verify_2007_tianjin_science.tex`
- 命令：`latexmk -xelatex -interaction=nonstopmode -halt-on-error -outdir=tmp/verify_2007_tianjin_science tmp/verify_2007_tianjin_science.tex`
- 结果：通过，退出码 0，生成 7 页 PDF；已视觉检查整卷题目、答案、解答、题图和分页，未发现缺图、溢出或公式截断。
- 原始 PDF 两页已逐页视觉核对题面；未按原卷分页复刻。
