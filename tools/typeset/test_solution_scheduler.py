from __future__ import annotations

import json
import queue
import re
import sys
import tempfile
import textwrap
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path

from tools.typeset import solution_scheduler
from tools.typeset.solution_scheduler import (
    ActiveTask,
    AppServerClient,
    audit_recorded_blocks,
    Candidate,
    CampaignRunner,
    Decision,
    Scheduler,
    build_filtered_worklist,
    build_worker_prompt,
    capture_allowed_file_state,
    capture_recovered_file_state,
    derive_blocked_paths,
    extract_final_report,
    inspection_due,
    mode_for_path,
    parse_queue_stdout,
    select_dispatch_candidates,
    turn_error_reason,
    validate_terminal_report,
)


CAMPAIGN_PREFIX = "online_solution_backfill_2026-08-10:"


class WorklistTests(unittest.TestCase):
    def test_blocked_paths_are_derived_only_from_campaign_block_events(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            events = Path(tmp) / "events.tsv"
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tblock\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}source_or_license_blocked\n"
                "2026-08-10T00:00:01+08:00\tblock\tcontent/1977/b.tex\tt2\t"
                "other_campaign:block\n"
                "2026-08-10T00:00:02+08:00\tcomplete\tcontent/1977/c.tex\tt3\t"
                f"{CAMPAIGN_PREFIX}changed_needs_fresh_review\n",
                encoding="utf-8",
            )

            self.assertEqual(
                derive_blocked_paths(events, CAMPAIGN_PREFIX),
                {"content/1977/a.tex"},
            )

    def test_terminal_validation_failure_clears_a_previous_campaign_block(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            events = Path(tmp) / "events.tsv"
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tblock\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}source_or_license_blocked\n"
                "2026-08-10T00:00:01+08:00\tcomplete\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}terminal_validation_failed\n",
                encoding="utf-8",
            )

            self.assertEqual(
                derive_blocked_paths(events, CAMPAIGN_PREFIX),
                set(),
            )

    def test_filtered_worklist_preserves_header_and_original_order(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            source = root / "source.tsv"
            events = root / "events.tsv"
            output = root / "filtered.tsv"
            source.write_text(
                "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
                "content/1977/a.tex\tsource/a.pdf\t1\tprovenance/solutions/1977/a.md\n"
                "content/1977/b.tex\tsource/b.pdf\t2\tprovenance/solutions/1977/b.md\n",
                encoding="utf-8",
            )
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tblock\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}source_or_license_blocked\n",
                encoding="utf-8",
            )

            kept, blocked = build_filtered_worklist(
                source, events, output, CAMPAIGN_PREFIX
            )

            self.assertEqual((kept, blocked), (1, 1))
            self.assertEqual(
                output.read_text(encoding="utf-8"),
                "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
                "content/1977/b.tex\tsource/b.pdf\t2\tprovenance/solutions/1977/b.md\n",
            )

    def test_queue_stdout_is_parsed_without_handwritten_candidates(self) -> None:
        self.assertEqual(
            parse_queue_stdout(
                "content/1977/a.tex\tsource/1977/a.pdf\n"
                "content/1978/b.tex\tsource/1978/b.pdf\n"
            ),
            [
                Candidate("content/1977/a.tex", "source/1977/a.pdf"),
                Candidate("content/1978/b.tex", "source/1978/b.pdf"),
            ],
        )

    def test_pending_paths_are_filtered_before_room_is_applied(self) -> None:
        candidates = [
            Candidate("content/1977/a.tex", "source/a.pdf"),
            Candidate("content/1977/b.tex", "source/b.pdf"),
        ]

        selected = select_dispatch_candidates(
            candidates,
            allowed_paths={"content/1977/a.tex", "content/1977/b.tex"},
            blocked_paths=set(),
            pending_paths={"content/1977/a.tex"},
            room=1,
        )

        self.assertEqual(selected, [Candidate("content/1977/b.tex", "source/b.pdf")])


class InspectionTests(unittest.TestCase):
    def test_only_recovered_or_overdue_threads_need_polling(self) -> None:
        now = datetime.now(timezone.utc)
        recent = ActiveTask(
            Candidate("content/1977/a.tex", "source/a.pdf"),
            "INITIAL",
            "recent",
            now - timedelta(minutes=2),
        )
        overdue = ActiveTask(
            Candidate("content/1977/b.tex", "source/b.pdf"),
            "INITIAL",
            "overdue",
            now - timedelta(minutes=31),
        )

        self.assertFalse(inspection_due(recent, set(), now, 30))
        self.assertTrue(inspection_due(recent, {"recent"}, now, 30))
        self.assertTrue(inspection_due(overdue, set(), now, 30))


