# Manual Crop Frontend Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a localhost-only browser workbench that catalogs every referenced raster figure, filters low-confidence detections, crops a selected image safely in place, preserves undo history, and writes a zero-trim manual layout override.

**Architecture:** A Go command under `tools/crop/manualcrop` owns the repository sandbox, catalog, file mutations, history, layout overrides, and JSON API. An embedded dependency-free HTML/CSS/JavaScript client supplies the three-pane crop workbench. A small shared Go package centralizes half-open crop-box validation so the CLI and server use the same coordinate rules.

**Tech Stack:** Go 1.23 standard library, HTML5 Canvas, vanilla CSS/JavaScript, Node built-in test runner, existing Python image-label detector.

## Global Constraints

- Listen only on `127.0.0.1`; reject non-local Host values and cross-site write requests.
- Only catalog and mutate existing PNG/JPEG files canonically contained by repository `img/`.
- Crop boxes use original-pixel half-open coordinates `[x1,x2) × [y1,y2)`.
- Do not mutate source PDFs, TeX content, crop queue manifest, or crop queue events.
- Detector refresh must write only under `tmp/manual_crop/` and must never pass `-crop-in-place`.
- Save and undo must use current-file SHA-256 optimistic concurrency and atomic replacement.
- Preserve ten history versions per image under `tmp/manual_crop/history/`.
- Manual layout declarations load after automatic declarations and always use zero `trim`.
- Do not run ImageMagick subimage search.
- The existing worktree contains authorized prior image/PDF changes, and repository policy requires full-tree commits. Do not create a commit unless the user separately requests one; use test evidence and `git diff` checkpoints instead.

---

### Task 1: Track the New Tool and Share Crop-Box Semantics

**Files:**
- Modify: `.gitignore`
- Create: `tools/crop/internal/cropcore/crop.go`
- Create: `tools/crop/internal/cropcore/crop_test.go`
- Modify: `tools/crop/crop_grid.go`

**Interfaces:**
- Produces: `cropcore.Box`, `cropcore.Validate(Box, image.Rectangle) error`, and `cropcore.Crop(image.Image, Box) (*image.RGBA, error)`.

- [ ] **Step 1: Write the failing half-open coordinate tests**

```go
func TestCropUsesHalfOpenCoordinates(t *testing.T) {
    src := image.NewRGBA(image.Rect(0, 0, 8, 6))
    got, err := Crop(src, Box{X1: 2, Y1: 1, X2: 7, Y2: 5})
    if err != nil { t.Fatal(err) }
    if got.Bounds().Dx() != 5 || got.Bounds().Dy() != 4 {
        t.Fatalf("size=%v want=5x4", got.Bounds().Size())
    }
}
```

Also test empty, reversed, and out-of-bounds boxes.

- [ ] **Step 2: Verify RED**

Run: `go test ./tools/crop/internal/cropcore -count=1`

Expected: FAIL because `Box` and `Crop` do not exist.

- [ ] **Step 3: Implement the minimal shared crop core**

Use `image.Rect(box.X1, box.Y1, box.X2, box.Y2)` and copy pixels into a zero-origin RGBA result. Keep padding in the CLI wrapper; the manual service submits an already padded final box.

- [ ] **Step 4: Switch `crop_grid.go` to the shared validation/crop implementation**

Keep the current private command-line types and functions as compatibility wrappers so existing file-list Go tests continue to compile.

- [ ] **Step 5: Verify GREEN and regression**

Run:

```bash
go test ./tools/crop/internal/cropcore -count=1
go test tools/crop/crop_grid.go tools/crop/crop_grid_test.go -count=1
```

Expected: both PASS.

---

### Task 2: Catalog, Report Parsing, Filters, and Repository Sandbox

**Files:**
- Create: `tools/crop/manualcrop/model.go`
- Create: `tools/crop/manualcrop/catalog.go`
- Create: `tools/crop/manualcrop/catalog_test.go`

