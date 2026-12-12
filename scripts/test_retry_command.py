import unittest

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
