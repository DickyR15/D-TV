import hashlib
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from prepare_android_mpv import prepare_one


class PrepareMpvTests(unittest.TestCase):
    def setUp(self):
        self.temp = TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.directory = Path(self.temp.name)
        self.name = "test.jar"
        self.payload = b"verified test payload"
        self.digest = hashlib.sha256(self.payload).hexdigest()

    def prepare(self):
        prepare_one(self.directory, self.name, len(self.payload), self.digest, "curl")

    def test_valid_cached_jar_needs_no_download(self):
        (self.directory / self.name).write_bytes(self.payload)
        with patch("prepare_android_mpv.subprocess.run") as run:
            self.prepare()
        run.assert_not_called()

    def test_corrupt_download_retries_and_promotes_only_verified_file(self):
        def download(args, **kwargs):
            file = Path(args[args.index("--output") + 1])
            file.write_bytes(self.payload if "?dtv_retry=" in args[-1] else b"bad")
            return SimpleNamespace(returncode=0)
        with patch("prepare_android_mpv.subprocess.run", side_effect=download) as run, patch("prepare_android_mpv.time.sleep"):
            self.prepare()
        self.assertEqual(run.call_count, 2)
        self.assertEqual((self.directory / self.name).read_bytes(), self.payload)
        self.assertEqual(list(self.directory.glob("*.part")), [])

    def test_failed_download_never_promotes_unverified_file(self):
        def download(args, **kwargs):
            Path(args[args.index("--output") + 1]).write_bytes(b"invalid")
            return SimpleNamespace(returncode=22)
        with patch("prepare_android_mpv.subprocess.run", side_effect=download), patch("prepare_android_mpv.time.sleep"):
            with self.assertRaises(SystemExit):
                self.prepare()
        self.assertFalse((self.directory / self.name).exists())
        self.assertEqual(list(self.directory.glob("*.part")), [])


if __name__ == "__main__":
    unittest.main()
