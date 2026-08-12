#!/usr/bin/env python3
"""Read-only live dashboard for the online solution backfill campaign."""

from __future__ import annotations

import csv
import json
import re
from argparse import ArgumentParser
from collections import Counter, defaultdict
from datetime import datetime, timezone
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any
from urllib.parse import urlsplit


CAMPAIGN_PREFIX = "online_solution_backfill_2026-08-10:"
MAX_ACTIVE = 64
WORKLIST_PATH = Path("tmp/solution_gap_worklist_old_to_new.tsv")
FILTERED_WORKLIST_PATH = Path("tmp/solution_gap_worklist_unblocked.tsv")
MANIFEST_PATH = Path("tools/typeset/manifest.tsv")
EVENTS_PATH = Path("tools/typeset/events.tsv")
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


def _read_tsv(path: Path, required_fields: tuple[str, ...]) -> list[dict[str, str]]:
    with path.open("r", encoding="utf-8", newline="") as handle:
        reader = csv.DictReader(handle, delimiter="\t")
        fields = tuple(reader.fieldnames or ())
        missing = [field for field in required_fields if field not in fields]
        if missing:
            raise ValueError(f"{path}: missing columns {', '.join(missing)}")
        return [
            {key: value or "" for key, value in row.items() if key is not None}
            for row in reader
            if any(value for value in row.values())
        ]


def _parse_timestamp(value: str) -> datetime | None:
    try:
        parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None
    if parsed.tzinfo is None:
        parsed = parsed.replace(tzinfo=timezone.utc)
    return parsed


def _year_from_path(content_path: str) -> int:
    match = re.search(r"(?:^|/)(19|20)\d{2}(?:/|$)", content_path)
    return int(match.group(0).strip("/")) if match else 0


def _campaign_reason(reason: str, campaign_prefix: str) -> str:
    return reason[len(campaign_prefix) :].split("|", 1)[0]


def _iso(value: datetime) -> str:
    return value.astimezone().isoformat(timespec="seconds")


