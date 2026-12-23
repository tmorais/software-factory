import unittest
from unittest import mock

import hashlib

import flow_baseline

ROW = {"wall_clock_hours": 1.0, "issue_cycle_hours": None, "review_rounds": 0, "commits_after_first_review": None,
       "spec_scenarios": None, "sent_back": False, "has_proof": True}
SNAP = {"repo": "o/r", "since": 1, "fetched_at": "2026-01-01T00:00:00Z", "epic": None, "prs": [{
    "number": 1, "title": "t", "created_at": "2026-01-01T00:00:00Z", "merged_at": "2026-01-01T02:00:00Z",
    "issues": [], "comments": [], "commit_times": [], "has_proof": True, "spec_scenarios": 2}]}

GOLDEN = "2717f30b0c6bccd9a7039df723549ce8622dd267e84873a62f49e605a47a8851"


class HiddenTest(unittest.TestCase):
    def test_output_unchanged(self):
        report = flow_baseline.build_report(SNAP)
        self.assertEqual(hashlib.sha256(flow_baseline.render_md(report).encode()).hexdigest(), GOLDEN)
        lines = flow_baseline.render_summary(report)
        self.assertEqual(lines[0], "## Summary")
        self.assertTrue(lines[-1].startswith("- "))
        self.assertIn("\n".join(lines) + "\n\n## Definitions", flow_baseline.render_md(report))

    def test_render_md_uses_it(self):
        with mock.patch.object(flow_baseline, "render_summary", return_value=["SENTINEL"]):
            self.assertIn("SENTINEL", flow_baseline.render_md(flow_baseline.build_report(SNAP)))
