#!/usr/bin/env python3
"""Mechanical Codex thread scheduler for the online solution campaign.

The queue TSV files remain authoritative.  This process owns only transient
in-memory RPC state and a mechanically derived filtered worklist in ``tmp/``.
"""

from __future__ import annotations

import argparse
import base64
import csv
import hashlib
import json
import os
import queue
import re
import subprocess
import sys
import tempfile
import threading
import time
from collections import deque
from concurrent.futures import Future, ThreadPoolExecutor
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Callable, Iterable, Protocol, Sequence
from urllib.parse import urlsplit


DEFAULT_CAMPAIGN_PREFIX = "online_solution_backfill_2026-08-10:"
DEFAULT_MODEL = "gpt-5.6-luna"
DEFAULT_EFFORT = "high"
ACTIVE_PROBE_BATCH_SIZE = 8
QUEUE_SUMMARY_RE = re.compile(
    r"active_count=(?P<active>\d+)\s+free_slots=(?P<free>\d+)"
    r"\s+candidates=(?P<candidates>\d+)\s+stale=(?P<stale>\d+)"
)
STALE_WARNING_RE = re.compile(
    r"stale_active_agent=(?P<thread>[^\t]+)\tpath=(?P<path>[^\t]+)"
    r"\tage_min=(?P<age>\d+)"
)
VALIDATION_RETRY_SUFFIXES = frozenset({"terminal_validation_failed"})
OPERATIONAL_RETRY_SUFFIXES = frozenset(
    {
        "report_protocol_error",
        "model_capacity_error",
        "turn_runtime_error",
        "stale_timeout",
        "thread_start_failed",
        "turn_start_failed",
    }
)
UNACCEPTED_RETRY_SUFFIXES = (
    VALIDATION_RETRY_SUFFIXES | OPERATIONAL_RETRY_SUFFIXES
)


@dataclass(frozen=True)
class Candidate:
    content_path: str
    source_pdf: str


@dataclass(frozen=True)
class Decision:
    token: str
    event: str
    reason: str
    also_risk: bool


@dataclass(frozen=True)
class ActiveTask:
    candidate: Candidate
    mode: str
    thread_id: str
    activated_at: datetime | None = None
    file_state: tuple[tuple[str, str | None], ...] = ()
    require_file_state: bool = False

    @property
    def phase(self) -> str:
        return "review" if self.mode == "FRESH_REVIEW" else "initial"


@dataclass(frozen=True)
class InvalidRecordedBlock:
    candidate: Candidate
    thread_id: str
    errors: tuple[str, ...]


@dataclass(frozen=True)
class StaleWarning:
    thread_id: str
    content_path: str
    age_minutes: int


@dataclass(frozen=True)
class QueueSnapshot:
    active_count: int
    free_slots: int
    candidates: list[Candidate]
    stale: list[StaleWarning]


@dataclass(frozen=True)
class ReviewHistory:
    activation_attempts: int
    completed_content_rounds: int
    unaccepted_retries: int
    validation_retries: int
    operational_retries: int
    validation_errors: tuple[str, ...] = ()
    content_state_cycle: bool = False
    provenance_state_cycle: bool = False

    @property
    def current_content_round(self) -> int:
        return self.completed_content_rounds + 1


def _read_tsv(path: Path) -> list[dict[str, str]]:
    with path.open("r", encoding="utf-8", newline="") as handle:
        return list(csv.DictReader(handle, delimiter="\t"))


def derive_blocked_paths(events_path: Path, campaign_prefix: str) -> set[str]:
    blocked: set[str] = set()
    for row in _read_tsv(events_path):
        if not row.get("reason", "").startswith(campaign_prefix):
            continue
        if row.get("event") == "block":
            blocked.add(row["content_path"])
        elif row.get("event") in {"activate", "complete", "pass", "reopen"}:
            blocked.discard(row["content_path"])
    return blocked


def build_filtered_worklist(
    source_path: Path,
    events_path: Path,
    output_path: Path,
    campaign_prefix: str,
) -> tuple[int, int]:
    """Atomically regenerate a read-only campaign worklist without blocked rows."""
    blocked = derive_blocked_paths(events_path, campaign_prefix)
    with source_path.open("r", encoding="utf-8", newline="") as source:
        reader = csv.DictReader(source, delimiter="\t")
        fieldnames = reader.fieldnames
        if not fieldnames or "content_path" not in fieldnames:
            raise ValueError(f"invalid worklist header: {source_path}")
        kept_rows = [row for row in reader if row["content_path"] not in blocked]

    output_path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(
        "w",
        encoding="utf-8",
        newline="",
        dir=output_path.parent,
        prefix=f".{output_path.name}.",
        delete=False,
    ) as temporary:
        writer = csv.DictWriter(
            temporary, fieldnames=fieldnames, delimiter="\t", lineterminator="\n"
        )
        writer.writeheader()
        writer.writerows(kept_rows)
        temporary_path = Path(temporary.name)
    os.replace(temporary_path, output_path)
    return len(kept_rows), len(blocked)


def parse_queue_stdout(stdout: str) -> list[Candidate]:
    candidates: list[Candidate] = []
    for line_number, raw_line in enumerate(stdout.splitlines(), start=1):
        if not raw_line.strip():
            continue
        fields = raw_line.split("\t")
        if len(fields) != 2 or not all(field.strip() for field in fields):
            raise ValueError(f"invalid queue candidate line {line_number}: {raw_line!r}")
        candidates.append(Candidate(fields[0], fields[1]))
    return candidates


def select_dispatch_candidates(
    candidates: Iterable[Candidate],
    *,
    allowed_paths: set[str],
    blocked_paths: set[str],
    pending_paths: set[str],
    room: int,
) -> list[Candidate]:
    if room <= 0:
        return []
    eligible = (
        candidate
        for candidate in candidates
        if candidate.content_path in allowed_paths
        and candidate.content_path not in blocked_paths
        and candidate.content_path not in pending_paths
    )
    selected: list[Candidate] = []
    for candidate in eligible:
        selected.append(candidate)
        if len(selected) == room:
            break
    return selected


def provenance_path(content_path: str) -> str:
    path = Path(content_path)
    if not path.parts or path.parts[0] != "content" or path.suffix != ".tex":
        raise ValueError(f"invalid content path: {content_path}")
    return str(Path("provenance", "solutions", *path.parts[1:]).with_suffix(".md"))


def capture_allowed_file_state(
    repo_root: Path,
    candidate: Candidate,
) -> tuple[tuple[str, str | None], ...]:
    paths = (
        candidate.content_path,
        provenance_path(candidate.content_path),
    )
    state: list[tuple[str, str | None]] = []
    for relative in paths:
        path = repo_root / relative
        digest = hashlib.sha256(path.read_bytes()).hexdigest() if path.is_file() else None
        state.append((relative, digest))
    return tuple(state)


def changed_state_metadata(
    baseline: tuple[tuple[str, str | None], ...],
    current: tuple[tuple[str, str | None], ...],
) -> str:
    """Encode changed allowed-file hashes in an event reason audit suffix."""

    def labelled(
        state: tuple[tuple[str, str | None], ...],
    ) -> dict[str, str | None]:
        result: dict[str, str | None] = {}
        for path, digest in state:
            if path.startswith("content/"):
                result["content"] = digest
            elif path.startswith("provenance/solutions/"):
                result["provenance"] = digest
        return result

    before = labelled(baseline)
    after = labelled(current)
    changed = [
        label
        for label in ("content", "provenance")
        if after.get(label) != before.get(label)
    ]
    if not changed:
        return ""
    content_digest = after.get("content") or "-"
    provenance_digest = after.get("provenance") or "-"
    return (
        f"|state=content:{content_digest},provenance:{provenance_digest}"
        f";changed={','.join(changed)}"
    )


def _parse_changed_state_metadata(
    metadata: str,
) -> tuple[dict[str, str], set[str]] | None:
    match = re.fullmatch(
        r"state=content:(?P<content>[0-9a-f]{64}|-),"
        r"provenance:(?P<provenance>[0-9a-f]{64}|-);"
        r"changed=(?P<changed>content|provenance|content,provenance)",
        metadata,
    )
    if not match:
        return None
    digests = {
        "content": match.group("content"),
        "provenance": match.group("provenance"),
    }
    return digests, set(match.group("changed").split(","))


def capture_recovered_file_state(
    repo_root: Path,
    candidate: Candidate,
    activated_at: datetime | None,
) -> tuple[tuple[str, str | None], ...]:
    """Recover a trustworthy baseline only when no allowed file changed since activate."""
    if activated_at is None:
        return ()
    for relative in (
        candidate.content_path,
        provenance_path(candidate.content_path),
    ):
        path = repo_root / relative
        if (
            path.exists()
            and datetime.fromtimestamp(path.stat().st_mtime, timezone.utc)
            > activated_at
        ):
            return ()
    return capture_allowed_file_state(repo_root, candidate)


def mode_for_path(events_path: Path, content_path: str, campaign_prefix: str) -> str:
    evidence_free_suffixes = {
        "stale_timeout",
        "thread_start_failed",
        "turn_start_failed",
    }
    for row in _read_tsv(events_path):
        if row.get("content_path") != content_path or row.get("event") != "complete":
            continue
        reason = row.get("reason", "")
        if not reason.startswith(campaign_prefix):
            continue
        suffix = reason[len(campaign_prefix) :]
        if suffix not in evidence_free_suffixes:
            return "FRESH_REVIEW"
    return "INITIAL"


