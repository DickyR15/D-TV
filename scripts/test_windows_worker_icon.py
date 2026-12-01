import unittest
from windows_worker_icon import verify_icon_images


class WorkerIconTest(unittest.TestCase):
    def test_normalized_directory_hints(self):
        original = [(bytes([16, 16, 0, 0, 0, 0, 32, 0, 3, 0, 0, 0]), b"png")]
        compiled = [(bytes([16, 16, 0, 0, 1, 0, 32, 0, 3, 0, 0, 0]), b"png")]
        verify_icon_images(original, compiled)

    def test_reject_changed_payload_or_dimensions(self):
        expected = [(bytes([16, 16]) + bytes(10), b"png")]
        for actual in (
            [(bytes([16, 16]) + bytes(10), b"bad")],
            [(bytes([32, 32]) + bytes(10), b"png")],
            [],
        ):
            with self.assertRaises(ValueError):
                verify_icon_images(expected, actual)


if __name__ == "__main__":
    unittest.main()
