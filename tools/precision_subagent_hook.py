#!/usr/bin/env python3
import json
import os
import re
import subprocess
import sys
from pathlib import Path


REPO_ROOT = Path(__file__).resolve().parents[1]
EVENT_PATH = REPO_ROOT / ".codex" / "precision" / "precision_events.tsv"
ACTIVE_PATH = REPO_ROOT / ".codex" / "precision" / "precision_active_known.tsv"
ACTIONS_PATH = REPO_ROOT / ".codex" / "precision" / "precision_hook_actions.md"
LOG_PATH = REPO_ROOT / ".codex" / "precision" / "precision_hook_debug.log"
SESSIONS_ROOT = Path.home() / ".codex" / "sessions"


def main() -> int:
    raw = sys.stdin.read()
    write_debug(raw)
    notification = extract_notification(raw)
    notifications = []
    if notification:
        notifications.append(notification)
    notifications.extend(scan_session_notifications(raw))

    handled = []
    closed = read_closed_agent_ids()
    active_ids = read_active_agent_ids()
    seen = set()
    for item in notifications:
        agent_id = item.get("agent_path") or item.get("agent_id")
        if not agent_id or agent_id in closed or agent_id in seen or agent_id not in active_ids:
            continue
        seen.add(agent_id)
        events = events_for_notification(item)
        if events:
            append_events(events)
            handled.append((agent_id, events))

    if handled:
        queue_output = run_queue()
        write_actions(build_actions_many(handled, queue_output))
    return 0


def extract_notification(raw: str) -> dict | None:
    raw = raw.strip()
    if not raw:
        return None

    candidates = [raw]
    match = re.search(r"<subagent_notification>\s*(\{.*?\})\s*</subagent_notification>", raw, re.S)
    if match:
        candidates.insert(0, match.group(1))

    for candidate in candidates:
        try:
            data = json.loads(candidate)
        except json.JSONDecodeError:
            continue
        found = find_notification_object(data)
        if found:
            return found
    return None


def find_notification_object(value):
    if isinstance(value, dict):
        if "agent_path" in value and "status" in value:
            return value
        for item in value.values():
            found = find_notification_object(item)
            if found:
                return found
    elif isinstance(value, list):
        for item in value:
            found = find_notification_object(item)
            if found:
                return found
    return None


def scan_session_notifications(raw: str) -> list[dict]:
    session_id = session_id_from_hook_input(raw)
    session_path = find_session_path(session_id) if session_id else None
    if not session_path:
        session_path = session_path_from_hook_input(raw)
    if not session_path:
        return []
    return extract_notifications_from_session(session_path)


def session_path_from_hook_input(raw: str) -> Path | None:
    try:
        data = json.loads(raw)
    except json.JSONDecodeError:
        return None
    if not isinstance(data, dict):
        return None
    value = data.get("transcript_path")
    if isinstance(value, str) and value:
        path = Path(value)
        if path.exists():
            return path
    return None


def session_id_from_hook_input(raw: str) -> str | None:
    try:
        data = json.loads(raw)
    except json.JSONDecodeError:
        return None
    if isinstance(data, dict) and isinstance(data.get("session_id"), str):
        return data["session_id"]
    return None


def find_session_path(session_id: str) -> Path | None:
    exact = list(SESSIONS_ROOT.glob(f"**/rollout-*{session_id}.jsonl"))
    if exact:
        return max(exact, key=lambda path: path.stat().st_mtime)
    matches = []
    for path in SESSIONS_ROOT.glob("**/*.jsonl"):
        try:
            with path.open("r", encoding="utf-8", errors="replace") as handle:
                first = handle.readline()
        except OSError:
            continue
        if f'"id":"{session_id}"' in first or f'"session_id":"{session_id}"' in first:
            matches.append(path)
    if matches:
        return max(matches, key=lambda path: path.stat().st_mtime)
    return None


def extract_notifications_from_text(text: str) -> list[dict]:
    out = []
    for match in re.finditer(r"<subagent_notification>\s*(\{.*?\})\s*</subagent_notification>", text, re.S):
        try:
            out.append(json.loads(unescape_json_text(match.group(1))))
        except json.JSONDecodeError:
            continue
    return out


def extract_notifications_from_session(path: Path) -> list[dict]:
    out = []
    try:
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError:
        return out
    for line in lines:
        try:
            row = json.loads(line)
        except json.JSONDecodeError:
            continue
        payload = row.get("payload")
        if not isinstance(payload, dict):
            continue
        if payload.get("type") != "message" or payload.get("role") != "user":
            continue
        for part in payload.get("content", []):
            if isinstance(part, dict) and isinstance(part.get("text"), str):
                out.extend(extract_notifications_from_text(part["text"]))
    return out


def unescape_json_text(text: str) -> str:
    if '\\"' in text or "\\n" in text:
        try:
            return json.loads(f'"{text}"')
        except json.JSONDecodeError:
            return text
    return text