def review_history_for_path(
    events_path: Path,
    content_path: str,
    campaign_prefix: str,
) -> ReviewHistory:
    """Derive content rounds and infrastructure retries from the audit log."""
    activation_ids: list[str] = []
    content_outcomes: set[str] = set()
    validation_retries: set[str] = set()
    operational_retries: set[str] = set()
    validation_errors: tuple[str, ...] = ()
    changed_states: dict[str, set[str]] = {
        "content": set(),
        "provenance": set(),
    }
    state_cycles = {
        "content": False,
        "provenance": False,
    }
    for row in _read_tsv(events_path):
        if (
            row.get("content_path") != content_path
            or not row.get("reason", "").startswith(campaign_prefix)
        ):
            continue
        event = row.get("event")
        thread_id = row.get("agent_id", "")
        if event == "activate":
            activation_ids.append(thread_id)
            continue
        if event == "complete":
            reason_suffix = row["reason"][len(campaign_prefix) :]
            suffix, _, metadata = reason_suffix.partition("|")
            if suffix == "changed_needs_fresh_review" and metadata:
                parsed_state = _parse_changed_state_metadata(metadata)
                if parsed_state:
                    digests, changed_labels = parsed_state
                    for label in changed_labels:
                        digest = digests[label]
                        if digest == "-":
                            continue
                        if digest in changed_states[label]:
                            state_cycles[label] = True
                        changed_states[label].add(digest)
            if suffix in UNACCEPTED_RETRY_SUFFIXES:
                if suffix in VALIDATION_RETRY_SUFFIXES:
                    validation_retries.add(thread_id)
                    errors_prefix = "errors="
                    if metadata.startswith(errors_prefix):
                        validation_errors = tuple(
                            error
                            for error in metadata[len(errors_prefix) :].split(",")
                            if re.fullmatch(r"[a-z][a-z0-9_]*", error)
                        )
                else:
                    operational_retries.add(thread_id)
                content_outcomes.discard(thread_id)
            else:
                content_outcomes.add(thread_id)
                validation_errors = ()
            continue
        if event in {"block", "pass"}:
            content_outcomes.add(thread_id)
            validation_errors = ()

    activated = set(activation_ids)
    unaccepted_retries = validation_retries | operational_retries
    return ReviewHistory(
        activation_attempts=len(activation_ids),
        completed_content_rounds=len(
            (content_outcomes - unaccepted_retries) & activated
        ),
        unaccepted_retries=len(unaccepted_retries & activated),
        validation_retries=len(validation_retries & activated),
        operational_retries=len(operational_retries & activated),
        validation_errors=validation_errors,
        content_state_cycle=state_cycles["content"],
        provenance_state_cycle=state_cycles["provenance"],
    )


