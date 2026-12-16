import 'playback_preferences.dart';

/// A decoder and its compatible renderer must be configured together.
enum AndroidTvVideoPath {
  embed,
  copy,
  software;

  String get hwdec => switch (this) {
    AndroidTvVideoPath.embed => 'mediacodec',
    AndroidTvVideoPath.copy => 'mediacodec-copy',
    AndroidTvVideoPath.software => 'no',
  };

  String get vo => this == embed ? 'mediacodec_embed' : 'gpu';

  AndroidTvVideoPath? get next => switch (this) {
    AndroidTvVideoPath.embed => AndroidTvVideoPath.copy,
    AndroidTvVideoPath.copy => AndroidTvVideoPath.software,
    AndroidTvVideoPath.software => null,
  };
}

// Keep learned compatibility local to this installation. A short lifetime
// allows an updated firmware or renderer to retry native Embed automatically.
const androidTvCopyPreferenceKey = 'androidTvCopyConfirmedAtMsV2';
const androidTvCopyPreferenceLifetime = Duration(days: 7);

bool androidTvCopyPreferenceValid(int? confirmedAtMs, {required int nowMs}) =>
    confirmedAtMs != null &&
    confirmedAtMs > 0 &&
    nowMs >= confirmedAtMs &&
    nowMs - confirmedAtMs < androidTvCopyPreferenceLifetime.inMilliseconds;

AndroidTvVideoPath androidTvInitialVideoPath(
  TelevisionDecoder decoder, {
  bool preferCopy = false,
}) {
  if (decoder == TelevisionDecoder.software) return AndroidTvVideoPath.software;
  if (decoder == TelevisionDecoder.automatic && preferCopy) {
    return AndroidTvVideoPath.copy;
  }
  return AndroidTvVideoPath.embed;
}

bool androidTvCopyOutputConfirmed({required String hwdec, required String vo}) =>
    hwdec == 'mediacodec-copy' && vo == 'gpu';

// A renderer-only drop occurs too late when decoding cannot keep up with
// audio. Allow decoder and renderer to discard late frames on fallback paths.
String? androidTvFrameDropMode(AndroidTvVideoPath? path, String? fallback) =>
    path == AndroidTvVideoPath.copy || path == AndroidTvVideoPath.software
        ? 'decoder+vo'
        : fallback;

// Preserve Embed rendering and higher-memory devices. A second texture
// sampling/blur pass is optional work on memory-constrained fallback paths.
bool androidTvFallbackBlurAllowed(
  AndroidTvVideoPath? path, {
  required bool constrained,
}) =>
    !constrained ||
    (path != AndroidTvVideoPath.copy && path != AndroidTvVideoPath.software);

/// Only learn Copy after sustained synchronized playback, not merely a
/// rendered first frame. Two consecutive serious drift samples trigger the
/// existing bounded decoder fallback; transient seek/buffer samples reset it.
class AndroidTvCopySyncGuard {
  int _stableSamples = 0;
  int _driftSamples = 0;

  bool get stable => _stableSamples >= 3;

  void reset() {
    _stableSamples = 0;
    _driftSamples = 0;
  }

  bool observe({
    required bool eligible,
    required double? avsync,
    required int? positionDeltaMs,
    required int? expectedDeltaMs,
  }) {
    if (!eligible ||
        avsync == null ||
        !avsync.isFinite ||
        positionDeltaMs == null ||
        expectedDeltaMs == null ||
        expectedDeltaMs < 2000 ||
        expectedDeltaMs > 8000 ||
        positionDeltaMs < 0 ||
        positionDeltaMs > expectedDeltaMs * 1.25) {
      reset();
      return false;
    }
    final drift = avsync.abs();
    if (drift >= 0.75) {
      _stableSamples = 0;
      _driftSamples++;
      return _driftSamples >= 2;
    }
    _driftSamples = 0;
    if (drift <= 0.15 && positionDeltaMs >= expectedDeltaMs * 0.9) {
      _stableSamples++;
    } else {
      _stableSamples = 0;
    }
    return false;
  }
}

/// Definitive video decoder or filter/output failures, not network or audio
/// failures, benign renderer probing, or normal performance warnings.
bool androidTvVideoFailureLog({
  required String level,
  required String prefix,
  required String text,
}) {
  if (level.toLowerCase() != 'error' && level.toLowerCase() != 'fatal') return false;
  final source = prefix.toLowerCase();
  final message = text.toLowerCase();
  if (source == 'ffmpeg' &&
      message.contains('amediacodec') &&
      message.contains('start failed')) {
    return true;
  }
  if (source == 'ffmpeg/video' &&
      message.contains('mediacodec') &&
      message.contains('failed to start')) {
    return true;
  }
  return (source == 'vd' && message.contains('could not open codec')) ||
      (source == 'vf' &&
          message.contains('cannot convert decoder/filter output')) ||
      (source == 'cplayer' &&
          message.contains('could not initialize video chain'));
}
