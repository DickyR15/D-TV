import base64
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import stage_hongguo_private_preset as stage
import verify_private_source_archive as verifier


class PrivatePresetTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.git("init", "-q")
        self.git("config", "user.email", "test@example.invalid")
        self.git("config", "user.name", "Fixture")
        (self.repo / "hongguo").mkdir()
        self.key = self.root / "key.pem"
        subprocess.run(["openssl", "genpkey", "-algorithm", "Ed25519", "-out", str(self.key)], check=True, capture_output=True)
        public = subprocess.check_output(["openssl", "pkey", "-in", str(self.key), "-pubout", "-outform", "DER"])
        self.addCleanup(patch.stopall)
        patch.object(verifier, "PUBLIC_KEY", public[-32:]).start()
        raw = self.write_archive("1.1.0-dev.24", 25)
        anchor = self.commit()
        patch.object(stage, "BASELINE_COMMIT", anchor).start()
        patch.object(stage, "BASELINE_DIGEST", hashlib.sha256(raw).hexdigest()).start()

    def git(self, *args):
        return subprocess.check_output(["git", "-C", str(self.repo), *args], stderr=subprocess.DEVNULL).decode().strip()

    def commit(self):
        self.git("add", ".")
        self.git("commit", "-qm", "fixture")
        return self.git("rev-parse", "HEAD")

    def write_archive(self, version, revision, *, canonical=False):
        raw = (f'const meta = {{version: "{version}"}};\n'.encode()
               + b"\n".join(pair[int(canonical)] for pair in stage.PLACEHOLDERS))
        manifest = json.dumps({"schema":1,"kind":"private-source-cache","id":"hongguo",
                               "revision":revision,"version":version,"sha256":hashlib.sha256(raw).hexdigest()})
        path = self.root / "manifest"
        path.write_text(manifest, encoding="utf-8")
        sig = subprocess.check_output(["openssl","pkeyutl","-sign","-inkey",str(self.key),"-rawin","-in",str(path)])
        directory = self.repo / "hongguo"
        (directory / "hongguo.js").write_bytes(raw)
        (directory / "release.json").write_text(json.dumps({"release":manifest,"signature":base64.b64encode(sig).decode(),"script":raw.decode()}),encoding="utf-8")
        return raw

    def test_new_signed_revision_resolves_without_manual_pin_and_stages(self):
        raw = self.write_archive("1.1.0-dev.25", 26, canonical=True)
        head = self.commit()
        lock = stage.resolve(self.repo)
        self.assertEqual((lock["commit"], lock["revision"], lock["version"]), (head, 26, "1.1.0-dev.25"))
        target = self.root / "app"
        core = target / "native" / "core"
        (core / "source_modules").mkdir(parents=True)
        (core / "pure_core_sources.go").touch()
        stage.stage(self.repo, target, lock)
        self.assertEqual((core / "source_modules" / "hongguo_private_preset_staged.js").read_bytes(),raw)
        self.assertIn("1.1.0-dev.25",(core / "hongguo_private_preset_staged.go").read_text())
        with self.assertRaises(ValueError):
            stage.stage(self.repo, target, {**lock,"revision":27})

    def test_separate_upload_is_allowed_but_incomplete_head_rejected(self):
        old_package = (self.repo / "hongguo/release.json").read_bytes()
        self.write_archive("1.1.0-dev.25", 26)
        new_package = (self.repo / "hongguo/release.json").read_bytes()
        (self.repo / "hongguo/release.json").write_bytes(old_package)
        self.commit()
        with self.assertRaises(ValueError):
            stage.resolve(self.repo)
        (self.repo / "hongguo/release.json").write_bytes(new_package)
        self.commit()
        self.assertEqual(stage.resolve(self.repo)["revision"],26)

    def test_signed_rollback_and_same_revision_conflict_rejected(self):
        self.write_archive("1.1.0-dev.25", 26)
        self.commit()
        self.write_archive("1.1.0-dev.24", 27)
        self.commit()
        with self.assertRaises(ValueError):
            stage.resolve(self.repo)

    def test_same_revision_changed_version_rejected(self):
        self.write_archive("1.1.0-dev.25", 25)
        self.commit()
        with self.assertRaises(ValueError):
            stage.resolve(self.repo)

    def test_corrected_revision_after_rejected_conflict(self):
        self.write_archive("1.1.0-dev.25", 25)
        self.commit()
        with self.assertRaises(ValueError):
            stage.resolve(self.repo)
        self.write_archive("1.1.0-dev.25", 26)
        head = self.commit()
        lock = stage.resolve(self.repo)
        self.assertEqual((lock["commit"], lock["revision"]), (head, 26))

    def test_rejected_history_never_lowers_high_water_mark(self):
        self.write_archive("1.1.0-dev.26", 27)
        self.commit()
        self.write_archive("1.1.0-dev.25", 26)
        self.commit()
        with self.assertRaises(ValueError):
            stage.resolve(self.repo)
        self.write_archive("1.1.0-dev.25", 28)
        self.commit()
        with self.assertRaises(ValueError):
            stage.resolve(self.repo)
        self.write_archive("1.1.0-dev.27", 28)
        head = self.commit()
        self.assertEqual(stage.resolve(self.repo)["commit"], head)

    def test_later_replay_of_older_signed_archive_rejected(self):
        old = {n:(self.repo/"hongguo"/n).read_bytes() for n in stage.FILES}
        self.write_archive("1.1.0-dev.25", 26)
        self.commit()
        for n,v in old.items():
            (self.repo/"hongguo"/n).write_bytes(v)
        self.commit()
        with self.assertRaises(ValueError):
            stage.resolve(self.repo)

    def test_unchanged_archive_and_changed_optional_configuration(self):
        (self.repo / "hongguo" / "other.json").write_text("{}")
        head = self.commit()
        self.assertEqual(stage.resolve(self.repo)["commit"],head)

    def test_mixed_or_duplicate_signing_placeholders_rejected(self):
        good = b":".join(old for old, _ in stage.PLACEHOLDERS)
        self.assertEqual(stage.normalize_placeholders(good),b":".join(new for _,new in stage.PLACEHOLDERS))
        for raw in (b"missing",good+stage.PLACEHOLDERS[0][0],good+stage.PLACEHOLDERS[1][1]):
            with self.assertRaises(ValueError):
                stage.normalize_placeholders(raw)


if __name__ == "__main__":
    unittest.main()