def build_snapshot(
    repo_root: Path,
    now: datetime | None = None,
    *,
    campaign_prefix: str = CAMPAIGN_PREFIX,
    max_active: int = MAX_ACTIVE,
    worklist_path: Path = WORKLIST_PATH,
    filtered_worklist_path: Path = FILTERED_WORKLIST_PATH,
    title: str = "网上答案解析补全",
    model: str = "gpt-5.6-luna",
    reasoning_effort: str = "high",
    direct_solutions: bool = False,
) -> dict[str, Any]:
    """Build one in-memory campaign snapshot without writing repository state."""

    root = repo_root.resolve()
    generated_at = now or datetime.now().astimezone()
    if generated_at.tzinfo is None:
        generated_at = generated_at.replace(tzinfo=timezone.utc)

    worklist_rows = _read_tsv(
        root / worklist_path,
        ("content_path", "source_pdf", "gap_count", "provenance_path"),
    )
    try:
        filtered_rows = _read_tsv(
            root / filtered_worklist_path,
            ("content_path", "source_pdf", "gap_count", "provenance_path"),
        )
    except FileNotFoundError:
        filtered_rows = worklist_rows
    manifest_rows = _read_tsv(
        root / MANIFEST_PATH,
        ("content_path", "source_pdf", "status", "active_agent_id"),
    )
    event_rows = _read_tsv(
        root / EVENTS_PATH,
        ("timestamp", "event", "content_path", "agent_id", "reason"),
    )

    scope = {row["content_path"]: row for row in worklist_rows}
    filtered_scope = {row["content_path"] for row in filtered_rows}
    manifest = {
        row["content_path"]: row
        for row in manifest_rows
        if row["content_path"] in scope
    }
    campaign_events = [
        row
        for row in event_rows
        if row["content_path"] in scope
        and row["reason"].startswith(campaign_prefix)
    ]

    event_counts = Counter(row["event"] for row in campaign_events)
    activations: dict[str, list[dict[str, str]]] = defaultdict(list)
    content_outcome_threads: dict[str, set[str]] = defaultdict(set)
    validation_retry_threads: dict[str, set[str]] = defaultdict(set)
    operational_retry_threads: dict[str, set[str]] = defaultdict(set)
    latest_blocks: dict[str, dict[str, str]] = {}
    for row in campaign_events:
        content_path = row["content_path"]
        thread_id = row["agent_id"]
        if row["event"] == "activate":
            activations[content_path].append(row)
            latest_blocks.pop(content_path, None)
        elif row["event"] == "block":
            latest_blocks[content_path] = row
            content_outcome_threads[content_path].add(thread_id)
        elif row["event"] in {"complete", "pass", "reopen"}:
            latest_blocks.pop(content_path, None)
            if row["event"] == "complete" and _campaign_reason(
                row["reason"],
                campaign_prefix,
            ) in UNACCEPTED_RETRY_SUFFIXES:
                suffix = _campaign_reason(row["reason"], campaign_prefix)
                retry_threads = (
                    validation_retry_threads
                    if suffix in VALIDATION_RETRY_SUFFIXES
                    else operational_retry_threads
                )
                retry_threads[content_path].add(thread_id)
                content_outcome_threads[content_path].discard(thread_id)
            elif row["event"] in {"complete", "pass"}:
                content_outcome_threads[content_path].add(thread_id)

    active_paths = {
        path
        for path, row in manifest.items()
        if row["active_agent_id"] not in ("", "-")
    }
    completed_paths = {
        path
        for path, row in manifest.items()
        if row["status"] == "completed"
    }
    blocked_paths = set(latest_blocks) - active_paths - completed_paths
    queued = max(
        0,
        len(scope) - len(active_paths) - len(completed_paths) - len(blocked_paths),
    )

    active = []
    for content_path in active_paths:
        manifest_row = manifest[content_path]
        thread_id = manifest_row["active_agent_id"]
        path_activations = activations.get(content_path, [])
        matching = [
            row for row in path_activations if row["agent_id"] == thread_id
        ]
        activation = matching[-1] if matching else (path_activations[-1] if path_activations else None)
        activation_time = _parse_timestamp(activation["timestamp"]) if activation else None
        age_seconds = (
            max(0, int((generated_at - activation_time).total_seconds()))
            if activation_time
            else None
        )
        worklist_row = scope[content_path]
        reason = (
            _campaign_reason(activation["reason"], campaign_prefix)
            if activation
            else ""
        )
        activation_ids = {row["agent_id"] for row in path_activations}
        validation_retries = len(
            validation_retry_threads[content_path] & activation_ids
        )
        operational_retries = len(
            operational_retry_threads[content_path] & activation_ids
        )
        unaccepted_retry_threads = (
            validation_retry_threads[content_path]
            | operational_retry_threads[content_path]
        )
        unaccepted_retries = len(unaccepted_retry_threads & activation_ids)
        completed_content_rounds = len(
            (
                content_outcome_threads[content_path]
                - unaccepted_retry_threads
            )
            & activation_ids
        )
        provenance_path = worklist_row["provenance_path"]
        active.append(
            {
                "threadId": thread_id,
                "contentPath": content_path,
                "sourcePdf": worklist_row["source_pdf"],
                "year": _year_from_path(content_path),
                "gapCount": int(worklist_row["gap_count"]),
                "provenancePath": provenance_path,
                "hasProvenance": (root / provenance_path).is_file(),
                "round": completed_content_rounds + 1,
                "attempt": len(path_activations),
                "unacceptedRetries": unaccepted_retries,
                "validationRetries": validation_retries,
                "operationalRetries": operational_retries,
                "technicalRetries": unaccepted_retries,
                "phase": "fresh_review" if "fresh_review" in reason else "initial",
                "activatedAt": activation["timestamp"] if activation else None,
                "ageSeconds": age_seconds,
            }
        )
    active.sort(key=lambda row: (row["year"], row["contentPath"]))

    blocked = []
    for content_path in blocked_paths:
        event = latest_blocks[content_path]
        worklist_row = scope[content_path]
        blocked.append(
            {
                "contentPath": content_path,
                "sourcePdf": worklist_row["source_pdf"],
                "year": _year_from_path(content_path),
                "gapCount": int(worklist_row["gap_count"]),
                "timestamp": event["timestamp"],
                "reason": _campaign_reason(event["reason"], campaign_prefix),
            }
        )
    blocked.sort(key=lambda row: row["timestamp"], reverse=True)

    recent_events = [
        {
            "timestamp": row["timestamp"],
            "event": row["event"],
            "contentPath": row["content_path"],
            "agentId": row["agent_id"],
            "reason": _campaign_reason(row["reason"], campaign_prefix),
        }
        for row in campaign_events[-40:]
    ][::-1]
    provenance_files = sum(
        (root / row["provenance_path"]).is_file()
        for row in worklist_rows
    )

    return {
        "schemaVersion": 2,
        "generatedAt": _iso(generated_at),
        "campaign": {
            "title": title,
            "eventPrefix": campaign_prefix,
            "maxActive": max_active,
            "model": model,
            "reasoningEffort": reasoning_effort,
            "directSolutions": direct_solutions,
            "refreshSeconds": 2,
            "worklistPath": str(worklist_path),
            "filteredWorklistPath": str(filtered_worklist_path),
            "manifestPath": str(MANIFEST_PATH),
            "eventsPath": str(EVENTS_PATH),
            "lastEventAt": campaign_events[-1]["timestamp"] if campaign_events else None,
        },
        "counts": {
            "papers": {
                "total": len(scope),
                "gaps": sum(int(row["gap_count"]) for row in worklist_rows),
                "active": len(active_paths),
                "completed": len(completed_paths),
                "blocked": len(blocked_paths),
                "queued": queued,
                "resolved": len(completed_paths) + len(blocked_paths),
                "provenanceFiles": provenance_files,
            },
            "events": {
                event: event_counts[event]
                for event in ("activate", "complete", "pass", "block", "risk")
            },
            "worklists": {
                "original": len(scope),
                "filtered": len(filtered_scope),
            },
        },
        "active": active,
        "blocked": blocked,
        "recentEvents": recent_events,
    }


