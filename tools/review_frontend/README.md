# review_frontend

同目录放 `manifest.json`。

启动：

```bash
cd /home/lenovo/Project/Notes/Gaokao\ Math\ Problems\ Compilation
python3 -m http.server 8000
```

打开：

```text
http://127.0.0.1:8000/tools/review_frontend/index.html
```

不能在 `tools/review_frontend` 子目录起服务。
原因：`manifest.json` 里的 PDF 路径会访问上级 `img_comparison`。
