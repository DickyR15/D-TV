import 'models.dart';

enum PlaybackRecoveryAction { alternative, refresh, lowerQuality, recreatePlayer, stop }

/// Manual restart must not inherit the failed stream's saved seek position.
double playbackRetryPosition(
  double currentPosition, {
  bool fromBeginning = false,
}) => fromBeginning ? 0.0 : currentPosition;

/// A public clip must not inherit the resume point of a full episode.
double playbackInitialPosition(PlaybackPlan plan, double requestedPosition) =>
    plan.fullEpisodeUnverified ? 0.0 : requestedPosition;

/// A completion event without duration metadata is not automatically a failure.
/// Some short-drama sources omit duration but still report a valid final position.
bool playbackCompletionNeedsRecovery({
  required Duration duration,
  required Duration position,
}) {
  if (duration <= Duration.zero) return position <= Duration.zero;
  return position < duration - const Duration(seconds: 2);
}

class PlaybackRecovery {
  PlaybackRecovery({DateTime Function()? now, int? maxAlternativeAttempts})
    : _now = now ?? DateTime.now,
      _maxAlternativeAttempts =
          maxAlternativeAttempts ?? PlaybackRecovery.maxAlternativeAttempts;

  // Desktop retains the broader route sweep. Android ExoPlayer gets a short,
  // bounded sweep so unsupported or consistently failing routes cannot keep
  // replacing the loading overlay for minutes.
  static const maxAlternativeAttempts = 12;
  static const androidMaxAlternativeAttempts = 2;
  static const maxRefreshAttempts = 1;
  final int _maxAlternativeAttempts;
  // A candidate can spend several seconds in DNS/connect/TLS and then wait
  // for response headers. Keep enough time to try the available route list,
  // while still guaranteeing that automatic recovery eventually terminates.
  static const maxRecoveryDuration = Duration(seconds: 180);
  final DateTime Function() _now;
  DateTime? _startedAt;
  int _alternativeAttempts = 0;
  int _refreshAttempts = 0;
  bool _lowerQualityAttempted = false;
  // Route signature (index/count/label) that already failed as a dead
  // route and was refreshed once. Recreating the player for the same
  // signature only re-opens the same dead line (Chen, 2026-12-20:
  // playlist HTTP 502 retried route=0/1 through refresh and recreate).
  String? _deadRouteSignature;

  void reset() {
    _alternativeAttempts = 0;
    _refreshAttempts = 0;
    _lowerQualityAttempted = false;
    _startedAt = null;
    _deadRouteSignature = null;
  }

  PlaybackRecoveryAction next(
    PlaybackPlan plan, {
    bool allowPlayerRecreate = true,
    bool allowLowerQuality = false,
    int? alternativeAttemptLimit,
    Duration? recoveryDurationLimit,
    bool routeDead = false,
  }) {
    final now = _now();
    _startedAt ??= now;
    final attemptLimit = alternativeAttemptLimit ?? maxAlternativeAttempts;
    final durationLimit = recoveryDurationLimit ?? maxRecoveryDuration;
    // A route may take up to the player-open timeout to fail. Bound total
    // automatic recovery as well as individual requests so the spinner is
    // eventually replaced by a retryable error instead of cycling forever.
    if (now.difference(_startedAt!) >= durationLimit) {
      return PlaybackRecoveryAction.stop;
    }
    if (plan.hasAlternative &&
        _alternativeAttempts < attemptLimit &&
        _alternativeAttempts < _maxAlternativeAttempts) {
      _alternativeAttempts++;
      return PlaybackRecoveryAction.alternative;
    }
    if (_refreshAttempts < maxRefreshAttempts) {
      _refreshAttempts++;
      _alternativeAttempts = 0;
      if (routeDead) {
        _deadRouteSignature =
            '${plan.routeIndex}/${plan.routeCount}/${plan.routeLabel}';
      }
      return PlaybackRecoveryAction.refresh;
    }
    if (routeDead &&
        _deadRouteSignature ==
            '${plan.routeIndex}/${plan.routeCount}/${plan.routeLabel}') {
      // The refresh already re-resolved and landed on the same dead
      // route signature with no alternative: stop formally instead
      // of recreating the player to retry it again.
      return PlaybackRecoveryAction.stop;
    }
    if (allowLowerQuality && !_lowerQualityAttempted) {
      _lowerQualityAttempted = true;
      return PlaybackRecoveryAction.lowerQuality;
    }
    return allowPlayerRecreate
        ? PlaybackRecoveryAction.recreatePlayer
        : PlaybackRecoveryAction.stop;
  }
}

/// Tracks whether a recovered stream has played smoothly for long enough to
/// start a fresh recovery budget. A buffer event, pause/background transition,
/// or lack of position progress restarts the stability window.
class PlaybackRecoveryStability {
  static const stablePlaybackDuration = Duration(seconds: 30);
  static const maxNoProgress = Duration(seconds: 2);

  DateTime? _healthySince;
  DateTime? _lastProgressAt;
  Duration? _lastPosition;

  void reset() {
    _healthySince = null;
    _lastProgressAt = null;
    _lastPosition = null;
  }

