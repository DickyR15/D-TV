#!/usr/bin/env python3
"""Plan D TV CI without treating a successful partial/skipped run as a build.

Only README.md/CHANGELOG.md are ignored for source-tree equivalence. An
unverified candidate, divergent merge, unavailable API or ambiguous history
falls back to the existing complete build. Publish intent is explicit.
"""
from __future__ import annotations

import json
import os
import re
import subprocess
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

PLATFORMS = ("windows", "android", "ios", "macos")
PLATFORM_JOBS = {
    "Shared Go and Flutter validation",
    "Windows x64 Portable ZIP",
    "Android Universal APK (3 ABIs)",
    "iOS device IPA and iPhone Duo simulator build",
    "macOS Universal DMG (arm64 + x86_64)",
}
DOC_PATHS = ("README.md", "CHANGELOG.md")
LEGACY_CANDIDATES = {
    "release/v1.0.8-candidate",
    "release/v1.0.9-candidate",
    # v1.0.10 used candidate-only Android startup flags. Do not count its
    # build as equivalent to a future official build.
    "release/v1.0.10-candidate",
}
FULL_PUSH_BRANCHES = {
    "main",
    "build/pre-missav-and-advanced-reorder",
    "feature/advanced-source-reorder-cross-platform",
}
WORKFLOW_PATH = ".github/workflows/cross-platform-build.yml"
SHA_RE = re.compile(r"[0-9a-f]{40}", re.IGNORECASE)


def candidate(branch: str) -> bool:
    return branch.startswith("release/v") and branch.endswith("-candidate")


def modern_candidate(branch: str) -> bool:
    return candidate(branch) and branch not in LEGACY_CANDIDATES


def git(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["git", *args], text=True, capture_output=True, check=False,
    )


def same_source(first: str, second: str) -> bool:
    """Compare tracked trees, including build recipes and dependency pins."""
    if not (SHA_RE.fullmatch(first) and SHA_RE.fullmatch(second)):
        return False
    result = git(
        "diff", "--quiet", "--no-ext-diff", "--no-renames",
        "--ignore-submodules=none", first, second, "--", ".",
        *(f":(top,exclude,literal){path}" for path in DOC_PATHS),
    )
    return result.returncode == 0


def first_parent_history(sha: str) -> list[str]:
    if not SHA_RE.fullmatch(sha):
        return []
    result = git("rev-list", "--first-parent", "--max-count=20", sha)
    return result.stdout.splitlines() if result.returncode == 0 else []


def merge_candidate_parent(sha: str) -> str | None:
    if not SHA_RE.fullmatch(sha):
        return None
    result = git("rev-list", "--parents", "-n", "1", sha)
    parents = result.stdout.split()
    return parents[2] if result.returncode == 0 and len(parents) == 3 else None

def merge_candidate_base(sha: str) -> str | None:
    """Return the first parent (the main base) of a two-parent merge commit."""
    if not SHA_RE.fullmatch(sha):
        return None
    result = git("rev-list", "--parents", "-n", "1", sha)
    parents = result.stdout.split()
    return parents[1] if result.returncode == 0 and len(parents) == 3 else None


def workflow_path_matches(run: dict) -> bool:
    """Accept GitHub's workflow path with or without its @ref suffix."""
    return run.get("path", "").split("@", 1)[0] == WORKFLOW_PATH


def api(path: str, params: dict | None = None) -> dict:
    base = os.environ.get("GITHUB_API_URL", "https://api.github.com").rstrip("/")
    repo = os.environ["GITHUB_REPOSITORY"]
    url = f"{base}/repos/{repo}/{path}"
    if params:
        url += "?" + urllib.parse.urlencode(params)
    request = urllib.request.Request(
        url, headers={
            "Accept": "application/vnd.github+json",
            "Authorization": "Bearer " + os.environ["GH_TOKEN"],
        },
    )
    with urllib.request.urlopen(request, timeout=5) as response:
        return json.load(response)


