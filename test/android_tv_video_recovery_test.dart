import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/android_tv_video_recovery.dart';
import 'package:hgtv/playback_preferences.dart';

void main() {
  test('learned Copy is used only with automatic TV decoder', () {
    expect(androidTvInitialVideoPath(TelevisionDecoder.automatic, preferCopy: true),
        AndroidTvVideoPath.copy);
    expect(androidTvInitialVideoPath(TelevisionDecoder.hardware, preferCopy: true),
        AndroidTvVideoPath.embed);
    expect(androidTvInitialVideoPath(TelevisionDecoder.software, preferCopy: true),
        AndroidTvVideoPath.software);
    expect(androidTvInitialVideoPath(TelevisionDecoder.optimized, preferCopy: true),
        AndroidTvVideoPath.embed);
  });

  test('Copy preference expires and rejects a future timestamp', () {
    const saved = 100000;
    final expired = saved + androidTvCopyPreferenceLifetime.inMilliseconds;
    expect(androidTvCopyPreferenceValid(null, nowMs: saved), isFalse);
    expect(androidTvCopyPreferenceValid(saved, nowMs: saved - 1), isFalse);
    expect(androidTvCopyPreferenceValid(saved, nowMs: saved), isTrue);
    expect(androidTvCopyPreferenceValid(saved, nowMs: expired - 1), isTrue);
    expect(androidTvCopyPreferenceValid(saved, nowMs: expired), isFalse);
  });

  test('learn only from actual Copy hardware output with GPU renderer', () {
    expect(androidTvCopyOutputConfirmed(hwdec: 'mediacodec-copy', vo: 'gpu'), isTrue);
    expect(androidTvCopyOutputConfirmed(hwdec: 'no', vo: 'gpu'), isFalse);
    expect(androidTvCopyOutputConfirmed(hwdec: 'mediacodec', vo: 'mediacodec_embed'), isFalse);
    expect(androidTvCopyOutputConfirmed(hwdec: 'mediacodec-copy', vo: ''), isFalse);
  });

  test('output frame dropping is scoped to Copy only', () {
    expect(androidTvFrameDropMode(AndroidTvVideoPath.copy, 'decoder'), 'vo');
    expect(androidTvFrameDropMode(AndroidTvVideoPath.embed, 'decoder'), 'decoder');
    expect(androidTvFrameDropMode(AndroidTvVideoPath.software, 'decoder'), 'decoder');
    expect(androidTvFrameDropMode(null, null), isNull);
  });

  test('TV decoder recovery is hardware-first and bounded', () {
    var path = androidTvInitialVideoPath(TelevisionDecoder.automatic);
    expect(path, AndroidTvVideoPath.embed);
    expect(path.hwdec, 'mediacodec');
    expect(path.vo, 'mediacodec_embed');
    path = path.next!;
    expect(path, AndroidTvVideoPath.copy);
    expect(path.hwdec, 'mediacodec-copy');
    expect(path.vo, 'gpu');
    path = path.next!;
    expect(path, AndroidTvVideoPath.software);
    expect(path.hwdec, 'no');
    expect(path.vo, 'gpu');
    expect(path.next, isNull);
  });

  test('explicit software starts without an embedded hardware surface', () {
    expect(androidTvInitialVideoPath(TelevisionDecoder.software),
        AndroidTvVideoPath.software);
    expect(androidTvInitialVideoPath(TelevisionDecoder.hardware),
        AndroidTvVideoPath.embed);
  });

  test('Haier Amlogic video failures trigger decoder recovery', () {
    for (final (level, prefix, message) in [
      ('error', 'ffmpeg',
          'amediacodec: android.media.MediaCodec\$CodecException: start failed'),
      ('error', 'ffmpeg/video',
          'hevc_mediacodec: Failed to start codec OMX.amlogic.hevc.decoder.awesome2'),
      ('error', 'vd', 'Could not open codec.'),
      ('fatal', 'vf', 'Cannot convert decoder/filter output to any format supported by the output.'),
      ('fatal', 'cplayer', 'Could not initialize video chain.'),
    ]) {
      expect(androidTvVideoFailureLog(level: level, prefix: prefix, text: message),
          isTrue, reason: message);
    }
  });

  test('unrelated errors and harmless warnings do not change video paths', () {
    for (final (level, prefix, message) in [
      ('error', 'ffmpeg/demuxer', 'Failed to open input'),
      ('error', 'ad', 'Could not open codec.'),
      ('error', 'media_kit', 'error: property not found _setProperty(osc, 1)'),
      ('warn', 'ffmpeg/video', 'MediaCodec failed to start codec'),
      ('error', 'dxva2-egl', 'Failed to create EGL surface'),
    ]) {
      expect(androidTvVideoFailureLog(level: level, prefix: prefix, text: message),
          isFalse, reason: message);
    }
  });
}