class PromptTests(unittest.TestCase):
    def test_mode_becomes_fresh_review_only_after_a_completed_campaign_round(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            events = Path(tmp) / "events.tsv"
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tactivate\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}initial\n"
                "2026-08-10T00:01:00+08:00\tcomplete\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}stale_timeout\n"
                "2026-08-10T00:02:00+08:00\tcomplete\tcontent/1977/b.tex\tt2\t"
                f"{CAMPAIGN_PREFIX}changed_needs_fresh_review\n",
                encoding="utf-8",
            )

            self.assertEqual(
                mode_for_path(events, "content/1977/a.tex", CAMPAIGN_PREFIX),
                "INITIAL",
            )
            self.assertEqual(
                mode_for_path(events, "content/1977/b.tex", CAMPAIGN_PREFIX),
                "FRESH_REVIEW",
            )

    def test_worker_prompt_is_whole_paper_scoped_and_self_contained(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "FRESH_REVIEW",
            Path("/repo"),
        )

        self.assertIn("gpt-5.6-luna", prompt)
        self.assertIn("reasoning_effort=high", prompt)
        self.assertIn("先读 AGENTS.md", prompt)
        self.assertIn("docs/排版规则.md 第二部", prompt)
        self.assertIn("不要读第一部", prompt)
        self.assertIn("content/1977/a.tex", prompt)
        self.assertIn("source/普通高考/1977/a.pdf", prompt)
        self.assertIn("provenance/solutions/1977/a.md", prompt)
        self.assertIn("整卷全量审核", prompt)
        self.assertIn("不得独立解题", prompt)
        self.assertIn("答案来源一致性核验", prompt)
        self.assertIn("MODE=FRESH_REVIEW", prompt)
        self.assertNotIn("只核第", prompt)

    def test_worker_prompt_assigns_content_role_without_redelegation(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "INITIAL",
            Path("/repo"),
        )

        self.assertIn("你就是内容工作线程，不是 Root 调度线程", prompt)
        self.assertIn("必须由你本人直接执行整卷内容工作", prompt)
        self.assertIn("不得再创建、派发或委托任何下级线程", prompt)
        self.assertIn("缺少 create_thread 接口不是阻塞理由", prompt)

    def test_direct_solution_prompt_authorizes_luna_xhigh_full_derivation(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "INITIAL",
            Path("/repo"),
            allow_direct_solutions=True,
            reasoning_effort="xhigh",
        )

        self.assertIn("reasoning_effort=xhigh", prompt)
        self.assertIn("用户明确授权独立推导并直接撰写详细解答", prompt)
        self.assertIn("不得只写最终答案或跳步", prompt)
        self.assertIn("保留每一步必要推导、分类讨论、计算和结论", prompt)
        self.assertIn("source_kind: independent_derivation", prompt)
        self.assertIn("url: N/A", prompt)
        self.assertNotIn("不得独立解题", prompt)
        self.assertNotIn("不得独立推导；无可靠来源", prompt)

    def test_blocked_cross_validation_prompt_requires_two_independent_network_sources(
        self,
    ) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "INITIAL",
            Path("/repo"),
            allow_direct_solutions=True,
            require_multi_source_cross_validation=True,
            reasoning_effort="xhigh",
        )

        self.assertIn("每个现有 Blocked 项至少寻找两个", prompt)
        self.assertIn("相互独立、实际可访问的网络来源", prompt)
        self.assertIn("两个不同注册域名", prompt)
        self.assertIn("不得只看搜索摘要", prompt)
        self.assertIn("多来源交叉验证结论", prompt)
        self.assertIn("证据不足时必须继续保留 Blocked", prompt)

    def test_direct_high_round_review_forbids_provenance_round_churn(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "FRESH_REVIEW",
            Path("/repo"),
            content_round=5,
            allow_direct_solutions=True,
            reasoning_effort="xhigh",
        )

        self.assertIn("不得仅为记录本轮复算或内容轮次修改 provenance", prompt)
        self.assertIn("不得改写既有独立推导记录的 coverage", prompt)
        self.assertIn("若现有独立推导记录已准确覆盖整卷，保持来源记录零修改", prompt)

    def test_fresh_review_prompt_requires_convergence_not_metadata_churn(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "FRESH_REVIEW",
            Path("/repo"),
        )

        self.assertIn("复审收敛规则", prompt)
        self.assertIn("不得仅为增加不改善答案或解析覆盖的重复来源而修改", prompt)
        self.assertIn("不得把主观排版偏好当作修改理由", prompt)
        self.assertIn("发现明确内容错误、来源不一致或规则违规时仍须直接修正", prompt)
        self.assertIn("零修改回报 BLOCKED", prompt)

    def test_review_history_separates_unaccepted_validation_and_operational_retries(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            events = Path(tmp) / "events.tsv"
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tactivate\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}initial\n"
                "2026-08-10T00:01:00+08:00\tcomplete\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}changed_needs_fresh_review\n"
                "2026-08-10T00:02:00+08:00\tactivate\tcontent/1977/a.tex\tt2\t"
                f"{CAMPAIGN_PREFIX}fresh_review\n"
                "2026-08-10T00:03:00+08:00\tcomplete\tcontent/1977/a.tex\tt2\t"
                f"{CAMPAIGN_PREFIX}report_protocol_error\n"
                "2026-08-10T00:04:00+08:00\tactivate\tcontent/1977/a.tex\tt3\t"
                f"{CAMPAIGN_PREFIX}fresh_review\n"
                "2026-08-10T00:05:00+08:00\tcomplete\tcontent/1977/a.tex\tt3\t"
                f"{CAMPAIGN_PREFIX}terminal_validation_failed"
                "|errors=pass_has_blocked_entries,self_check_not_completed\n"
                "2026-08-10T00:06:00+08:00\tactivate\tcontent/1977/a.tex\tt4\t"
                f"{CAMPAIGN_PREFIX}fresh_review\n",
                encoding="utf-8",
            )

            history = solution_scheduler.review_history_for_path(
                events,
                "content/1977/a.tex",
                CAMPAIGN_PREFIX,
            )

            self.assertEqual(history.activation_attempts, 4)
            self.assertEqual(history.completed_content_rounds, 1)
            self.assertEqual(history.unaccepted_retries, 2)
            self.assertEqual(history.validation_retries, 1)
            self.assertEqual(history.operational_retries, 1)
            self.assertEqual(
                history.validation_errors,
                ("pass_has_blocked_entries", "self_check_not_completed"),
            )
            self.assertEqual(history.current_content_round, 2)

    def test_review_history_detects_changed_file_state_cycle(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            events = Path(tmp) / "events.tsv"
            digest_a = "a" * 64
            digest_b = "b" * 64
            provenance_digest = "c" * 64
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tactivate\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}initial\n"
                "2026-08-10T00:01:00+08:00\tcomplete\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}changed_needs_fresh_review"
                f"|state=content:{digest_a},provenance:{provenance_digest}"
                ";changed=content\n"
                "2026-08-10T00:02:00+08:00\tactivate\tcontent/1977/a.tex\tt2\t"
                f"{CAMPAIGN_PREFIX}fresh_review\n"
                "2026-08-10T00:03:00+08:00\tcomplete\tcontent/1977/a.tex\tt2\t"
                f"{CAMPAIGN_PREFIX}changed_needs_fresh_review"
                f"|state=content:{digest_b},provenance:{provenance_digest}"
                ";changed=content\n"
                "2026-08-10T00:04:00+08:00\tactivate\tcontent/1977/a.tex\tt3\t"
                f"{CAMPAIGN_PREFIX}fresh_review\n"
                "2026-08-10T00:05:00+08:00\tcomplete\tcontent/1977/a.tex\tt3\t"
                f"{CAMPAIGN_PREFIX}changed_needs_fresh_review"
                f"|state=content:{digest_a},provenance:{provenance_digest}"
                ";changed=content\n",
                encoding="utf-8",
            )

            history = solution_scheduler.review_history_for_path(
                events,
                "content/1977/a.tex",
                CAMPAIGN_PREFIX,
            )

            self.assertTrue(history.content_state_cycle)
            self.assertFalse(history.provenance_state_cycle)

    def test_high_round_fresh_review_prompt_uses_strict_convergence_gate(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "FRESH_REVIEW",
            Path("/repo"),
            content_round=4,
            unaccepted_retries=2,
            validation_retries=1,
            operational_retries=1,
            validation_errors=(
                "pass_has_blocked_entries",
                "self_check_not_completed",
            ),
        )

        self.assertIn("当前为第 4 个内容轮次", prompt)
        self.assertIn(
            "另有 2 次未验收重试（验收失败 1，协议/运行失败 1），不计入内容轮次",
            prompt,
        )
        self.assertIn("高轮次收敛闸门", prompt)
        self.assertIn("不得刷新 accessed 日期", prompt)
        self.assertIn("试验性改动只能在 `tmp/` 副本中进行", prompt)
        self.assertIn("禁止先改正式文件再恢复原样", prompt)
        self.assertIn("若只剩来源或许可阻塞且现有记录完整，必须零修改回报 BLOCKED", prompt)
        self.assertIn("上一未验收回报的机械失败项", prompt)
        self.assertIn("pass_has_blocked_entries", prompt)
        self.assertIn("self_check_not_completed", prompt)

    def test_worker_prompt_forbids_cas_as_source_conflict_tiebreaker(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "FRESH_REVIEW",
            Path("/repo"),
            content_round=4,
        )

        self.assertIn("在线计算工具所得页面属于独立计算，不是现成答案来源", prompt)
        self.assertIn("只有官方答案、评分标准或权威程度明确更高的精确同题来源才能解除冲突", prompt)

    def test_high_round_prompt_forbids_single_source_answer_reversal(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "FRESH_REVIEW",
            Path("/repo"),
            content_round=4,
        )

        self.assertIn("答案反转闸门", prompt)
        self.assertIn("不得仅凭同一来源图片的再次视觉读取直接覆盖", prompt)
        self.assertIn("至少两个相互独立且结论一致的可靠来源", prompt)
        self.assertIn("删除该短答案并逐题登记来源冲突", prompt)
        self.assertIn("禁止在两个答案值之间反复覆盖", prompt)

    def test_state_cycle_prompt_requires_independent_source_resolution(self) -> None:
        prompt = build_worker_prompt(
            Candidate("content/1977/a.tex", "source/普通高考/1977/a.pdf"),
            "FRESH_REVIEW",
            Path("/repo"),
            content_round=6,
            content_state_cycle=True,
        )

        self.assertIn("文件状态回环闸门", prompt)
        self.assertIn("正文文件已回到此前出现过的内容哈希", prompt)
        self.assertIn("原 PDF 清晰页面与另一独立可靠精确同题来源", prompt)
        self.assertIn("不得再凭单次视觉读取反转数字、区间、公式或答案", prompt)

    def test_changed_state_metadata_records_only_files_changed_this_turn(self) -> None:
        baseline = (
            ("content/1977/a.tex", "a" * 64),
            ("provenance/solutions/1977/a.md", "b" * 64),
        )
        current = (
            ("content/1977/a.tex", "c" * 64),
            ("provenance/solutions/1977/a.md", "b" * 64),
        )

        metadata = solution_scheduler.changed_state_metadata(baseline, current)

        self.assertEqual(
            metadata,
            "|state=content:"
            + "c" * 64
            + ",provenance:"
            + "b" * 64
            + ";changed=content",
        )


