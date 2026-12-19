#!/usr/bin/env python3
"""Regression tests for release planning, equality and conservative fallback."""
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import plan_release_ci as ci

REPO = "DickyR15/D-TV"
BRANCH = "release/v1.0.11-candidate"
HEAD = "a" * 40
BASE = "b" * 40
OLD = "c" * 40


class PlanTests(unittest.TestCase):
    def plan(self, event, ref, payload):
        return ci.make_plan(event, ref, HEAD, payload, REPO)

    def check_platforms(self, result, expected):
        self.assertEqual({p for p in ci.PLATFORMS if result[p]}, set(expected))

    def test_explicit_release_overrides_docs_only(self):
        with patch.object(ci, "same_source", return_value=True):
            result = self.plan("push", "refs/heads/main", {
                "head_commit": {"message": "[release] D TV 1.0.11"},
                "before": BASE,
            })
        self.assertTrue(result["release"])
        self.assertTrue(result["validate"])
        self.check_platforms(result, ci.PLATFORMS)

    def test_version_tag_releases_but_old_tag_does_not(self):
        result = self.plan("push", "refs/tags/v1.0.11", {})
        self.assertTrue(result["release"])
        self.check_platforms(result, ci.PLATFORMS)
        self.assertFalse(self.plan("push", "refs/tags/v1.0.3", {})["release"])

    def test_incidental_marker_does_not_release(self):
        with patch.object(ci, "same_source", return_value=False), patch.object(
            ci, "merge_candidate_parent", return_value=None,
        ):
            result = self.plan("push", "refs/heads/main", {
                "head_commit": {"message": "docs: explain [release] marker"},
            })
        self.assertFalse(result["release"])
        self.check_platforms(result, ci.PLATFORMS)

    def test_docs_only_push(self):
        with patch.object(ci, "same_source", return_value=True):
            result = self.plan("push", "refs/heads/" + BRANCH, {"before": BASE})
        self.assertFalse(result["validate"])
        self.assertFalse(result["release"])
        self.check_platforms(result, ())

    def test_new_candidate_builds_all(self):
        with patch.object(ci, "same_source", return_value=False):
            result = self.plan("push", "refs/heads/" + BRANCH, {})
        self.assertTrue(result["validate"])
        self.assertFalse(result["release"])
        self.check_platforms(result, ci.PLATFORMS)

    def test_candidate_pr_and_fallback(self):
        pr = {"pull_request": {"draft": False, "head": {
            "ref": BRANCH, "sha": HEAD, "repo": {"full_name": REPO},
        }, "base": {"sha": BASE}}}
        for proof in (True, False):
            with patch.object(ci, "same_source", return_value=False), patch.object(
                ci, "verified_candidate", return_value=proof,
            ):
                result = self.plan("pull_request", "refs/pull/1/merge", pr)
            self.assertTrue(result["validate"])
            self.assertFalse(result["release"])
            self.check_platforms(result, () if proof else ci.PLATFORMS)

    def test_candidate_merge_and_fallback(self):
        for proof in (True, False):
            with patch.object(ci, "same_source", return_value=False), patch.object(
                ci, "merge_candidate_parent", return_value=OLD,
            ), patch.object(ci, "verified_candidate", return_value=proof):
                result = self.plan("push", "refs/heads/main", {"before": BASE})
            self.assertTrue(result["validate"])
            self.assertFalse(result["release"])
            self.check_platforms(result, () if proof else ci.PLATFORMS)

    def test_fork_cannot_claim_candidate_proof(self):
        pr = {"pull_request": {"draft": False, "head": {
            "ref": BRANCH, "sha": HEAD, "repo": {"full_name": "fork/D-TV"},
        }, "base": {"sha": BASE}}}
        with patch.object(ci, "same_source", return_value=False), patch.object(
            ci, "verified_candidate", return_value=True,
        ) as proof:
            result = self.plan("pull_request", "refs/pull/1/merge", pr)
        proof.assert_not_called()
        self.check_platforms(result, ci.PLATFORMS)

    def test_draft_pr_never_packages(self):
        result = self.plan("pull_request", "refs/pull/1/merge", {
            "pull_request": {"draft": True},
        })
        self.assertTrue(result["validate"])
        self.check_platforms(result, ())

    def test_manual_platform_and_deploy_check(self):
        for platform in (*ci.PLATFORMS, "all", "verify-hongguo"):
            result = self.plan("workflow_dispatch", "refs/heads/main", {
                "inputs": {"platform": platform},
            })
            self.assertFalse(result["release"])
            self.assertEqual(result["validate"], platform != "verify-hongguo")
            self.check_platforms(result, ci.PLATFORMS if platform == "all" else
                                 () if platform == "verify-hongguo" else (platform,))

    def test_review_windows_and_fix_branch(self):
        for branch, expected in (("review/goja-integration", ("windows",)), ("fix/foo", ())):
            with patch.object(ci, "same_source", return_value=False):
                result = self.plan("push", "refs/heads/" + branch, {
                    "head_commit": {"message": "test [windows-test]"},
                })
            self.check_platforms(result, expected)


