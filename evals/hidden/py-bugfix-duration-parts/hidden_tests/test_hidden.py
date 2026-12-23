import unittest
from unittest import mock

import durations


class HiddenTest(unittest.TestCase):
    def test_parts(self):
        self.assertEqual(durations.parse_duration("1h30m"), 5400)
        self.assertEqual(durations.parse_duration(" 2m5s "), 125)
        for bad in ["1h30", "5m!", "", "h", "90"]:
            with self.assertRaises(ValueError, msg=bad):
                durations.parse_duration(bad)
