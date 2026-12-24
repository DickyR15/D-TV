import json
import os
from pathlib import Path
import unittest
from unittest.mock import patch

import verify_hongguo_candidate_lock as gate
from plan_release_ci import PLATFORM_JOBS, WORKFLOW_PATH

LOCK={"schema":1,"commit":"a"*40,"revision":25,"version":"1.1.0-dev.24","sha256":"b"*64,"staged_sha256":"c"*64}
RUN={"head_branch":"release/v1.0.13-candidate","path":WORKFLOW_PATH,"event":"push","conclusion":"success","head_sha":"d"*40,"id":123,"run_number":5}


class CandidateLockTests(unittest.TestCase):
    def check(self, *, actual=LOCK, complete=True, same=True, expired=False):
        def api(path, params=None):
            if path=="actions/runs": return {"workflow_runs":[RUN]}
            if path.endswith("/jobs"):
                return {"jobs":[{"name":name,"conclusion":"success"} for name in (PLATFORM_JOBS if complete else [])]}
            return {"artifacts":[{"name":gate.ARTIFACT_NAME,"expired":expired,"size_in_bytes":512}]}
        def download(args, **kwargs):
            directory=Path(args[args.index("--dir")+1])
            (directory/"hongguo-lock.json").write_text(json.dumps(actual))
            return type("Completed",(),{"returncode":0})()
        with patch.object(gate,"api",side_effect=api), patch.object(gate,"same_source",return_value=same), patch.object(gate.subprocess,"run",side_effect=download), patch.dict(os.environ,{"GITHUB_REPOSITORY":"DickyR15/D-TV"}):
            return gate.candidate_verified(LOCK,"e"*40,"1.0.13")

    def test_equivalent_full_candidate_with_identical_lock(self):
        self.assertTrue(self.check())

    def test_source_change_or_missing_job_or_expired_lock_blocks_release(self):
        self.assertFalse(self.check(actual={**LOCK,"commit":"f"*40}))
        self.assertFalse(self.check(complete=False))
        self.assertFalse(self.check(same=False))
        self.assertFalse(self.check(expired=True))


if __name__=="__main__":
    unittest.main()
