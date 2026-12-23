import unittest
from unittest import mock

import flow_baseline

ROW = {"wall_clock_hours": 1.0, "issue_cycle_hours": None, "review_rounds": 0, "commits_after_first_review": None,
       "spec_scenarios": None, "sent_back": False, "has_proof": True}
SNAP = {"repo": "o/r", "since": 1, "fetched_at": "2026-01-01T00:00:00Z", "epic": None, "prs": [{
    "number": 1, "title": "t", "created_at": "2026-01-01T00:00:00Z", "merged_at": "2026-01-01T02:00:00Z",
    "issues": [], "comments": [], "commit_times": [], "has_proof": True, "spec_scenarios": 2}]}


class HiddenTest(unittest.TestCase):
    def test_p75(self):
        a = flow_baseline.aggregate([dict(ROW, wall_clock_hours=float(n)) for n in range(1, 9)])
        self.assertEqual(a["wall_clock_hours"]["p75"], 6.0)
        self.assertIsNone(a["issue_cycle_hours"]["p75"])
        self.assertIsNone(a["cost_usd"]["p75"])

    def test_table(self):
        text = flow_baseline.render_md(flow_baseline.build_report(SNAP))
        table = text.split("## Summary")[1].split("\n- ")[0]
        rows = [line for line in table.splitlines() if line.startswith("|")]
        self.assertIn("| Median | p75 | p90 |", rows[0])
        self.assertTrue(all(line.count("|") == 6 for line in rows), rows)
