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
/// pre-media EGL surface failure per hardware controller. A single warning
/// does not change the automatic mode. Never persist this preference or
/// use it to authorize/retry a media source.
class WindowsStartupSurfaceFailures {
  int _count = 0;
  int get count => _count;
  bool get preferSoftware => _count >= 2;

  void recordFailure() {
    if (_count < 2) _count++;
  }

  void reset() => _count = 0;
}
