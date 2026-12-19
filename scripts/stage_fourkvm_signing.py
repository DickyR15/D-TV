"""Stage the 4K影視 module signing material into the build workspace.

Reads the base64-encoded material from the FOURKVM_SIGN_SECRET_B64
environment variable (a CI secret) and writes it into
native/core/fourkvm_signing_staged.go for this build only. The value is
never printed. Without the variable the committed empty default stays and
fourkvm playback signing fails closed.
"""
import base64
import os
import sys
from pathlib import Path


def main() -> int:
    material = os.environ.get("FOURKVM_SIGN_SECRET_B64", "").strip()
    if not material:
        print("FOURKVM_SIGN_SECRET_B64 not set; fourkvm signing stays fail-closed")
        return 0
    try:
        raw = base64.b64decode(material, validate=True)
    except Exception:
        print("FOURKVM_SIGN_SECRET_B64 is not valid base64", file=sys.stderr)
        return 1
    if not (8 <= len(raw) <= 128) or any(
        b < 0x21 or b > 0x7E or b in (0x22, 0x5C) for b in raw
    ):
        print("FOURKVM_SIGN_SECRET_B64 has an unsupported shape", file=sys.stderr)
        return 1
    if base64.b64encode(raw).decode() != material:
        print("FOURKVM_SIGN_SECRET_B64 is not canonical base64", file=sys.stderr)
        return 1
    root = Path(__file__).resolve().parent.parent
    target = root / "native" / "core" / "fourkvm_signing_staged.go"
    target.write_text(
        "package core\n\n"
        "// Staged at build time by scripts/stage_fourkvm_signing.py.\n"
        "// Never commit a real value here.\n"
        f'var fourkvmStagedSigningMaterial = "{material}"\n',
        encoding="utf-8",
    )
    print("fourkvm signing material staged for this build")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
