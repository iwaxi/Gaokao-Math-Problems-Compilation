from __future__ import annotations

import tempfile
import unittest
from pathlib import Path

from tools.typeset.build_blocked_worklist import build_blocked_worklist


class BuildBlockedWorklistTests(unittest.TestCase):
    def test_selects_only_current_blocks_for_the_requested_campaign(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "source.tsv"
            events = root / "events.tsv"
            output = root / "blocked.tsv"
            prefix = "direct:"
            source.write_text(
                "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
                "content/1977/a.tex\tsource/a.pdf\t1\tprovenance/a.md\n"
                "content/1978/b.tex\tsource/b.pdf\t2\tprovenance/b.md\n"
                "content/1979/c.tex\tsource/c.pdf\t3\tprovenance/c.md\n",
                encoding="utf-8",
            )
            events.write_text(
                "timestamp\tevent\tcontent_path\tagent_id\treason\n"
                "2026-08-12T00:00:00+08:00\tblock\tcontent/1977/a.tex\tt1\t"
                f"{prefix}source_or_license_blocked\n"
                "2026-08-12T00:01:00+08:00\tblock\tcontent/1978/b.tex\tt2\t"
                "other:source_or_license_blocked\n"
                "2026-08-12T00:02:00+08:00\tblock\tcontent/1979/c.tex\tt3\t"
                f"{prefix}source_or_license_blocked\n"
                "2026-08-12T00:03:00+08:00\tcomplete\tcontent/1979/c.tex\tt3\t"
                f"{prefix}terminal_validation_failed\n",
                encoding="utf-8",
            )

            count = build_blocked_worklist(
                source,
                events,
                output,
                prefix,
            )

            self.assertEqual(count, 1)
            self.assertEqual(
                output.read_text(encoding="utf-8"),
                "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
                "content/1977/a.tex\tsource/a.pdf\t1\tprovenance/a.md\n",
            )


if __name__ == "__main__":
    unittest.main()