class ProofTests(unittest.TestCase):
    def run_proof(self, jobs, *, error=False, branch=BRANCH):
        run = {"id": 8, "run_number": 123, "head_sha": HEAD,
               "head_branch": branch, "event": "push", "conclusion": "success",
               "path": ci.WORKFLOW_PATH}
        with patch.object(ci, "same_source", return_value=True), patch.object(
            ci, "first_parent_history", return_value=[HEAD],
        ), patch.object(ci, "api", side_effect=(
            OSError("Unavailable") if error else
            [{"workflow_runs": [run]}, {"jobs": jobs}]
        )):
            return ci.verified_candidate(HEAD, HEAD)

    def test_all_jobs_required(self):
        jobs = [{"name": name, "conclusion": "success"} for name in sorted(ci.PLATFORM_JOBS)]
        self.assertTrue(self.run_proof(jobs))
        self.assertFalse(self.run_proof(jobs[:-1]))
        jobs[-1]["conclusion"] = "skipped"
        self.assertFalse(self.run_proof(jobs))

    def test_api_error_falls_back(self):
        self.assertFalse(self.run_proof([], error=True))

    def test_legacy_candidate_rejected(self):
        jobs = [{"name": name, "conclusion": "success"} for name in ci.PLATFORM_JOBS]
        self.assertFalse(self.run_proof(jobs, branch="release/v1.0.10-candidate"))

    def test_preceding_doc_commit_can_find_full_candidate(self):
        run = {"id": 8, "run_number": 123, "head_sha": OLD,
               "head_branch": BRANCH, "event": "push", "conclusion": "success",
               "path": ci.WORKFLOW_PATH}
        jobs = [{"name": name, "conclusion": "success"} for name in ci.PLATFORM_JOBS]
        with patch.object(ci, "same_source", return_value=True), patch.object(
            ci, "first_parent_history", return_value=[HEAD, OLD],
        ), patch.object(ci, "api", side_effect=[
            {"workflow_runs": []}, {"workflow_runs": [run]}, {"jobs": jobs},
        ]):
            self.assertTrue(ci.verified_candidate(HEAD, HEAD, BRANCH))

    def test_different_tree_never_queries_api(self):
        with patch.object(ci, "same_source", return_value=False), patch.object(ci, "api") as api:
            self.assertFalse(ci.verified_candidate(HEAD, BASE, BRANCH))
        api.assert_not_called()


class GitTreeTests(unittest.TestCase):
    def setUp(self):
        self.oldcwd = os.getcwd()
        self.tmp = tempfile.TemporaryDirectory()
        os.chdir(self.tmp.name)
        self.addCleanup(self.cleanup)
        self.run_git("init", "-q")
        self.run_git("config", "user.name", "CI test")
        self.run_git("config", "user.email", "ci-test@example.invalid")
        Path("README.md").write_text("initial")
        Path("CHANGELOG.md").write_text("initial")
        Path("pubspec.yaml").write_text("version: 1.0.11+1\n")
        Path("app.dart").write_text("original")
        self.initial = self.commit("initial")

    def cleanup(self):
        os.chdir(self.oldcwd)
        self.tmp.cleanup()

    def run_git(self, *args):
        return subprocess.check_output(["git", *args], text=True).strip()

    def commit(self, message):
        self.run_git("add", "-A")
        self.run_git("commit", "-qm", message)
        return self.run_git("rev-parse", "HEAD")

    def test_doc_changes_ignore_only_root_readme_and_changelog(self):
        Path("README.md").write_text("updated")
        Path("CHANGELOG.md").write_text("updated")
        docs = self.commit("docs")
        self.assertTrue(ci.same_source(self.initial, docs))
        Path("pubspec.yaml").write_text("version: 1.0.11+1\n# different\n")
        code = self.commit("pubspec")
        self.assertFalse(ci.same_source(docs, code))
        self.assertFalse(ci.same_source("0" * 40, code))

    def test_non_doc_tree_change(self):
        Path("app.dart").write_text("changed")
        self.assertFalse(ci.same_source(self.initial, self.commit("app")))


if __name__ == "__main__":
    unittest.main()