def verified_candidate(
    head_sha: str, result_sha: str, expected_branch: str | None = None,
) -> bool:
    """Require a successful push build of all five jobs on an equal source tree.

    A later successful plan-only/doc-only run is not proof. Stop searching as
    soon as the candidate's first-parent history changes a build input.
    """
    if expected_branch is not None and not modern_candidate(expected_branch):
        return False
    if not same_source(head_sha, result_sha):
        return False
    try:
        for sha in first_parent_history(head_sha):
            if not same_source(sha, result_sha):
                break
            runs = api(
                "actions/runs",
                {"head_sha": sha, "event": "push", "status": "success", "per_page": 100},
            ).get("workflow_runs", [])
            for run in runs:
                branch = run.get("head_branch", "")
                if (
                    run.get("head_sha") != sha
                    or not workflow_path_matches(run)
                    or run.get("event") != "push"
                    or run.get("conclusion") != "success"
                    or not modern_candidate(branch)
                    or (expected_branch is not None and branch != expected_branch)
                ):
                    continue
                jobs = api(
                    f"actions/runs/{int(run['id'])}/jobs",
                    {"filter": "latest", "per_page": 100},
                ).get("jobs", [])
                passed = {j["name"] for j in jobs if j.get("conclusion") == "success"}
                if PLATFORM_JOBS <= passed:
                    print(f"Verified equivalent candidate run #{run['run_number']}.")
                    return True
    except urllib.error.HTTPError as exc:
        # GitHub API authorization/not-found errors must be visible in CI logs.
        print(f"Candidate proof unavailable (HTTP {exc.code}: {exc.reason}); building again.")
    except (OSError, ValueError, KeyError, TypeError, AttributeError) as exc:
        # Never skip package builds if provenance cannot be confirmed.
        print(f"Candidate proof unavailable ({type(exc).__name__}: {exc}); building again.")
    return False

def verified_merged_candidate_pr_build(
    head_sha: str, result_sha: str, expected_base_sha: str,
) -> bool:
    """Reuse a PR build only when its recorded identity matches the merged PR.

    The main merge's first parent must be the PR base SHA. The workflow run name
    records PR number, base SHA and head SHA, so another PR from the same branch
    (possibly targeting another base) cannot supply the build proof.
    """
    if not same_source(head_sha, result_sha):
        return False
    if not SHA_RE.fullmatch(expected_base_sha):
        return False
    try:
        repository = os.environ.get("GITHUB_REPOSITORY", "")
        pull_requests = api(f"commits/{result_sha}/pulls", {"per_page": 100})
        for pr in pull_requests:
            head = pr.get("head") or {}
            base = pr.get("base") or {}
            head_repo = head.get("repo") or {}
            base_repo = base.get("repo") or {}
            branch = head.get("ref", "")
            if not (
                repository
                and pr.get("merged_at")
                and pr.get("merge_commit_sha") == result_sha
                and base.get("ref") == "main"
                and base.get("sha") == expected_base_sha
                and base_repo.get("full_name") == repository
                and head.get("sha") == head_sha
                and head_repo.get("full_name") == repository
                and modern_candidate(branch)
            ):
                continue

            expected_run_title = (
                f"PR#{pr['number']}|base:{expected_base_sha}|head:{head_sha}"
            )
            runs = api(
                "actions/runs",
                {
                    "head_sha": head_sha,
                    "event": "pull_request",
                    "status": "success",
                    "per_page": 100,
                },
            ).get("workflow_runs", [])
            for run in runs:
                if (
                    run.get("head_sha") != head_sha
                    or run.get("head_branch") != branch
                    or run.get("display_title") != expected_run_title
                    or not workflow_path_matches(run)
                    or run.get("event") != "pull_request"
                    or run.get("status") != "completed"
                    or run.get("conclusion") != "success"
                ):
                    continue
                jobs = api(
                    f"actions/runs/{int(run['id'])}/jobs",
                    {"filter": "latest", "per_page": 100},
                ).get("jobs", [])
                passed = {job["name"] for job in jobs if job.get("conclusion") == "success"}
                if PLATFORM_JOBS <= passed:
                    print(
                        f"Verified merged candidate PR #{pr['number']} "
                        f"via successful PR run #{run['run_number']}."
                    )
                    return True
    except urllib.error.HTTPError as exc:
        # GitHub API authorization/not-found errors must be visible in CI logs.
        print(f"Merged PR build proof unavailable (HTTP {exc.code}: {exc.reason}); building again.")
    except (OSError, ValueError, KeyError, TypeError, AttributeError) as exc:
        # Never skip package builds if PR provenance cannot be confirmed.
        print(f"Merged PR build proof unavailable ({type(exc).__name__}: {exc}); building again.")
    return False


