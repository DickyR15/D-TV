#!/usr/bin/env python3
"""Stage an explicitly authorized module for a local-only Flutter build."""
import argparse
import hashlib
from pathlib import Path
import subprocess

DIGEST = "d2c739348d5b92830aa3986c2e71346863b3595d671012211a9620a97d72bd08"
ROOT = Path(__file__).resolve().parents[1]
TARGET = ROOT / "assets" / "hongguo" / "hongguo.js"

def main():
    parser = argparse.ArgumentParser(
        description="Private build only. Bundled assets are extractable. Do not distribute non-public signing material.")
    parser.add_argument("--module", required=True, type=Path)
    parser.add_argument("--private-authorized", action="store_true", required=True,
                        help="Confirm authorization to use the supplied module and private-only output.")
    parser.add_argument("platform", choices=["windows", "macos", "apk", "ipa"])
    parser.add_argument("flutter_args", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    data = args.module.read_bytes()
    if len(data) > 512 * 1024 or hashlib.sha256(data).hexdigest() != DIGEST:
        parser.error("Module SHA-256 does not match the configured original.")
    if TARGET.exists() or TARGET.is_symlink():
        parser.error("Bundled asset already exists; refusing to overwrite it.")
    TARGET.parent.mkdir(parents=True, exist_ok=True)
    with TARGET.open("xb") as out:
        out.write(data)
    try:
        subprocess.run(["flutter", "build", args.platform, *args.flutter_args],
                       cwd=ROOT, check=True, shell=False)
    finally:
        TARGET.unlink(missing_ok=True)

if __name__ == "__main__":
    main()
