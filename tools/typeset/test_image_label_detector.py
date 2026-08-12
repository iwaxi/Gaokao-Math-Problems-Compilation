import unittest
from pathlib import Path
from tempfile import mkdtemp
from unittest.mock import patch

import cv2
import numpy as np

from tools.typeset.image_label_detector import (
    LowConfidence,
    Detection,
    TextBox,
    _main_cluster,
    _ocr_main_cluster,
    _cv_fallback_height,
    _ocr_single_candidate,
    _render_declarations,
    analyze_path,
    classify_text,
    detect_cv_text_heights,
    filter_plausible_ocr_boxes,
    fuse_height,
    parse_tesseract_tsv,
    recommended_width_cm,
)


class ImageLabelDetectorTest(unittest.TestCase):
    def test_classifies_only_character_category_not_ocr_content(self):
        self.assertEqual(classify_text("平均气温"), "cjk")
        self.assertEqual(classify_text("ABCxy"), "latin")
        self.assertEqual(classify_text("ABC"), "latin_upper")
        self.assertEqual(classify_text("xy"), "latin_lower")
        self.assertEqual(classify_text("20.5"), "digit")

    def test_parses_tesseract_boxes_without_retaining_recognized_text(self):
        tsv = "\n".join(
            [
                "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext",
                "5\t1\t1\t1\t1\t1\t10\t12\t48\t18\t91.5\t温度",
                "5\t1\t1\t1\t1\t2\t70\t12\t30\t17\t82.0\t20.5",
                "5\t1\t1\t1\t1\t3\t110\t12\t20\t17\t5.0\tnoise",
            ]
        )
        boxes = parse_tesseract_tsv(tsv, scale=1.0, min_confidence=20)
        self.assertEqual([(box.height, box.text_class) for box in boxes], [(18.0, "cjk"), (17.0, "digit")])
        self.assertFalse(hasattr(boxes[0], "text"))

    def test_cv_line_grouping_ignores_axes_and_keeps_disconnected_text_rows(self):
        ink = np.zeros((150, 240), dtype=np.uint8)
        ink[90:92, 10:225] = 255
        ink[10:140, 20:22] = 255
        for y in (20, 50, 80):
            for x in (70, 78, 98, 106):
                ink[y : y + 15, x : x + 4] = 255

        heights = detect_cv_text_heights(ink, seed_height=16)
        self.assertGreaterEqual(len(heights), 3)
        self.assertTrue(all(13 <= height <= 18 for height in heights))

    def test_fusion_accepts_agreement_and_rejects_detector_disagreement(self):
        height, confidence = fuse_height([20, 21, 20], [19, 20, 21])
        self.assertAlmostEqual(height, 20, delta=0.5)
        self.assertEqual(confidence, "high")
        with self.assertRaises(LowConfidence):
            fuse_height([20, 20, 21], [30, 31, 30])

    def test_rejects_whole_diagram_ocr_boxes_and_low_resolution_fragments(self):
        tsv = "\n".join(
            [
                "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext",
                "5\t1\t1\t1\t1\t1\t10\t12\t300\t220\t80\t曲线",
                "5\t1\t1\t1\t1\t2\t20\t300\t18\t7\t75\tA",
                "5\t1\t1\t1\t1\t3\t70\t300\t22\t24\t88\tB",
                "5\t1\t1\t1\t1\t4\t110\t300\t20\t23\t86\tC",
            ]
        )
        boxes = parse_tesseract_tsv(tsv, scale=1.0)
        kept = filter_plausible_ocr_boxes(boxes, image_width=500, image_height=500)
        self.assertEqual(kept, [])

    def test_width_uses_body_target_for_detected_character_category(self):
        targets = {"cjk": 12.0, "latin": 9.0, "digit": 8.5}
        self.assertAlmostEqual(recommended_width_cm(600, 30, targets["cjk"]), 8.4, places=1)
        self.assertAlmostEqual(recommended_width_cm(600, 30, targets["digit"]), 6.0, places=1)

    def test_main_cluster_prefers_larger_repeated_label_group_over_small_x_y(self):
        # The coordinate labels are taller, but only the main diagram labels
        # have broad repeated support.
        self.assertEqual(_main_cluster([20, 21, 20, 10, 11]), [20, 20, 21])

    def test_main_cluster_rejects_single_abnormally_large_label(self):
        self.assertEqual(_main_cluster([14, 15, 14, 15, 70]), [14, 14, 15, 15])

    def test_main_cluster_prefers_larger_group_height_even_when_smaller_group_has_more_boxes(self):
        self.assertEqual(_main_cluster([10, 11, 10, 11, 10, 11, 10, 20, 21, 20]), [20, 20, 21])

    def test_repeated_horizontal_cjk_labels_produce_stable_mapped_height(self):
        boxes = [
            TextBox(0, 0, 90, 40, 90, "cjk"),
            TextBox(0, 0, 86, 41, 90, "cjk"),
            TextBox(0, 0, 88, 40, 90, "cjk"),
        ]
        cluster, category = _ocr_main_cluster(boxes)
        self.assertEqual(category, "cjk")
        self.assertEqual(cluster, [40, 40, 41])
        height, confidence = fuse_height([box.height for box in boxes], [39, 40, 41], boxes)
        self.assertAlmostEqual(height, 40, delta=0.5)
        self.assertEqual(confidence, "high")

    def test_small_false_cjk_cluster_does_not_override_larger_repeated_labels(self):
        boxes = [
            TextBox(0, 0, 42, 43, 90, "latin"),
            TextBox(0, 0, 46, 42, 90, "latin_upper"),
            TextBox(0, 0, 44, 42, 90, "latin"),
            TextBox(0, 0, 31, 18, 90, "cjk"),
            TextBox(0, 0, 41, 17, 90, "cjk"),
        ]
        cluster, category = _ocr_main_cluster(boxes)
        self.assertEqual(category, "")
        self.assertEqual(cluster, [42, 42, 43])

    def test_cjk_cluster_beats_larger_rotated_dimension_boxes(self):
        boxes = [
            TextBox(0, 0, 100, 40, 90, "cjk"),
            TextBox(0, 0, 100, 40, 90, "cjk"),
            TextBox(0, 0, 100, 41, 90, "cjk"),
            TextBox(0, 0, 25, 62, 90, "cjk"),
            TextBox(0, 0, 26, 61, 90, "cjk"),
            TextBox(0, 0, 80, 52, 90, "digit"),
        ]
        horizontal = [
            box
            for box in boxes
            if not (box.text_class == "cjk" and box.width / box.height < 0.70)
        ]
        cluster, category = _ocr_main_cluster(horizontal)
        self.assertEqual(category, "cjk")
        self.assertEqual(cluster, [40, 40, 41])

    def test_filter_removes_rotated_cjk_but_keeps_xy_and_trim_behavior(self):
        boxes = [
            TextBox(0, 0, 100, 40, 90, "cjk"),
            TextBox(0, 0, 28, 60, 90, "cjk"),
            TextBox(0, 0, 18, 12, 90, "latin_lower"),
        ]
        kept = filter_plausible_ocr_boxes(boxes, image_width=500, image_height=500)
        self.assertEqual([(box.width, box.height) for box in kept], [(100, 40), (18, 12)])

    def test_cv_fallback_requires_repeated_components(self):
        ink = np.zeros((120, 180), dtype=np.uint8)
        for x in (20, 70, 120):
            ink[20:50, x : x + 8] = 255
        with patch("tools.typeset.image_label_detector.detect_cv_text_heights", return_value=[30, 31, 30]):
            height, candidates = _cv_fallback_height(ink, 31)
        self.assertAlmostEqual(height, 30, delta=0.5)
        self.assertEqual(candidates, [30, 31, 30])

    def test_ocr_miss_with_repeated_cv_labels_maps_conservatively(self):
        root = Path("/tmp")
        bgr = np.full((120, 180, 3), 255, dtype=np.uint8)
        ink = np.zeros((120, 180), dtype=np.uint8)
        with patch("tools.typeset.image_label_detector._load_image", return_value=(bgr, ink)), \
             patch("tools.typeset.image_label_detector._electronic_line_art"), \
             patch("tools.typeset.image_label_detector._content_bounds", return_value=(0, 0, 180, 120)), \
             patch("tools.typeset.image_label_detector._pixel_density", return_value=(72.0, 72.0)), \
             patch("tools.typeset.image_label_detector._rough_seed_height", return_value=30), \
             patch("tools.typeset.image_label_detector._run_tesseract", return_value=[]), \
             patch("tools.typeset.image_label_detector.detect_cv_text_heights", return_value=[30, 31, 30]):
            result = analyze_path(root, "line-art.png", {"latin": 10.0}, padding=10)
        self.assertEqual(result.status, "mapped")
        self.assertEqual(result.confidence, "medium")
        self.assertEqual(result.label_class, "latin")
        self.assertLessEqual(result.width_cm, 10.0)

    def test_single_word_candidate_uses_cv_confirmation_and_rejects_merged_sentence(self):
        boxes = [
            TextBox(0, 0, 240, 30, 80, "latin"),
            TextBox(0, 0, 72, 28, 90, "latin_upper"),
        ]
        with patch("tools.typeset.image_label_detector.detect_cv_text_heights", return_value=[28]):
            candidate, height, matching = _ocr_single_candidate(boxes, np.zeros((100, 200), dtype=np.uint8))
        self.assertEqual(candidate.width, 72)
        self.assertEqual(height, 28)
        self.assertEqual(matching, [28])

    def test_single_word_candidate_can_use_largest_plausible_box_without_cv(self):
        boxes = [
            TextBox(0, 0, 260, 30, 80, "latin"),
            TextBox(0, 0, 72, 28, 90, "latin_upper"),
        ]
        with patch("tools.typeset.image_label_detector.detect_cv_text_heights", return_value=[]):
            candidate, height, matching = _ocr_single_candidate(boxes, np.zeros((100, 200), dtype=np.uint8))
        self.assertEqual(candidate.width, 72)
        self.assertEqual(height, 28)
        self.assertEqual(matching, [])

    def test_ocr_failure_still_returns_trim_only_detection(self):
        root = Path("/tmp")
        ink = np.zeros((120, 160), dtype=np.uint8)
        bgr = np.full((120, 160, 3), 255, dtype=np.uint8)
        with patch("tools.typeset.image_label_detector._load_image", return_value=(bgr, ink)), \
             patch("tools.typeset.image_label_detector._electronic_line_art"), \
             patch("tools.typeset.image_label_detector._content_bounds", return_value=(12, 20, 140, 100)), \
             patch("tools.typeset.image_label_detector._pixel_density", return_value=(72.0, 72.0)), \
             patch("tools.typeset.image_label_detector._run_tesseract", side_effect=LowConfidence("no_ocr_text_boxes")):
            result = analyze_path(root, "not-a-real-image.png", {"latin": 10.0}, padding=10)
        self.assertEqual(result.status, "trim-only")
        self.assertEqual(result.trim, "12bp 20bp 20bp 20bp")

    def test_trim_only_declaration_contains_no_ocr_text(self):
        result = Detection(
            path="img/example.png",
            status="trim-only",
            reason="no_ocr_text_boxes",
            trim="12bp 20bp 20bp 20bp",
        )
        declaration = _render_declarations([result])[0]
        self.assertEqual(declaration, r"\FigureTrimDeclare{img/example.png}{12bp 20bp 20bp 20bp}")
        self.assertNotIn("no_ocr_text_boxes", declaration)

    def test_mapped_line_art_is_cropped_in_place_and_emits_zero_trim(self):
        root = Path(mkdtemp(prefix=f"{self._testMethodName}-"))
        self.addCleanup(lambda: __import__("shutil").rmtree(root, ignore_errors=True))
        image_path = root / "line-art.png"
        source = np.full((120, 160, 3), 255, dtype=np.uint8)
        source[20, 12] = (1, 2, 3)
        self.assertTrue(cv2.imwrite(str(image_path), source))
        ink = np.zeros((120, 160), dtype=np.uint8)

        with patch("tools.typeset.image_label_detector._load_image", return_value=(source, ink)), \
             patch("tools.typeset.image_label_detector._electronic_line_art"), \
             patch("tools.typeset.image_label_detector._content_bounds", return_value=(12, 20, 140, 100)), \
             patch("tools.typeset.image_label_detector._pixel_density", return_value=(72.0, 72.0)), \
             patch("tools.typeset.image_label_detector._rough_seed_height", return_value=30), \
             patch("tools.typeset.image_label_detector._run_tesseract", return_value=[]), \
             patch("tools.typeset.image_label_detector.detect_cv_text_heights", return_value=[30, 31, 30]):
            result = analyze_path(root, "line-art.png", {"latin": 10.0}, padding=10, crop_in_place=True)

        cropped = cv2.imread(str(image_path), cv2.IMREAD_UNCHANGED)
        self.assertEqual(cropped.shape[:2], (80, 128))
        self.assertEqual(tuple(int(value) for value in cropped[0, 0]), (1, 2, 3))
        self.assertEqual(result.status, "mapped")
        self.assertEqual(result.content_box, "0,0,128,80")
        self.assertEqual(result.trim, "0bp 0bp 0bp 0bp")
        self.assertEqual((result.width_px, result.height_px), (128, 80))

    def test_low_confidence_line_art_is_not_cropped_in_place(self):
        root = Path(mkdtemp(prefix=f"{self._testMethodName}-"))
        self.addCleanup(lambda: __import__("shutil").rmtree(root, ignore_errors=True))
        image_path = root / "line-art.png"
        source = np.full((120, 160, 3), 255, dtype=np.uint8)
        self.assertTrue(cv2.imwrite(str(image_path), source))
        before = image_path.read_bytes()
        ink = np.zeros((120, 160), dtype=np.uint8)

        with patch("tools.typeset.image_label_detector._load_image", return_value=(source, ink)), \
             patch("tools.typeset.image_label_detector._electronic_line_art"), \
             patch("tools.typeset.image_label_detector._content_bounds", return_value=(12, 20, 140, 100)), \
             patch("tools.typeset.image_label_detector._pixel_density", return_value=(72.0, 72.0)), \
             patch("tools.typeset.image_label_detector._run_tesseract", side_effect=LowConfidence("no_ocr_text_boxes")):
            result = analyze_path(root, "line-art.png", {"latin": 10.0}, padding=10, crop_in_place=True)

        self.assertEqual(result.status, "trim-only")
        self.assertEqual(image_path.read_bytes(), before)


if __name__ == "__main__":
    unittest.main()
