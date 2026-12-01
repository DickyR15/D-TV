"""Verify the exact authorized module; never log or commit module contents."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil

EXPECTED = {
    "main.js": ("0feea9eddcda0d1b662daa3d38e29d70db88f78d7d1b2771dbd07b8afae0e4df", 157813),
    "manifest.json": ("b77146a314157ad9a2f7238b42151eec165ca34c439df27078d908bccd01c5da", 1211),
}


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
        else:
            print("Deploy-key verification passed; no module staged or artifact uploaded")
    finally:
        if checkout.exists():
            shutil.rmtree(checkout)


if __name__ == "__main__":
    main()
