"""Stage a pinned, verified private Hongguo preset for a private build only.

Never commit the staged .js or .go. The signed archive is not rewritten.
Only the two renamed signing placeholder tokens are normalized, retaining
the existing host-side signing and guest-only authorization contract.
"""
import argparse
import hashlib
from pathlib import Path
import re

from verify_private_source_archive import verify_archive, read_bounded, SCRIPT_LIMIT

EXPECTED_VERSION = "1.1.0-dev.24"
EXPECTED_REVISION = 25
EXPECTED_ORIGINAL_SHA256 = "6f3b4c5605fb2c31143e895baa4a6698067917c5229f802dcc924fbea8c5cf3a"
EXPECTED_STAGED_SHA256 = "4d651f17ec26a75add322eab1aafc770cc69089eeabbcb08a15e8a6111099bc6"

PLACEHOLDERS = (
    (b"__THL_HONGGUO_SIGNING_ID_BASE64__", b"__THL_HONGGUO_SIGNING_ID__"),
    (b"__THL_HONGGUO_SIGNING_MATERIAL_BASE64__", b"__THL_HONGGUO_SIGNING_MATERIAL__"),
)


def normalize_placeholders(raw):
    for original, canonical in PLACEHOLDERS:
        if raw.count(original) != 1 or canonical in raw:
            raise ValueError("unexpected signing placeholder layout")
        raw = raw.replace(original, canonical)
    return raw


def stage(source, root):
    revision, version, size = verify_archive(source)
    if revision != EXPECTED_REVISION or version != EXPECTED_VERSION:
        raise ValueError("unexpected authorized archive version or revision")
    raw = read_bounded(source / "hongguo.js", SCRIPT_LIMIT)
    if len(raw) != size or hashlib.sha256(raw).hexdigest() != EXPECTED_ORIGINAL_SHA256:
        raise ValueError("unexpected authorized original digest")
    if not re.search(rb'\bversion\s*:\s*["\']1\.1\.0-dev\.24["\']', raw[:2048]):
        raise ValueError("unexpected original JS meta version")
    staged = normalize_placeholders(raw)
    if hashlib.sha256(staged).hexdigest() != EXPECTED_STAGED_SHA256:
        raise ValueError("unexpected normalized digest")
    # Do not mutate or replace the tracked fallback. The generated files
    # are ignored and used only in the private build workspace.
    core = root / "native" / "core"
    js_path = core / "source_modules" / "hongguo_private_preset_staged.js"
    go_path = core / "hongguo_private_preset_staged.go"
    if not (core / "pure_core_sources.go").is_file() or not js_path.parent.is_dir():
        raise ValueError("unexpected D-TV checkout")
    if js_path.exists() or js_path.is_symlink() or go_path.exists() or go_path.is_symlink():
        raise ValueError("private staged files already exist; use a clean checkout")
    glue = (
        "// Generated for a private candidate build only. Do not commit.\n"
        "package core\n\n"
        'import _ "embed"\n\n'
        "//go:embed source_modules/hongguo_private_preset_staged.js\n"
        "var privateHongguoEmbeddedScript string\n\n"
        "func init() {\n"
        "\thongguoPrivatePreset = hongguoPrivatePresetData{\n"
        f'\t\tVersion: "{EXPECTED_VERSION}",\n'
        f'\t\tSHA256: "{EXPECTED_STAGED_SHA256}",\n'
        "\t\tScript: privateHongguoEmbeddedScript,\n"
        "\t}\n"
        "}\n"
    )
    try:
        js_path.write_bytes(staged)
        go_path.write_bytes(glue.encode("utf-8"))
    except Exception:
        js_path.unlink(missing_ok=True)
        go_path.unlink(missing_ok=True)
        raise
    print(f"Private Hongguo preset: {version}, revision {revision}; signed archive and staged digest verified")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--root", type=Path, default=Path.cwd())
    args = parser.parse_args()
    try:
        stage(args.source, args.root)
    except Exception:
        # No raw exception, URL, archive contents, or signing material in logs.
        raise SystemExit("Private Hongguo preset staging failed; stop build") from None


if __name__ == "__main__":
    main()
