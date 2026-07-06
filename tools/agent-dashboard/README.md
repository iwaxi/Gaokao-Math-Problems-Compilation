# agent-dashboard

子代理只读仪表盘。

启动：

```bash
cd /home/lenovo/Project/Notes/Gaokao\ Math\ Problems\ Compilation
python3 -m http.server 8765 --bind 127.0.0.1
```

打开：

```text
http://127.0.0.1:8765/tools/agent-dashboard/index.html
```

不能在 `tools/agent-dashboard` 子目录起服务。
原因：页面需要读取仓库根目录下的 `.codex/precision/`、`content/`、`AGENTS.md`。

## 数据源

- 优先：`.codex/precision/figure_adjust_events.tsv`
- 优先：`.codex/precision/figure_adjust_manifest.tsv`
- fallback：`.codex/precision/precision_events.tsv`
- fallback：`.codex/precision/precision_manifest.tsv`
- fallback：`.codex/precision/precision_active_known.tsv`
- 可选：`.codex/precision/precision_hook_actions.md`
- `AGENTS.md`
- `content/<year>/*.tex`

页面只读这些文件，不关闭子代理，不修改队列，不写状态文件。

## 统计口径

- `active`：从 `precision_events.tsv` 重算，`activate` 加入，`close` 移除。
- `free slots`：`AGENTS.md` 里的最大并发数减去 `active`。
- `overdue`：agent id 可解析出 UUIDv7 时间且年龄达到 30 分钟。
- `duplicates`：多个 active agent 指向同一份 `content/<year>/*.tex`。
- `轮次`：按同一试卷的有效 `activate` 计数；因 429 / `rate_limited_requeue` 返回的失败轮次不计数。

图调队列进度按 `figure_adjust_manifest.tsv` 统计：

- `已处理`：`task_status` 以 `done_` 开头，或最新事件为 `fresh_pass` / `pass_no_change`。
- `处理中`：`active_*`、`needs_fresh_review`、`edited_needs_review`、`blocked`、`requeue`、`unblocked`。
- `待处理`：其余未完成试卷。

旧精排队列进度按试卷文件去重：

- `已处理`：最后状态为 `pass`。
- `处理中`：`active`、`fresh`、`error/errored`、`risk`、`block/blocked`。
- `待处理`：`content/<year>/*.tex` 总清单中未进入上述两类的试卷。

`model` 和 `reasoning effort` 来自 `AGENTS.md` 默认规则。当前事件文件不记录逐 agent 的模型和 reasoning effort。

## 注意

浏览器直接打开 `index.html` 时，`fetch()` 可能被本地文件权限拦截。用上面的 HTTP 服务打开。
