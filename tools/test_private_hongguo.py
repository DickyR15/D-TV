import hashlib
from pathlib import Path
import tempfile
import unittest
import zipfile

from build_private_hongguo import verify_archive, verify_bytes


class PrivatePackageTest(unittest.TestCase):
    def test_archive_exact_bytes(self):
        data = b"public synthetic test fixture"
        digest = hashlib.sha256(data).hexdigest()
        with tempfile.TemporaryDirectory() as directory:
            package = Path(directory) / "fixture.apk"
            with zipfile.ZipFile(package, "w") as z:
                z.writestr("assets/flutter_assets/assets/hongguo/hongguo.js", data)
            verify_archive(package, digest)
            with self.assertRaises(ValueError):
                verify_archive(package, "0" * 64)

    def test_missing_and_duplicate_asset(self):
        data = b"fixture"
        digest = hashlib.sha256(data).hexdigest()
        with tempfile.TemporaryDirectory() as directory:
            package = Path(directory) / "fixture.zip"
            with zipfile.ZipFile(package, "w") as z:
                z.writestr("other.txt", data)
            with self.assertRaises(ValueError):
                verify_archive(package, digest)
            with zipfile.ZipFile(package, "a") as z:
                z.writestr("data/flutter_assets/assets/hongguo/hongguo.js", data)
                z.writestr("other/flutter_assets/assets/hongguo/hongguo.js", data)
            with self.assertRaises(ValueError):
                verify_archive(package, digest)

    def test_size_limit(self):
        data = b"x" * (512 * 1024 + 1)
        with self.assertRaises(ValueError):
            verify_bytes(data, hashlib.sha256(data).hexdigest())


if __name__ == "__main__":
    unittest.main()
