import 'playback_preferences.dart';

/// A decoder and its compatible renderer must be configured together.
enum AndroidTvVideoPath {
  embed,
  copy,
  software,
  nativeSurface;

  String get hwdec => switch (this) {
    AndroidTvVideoPath.embed || AndroidTvVideoPath.nativeSurface => 'mediacodec',
    AndroidTvVideoPath.copy => 'mediacodec-copy',
    AndroidTvVideoPath.software => 'no',
  };

  String get vo => this == embed || this == nativeSurface
      ? 'mediacodec_embed'
      : 'gpu';

  AndroidTvVideoPath? get next => switch (this) {
    AndroidTvVideoPath.embed => AndroidTvVideoPath.copy,
    AndroidTvVideoPath.copy => AndroidTvVideoPath.software,
    AndroidTvVideoPath.software => null,
    // Only an explicit, session-local trial can enter this route.
    AndroidTvVideoPath.nativeSurface => AndroidTvVideoPath.embed,
  };
}

// Keep learned compatibility local to this installation. A short lifetime
// allows an updated firmware or renderer to retry native Embed automatically.
const androidTvCopyPreferenceKey = 'androidTvCopyConfirmedAtMsV2';
const androidTvCopyPreferenceLifetime = Duration(days: 7);

// Software is a last-resort fallback. Learn it separately for each source
// on this installation, and periodically retry hardware in automatic mode.
const androidTvSoftwarePreferenceLifetime = Duration(days: 7);

String androidTvSoftwarePreferenceKey(String source) =>
    'androidTvSoftwareConfirmedAtMsV1:$source';

bool androidTvSoftwarePreferenceValid(int? confirmedAtMs, {required int nowMs}) =>
    confirmedAtMs != null &&
    confirmedAtMs > 0 &&
    nowMs >= confirmedAtMs &&
    nowMs - confirmedAtMs < androidTvSoftwarePreferenceLifetime.inMilliseconds;

bool androidTvCopyPreferenceValid(int? confirmedAtMs, {required int nowMs}) =>
    confirmedAtMs != null &&
    confirmedAtMs > 0 &&
    nowMs >= confirmedAtMs &&
    nowMs - confirmedAtMs < androidTvCopyPreferenceLifetime.inMilliseconds;

AndroidTvVideoPath androidTvInitialVideoPath(
  TelevisionDecoder decoder, {
  bool preferCopy = false,
  bool preferSoftware = false,
}) {
  if (decoder == TelevisionDecoder.software ||
      (decoder == TelevisionDecoder.automatic && preferSoftware)) {
    return AndroidTvVideoPath.software;
  }
  if (decoder == TelevisionDecoder.automatic && preferCopy) {
    return AndroidTvVideoPath.copy;
  }
  return AndroidTvVideoPath.embed;
}

bool androidTvNativeSurfaceOutputConfirmed({
  required String hwdec, required String vo,
}) => hwdec == 'mediacodec' && vo == 'mediacodec_embed';

// The experiment is never an automatic fallback or a learned preference.
bool androidTvNativeSurfaceAllowed({
  required bool candidateBuild,
  required bool android,
  required bool television,
  required bool emulator,
  required bool mpv,
  required bool customPlayer,
}) => candidateBuild && android && television && !emulator && mpv && !customPlayer;

bool androidTvCopyOutputConfirmed({required String hwdec, required String vo}) =>
    hwdec == 'mediacodec-copy' && vo == 'gpu';

bool androidTvSoftwareOutputConfirmed({required String hwdec, required String vo}) =>
    hwdec == 'no' && vo == 'gpu';

// A renderer-only drop occurs too late when decoding cannot keep up with
// audio. Allow decoder and renderer to discard late frames on fallback paths.
String? androidTvFrameDropMode(AndroidTvVideoPath? path, String? fallback) =>
    path == AndroidTvVideoPath.copy || path == AndroidTvVideoPath.software
        ? 'decoder+vo'
        : fallback;

enum AndroidTvBlurMode { normal, light, poster, disabled }

// Do not reintroduce the expensive background into the failing low-memory
// Copy path. Software can use a lighter blur while playback is healthy.
AndroidTvBlurMode androidTvBlurMode(
  AndroidTvVideoPath? path, {
  required bool constrained,
  required bool lowMemory,
  required bool performanceSuppressed,
}) {
  if (path != AndroidTvVideoPath.copy && path != AndroidTvVideoPath.software) {
    return AndroidTvBlurMode.normal;
  }
  if (lowMemory || performanceSuppressed) return AndroidTvBlurMode.disabled;
  if (!constrained) return AndroidTvBlurMode.normal;
  // A low-memory software player can flicker when Flutter samples the same
  // MPV texture twice. Render one cached, static blurred poster instead.
  return path == AndroidTvVideoPath.software
      ? AndroidTvBlurMode.poster
      : AndroidTvBlurMode.disabled;
}

/// Temporarily sacrifice optional effects instead of reopening an otherwise
/// usable software player. Ignore seek jumps and incomplete startup samples.
class AndroidTvBlurPerformanceGuard {
  int _badSamples = 0;

  void reset() => _badSamples = 0;

  bool observe({
    required bool eligible,
    required double? avsync,
    required int? positionDeltaMs,
    required int? expectedDeltaMs,
    required int? droppedFrames,
    required double? fps,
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
    final excessiveDrops = fps != null && fps.isFinite && fps > 0 &&
        droppedFrames != null &&
        droppedFrames >= fps * expectedDeltaMs / 1000 * 0.25;
    final bad = avsync.abs() >= 0.25 ||
        positionDeltaMs < expectedDeltaMs * 0.9 ||
        excessiveDrops;
    _badSamples = bad ? _badSamples + 1 : 0;
    return _badSamples >= 2;
  }
}

/// Only learn fallback paths after sustained synchronized playback, not merely a
/// rendered first frame. Two consecutive serious drift samples trigger the
/// existing bounded decoder fallback; transient seek/buffer samples reset it.
class AndroidTvFallbackSyncGuard {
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
