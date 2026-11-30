#!/usr/bin/env python3
"""Build and verify a private D-TV package in a disposable local worktree.

Requires explicit authorization. This tool never pushes commits, publishes,
uploads artifacts, requests provider credentials, or contacts provider APIs.
Flutter assets can be extracted: do not distribute private signing material.
"""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import zipfile

DIGEST = "b6d0f5fa3fc20a6dd0df66fb3ff86b870a0bfff0ff64378533701db7193dc2cd"
ROOT = Path(__file__).resolve().parents[1]
ASSET = "flutter_assets/assets/hongguo/hongguo.js"
LIMIT = 512 * 1024
SPECS = {
    "windows": ("windows", "build_windows.py", "*.zip", []),
    "apk": ("android", "build_android.py", "*.apk", ["--universal"]),
    "macos": ("macos", "build_macos.py", "*.dmg", []),
    "ipa": ("ios", "build_ios.py", "*.ipa", []),
}


def verify_bytes(data, expected=DIGEST):
    if not data or len(data) > LIMIT or hashlib.sha256(data).hexdigest() != expected:
        raise ValueError("指定紅果模組 SHA-256 不符或檔案大小無效")


def verify_archive(artifact, expected=DIGEST):
    with zipfile.ZipFile(artifact) as archive:
        hits = [i for i in archive.infolist()
                if i.filename.endswith("/" + ASSET) or i.filename == ASSET]
        if len(hits) != 1 or hits[0].file_size > LIMIT:
            raise ValueError("安裝檔未包含唯一有效的紅果 JS 資源")
        verify_bytes(archive.read(hits[0]), expected)


def verify_macos(artifact, expected=DIGEST):
    with tempfile.TemporaryDirectory(prefix="dtv-verify-dmg-") as mount:
        subprocess.run(["hdiutil", "attach", str(artifact), "-readonly", "-nobrowse",
                        "-mountpoint", mount], check=True, stdout=subprocess.DEVNULL)
        try:
            asset = Path(mount) / "D TV.app/Contents/Frameworks/App.framework/Resources" / ASSET
            if not asset.is_file() or asset.stat().st_size > LIMIT:
                raise ValueError("DMG 未包含指定紅果 JS 資源")
            verify_bytes(asset.read_bytes(), expected)
        finally:
            subprocess.run(["hdiutil", "detach", mount], check=True,
                           stdout=subprocess.DEVNULL)


def verify_package(artifact, expected=DIGEST):
    if artifact.suffix.lower() == ".dmg":
        verify_macos(artifact, expected)
    else:
        verify_archive(artifact, expected)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--module", required=True, type=Path)
    parser.add_argument("--private-authorized", required=True, action="store_true",
                        help="確認已取得使用及私人封裝授權；產物不公開散布。")
    parser.add_argument("--output", required=True, type=Path,
                        help="本機私人產物目錄，必須位於專案之外。")
    parser.add_argument("platform", choices=SPECS)
    parser.add_argument("--standard-only", action="store_true",
                        help="僅建置一般片源版本；預設保留全部片源。")
    parser.add_argument("--export-options", type=Path,
                        help="iOS 專用：已授權的 Xcode 匯出設定。")
    args = parser.parse_args()
    if os.environ.get("CI") or os.environ.get("GITHUB_ACTIONS"):
        parser.error("此工具只允許本機私人建置，不可於 CI 使用。")
    if args.export_options and args.platform != "ipa":
        parser.error("--export-options 僅供 iOS 使用。")
    data = args.module.read_bytes()
    try:
        verify_bytes(data)
    except ValueError as error:
        parser.error(str(error))
    output = args.output.expanduser().resolve()
    if output == ROOT or ROOT in output.parents:
        parser.error("私人產物目錄不可位於 Git 專案內。")
    output.mkdir(parents=True, exist_ok=True)
    platform, script, pattern, extra = SPECS[args.platform]
    command = [sys.executable, "scripts/" + script, *extra]
    if not args.standard_only:
        command.append("--all-sources")
    if args.export_options:
        command += ["--export-options", str(args.export_options.resolve())]
    # Build only committed files in a separate tree. No stale private assets
    # remain in the original repository's build/ or dist/ directories.
    with tempfile.TemporaryDirectory(prefix="dtv-private-build-") as temp:
        work = Path(temp) / "source"
        subprocess.run(["git", "worktree", "add", "--detach", str(work), "HEAD"],
                       cwd=ROOT, check=True)
        try:
            target = work / "assets" / "hongguo" / "hongguo.js"
            target.parent.mkdir(parents=True, exist_ok=True)
            with target.open("xb") as out:
                out.write(data)
            subprocess.run(command, cwd=work, check=True)
            artifacts = sorted((work / "dist" / platform).glob(pattern))
            if len(artifacts) != 1:
                raise ValueError("未取得唯一私人安裝檔")
            artifact = artifacts[0]
            verify_package(artifact)
            destination = output / (artifact.stem + "-PRIVATE" + artifact.suffix)
            # Never overwrite an existing package; copy only after verification.
            with artifact.open("rb") as source, destination.open("xb") as dest:
                shutil.copyfileobj(source, dest)
            print("私人安裝檔 SHA-256 資源驗證通過：", destination)
        finally:
            subprocess.run(["git", "worktree", "remove", "--force", str(work)],
                           cwd=ROOT, check=True)


if __name__ == "__main__":
    main()