def read_closed_agent_ids() -> set[str]:
    closed = set()
    try:
        lines = EVENT_PATH.read_text(encoding="utf-8").splitlines()
    except FileNotFoundError:
        return closed
    for line in lines:
        fields = line.split("\t")
        if len(fields) == 2 and fields[0] == "close":
            closed.add(fields[1])
    return closed


def read_active_agent_ids() -> set[str]:
    active = set()
    try:
        lines = ACTIVE_PATH.read_text(encoding="utf-8").splitlines()
    except FileNotFoundError:
        return active
    for line in lines:
        fields = line.split("\t")
        if len(fields) >= 2:
            active.add(fields[0])
    return active


def events_for_notification(notification: dict) -> list[str]:
    agent_id = notification.get("agent_path") or notification.get("agent_id")
    status = notification.get("status")
    if not agent_id or not isinstance(status, dict) or not status:
        return []

    status_kind, status_text = next(iter(status.items()))
    content_path = extract_content_path(status_text) or active_path_for_agent(agent_id)
    if not content_path:
        return [f"close\t{agent_id}"]

    events = [f"close\t{agent_id}"]
    if status_kind == "completed" and is_clean_pass(status_text):
        events.append(f"pass\t{content_path}\tfresh_review_passed")
    else:
        reason = "needs_fresh_review_after_agent_edit"
        if status_kind != "completed":
            reason = f"needs_fresh_review_after_agent_{status_kind}"
        events.append(f"fresh\t{content_path}\t{reason}")
    return events


def extract_content_path(text: object) -> str | None:
    if not isinstance(text, str):
        return None
    match = re.search(r"content/\d{4}/[A-Za-z0-9_]+\.tex", text)
    if match:
        return match.group(0)
    return None


def active_path_for_agent(agent_id: str) -> str | None:
    try:
        lines = ACTIVE_PATH.read_text(encoding="utf-8").splitlines()
    except FileNotFoundError:
        return None
    for line in lines:
        fields = line.split("\t")
        if len(fields) >= 2 and fields[0] == agent_id:
            return fields[1]
    return None


def is_clean_pass(text: object) -> bool:
    if not isinstance(text, str):
        return False
    upper = text.upper()
    if "STATUS" not in upper or "PASS" not in upper:
        return False
    clean_markers = [
        "改动文件：无",
        "改动文件: 无",
        "changed files: none",
        "modified files: none",
        "no changes",
    ]
    return any(marker.lower() in text.lower() for marker in clean_markers)


def append_events(events: list[str]) -> None:
    EVENT_PATH.parent.mkdir(parents=True, exist_ok=True)
    with EVENT_PATH.open("a", encoding="utf-8") as handle:
        for event in events:
            handle.write(event + "\n")


def run_queue() -> str:
    cmd = ["go", "run", "tools/precision_queue.go", "-max-active", "32", "-limit", "40"]
    result = subprocess.run(cmd, cwd=REPO_ROOT, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, check=False)
    return result.stdout


def build_actions(agent_id: str, events: list[str], queue_output: str) -> list[str]:
    lines = [f"- close_agent: {agent_id}"]
    for event in events:
        lines.append(f"- event: `{event}`")
    for line in queue_output.splitlines():
        if line.startswith("content/"):
            fields = line.split("\t")
            if len(fields) >= 3:
                lines.append(f"- spawn_candidate: `{fields[0]}` source=`{fields[1]}` reason=`{fields[2]}`")
        elif line.startswith("active_count=") or line.startswith("queue_warning"):
            lines.append(f"- queue: `{line}`")
    return lines


def build_actions_many(handled: list[tuple[str, list[str]]], queue_output: str) -> list[str]:
    lines = []
    for agent_id, events in handled:
        lines.append(f"- close_agent: {agent_id}")
        for event in events:
            lines.append(f"- event: `{event}`")
    for line in queue_output.splitlines():
        if line.startswith("content/"):
            fields = line.split("\t")
            if len(fields) >= 3:
                lines.append(f"- spawn_candidate: `{fields[0]}` source=`{fields[1]}` reason=`{fields[2]}`")
        elif line.startswith("active_count=") or line.startswith("queue_warning"):
            lines.append(f"- queue: `{line}`")
    return lines


def write_actions(lines: list[str]) -> None:
    ACTIONS_PATH.parent.mkdir(parents=True, exist_ok=True)
    body = ["# Precision Hook Actions", "", *lines, ""]
    ACTIONS_PATH.write_text("\n".join(body), encoding="utf-8")


def write_debug(raw: str) -> None:
    LOG_PATH.parent.mkdir(parents=True, exist_ok=True)
    preview = raw[:2000].replace("\n", "\\n")
    with LOG_PATH.open("a", encoding="utf-8") as handle:
        handle.write(f"len={len(raw)} preview={preview}\n")


if __name__ == "__main__":
    raise SystemExit(main())