  bool observe({
    required Duration position,
    required bool playing,
    required bool buffering,
    required bool intendedToPlay,
    required bool foreground,
    required bool completed,
    required DateTime now,
  }) {
    final healthy =
        position > Duration.zero &&
        playing &&
        !buffering &&
        intendedToPlay &&
        foreground &&
        !completed;
    if (!healthy) {
      _healthySince = null;
      _lastPosition = position;
      _lastProgressAt = now;
      return false;
    }

    if (_lastPosition == null || position != _lastPosition) {
      _lastProgressAt = now;
    }
    _lastPosition = position;
    final lastProgress = _lastProgressAt;
    if (lastProgress == null || now.difference(lastProgress) > maxNoProgress) {
      _healthySince = null;
      return false;
    }

    _healthySince ??= now;
    return now.difference(_healthySince!) >= stablePlaybackDuration;
  }
}

class PlaybackHealth {
  // The proxy detects 12 seconds of read inactivity and makes one bounded
  // Range-resume attempt. Fail over after a shorter total stall window so a
  // dead CDN cannot leave playback spinning for nearly a minute.
  static const stallTimeout = Duration(seconds: 32);
  // MPV may not report buffer/position progress until it has enough bytes to
  // parse an MP4 header. Captured playback traces show valid HTTP 206 responses
  // arriving around 8 seconds, then getting canceled by the old 8-second
  // alternate timeout before MPV could initialize. Parser/open errors still
  // trigger immediate recovery, so this grace period is for slow, live routes.
  static const startupStallTimeout = Duration(seconds: 16);
  // Multi-route sources fail over sooner: an alternate route (or a
  // multi-line source's first route) that yields nothing in 8 seconds is
  // replaced instead of holding the loading overlay for 12-14 seconds.
  static const alternativeStartupStallTimeout = Duration(seconds: 8);
  // 楓林網 speed (2026-12-22): maple routes are pre-probed in
  // parallel (playlist + first segment) before the player opens,
  // so five seconds with zero position/duration/buffer progress
  // means this line is dead, not merely slow; switch to the next
  // pre-parsed line instead of holding the overlay for 8s.
  static const mapleStartupStallTimeout = Duration(seconds: 5);
  // Mid-playback, a maple line whose position has not moved for
  // 15s (was the generic 32s) hands over to the next site line at
  // the same position instead of spinning for half a minute.
  static const mapleStallTimeout = Duration(seconds: 15);

  static Duration startupTimeoutForRoute(int routeIndex) =>
      routeIndex <= 0 ? startupStallTimeout : alternativeStartupStallTimeout;

  static Duration stallTimeoutForSource(String source) =>
      source.trim().toLowerCase() == 'maple'
      ? mapleStallTimeout
      : stallTimeout;

  static Duration startupTimeoutForSource(String source, int routeIndex) {
    final normalized = source.trim().toLowerCase();
    if (normalized == 'maple') return mapleStartupStallTimeout;
    if (routeIndex <= 0 &&
        const {'duoduo', 'gimyai'}.contains(normalized)) {
      // These providers can return a syntactically valid first URL that
      // never yields playable bytes (楓林網/gimyai carry many same-episode
      // site lines as routes). Keep only a short grace window, then let
      // the same-episode route fallback switch to the next line.
      return alternativeStartupStallTimeout;
    }
    return startupTimeoutForRoute(routeIndex);
  }

  Duration? _position;
  Duration? _highestBuffer;
  DateTime? _lastProgress;
  DateTime? _lastPositionProgress;
  bool _durationDiscovered = false;

  void reset() {
    _position = null;
    _highestBuffer = null;
    _lastProgress = null;
    _lastPositionProgress = null;
    _durationDiscovered = false;
  }

  bool stalled({
    required Duration position,
    Duration duration = Duration.zero,
    Duration buffer = Duration.zero,
    required bool intendedToPlay,
    required bool foreground,
    required DateTime now,
    int routeIndex = 0,
    String source = '',
  }) {
    if (!intendedToPlay || !foreground) {
      _position = position;
      _highestBuffer = buffer;
      _durationDiscovered = duration > Duration.zero;
      _lastProgress = now;
      _lastPositionProgress = now;
      return false;
    }

    // Only real playback movement, first-time duration discovery, or forward
    // buffer growth counts as progress. Buffer ranges can shrink/oscillate and
    // duration metadata can be revised while a stream is stuck; treating every
    // value change as progress can suppress failover indefinitely.
    final positionChanged = _position != null && position != _position;
    final discoveredDuration = !_durationDiscovered && duration > Duration.zero;
    final bufferAdvanced = _highestBuffer == null || buffer > _highestBuffer!;

    if (positionChanged) _lastPositionProgress = now;
    if (positionChanged || discoveredDuration || bufferAdvanced) {
      _lastProgress = now;
    }
    if (discoveredDuration) _durationDiscovered = true;
    if (_highestBuffer == null || buffer > _highestBuffer!) {
      _highestBuffer = buffer;
    }
    _position = position;

    _lastProgress ??= now;
    _lastPositionProgress ??= now;
    final sourceStallTimeout = stallTimeoutForSource(source);
    final noPositionProgress =
        now.difference(_lastPositionProgress!) >= sourceStallTimeout;
    final waitingForInitialMedia =
        position == Duration.zero && duration == Duration.zero;
    final timeout = waitingForInitialMedia
        ? startupTimeoutForSource(source, routeIndex)
        : sourceStallTimeout;
    return noPositionProgress || now.difference(_lastProgress!) >= timeout;
  }
}