**Interfaces:**
- Produces: `ImageRecord`, `CatalogFilter`, `CatalogPage`, `Catalog.Refresh(context.Context) error`, `Catalog.Query(CatalogFilter) CatalogPage`, `Catalog.Resolve(id string) (ImageRecord, bool)`.
- Consumes: existing detector TSV columns `path`, `status`, `reason`, `width_px`, `height_px`, `confidence`, `width_cm`, and `trim`.

- [ ] **Step 1: Write failing catalog tests**

Use a temporary repository containing `img/2024/paper/q1.png`, a detector TSV with one mapped and two skipped rows, and a symlink escaping the temporary `img/` root. Assert:

```go
page := catalog.Query(CatalogFilter{LowConfidence: true, Year: "2024"})
if len(page.Items) != 2 { t.Fatalf("items=%d want=2", len(page.Items)) }
if _, ok := catalog.Resolve(escapedID); ok { t.Fatal("symlink escape was cataloged") }
```

- [ ] **Step 2: Verify RED**

Run: `go test ./tools/crop/manualcrop -run 'TestCatalog' -count=1`

Expected: FAIL because catalog types are missing.

- [ ] **Step 3: Implement report parsing and stable IDs**

Use `sha256(relativeSlashPath)` truncated to 16 lowercase hex characters as the browser-visible ID. Canonicalize repository root and image root, reject non-`img/` paths, unsupported extensions, missing files, directories, and symlink targets outside canonical `img/`.

- [ ] **Step 4: Implement filtering and pagination**

Support `status`, `low_confidence`, `reason`, `year`, `paper`, `manual`, `q`, `page`, and `page_size`. Sort by year descending, paper, then path. Clamp page size to `1..100`, default `36`.

- [ ] **Step 5: Implement detector refresh**

Run:

```text
go run tools/typeset/auto_image_layout.go -root <root> \
  -output tmp/manual_crop/generated_image_layout.tex \
  -report tmp/manual_crop/report.tsv
```

Capture stdout/stderr, omit `-crop-in-place`, and atomically publish a newly parsed catalog only after the command and parse both succeed.

- [ ] **Step 6: Verify GREEN**

Run: `go test ./tools/crop/manualcrop -run 'TestCatalog|TestSandbox' -count=1`

Expected: PASS.

---

### Task 3: Manual Layout Selection and Atomic Mapping Store

**Files:**
- Create: `tools/crop/manualcrop/layout.go`
- Create: `tools/crop/manualcrop/layout_test.go`
- Create: `tools/crop/manual_image_layout.tex`
- Modify: `styles.tex`

**Interfaces:**
- Produces: `LayoutStore.Get(path string)`, `LayoutStore.Set(path string, widthCM float64)`, `LayoutStore.Delete(path string)`, `ChooseWidthCM(record ImageRecord, requested float64, crop cropcore.Box) float64`.

- [ ] **Step 1: Write failing mapping tests**

Assert requested width wins, then prior manual width, detector width, explicit TeX width, and natural crop width. Assert serialized declarations are path-sorted and exactly:

```tex
\FigureLayoutDeclare{img/2024/paper/q1.png}{6.4cm}{0bp 0bp 0bp 0bp}
```

- [ ] **Step 2: Verify RED**

Run: `go test ./tools/crop/manualcrop -run 'TestLayout|TestChooseWidth' -count=1`

Expected: FAIL because the layout store is missing.

- [ ] **Step 3: Implement layout parsing and atomic sorted writes**

Reject non-finite and non-positive widths. Write a same-directory temporary file, `Sync`, `Chmod` to the previous mode, rename, and sync the parent directory.

- [ ] **Step 4: Load manual mappings after generated mappings**

Add this immediately after the existing generated layout input in `styles.tex`:

```tex
\InputIfFileExists{tools/crop/manual_image_layout.tex}{}{}
```

- [ ] **Step 5: Verify GREEN**

Run: `go test ./tools/crop/manualcrop -run 'TestLayout|TestChooseWidth' -count=1`

Expected: PASS.

---

### Task 4: Transactional Crop, History, Rollback, and Undo

**Files:**
- Create: `tools/crop/manualcrop/store.go`
- Create: `tools/crop/manualcrop/store_test.go`

