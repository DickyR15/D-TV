#!/usr/bin/env python3
"""Publish a signed data-only Hongguo public module, never an app release."""
import base64
import hashlib
import json
import os
from pathlib import Path
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

root = Path(__file__).resolve().parents[1] / "config"
script = (root / "hongguo-public-module.js").read_bytes()
version = int((root / "hongguo-public-module.version").read_text().strip())
target = root / "hongguo-public-module.release.json"
if not script or len(script) > 128 * 1024 or version < 3:
    raise SystemExit("Invalid Hongguo public module version or size")
digest = hashlib.sha256(script).hexdigest()
if target.exists():
    previous = json.loads(json.loads(target.read_text(encoding="utf-8"))["manifest"])
    if version < previous["version"] or (version == previous["version"] and digest != previous["sha256"]):
        raise SystemExit("Increase module version before publishing changed code")
manifest = json.dumps({"schema": 1, "source": "hongguo", "version": version, "sha256": digest}, separators=(",", ":"))
seed = base64.b64decode(os.environ["DTV_PROVIDER_COMPAT_SIGNING_PRIVATE_KEY"], validate=True)
if len(seed) != 32:
    raise SystemExit("Invalid signing seed")
key = Ed25519PrivateKey.from_private_bytes(seed)
package = {"manifest": manifest, "signature": base64.b64encode(key.sign(manifest.encode())).decode(),
           "script": script.decode("utf-8")}
payload = json.dumps(package, ensure_ascii=False, separators=(",", ":")).encode("utf-8") + b"\n"
if len(payload) > 256 * 1024:
    raise SystemExit("Signed module package exceeds client limit")
target.write_bytes(payload)
print(f"Signed Hongguo public data module v{version}")
