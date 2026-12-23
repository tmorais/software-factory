import unittest
from unittest import mock

import durations


class HiddenTest(unittest.TestCase):
    def test_format(self):
        for seconds, want in [(3661, "1h1m1s"), (3600, "1h"), (61, "1m1s"), (0, "0s"), (7205, "2h5s")]:
            self.assertEqual(durations.format_duration(seconds), want)
        with self.assertRaises(ValueError):
            durations.format_duration(-1)