def make_handler(
    repo_root: Path,
    static_dir: Path,
    *,
    campaign_prefix: str = CAMPAIGN_PREFIX,
    max_active: int = MAX_ACTIVE,
    worklist_path: Path = WORKLIST_PATH,
    filtered_worklist_path: Path = FILTERED_WORKLIST_PATH,
    title: str = "网上答案解析补全",
    model: str = "gpt-5.6-luna",
    reasoning_effort: str = "high",
    direct_solutions: bool = False,
) -> type[SimpleHTTPRequestHandler]:
    root = repo_root.resolve()
    assets = static_dir.resolve()

    class DashboardHandler(SimpleHTTPRequestHandler):
        def __init__(self, *args: Any, **kwargs: Any) -> None:
            super().__init__(*args, directory=str(assets), **kwargs)

        def end_headers(self) -> None:
            self.send_header("Cache-Control", "no-store")
            super().end_headers()

        def do_GET(self) -> None:
            path = urlsplit(self.path).path
            if path == "/api/snapshot":
                self._send_snapshot()
                return
            if path.startswith("/api/"):
                self.send_error(404, "Unknown API endpoint")
                return
            super().do_GET()

        def _send_snapshot(self) -> None:
            try:
                payload = json.dumps(
                    build_snapshot(
                        root,
                        campaign_prefix=campaign_prefix,
                        max_active=max_active,
                        worklist_path=worklist_path,
                        filtered_worklist_path=filtered_worklist_path,
                        title=title,
                        model=model,
                        reasoning_effort=reasoning_effort,
                        direct_solutions=direct_solutions,
                    ),
                    ensure_ascii=False,
                    separators=(",", ":"),
                ).encode("utf-8")
            except (OSError, ValueError) as error:
                payload = json.dumps(
                    {"error": str(error)},
                    ensure_ascii=False,
                    separators=(",", ":"),
                ).encode("utf-8")
                self.send_response(503)
            else:
                self.send_response(200)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)

        def log_message(self, format_string: str, *args: Any) -> None:
            print(
                f"{self.log_date_time_string()} "
                f"{self.client_address[0]} "
                f"{format_string % args}",
                flush=True,
            )

    return DashboardHandler


def run_server(
    host: str,
    port: int,
    repo_root: Path,
    *,
    campaign_prefix: str = CAMPAIGN_PREFIX,
    max_active: int = MAX_ACTIVE,
    worklist_path: Path = WORKLIST_PATH,
    filtered_worklist_path: Path = FILTERED_WORKLIST_PATH,
    title: str = "网上答案解析补全",
    model: str = "gpt-5.6-luna",
    reasoning_effort: str = "high",
    direct_solutions: bool = False,
) -> None:
    static_dir = Path(__file__).resolve().parent
    handler = make_handler(
        repo_root,
        static_dir,
        campaign_prefix=campaign_prefix,
        max_active=max_active,
        worklist_path=worklist_path,
        filtered_worklist_path=filtered_worklist_path,
        title=title,
        model=model,
        reasoning_effort=reasoning_effort,
        direct_solutions=direct_solutions,
    )
    server = ThreadingHTTPServer((host, port), handler)
    print(f"Dashboard: http://{host}:{port}/", flush=True)
    print(f"Repository: {repo_root.resolve()}", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


def main() -> None:
    parser = ArgumentParser(description=__doc__)
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8765)
    parser.add_argument(
        "--repo-root",
        type=Path,
        default=Path(__file__).resolve().parents[3],
    )
    parser.add_argument("--campaign-prefix", default=CAMPAIGN_PREFIX)
    parser.add_argument("--max-active", type=int, default=MAX_ACTIVE)
    parser.add_argument("--worklist", type=Path, default=WORKLIST_PATH)
    parser.add_argument(
        "--filtered-worklist",
        type=Path,
        default=FILTERED_WORKLIST_PATH,
    )
    parser.add_argument("--title", default="网上答案解析补全")
    parser.add_argument("--model", default="gpt-5.6-luna")
    parser.add_argument("--effort", default="high")
    parser.add_argument("--direct-solutions", action="store_true")
    args = parser.parse_args()
    run_server(
        args.host,
        args.port,
        args.repo_root,
        campaign_prefix=args.campaign_prefix,
        max_active=args.max_active,
        worklist_path=args.worklist,
        filtered_worklist_path=args.filtered_worklist,
        title=args.title,
        model=args.model,
        reasoning_effort=args.effort,
        direct_solutions=args.direct_solutions,
    )


if __name__ == "__main__":
    main()
