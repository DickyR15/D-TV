"""Resolve and stage a signed private Hongguo archive without manual version pins.

The trust anchor is a reviewed historical private commit, not a moving version
configuration. Never upload the original JS, release envelope, or generated Go.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

from verify_private_source_archive import (
    verify_archive, read_bounded, no_duplicate_keys, SCRIPT_LIMIT, PACKAGE_LIMIT,
)

# Initial verified dev.24 snapshot. Future versions do not require editing this.
BASELINE_COMMIT = "8dfdb7deb8e5053f2f71e1a2e16223dbcb935e6a"
MIN_REVISION = 25
MIN_VERSION = "1.1.0-dev.24"
BASELINE_DIGEST = "6f3b4c5605fb2c31143e895baa4a6698067917c5229f802dcc924fbea8c5cf3a"
PLACEHOLDERS = (
    (b"__THL_HONGGUO_SIGNING_ID_BASE64__", b"__THL_HONGGUO_SIGNING_ID__"),
    (b"__THL_HONGGUO_SIGNING_MATERIAL_BASE64__", b"__THL_HONGGUO_SIGNING_MATERIAL__"),
)
FILES = {"hongguo.js": SCRIPT_LIMIT, "release.json": PACKAGE_LIMIT}
SHA40 = re.compile(r"[0-9a-f]{40}")
SHA64 = re.compile(r"[0-9a-f]{64}")
VERSION = re.compile(r"(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-dev\.(0|[1-9][0-9]{0,8}))?")


def version_key(version):
    match = VERSION.fullmatch(version)
    if not match:
        raise ValueError("unsupported source version")
    major, minor, patch, dev = match.groups()
    return int(major), int(minor), int(patch), dev is None, int(dev or 0)


def normalize_placeholders(raw):
    # Both known layouts are allowed, but never mixed, missing or duplicated.
    layouts = [
        all(raw.count(pair[i]) == 1 and pair[1-i] not in raw for pair in PLACEHOLDERS)
        for i in (0, 1)
    ]
    if sum(layouts) != 1:
        raise ValueError("unexpected signing placeholder layout")
    if layouts[0]:
        for original, canonical in PLACEHOLDERS:
            raw = raw.replace(original, canonical)
    return raw


def git(checkout, *args):
    return subprocess.check_output(
        ["git", "-C", str(checkout), *args], stderr=subprocess.DEVNULL, timeout=30,
    )


def head_commit(checkout):
    head = git(checkout, "rev-parse", "HEAD").decode().strip()
    if not SHA40.fullmatch(head):
        raise ValueError("invalid private checkout")
    return head


def archive_blobs(checkout, commit):
    if not SHA40.fullmatch(commit):
        raise ValueError("invalid private commit")
    result = {}
    for name in FILES:
        path = "hongguo/" + name
        line = git(checkout, "ls-tree", commit, "--", path).decode().strip()
        meta, sep, actual = line.partition("\t")
        parts = meta.split()
        if not sep or actual != path or len(parts) != 3 or parts[0] != "100644" or parts[1] != "blob" or not SHA40.fullmatch(parts[2]):
            raise ValueError("archive file is missing or not a regular blob")
        result[name] = parts[2]
    return result


def extract_archive(checkout, blobs, destination):
    for name, limit in FILES.items():
        blob = blobs[name]
        size = int(git(checkout, "cat-file", "-s", blob))
        if not 0 < size <= limit:
            raise ValueError("invalid archive blob size")
        payload = git(checkout, "cat-file", "blob", blob)
        if len(payload) != size:
            raise ValueError("incomplete Git blob")
        (destination / name).write_bytes(payload)


def inspect_archive(source):
    revision, version, size = verify_archive(source)
    raw = read_bounded(source / "hongguo.js", SCRIPT_LIMIT)
    if len(raw) != size:
        raise ValueError("archive length mismatch")
    return {"revision": revision, "version": version, "sha256": hashlib.sha256(raw).hexdigest()}, raw


def make_lock(commit, metadata, raw):
    if not SHA40.fullmatch(commit):
        raise ValueError("invalid commit")
    version_key(metadata["version"])
    # Match the signed version to the script's own metadata, not a filename.
    version = metadata["version"].encode("ascii")
    if not re.search(rb"\bversion\s*:\s*(['\"])" + re.escape(version) + rb"\1", raw[:2048]):
        raise ValueError("original JS meta version mismatch")
    staged = normalize_placeholders(raw)
    return {"schema": 1, "commit": commit, **metadata,
            "staged_sha256": hashlib.sha256(staged).hexdigest()}, staged


def validate_lock(lock):
    if (not isinstance(lock, dict)
            or set(lock) != {"schema", "commit", "revision", "version", "sha256", "staged_sha256"}
            or type(lock["schema"]) is not int or lock["schema"] != 1
            or type(lock["revision"]) is not int or not MIN_REVISION <= lock["revision"] <= 999999999
            or not isinstance(lock["version"], str)
            or version_key(lock["version"]) < version_key(MIN_VERSION)
            or not isinstance(lock["commit"], str) or not SHA40.fullmatch(lock["commit"])
            or any(not isinstance(lock[k], str) or not SHA64.fullmatch(lock[k]) for k in ("sha256", "staged_sha256"))):
        raise ValueError("invalid private source lock")
    return lock


def require_forward(previous, current):
    if (current["revision"] < previous["revision"]
            or version_key(current["version"]) < version_key(previous["version"])
            or (current["revision"] == previous["revision"] and current != previous)):
        raise ValueError("signed archive rollback or revision conflict")


def resolve(checkout):
    """Verify head and all valid signed snapshots since the immutable anchor.

    Separate uploads of the two files may leave an invalid intermediate
    commit; skip it, but never skip an invalid current head. Rejected historical
    snapshots do not advance the last accepted monotonic revision. A corrected
    upload must still advance from that high-water mark.
    """
    head = head_commit(checkout)
    history = git(checkout, "rev-list", "--first-parent", "--max-count=10001", head).decode().splitlines()
    if BASELINE_COMMIT not in history:
        raise ValueError("private history does not contain verified anchor")
    history = list(reversed(history[:history.index(BASELINE_COMMIT)+1]))
    previous = None
    last_blobs = None
    for commit in history:
        try:
            blobs = archive_blobs(checkout, commit)
            if blobs == last_blobs:
                continue
            with tempfile.TemporaryDirectory() as tmp:
                directory = Path(tmp)
                extract_archive(checkout, blobs, directory)
                metadata, raw = inspect_archive(directory)
        except (ValueError, OSError, subprocess.SubprocessError):
            if commit in (BASELINE_COMMIT, head):
                raise
            # An incomplete upload is not an accepted signed version.
            continue
        if commit == BASELINE_COMMIT:
            if metadata != {"revision": MIN_REVISION, "version": MIN_VERSION, "sha256": BASELINE_DIGEST}:
                raise ValueError("verified anchor changed")
        else:
            try:
                require_forward(previous, metadata)
            except ValueError:
                if commit == head:
                    raise
                # Never accept a rollback or a conflicting revision, but allow
                # a later corrected snapshot to advance the accepted history.
                continue
        previous, last_blobs = metadata, blobs
    # Re-read the head regardless of earlier history: stale/partial latest is fatal.
    with tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp)
        extract_archive(checkout, archive_blobs(checkout, head), directory)
        metadata, raw = inspect_archive(directory)
    require_forward(previous, metadata)
    lock, _ = make_lock(head, metadata, raw)
    return validate_lock(lock)


def stage(checkout, root, lock):
    lock = validate_lock(lock)
    if head_commit(checkout) != lock["commit"]:
        raise ValueError("checkout does not match resolved commit")
    with tempfile.TemporaryDirectory() as tmp:
        source = Path(tmp)
        extract_archive(checkout, archive_blobs(checkout, lock["commit"]), source)
        metadata, raw = inspect_archive(source)
    actual, staged = make_lock(lock["commit"], metadata, raw)
    if actual != lock:
        raise ValueError("archive does not match resolved lock")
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
        "// Generated for a authorized build only. Do not commit.\n"
        "package core\n\n"
        'import _ "embed"\n\n'
        "//go:embed source_modules/hongguo_private_preset_staged.js\n"
        "var privateHongguoEmbeddedScript string\n\n"
        "func init() {\n"
        "\thongguoPrivatePreset = hongguoPrivatePresetData{\n"
        f"\t\tVersion: {json.dumps(lock['version'])},\n"
        f"\t\tSHA256: {json.dumps(lock['staged_sha256'])},\n"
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
    print(f"Private Hongguo preset: {lock['version']}, revision {lock['revision']}; signed archive and staged digest verified")



def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("mode", choices=("resolve", "stage"))
    parser.add_argument("--checkout", type=Path, required=True)
    parser.add_argument("--root", type=Path, default=Path.cwd())
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    try:
        if args.mode == "resolve":
            lock = resolve(args.checkout)
            value = json.dumps(lock, separators=(",", ":"), sort_keys=True)
            if args.output:
                args.output.write_text(value + "\n", encoding="utf-8")
            if os.environ.get("GITHUB_OUTPUT"):
                with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
                    output.write(f"commit={lock['commit']}\nlock={value}\n")
            print(f"Verified signed private source: {lock['version']}, revision {lock['revision']}")
        else:
            stage(args.checkout, args.root, json.loads(os.environ["DTV_HONGGUO_LOCK"], object_pairs_hook=no_duplicate_keys))
    except Exception:
        raise SystemExit("Private Hongguo verification/staging failed; stop build") from None


if __name__ == "__main__":
    main()