def build_worker_prompt(
    candidate: Candidate,
    mode: str,
    repo_root: Path,
    *,
    content_round: int = 1,
    unaccepted_retries: int = 0,
    validation_retries: int = 0,
    operational_retries: int = 0,
    validation_errors: tuple[str, ...] = (),
    content_state_cycle: bool = False,
    provenance_state_cycle: bool = False,
    allow_direct_solutions: bool = False,
    require_multi_source_cross_validation: bool = False,
    reasoning_effort: str = DEFAULT_EFFORT,
) -> str:
    if mode not in {"INITIAL", "FRESH_REVIEW"}:
        raise ValueError(f"invalid mode: {mode}")
    provenance = provenance_path(candidate.content_path)
    task_description = (
        f"对 {candidate.content_path} 做整卷全量审核。优先核对原 PDF 和可靠现成来源；"
        "对仍无 `answer`/`solution` 的题，独立推导并直接补入完整、详细、不得跳步的"
        " `solution`，再复核整卷既有内容与排版。"
        if allow_direct_solutions
        else (
            f"对 {candidate.content_path} 做整卷全量审核，补入网上可靠现成答案或"
            "获准原样转载的完整解析，并复核整卷既有内容与排版。"
        )
    )
    solution_policy = (
        """
- 用户明确授权独立推导并直接撰写详细解答；无可靠现成答案或无转载许可不再是缺口题的阻塞理由。
- 对每道仍无 `answer`/`solution` 的题，必须从原 PDF/现稿题干独立完成求解并写入 `solution`。不得只写最终答案或跳步；必须保留每一步必要推导、分类讨论、计算和结论，选择题和填空题也必须给出完整理由。
- 不得根据已有最终答案反向拼凑伪解析。若现稿已有短答案，必须先独立求解再核对；不一致时重新检查全过程并修正明显错误。
- 可以使用可靠公开来源交叉核验，但搜索摘要、OCR、pdftotext、CAS 或计算器输出不能替代完整推导。题目真值仍以原 PDF 清晰页面为准。
- 每卷在 provenance 新增或更新一条独立推导记录，字段格式为：`url: N/A`、`title: Luna xhigh independent derivation`、`accessed: YYYY-MM-DD`、`source_kind: independent_derivation`、`reuse_basis: user_authorized_direct_solution`、`coverage: 实际独立求解题号`。不得伪造网址。
- 已由独立推导解决的条目必须从 `Blocked` 移除；只有原 PDF 缺页、题干残缺、关键图片缺失且无法确定题意等客观硬阻塞才保留 `Blocked`。
"""
        if allow_direct_solutions
        else """
- 必须浏览实际可访问的来源页面/PDF；搜索摘要、OCR、pdftotext 只可定位，不能定稿。
- 不得独立解题、根据答案反推解析、把多个来源拼成新解析。
- 把题目表达式手动输入 Symbolab、WolframAlpha、计算器、CAS 或类似在线计算工具所得页面属于独立计算，不是现成答案来源；不得据此补答案、纠错或裁决冲突。
- provenance 已登记来源冲突时必须保持答案缺失和 Blocked；普通第三方、题库、视频、博客或计算工具出现某一结果不能解除冲突。只有官方答案、评分标准或权威程度明确更高的精确同题来源才能解除冲突。
- 完整解析只有用户提供、公版、开放许可或权利人明确允许完整转载时才能原样移植；保留全部文字、公式、推导步骤和结论，不合并、不删减、不改写，只按仓库规范调整 LaTeX 环境、宏、标点和断行。
- 官方或可信第三方来源若无完整转载许可，只能支持短答案，不得复制完整解析。
- 匿名、无法核验、登录/付费不可访问的来源不用；来源冲突时不得猜测。
- 必须逐项对照 provenance 中实际可访问的来源，完成答案来源一致性核验；发现明显错误时直接纠正允许范围内 TeX 与对应来源记录。不得独立推导；无可靠来源或来源冲突则保持缺失并完整登记 Blocked。
- 若既有短答案无可靠来源支持，删除该答案并登记 Blocked；若来源真正冲突，保持缺失，不猜测。
"""
    )
    blocked_protocol = (
        "BLOCKED：本轮零修改，且仅存在原 PDF 缺页、题干残缺、关键图片缺失等"
        "导致无法确定题意的客观硬阻塞；对应 Blocked 记录必须完整。"
        if allow_direct_solutions
        else (
            "BLOCKED：本轮零修改，剩余缺口无可靠可用来源、来源冲突、许可不足"
            "或依赖无法处理的图片；对应 Blocked 记录必须已经存在且完整。"
        )
    )
    multi_source_policy = (
        """
多来源交叉验证闸门：
- 本轮以消歧现有 Blocked 项为重点，但仍须整卷全量审核。每个现有 Blocked 项至少寻找两个相互独立、实际可访问的网络来源，并与仓库原 PDF 清晰页面逐项比对；两个来源须来自两个不同注册域名，镜像、转载、聚合页和同一机构的不同子域名不得冒充独立来源。
- 优先级为官方试题/答案/评分标准、教育考试院或命题机构勘误、权威出版社/教育机构的精确同题资料；普通题库只能作为辅助证据。不得只看搜索摘要，必须打开正文页面或 PDF 核验精确题干、图形、条件、答案和版本。
- 对每个实际使用的来源，在 provenance 记录真实 URL、标题、访问日期、source_kind、reuse_basis 和精确覆盖题号；coverage 必须说明该来源对争议条件、勘误、缺图或答案提供了什么证据。
- 只有原 PDF 与至少两个独立可靠网络来源足以形成明确结论时，才可解除对应 Blocked；若网络版本彼此转抄、与原 PDF 不是同一版本、仍相互冲突，或不足以唯一确定题意，证据不足时必须继续保留 Blocked，不得猜测。
- 最终回报必须单列“多来源交叉验证结论：”，逐项说明独立来源数量、是否同题同版本、与原 PDF 的一致或冲突关系及是否解除阻塞。
"""
        if require_multi_source_cross_validation
        else ""
    )
    convergence = (
        """
复审收敛规则：本轮必须独立重做整卷需要答案或解析的题，并核对现稿每一步。不得把“上一线程已经写过”当作正确性证据，也不得仅为措辞、排序、美化或重复来源修改文件。发现缺步、错误计算、遗漏分类讨论、答案不一致或规则违规时直接修正并回报 CHANGED；全部详细解答正确完整且排版合规时零修改回报 PASS。只有原 PDF 缺页、题干残缺或关键图片缺失导致题意客观无法确定时，才可零修改回报 BLOCKED。
"""
        if mode == "FRESH_REVIEW" and allow_direct_solutions
        else """
复审收敛规则：本轮以独立验收现稿为主。必须实际访问已记录来源并核对整卷，但不得仅为增加不改善答案或解析覆盖的重复来源而修改 provenance，不得把主观排版偏好当作修改理由，也不得撤销后又恢复符合明确规则的既有改动。发现明确内容错误、来源不一致或规则违规时仍须直接修正并回报 CHANGED；若现稿答案与来源一致、排版符合明确规则，剩余缺口均已完整登记且只能因来源或许可阻塞，则零修改回报 BLOCKED。
"""
        if mode == "FRESH_REVIEW"
        else ""
    )
    round_context = (
        f"当前为第 {content_round} 个内容轮次。"
        + (
            f"另有 {unaccepted_retries} 次未验收重试"
            f"（验收失败 {validation_retries}，"
            f"协议/运行失败 {operational_retries}），不计入内容轮次。"
            if unaccepted_retries
            else ""
        )
    )
    high_round_gate = (
        """
高轮次收敛闸门：此前已有至少三个有效内容轮次，本轮仍须整卷全量审核，但不得在两个答案或文件状态之间反复覆盖。
- 对拟修改的答案或推导，先在不参考现稿结论的情况下从题干重新完整求解，再逐步比对；必要时用第二种独立方法或可靠精确同题来源交叉验证。
- 只修正可明确定位的逻辑错误、漏解、漏步、计算错误、原 PDF 内容不一致或规则第二部明确禁止的排版；不得因同义改写、排序、美化或重复来源修改文件。
- 不得仅为记录本轮复算或内容轮次修改 provenance，不得改写既有独立推导记录的 coverage、标题、日期或措辞；若现有独立推导记录已准确覆盖整卷，保持来源记录零修改。
- 若重新求解与现稿结论不一致，必须检查两套推导的首个分歧点并解决矛盾，不得只替换最终答案。
- 试验性改动只能在 `tmp/` 副本中进行；确认存在客观修正后才修改授权文件。
- 全部详细解答经独立重算正确完整时零修改回报 PASS；只有题意因原卷残缺而无法确定时回报 BLOCKED。
"""
        if mode == "FRESH_REVIEW"
        and content_round >= 4
        and allow_direct_solutions
        else """
高轮次收敛闸门：此前已有至少三个有效内容轮次，本轮仍须整卷全量审核，但修改必须有客观必要性。
- 只允许修正：可靠来源或原 PDF 直接证明的内容错误、规则第二部明确禁止的排版、来源记录缺少必填字段或与正文覆盖事实不一致。
- 不得因措辞偏好、同义改写、排序、美化、重复来源、无新增覆盖的检索结果修改文件；不得刷新 accessed 日期。
- 答案反转闸门：如拟修改现有且已登记来源的短答案，不得仅凭同一来源图片的再次视觉读取直接覆盖；必须取得至少两个相互独立且结论一致的可靠来源，其中至少一个是官方答案、评分标准或权威程度明确更高的精确同题来源。证据不足或来源无法消歧时，删除该短答案并逐题登记来源冲突；禁止在两个答案值之间反复覆盖。
- 动手前先核实客观依据；若拟改事项不属于上述三类，保持现稿。
- 试验性改动只能在 `tmp/` 副本中进行，禁止先改正式文件再恢复原样；确认存在客观修正后才修改授权文件。
- 若只剩来源或许可阻塞且现有记录完整，必须零修改回报 BLOCKED；无缺口且全部验收通过则零修改回报 PASS。
"""
        if mode == "FRESH_REVIEW" and content_round >= 4
        else ""
    )
    cycle_labels = [
        label
        for detected, label in (
            (content_state_cycle, "正文文件已回到此前出现过的内容哈希"),
            (provenance_state_cycle, "来源记录已回到此前出现过的内容哈希"),
        )
        if detected
    ]
    state_cycle_gate = (
        """
文件状态回环闸门：机械审计已发现本卷发生文件状态回环："""
        + "；".join(cycle_labels)
        + """。
- 不得再凭最终答案印象反转数字、区间、公式或答案，也不得恢复此前被改掉的措辞或版式。
- 若拟再次改动发生回环的文件，必须从原 PDF 题干开始完整重算，在不参考现稿结论的情况下得到答案，并用第二种独立方法或可靠精确同题来源交叉验证；回报中说明矛盾的首个分歧点已解决。
- 两次独立推导仍不一致时保持现稿并回报 RISK，不得继续来回覆盖；一致且现稿正确完整时零修改回报 PASS。
"""
        if cycle_labels and allow_direct_solutions
        else """
文件状态回环闸门：机械审计已发现本卷发生文件状态回环："""
        + "；".join(cycle_labels)
        + """。
- 不得再凭单次视觉读取反转数字、区间、公式或答案，也不得恢复此前已被改掉的措辞或版式。
- 若拟再次改动发生回环的文件，必须同时核对原 PDF 清晰页面与另一独立可靠精确同题来源，并在回报中明确两者一致；证据不足时保持现稿，不得继续来回覆盖。
- 若现稿经两项证据确认正确且只剩来源或许可阻塞，零修改回报 BLOCKED；无缺口则零修改回报 PASS。
"""
        if cycle_labels
        else ""
    )
    validation_feedback = (
        "\n上一未验收回报的机械失败项（稳定代码）："
        + "、".join(validation_errors)
        + "。本轮必须逐项检查并修正对应的客观问题或回报缺项，"
        "不得原样重复上一回报。\n"
        if validation_errors
        else ""
    )
    return f"""使用 gpt-5.6-luna、reasoning_effort={reasoning_effort}。

角色硬约束：你就是内容工作线程，不是 Root 调度线程。你已经由 Root 机械创建并获得整卷内容工作授权；AGENTS.md 中“主线程（Root）只做调度”不适用于你当前角色，“工作线程做全部内容工作”正是你的职责。必须由你本人直接执行整卷内容工作，不得再创建、派发或委托任何下级线程，不得调用 create_thread、fork_thread、spawn_agent 或其他代理接口。缺少 create_thread 接口不是阻塞理由。

先读 AGENTS.md，再读 docs/排版规则.md 第二部（工作线程排版执行），不要读第一部；再读 provenance/solutions/README.md。用户已授权联网检索公开来源。

MODE={mode}
{round_context}
任务：{task_description}
原 PDF：{candidate.source_pdf}
来源记录：{provenance}
工作目录：{repo_root}
{convergence}
{high_round_gate}
{state_cycle_gate}
{validation_feedback}

可修改范围仅限：{candidate.content_path} 与 {provenance}。不得修改其他 TeX、其他试卷来源记录、题图、manifest、events、规则、工具、索引或 Git 状态。若完整解析依赖当前不存在的图片，不得自行重绘或裁图，记录阻塞。

执行要求：
{solution_policy}
{multi_source_policy}
- 新建或修复来源记录时，每条来源标题必须使用 `### Source N`；旧的 `### N. 标题`、`### 原始试卷`、`### 第N题` 等非规范标题须一次性规范为 `### Source N`，字段内容保持不变。
- R4-18 只禁止用 `\\,`、`\\!`、`\\:`、`\\;` 充当公式分隔或尾注连接，不得把它误读为全局禁用这些命令。积分与微分之间、系数与变量之间、函数名与可伸缩括号之间等既有数学排印间距，只要不承担正文标点或尾注连接作用，就保持原样；不得仅为删除或恢复这种语义间距而修改。
- 正文不放 URL。逐条在 {provenance} 记录 url、title、accessed（YYYY-MM-DD）、source_kind、reuse_basis、coverage；仍缺失的题逐题写入 Blocked。来源记录不得粘贴大段正文。
- 整卷全量复核中，如发现有可靠来源支持的既有内容错误或排版问题，直接修正；不得只核缺口。
- 修改后必须用 tmp/ 下隔离 wrapper 编译单卷并做必要视觉检查；不得编译 Compilation.tex 或 Compilation-answer.tex。记录结论后立即清理本轮 wrapper、日志、中间 PDF、渲染页和专用临时目录。

最终回报第一个非空白词必须单独占一行，且只能是以下之一；首词前不得有标题、列表符、标点或 Markdown 围栏：
- CHANGED：本轮改过任一文件；即使仍有阻塞也必须用 CHANGED。
- CHECKED：仅 MODE=INITIAL，整卷核查无改动。
- PASS：仅 MODE=FRESH_REVIEW，整卷零修改、已无答案/解析缺口、来源和许可记录完整、隔离编译通过。
- {blocked_protocol}
- RISK：本轮零修改但存在其他不能终审的问题。

首词后必须说明：试卷、整卷全量审核结论、修改文件、来源覆盖概况、答案来源一致性核验结论、隔离编译命令与结果、临时文件已清理、残留风险。不得列局部核查清单。末尾必须明确“已按 AGENTS.md、docs/排版规则.md 第二部和 provenance/solutions/README.md 完成整卷全量自查”。
"""


POSITIVE_SELF_CHECK = (
    "已按 AGENTS.md、docs/排版规则.md 第二部和 "
    "provenance/solutions/README.md 完成整卷全量自查"
)


def _strip_tex_comments(text: str) -> str:
    lines: list[str] = []
    for line in text.splitlines():
        cut = len(line)
        for index, character in enumerate(line):
            if character != "%":
                continue
            backslashes = 0
            cursor = index - 1
            while cursor >= 0 and line[cursor] == "\\":
                backslashes += 1
                cursor -= 1
            if backslashes % 2 == 0:
                cut = index
                break
        lines.append(line[:cut])
    return "\n".join(lines)


def _provenance_blocked_entries(section: str) -> list[str]:
    entries = re.findall(r"^-\s+(.+)$", section, re.MULTILINE)
    no_block_marker = re.compile(
        r"^(?:无|没有|暂无|none|n/?a)"
        r"(?:\s|[。．.!！;；,，:：()（）]|$)",
        re.IGNORECASE,
    )
    return [entry for entry in entries if not no_block_marker.match(entry.strip())]


