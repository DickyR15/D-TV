import unittest

from stage_hongguo_private_preset import PLACEHOLDERS, normalize_placeholders


class PrivatePresetNormalizationTests(unittest.TestCase):
    def test_only_expected_placeholders_are_normalized(self):
        original = b"prefix:" + b":".join(old for old, _ in PLACEHOLDERS) + b":suffix"
        expected = b"prefix:" + b":".join(new for _, new in PLACEHOLDERS) + b":suffix"
        self.assertEqual(normalize_placeholders(original), expected)

    def test_missing_duplicate_or_mixed_placeholder_fails_closed(self):
        good = b":".join(old for old, _ in PLACEHOLDERS)
        with self.assertRaises(ValueError):
            normalize_placeholders(b"missing")
        with self.assertRaises(ValueError):
            normalize_placeholders(good + PLACEHOLDERS[0][0])
        with self.assertRaises(ValueError):
            normalize_placeholders(good + PLACEHOLDERS[1][1])


if __name__ == "__main__":
    unittest.main()
