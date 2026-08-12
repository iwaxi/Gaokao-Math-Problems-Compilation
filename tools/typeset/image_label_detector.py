#!/usr/bin/env python3
"""Generate bitmap trim/width mappings from measured body-label ink height.

Tesseract text is used only long enough to classify a bounding box as CJK,
Latin, or numeric. Recognized strings are never stored in output records.
"""

from __future__ import annotations

import argparse
import csv
import json
import math
import os
import re
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from dataclasses import asdict, dataclass
from pathlib import Path
from statistics import median
from typing import Iterable, Sequence

import cv2
import numpy as np


BITMAP_RE = re.compile(
    r"\\(?:bitmapinclude|bitmapfigure)\s*(?:\[([^\]]*)\])?\s*\{([^{}]+)\}",
    re.DOTALL,
)
PT_PER_CM = 72.27 / 2.54
MIN_SOURCE_LABEL_PX = 12.0
MAX_LABEL_SHORT_SIDE_FRACTION = 0.20
# A rotated dimension annotation is usually a narrow OCR word box.  It must
# not become the size reference for horizontal CJK body labels.
ROTATED_CJK_ASPECT_LIMIT = 0.70
MAX_CV_FALLBACK_WIDTH_CM = 10.0
MAX_SINGLE_OCR_WORD_ASPECT = 6.0
CJK_MAIN_CLUSTER_MIN_HEIGHT_RATIO = 0.75
DEFAULT_TESS_ROOT = Path.home() / ".local/opt/tesseract-5.3.4"


class LowConfidence(RuntimeError):
    pass


@dataclass(frozen=True)
class TextBox:
    left: float
    top: float
    width: float
    height: float
    confidence: float
    text_class: str


@dataclass
class Detection:
    path: str
    status: str
    reason: str = ""
    width_px: int = 0
    height_px: int = 0
    content_box: str = "-"
    label_px: float = 0.0
    label_class: str = ""
    target_ink_pt: float = 0.0
    confidence: str = ""
    ocr_count: int = 0
    cv_count: int = 0
    detector_delta: float = 0.0
    width_cm: float = 0.0
    density_x: float = 72.0
    density_y: float = 72.0
    trim: str = ""
    cropped: bool = False


def classify_text(text: str) -> str:
    if any("\u3400" <= char <= "\u9fff" for char in text):
        return "cjk"
    uppercase = sum(char.isalpha() and char.isupper() and ord(char) < 0x300 for char in text)
    lowercase = sum(char.isalpha() and char.islower() and ord(char) < 0x300 for char in text)
    latin = uppercase + lowercase
    digits = sum(char.isdigit() for char in text)
    if digits > latin:
        return "digit"
    if uppercase and not lowercase:
        return "latin_upper"
    if lowercase and not uppercase:
        return "latin_lower"
    if latin:
        return "latin"
    if digits:
        return "digit"
    return ""


def parse_tesseract_tsv(tsv: str, scale: float, min_confidence: float = 20) -> list[TextBox]:
    boxes: list[TextBox] = []
    rows = csv.DictReader(tsv.splitlines(), delimiter="\t")
    for row in rows:
        try:
            if int(row.get("level", "0")) != 5:
                continue
            confidence = float(row.get("conf", "-1"))
            raw_text = (row.get("text", "") or "").strip()
            # Isolated upper-case point labels (A/B/C/D/P, etc.) are diagram
            # annotations, not body-size samples.  Treating one as the target
            # label height can inflate an otherwise small figure to page scale.
            if re.fullmatch(r"[A-Z]", raw_text):
                continue
            text_class = classify_text(row.get("text", ""))
            height = float(row.get("height", "0")) / scale
            width = float(row.get("width", "0")) / scale
            if confidence < min_confidence or not text_class or height <= 0 or width <= 0:
                continue
            boxes.append(
                TextBox(
                    left=float(row.get("left", "0")) / scale,
                    top=float(row.get("top", "0")) / scale,
                    width=width,
                    height=height,
                    confidence=confidence,
                    text_class=text_class,
                )
            )
        except (TypeError, ValueError):
            continue
    return boxes