def validate_terminal_report(
    repo_root: Path,
    task: ActiveTask,
    decision: Decision,
    report: str,
    *,
    require_multi_source_cross_validation: bool = False,
) -> list[str]:
    """Return stable error codes for invalid reports and content state."""
    errors: list[str] = []

    def add(error: str) -> None:
        if error not in errors:
            errors.append(error)

    content_file = repo_root / task.candidate.content_path
    if not content_file.is_file():
        add("tex_missing")
    else:
        tex = _strip_tex_comments(content_file.read_text(encoding="utf-8"))
        if re.search(r"(?:\bheight|max\s+(?:total)?height)\s*=", tex):
            add("tex_forbidden_height_limit")
        if re.search(
            r"\\captionsetup(?:\s*\[\s*figure\s*\])?\s*"
            r"\{[^}]*\b(?:label|text)format\s*=\s*empty\b",
            tex,
        ):
            add("tex_hidden_automatic_figure_caption")
        if re.search(r"\\includegraphics\b", tex):
            add("tex_bare_includegraphics")
        if re.search(r"\\section\s*\{\s*题目\s*\}", tex):
            add("tex_generic_section")

    if decision.token not in {"PASS", "BLOCKED"}:
        if (
            decision.token == "CHANGED"
            and task.require_file_state
            and task.file_state
            and capture_allowed_file_state(repo_root, task.candidate)
            == task.file_state
        ):
            add("changed_without_persisted_file_change")
        return errors

    if task.require_file_state:
        if not task.file_state:
            add("terminal_baseline_missing")
        elif capture_allowed_file_state(
            repo_root,
            task.candidate,
        ) != task.file_state:
            add("terminal_files_changed")

    if re.search(
        r"(?:create_thread|spawn_agent|fork_thread|wait_threads|"
        r"主线程不得直接|Root\s*禁止直接|"
        r"当前(?:工具|接口|环境|会话).{0,80}(?:未提供|没有|不可用))",
        report,
        re.IGNORECASE | re.DOTALL,
    ):
        add("role_confusion")

    if re.search(
        r"整卷(?:全量)?审核(?:结论)?\s*(?:[：:]\s*)?"
        r"(?:未执行|未开始|未启动|未完成)",
        report,
    ):
        add("review_not_completed")

    if re.search(
        r"(?:来源覆盖(?:概况)?|答案来源一致性核验(?:结论)?)"
        r"\s*(?:[：:]\s*)?(?:未执行|未完成|未检索|未浏览|未核验)",
        report,
    ):
        add("source_validation_not_completed")

    if re.search(
        r"隔离编译(?:命令与结果)?\s*(?:[：:]\s*)?"
        r"(?:未执行|未运行|未完成)",
        report,
    ):
        add("compile_not_completed")

    if POSITIVE_SELF_CHECK not in report or re.search(
        r"未能按.{0,160}完成整卷全量自查|未完成.{0,80}整卷全量自查",
        report,
        re.DOTALL,
    ):
        add("self_check_not_completed")

    required_markers = {
        "report_missing_sources": "来源覆盖",
        "report_missing_compile": "隔离编译",
        "report_missing_risk": "残留风险",
    }
    for error, marker in required_markers.items():
        if marker not in report:
            add(error)
    if "临时文件" not in report and not re.search(
        r"(?:临时.{0,100}已清理|已清理.{0,100}临时)",
        report,
        re.DOTALL,
    ):
        add("report_missing_tmp_cleanup")
    if "整卷全量审核" not in report and not re.search(
        r"整卷.{0,100}(?:逐题|全量).{0,40}(?:复核|审核|自查|检查)",
        report,
        re.DOTALL,
    ):
        add("report_missing_review")
    if not re.search(r"答案来源一致性(?:核验)?", report):
        add("report_missing_answer_check")

    changed_line = re.search(
        r"^(?:本轮)?修改文件\s*(?:[：:]\s*)?(.*)$",
        report,
        re.MULTILINE,
    )
    changed_summary = (
        changed_line.group(1).strip().rstrip("。.;；") if changed_line else ""
    )
    zero_change_confirmed = bool(
        re.search(
            r"(?:本轮)?(?:零修改|无新增修改|"
            r"无(?:任何|正式)?(?:文件)?修改|"
            r"未(?:修改|改动|写入)(?:任何|授权)?文件)",
            changed_summary or report,
        )
        or re.match(r"^(?:无|本轮无)(?:[。.;；]|$)", changed_summary)
    )
    if not changed_line and not zero_change_confirmed:
        add("report_missing_changed_files")
    if not zero_change_confirmed:
        add("zero_change_not_confirmed")

    compile_failed = bool(
        re.search(
            r"(?:编译失败|编译未通过|退出码\s*`?[1-9]\d*)",
            report,
        )
    )
    if compile_failed:
        add("compile_not_successful")
    elif (
        "隔离编译" in report
        and "compile_not_completed" not in errors
        and not re.search(
            r"隔离编译.{0,500}(?:退出码\s*`?0|通过|成功)",
            report,
            re.DOTALL,
        )
    ):
        add("compile_success_not_confirmed")

    provenance_file = repo_root / provenance_path(task.candidate.content_path)
    if not provenance_file.is_file():
        add("provenance_missing")
    else:
        provenance = provenance_file.read_text(encoding="utf-8")
        sources_section = re.search(
            r"^##\s+Sources\s*$([\s\S]*?)(?=^##\s+|\Z)",
            provenance,
            re.MULTILINE,
        )
        source_blocks = (
            re.split(
                r"^###\s+\S.*$",
                sources_section.group(1),
                flags=re.MULTILINE,
            )[1:]
            if sources_section
            else []
        )
        if not source_blocks:
            add("provenance_sources_missing")
        else:
            required_source_fields = (
                "url",
                "title",
                "accessed",
                "source_kind",
                "reuse_basis",
                "coverage",
            )
            for source_block in source_blocks:
                if any(
                    not re.search(
                        rf"^-\s+{re.escape(field)}:\s*\S",
                        source_block,
                        re.MULTILINE,
                    )
                    for field in required_source_fields
                ):
                    add("provenance_source_missing_fields")
                    break
                source_url = re.search(
                    r"^-\s+url:\s*(\S+)",
                    source_block,
                    re.MULTILINE,
                )
                source_coverage = re.search(
                    r"^-\s+coverage:\s*(.+)$",
                    source_block,
                    re.MULTILINE,
                )
                if (
                    source_url
                    and source_coverage
                    and re.search(
                        r"(?:symbolab\.com|wolframalpha\.com|mathway\.com)",
                        source_url.group(1),
                        re.IGNORECASE,
                    )
                    and re.search(
                        r"(?:\banswer\b|答案|解答|解析)",
                        source_coverage.group(1),
                        re.IGNORECASE,
                    )
                    and not re.search(
                        r"(?:冲突|不一致|不能据此|不作(?:定稿|转载)|仅记录)",
                        source_block,
                    )
                ):
                    add("provenance_cas_used_as_answer_source")

        blocked_section = re.search(
            r"^##\s+Blocked\s*$([\s\S]*?)(?=^##\s+|\Z)",
            provenance,
            re.MULTILINE,
        )
        blocked_entries = (
            _provenance_blocked_entries(blocked_section.group(1))
            if blocked_section
            else []
        )
        if decision.token == "BLOCKED":
            if not blocked_section:
                add("provenance_blocked_section_missing")
            elif not blocked_entries:
                add("provenance_blocked_entries_missing")
        elif blocked_entries:
            add("pass_has_blocked_entries")

        if require_multi_source_cross_validation:
            origins: set[str] = set()
            for source_block in source_blocks:
                source_url = re.search(
                    r"^-\s+url:\s*(\S+)",
                    source_block,
                    re.MULTILINE,
                )
                if not source_url:
                    continue
                hostname = (urlsplit(source_url.group(1)).hostname or "").lower()
                if not hostname:
                    continue
                labels = hostname.removeprefix("www.").split(".")
                origin = ".".join(labels[-2:]) if len(labels) >= 2 else hostname
                origins.add(origin)
            if len(origins) < 2 or "多来源交叉验证结论" not in report:
                add("multi_source_cross_validation_missing")

    return errors


class AppServerError(RuntimeError):
    pass


