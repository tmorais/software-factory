import unittest
from unittest import mock

import flow_baseline


class HiddenTest(unittest.TestCase):
    def test_median(self):
        self.assertEqual(flow_baseline.median([4, 1, 3, 2]), 2.5)
        self.assertEqual(flow_baseline.median([1.0, 1.013, 0, 5]), 1.01)
        self.assertEqual(flow_baseline.median([7]), 7)
        self.assertIsNone(flow_baseline.median([]))
