import json
import tempfile
import threading
import unittest
from datetime import datetime, timezone
from http.server import ThreadingHTTPServer
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import urlopen

from tools.typeset.frontend import server


CAMPAIGN = "online_solution_backfill_2026-08-10:"


class SnapshotTest(unittest.TestCase):
    def test_build_snapshot_accepts_campaign_and_worklist_configuration(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self._write_fixture(root)
            direct_campaign = "direct_solution_backfill_2026-08-12:"
            events = root / "tools/typeset/events.tsv"
            events.write_text(
                events.read_text(encoding="utf-8").replace(
                    CAMPAIGN,
                    direct_campaign,
                ),
                encoding="utf-8",
            )
            direct_worklist = root / "tmp/direct.tsv"
            direct_filtered = root / "tmp/direct_filtered.tsv"
            direct_worklist.write_text(
                (root / "tmp/solution_gap_worklist_old_to_new.tsv").read_text(
                    encoding="utf-8"
                ),
                encoding="utf-8",
            )
            direct_filtered.write_text(
                (root / "tmp/solution_gap_worklist_unblocked.tsv").read_text(
                    encoding="utf-8"
                ),
                encoding="utf-8",
            )

            snapshot = server.build_snapshot(
                root,
                now=datetime(2026, 8, 12, 0, 0, tzinfo=timezone.utc),
                campaign_prefix=direct_campaign,
                max_active=63,
                worklist_path=Path("tmp/direct.tsv"),
                filtered_worklist_path=Path("tmp/direct_filtered.tsv"),
                title="Luna/xhigh 独立详细解答",
                model="gpt-5.6-luna",
                reasoning_effort="xhigh",
                direct_solutions=True,
            )

            self.assertEqual(direct_campaign, snapshot["campaign"]["eventPrefix"])
            self.assertEqual(63, snapshot["campaign"]["maxActive"])
            self.assertEqual(
                "Luna/xhigh 独立详细解答",
                snapshot["campaign"]["title"],
            )
            self.assertEqual("gpt-5.6-luna", snapshot["campaign"]["model"])
            self.assertEqual("xhigh", snapshot["campaign"]["reasoningEffort"])
            self.assertTrue(snapshot["campaign"]["directSolutions"])
            self.assertEqual(
                "tmp/direct.tsv",
                snapshot["campaign"]["worklistPath"],
            )
            self.assertEqual(1, snapshot["counts"]["papers"]["active"])

    def test_build_snapshot_classifies_campaign_scope_and_active_round(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self._write_fixture(root)

            snapshot = server.build_snapshot(
                root,
                now=datetime(2026, 8, 10, 12, 0, tzinfo=timezone.utc),
            )

            self.assertEqual(2, snapshot["schemaVersion"])
            self.assertEqual(64, snapshot["campaign"]["maxActive"])
            self.assertEqual(
                {
                    "total": 3,
                    "gaps": 30,
                    "active": 1,
                    "completed": 1,
                    "blocked": 1,
                    "queued": 0,
                    "resolved": 2,
                    "provenanceFiles": 1,
                },
                snapshot["counts"]["papers"],
            )
            self.assertEqual(
                {
                    "activate": 2,
                    "complete": 1,
                    "pass": 1,
                    "block": 1,
                    "risk": 0,
                },
                snapshot["counts"]["events"],
            )

            self.assertEqual(1, len(snapshot["active"]))
            active = snapshot["active"][0]
            self.assertEqual("thread-a2", active["threadId"])
            self.assertEqual("content/1977/a.tex", active["contentPath"])
            self.assertEqual(10, active["gapCount"])
            self.assertEqual(2, active["round"])
            self.assertEqual("fresh_review", active["phase"])
            self.assertTrue(active["hasProvenance"])

            self.assertEqual(1, len(snapshot["blocked"]))
            self.assertEqual("content/1977/b.tex", snapshot["blocked"][0]["contentPath"])
            self.assertEqual("source_or_license_blocked", snapshot["blocked"][0]["reason"])

    def test_terminal_validation_failure_removes_historical_block(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self._write_fixture(root)
            events = root / "tools/typeset/events.tsv"
            events.write_text(
                events.read_text(encoding="utf-8")
                + f"2026-08-10T09:55:00+08:00\tcomplete\tcontent/1977/b.tex\t"
                f"thread-b1\t{CAMPAIGN}terminal_validation_failed\n",
                encoding="utf-8",
            )
            filtered = root / "tmp/solution_gap_worklist_unblocked.tsv"
            filtered.write_text(
                "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
                "content/1977/a.tex\tsource/a.pdf\t10\tprovenance/solutions/1977/a.md\n"
                "content/1977/b.tex\tsource/b.pdf\t8\tprovenance/solutions/1977/b.md\n"
                "content/1977/c.tex\tsource/c.pdf\t12\tprovenance/solutions/1977/c.md\n",
                encoding="utf-8",
            )

            snapshot = server.build_snapshot(
                root,
                now=datetime(2026, 8, 10, 12, 0, tzinfo=timezone.utc),
            )

            self.assertEqual(0, snapshot["counts"]["papers"]["blocked"])
            self.assertEqual(1, snapshot["counts"]["papers"]["queued"])
            self.assertEqual([], snapshot["blocked"])

    def test_active_round_separates_unaccepted_validation_and_operational_retries(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self._write_fixture(root)
            manifest = root / "tools/typeset/manifest.tsv"
            manifest.write_text(
                manifest.read_text(encoding="utf-8").replace(
                    "content/1977/a.tex\tsource/a.pdf\tprocessing\tthread-a2",
                    "content/1977/a.tex\tsource/a.pdf\tprocessing\tthread-a5",
                ),
                encoding="utf-8",
            )
            events = root / "tools/typeset/events.tsv"
            events.write_text(
                events.read_text(encoding="utf-8")
                + f"2026-08-10T09:35:00+08:00\tcomplete\tcontent/1977/a.tex\t"
                f"thread-a2\t{CAMPAIGN}report_protocol_error\n"
                + f"2026-08-10T09:36:00+08:00\tactivate\tcontent/1977/a.tex\t"
                f"thread-a3\t{CAMPAIGN}fresh_review\n"
                + f"2026-08-10T09:37:00+08:00\tcomplete\tcontent/1977/a.tex\t"
                f"thread-a3\t{CAMPAIGN}terminal_validation_failed"
                "|errors=pass_has_blocked_entries\n"
                + f"2026-08-10T09:38:00+08:00\tactivate\tcontent/1977/a.tex\t"
                f"thread-a4\t{CAMPAIGN}fresh_review\n"
                + f"2026-08-10T09:39:00+08:00\tcomplete\tcontent/1977/a.tex\t"
                f"thread-a4\t{CAMPAIGN}model_capacity_error\n"
                + f"2026-08-10T09:40:00+08:00\tactivate\tcontent/1977/a.tex\t"
                f"thread-a5\t{CAMPAIGN}fresh_review\n",
                encoding="utf-8",
            )

            snapshot = server.build_snapshot(
                root,
                now=datetime(2026, 8, 10, 12, 0, tzinfo=timezone.utc),
            )

            active = snapshot["active"][0]
            self.assertEqual(2, active["round"])
            self.assertEqual(5, active["attempt"])
            self.assertEqual(3, active["unacceptedRetries"])
            self.assertEqual(1, active["validationRetries"])
            self.assertEqual(2, active["operationalRetries"])

    def test_http_snapshot_is_live_json_and_unknown_api_is_not_found(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self._write_fixture(root)
            static_dir = root / "tools/typeset/frontend"
            static_dir.mkdir(parents=True, exist_ok=True)
            (static_dir / "index.html").write_text("dashboard", encoding="utf-8")

            httpd = ThreadingHTTPServer(
                ("127.0.0.1", 0),
                server.make_handler(root, static_dir),
            )
            thread = threading.Thread(target=httpd.serve_forever, daemon=True)
            thread.start()
            base_url = f"http://127.0.0.1:{httpd.server_port}"
            try:
                with urlopen(f"{base_url}/api/snapshot") as response:
                    payload = json.load(response)
                    self.assertEqual(200, response.status)
                    self.assertEqual(
                        "application/json; charset=utf-8",
                        response.headers["Content-Type"],
                    )
                    self.assertEqual("no-store", response.headers["Cache-Control"])
                    self.assertEqual(2, payload["schemaVersion"])

                with urlopen(f"{base_url}/") as response:
                    self.assertEqual("no-store", response.headers["Cache-Control"])

                with self.assertRaises(HTTPError) as raised:
                    urlopen(f"{base_url}/api/missing")
                self.assertEqual(404, raised.exception.code)
            finally:
                httpd.shutdown()
                httpd.server_close()
                thread.join(timeout=2)

    def _write_fixture(self, root):
        (root / "tools/typeset").mkdir(parents=True)
        (root / "tmp").mkdir()
        (root / "provenance/solutions/1977").mkdir(parents=True)

        (root / "tmp/solution_gap_worklist_old_to_new.tsv").write_text(
            "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
            "content/1977/a.tex\tsource/a.pdf\t10\tprovenance/solutions/1977/a.md\n"
            "content/1977/b.tex\tsource/b.pdf\t8\tprovenance/solutions/1977/b.md\n"
            "content/1977/c.tex\tsource/c.pdf\t12\tprovenance/solutions/1977/c.md\n",
            encoding="utf-8",
        )
        (root / "tmp/solution_gap_worklist_unblocked.tsv").write_text(
            "content_path\tsource_pdf\tgap_count\tprovenance_path\n"
            "content/1977/a.tex\tsource/a.pdf\t10\tprovenance/solutions/1977/a.md\n"
            "content/1977/c.tex\tsource/c.pdf\t12\tprovenance/solutions/1977/c.md\n",
            encoding="utf-8",
        )
        (root / "tools/typeset/manifest.tsv").write_text(
            "content_path\tsource_pdf\tstatus\tactive_agent_id\n"
            "content/1977/a.tex\tsource/a.pdf\tprocessing\tthread-a2\n"
            "content/1977/b.tex\tsource/b.pdf\tprocessing\t-\n"
            "content/1977/c.tex\tsource/c.pdf\tcompleted\t-\n",
            encoding="utf-8",
        )
        (root / "tools/typeset/events.tsv").write_text(
            "timestamp\tevent\tcontent_path\tagent_id\treason\n"
            f"2026-08-10T09:00:00+08:00\tactivate\tcontent/1977/a.tex\tthread-a1\t{CAMPAIGN}initial\n"
            f"2026-08-10T09:20:00+08:00\tcomplete\tcontent/1977/a.tex\tthread-a1\t{CAMPAIGN}changed_needs_fresh_review\n"
            f"2026-08-10T09:30:00+08:00\tactivate\tcontent/1977/a.tex\tthread-a2\t{CAMPAIGN}fresh_review\n"
            f"2026-08-10T09:35:00+08:00\tblock\tcontent/1977/b.tex\tthread-b1\t{CAMPAIGN}source_or_license_blocked\n"
            f"2026-08-10T09:40:00+08:00\tpass\tcontent/1977/c.tex\tthread-c1\t{CAMPAIGN}fresh_review_pass\n"
            f"2026-08-10T09:50:00+08:00\tactivate\tcontent/outside.tex\tthread-x\tother_campaign:initial\n",
            encoding="utf-8",
        )
        (root / "provenance/solutions/1977/a.md").write_text(
            "# source\n",
            encoding="utf-8",
        )


if __name__ == "__main__":
    unittest.main()
