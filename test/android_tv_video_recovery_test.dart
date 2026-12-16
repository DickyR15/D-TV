import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/android_tv_video_recovery.dart';
import 'package:hgtv/playback_preferences.dart';

void main() {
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
