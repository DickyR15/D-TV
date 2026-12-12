/// A renderable frame needs both dimensions, not just partial video metadata.
bool windowsHasCompleteVideoDimensions(int? width, int? height) =>
    (width ?? 0) > 0 && (height ?? 0) > 0;

/// Bounded early fallback policy for a verified, opened Windows video.
/// An EGL warning is not sufficient: require continuously advancing playback
/// without dimensions for five seconds. The owning screen allows one restart.
class WindowsEglRecovery {
  DateTime? _started;
  DateTime? _lastObservedAt;
  Duration? _lastPosition;

  // The player health timer runs once per second. A suspended or stalled
  // timer cannot provide evidence of continuously advancing playback.
  static const _maximumObservationGap = Duration(seconds: 3);
  bool _triggered = false;

  void reset() {
    _started = null;
    _lastObservedAt = null;
    _lastPosition = null;
    _triggered = false;
  }

  bool observe({
    required bool eligible,
    required bool hasVideoDimensions,
    required Duration position,
    required DateTime now,
  }) {
    if (_triggered) return false;
    if (!eligible || hasVideoDimensions) {
      reset();
      return false;
    }
    final previous = _lastPosition;
    final lastObservedAt = _lastObservedAt;
    _lastPosition = position;
    _lastObservedAt = now;
    final gap = lastObservedAt == null ? null : now.difference(lastObservedAt);
    if (previous == null ||
        gap == null ||
        gap <= Duration.zero ||
        gap > _maximumObservationGap ||
        position <= previous ||
        position - previous > const Duration(seconds: 6)) {
      _started = now;
      return false;
    }
    final start = _started ??= now;
    if (now.difference(start) < const Duration(seconds: 5)) return false;
    _triggered = true;
    return true;
  }
}

/// Process-local rendering hint. The caller records at most one explicit
/// EGL surface failure per hardware controller, and only when a media plan
/// existed and playback actually failed; a resolve failure without a plan
/// must never count. A single warning does not change the automatic mode.
/// Never persist this preference or use it to authorize/retry a media source.
///
/// [preferSoftware] is recoverable (half-open): after
/// [softwareSuccessesToRetryHardware] successful software playbacks the
/// next controller tries hardware again. A hardware success clears all
/// state; a new failure re-arms software and restarts the success count.
class WindowsStartupSurfaceFailures {
  static const softwareSuccessesToRetryHardware = 3;

  int _count = 0;
  int _softwareSuccesses = 0;
  int get count => _count;
  int get softwareSuccesses => _softwareSuccesses;
  bool get preferSoftware =>
      _count >= 2 && _softwareSuccesses < softwareSuccessesToRetryHardware;

  /// True once enough software successes accumulated that the next
  /// controller should trial hardware rendering again.
  bool get halfOpenTrial =>
      _count > 0 && _softwareSuccesses >= softwareSuccessesToRetryHardware;

  void recordFailure() {
    if (_count < 2) _count++;
    // A failed hardware trial (or any new failure) returns to software
    // until another run of software successes earns a new trial.
    _softwareSuccesses = 0;
  }

  /// Count one successful software playback (once per controller).
  /// Counts whenever a failure is on record, including the single
  /// definitive no-video failure that forces software for this run, so
  /// that path can also earn its way back to a hardware trial.
  void recordSoftwareSuccess() {
    if (_count > 0 && _softwareSuccesses < softwareSuccessesToRetryHardware) {
      _softwareSuccesses++;
    }
  }

  /// Hardware rendered real video: clear failures and successes.
  void recordHardwareSuccess() => reset();

  void reset() {
    _count = 0;
    _softwareSuccesses = 0;
  }
}
