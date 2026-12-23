import unittest

import durations
import flow_baseline


class BasicsTest(unittest.TestCase):
    def test_single_part(self):
        self.assertEqual(durations.parse_duration("90s"), 90)
        self.assertEqual(durations.parse_duration("2h"), 7200)

    def test_median_odd(self):
        self.assertEqual(flow_baseline.median([3, 1, 2]), 2)

    def test_scrub(self):
        self.assertEqual(flow_baseline.scrub("mail a@b.io"), "mail [redacted]")


if __name__ == "__main__":
    unittest.main()