class TerminalValidationTests(unittest.TestCase):
    def test_blocked_cross_validation_requires_two_distinct_network_origins(
        self,
    ) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            content = root / "content/1977/a.tex"
            provenance = root / "provenance/solutions/1977/a.md"
            content.parent.mkdir(parents=True)
            provenance.parent.mkdir(parents=True)
            content.write_text(
                "\\begin{problem}题目\\end{problem}\n",
                encoding="utf-8",
            )
            provenance.write_text(
                textwrap.dedent(
                    """\
                    # Paper

                    ## Sources

                    ### Source 1

                    - url: https://example.com/source-a
                    - title: A
                    - accessed: 2026-08-12
                    - source_kind: reliable_third_party
                    - reuse_basis: 仅核验短答案
                    - coverage: 第1题

                    ### Source 2

                    - url: https://example.com/source-b
                    - title: B
                    - accessed: 2026-08-12
                    - source_kind: reliable_third_party
                    - reuse_basis: 仅核验短答案
                    - coverage: 第1题

                    ## Blocked

                    - 第1题：原题条件缺失。
                    """
                ),
                encoding="utf-8",
            )
            candidate = Candidate(
                "content/1977/a.tex",
                "source/普通高考/1977/a.pdf",
            )
            task = ActiveTask(
                candidate,
                "FRESH_REVIEW",
                "thread-1",
                file_state=capture_allowed_file_state(root, candidate),
                require_file_state=True,
            )
            decision = Decision(
                token="BLOCKED",
                event="block",
                reason="parsed",
                also_risk=False,
            )
            report = (
                "BLOCKED\n"
                "整卷全量审核结论：已完成整卷全量审核。\n"
                "修改文件：本轮零修改。\n"
                "来源覆盖概况：已访问来源。\n"
                "多来源交叉验证结论：两条链接结论一致。\n"
                "答案来源一致性核验结论：仍缺条件。\n"
                "隔离编译命令与结果：通过，退出码 0。\n"
                "临时文件已清理：是。\n"
                "残留风险：第1题仍阻塞。\n"
                "已按 AGENTS.md、docs/排版规则.md 第二部和 "
                "provenance/solutions/README.md 完成整卷全量自查"
            )

            errors = validate_terminal_report(
                root,
                task,
                decision,
                report,
                require_multi_source_cross_validation=True,
            )

            self.assertIn("multi_source_cross_validation_missing", errors)

            provenance.write_text(
                provenance.read_text(encoding="utf-8").replace(
                    "https://example.com/source-b",
                    "https://second.example.org/source-b",
                ),
                encoding="utf-8",
            )
            task = ActiveTask(
                candidate,
                "FRESH_REVIEW",
                "thread-1",
                file_state=capture_allowed_file_state(root, candidate),
                require_file_state=True,
            )
            errors = validate_terminal_report(
                root,
                task,
                decision,
                report,
                require_multi_source_cross_validation=True,
            )

            self.assertNotIn("multi_source_cross_validation_missing", errors)

    def _task(self) -> ActiveTask:
        return ActiveTask(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
        )

    def _decision(self, token: str) -> Decision:
        return Decision(
            token=token,
            event="pass" if token == "PASS" else "block",
            reason="parsed",
            also_risk=False,
        )

    def _write_valid_files(self, root: Path) -> None:
        content = root / "content/1977/a.tex"
        provenance = root / "provenance/solutions/1977/a.md"
        content.parent.mkdir(parents=True)
        provenance.parent.mkdir(parents=True)
        content.write_text(
            "\\chapter{1977年测试卷}\n"
            "\\begin{problem}题目。\\end{problem}\n",
            encoding="utf-8",
        )
        provenance.write_text(
            "# Paper\n\n"
            "## Sources\n\n"
            "### Source 1\n\n"
            "- url: https://example.test/a\n"
            "- title: 测试来源\n"
            "- accessed: 2026-08-11\n"
            "- source_kind: reliable_third_party\n"
            "- reuse_basis: 仅核验短答案\n"
            "- coverage: 第1题题面\n\n"
            "## Blocked\n\n"
            "- 第1题：未找到可靠答案。\n",
            encoding="utf-8",
        )

    def _valid_blocked_report(self) -> str:
        return (
            "BLOCKED\n\n"
            "试卷：content/1977/a.tex\n"
            "整卷全量审核结论：已完成整卷审核，剩余缺口只有来源阻塞。\n"
            "修改文件：本轮零修改。\n"
            "来源覆盖概况：已实际访问并核验来源页面和原 PDF。\n"
            "答案来源一致性核验结论：已有内容与来源一致，无明显错误。\n"
            "隔离编译命令与结果：latexmk -xelatex，退出码 0，视觉检查通过。\n"
            "临时文件已清理：是。\n"
            "残留风险：第1题无可靠答案来源，已登记 Blocked。\n"
            "已按 AGENTS.md、docs/排版规则.md 第二部和 "
            "provenance/solutions/README.md 完成整卷全量自查。\n"
        )

    def test_accepts_a_complete_zero_change_blocked_report(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)

            self.assertEqual(
                validate_terminal_report(
                    root,
                    self._task(),
                    self._decision("BLOCKED"),
                    self._valid_blocked_report(),
                ),
                [],
            )

    def test_rejects_role_confused_blocked_report_that_did_no_work(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            report = (
                "BLOCKED\n"
                "整卷全量审核结论：未执行。当前工具没有 create_thread，"
                "不能使用 spawn_agent。\n"
                "修改文件：无。\n"
                "来源覆盖概况：未检索。\n"
                "答案来源一致性核验：未执行。\n"
                "隔离编译：未执行。\n"
                "临时文件已清理：未创建。\n"
                "残留风险：全部工作未完成。\n"
                "未能按 AGENTS.md 完成整卷全量自查。\n"
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                report,
            )

            self.assertIn("role_confusion", errors)
            self.assertIn("review_not_completed", errors)
            self.assertIn("source_validation_not_completed", errors)
            self.assertIn("compile_not_completed", errors)
            self.assertIn("self_check_not_completed", errors)

    def test_rejects_blocked_when_provenance_is_missing(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            content = root / "content/1977/a.tex"
            content.parent.mkdir(parents=True)
            content.write_text("\\chapter{测试卷}\n", encoding="utf-8")

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertIn("provenance_missing", errors)

    def test_rejects_blocked_when_tex_has_forbidden_height_limit(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            content = root / "content/1977/a.tex"
            content.write_text(
                "\\chapter{测试卷}\n"
                "\\bitmapfigure[max width=5cm,max height=4cm]{img/a.png}\n",
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertIn("tex_forbidden_height_limit", errors)

    def test_rejects_changed_when_tex_has_forbidden_height_limit(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            content = root / "content/1977/a.tex"
            content.write_text(
                "\\chapter{测试卷}\n"
                "\\bitmapfigure[max width=5cm,max height=4cm]{img/a.png}\n",
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("CHANGED"),
                "CHANGED\n修改文件：content/1977/a.tex。\n",
            )

            self.assertIn("tex_forbidden_height_limit", errors)

    def test_rejects_changed_when_tex_has_plain_height_limit(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            content = root / "content/1977/a.tex"
            content.write_text(
                "\\chapter{测试卷}\n"
                "\\bitmapfigure[width=5cm,height=4cm]{img/a.png}\n",
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("CHANGED"),
                "CHANGED\n修改文件：content/1977/a.tex。\n",
            )

            self.assertIn("tex_forbidden_height_limit", errors)

    def test_rejects_changed_when_tex_hides_automatic_figure_caption(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            content = root / "content/1977/a.tex"
            content.write_text(
                "\\chapter{测试卷}\n"
                "\\begingroup\n"
                "\\captionsetup[figure]{labelformat=empty,labelsep=none}\n"
                "\\bitmapfigure[max width=5cm]{img/a.png}\n"
                "\\endgroup\n",
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("CHANGED"),
                "CHANGED\n修改文件：content/1977/a.tex。\n",
            )

            self.assertIn("tex_hidden_automatic_figure_caption", errors)

    def test_rejects_pass_when_provenance_still_has_blocked_entries(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            report = self._valid_blocked_report().replace("BLOCKED", "PASS", 1)

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("PASS"),
                report,
            )

            self.assertIn("pass_has_blocked_entries", errors)

    def test_accepts_pass_when_blocked_section_explicitly_says_none(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            provenance = root / "provenance/solutions/1977/a.md"
            provenance.write_text(
                provenance.read_text(encoding="utf-8").replace(
                    "- 第1题：未找到可靠答案。",
                    "- 无。全卷答案与解析均有可靠来源覆盖。",
                ),
                encoding="utf-8",
            )
            report = (
                self._valid_blocked_report()
                .replace("BLOCKED", "PASS", 1)
                .replace("剩余缺口只有来源阻塞", "无答案或解析缺口")
                .replace(
                    "残留风险：第1题无可靠答案来源，已登记 Blocked。",
                    "残留风险：无。",
                )
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("PASS"),
                report,
            )

            self.assertEqual(errors, [])

    def test_rejects_terminal_report_when_allowed_files_changed_this_round(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            candidate = Candidate("content/1977/a.tex", "source/1977/a.pdf")
            baseline = capture_allowed_file_state(root, candidate)
            provenance = root / "provenance/solutions/1977/a.md"
            provenance.write_text(
                provenance.read_text(encoding="utf-8") + "\n新增记录。\n",
                encoding="utf-8",
            )
            task = ActiveTask(
                candidate,
                "FRESH_REVIEW",
                "thread-1",
                file_state=baseline,
                require_file_state=True,
            )

            errors = validate_terminal_report(
                root,
                task,
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertIn("terminal_files_changed", errors)

    def test_rejects_changed_when_allowed_files_match_activation_baseline(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            candidate = Candidate("content/1977/a.tex", "source/1977/a.pdf")
            task = ActiveTask(
                candidate,
                "FRESH_REVIEW",
                "thread-1",
                file_state=capture_allowed_file_state(root, candidate),
                require_file_state=True,
            )

            errors = validate_terminal_report(
                root,
                task,
                self._decision("CHANGED"),
                "CHANGED\n修改文件：content/1977/a.tex。\n",
            )

            self.assertIn("changed_without_persisted_file_change", errors)

    def test_rejects_recovered_terminal_report_without_activation_baseline(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            task = ActiveTask(
                Candidate("content/1977/a.tex", "source/1977/a.pdf"),
                "FRESH_REVIEW",
                "thread-recovered",
                require_file_state=True,
            )

            errors = validate_terminal_report(
                root,
                task,
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertIn("terminal_baseline_missing", errors)

    def test_recovered_baseline_is_kept_only_when_files_predate_activation(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            candidate = Candidate("content/1977/a.tex", "source/1977/a.pdf")

            safe = capture_recovered_file_state(
                root,
                candidate,
                datetime.now(timezone.utc) + timedelta(hours=1),
            )
            changed = capture_recovered_file_state(
                root,
                candidate,
                datetime(1970, 1, 1, tzinfo=timezone.utc),
            )

            self.assertEqual(safe, capture_allowed_file_state(root, candidate))
            self.assertEqual(changed, ())

    def test_accepts_common_zero_change_and_compile_success_wording(self) -> None:
        variants = (
            (
                "修改文件：本轮零修改。",
                "隔离编译命令与结果：latexmk -xelatex，退出码 0，视觉检查通过。",
            ),
            (
                "修改文件：无。",
                "隔离编译：latexmk 命令执行通过。",
            ),
            (
                "修改文件：本轮无文件修改。",
                "隔离编译命令与结果：编译成功，生成 2 页 PDF。",
            ),
            (
                "修改文件：本轮未写入任何文件。",
                "隔离编译结果：通过。",
            ),
            (
                "修改文件：无。本轮未修改 `content/1977/a.tex` 或 "
                "`provenance/solutions/1977/a.md`。",
                "隔离编译命令与结果：latexmk -xelatex，退出码 0，视觉检查通过。",
            ),
            (
                "本轮修改文件：无。",
                "隔离编译命令与结果：latexmk -xelatex，退出码 0，视觉检查通过。",
            ),
        )
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            for changed_line, compile_line in variants:
                with self.subTest(changed_line=changed_line, compile_line=compile_line):
                    report = self._valid_blocked_report()
                    report = re.sub(
                        r"修改文件：.*",
                        changed_line,
                        report,
                    )
                    report = re.sub(
                        r"隔离编译命令与结果：.*",
                        compile_line,
                        report,
                    )
                    errors = validate_terminal_report(
                        root,
                        self._task(),
                        self._decision("BLOCKED"),
                        report,
                    )

                    self.assertNotIn("zero_change_not_confirmed", errors)
                    self.assertNotIn("compile_success_not_confirmed", errors)

    def test_accepts_explicit_cleanup_without_literal_linshiwj(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            report = self._valid_blocked_report().replace(
                "临时文件已清理：是。",
                "临时 wrapper、编译产物、渲染页和来源核验文件已清理。",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                report,
            )

            self.assertNotIn("report_missing_tmp_cleanup", errors)

    def test_accepts_semantic_review_and_zero_change_markers(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            report = self._valid_blocked_report().replace(
                "整卷全量审核结论：已完成整卷审核，剩余缺口只有来源阻塞。",
                "整卷 24 题已对照原 PDF 逐题复核，剩余缺口均有阻塞记录。",
            ).replace(
                "修改文件：本轮零修改。",
                "本轮未修改授权文件。",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                report,
            )

            self.assertNotIn("report_missing_review", errors)
            self.assertNotIn("report_missing_changed_files", errors)
            self.assertNotIn("zero_change_not_confirmed", errors)

    def test_accepts_answer_source_consistency_without_heyan_suffix(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            report = self._valid_blocked_report().replace(
                "答案来源一致性核验结论：已有内容与来源一致，无明显错误。",
                "答案来源一致性：已有内容与来源一致，无明显错误。",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                report,
            )

            self.assertNotIn("report_missing_answer_check", errors)

    def test_rejects_explicit_compile_failure(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            report = self._valid_blocked_report().replace(
                "隔离编译命令与结果：latexmk -xelatex，退出码 0，视觉检查通过。",
                "隔离编译命令与结果：latexmk 编译失败，退出码 1。",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                report,
            )

            self.assertIn("compile_not_successful", errors)

    def test_rejects_provenance_source_missing_required_metadata(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            provenance = root / "provenance/solutions/1977/a.md"
            provenance.write_text(
                provenance.read_text(encoding="utf-8").replace(
                    "- coverage: 第1题题面\n",
                    "",
                ),
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertIn("provenance_source_missing_fields", errors)

    def test_accepts_legacy_numbered_source_heading(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            provenance = root / "provenance/solutions/1977/a.md"
            provenance.write_text(
                provenance.read_text(encoding="utf-8").replace(
                    "### Source 1",
                    "### 1. Example source",
                ),
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertNotIn("provenance_sources_missing", errors)
            self.assertNotIn("provenance_source_missing_fields", errors)

    def test_accepts_descriptive_source_heading(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            provenance = root / "provenance/solutions/1977/a.md"
            provenance.write_text(
                provenance.read_text(encoding="utf-8").replace(
                    "### Source 1",
                    "### 第1题",
                ),
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertNotIn("provenance_sources_missing", errors)
            self.assertNotIn("provenance_source_missing_fields", errors)

    def test_rejects_cas_page_used_as_answer_source(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            provenance = root / "provenance/solutions/1977/a.md"
            provenance.write_text(
                provenance.read_text(encoding="utf-8")
                .replace(
                    "https://example.test/a",
                    "https://www.symbolab.com/popular-functions/functions-50433",
                )
                .replace(
                    "- coverage: 第1题题面",
                    "- coverage: 第1题 answer",
                ),
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertIn("provenance_cas_used_as_answer_source", errors)

    def test_rejects_blocked_with_empty_blocked_section(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_valid_files(root)
            provenance = root / "provenance/solutions/1977/a.md"
            provenance.write_text(
                provenance.read_text(encoding="utf-8").replace(
                    "- 第1题：未找到可靠答案。\n",
                    "",
                ),
                encoding="utf-8",
            )

            errors = validate_terminal_report(
                root,
                self._task(),
                self._decision("BLOCKED"),
                self._valid_blocked_report(),
            )

            self.assertIn("provenance_blocked_entries_missing", errors)


class RecordedBlockAuditTests(unittest.TestCase):
    def test_role_confused_historical_block_is_reported_invalid(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            content = root / "content/1977/a.tex"
            provenance = root / "provenance/solutions/1977/a.md"
            worklist = root / "worklist.tsv"
            events = root / "events.tsv"
            content.parent.mkdir(parents=True)
            provenance.parent.mkdir(parents=True)
            content.write_text("\\chapter{测试卷}\n", encoding="utf-8")
            provenance.write_text(
                "# Paper\n\n## Sources\n\n## Blocked\n\n- 第1题：无来源。\n",
                encoding="utf-8",
            )
            worklist.write_text(
                "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
                "content/1977/a.tex\tsource/1977/a.pdf\t1\t"
                "provenance/solutions/1977/a.md\n",
                encoding="utf-8",
            )
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tblock\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}source_or_license_blocked\n",
                encoding="utf-8",
            )
            thread = {
                "turns": [
                    {
                        "status": "completed",
                        "items": [
                            {
                                "type": "agentMessage",
                                "phase": "final_answer",
                                "text": (
                                    "BLOCKED\n"
                                    "整卷全量审核结论：未执行，没有 create_thread。\n"
                                    "修改文件：无。\n"
                                    "来源覆盖概况：未检索。\n"
                                    "答案来源一致性核验：未执行。\n"
                                    "隔离编译：未执行。\n"
                                    "临时文件已清理：未创建。\n"
                                    "残留风险：工作未完成。\n"
                                    "未能按 AGENTS.md 完成整卷全量自查。\n"
                                ),
                            }
                        ],
                    }
                ]
            }

            invalid = audit_recorded_blocks(
                repo_root=root,
                source_worklist=worklist,
                events_path=events,
                campaign_prefix=CAMPAIGN_PREFIX,
                read_thread=lambda thread_id: thread if thread_id == "t1" else {},
                report_parser=lambda _report, _phase: Decision(
                    token="BLOCKED",
                    event="block",
                    reason="parsed",
                    also_risk=False,
                ),
            )

            self.assertEqual(len(invalid), 1)
            self.assertEqual(invalid[0].candidate.content_path, "content/1977/a.tex")
            self.assertEqual(invalid[0].thread_id, "t1")
            self.assertIn("role_confusion", invalid[0].errors)
            self.assertIn("review_not_completed", invalid[0].errors)


FAKE_APP_SERVER = textwrap.dedent(
    r"""
    import json
    import sys

    thread = {
        "id": "019fake-thread",
        "sessionId": "019fake-thread",
        "preview": "",
        "modelProvider": "openai",
        "createdAt": 1,
        "updatedAt": 1,
        "status": {"type": "idle"},
        "cwd": "/repo",
        "source": "appServer",
        "cliVersion": "fake",
        "turns": [],
        "ephemeral": False,
    }

    for line in sys.stdin:
        request = json.loads(line)
        method = request.get("method")
        request_id = request.get("id")
        if method == "initialize":
            response = {
                "jsonrpc": "2.0",
                "id": request_id,
                "result": {
                    "userAgent": "fake",
                    "codexHome": "/tmp",
                    "platformFamily": "unix",
                    "platformOs": "linux",
                },
            }
        elif method == "initialized":
            continue
        elif method == "thread/start":
            response = {
                "jsonrpc": "2.0",
                "id": request_id,
                "result": {
                    "thread": thread,
                    "model": "gpt-5.6-luna",
                    "modelProvider": "openai",
                    "cwd": "/repo",
                    "approvalPolicy": "never",
                    "approvalsReviewer": "user",
                    "sandbox": {"type": "dangerFullAccess"},
                },
            }
        elif method == "turn/start":
            response = {
                "jsonrpc": "2.0",
                "id": request_id,
                "result": {"turn": {"id": "turn-1", "status": "inProgress", "items": []}},
            }
        elif method == "thread/read":
            finished = dict(thread)
            finished["turns"] = [
                {
                    "id": "turn-1",
                    "status": "completed",
                    "items": [
                        {
                            "id": "answer-1",
                            "type": "agentMessage",
                            "phase": "final_answer",
                            "text": "CHANGED\nfull report",
                        }
                    ],
                }
            ]
            response = {
                "jsonrpc": "2.0",
                "id": request_id,
                "result": {"thread": finished},
            }
        elif method == "thread/archive":
            response = {"jsonrpc": "2.0", "id": request_id, "result": {}}
        elif method == "thread/name/set":
            response = {"jsonrpc": "2.0", "id": request_id, "result": {}}
        else:
            response = {
                "jsonrpc": "2.0",
                "id": request_id,
                "error": {"code": -32601, "message": method},
            }
        print(json.dumps(response), flush=True)
        if method == "turn/start":
            print(
                json.dumps(
                    {
                        "jsonrpc": "2.0",
                        "method": "turn/completed",
                        "params": {
                            "threadId": "019fake-thread",
                            "turn": {
                                "id": "turn-1",
                                "status": "completed",
                                "items": [],
                            },
                        },
                    }
                ),
                flush=True,
            )
    """
)


class AppServerClientTests(unittest.TestCase):
    def test_client_drives_thread_lifecycle_and_receives_notifications(self) -> None:
        client = AppServerClient(
            [sys.executable, "-u", "-c", FAKE_APP_SERVER],
            request_timeout=3,
        )
        self.addCleanup(client.close)

        thread_id = client.start_thread(Path("/repo"))
        turn_id = client.start_turn(thread_id, "prompt")
        notification = client.next_notification(timeout=3)
        thread = client.read_thread(thread_id)
        client.set_thread_name(thread_id, "mechanical title")
        client.archive_thread(thread_id)

        self.assertEqual(thread_id, "019fake-thread")
        self.assertEqual(turn_id, "turn-1")
        self.assertEqual(notification["method"], "turn/completed")
        self.assertEqual(extract_final_report(thread), "CHANGED\nfull report")

    def test_commentary_is_never_accepted_as_a_final_report(self) -> None:
        thread = {
            "turns": [
                {
                    "status": "inProgress",
                    "items": [
                        {
                            "type": "agentMessage",
                            "phase": "commentary",
                            "text": "正在处理",
                        }
                    ],
                }
            ]
        }

        self.assertIsNone(extract_final_report(thread))


class RecordingQueue:
    def __init__(self) -> None:
        self.calls: list[tuple[str, str, str, str]] = []
        self.applied = 0

    def append_event(
        self, event: str, content_path: str, thread_id: str, reason: str
    ) -> None:
        self.calls.append((event, content_path, thread_id, reason))

    def apply(self) -> None:
        self.applied += 1


class RecordingApp:
    def __init__(self, *, turn_fails: bool = False) -> None:
        self.turn_fails = turn_fails
        self.calls: list[tuple[str, str]] = []

    def start_thread(self, _repo_root: Path) -> str:
        self.calls.append(("start_thread", ""))
        return "thread-1"

    def set_thread_name(self, thread_id: str, title: str) -> None:
        self.calls.append(("set_name", f"{thread_id}:{title}"))

    def start_turn(self, thread_id: str, prompt: str) -> str:
        self.calls.append(("start_turn", thread_id))
        if self.turn_fails:
            raise RuntimeError("turn failed")
        self.calls.append(("prompt", prompt))
        return "turn-1"

    def archive_thread(self, thread_id: str) -> None:
        self.calls.append(("archive", thread_id))


class SchedulerLifecycleTests(unittest.TestCase):
    def test_activate_is_recorded_before_turn_start(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
        )

        scheduler.dispatch(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"), "INITIAL"
        )

        self.assertEqual(queue.calls[0][:3], ("activate", "content/1977/a.tex", "thread-1"))
        self.assertEqual(queue.applied, 1)
        self.assertLess(
            next(i for i, call in enumerate(app.calls) if call[0] == "start_thread"),
            next(i for i, call in enumerate(app.calls) if call[0] == "start_turn"),
        )

    def test_dispatch_injects_mechanical_review_history_into_prompt(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
            review_history_provider=lambda _path: solution_scheduler.ReviewHistory(
                activation_attempts=6,
                completed_content_rounds=3,
                unaccepted_retries=2,
                validation_retries=1,
                operational_retries=1,
            ),
        )

        scheduler.dispatch(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
        )

        prompt = next(value for kind, value in app.calls if kind == "prompt")
        self.assertIn("当前为第 4 个内容轮次", prompt)
        self.assertIn(
            "另有 2 次未验收重试（验收失败 1，协议/运行失败 1），不计入内容轮次",
            prompt,
        )

    def test_dispatch_injects_direct_solution_mode_into_prompt(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
            allow_direct_solutions=True,
            reasoning_effort="xhigh",
        )

        scheduler.dispatch(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "INITIAL",
        )

        prompt = next(value for kind, value in app.calls if kind == "prompt")
        self.assertIn("reasoning_effort=xhigh", prompt)
        self.assertIn("用户明确授权独立推导", prompt)

    def test_dispatch_injects_multi_source_cross_validation_gate(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
            allow_direct_solutions=True,
            require_multi_source_cross_validation=True,
            reasoning_effort="xhigh",
        )

        scheduler.dispatch(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "INITIAL",
        )

        prompt = next(value for kind, value in app.calls if kind == "prompt")
        self.assertIn("多来源交叉验证闸门", prompt)
        self.assertIn("两个不同注册域名", prompt)

    def test_turn_start_failure_is_requeued_then_archived(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp(turn_fails=True)
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
        )

        with self.assertRaisesRegex(RuntimeError, "turn failed"):
            scheduler.dispatch(
                Candidate("content/1977/a.tex", "source/1977/a.pdf"), "INITIAL"
            )

        self.assertEqual(queue.calls[-1][0], "complete")
        self.assertIn("turn_start_failed", queue.calls[-1][3])
        self.assertEqual(app.calls[-1], ("archive", "thread-1"))

    def test_completed_report_is_applied_before_archive(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        logged: list[tuple[str, dict[str, object]]] = []

        def logger(event: str, **fields: object) -> None:
            logged.append((event, fields))

        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
            report_parser=lambda _report, _phase: Decision(
                token="CHANGED",
                event="complete",
                reason="parsed",
                also_risk=False,
            ),
            logger=logger,
        )
        scheduler.active["thread-1"] = scheduler.task_for(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
        )

        scheduler.absorb_report("thread-1", "CHANGED\nfull report")

        self.assertEqual(queue.calls[-1][0], "complete")
        self.assertEqual(queue.applied, 1)
        self.assertEqual(app.calls[-1], ("archive", "thread-1"))
        self.assertNotIn("thread-1", scheduler.active)
        self.assertEqual(logged[-1][0], "absorbed")

    def test_changed_report_appends_allowed_file_state_audit_metadata(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            content = root / "content/1977/a.tex"
            provenance = root / "provenance/solutions/1977/a.md"
            content.parent.mkdir(parents=True)
            provenance.parent.mkdir(parents=True)
            content.write_text("before\n", encoding="utf-8")
            provenance.write_text("source\n", encoding="utf-8")
            candidate = Candidate(
                "content/1977/a.tex",
                "source/1977/a.pdf",
            )
            baseline = capture_allowed_file_state(root, candidate)
            content.write_text("after\n", encoding="utf-8")
            current = capture_allowed_file_state(root, candidate)
            queue = RecordingQueue()
            app = RecordingApp()
            scheduler = Scheduler(
                repo_root=root,
                app=app,
                queue=queue,
                campaign_prefix=CAMPAIGN_PREFIX,
                report_parser=lambda _report, _phase: Decision(
                    token="CHANGED",
                    event="complete",
                    reason="parsed",
                    also_risk=False,
                ),
                terminal_validator=lambda _task, _decision, _report: [],
            )
            scheduler.active["thread-1"] = scheduler.task_for(
                candidate,
                "FRESH_REVIEW",
                "thread-1",
                file_state=baseline,
                require_file_state=True,
            )

            scheduler.absorb_report("thread-1", "CHANGED\nfull report")

            expected_metadata = solution_scheduler.changed_state_metadata(
                baseline,
                current,
            )
            self.assertEqual(
                queue.calls[-1][3],
                f"{CAMPAIGN_PREFIX}changed_needs_fresh_review"
                f"{expected_metadata}",
            )

    def test_model_capacity_failure_is_requeued_with_distinct_reason(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
        )
        scheduler.active["thread-1"] = scheduler.task_for(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
        )

        scheduler.operational_failure("thread-1", "model_capacity_error")

        self.assertEqual(
            queue.calls[-1],
            (
                "complete",
                "content/1977/a.tex",
                "thread-1",
                f"{CAMPAIGN_PREFIX}model_capacity_error",
            ),
        )
        self.assertEqual(queue.applied, 1)
        self.assertEqual(app.calls[-1], ("archive", "thread-1"))
        self.assertNotIn("thread-1", scheduler.active)

    def test_invalid_blocked_report_is_requeued_instead_of_blocked(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
            report_parser=lambda _report, _phase: Decision(
                token="BLOCKED",
                event="block",
                reason="parsed",
                also_risk=False,
            ),
            terminal_validator=lambda _task, _decision, _report: [
                "role_confusion",
                "review_not_completed",
            ],
        )
        scheduler.active["thread-1"] = scheduler.task_for(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
        )

        decision = scheduler.absorb_report(
            "thread-1",
            "BLOCKED\n整卷全量审核未执行。",
        )

        self.assertEqual(decision.token, "TERMINAL_INVALID")
        self.assertEqual(queue.calls[-1][0], "complete")
        self.assertEqual(
            queue.calls[-1][3],
            f"{CAMPAIGN_PREFIX}terminal_validation_failed"
            "|errors=role_confusion,review_not_completed",
        )
        self.assertEqual(app.calls[-1], ("archive", "thread-1"))

    def test_valid_blocked_report_keeps_block_event(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
            report_parser=lambda _report, _phase: Decision(
                token="BLOCKED",
                event="block",
                reason="parsed",
                also_risk=False,
            ),
            terminal_validator=lambda _task, _decision, _report: [],
        )
        scheduler.active["thread-1"] = scheduler.task_for(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
        )

        decision = scheduler.absorb_report("thread-1", "BLOCKED\nfull report")

        self.assertEqual(decision.token, "BLOCKED")
        self.assertEqual(queue.calls[-1][0], "block")
        self.assertEqual(
            queue.calls[-1][3],
            f"{CAMPAIGN_PREFIX}source_or_license_blocked",
        )

    def test_invalid_historical_block_is_cleared_through_queue_event(self) -> None:
        queue = RecordingQueue()
        app = RecordingApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=queue,
            campaign_prefix=CAMPAIGN_PREFIX,
        )
        record = type(
            "Record",
            (),
            {
                "candidate": Candidate(
                    "content/1977/a.tex",
                    "source/1977/a.pdf",
                ),
                "thread_id": "thread-old",
                "errors": ("role_confusion",),
            },
        )()

        scheduler.invalidate_recorded_block(record)

        self.assertEqual(
            queue.calls[-1],
            (
                "complete",
                "content/1977/a.tex",
                "thread-old",
                f"{CAMPAIGN_PREFIX}terminal_validation_failed"
                "|errors=role_confusion",
            ),
        )
        self.assertEqual(queue.applied, 1)


class CampaignRunnerAuditTests(unittest.TestCase):
    def test_recovered_interrupted_turn_is_requeued_immediately(self) -> None:
        class InterruptedApp(RecordingApp):
            def read_thread(self, thread_id: str) -> dict[str, object]:
                self.calls.append(("read_thread", thread_id))
                return {
                    "turns": [
                        {
                            "id": "turn-1",
                            "status": "interrupted",
                            "items": [],
                        }
                    ]
                }

        app = InterruptedApp()
        event_queue = RecordingQueue()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=event_queue,
            campaign_prefix=CAMPAIGN_PREFIX,
        )
        scheduler.active["thread-1"] = scheduler.task_for(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
            datetime.now(timezone.utc) - timedelta(minutes=2),
        )
        runner = CampaignRunner.__new__(CampaignRunner)
        runner.app = app
        runner.scheduler = scheduler
        runner.stale_minutes = 30
        runner.timeout_minutes = 60
        runner.poll_seconds = 5
        runner.recovered_thread_ids = {"thread-1"}
        runner.overdue_seen = {}
        runner.turn_errors = {}
        runner.capacity_backoff_until = 0.0
        runner.capacity_backoff_seconds = 60.0
        runner.active_probe_cursor = 0

        changed = runner._inspect_active()

        self.assertTrue(changed)
        self.assertEqual(
            event_queue.calls[-1],
            (
                "complete",
                "content/1977/a.tex",
                "thread-1",
                f"{CAMPAIGN_PREFIX}turn_runtime_error",
            ),
        )
        self.assertIn(("archive", "thread-1"), app.calls)
        self.assertNotIn("thread-1", scheduler.active)

    def test_proactive_probe_does_not_requeue_transient_interrupted_turn(
        self,
    ) -> None:
        class InterruptedApp(RecordingApp):
            def read_thread(self, thread_id: str) -> dict[str, object]:
                self.calls.append(("read_thread", thread_id))
                return {
                    "turns": [
                        {
                            "id": "turn-1",
                            "status": "interrupted",
                            "items": [],
                        }
                    ]
                }

        app = InterruptedApp()
        event_queue = RecordingQueue()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=event_queue,
            campaign_prefix=CAMPAIGN_PREFIX,
        )
        scheduler.active["thread-1"] = scheduler.task_for(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
            datetime.now(timezone.utc) - timedelta(minutes=2),
        )
        runner = CampaignRunner.__new__(CampaignRunner)
        runner.app = app
        runner.scheduler = scheduler
        runner.stale_minutes = 30
        runner.timeout_minutes = 60
        runner.poll_seconds = 5
        runner.recovered_thread_ids = set()
        runner.overdue_seen = {}
        runner.turn_errors = {}
        runner.capacity_backoff_until = 0.0
        runner.capacity_backoff_seconds = 60.0
        runner.active_probe_cursor = 0

        changed = runner._inspect_active()

        self.assertFalse(changed)
        self.assertEqual(event_queue.calls, [])
        self.assertIn(("read_thread", "thread-1"), app.calls)
        self.assertNotIn(("archive", "thread-1"), app.calls)
        self.assertIn("thread-1", scheduler.active)

    def test_proactive_probe_rotates_in_bounded_groups_of_eight(self) -> None:
        class RunningApp(RecordingApp):
            def read_thread(self, thread_id: str) -> dict[str, object]:
                self.calls.append(("read_thread", thread_id))
                return {
                    "turns": [
                        {
                            "id": "turn-1",
                            "status": "inProgress",
                            "items": [],
                        }
                    ]
                }

        app = RunningApp()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=RecordingQueue(),
            campaign_prefix=CAMPAIGN_PREFIX,
        )
        activated_at = datetime.now(timezone.utc) - timedelta(minutes=2)
        for index in range(9):
            thread_id = f"thread-{index + 1}"
            scheduler.active[thread_id] = scheduler.task_for(
                Candidate(
                    f"content/1977/{index + 1}.tex",
                    f"source/1977/{index + 1}.pdf",
                ),
                "FRESH_REVIEW",
                thread_id,
                activated_at,
            )
        runner = CampaignRunner.__new__(CampaignRunner)
        runner.app = app
        runner.scheduler = scheduler
        runner.stale_minutes = 30
        runner.timeout_minutes = 60
        runner.poll_seconds = 5
        runner.recovered_thread_ids = set()
        runner.overdue_seen = {}
        runner.turn_errors = {}
        runner.capacity_backoff_until = 0.0
        runner.capacity_backoff_seconds = 60.0
        runner.active_probe_cursor = 0

        runner._inspect_active()
        first_probe = [
            value for kind, value in app.calls if kind == "read_thread"
        ]
        runner._inspect_active()
        all_probes = [
            value for kind, value in app.calls if kind == "read_thread"
        ]

        self.assertEqual(len(first_probe), 8)
        self.assertNotIn("thread-9", first_probe)
        self.assertEqual(len(all_probes), 16)
        self.assertIn("thread-9", all_probes[8:])

    def test_terminal_model_capacity_error_is_classified_and_starts_backoff(self) -> None:
        class NotificationApp(RecordingApp):
            def __init__(self) -> None:
                super().__init__()
                self.notifications = [
                    {
                        "method": "error",
                        "params": {
                            "threadId": "thread-1",
                            "turnId": "turn-1",
                            "willRetry": False,
                            "error": {
                                "message": "Selected model is at capacity.",
                                "codexErrorInfo": "serverOverloaded",
                            },
                        },
                    },
                    {
                        "method": "turn/completed",
                        "params": {
                            "threadId": "thread-1",
                            "turn": {
                                "id": "turn-1",
                                "status": "failed",
                                "items": [],
                            },
                        },
                    },
                ]

            def next_notification(self, timeout: float | None = None):
                del timeout
                if self.notifications:
                    return self.notifications.pop(0)
                raise queue.Empty

            def read_thread(self, thread_id: str) -> dict[str, object]:
                self.calls.append(("read_thread", thread_id))
                return {
                    "turns": [
                        {
                            "id": "turn-1",
                            "status": "failed",
                            "items": [],
                            "error": None,
                        }
                    ]
                }

        app = NotificationApp()
        event_queue = RecordingQueue()
        scheduler = Scheduler(
            repo_root=Path("/repo"),
            app=app,
            queue=event_queue,
            campaign_prefix=CAMPAIGN_PREFIX,
        )
        scheduler.active["thread-1"] = scheduler.task_for(
            Candidate("content/1977/a.tex", "source/1977/a.pdf"),
            "FRESH_REVIEW",
            "thread-1",
        )
        runner = CampaignRunner.__new__(CampaignRunner)
        runner.app = app
        runner.scheduler = scheduler
        runner.overdue_seen = {}
        runner.recovered_thread_ids = set()
        runner.turn_errors = {}
        runner.capacity_backoff_until = 0.0
        runner.capacity_backoff_seconds = 60.0

        changed = runner._drain_notifications(0.01)

        self.assertTrue(changed)
        self.assertGreater(runner.capacity_backoff_until, 0.0)
        self.assertEqual(
            event_queue.calls[-1][3],
            f"{CAMPAIGN_PREFIX}model_capacity_error",
        )

    def test_startup_audit_requeues_invalid_recorded_blocks(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            content = root / "content/1977/a.tex"
            provenance = root / "provenance/solutions/1977/a.md"
            worklist = root / "worklist.tsv"
            events = root / "events.tsv"
            manifest = root / "manifest.tsv"
            filtered = root / "filtered.tsv"
            content.parent.mkdir(parents=True)
            provenance.parent.mkdir(parents=True)
            content.write_text("\\chapter{测试卷}\n", encoding="utf-8")
            provenance.write_text(
                "# Paper\n\n## Sources\n\n## Blocked\n\n- 第1题：无来源。\n",
                encoding="utf-8",
            )
            worklist.write_text(
                "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
                "content/1977/a.tex\tsource/1977/a.pdf\t1\t"
                "provenance/solutions/1977/a.md\n",
                encoding="utf-8",
            )
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-10T00:00:00+08:00\tblock\tcontent/1977/a.tex\tt1\t"
                f"{CAMPAIGN_PREFIX}source_or_license_blocked\n",
                encoding="utf-8",
            )
            manifest.write_text(
                "content_path\tsource_pdf\tstatus\tactive_agent_id\n",
                encoding="utf-8",
            )
            thread = {
                "turns": [
                    {
                        "status": "completed",
                        "items": [
                            {
                                "type": "agentMessage",
                                "phase": "final_answer",
                                "text": (
                                    "BLOCKED\n"
                                    "整卷全量审核结论：未执行，没有 create_thread。\n"
                                    "修改文件：无。\n"
                                    "来源覆盖概况：未检索。\n"
                                    "答案来源一致性核验：未执行。\n"
                                    "隔离编译：未执行。\n"
                                    "临时文件已清理：未创建。\n"
                                    "残留风险：工作未完成。\n"
                                    "未能按 AGENTS.md 完成整卷全量自查。\n"
                                ),
                            }
                        ],
                    }
                ]
            }

            class AuditApp(RecordingApp):
                def read_thread(self, thread_id: str) -> dict[str, object]:
                    self.calls.append(("read_thread", thread_id))
                    return thread

            runner = CampaignRunner(
                repo_root=root,
                source_worklist=worklist,
                filtered_worklist=filtered,
                manifest=manifest,
                events=events,
                app=AuditApp(),
            )
            self.addCleanup(runner.executor.shutdown, wait=False)
            queue = RecordingQueue()
            runner.queue = queue
            runner.scheduler.queue = queue
            runner.scheduler.report_parser = (
                lambda _report, _phase: Decision(
                    token="BLOCKED",
                    event="block",
                    reason="parsed",
                    also_risk=False,
                )
            )

            invalidated = runner._audit_recorded_blocks()

            self.assertEqual(invalidated, 1)
            self.assertEqual(queue.calls[-1][0], "complete")
            self.assertEqual(
                queue.calls[-1][3],
                f"{CAMPAIGN_PREFIX}terminal_validation_failed"
                "|errors=role_confusion,review_not_completed,"
                "source_validation_not_completed,compile_not_completed,"
                "self_check_not_completed,provenance_sources_missing",
            )


if __name__ == "__main__":
    unittest.main()
