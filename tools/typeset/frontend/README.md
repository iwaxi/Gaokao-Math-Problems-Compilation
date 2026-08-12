# 网上答案解析补全实时仪表盘

只读显示本轮网上答案/解析补全 campaign 的活动线程、完成、阻塞、来源记录和最近审计事件。页面每 2 秒自动刷新，切到后台也保持刷新；不会写入 manifest、events 或 worklist。

启动（在项目根目录）：

```bash
python3 tools/typeset/frontend/server.py \
  --host 127.0.0.1 \
  --port 8765 \
  --campaign-prefix direct_solution_backfill_2026-08-12: \
  --worklist tmp/solution_gap_worklist_final.tsv \
  --filtered-worklist tmp/direct_solution_gap_worklist_unblocked.tsv \
  --max-active 64 \
  --title 'Luna/xhigh 独立详细解答' \
  --model gpt-5.6-luna \
  --effort xhigh \
  --direct-solutions
```

打开：`http://127.0.0.1:8765/`

数据源：

- `tools/typeset/manifest.tsv`
- `tools/typeset/events.tsv`
- `--worklist` 指定的只读原始缺口清单
- `--filtered-worklist` 指定的机械派生清单
- `provenance/solutions/`

服务仅绑定本机回环地址。按 `Ctrl+C` 停止。
