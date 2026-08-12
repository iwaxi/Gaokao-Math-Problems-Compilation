#!/usr/bin/env python3
"""Build an immutable-order worklist from the current blocks of one campaign."""

from __future__ import annotations

import argparse
import csv
import os
import tempfile
from pathlib import Path


def _read_tsv(path: Path) -> list[dict[str, str]]:
    with path.open("r", encoding="utf-8", newline="") as handle:
        return list(csv.DictReader(handle, delimiter="\t"))


def current_blocked_paths(events_path: Path, campaign_prefix: str) -> set[str]:
    blocked: set[str] = set()
    for row in _read_tsv(events_path):
        if not row.get("reason", "").startswith(campaign_prefix):
            continue
        if row.get("event") == "block":
            blocked.add(row["content_path"])
        elif row.get("event") in {"activate", "complete", "pass", "reopen"}:
            blocked.discard(row["content_path"])
    return blocked


def build_blocked_worklist(
    source_path: Path,
    events_path: Path,
    output_path: Path,
    campaign_prefix: str,
) -> int:
    blocked = current_blocked_paths(events_path, campaign_prefix)
    with source_path.open("r", encoding="utf-8", newline="") as source:
        reader = csv.DictReader(source, delimiter="\t")
        fieldnames = reader.fieldnames
        if not fieldnames or "content_path" not in fieldnames:
            raise ValueError(f"invalid worklist header: {source_path}")
        rows = [row for row in reader if row["content_path"] in blocked]

    output_path.parent.mkdir(parents=True, exist_ok=True)
    descriptor, temporary_name = tempfile.mkstemp(
        prefix=f".{output_path.name}.",
        dir=output_path.parent,
        text=True,
    )
    try:
        with os.fdopen(descriptor, "w", encoding="utf-8", newline="") as output:
            writer = csv.DictWriter(
                output,
                delimiter="\t",
                fieldnames=fieldnames,
                lineterminator="\n",
            )
            writer.writeheader()
            writer.writerows(rows)
        os.replace(temporary_name, output_path)
    except BaseException:
        Path(temporary_name).unlink(missing_ok=True)
        raise
    return len(rows)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source-worklist", type=Path, required=True)
    parser.add_argument("--events", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--campaign-prefix", required=True)
    args = parser.parse_args()
    count = build_blocked_worklist(
        args.source_worklist,
        args.events,
        args.out,
        args.campaign_prefix,
    )
    print(f"blocked={count}")


if __name__ == "__main__":
    main()
