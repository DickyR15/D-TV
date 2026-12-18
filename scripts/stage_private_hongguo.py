"""Verify the exact authorized module; never log or commit module contents.

The same private checkout may also carry the 4K影視 signing material at
hongguo/fourkvm-signing.json ({"material": "<base64>"}). When present it is
staged into native/core/fourkvm_signing_staged.go for this build only, so
release builds get fourkvm playback signing without a workflow change or a
separate CI secret. The value is never printed. When the file is absent
(the pinned private ref predates it) fourkvm signing stays fail-closed and
the build continues; the log line below is the discriminator.

Likewise hongguo/tmdb-api-key.json ({"material": "<base64>"}, the base64 of
the TMDB v3 API key or API read access token) is staged into
native/core/tmdb_cast_staged.go for this build only. When absent the
detail page omits the TMDB cast row and everything else works
(fail closed); the value is never printed.
"""
import argparse
import base64
import hashlib
import json
import os
import stat
from pathlib import Path
import shutil

EXPECTED = {
    "main.js": ("0feea9eddcda0d1b662daa3d38e29d70db88f78d7d1b2771dbd07b8afae0e4df", 157813),
    "manifest.json": ("b77146a314157ad9a2f7238b42151eec165ca34c439df27078d908bccd01c5da", 1211),
}


def stage_fourkvm_signing(root, source):
    """Stage fourkvm signing material from the private checkout, if present.

    Returns True when staged. A present-but-invalid file fails the build
    (fail closed, never silently ship a broken signer); an absent file
    leaves the committed empty default and reports False.
    """
    path = source / "fourkvm-signing.json"
    if path.is_symlink():
        raise SystemExit("fourkvm-signing.json: symlink not allowed")
    if not path.is_file():
        print("fourkvm signing material not in private checkout; "
              "fourkvm playback signing stays fail-closed")
        return False
    if path.stat().st_size > 4096:
        raise SystemExit("fourkvm-signing.json: unexpected size")
    try:
        config = json.loads(path.read_bytes())
        material = str(config["material"]).strip()
        raw = base64.b64decode(material, validate=True)
    except Exception:
        raise SystemExit("fourkvm-signing.json: invalid format")
    if not (8 <= len(raw) <= 128) or any(
        b < 0x21 or b > 0x7E or b in (0x22, 0x5C) for b in raw
    ) or base64.b64encode(raw).decode() != material:
        raise SystemExit("fourkvm-signing.json: unsupported material shape")
    target = root / "native" / "core" / "fourkvm_signing_staged.go"
    target.write_text(
        "package core\n\n"
        "// Staged at build time from the private checkout by\n"
        "// scripts/stage_private_hongguo.py. Never commit a real value here.\n"
        f'var fourkvmStagedSigningMaterial = "{material}"\n',
        encoding="utf-8",
    )
    print("fourkvm signing material staged for this build")
    return True


def stage_tmdb_api_key(root, source):
    """Stage the TMDB API credential from the private checkout, if present.

    Returns True when staged. A present-but-invalid file fails the build
    (fail closed, never silently ship a broken credential); an absent
    file leaves the committed empty default and reports False, so the
    detail page simply omits the TMDB cast row.
    """
    path = source / "tmdb-api-key.json"
    if path.is_symlink():
        raise SystemExit("tmdb-api-key.json: symlink not allowed")
    if not path.is_file():
        print("TMDB API key not in private checkout; "
              "TMDB cast row stays fail-closed")
        return False
    if path.stat().st_size > 4096:
        raise SystemExit("tmdb-api-key.json: unexpected size")
    try:
        config = json.loads(path.read_bytes())
        material = str(config["material"]).strip()
        raw = base64.b64decode(material, validate=True)
    except Exception:
        raise SystemExit("tmdb-api-key.json: invalid format")
    if not (16 <= len(raw) <= 1024) or any(
        b < 0x21 or b > 0x7E or b in (0x22, 0x5C) for b in raw
    ) or base64.b64encode(raw).decode() != material:
        raise SystemExit("tmdb-api-key.json: unsupported material shape")
    target = root / "native" / "core" / "tmdb_cast_staged.go"
    target.write_text(
        "package core\n\n"
        "// Staged at build time from the private checkout by\n"
        "// scripts/stage_private_hongguo.py. Never commit a real value here.\n"
        f'var tmdbStagedAPIKeyMaterial = "{material}"\n',
        encoding="utf-8",
    )
    print("TMDB API key staged for this build")
    return True


def stage_hongguo_module(source, destination):
    """Stage the pinned Hongguo module when the checkout carries it.

    The private repo main branch carries hongguo.js/release.json (the
    preset source) plus fourkvm-signing.json, not the manifest-API
    main.js/manifest.json pair this script pins. When both pinned files
    are absent the Hongguo staging is skipped (the bundled preset in the
    public repo is authoritative) so fourkvm signing can still stage;
    a partial or mismatched pair still fails closed.
    """
    present = [(source / name).exists() or (source / name).is_symlink()
               for name in EXPECTED]
    if not any(present):
        print("Pinned Hongguo module not in private checkout; "
              "skipping Hongguo staging, bundled preset stays authoritative")
        return False
    verified = {}
    for name, (digest, size) in EXPECTED.items():
        path = source / name
        if path.is_symlink() or not path.is_file() or path.stat().st_size != size:
            raise SystemExit(f"{name}: missing or unexpected size")
        payload = path.read_bytes()
        if hashlib.sha256(payload).hexdigest() != digest:
            raise SystemExit(f"{name}: SHA-256 mismatch")
        verified[name] = payload
        print(f"{name}: SHA-256 verified ({size} bytes)")
    manifest = json.loads(verified["manifest.json"])
    if manifest.get("id") != "hongguo" or manifest.get("version") != "1.0.9" or manifest.get("api") != 1:
        raise SystemExit("Unexpected module identity, version or API")
    destination.mkdir(parents=True, exist_ok=True)
    for name, payload in verified.items():
        (destination / name).write_bytes(payload)
    print("Authorized module staged for this build")
    return True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verify-only", action="store_true")
    args = parser.parse_args()
    root = Path(__file__).resolve().parent.parent
    checkout = root / ".private-hongguo-checkout"
    source = checkout / "hongguo"
    destination = root / "assets" / "hongguo"
    try:
        if not args.verify_only:
            stage_hongguo_module(source, destination)
            stage_fourkvm_signing(root, source)
            stage_tmdb_api_key(root, source)
        else:
            # Verify-only still fails closed on a partial/mismatched pair,
            # but a checkout without the pinned pair only proves deploy-key
            # access; nothing is staged either way.
            present = [(source / name).exists() or (source / name).is_symlink()
                       for name in EXPECTED]
            if any(present):
                stage_hongguo_module(source, destination)
                for name in EXPECTED:
                    (destination / name).unlink(missing_ok=True)
            print("Deploy-key verification passed; no module staged or artifact uploaded")
    finally:
        if checkout.exists():
            # Windows git checkouts carry read-only pack files; clear the
            # bit and retry instead of failing the staging step.
            def _on_rm_error(func, path, _exc):
                os.chmod(path, stat.S_IWRITE)
                func(path)
            shutil.rmtree(checkout, onexc=_on_rm_error)


if __name__ == "__main__":
    main()