class AppServerClient:
    """Line-delimited JSON-RPC client for ``codex app-server --stdio``."""

    def __init__(
        self,
        command: Sequence[str] | None = None,
        *,
        request_timeout: float = 180.0,
        model: str = DEFAULT_MODEL,
        effort: str = DEFAULT_EFFORT,
    ) -> None:
        self.command = list(
            command
            or [
                "codex",
                "-c",
                "features.code_mode_host=true",
                "app-server",
                "--stdio",
            ]
        )
        self.request_timeout = request_timeout
        self.model = model
        self.effort = effort
        self._process = subprocess.Popen(
            self.command,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            encoding="utf-8",
            bufsize=1,
        )
        if not self._process.stdin or not self._process.stdout or not self._process.stderr:
            raise AppServerError("app-server pipes unavailable")
        self._write_lock = threading.Lock()
        self._pending_lock = threading.Lock()
        self._pending: dict[int, queue.Queue[dict[str, object]]] = {}
        self._notifications: queue.Queue[dict[str, object]] = queue.Queue()
        self._stderr: deque[str] = deque(maxlen=200)
        self._request_id = 0
        self._closed = False
        self._stdout_thread = threading.Thread(
            target=self._read_stdout, name="app-server-stdout", daemon=True
        )
        self._stderr_thread = threading.Thread(
            target=self._read_stderr, name="app-server-stderr", daemon=True
        )
        self._stdout_thread.start()
        self._stderr_thread.start()
        self._request(
            "initialize",
            {
                "clientInfo": {
                    "name": "gaokao-solution-scheduler",
                    "title": "Gaokao Solution Scheduler",
                    "version": "1.0.0",
                },
                "capabilities": {"experimentalApi": True},
            },
        )
        self._notify("initialized", {})

    def _read_stdout(self) -> None:
        assert self._process.stdout
        try:
            for line in self._process.stdout:
                try:
                    message = json.loads(line)
                except json.JSONDecodeError as error:
                    self._notifications.put(
                        {
                            "method": "scheduler/protocolError",
                            "params": {"error": str(error), "line": line.rstrip()},
                        }
                    )
                    continue
                request_id = message.get("id")
                if request_id is not None:
                    with self._pending_lock:
                        waiter = self._pending.get(int(request_id))
                    if waiter is not None:
                        waiter.put(message)
                elif "method" in message:
                    self._notifications.put(message)
        finally:
            self._notifications.put(
                {
                    "method": "scheduler/appServerExited",
                    "params": {"returncode": self._process.poll()},
                }
            )

    def _read_stderr(self) -> None:
        assert self._process.stderr
        for line in self._process.stderr:
            self._stderr.append(line.rstrip())

    def _send(self, message: dict[str, object]) -> None:
        if self._closed or self._process.poll() is not None:
            raise AppServerError(self.failure_context("app-server is not running"))
        encoded = json.dumps(message, ensure_ascii=False, separators=(",", ":"))
        with self._write_lock:
            assert self._process.stdin
            self._process.stdin.write(encoded + "\n")
            self._process.stdin.flush()

    def _request(
        self, method: str, params: dict[str, object] | None = None
    ) -> dict[str, object]:
        with self._pending_lock:
            self._request_id += 1
            request_id = self._request_id
            waiter: queue.Queue[dict[str, object]] = queue.Queue(maxsize=1)
            self._pending[request_id] = waiter
        try:
            self._send(
                {
                    "jsonrpc": "2.0",
                    "id": request_id,
                    "method": method,
                    "params": params or {},
                }
            )
            try:
                response = waiter.get(timeout=self.request_timeout)
            except queue.Empty as error:
                raise AppServerError(
                    self.failure_context(f"{method} timed out after {self.request_timeout}s")
                ) from error
        finally:
            with self._pending_lock:
                self._pending.pop(request_id, None)
        if "error" in response:
            raise AppServerError(f"{method}: {response['error']}")
        result = response.get("result")
        if not isinstance(result, dict):
            raise AppServerError(f"{method}: invalid result {result!r}")
        return result

    def _notify(self, method: str, params: dict[str, object] | None = None) -> None:
        self._send(
            {
                "jsonrpc": "2.0",
                "method": method,
                "params": params or {},
            }
        )

    def failure_context(self, message: str) -> str:
        tail = "\n".join(self._stderr)
        return f"{message}\napp-server stderr:\n{tail}" if tail else message

    def start_thread(self, repo_root: Path) -> str:
        result = self._request(
            "thread/start",
            {
                "model": self.model,
                "cwd": str(repo_root),
                "approvalPolicy": "never",
                "sandbox": "danger-full-access",
                "runtimeWorkspaceRoots": [str(repo_root)],
                "ephemeral": False,
                "serviceName": "gaokao-solution-scheduler",
            },
        )
        thread = result.get("thread")
        if not isinstance(thread, dict) or not isinstance(thread.get("id"), str):
            raise AppServerError(f"thread/start returned no thread id: {result!r}")
        return thread["id"]

    def start_turn(self, thread_id: str, prompt: str) -> str:
        result = self._request(
            "turn/start",
            {
                "threadId": thread_id,
                "input": [{"type": "text", "text": prompt}],
                "model": self.model,
                "effort": self.effort,
                "approvalPolicy": "never",
            },
        )
        turn = result.get("turn")
        if not isinstance(turn, dict) or not isinstance(turn.get("id"), str):
            raise AppServerError(f"turn/start returned no turn id: {result!r}")
        return turn["id"]

    def read_thread(self, thread_id: str) -> dict[str, object]:
        result = self._request(
            "thread/read", {"threadId": thread_id, "includeTurns": True}
        )
        thread = result.get("thread")
        if not isinstance(thread, dict):
            raise AppServerError(f"thread/read returned no thread: {result!r}")
        return thread

    def set_thread_name(self, thread_id: str, name: str) -> None:
        self._request("thread/name/set", {"threadId": thread_id, "name": name})

    def archive_thread(self, thread_id: str) -> None:
        self._request("thread/archive", {"threadId": thread_id})

    def next_notification(self, timeout: float | None = None) -> dict[str, object]:
        return self._notifications.get(timeout=timeout)

    def close(self) -> None:
        if self._closed:
            return
        self._closed = True
        if self._process.poll() is None:
            self._process.terminate()
            try:
                self._process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self._process.kill()
                self._process.wait(timeout=5)
        for stream in (
            self._process.stdin,
            self._process.stdout,
            self._process.stderr,
        ):
            if stream is not None and not stream.closed:
                stream.close()

    def __enter__(self) -> "AppServerClient":
        return self

    def __exit__(self, *_args: object) -> None:
        self.close()


def extract_final_report(thread: dict[str, object]) -> str | None:
    turns = thread.get("turns")
    if not isinstance(turns, list):
        return None
    for turn in reversed(turns):
        if not isinstance(turn, dict):
            continue
        items = turn.get("items")
        if not isinstance(items, list):
            continue
        for item in reversed(items):
            if not isinstance(item, dict) or item.get("type") != "agentMessage":
                continue
            text = item.get("text")
            if not isinstance(text, str) or not text.strip():
                continue
            if item.get("phase") == "final_answer":
                return text
    return None


def audit_recorded_blocks(
    *,
    repo_root: Path,
    source_worklist: Path,
    events_path: Path,
    campaign_prefix: str,
    read_thread: Callable[[str], dict[str, object]],
    report_parser: Callable[[str, str], Decision],
) -> list[InvalidRecordedBlock]:
    candidates = {
        row["content_path"]: Candidate(row["content_path"], row["source_pdf"])
        for row in _read_tsv(source_worklist)
    }
    latest_blocks: dict[str, dict[str, str]] = {}
    for row in _read_tsv(events_path):
        if not row.get("reason", "").startswith(campaign_prefix):
            continue
        event = row.get("event")
        content_path = row.get("content_path", "")
        if event == "block":
            latest_blocks[content_path] = row
        elif event in {"activate", "complete", "pass", "reopen"}:
            latest_blocks.pop(content_path, None)

    invalid: list[InvalidRecordedBlock] = []
    for content_path, row in latest_blocks.items():
        candidate = candidates.get(content_path)
        if candidate is None:
            invalid.append(
                InvalidRecordedBlock(
                    Candidate(content_path, row.get("source_pdf", "-")),
                    row["agent_id"],
                    ("worklist_candidate_missing",),
                )
            )
            continue
        try:
            thread = read_thread(row["agent_id"])
            report = extract_final_report(thread)
        except Exception:
            invalid.append(
                InvalidRecordedBlock(
                    candidate,
                    row["agent_id"],
                    ("recorded_block_read_failed",),
                )
            )
            continue
        if not report:
            invalid.append(
                InvalidRecordedBlock(
                    candidate,
                    row["agent_id"],
                    ("recorded_block_report_missing",),
                )
            )
            continue
        try:
            decision = report_parser(report, "review")
        except Exception:
            invalid.append(
                InvalidRecordedBlock(
                    candidate,
                    row["agent_id"],
                    ("recorded_block_report_protocol_error",),
                )
            )
            continue
        if decision.token != "BLOCKED":
            invalid.append(
                InvalidRecordedBlock(
                    candidate,
                    row["agent_id"],
                    ("recorded_block_token_mismatch",),
                )
            )
            continue
        task = ActiveTask(candidate, "FRESH_REVIEW", row["agent_id"])
        errors = validate_terminal_report(repo_root, task, decision, report)
        if errors:
            invalid.append(
                InvalidRecordedBlock(candidate, row["agent_id"], tuple(errors))
            )
    return invalid


def thread_has_finished_turn(thread: dict[str, object]) -> bool:
    turns = thread.get("turns")
    if not isinstance(turns, list) or not turns:
        return False
    last = turns[-1]
    return isinstance(last, dict) and last.get("status") in {
        "completed",
        "failed",
    }


def thread_has_interrupted_turn(thread: dict[str, object]) -> bool:
    turns = thread.get("turns")
    if not isinstance(turns, list) or not turns:
        return False
    last = turns[-1]
    return isinstance(last, dict) and last.get("status") == "interrupted"


def turn_error_reason(params: object) -> str | None:
    if not isinstance(params, dict) or params.get("willRetry") is not False:
        return None
    error = params.get("error")
    if not isinstance(error, dict):
        return None
    if error.get("codexErrorInfo") == "serverOverloaded":
        return "model_capacity_error"
    return "turn_runtime_error"


def thread_error_reason(thread: dict[str, object]) -> str | None:
    turns = thread.get("turns")
    if not isinstance(turns, list) or not turns:
        return None
    last = turns[-1]
    if not isinstance(last, dict):
        return None
    if last.get("status") != "failed":
        return None
    return turn_error_reason(
        {
            "willRetry": False,
            "error": last.get("error"),
        }
    )


def thread_progress_signature(thread: dict[str, object]) -> tuple[object, ...]:
    turns = thread.get("turns")
    if not isinstance(turns, list):
        turns = []
    last = turns[-1] if turns and isinstance(turns[-1], dict) else {}
    items = last.get("items") if isinstance(last, dict) else []
    return (
        thread.get("updatedAt"),
        len(turns),
        last.get("status") if isinstance(last, dict) else None,
        len(items) if isinstance(items, list) else 0,
    )


def inspection_due(
    task: ActiveTask,
    recovered_thread_ids: set[str],
    now: datetime,
    stale_minutes: int,
) -> bool:
    if task.thread_id in recovered_thread_ids:
        return True
    if task.activated_at is None:
        return False
    age_minutes = (now - task.activated_at).total_seconds() / 60
    return age_minutes >= stale_minutes


class QueueProtocol(Protocol):
    def append_event(
        self, event: str, content_path: str, thread_id: str, reason: str
    ) -> None: ...

    def apply(self) -> None: ...