def filter_plausible_ocr_boxes(
    boxes: Sequence[TextBox],
    image_width: int,
    image_height: int,
) -> list[TextBox]:
    """Remove line-art hallucinations and labels too small for clean enlargement."""
    maximum_height = min(image_width, image_height) * MAX_LABEL_SHORT_SIDE_FRACTION
    plausible = [
        box
        for box in boxes
        if MIN_SOURCE_LABEL_PX <= box.height <= maximum_height
    ]
    # Tesseract can classify rotated mathematical dimension labels as CJK.
    # Their tall/narrow word boxes are directionally unlike horizontal body
    # labels (正视图/侧视图/俯视图), so exclude them from the label-size pool.
    return [
        box
        for box in plausible
        if not (
            box.text_class == "cjk"
            and box.width / max(box.height, 1.0) < ROTATED_CJK_ASPECT_LIMIT
        )
    ]


def _cluster_values(values: Sequence[float], tolerance: float = 0.15) -> list[list[float]]:
    clusters: list[list[float]] = []
    for value in sorted(value for value in values if value > 0):
        if not clusters:
            clusters.append([value])
            continue
        center = median(clusters[-1])
        if abs(value - center) / max(center, 1.0) <= tolerance:
            clusters[-1].append(value)
        else:
            clusters.append([value])
    return clusters


