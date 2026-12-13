import argparse
import re
import subprocess
import sys
import time

if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
if hasattr(sys.stderr, "reconfigure"):
    sys.stderr.reconfigure(encoding="utf-8", errors="replace")

TRANSIENT_PATTERNS = [
    r"connection reset",
    r"connection refused",
    r"connection timed out",
    r"operation timed out",
    r"temporary failure",
    r"could not resolve host",
    r"failed to download",
    r"unexpected eof",
    r"tls handshake timeout",
    r"i/o timeout",
    r"network is unreachable",
    r"remote end closed connection",
    r"server returned (?:5\d\d)",
    r"server returned HTTP response code: (?:406|618) for URL: https://(?:release-assets\.githubusercontent\.com/|github\.com/media-kit/libmpv-android-video-build/releases/)",
    r"http (?:429|500|502|503|504)",
    r"rate limit",
    r"resource temporarily unavailable",
    r"download.*(?:failed|timed out)",
    # Gradle dependency resolution / download failures (cold-cache release builds).
    r"could not (?:resolve|get|download|transfer)",
    r"failed to (?:resolve|download) (?:all )?dependencies",
    r"read timed out",
    r"received status code (?:429|5\d\d)",
    r"status code (?:429|5\d\d) from server",
    r"could not (?:find|fetch) .*?(?:timed out|status code)",
    # curl transient errors: 7 connect, 22 HTTP error, 28 timeout,
    # 35 SSL connect, 47 redirect loop limit, 56 receive failure.
    r"curl: \((?:7|22|28|35|47|56)\)",
    r"unable to stage verified official mpv jar",
    r"mpv jar download or integrity check failed",
    r"broken pipe",
    r"connection aborted",
    r"eof occurred in violation of protocol",
    r"ssl(?:error| connect error|_error)",
    r"the requested url returned error: (?:403|429|5\d\d)",
    # Additional Gradle/network transient failures seen in cold-cache CI.
    r"bad gateway|service unavailable|gateway timeout|too many requests",
    r"socket ?timeout|unknown ?host|connect ?exception|premature end",
    r"pkix|ssl ?handshake|certificate.*(?:expired|revoked)",
    r"gradle build daemon disappeared|daemon.*(?:disappeared|stopped unexpectedly)",
    r"timeout waiting to lock|cache.*lock.*timeout",
    r"no space left on device",
    r"failed to transform .*?(?:download|timed out|status code)",
    r"could not open .*?(?:cache|lock)",
]


def is_transient(output):
    return any(
        re.search(pattern, output, flags=re.IGNORECASE | re.MULTILINE)
        for pattern in TRANSIENT_PATTERNS
    )

def main():
    parser = argparse.ArgumentParser(
        description="Retry a build command only for recognised transient infrastructure failures."
    )
    parser.add_argument("--attempts", type=int, default=3)
    parser.add_argument("--delay", type=int, default=8)
    parser.add_argument(
        "--resolve-flutter",
        action="store_true",
        help="Resolve Flutter from FLUTTER_ROOT explicitly (including flutter.bat on Windows).",
    )
    parser.add_argument("command", nargs=argparse.REMAINDER)
    options = parser.parse_args()
    command = options.command[1:] if options.command[:1] == ["--"] else options.command
    if not command:
        parser.error("請在 -- 後指定要執行的命令。")
    if options.resolve_flutter:
        import os

        flutter_root = os.environ.get("FLUTTER_ROOT", "")
        if not flutter_root:
            parser.error("--resolve-flutter 需要 FLUTTER_ROOT 環境變數。")
        flutter_executable = os.path.join(
            flutter_root,
            "bin",
            "flutter.bat" if os.name == "nt" else "flutter",
        )
        if not os.path.isfile(flutter_executable):
            parser.error(f"找不到 Flutter 執行檔：{flutter_executable}")
        if command[0] in {"flutter", "flutter.bat"}:
            command[0] = flutter_executable
    if options.attempts < 1 or options.delay < 0:
        parser.error("--attempts 必須大於 0，--delay 不可小於 0。")

    for attempt in range(1, options.attempts + 1):
        print(
            f"[retry] attempt {attempt}/{options.attempts}: {' '.join(command)}",
            flush=True,
        )
        completed = subprocess.run(
            command,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            encoding="utf-8",
            errors="replace",
        )
        output = completed.stdout or ""
        if output:
            sys.stdout.write(output)
            sys.stdout.flush()
        if completed.returncode == 0:
            print(f"[retry] command succeeded on attempt {attempt}.", flush=True)
            return 0

        transient = is_transient(output)
        if not transient and attempt > 1:
            print(
                "[retry] deterministic build/test failure detected; "
                "stop retrying so the source error can be fixed.",
                file=sys.stderr,
                flush=True,
            )
            return completed.returncode or 1
        if attempt == options.attempts:
            print(
                f"[retry] transient failure persisted after {options.attempts} attempts.",
                file=sys.stderr,
                flush=True,
            )
            return completed.returncode or 1
        wait = options.delay * attempt
        kind = "transient infrastructure" if transient else "unrecognised (retrying once)"
        print(
            f"[retry] {kind} failure; retrying in {wait}s.",
            flush=True,
        )
        time.sleep(wait)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