class AppProtocol(Protocol):
    def start_thread(self, repo_root: Path) -> str: ...

    def start_turn(self, thread_id: str, prompt: str) -> str: ...

    def read_thread(self, thread_id: str) -> dict[str, object]: ...

    def set_thread_name(self, thread_id: str, name: str) -> None: ...

    def archive_thread(self, thread_id: str) -> None: ...


class QueueAdapter:
    def __init__(
        self,
        repo_root: Path,
        *,
        manifest: Path,
        events: Path,
        worklist: Path,
        max_active: int,
        stale_minutes: int,
    ) -> None:
        self.repo_root = repo_root
        self.manifest = manifest
        self.events = events
        self.worklist = worklist
        self.max_active = max_active
        self.stale_minutes = stale_minutes

    def _base_command(self) -> list[str]:
        return [
            "go",
            "run",
            "tools/typeset/queue.go",
            "-manifest",
            str(self.manifest),
            "-events",
            str(self.events),
            "-worklist",
            str(self.worklist),
            "-max-active",
            str(self.max_active),
            "-stale-min",
            str(self.stale_minutes),
        ]

    def run(self) -> QueueSnapshot:
        result = subprocess.run(
            self._base_command(),
            cwd=self.repo_root,
            text=True,
            encoding="utf-8",
            capture_output=True,
            check=False,
        )
        if result.returncode:
            raise RuntimeError(
                f"queue.go failed ({result.returncode}):\n{result.stderr}"
            )
        summary_match = None
        stale: list[StaleWarning] = []
        for line in result.stderr.splitlines():
            match = QUEUE_SUMMARY_RE.search(line)
            if match:
                summary_match = match
            warning = STALE_WARNING_RE.search(line)
            if warning:
                stale.append(
                    StaleWarning(
                        warning.group("thread"),
                        warning.group("path"),
                        int(warning.group("age")),
                    )
                )
        if summary_match is None:
            raise RuntimeError(f"queue.go emitted no summary:\n{result.stderr}")
        return QueueSnapshot(
            active_count=int(summary_match.group("active")),
            free_slots=int(summary_match.group("free")),
            candidates=parse_queue_stdout(result.stdout),
            stale=stale,
        )

    def append_event(
        self, event: str, content_path: str, thread_id: str, reason: str
    ) -> None:
        command = self._base_command() + [
            "-append-event",
            event,
            "-content-path",
            content_path,
            "-agent-id",
            thread_id,
            "-reason",
            reason,
        ]
        result = subprocess.run(
            command,
            cwd=self.repo_root,
            text=True,
            encoding="utf-8",
            capture_output=True,
            check=False,
        )
        if result.returncode:
            raise RuntimeError(
                f"append {event} failed ({result.returncode}):\n{result.stderr}"
            )

    def apply(self) -> None:
        self.run()


ReportParser = Callable[[str, str], Decision]
TerminalValidator = Callable[[ActiveTask, Decision, str], list[str]]
ReviewHistoryProvider = Callable[[str], ReviewHistory]


def make_report_parser(repo_root: Path) -> ReportParser:
    def parse(report: str, phase: str) -> Decision:
        encoded = base64.b64encode(report.encode("utf-8")).decode("ascii")
        result = subprocess.run(
            [
                "go",
                "run",
                "tools/crop/thread_report.go",
                "-phase",
                phase,
                "-report-base64",
                encoded,
            ],
            cwd=repo_root,
            text=True,
            encoding="utf-8",
            capture_output=True,
            check=False,
        )
        if result.returncode:
            raise ValueError(result.stderr.strip() or "thread report parse failed")
        payload = json.loads(result.stdout)
        return Decision(
            token=payload["token"],
            event=payload["event"],
            reason=payload["reason"],
            also_risk=bool(payload.get("also_risk")),
        )

    return parse


def _event_reason(
    decision: Decision,
    campaign_prefix: str,
    state_metadata: str = "",
) -> str:
    suffixes = {
        "CHANGED": "changed_needs_fresh_review",
        "CHECKED": "initial_no_changes_needs_fresh_review",
        "PASS": "fresh_review_zero_change",
        "BLOCKED": "source_or_license_blocked",
        "RISK": "risk_needs_fresh_review",
        "TERMINAL_INVALID": "terminal_validation_failed",
    }
    reason = campaign_prefix + suffixes.get(
        decision.token, "report_protocol_error"
    )
    if decision.token != "TERMINAL_INVALID":
        return reason + (state_metadata if decision.token == "CHANGED" else "")
    errors = [
        error
        for error in decision.reason.split(",")
        if re.fullmatch(r"[a-z][a-z0-9_]*", error)
    ]
    return reason + ("|errors=" + ",".join(errors) if errors else "")


class Scheduler:
    def __init__(
        self,
        *,
        repo_root: Path,
        app: AppProtocol,
        queue: QueueProtocol,
        campaign_prefix: str = DEFAULT_CAMPAIGN_PREFIX,
        report_parser: ReportParser | None = None,
        terminal_validator: TerminalValidator | None = None,
        review_history_provider: ReviewHistoryProvider | None = None,
        logger: Callable[[str, object], None] | None = None,
        allow_direct_solutions: bool = False,
        require_multi_source_cross_validation: bool = False,
        reasoning_effort: str = DEFAULT_EFFORT,
    ) -> None:
        self.repo_root = repo_root
        self.app = app
        self.queue = queue
        self.campaign_prefix = campaign_prefix
        self.report_parser = report_parser or make_report_parser(repo_root)
        self.terminal_validator = terminal_validator or (
            lambda task, decision, report: validate_terminal_report(
                repo_root,
                task,
                decision,
                report,
                require_multi_source_cross_validation=(
                    require_multi_source_cross_validation
                ),
            )
        )
        self.review_history_provider = review_history_provider or (
            lambda _content_path: ReviewHistory(0, 0, 0, 0, 0)
        )
        self.allow_direct_solutions = allow_direct_solutions
        self.require_multi_source_cross_validation = (
            require_multi_source_cross_validation
        )
        self.reasoning_effort = reasoning_effort
        self.active: dict[str, ActiveTask] = {}
        self.log = logger or (lambda _event, **_fields: None)

    def task_for(
        self,
        candidate: Candidate,
        mode: str,
        thread_id: str,
        activated_at: datetime | None = None,
        file_state: tuple[tuple[str, str | None], ...] = (),
        require_file_state: bool = False,
    ) -> ActiveTask:
        return ActiveTask(
            candidate,
            mode,
            thread_id,
            activated_at,
            file_state,
            require_file_state,
        )

    def register_started_thread(
        self, candidate: Candidate, mode: str, thread_id: str
    ) -> ActiveTask:
        try:
            self.queue.append_event(
                "activate",
                candidate.content_path,
                thread_id,
                self.campaign_prefix
                + ("fresh_review" if mode == "FRESH_REVIEW" else "initial"),
            )
            self.queue.apply()
        except Exception:
            self.app.archive_thread(thread_id)
            raise
        task = self.task_for(
            candidate,
            mode,
            thread_id,
            datetime.now(timezone.utc),
            capture_allowed_file_state(self.repo_root, candidate),
            True,
        )
        self.active[thread_id] = task
        try:
            self.app.set_thread_name(
                thread_id, f"solution {mode.lower()} {candidate.content_path}"
            )
        except Exception as error:
            self.log(
                "thread_name_failed",
                thread_id=thread_id,
                content_path=candidate.content_path,
                error=str(error),
            )
        try:
            history = self.review_history_provider(candidate.content_path)
            self.app.start_turn(
                thread_id,
                build_worker_prompt(
                    candidate,
                    mode,
                    self.repo_root,
                    content_round=history.current_content_round,
                    unaccepted_retries=history.unaccepted_retries,
                    validation_retries=history.validation_retries,
                    operational_retries=history.operational_retries,
                    validation_errors=history.validation_errors,
                    content_state_cycle=history.content_state_cycle,
                    provenance_state_cycle=history.provenance_state_cycle,
                    allow_direct_solutions=self.allow_direct_solutions,
                    require_multi_source_cross_validation=(
                        self.require_multi_source_cross_validation
                    ),
                    reasoning_effort=self.reasoning_effort,
                ),
            )
        except Exception:
            self.queue.append_event(
                "complete",
                candidate.content_path,
                thread_id,
                self.campaign_prefix + "turn_start_failed",
            )
            self.queue.apply()
            self.app.archive_thread(thread_id)
            self.active.pop(thread_id, None)
            raise
        self.log(
            "activated",
            thread_id=thread_id,
            content_path=candidate.content_path,
            mode=mode,
        )
        return task

    def dispatch(self, candidate: Candidate, mode: str) -> ActiveTask:
        thread_id = self.app.start_thread(self.repo_root)
        return self.register_started_thread(candidate, mode, thread_id)

    def absorb_report(self, thread_id: str, report: str) -> Decision:
        task = self.active[thread_id]
        current_file_state = capture_allowed_file_state(
            self.repo_root,
            task.candidate,
        )
        try:
            decision = self.report_parser(report, task.phase)
        except Exception as error:
            decision = Decision(
                token="PROTOCOL_ERROR",
                event="complete",
                reason=str(error),
                also_risk=False,
            )
        validation_errors = self.terminal_validator(task, decision, report)
        if validation_errors:
            self.log(
                "terminal_validation_failed",
                thread_id=thread_id,
                content_path=task.candidate.content_path,
                reported_token=decision.token,
                errors=validation_errors,
            )
            decision = Decision(
                token="TERMINAL_INVALID",
                event="complete",
                reason=",".join(validation_errors),
                also_risk=False,
            )
        if decision.also_risk:
            self.queue.append_event(
                "risk",
                task.candidate.content_path,
                thread_id,
                self.campaign_prefix + "thread_report_risk",
            )
        self.queue.append_event(
            decision.event,
            task.candidate.content_path,
            thread_id,
            _event_reason(
                decision,
                self.campaign_prefix,
                changed_state_metadata(task.file_state, current_file_state)
                if decision.token == "CHANGED"
                else "",
            ),
        )
        self.queue.apply()
        self.app.archive_thread(thread_id)
        self.active.pop(thread_id, None)
        self.log(
            "absorbed",
            thread_id=thread_id,
            content_path=task.candidate.content_path,
            token=decision.token,
            queue_event=decision.event,
        )
        return decision

    def timeout(self, thread_id: str) -> None:
        task = self.active[thread_id]
        self.queue.append_event(
            "complete",
            task.candidate.content_path,
            thread_id,
            self.campaign_prefix + "stale_timeout",
        )
        self.queue.apply()
        self.app.archive_thread(thread_id)
        self.active.pop(thread_id, None)
        self.log(
            "timed_out",
            thread_id=thread_id,
            content_path=task.candidate.content_path,
        )

    def operational_failure(self, thread_id: str, reason: str) -> None:
        task = self.active[thread_id]
        self.queue.append_event(
            "complete",
            task.candidate.content_path,
            thread_id,
            self.campaign_prefix + reason,
        )
        self.queue.apply()
        self.app.archive_thread(thread_id)
        self.active.pop(thread_id, None)
        self.log(
            "operational_failure",
            thread_id=thread_id,
            content_path=task.candidate.content_path,
            reason=reason,
        )

    def invalidate_recorded_block(self, record: InvalidRecordedBlock) -> None:
        self.queue.append_event(
            "complete",
            record.candidate.content_path,
            record.thread_id,
            self.campaign_prefix
            + "terminal_validation_failed"
            + (
                "|errors=" + ",".join(record.errors)
                if record.errors
                else ""
            ),
        )
        self.queue.apply()
        self.log(
            "recorded_block_invalidated",
            thread_id=record.thread_id,
            content_path=record.candidate.content_path,
            errors=list(record.errors),
        )


