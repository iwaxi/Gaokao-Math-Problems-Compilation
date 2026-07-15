# Compilation-answer build experiments

All commands run from the repository root. Outputs stay under `tmp/answerbuild/`; repository TeX sources and the root PDF are not modified.

## Recommended build

```bash
go run ./tools/answerbuild build
```

This performs two XeLaTeX `-no-pdf` passes and one final `xdvipdfmx -z 3` conversion. The job name is isolated from root auxiliary files. Output: `tmp/answerbuild/build/Compilation-answer-fast.pdf`.

## Frozen input

Create a frozen source snapshot and run the source-neutral two-pass build:

```bash
go run ./tools/answerbuild cold \
  -out tmp/answerbuild/cold \
  -snapshot tmp/answerbuild/input
```

Reuse the same snapshot for comparable runs:

```bash
go run ./tools/answerbuild cold \
  -out tmp/answerbuild/cold \
  -snapshot tmp/answerbuild/input \
  -reuse-snapshot
```

## Variants

```bash
# XeLaTeX converts a PDF after both passes.
go run ./tools/answerbuild direct-pdf \
  -out tmp/answerbuild/direct-pdf \
  -snapshot tmp/answerbuild/input

# First pass uses graphicx draft mode; second pass is normal.
go run ./tools/answerbuild draft-first \
  -out tmp/answerbuild/draft-first \
  -snapshot tmp/answerbuild/input

# Generated TOC skeleton control.
go run ./tools/answerbuild skeleton \
  -out tmp/answerbuild/skeleton \
  -snapshot tmp/answerbuild/input

# Two parallel year waves, then front matter and PDF merge.
go run ./tools/answerbuild parallel \
  -out tmp/answerbuild/parallel \
  -snapshot tmp/answerbuild/input \
  -jobs 8

# Temporary year-level include variant.
go run ./tools/answerbuild include \
  -out tmp/answerbuild/include \
  -snapshot tmp/answerbuild/input
```

## Validation and report

```bash
go run ./tools/answerbuild validate \
  -reference tmp/answerbuild/cold/answer-cold.pdf \
  -candidate tmp/answerbuild/direct-pdf/answer-direct.pdf \
  -name direct-pdf \
  -out tmp/answerbuild/validation

go run ./tools/answerbuild report -root tmp/answerbuild
```

Validation compares page count, full extracted text, front matter, deterministic sample pages, and every page whose extracted text differs. A candidate with any layout or text mismatch is invalid regardless of speed.

Measured on the frozen 3726-page input, compression level 3 converted the same XDV in 13.56 seconds versus 67.31 seconds at level 9. The PDF grew from 94.1 MiB to 103.7 MiB and passed text and render validation.

Year-parallel and year-level `\include` variants are experiment-only. Parallel output changed 13 rendered pages because document state leaks across year boundaries. `\include` reordered year headings in the TOC through separate auxiliary files. Neither variant is recommended.
