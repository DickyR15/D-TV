import os
import sys
import tempfile
import unittest
from unittest import mock

import retry_command
from retry_command import is_transient


class TransientPatternTests(unittest.TestCase):
    def test_gradle_download_failures_are_transient(self):
        samples = [
            "Could not resolve all dependencies for configuration ':app:debugRuntimeClasspath'.",
            "Could not GET 'https://repo.maven.apache.org/maven2/x.jar'. Received status code 502 from server: Bad Gateway",
            "Could not download kotlin-stdlib.jar: Read timed out",
            "Received status code 429 from server: Too Many Requests",
        ]
        for sample in samples:
            with self.subTest(sample=sample):
                self.assertTrue(is_transient(sample))

    def test_curl_and_mpv_failures_are_transient(self):
        samples = [
            "curl: (22) The requested URL returned error: 403",
            "curl: (56) Recv failure: Connection reset by peer",
            "curl: (35) SSL connect error",
            "curl: (28) Operation timed out after 180000 milliseconds",
            "Unable to stage verified official MPV JAR: default-arm64-v8a.jar",
            "Broken pipe",
        ]
        for sample in samples:
            with self.subTest(sample=sample):
                self.assertTrue(is_transient(sample))

    def test_more_gradle_network_failures_are_transient(self):
        samples = [
            "502 Bad Gateway",
            "java.net.SocketTimeoutException: timeout",
            "PKIX path building failed",
            "Gradle build daemon disappeared unexpectedly",
            "Timeout waiting to lock journal cache",
        ]
        for sample in samples:
            with self.subTest(sample=sample):
                self.assertTrue(is_transient(sample))

    def test_unknown_failure_retried_once_only(self):
        with tempfile.TemporaryDirectory() as tmp:
            counter = os.path.join(tmp, "count.txt")
            code = (
                "import os,sys;"
                f"p={counter!r};"
                "n=int(open(p).read()) if os.path.exists(p) else 0;"
                "open(p,'w').write(str(n+1));"
                "print('mystery failure');sys.exit(1)"
            )
            argv = [
                "retry_command.py", "--attempts", "3", "--delay", "0",
                "--", sys.executable, "-c", code,
            ]
            with mock.patch.object(sys, "argv", argv):
                self.assertEqual(retry_command.main(), 1)
            with open(counter) as fh:
                self.assertEqual(fh.read(), "2")

    def test_deterministic_failures_are_not_transient(self):
        samples = [
            "error: cannot find symbol class Foo",
            "Compilation failed; see the compiler error output for details.",
            "Test suite failed: 3 tests failed",
            "Android media-kit package changed; review the pinned MPV release and checksums.",
        ]
        for sample in samples:
            with self.subTest(sample=sample):
                self.assertFalse(is_transient(sample))


if __name__ == "__main__":
    unittest.main()