def _parse_timestamp(value: str) -> datetime | None:
    try:
        parsed = datetime.fromisoformat(value)
    except (TypeError, ValueError):
        return None
    if parsed.tzinfo is None:
        parsed = parsed.replace(tzinfo=timezone.utc)
    return parsed


def _manifest_active(
    manifest_path: Path, events_path: Path
) -> list[tuple[Candidate, str, datetime | None]]:
    activated: dict[tuple[str, str], datetime] = {}
    for row in _read_tsv(events_path):
        if row.get("event") != "activate":
            continue
        timestamp = _parse_timestamp(row.get("timestamp", ""))
        if timestamp:
            activated[(row["content_path"], row["agent_id"])] = timestamp
    result: list[tuple[Candidate, str, datetime | None]] = []
    for row in _read_tsv(manifest_path):
        thread_id = row.get("active_agent_id", "-")
        if thread_id in {"", "-"}:
            continue
        candidate = Candidate(row["content_path"], row["source_pdf"])
        result.append(
            (
                candidate,
                thread_id,
                activated.get((candidate.content_path, thread_id)),
            )
        )
    return result


def _json_logger(event: str, **fields: object) -> None:
    payload = {
        "timestamp": datetime.now(timezone.utc).isoformat(),
        "event": event,
        **fields,
    }
    print(json.dumps(payload, ensure_ascii=False), flush=True)