**Interfaces:**
- Produces: `ImageStore.Crop(ctx, record, CropCommand) (MutationResult, error)`, `ImageStore.Undo(ctx, record, baseHash) (MutationResult, error)`, and stable errors `ErrConflict`, `ErrInvalidBox`, `ErrNoHistory`.
- Consumes: `cropcore.Crop`, `LayoutStore`, and catalog records.

- [ ] **Step 1: Write failing transactional tests**

Create a patterned PNG fixture. Assert a `5×4` crop changes dimensions, writes one backup and zero-trim mapping, and undo restores the exact original SHA-256 and previous mapping. Inject a layout-write failure and assert the image hash is rolled back.

- [ ] **Step 2: Verify RED**

Run: `go test ./tools/crop/manualcrop -run 'TestImageStore' -count=1`

Expected: FAIL because `ImageStore` is missing.

- [ ] **Step 3: Implement format-preserving atomic image writes**

Decode PNG/JPEG with the standard library. Encode PNG losslessly and JPEG at quality 100. Treat a full-image box as `ErrNoChange` without rewriting bytes. Preserve the current file mode.

- [ ] **Step 4: Implement history metadata and ten-version retention**

Store the exact original image plus JSON metadata containing relative path, SHA-256, dimensions, prior mapping, and timestamp. Prune only after a successful transaction.

- [ ] **Step 5: Implement undo and rollback**

Undo restores the newest exact image bytes and prior mapping atomically. On any mapping failure after image replacement, restore the just-created backup before returning the error.

- [ ] **Step 6: Verify GREEN**

Run: `go test ./tools/crop/manualcrop -run 'TestImageStore' -count=1`

Expected: PASS.

---

### Task 5: HTTP API and Localhost Security

**Files:**
- Create: `tools/crop/manualcrop/server.go`
- Create: `tools/crop/manualcrop/server_test.go`
- Create: `tools/crop/manualcrop/main.go`

**Interfaces:**
- Produces the API defined in the design and an executable command with `-root`, `-addr`, and `-open` flags.

- [ ] **Step 1: Write failing API tests**

With `httptest`, assert catalog JSON filtering, image byte serving, a successful crop, `409` on stale hash, `400` on invalid box, `404` on unknown ID, and `403` for a write request with a foreign `Origin`.

- [ ] **Step 2: Verify RED**

Run: `go test ./tools/crop/manualcrop -run 'TestAPI|TestLocalWriteGuard' -count=1`

Expected: FAIL because the handlers do not exist.

- [ ] **Step 3: Implement handlers and stable JSON errors**

Use `{ "error": { "code": "conflict", "message": "图片已变化，请刷新后重试" } }`. Limit JSON request bodies to 64 KiB. Set `Cache-Control: no-store` on catalog and mutation responses and an ETag based on image SHA-256 on image responses.

- [ ] **Step 4: Implement startup and rescan state**

Start listening before the detector completes. Run one refresh at a time; catalog responses include `scanning` and the last scan error. `POST /api/rescan` starts a background refresh and returns `202`.

- [ ] **Step 5: Verify GREEN**

Run: `go test ./tools/crop/manualcrop -count=1`

Expected: PASS.

---

### Task 6: Pure Frontend State and Coordinate Math

**Files:**
- Create: `tools/crop/manualcrop/frontend/app.js`
- Create: `tools/crop/manualcrop/frontend/app.test.js`

**Interfaces:**
- Produces: `clampBox`, `normalizeBox`, `screenToImage`, `moveBox`, `nextLowConfidence`, and browser controller functions.

- [ ] **Step 1: Write failing Node tests**

```js
test('screenToImage respects canvas scale and image offset', () => {
  assert.deepEqual(screenToImage({x: 210, y: 120}, {x: 10, y: 20, scale: 2}), {x: 100, y: 50});
});
```

Also test reversed drag normalization, clamping, one/ten-pixel keyboard movement, and next-low-confidence navigation.

- [ ] **Step 2: Verify RED**

Run: `node --test tools/crop/manualcrop/frontend/app.test.js`

Expected: FAIL because the functions are missing.

- [ ] **Step 3: Implement pure functions without DOM dependencies**

