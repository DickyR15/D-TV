"""Verify the exact authorized module; never log or commit module contents.

The same private checkout may also carry the 4K影視 signing material at
hongguo/fourkvm-signing.json ({"material": "<base64>"}). When present it is
staged into native/core/fourkvm_signing_staged.go for this build only, so
release builds get fourkvm playback signing without a workflow change or a
separate CI secret. The value is never printed. When the file is absent
(the pinned private ref predates it) fourkvm signing stays fail-closed and
the build continues; the log line below is the discriminator.
"""
import argparse
import base64
import hashlib
import json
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


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verify-only", action="store_true")
    args = parser.parse_args()
    root = Path(__file__).resolve().parent.parent
    checkout = root / ".private-hongguo-checkout"
    source = checkout / "hongguo"
    destination = root / "assets" / "hongguo"
    verified = {}
    try:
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
        if not args.verify_only:
            destination.mkdir(parents=True, exist_ok=True)
            for name, payload in verified.items():
                (destination / name).write_bytes(payload)
            print("Authorized module staged for this build")
            stage_fourkvm_signing(root, source)
        else:
            print("Deploy-key verification passed; no module staged or artifact uploaded")
    finally:
        if checkout.exists():
            shutil.rmtree(checkout)


if __name__ == "__main__":
    main()