def make_plan(event_name: str, ref: str, sha: str, event: dict, repo: str) -> dict:
    """Return booleans for each job and a human-readable decision reason."""
    branch = ref.removeprefix("refs/heads/")
    message = (event.get("head_commit") or {}).get("message", "")
    tag_release = ref.startswith("refs/tags/v") and ref != "refs/tags/v1.0.3"
    main_release = ref == "refs/heads/main" and message.lower().startswith("[release]")
    result = dict.fromkeys(("validate", *PLATFORMS, "release"), False)

    def choose(reason: str, *, validate: bool = True,
               platforms: tuple[str, ...] = (), release: bool = False) -> dict:
        result.update(validate=validate, release=release, reason=reason)
        result.update({platform: True for platform in platforms})
        return result

    if event_name == "workflow_dispatch":
        platform = (event.get("inputs") or {}).get("platform", "all")
        if platform == "verify-hongguo":
            return choose("Read-only private deploy-key verification", validate=False)
        return choose("Explicit manual test build", platforms=(
            PLATFORMS if platform == "all" else (platform,) if platform in PLATFORMS else ()
        ))

    if event_name == "pull_request":
        pr = event.get("pull_request") or {}
        if pr.get("draft"):
            return choose("Draft PR: shared validation")
        head = pr.get("head") or {}
        base = pr.get("base") or {}
        if same_source(base.get("sha", ""), sha):
            return choose("Documentation-only PR: shared validation")
        if (
            (head.get("repo") or {}).get("full_name") == repo
            and modern_candidate(head.get("ref", ""))
            and verified_candidate(head.get("sha", ""), sha, head["ref"])
        ):
            return choose("Verified equivalent candidate PR: shared validation")
        return choose("Unverified or changed PR: complete build", platforms=PLATFORMS)

    if event_name == "push":
        if tag_release or main_release:
            return choose("Explicit official release: complete build", platforms=PLATFORMS, release=True)
        if branch == "review/goja-integration" and "[windows-test]" in message.lower():
            return choose("Explicit Windows review build", platforms=("windows",))
        if same_source(event.get("before", ""), sha):
            return choose("README/CHANGELOG-only push: no package build", validate=False)
        if ref == "refs/heads/main":
            parent = merge_candidate_parent(sha)
            base_parent = merge_candidate_base(sha)
            if parent and base_parent and (
                verified_candidate(parent, sha)
                or verified_merged_candidate_pr_build(parent, sha, base_parent)
            ):
                return choose("Verified equivalent candidate merged to main: shared validation")
            return choose("Other main change: complete build", platforms=PLATFORMS)
        if candidate(branch) or branch in FULL_PUSH_BRANCHES:
            return choose("Candidate or existing full-build branch", platforms=PLATFORMS)
        return choose("Other push: shared validation")

    return choose("Unknown event: shared validation")


def main() -> None:
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
    result = make_plan(
        os.environ["GITHUB_EVENT_NAME"], os.environ["GITHUB_REF"],
        os.environ["GITHUB_SHA"], event, os.environ["GITHUB_REPOSITORY"],
    )
    print(result["reason"])
    with Path(os.environ["GITHUB_OUTPUT"]).open("a", encoding="utf-8") as output:
        for key, value in result.items():
            if key != "reason":
                print(f"{key}={str(value).lower()}", file=output)


if __name__ == "__main__":
    main()
