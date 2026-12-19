import 'dart:async';

/// A candidate-only trial: never hold start on a previously used controller.
/// media_kit's first-frame notification belongs to the controller, not an
/// episode, so reusing it after a file change would report stale readiness.
class PlaybackStartupSyncGate {
  bool _attemptedOpen = false;

  bool take({
    required bool enabled,
    required bool androidTvEmbed,
    required bool normalStart,
    required bool foreground,
    required bool playIntent,
  }) {
    final fresh = !_attemptedOpen;
    _attemptedOpen = true;
    return fresh &&
        enabled &&
        androidTvEmbed &&
        normalStart &&
        foreground &&
        playIntent;
  }
}

enum PlaybackStartupSyncResult {
  frameSignal,
  timedOut,
  unavailable,
  cancelled,
  alreadyPlaying,
}

/// If this device cannot provide the signal while paused, do not delay every
/// new drama. The circuit breaker is process-local; it changes no settings,
/// learned decoder preference, or future normal build.
class PlaybackStartupSyncSession {
  bool _available = true;
  bool get available => _available;

  void record(PlaybackStartupSyncResult result) {
    if (result == PlaybackStartupSyncResult.timedOut ||
        result == PlaybackStartupSyncResult.unavailable ||
        result == PlaybackStartupSyncResult.alreadyPlaying) {
      _available = false;
    }
  }
}

/// Open the media paused before calling this helper. A bounded wait keeps
/// both the audio clock and video at their starting position instead of
/// muting audio that has already advanced. A missing Android texture signal
/// is not a decoder failure: resume the same media without reopening it.
const playbackStartupSyncBudget = Duration(milliseconds: 800);

Future<PlaybackStartupSyncResult> finishPlaybackStartup({
  required Future<void> Function() waitForFrame,
  required bool Function() canResume,
  required bool Function() isPlaying,
  required Future<void> Function() resume,
  Duration budget = playbackStartupSyncBudget,
}) async {
  if (!canResume()) return PlaybackStartupSyncResult.cancelled;
  if (isPlaying()) return PlaybackStartupSyncResult.alreadyPlaying;
  var result = PlaybackStartupSyncResult.frameSignal;
  try {
    await waitForFrame().timeout(budget);
  } on TimeoutException {
    result = PlaybackStartupSyncResult.timedOut;
  } catch (_) {
    result = PlaybackStartupSyncResult.unavailable;
  }
  // A Back press, profile switch, background transition, recovery, or
  // superseding generation must never start a stale or paused player.
  if (!canResume()) return PlaybackStartupSyncResult.cancelled;
  if (isPlaying()) return PlaybackStartupSyncResult.alreadyPlaying;
  await resume();
  return result;
}
