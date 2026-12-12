"""Stage the official pinned Android libmpv JARs before Gradle configuration."""
import hashlib
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
PACKAGE_VERSION = "1.3.8"
RELEASE = "v1.1.7"
BASE_URL = "https://github.com/media-kit/libmpv-android-video-build/releases/download/" + RELEASE
ASSETS = {
    "default-arm64-v8a.jar": (5729978, "4363dfa5d3d415b91c1f16f6fb90c3fe59a77dfd3f9b824d2b24b492d6b09df9"),
    "default-armeabi-v7a.jar": (5499353, "8ead114fc5a43348d89dc0eb8f41823e549b15115c29f73ee26973f973620995"),
    "default-x86.jar": (5839220, "94c13cb6188b774710e5e487afff6e500c4af504df74b2494d7b12cf9be8a66a"),
    "default-x86_64.jar": (6516632, "90268cd15f0766e07fb8e427388c621161177c9eb343c544f327bd63232bb236"),
}


def verified(path, size, digest):
    if not path.is_file() or path.stat().st_size != size:
        return False
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest() == digest


def prepare_one(directory, name, size, digest, curl):
    target = directory / name
    if verified(target, size, digest):
        print(f"MPV JAR verified (existing): {name}", flush=True)
        return
    for attempt in range(1, 4):
        with tempfile.NamedTemporaryFile(dir=directory, prefix=name + ".", suffix=".part", delete=False) as stream:
            temporary = Path(stream.name)
        try:
            url = f"{BASE_URL}/{name}"
            if attempt > 1:
                # Request a fresh redirect instead of reusing a cached signed asset URL.
                url += f"?dtv_retry={time.time_ns()}"
            result = subprocess.run([
                curl, "--fail", "--location", "--silent", "--show-error",
                "--proto", "=https", "--proto-redir", "=https",
                "--connect-timeout", "20", "--max-time", "180",
                "--header", "Cache-Control: no-cache", "--output", str(temporary), url,
            ], check=False)
            if result.returncode == 0 and verified(temporary, size, digest):
                temporary.replace(target)
                print(f"MPV JAR SHA-256 verified: {name}", flush=True)
                return
            print(f"MPV JAR download or integrity check failed: {name} ({attempt}/3)", flush=True)
        finally:
            temporary.unlink(missing_ok=True)
        if attempt < 3:
            time.sleep(5 * attempt)
    raise SystemExit(f"Unable to stage verified official MPV JAR: {name}")


def main():
    lock = (ROOT / "pubspec.lock").read_text(encoding="utf-8")
    match = re.search(r'^  media_kit_libs_android_video:\s*\n(.*?)(?=^  \S|^sdks:|\Z)', lock, re.M | re.S)
    if not match or not re.search(r'^    version:\s*["\']?1\.3\.8["\']?\s*$', match.group(1), re.M):
        raise SystemExit("Android media-kit package changed; review the pinned MPV release and checksums.")
    curl = shutil.which("curl.exe") or shutil.which("curl")
    if not curl:
        raise SystemExit("Android MPV preflight requires curl.")
    directory = ROOT / "build" / "media_kit_libs_android_video" / RELEASE
    directory.mkdir(parents=True, exist_ok=True)
    for name, (size, digest) in ASSETS.items():
        prepare_one(directory, name, size, digest, curl)


if __name__ == "__main__":
    main()
