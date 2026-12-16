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
const androidTvCopyPreferenceKey = 'androidTvCopyConfirmedAtMsV1';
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

String? androidTvFrameDropMode(AndroidTvVideoPath? path, String? fallback) =>
    path == AndroidTvVideoPath.copy ? 'vo' : fallback;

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