def _main_cluster(values: Sequence[float], min_count: int = 2) -> list[float]:
    all_clusters = _cluster_values(values)
    clusters = [cluster for cluster in all_clusters if len(cluster) >= min_count]
    if clusters:
        # Any reasonably supported repeated group is a main-size candidate;
        # among those candidates, prefer the larger ink height.  This keeps a
        # taller body-label group ahead of isolated x/y coordinate labels,
        # while the min-count gate excludes a single abnormal title.
        max_support = max(len(cluster) for cluster in clusters)
        support_floor = max(min_count, math.ceil(max_support * 0.25))
        eligible = [cluster for cluster in clusters if len(cluster) >= support_floor]
        if eligible:
            return max(eligible, key=lambda cluster: median(cluster))
        return max(clusters, key=lambda cluster: (len(cluster), median(cluster)))

    # No repeated height exists.  Use the robust central cluster only when
    # there is enough overall support; otherwise fail explicitly so callers
    # can retain a reliable content-bbox trim-only mapping.
    if not all_clusters:
        raise LowConfidence("no_repeated_label_height")
    central = all_clusters[len(all_clusters) // 2]
    if len(values) >= 3 and len(central) >= 1:
        return central
    raise LowConfidence("no_repeated_label_height")


def _ocr_main_cluster(boxes: Sequence[TextBox]) -> tuple[list[float], str]:
    """Select a stable word-height cluster, preferring plausible CJK labels.

    OCR classes are useful metadata, not report content.  A repeated CJK
    cluster is preferred because electronic diagrams commonly contain several
    horizontal Chinese view labels.  It must still be comparable in height to
    the main cluster across all classes: OCR fragments misclassified as CJK
    must not override a larger repeated Latin point-label group.
    """
    grouped: dict[str, list[float]] = {}
    for box in boxes:
        grouped.setdefault(box.text_class, []).append(box.height)

    heights = [box.height for box in boxes]
    all_cluster = _main_cluster(heights)
    cjk_values = grouped.get("cjk", [])
    if cjk_values:
        try:
            cluster = _main_cluster(cjk_values)
            if (
                len(cluster) >= 2
                and median(cluster)
                >= CJK_MAIN_CLUSTER_MIN_HEIGHT_RATIO * median(all_cluster)
            ):
                return cluster, "cjk"
        except LowConfidence:
            pass

    return all_cluster, ""


def fuse_height(
    ocr_heights: Sequence[float],
    cv_heights: Sequence[float],
    ocr_boxes: Sequence[TextBox] | None = None,
) -> tuple[float, str]:
    if ocr_boxes is not None:
        ocr_cluster, _ = _ocr_main_cluster(ocr_boxes)
    else:
        ocr_cluster = _main_cluster(ocr_heights)
    ocr_height = float(median(ocr_cluster))
    matching_cv = [height for height in cv_heights if abs(height - ocr_height) / ocr_height <= 0.15]
    if len(matching_cv) < 2:
        cv_cluster = _main_cluster(cv_heights)
        cv_height = float(median(cv_cluster))
        raise LowConfidence(f"detector_disagreement:{ocr_height:.2f}:{cv_height:.2f}")
    cv_height = float(median(matching_cv))
    delta = abs(cv_height - ocr_height) / ocr_height
    if delta > 0.15:
        raise LowConfidence(f"detector_disagreement:{ocr_height:.2f}:{cv_height:.2f}")
    return (ocr_height + cv_height) / 2, "high"


def recommended_width_cm(content_width_px: int, label_height_px: float, target_ink_pt: float) -> float:
    if content_width_px <= 0 or label_height_px <= 0 or target_ink_pt <= 0:
        return 0.0
    return round(content_width_px * target_ink_pt / label_height_px / PT_PER_CM, 1)


def _long_line_mask(ink: np.ndarray) -> np.ndarray:
    height, width = ink.shape
    horizontal = cv2.morphologyEx(
        ink,
        cv2.MORPH_OPEN,
        cv2.getStructuringElement(cv2.MORPH_RECT, (max(20, width // 10), 1)),
    )
    vertical = cv2.morphologyEx(
        ink,
        cv2.MORPH_OPEN,
        cv2.getStructuringElement(cv2.MORPH_RECT, (1, max(20, height // 10))),
    )
    lines = cv2.bitwise_or(horizontal, vertical)
    return cv2.dilate(lines, np.ones((3, 3), dtype=np.uint8))


def detect_cv_text_heights(ink: np.ndarray, seed_height: float) -> list[float]:
    if ink.ndim != 2 or seed_height <= 0:
        return []
    cleaned = cv2.bitwise_and(ink, cv2.bitwise_not(_long_line_mask(ink)))
    gap = max(2, int(round(seed_height * 0.45)))
    joined = cv2.morphologyEx(
        cleaned,
        cv2.MORPH_CLOSE,
        cv2.getStructuringElement(cv2.MORPH_RECT, (gap, 1)),
    )
    count, _, stats, _ = cv2.connectedComponentsWithStats((joined > 0).astype(np.uint8), 8)
    heights: list[float] = []
    for index in range(1, count):
        x, y, width, height, area = (int(value) for value in stats[index])
        if height < seed_height * 0.70 or height > seed_height * 1.60:
            continue
        if width < 2 or width > height * 14 or area < 6:
            continue
        source_fill = cv2.countNonZero(cleaned[y : y + height, x : x + width]) / max(1, width * height)
        if 0.035 <= source_fill <= 0.90:
            heights.append(float(height))
    return heights


def _cv_fallback_height(ink: np.ndarray, seed_height: float) -> tuple[float, list[float]]:
    """Recover a sparse Latin-label height when OCR misses clean line art.

    This is deliberately conservative: require at least three CV components
    and a repeated height cluster.  A single component or an irregular graph
    therefore remains trim-only instead of being stretched to a full line.
    """
    heights = detect_cv_text_heights(ink, seed_height)
    cluster = _main_cluster(heights, min_count=3)
    if len(cluster) < 3:
        raise LowConfidence("no_repeated_label_height")
    return float(median(cluster)), heights


def _ocr_single_candidate(
    boxes: Sequence[TextBox],
    ink: np.ndarray,
) -> tuple[TextBox, float, list[float]]:
    """Choose one plausible OCR word when no repeated OCR height exists.

    The largest box is only eligible when it is word-like (not an entire
    sentence/diagram) and has at least one matching CV component.  This keeps
    sparse diagrams mappable without allowing a giant OCR hallucination to
    determine full-line width.
    """
    candidates = sorted(
        (
            box
            for box in boxes
            if box.width / max(box.height, 1.0) <= MAX_SINGLE_OCR_WORD_ASPECT
        ),
        key=lambda box: box.height,
        reverse=True,
    )
    for box in candidates:
        cv_heights = detect_cv_text_heights(ink, box.height)
        matching = [height for height in cv_heights if abs(height - box.height) / box.height <= 0.20]
        if matching:
            return box, float(median(matching)), matching
    if candidates:
        # A single clean word can survive OCR while CV misses its thin glyphs.
        # The aspect-ratio and downstream 10 cm cap still guard this path.
        return candidates[0], candidates[0].height, []
    raise LowConfidence("no_repeated_label_height")


def _rough_seed_height(ink: np.ndarray) -> float:
    cleaned = cv2.bitwise_and(ink, cv2.bitwise_not(_long_line_mask(ink)))
    count, _, stats, _ = cv2.connectedComponentsWithStats((cleaned > 0).astype(np.uint8), 8)
    short = min(ink.shape)
    values: list[float] = []
    for index in range(1, count):
        _, _, width, height, area = (int(value) for value in stats[index])
        if area < 8 or height < 5 or height > short * 0.18 or width < 2:
            continue
        if width > height * 5 or height > width * 8:
            continue
        fill = area / max(1, width * height)
        if 0.04 <= fill <= 0.88:
            values.append(float(height))
    try:
        return float(median(_main_cluster(values)))
    except LowConfidence:
        return max(8.0, short * 0.035)


def _content_bounds(ink: np.ndarray, padding: int) -> tuple[int, int, int, int]:
    count, _, stats, _ = cv2.connectedComponentsWithStats((ink > 0).astype(np.uint8), 8)
    boxes = []
    for index in range(1, count):
        x, y, width, height, area = (int(value) for value in stats[index])
        if area < 4 and width < 3 and height < 3:
            continue
        boxes.append((x, y, x + width, y + height))
    if not boxes:
        raise LowConfidence("blank_image")
    height, width = ink.shape
    return (
        max(0, min(box[0] for box in boxes) - padding),
        max(0, min(box[1] for box in boxes) - padding),
        min(width, max(box[2] for box in boxes) + padding),
        min(height, max(box[3] for box in boxes) + padding),
    )


def _load_image(path: Path) -> tuple[np.ndarray, np.ndarray]:
    image = cv2.imread(str(path), cv2.IMREAD_UNCHANGED)
    if image is None:
        raise LowConfidence("decode_error")
    if image.ndim == 2:
        bgr = cv2.cvtColor(image, cv2.COLOR_GRAY2BGR)
    elif image.shape[2] == 4:
        alpha = image[:, :, 3:4].astype(np.float32) / 255.0
        bgr = (image[:, :, :3].astype(np.float32) * alpha + 255.0 * (1.0 - alpha)).astype(np.uint8)
    else:
        bgr = image[:, :, :3]
    gray = cv2.cvtColor(bgr, cv2.COLOR_BGR2GRAY)
    ink = np.where(gray < 245, 255, 0).astype(np.uint8)
    return bgr, ink


def _crop_raster_in_place(
    path: Path,
    box: tuple[int, int, int, int],
) -> tuple[int, int, bool]:
    source = cv2.imread(str(path), cv2.IMREAD_UNCHANGED)
    if source is None:
        raise LowConfidence("crop_decode_error")
    height, width = source.shape[:2]
    x1, y1, x2, y2 = box
    if not (0 <= x1 < x2 <= width and 0 <= y1 < y2 <= height):
        raise LowConfidence("crop_box_out_of_bounds")
    cropped = source[y1:y2, x1:x2]
    cropped_height, cropped_width = cropped.shape[:2]
    if (x1, y1, x2, y2) == (0, 0, width, height):
        return cropped_width, cropped_height, False

    suffix = path.suffix.lower()
    if suffix == ".png":
        parameters = [cv2.IMWRITE_PNG_COMPRESSION, 9]
    elif suffix in {".jpg", ".jpeg"}:
        parameters = [cv2.IMWRITE_JPEG_QUALITY, 100]
    else:
        raise LowConfidence("crop_unsupported_raster_format")
    encoded, payload = cv2.imencode(suffix, cropped, parameters)
    if not encoded:
        raise LowConfidence("crop_encode_error")

    mode = stat.S_IMODE(path.stat().st_mode)
    temporary: Path | None = None
    try:
        with tempfile.NamedTemporaryFile(
            mode="wb",
            prefix=f".{path.name}.",
            suffix=suffix,
            dir=path.parent,
            delete=False,
        ) as handle:
            temporary = Path(handle.name)
            handle.write(payload.tobytes())
            handle.flush()
            os.fsync(handle.fileno())
        os.chmod(temporary, mode)
        os.replace(temporary, path)
    finally:
        if temporary is not None and temporary.exists():
            temporary.unlink()
    return cropped_width, cropped_height, True


def _electronic_line_art(bgr: np.ndarray, ink: np.ndarray) -> None:
    white_fraction = float(np.count_nonzero(np.all(bgr >= 245, axis=2))) / bgr.shape[0] / bgr.shape[1]
    channel_range = bgr.max(axis=2).astype(np.int16) - bgr.min(axis=2).astype(np.int16)
    color_fraction = float(np.count_nonzero(channel_range > 14)) / bgr.shape[0] / bgr.shape[1]
    if white_fraction < 0.60:
        raise LowConfidence("nonuniform_or_photographic_background")
    if color_fraction > 0.08:
        raise LowConfidence("photographic_color_variation")
    if cv2.countNonZero(ink) == 0:
        raise LowConfidence("blank_image")


def _resolve_tesseract() -> tuple[str, dict[str, str]]:
    explicit = os.environ.get("TESSERACT_BIN")
    binary = Path(explicit) if explicit else None
    if binary is None or not binary.is_file():
        found = shutil.which("tesseract")
        binary = Path(found) if found else DEFAULT_TESS_ROOT / "usr/bin/tesseract"
    if not binary.is_file():
        raise RuntimeError("tesseract_not_found")
    env = os.environ.copy()
    local_lib = DEFAULT_TESS_ROOT / "usr/lib/x86_64-linux-gnu"
    local_data = DEFAULT_TESS_ROOT / "usr/share/tesseract-ocr/5/tessdata"
    if local_lib.is_dir():
        env["LD_LIBRARY_PATH"] = str(local_lib) + (
            ":" + env["LD_LIBRARY_PATH"] if env.get("LD_LIBRARY_PATH") else ""
        )
    if local_data.is_dir():
        env["TESSDATA_PREFIX"] = str(local_data)
    return str(binary), env


def _run_tesseract(image: np.ndarray, rough_height: float) -> list[TextBox]:
    scale = min(4.0, max(1.0, 34.0 / max(rough_height, 1.0)))
    if scale != 1.0:
        image = cv2.resize(image, None, fx=scale, fy=scale, interpolation=cv2.INTER_CUBIC)
    ok, encoded = cv2.imencode(".png", image)
    if not ok:
        raise LowConfidence("png_encode_error")
    binary, env = _resolve_tesseract()
    process = subprocess.run(
        [binary, "stdin", "stdout", "--dpi", "300", "-l", "chi_sim+eng", "--psm", "11", "tsv"],
        input=encoded.tobytes(),
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        env=env,
        timeout=45,
        check=False,
    )
    if process.returncode != 0:
        raise LowConfidence(f"tesseract_exit_{process.returncode}")
    return parse_tesseract_tsv(process.stdout.decode("utf-8", errors="replace"), scale)


def _label_class(boxes: Sequence[TextBox], label_height: float) -> str:
    scores = {"cjk": 0.0, "latin_upper": 0.0, "latin_lower": 0.0, "latin": 0.0, "digit": 0.0}
    for box in boxes:
        if abs(box.height - label_height) / max(label_height, 1.0) <= 0.20:
            scores.setdefault(box.text_class, 0.0)
            scores[box.text_class] += max(1.0, box.confidence)
    category = max(scores, key=scores.get)
    if scores[category] <= 0:
        raise LowConfidence("label_class_unknown")
    return category


def _target_key(category: str, targets: dict[str, float]) -> str:
    """Map detailed OCR classes onto the calibrated target family."""
    if category in targets:
        return category
    if category.startswith("latin_") and "latin" in targets:
        return "latin"
    raise KeyError(category)


def _pixel_density(path: Path) -> tuple[float, float]:
    data = path.read_bytes()
    if data.startswith(b"\x89PNG\r\n\x1a\n"):
        offset = 8
        while offset + 12 <= len(data):
            length = struct.unpack(">I", data[offset : offset + 4])[0]
            kind = data[offset + 4 : offset + 8]
            payload = data[offset + 8 : offset + 8 + length]
            if kind == b"pHYs" and len(payload) == 9 and payload[8] == 1:
                x, y = struct.unpack(">II", payload[:8])
                if x and y:
                    return x * 0.0254, y * 0.0254
            offset += 12 + length
    if data.startswith(b"\xff\xd8"):
        offset = 2
        while offset + 4 < len(data):
            if data[offset] != 0xFF:
                offset += 1
                continue
            marker = data[offset + 1]
            if marker in (0xD9, 0xDA):
                break
            length = struct.unpack(">H", data[offset + 2 : offset + 4])[0]
            payload = data[offset + 4 : offset + 2 + length]
            if marker == 0xE0 and payload.startswith(b"JFIF\x00") and len(payload) >= 12:
                units, x, y = payload[7], *struct.unpack(">HH", payload[8:12])
                if units == 1 and x and y:
                    return float(x), float(y)
                if units == 2 and x and y:
                    return x * 2.54, y * 2.54
            offset += 2 + length
    return 72.0, 72.0


def _format_bp(value: float) -> str:
    if abs(value) < 0.0005:
        return "0bp"
    return f"{value:.3f}".rstrip("0").rstrip(".") + "bp"


def _trim_spec(box: tuple[int, int, int, int], width: int, height: int, dx: float, dy: float) -> str:
    x1, y1, x2, y2 = box
    return " ".join(
        [
            _format_bp(x1 * 72 / dx),
            _format_bp((height - y2) * 72 / dy),
            _format_bp((width - x2) * 72 / dx),
            _format_bp(y1 * 72 / dy),
        ]
    )


def analyze_path(
    root: Path,
    relative: str,
    targets: dict[str, float],
    padding: int,
    crop_in_place: bool = False,
) -> Detection:
    result = Detection(path=relative, status="skipped")
    trim_ready = False
    path = root / relative
    try:
        bgr, ink = _load_image(path)
        result.height_px, result.width_px = ink.shape
        _electronic_line_art(bgr, ink)
        box = _content_bounds(ink, padding)
        x1, y1, x2, y2 = box
        result.content_box = f"{x1},{y1},{x2},{y2}"
        density_x, density_y = _pixel_density(path)
        result.density_x, result.density_y = density_x, density_y
        result.trim = _trim_spec(box, result.width_px, result.height_px, density_x, density_y)
        trim_ready = True
        crop_bgr = bgr[y1:y2, x1:x2]
        crop_ink = ink[y1:y2, x1:x2]
        rough = _rough_seed_height(crop_ink)
        try:
            boxes = _run_tesseract(crop_bgr, rough)
        except (LowConfidence, subprocess.TimeoutExpired):
            # Treat OCR timeout like an OCR miss and let the conservative CV
            # fallback decide whether repeated label evidence is sufficient.
            boxes = []
        if boxes:
            boxes = filter_plausible_ocr_boxes(boxes, x2 - x1, y2 - y1)
        if boxes:
            ocr_heights = [box.height for box in boxes]
            try:
                ocr_cluster, _ = _ocr_main_cluster(boxes)
                ocr_seed = float(median(ocr_cluster))
                cv_heights = detect_cv_text_heights(crop_ink, ocr_seed)
                label_height, confidence = fuse_height(ocr_heights, cv_heights, boxes)
                category = _label_class(boxes, label_height)
                ocr_count = len(ocr_heights)
                selected_ocr = float(median(ocr_cluster))
                matching_cv = [height for height in cv_heights if abs(height - label_height) / label_height <= 0.20]
                detector_delta = round(
                    abs(median(matching_cv) - selected_ocr) / max(1.0, selected_ocr),
                    4,
                )
            except LowConfidence:
                # No repeated OCR heights: choose one word-like larger box
                # only when CV independently confirms its scale.
                candidate, label_height, matching_cv = _ocr_single_candidate(boxes, crop_ink)
                cv_heights = detect_cv_text_heights(crop_ink, candidate.height)
                category = candidate.text_class
                confidence = "medium"
                ocr_count = len(ocr_heights)
                detector_delta = round(
                    abs(label_height - candidate.height) / max(1.0, candidate.height),
                    4,
                )
        else:
            # A sparse clean line drawing may contain only isolated italic
            # point labels (A/B/C/D), which Tesseract can miss entirely.
            # Repeated CV text components provide a safe secondary signal;
            # without that evidence we preserve trim-only behavior.
            label_height, cv_heights = _cv_fallback_height(crop_ink, rough)
            category = "latin" if "latin" in targets else next(iter(targets), "")
            if not category:
                raise LowConfidence("label_class_unknown")
            confidence = "medium"
            ocr_count = 0
            matching_cv = [height for height in cv_heights if abs(height - label_height) / label_height <= 0.20]
            detector_delta = 0.0
        target = float(targets[_target_key(category, targets)])
        width_cm = recommended_width_cm(x2 - x1, label_height, target)
        if width_cm <= 0:
            raise LowConfidence("invalid_recommended_width")
        if confidence == "medium" and width_cm > MAX_CV_FALLBACK_WIDTH_CM:
            raise LowConfidence("cv_fallback_width_exceeds_safe_limit")
        if width_cm > 16.0:
            raise LowConfidence("label_scale_exceeds_text_block")
        matching_cv = [height for height in cv_heights if abs(height - label_height) / label_height <= 0.20]
        result.status = "mapped"
        result.label_px = round(label_height, 3)
        result.label_class = category
        result.target_ink_pt = round(target, 3)
        result.confidence = confidence
        result.ocr_count = ocr_count
        result.cv_count = len(matching_cv)
        result.detector_delta = detector_delta
        result.width_cm = width_cm
        if crop_in_place:
            cropped_width, cropped_height, changed = _crop_raster_in_place(path, box)
            result.width_px = cropped_width
            result.height_px = cropped_height
            result.content_box = f"0,0,{cropped_width},{cropped_height}"
            result.trim = "0bp 0bp 0bp 0bp"
            result.cropped = changed
    except (KeyError, LowConfidence, RuntimeError, subprocess.TimeoutExpired) as error:
        result.reason = str(error)
        if trim_ready:
            result.status = "trim-only"
    return result


def _calibration_ink_height(image_path: Path) -> int:
    _, ink = _load_image(image_path)
    x1, y1, x2, y2 = _content_bounds(ink, 0)
    return y2 - y1


def calibrate(root: Path, output: Path, dpi: int = 600) -> dict[str, float]:
    out_dir = root / "tmp/image_label_calibration"
    out_dir.mkdir(parents=True, exist_ok=True)
    tex = root / "tools/typeset/image_label_calibration.tex"
    subprocess.run(
        [
            "latexmk",
            "-xelatex",
            "-interaction=nonstopmode",
            "-halt-on-error",
            f"-output-directory={out_dir}",
            str(tex),
        ],
        cwd=root,
        check=True,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.STDOUT,
    )
    pdf = out_dir / "image_label_calibration.pdf"
    prefix = out_dir / "target"
    subprocess.run(
        ["pdftoppm", "-png", "-r", str(dpi), str(pdf), str(prefix)],
        cwd=root,
        check=True,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.STDOUT,
    )
    targets = {
        "cjk": _calibration_ink_height(out_dir / "target-1.png") * 72.27 / dpi,
        "latin": _calibration_ink_height(out_dir / "target-2.png") * 72.27 / dpi,
        "digit": _calibration_ink_height(out_dir / "target-3.png") * 72.27 / dpi,
    }
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(json.dumps(targets, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return targets


def _collect_references(content_dir: Path) -> dict[str, bool]:
    references: dict[str, bool] = {}
    for source in content_dir.rglob("*.tex"):
        text = source.read_text(encoding="utf-8")
        for options, raw_path in BITMAP_RE.findall(text):
            path = raw_path.strip().replace("\\", "/")
            if not path.startswith("img/") or Path(path).suffix.lower() not in {".png", ".jpg", ".jpeg"}:
                continue
            manual = "trim=" in options.lower() or "viewport=" in options.lower()
            references[path] = references.get(path, False) or manual
    return references


def _choice_like(path: str) -> bool:
    name = Path(path).name.lower()
    return "choice" in name or "_opt" in name or "option" in name


def _render_declarations(results: Sequence[Detection]) -> list[str]:
    """Render only path/layout data; OCR text never enters generated TeX."""
    declarations: list[str] = []
    for item in results:
        if item.status == "mapped":
            declarations.append(
                f"\\FigureLayoutDeclare{{{item.path}}}{{{item.width_cm:.1f}cm}}{{{item.trim}}}"
            )
        elif item.status == "trim-only" and item.trim:
            declarations.append(f"\\FigureTrimDeclare{{{item.path}}}{{{item.trim}}}")
    return declarations


def generate(args: argparse.Namespace) -> int:
    root = Path(args.root).resolve()
    targets_path = root / args.targets
    try:
        targets = calibrate(root, targets_path) if not targets_path.is_file() or args.recalibrate else json.loads(
            targets_path.read_text(encoding="utf-8")
        )
    except (OSError, RuntimeError, subprocess.CalledProcessError, subprocess.TimeoutExpired):
        # A reliable electronic content bbox is still useful when TeX
        # calibration is unavailable; analyze_path will emit trim-only rows.
        targets = {}
    references = _collect_references(root / args.content_dir)
    results: list[Detection] = []
    jobs: list[str] = []
    for path, manual in sorted(references.items()):
        if manual:
            results.append(Detection(path=path, status="skipped", reason="manual_crop_options"))
        elif _choice_like(path):
            results.append(Detection(path=path, status="skipped", reason="choice_size_rule"))
        else:
            jobs.append(path)
    with ThreadPoolExecutor(max_workers=max(1, args.workers)) as executor:
        results.extend(
            executor.map(
                lambda path: analyze_path(
                    root,
                    path,
                    targets,
                    args.padding,
                    crop_in_place=args.crop_in_place,
                ),
                jobs,
            )
        )
    results.sort(key=lambda item: item.path)

    declarations = _render_declarations(results)
    output = root / args.output
    output.parent.mkdir(parents=True, exist_ok=True)
    target_note = ", ".join(f"{key}={value:.2f}pt" for key, value in sorted(targets.items()))
    output.write_text(
        "% Code generated by tools/typeset/image_label_detector.py; DO NOT EDIT.\n"
        f"% calibrated body ink targets: {target_note}; automatic white-space padding: {args.padding}px.\n"
        + "".join(declaration + "\n" for declaration in declarations),
        encoding="utf-8",
    )

    report = root / args.report
    report.parent.mkdir(parents=True, exist_ok=True)
    fields = list(Detection.__dataclass_fields__)
    with report.open("w", encoding="utf-8", newline="") as handle:
        writer = csv.DictWriter(handle, fields, delimiter="\t")
        writer.writeheader()
        writer.writerows(asdict(item) for item in results)
    mapped = sum(item.status == "mapped" for item in results)
    print(
        f"references={len(results)} mapped={mapped} skipped={len(results)-mapped} "
        f"output={args.output} report={args.report} targets={args.targets}"
    )
    return 0


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser()
    parser.add_argument("-root", default=".")
    parser.add_argument("-content-dir", default="content")
    parser.add_argument("-output", default="tools/typeset/generated_image_layout.tex")
    parser.add_argument("-report", default="tmp/auto_image_layout.tsv")
    parser.add_argument("-padding", type=int, default=10)
    parser.add_argument("-target-ink-pt", type=float, default=0.0, help=argparse.SUPPRESS)
    parser.add_argument("-targets", default="tmp/image_label_targets.json")
    parser.add_argument("-workers", type=int, default=min(8, os.cpu_count() or 1))
    parser.add_argument("-recalibrate", action="store_true")
    parser.add_argument(
        "-crop-in-place",
        action="store_true",
        help="physically crop mapped electronic line art before writing zero-trim layout declarations",
    )
    return parser


if __name__ == "__main__":
    raise SystemExit(generate(_parser().parse_args()))
