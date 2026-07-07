# 排版域仪表盘

显示排版域 manifest 和 events 中的子代理状态。

启动（在项目根目录）：

```bash
python3 -m http.server 8765 --bind 127.0.0.1
```

打开：`http://127.0.0.1:8765/tools/typeset/frontend/index.html`

数据源：`tools/typeset/manifest.tsv` + `tools/typeset/events.tsv`
