"""Verify a private source archive without staging or executing its JS."""
import base64
import hashlib
import json
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

PUBLIC_KEY = bytes.fromhex(
    "ec0e339af992857899cd5636185cdfcfc00356f1ab2506217d84e10a33b2e894"
)
SCRIPT_LIMIT = 512 * 1024
PACKAGE_LIMIT = 2 * 1024 * 1024


def read_bounded(path, limit):
    if path.is_symlink() or not path.is_file():
        raise ValueError("missing or invalid archive file")
    with path.open("rb") as stream:
        body = stream.read(limit + 1)
    if not body or len(body) > limit:
        raise ValueError("invalid archive size")
    return body


def no_duplicate_keys(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON field")
        result[key] = value
    return result


def verify_archive(source):
    raw = read_bounded(source / "hongguo.js", SCRIPT_LIMIT)
    package = json.loads(read_bounded(source / "release.json", PACKAGE_LIMIT),
                         object_pairs_hook=no_duplicate_keys)
    if not isinstance(package, dict) or set(package) != {"release", "signature", "script"}:
        raise ValueError("invalid archive envelope")
    if not all(isinstance(value, str) for value in package.values()):
        raise ValueError("invalid archive field")
    manifest_bytes = package["release"].encode("utf-8")
    if not 0 < len(manifest_bytes) <= 4096:
        raise ValueError("invalid manifest size")
    signature = base64.b64decode(package["signature"], validate=True)
    if len(signature) != 64:
        raise ValueError("invalid signature size")
    # RFC 8410 DER SubjectPublicKeyInfo prefix for an Ed25519 public key.
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        (root / "key.der").write_bytes(bytes.fromhex("302a300506032b6570032100") + PUBLIC_KEY)
        (root / "manifest").write_bytes(manifest_bytes)
        (root / "signature").write_bytes(signature)
        subprocess.run(
            ["openssl", "pkeyutl", "-verify", "-pubin", "-keyform", "DER",
             "-inkey", str(root / "key.der"), "-rawin", "-in", str(root / "manifest"),
             "-sigfile", str(root / "signature")],
            check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            timeout=10,
        )
    manifest = json.loads(manifest_bytes, object_pairs_hook=no_duplicate_keys)
    if not isinstance(manifest, dict) or set(manifest) != {
        "schema", "kind", "id", "revision", "version", "sha256"
    }:
        raise ValueError("invalid manifest fields")
    if (type(manifest["schema"]) is not int or manifest["schema"] != 1
            or manifest["kind"] != "private-source-cache" or manifest["id"] != "hongguo"
            or type(manifest["revision"]) is not int
            or not 24 <= manifest["revision"] <= 999999999
            or not isinstance(manifest["version"], str)
            or not re.fullmatch(r"[0-9A-Za-z.+-]{1,64}", manifest["version"])):
        raise ValueError("invalid manifest identity or version")
    if (package["script"].encode("utf-8") != raw or b"\x00" in raw
            or hashlib.sha256(raw).hexdigest() != manifest["sha256"]):
        raise ValueError("archive/script SHA-256 mismatch")
    return manifest["revision"], manifest["version"], len(raw)


def main():
    checkout = Path(__file__).resolve().parent.parent / ".private-hongguo-checkout"
    try:
        revision, version, size = verify_archive(checkout / "hongguo")
        print(f"Read-only archive verified: revision={revision}, version={version}, bytes={size}")
        print("Ed25519 and SHA-256 verified; no staging, execution or artifact upload")
    except (ValueError, OSError, subprocess.SubprocessError):
        raise SystemExit("Private archive verification failed; no source was staged") from None
    finally:
        if checkout.is_dir() and not checkout.is_symlink():
            shutil.rmtree(checkout)


if __name__ == "__main__":
    main()
