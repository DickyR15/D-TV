"""Require an equivalent full candidate with the identical private lock before publish."""
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

from plan_release_ci import api, same_source, PLATFORM_JOBS, WORKFLOW_PATH
from stage_hongguo_private_preset import validate_lock
from verify_private_source_archive import no_duplicate_keys

ARTIFACT_NAME = "DTV-Hongguo-Build-Lock"


def candidate_verified(lock, sha, app_version):
    lock = validate_lock(lock)
    if not re.fullmatch(r"\d+\.\d+\.\d+", app_version):
        raise ValueError("invalid application version")
    branch = f"release/v{app_version}-candidate"
    runs = api("actions/runs", {"branch": branch, "status": "success", "per_page": 100}).get("workflow_runs", [])
    for run in runs:
        if (run.get("head_branch") != branch or run.get("path") != WORKFLOW_PATH
                or run.get("event") not in ("push", "workflow_dispatch")
                or run.get("conclusion") != "success" or not same_source(run.get("head_sha", ""), sha)):
            continue
        jobs = api(f"actions/runs/{int(run['id'])}/jobs", {"filter": "latest", "per_page": 100}).get("jobs", [])
        if not PLATFORM_JOBS <= {j["name"] for j in jobs if j.get("conclusion") == "success"}:
            continue
        artifacts = api(f"actions/runs/{int(run['id'])}/artifacts", {"name": ARTIFACT_NAME}).get("artifacts", [])
        valid = [a for a in artifacts if a.get("name") == ARTIFACT_NAME and a.get("expired") is False
                 and 0 < a.get("size_in_bytes", 0) <= 16384]
        if len(valid) != 1:
            continue
        with tempfile.TemporaryDirectory() as temp:
            proc = subprocess.run(["gh", "run", "download", str(int(run["id"])), "--repo", os.environ["GITHUB_REPOSITORY"],
                                   "--name", ARTIFACT_NAME, "--dir", temp], capture_output=True, timeout=60)
            if proc.returncode != 0:
                continue
            path = Path(temp) / "hongguo-lock.json"
            try:
                if path.is_symlink() or not path.is_file() or path.stat().st_size > 4096:
                    continue
                actual = validate_lock(json.loads(path.read_bytes(), object_pairs_hook=no_duplicate_keys))
            except (ValueError, OSError):
                continue
            if actual == lock:
                print(f"Identical private archive verified in full candidate run #{int(run['run_number'])}")
                return True
    return False


def main():
    try:
        version = re.search(r"(?m)^version:\s*(\d+\.\d+\.\d+)(?:\+\d+)?\s*$",
                            Path("pubspec.yaml").read_text(encoding="utf-8")).group(1)
        lock = json.loads(os.environ["DTV_HONGGUO_LOCK"], object_pairs_hook=no_duplicate_keys)
        if not candidate_verified(lock, os.environ["GITHUB_SHA"], version):
            raise ValueError("candidate lock not verified")
    except Exception:
        raise SystemExit("No equivalent successful full candidate with the current signed Hongguo archive; rebuild and test candidate before publishing") from None


if __name__ == "__main__":
    main()
