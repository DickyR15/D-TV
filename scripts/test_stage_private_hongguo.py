"""Tests for fourkvm signing staging from the private checkout."""
import base64
import importlib.util
import io
import json
from pathlib import Path
import tempfile
import unittest
from contextlib import redirect_stdout

spec = importlib.util.spec_from_file_location(
    "stage_private_hongguo",
    Path(__file__).with_name("stage_private_hongguo.py"),
)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class StageFourkvmSigningTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        (self.root / "native" / "core").mkdir(parents=True)
        self.source = self.root / "checkout" / "hongguo"
        self.source.mkdir(parents=True)
        self.target = self.root / "native" / "core" / "fourkvm_signing_staged.go"

    def tearDown(self):
        self.tmp.cleanup()

    def write_material(self, raw):
        material = base64.b64encode(raw).decode()
        (self.source / "fourkvm-signing.json").write_text(
            json.dumps({"material": material}), encoding="utf-8"
        )
        return material

    def test_stages_valid_material_without_logging_it(self):
        material = self.write_material(b"synthetic-test-material")
        out = io.StringIO()
        with redirect_stdout(out):
            staged = module.stage_fourkvm_signing(self.root, self.source)
        self.assertTrue(staged)
        self.assertIn(material, self.target.read_text(encoding="utf-8"))
        self.assertNotIn(material, out.getvalue())
        self.assertNotIn("synthetic", out.getvalue())

    def test_missing_file_stays_fail_closed(self):
        out = io.StringIO()
        with redirect_stdout(out):
            staged = module.stage_fourkvm_signing(self.root, self.source)
        self.assertFalse(staged)
        self.assertFalse(self.target.exists())
        self.assertIn("fail-closed", out.getvalue())

    def test_invalid_material_fails_build_without_leaking(self):
        (self.source / "fourkvm-signing.json").write_text(
            json.dumps({"material": "not!base64!secret"}), encoding="utf-8"
        )
        with self.assertRaises(SystemExit) as caught:
            module.stage_fourkvm_signing(self.root, self.source)
        self.assertNotIn("secret", str(caught.exception))
        self.assertFalse(self.target.exists())

    def test_oversized_file_fails_build(self):
        (self.source / "fourkvm-signing.json").write_bytes(b"x" * 5000)
        with self.assertRaises(SystemExit):
            module.stage_fourkvm_signing(self.root, self.source)


class StageHongguoModuleTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.source = self.root / "checkout" / "hongguo"
        self.source.mkdir(parents=True)
        self.destination = self.root / "assets" / "hongguo"

    def tearDown(self):
        self.tmp.cleanup()

    def test_absent_pair_skips_so_fourkvm_can_stage(self):
        # Private main carries hongguo.js/release.json, not the pinned
        # main.js/manifest.json pair; absence must not block fourkvm.
        (self.source / "hongguo.js").write_bytes(b"preset")
        out = io.StringIO()
        with redirect_stdout(out):
            staged = module.stage_hongguo_module(self.source, self.destination)
        self.assertFalse(staged)
        self.assertIn("skipping Hongguo staging", out.getvalue())
        self.assertFalse(self.destination.exists())

    def test_partial_pair_fails_closed(self):
        (self.source / "main.js").write_bytes(b"partial")
        with self.assertRaises(SystemExit):
            module.stage_hongguo_module(self.source, self.destination)


class StageTmdbApiKeyTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        (self.root / "native" / "core").mkdir(parents=True)
        self.source = self.root / "checkout" / "hongguo"
        self.source.mkdir(parents=True)
        self.target = self.root / "native" / "core" / "tmdb_cast_staged.go"

    def tearDown(self):
        self.tmp.cleanup()

    def write_material(self, raw):
        material = base64.b64encode(raw).decode()
        (self.source / "tmdb-api-key.json").write_text(
            json.dumps({"material": material}), encoding="utf-8"
        )
        return material

    def test_stages_valid_key_without_logging_it(self):
        material = self.write_material(b"synthetic-tmdb-key-0123456789")
        out = io.StringIO()
        with redirect_stdout(out):
            staged = module.stage_tmdb_api_key(self.root, self.source)
        self.assertTrue(staged)
        self.assertIn(material, self.target.read_text(encoding="utf-8"))
        self.assertNotIn(material, out.getvalue())
        self.assertNotIn("synthetic", out.getvalue())

    def test_missing_file_stays_fail_closed(self):
        out = io.StringIO()
        with redirect_stdout(out):
            staged = module.stage_tmdb_api_key(self.root, self.source)
        self.assertFalse(staged)
        self.assertFalse(self.target.exists())
        self.assertIn("fail-closed", out.getvalue())

    def test_invalid_material_fails_build_without_leaking(self):
        (self.source / "tmdb-api-key.json").write_text(
            json.dumps({"material": "not!base64!secret"}), encoding="utf-8"
        )
        with self.assertRaises(SystemExit) as caught:
            module.stage_tmdb_api_key(self.root, self.source)
        self.assertNotIn("secret", str(caught.exception))
        self.assertFalse(self.target.exists())

    def test_plaintext_key_instead_of_base64_fails_closed(self):
        # A raw key pasted as material is not canonical base64 of a
        # printable credential in the expected shape and must not stage.
        (self.source / "tmdb-api-key.json").write_text(
            json.dumps({"material": "abc"}), encoding="utf-8"
        )
        with self.assertRaises(SystemExit):
            module.stage_tmdb_api_key(self.root, self.source)
        self.assertFalse(self.target.exists())

    def test_oversized_file_fails_build(self):
        (self.source / "tmdb-api-key.json").write_bytes(b"x" * 5000)
        with self.assertRaises(SystemExit):
            module.stage_tmdb_api_key(self.root, self.source)


if __name__ == "__main__":
    unittest.main()