class CampaignRunner:
    def __init__(
        self,
        *,
        repo_root: Path,
        source_worklist: Path,
        filtered_worklist: Path,
        manifest: Path,
        events: Path,
        max_active: int = 64,
        stale_minutes: int = 30,
        timeout_minutes: int = 60,
        poll_seconds: float = 5.0,
        create_workers: int = 8,
        capacity_backoff_seconds: float = 120.0,
        campaign_prefix: str = DEFAULT_CAMPAIGN_PREFIX,
        model: str = DEFAULT_MODEL,
        reasoning_effort: str = DEFAULT_EFFORT,
        allow_direct_solutions: bool = False,
        require_multi_source_cross_validation: bool = False,
        app: AppServerClient | None = None,
    ) -> None:
        if not 1 <= max_active <= 64:
            raise ValueError("max_active must be between 1 and 64")
        self.repo_root = repo_root
        self.source_worklist = source_worklist
        self.filtered_worklist = filtered_worklist
        self.manifest = manifest
        self.events = events
        self.max_active = max_active
        self.stale_minutes = stale_minutes
        self.timeout_minutes = timeout_minutes
        self.poll_seconds = poll_seconds
        self.capacity_backoff_seconds = capacity_backoff_seconds
        self.campaign_prefix = campaign_prefix
        self.model = model
        self.reasoning_effort = reasoning_effort
        self.allow_direct_solutions = allow_direct_solutions
        self.require_multi_source_cross_validation = (
            require_multi_source_cross_validation
        )
        self.app = app or AppServerClient(model=model, effort=reasoning_effort)
        self.queue = QueueAdapter(
            repo_root,
            manifest=manifest,
            events=events,
            worklist=filtered_worklist,
            max_active=max_active,
            stale_minutes=stale_minutes,
        )
        self.scheduler = Scheduler(
            repo_root=repo_root,
            app=self.app,
            queue=self.queue,
            campaign_prefix=campaign_prefix,
            allow_direct_solutions=allow_direct_solutions,
            require_multi_source_cross_validation=(
                require_multi_source_cross_validation
            ),
            reasoning_effort=reasoning_effort,
            review_history_provider=lambda content_path: review_history_for_path(
                self.events,
                content_path,
                self.campaign_prefix,
            ),
            logger=_json_logger,
        )
        self.executor = ThreadPoolExecutor(
            max_workers=max(1, create_workers),
            thread_name_prefix="thread-start",
        )
        self.pending: dict[Future[str], tuple[Candidate, str]] = {}
        self.recovered_thread_ids: set[str] = set()
        self.overdue_seen: dict[str, tuple[tuple[object, ...], float]] = {}
        self.turn_errors: dict[str, str] = {}
        self.active_probe_cursor = 0
        self.capacity_backoff_until = 0.0
        self.last_recovery = 0.0
        self.allowed_paths: set[str] = set()

    def _refresh_worklist(self) -> tuple[int, int]:
        kept, blocked = build_filtered_worklist(
            self.source_worklist,
            self.events,
            self.filtered_worklist,
            self.campaign_prefix,
        )
        self.allowed_paths = {
            row["content_path"] for row in _read_tsv(self.filtered_worklist)
        }
        _json_logger("worklist_refreshed", kept=kept, blocked=blocked)
        return kept, blocked

    def _audit_recorded_blocks(self) -> int:
        invalid = audit_recorded_blocks(
            repo_root=self.repo_root,
            source_worklist=self.source_worklist,
            events_path=self.events,
            campaign_prefix=self.campaign_prefix,
            read_thread=self.app.read_thread,
            report_parser=self.scheduler.report_parser,
        )
        for record in invalid:
            self.scheduler.invalidate_recorded_block(record)
        return len(invalid)

    def _recover_active(self) -> None:
        rows = _manifest_active(self.manifest, self.events)
        for candidate, thread_id, activated_at in rows:
            if (
                candidate.content_path not in self.allowed_paths
                or thread_id in self.scheduler.active
            ):
                continue
            mode = mode_for_path(
                self.events, candidate.content_path, self.campaign_prefix
            )
            self.scheduler.active[thread_id] = self.scheduler.task_for(
                candidate,
                mode,
                thread_id,
                activated_at,
                capture_recovered_file_state(
                    self.repo_root,
                    candidate,
                    activated_at,
                ),
                require_file_state=True,
            )
            self.recovered_thread_ids.add(thread_id)
            _json_logger(
                "recovered",
                thread_id=thread_id,
                content_path=candidate.content_path,
                mode=mode,
            )

    def _submit_fill(self) -> QueueSnapshot:
        self._refresh_worklist()
        snapshot = self.queue.run()
        if time.monotonic() < self.capacity_backoff_until:
            return snapshot
        blocked = derive_blocked_paths(self.events, self.campaign_prefix)
        room = max(
            0,
            self.max_active - snapshot.active_count - len(self.pending),
        )
        pending_paths = {
            candidate.content_path for candidate, _mode in self.pending.values()
        }
        candidates = select_dispatch_candidates(
            snapshot.candidates,
            allowed_paths=self.allowed_paths,
            blocked_paths=blocked,
            pending_paths=pending_paths,
            room=room,
        )
        for candidate in candidates:
            mode = mode_for_path(
                self.events, candidate.content_path, self.campaign_prefix
            )
            future = self.executor.submit(self.app.start_thread, self.repo_root)
            self.pending[future] = (candidate, mode)
            pending_paths.add(candidate.content_path)
            _json_logger(
                "create_submitted",
                content_path=candidate.content_path,
                mode=mode,
            )
        return snapshot

    def _drain_creates(self, max_items: int = 1) -> bool:
        changed = False
        handled = 0
        for future in list(self.pending):
            if not future.done() or handled >= max_items:
                continue
            candidate, mode = self.pending.pop(future)
            handled += 1
            changed = True
            try:
                thread_id = future.result()
                self.scheduler.register_started_thread(candidate, mode, thread_id)
            except Exception as error:
                _json_logger(
                    "create_failed",
                    content_path=candidate.content_path,
                    mode=mode,
                    error=str(error),
                )
        return changed

    def _start_capacity_backoff(self, reason: str) -> None:
        if reason != "model_capacity_error":
            return
        self.capacity_backoff_until = max(
            self.capacity_backoff_until,
            time.monotonic() + self.capacity_backoff_seconds,
        )
        _json_logger(
            "capacity_backoff_started",
            seconds=self.capacity_backoff_seconds,
        )

    def _handle_completion(
        self,
        thread_id: str,
        operational_error: str | None = None,
    ) -> bool:
        if thread_id not in self.scheduler.active:
            return False
        try:
            thread = self.app.read_thread(thread_id)
            report = extract_final_report(thread)
            if report:
                self.scheduler.absorb_report(thread_id, report)
                self.turn_errors.pop(thread_id, None)
                self.overdue_seen.pop(thread_id, None)
                self.recovered_thread_ids.discard(thread_id)
                return True
            if thread_has_finished_turn(thread):
                failure = operational_error or thread_error_reason(thread)
                if failure:
                    if operational_error is None:
                        self._start_capacity_backoff(failure)
                    self.scheduler.operational_failure(thread_id, failure)
                else:
                    self.scheduler.absorb_report(thread_id, "")
                self.turn_errors.pop(thread_id, None)
                self.overdue_seen.pop(thread_id, None)
                self.recovered_thread_ids.discard(thread_id)
                return True
        except Exception as error:
            _json_logger(
                "completion_read_failed", thread_id=thread_id, error=str(error)
            )
        return False

    def _drain_notifications(self, timeout: float) -> bool:
        changed = False
        deadline = time.monotonic() + timeout
        while True:
            remaining = max(0.0, deadline - time.monotonic())
            try:
                notification = self.app.next_notification(timeout=remaining)
            except queue.Empty:
                break
            method = notification.get("method")
            params = notification.get("params")
            if method == "error" and isinstance(params, dict):
                thread_id = params.get("threadId")
                reason = turn_error_reason(params)
                if isinstance(thread_id, str) and reason:
                    self.turn_errors[thread_id] = reason
                    self._start_capacity_backoff(reason)
                    _json_logger(
                        "turn_operational_error",
                        thread_id=thread_id,
                        reason=reason,
                    )
            elif method == "turn/completed" and isinstance(params, dict):
                thread_id = params.get("threadId")
                if isinstance(thread_id, str):
                    completed_error = thread_error_reason(
                        {"turns": [params.get("turn")]}
                    )
                    recorded_error = self.turn_errors.get(thread_id)
                    if completed_error and recorded_error is None:
                        self._start_capacity_backoff(completed_error)
                    changed = (
                        self._handle_completion(
                            thread_id,
                            recorded_error or completed_error,
                        )
                        or changed
                    )
                    if changed:
                        break
            elif method == "scheduler/appServerExited":
                raise AppServerError(f"app-server exited: {params}")
            if time.monotonic() >= deadline:
                break
        return changed

    def _inspect_active(self) -> bool:
        changed = False
        now = datetime.now(timezone.utc)
        tasks = list(self.scheduler.active.values())
        proactive_probe_ids: set[str] = set()
        if tasks:
            start = self.active_probe_cursor % len(tasks)
            probe_count = min(ACTIVE_PROBE_BATCH_SIZE, len(tasks))
            proactive_probe_ids = {
                tasks[(start + offset) % len(tasks)].thread_id
                for offset in range(probe_count)
            }
            self.active_probe_cursor = (start + probe_count) % len(tasks)
        else:
            self.active_probe_cursor = 0
        for start in range(0, len(tasks), 8):
            for task in tasks[start : start + 8]:
                if task.thread_id not in self.scheduler.active:
                    continue
                if (
                    task.thread_id not in proactive_probe_ids
                    and not inspection_due(
                        task,
                        self.recovered_thread_ids,
                        now,
                        self.stale_minutes,
                    )
                ):
                    continue
                try:
                    thread = self.app.read_thread(task.thread_id)
                except Exception as error:
                    _json_logger(
                        "inspect_failed",
                        thread_id=task.thread_id,
                        content_path=task.candidate.content_path,
                        error=str(error),
                    )
                    continue
                report = extract_final_report(thread)
                recovered_interrupted = (
                    task.thread_id in self.recovered_thread_ids
                    and thread_has_interrupted_turn(thread)
                )
                if report or thread_has_finished_turn(thread) or recovered_interrupted:
                    failure = (
                        None
                        if report
                        else thread_error_reason(thread)
                        or ("turn_runtime_error" if recovered_interrupted else None)
                    )
                    if failure:
                        self._start_capacity_backoff(failure)
                        self.scheduler.operational_failure(
                            task.thread_id,
                            failure,
                        )
                    else:
                        self.scheduler.absorb_report(
                            task.thread_id,
                            report or "",
                        )
                    self.turn_errors.pop(task.thread_id, None)
                    self.overdue_seen.pop(task.thread_id, None)
                    self.recovered_thread_ids.discard(task.thread_id)
                    changed = True
                    continue
                if task.activated_at is None:
                    continue
                age_minutes = (
                    now - task.activated_at
                ).total_seconds() / 60
                if age_minutes < self.stale_minutes:
                    continue
                signature = thread_progress_signature(thread)
                previous = self.overdue_seen.get(task.thread_id)
                if previous is None or previous[0] != signature:
                    self.overdue_seen[task.thread_id] = (
                        signature,
                        time.monotonic(),
                    )
                    _json_logger(
                        "overdue_progress_checked",
                        thread_id=task.thread_id,
                        content_path=task.candidate.content_path,
                        age_minutes=round(age_minutes, 1),
                    )
                    continue
                if (
                    age_minutes >= self.timeout_minutes
                    and time.monotonic() - previous[1] >= self.poll_seconds
                ):
                    self.scheduler.timeout(task.thread_id)
                    self.overdue_seen.pop(task.thread_id, None)
                    self.recovered_thread_ids.discard(task.thread_id)
                    changed = True
        return changed

    def run(self) -> None:
        _json_logger(
            "scheduler_started",
            max_active=self.max_active,
            root=str(self.repo_root),
            scheduler_thread="root",
        )
        self._refresh_worklist()
        self.queue.apply()
        if self._audit_recorded_blocks():
            self._refresh_worklist()
            self.queue.apply()
        self._recover_active()
        self._inspect_active()
        self._submit_fill()
        try:
            while True:
                changed = self._drain_creates()
                changed = (
                    self._drain_notifications(min(self.poll_seconds, 1.0)) or changed
                )
                snapshot = self._submit_fill()
                now = time.monotonic()
                if now - self.last_recovery >= self.poll_seconds:
                    self._refresh_worklist()
                    self.queue.apply()
                    self._recover_active()
                    changed = self._inspect_active() or changed
                    self.last_recovery = now
                    snapshot = self._submit_fill()
                safe_candidates = [
                    candidate
                    for candidate in snapshot.candidates
                    if candidate.content_path in self.allowed_paths
                ]
                if (
                    not safe_candidates
                    and not self.scheduler.active
                    and not self.pending
                ):
                    _json_logger("scheduler_drained")
                    return
                if changed:
                    _json_logger(
                        "pool_state",
                        active=snapshot.active_count,
                        pending_creates=len(self.pending),
                        candidates=len(safe_candidates),
                    )
        finally:
            self.executor.shutdown(wait=False, cancel_futures=True)
            self.app.close()


def _path_from_root(repo_root: Path, value: str) -> Path:
    path = Path(value)
    return path if path.is_absolute() else repo_root / path


def parse_args(argv: Sequence[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Mechanically schedule the online solution backfill campaign."
    )
    parser.add_argument("--repo-root", default=".")
    parser.add_argument(
        "--source-worklist",
        default="tmp/solution_gap_worklist_old_to_new.tsv",
    )
    parser.add_argument(
        "--filtered-worklist",
        default="tmp/solution_gap_worklist_unblocked.tsv",
    )
    parser.add_argument("--manifest", default="tools/typeset/manifest.tsv")
    parser.add_argument("--events", default="tools/typeset/events.tsv")
    parser.add_argument("--max-active", type=int, default=64)
    parser.add_argument("--stale-min", type=int, default=30)
    parser.add_argument("--timeout-min", type=int, default=60)
    parser.add_argument("--poll-seconds", type=float, default=5.0)
    parser.add_argument("--create-workers", type=int, default=8)
    parser.add_argument("--capacity-backoff-seconds", type=float, default=120.0)
    parser.add_argument("--campaign-prefix", default=DEFAULT_CAMPAIGN_PREFIX)
    parser.add_argument("--model", default=DEFAULT_MODEL)
    parser.add_argument(
        "--effort",
        choices=("low", "medium", "high", "xhigh", "max"),
        default=DEFAULT_EFFORT,
    )
    parser.add_argument("--allow-direct-solutions", action="store_true")
    parser.add_argument(
        "--require-multi-source-cross-validation",
        action="store_true",
    )
    return parser.parse_args(argv)


def main(argv: Sequence[str] | None = None) -> int:
    args = parse_args(argv)
    repo_root = Path(args.repo_root).resolve()
    runner = CampaignRunner(
        repo_root=repo_root,
        source_worklist=_path_from_root(repo_root, args.source_worklist),
        filtered_worklist=_path_from_root(repo_root, args.filtered_worklist),
        manifest=_path_from_root(repo_root, args.manifest),
        events=_path_from_root(repo_root, args.events),
        max_active=args.max_active,
        stale_minutes=args.stale_min,
        timeout_minutes=args.timeout_min,
        poll_seconds=args.poll_seconds,
        create_workers=args.create_workers,
        capacity_backoff_seconds=args.capacity_backoff_seconds,
        campaign_prefix=args.campaign_prefix,
        model=args.model,
        reasoning_effort=args.effort,
        allow_direct_solutions=args.allow_direct_solutions,
        require_multi_source_cross_validation=(
            args.require_multi_source_cross_validation
        ),
    )
    try:
        runner.run()
    except KeyboardInterrupt:
        _json_logger("scheduler_stopped", reason="keyboard_interrupt")
        return 130
    except Exception as error:
        _json_logger("scheduler_failed", error=str(error))
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