Export through CommonJS when `module.exports` exists and attach the same functions to browser code otherwise.

- [ ] **Step 4: Verify GREEN**

Run: `node --test tools/crop/manualcrop/frontend/app.test.js`

Expected: PASS.

---

### Task 7: Three-Pane Crop Workbench

**Files:**
- Create: `tools/crop/manualcrop/frontend/index.html`
- Create: `tools/crop/manualcrop/frontend/app.css`
- Modify: `tools/crop/manualcrop/frontend/app.js`

**Interfaces:**
- Consumes the Task 5 API and Task 6 coordinate functions.

- [ ] **Step 1: Add a failing DOM-contract smoke test**

Read `index.html` in a Go test and assert unique elements `filters`, `catalog`, `cropCanvas`, `cropPreview`, `saveCrop`, `undoCrop`, and `scanStatus` exist. Verify the embedded filesystem contains all three frontend assets.

- [ ] **Step 2: Verify RED**

Run: `go test ./tools/crop/manualcrop -run 'TestFrontendContract' -count=1`

Expected: FAIL because the HTML and embedded assets are missing.

- [ ] **Step 3: Build the interface**

Implement the approved deep-gray drafting workbench, accessible labeled controls, status chips, server-side filters, paginated thumbnail cards, full-resolution canvas, eight resize handles, dimmed outside mask, live crop metrics, width input, preview, save, undo, refresh, and Chinese error toasts.

- [ ] **Step 4: Add pointer and keyboard interactions**

Support drag-to-create, drag-to-move, handle resize, wheel zoom, middle/space drag pan, Arrow/Shift+Arrow movement, Enter save, Escape cancel, R reset, and Z undo. Disable save for invalid/full-image boxes or stale catalog state.

- [ ] **Step 5: Verify GREEN and accessibility basics**

Run:

```bash
node --test tools/crop/manualcrop/frontend/app.test.js
go test ./tools/crop/manualcrop -run 'TestFrontendContract' -count=1
```

Expected: PASS. Confirm every form control has a label and every button has visible text or `aria-label`.

---

### Task 8: Build Integration, Documentation, and End-to-End Verification

**Files:**
- Modify: `Makefile`
- Create: `tools/crop/manualcrop/README.md`
- Modify: `.gitignore`

**Interfaces:**
- Produces: `make crop-ui`.

- [ ] **Step 1: Add the build target and usage documentation**

```make
.PHONY: crop-ui
crop-ui:
	go run ./tools/crop/manualcrop -root . -addr 127.0.0.1:8766 -open
```

Document filters, crop coordinates, backups, undo, JPEG warning, manual mapping priority, and shutdown/temporary-history cleanup.

- [ ] **Step 2: Run focused tests**

```bash
go test ./tools/crop/internal/cropcore ./tools/crop/manualcrop -count=1
go test tools/crop/crop_grid.go tools/crop/crop_grid_test.go -count=1
node --test tools/crop/manualcrop/frontend/app.test.js
```

- [ ] **Step 3: Run existing automatic-layout regressions**

```bash
/home/lenovo/.local/share/gaokao-image-label-venv/bin/python -m unittest tools.typeset.test_image_label_detector -v
go test tools/typeset/auto_image_layout.go tools/typeset/auto_image_layout_test.go -count=1
```

- [ ] **Step 4: Run a temporary-image API end-to-end test**

Start the service against a fixture repository under `tmp/manual_crop_e2e/`, request the filtered catalog, crop a patterned PNG, verify dimensions and zero-trim declaration, undo, and verify the original SHA-256. Stop the server and delete the fixture directory.

- [ ] **Step 5: Browser smoke test**

Start `make crop-ui`, confirm the list appears after scanning, low-confidence filtering works, canvas coordinates track zoom/pan, save confirmation is enabled only for a valid box, and desktop/narrow layouts remain usable. Do not save a real image during smoke testing.

- [ ] **Step 6: Final repository checks**

```bash
git diff --check
git status --short
git ls-files -ci --exclude-from=.gitignore
```

Expected: no whitespace errors, no ignored tracked files, no test fixtures or server processes left running, and no real image changes caused by this feature's verification.
