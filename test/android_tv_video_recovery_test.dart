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

  test('decoder and output dropping is scoped to fallback paths', () {
    expect(androidTvFrameDropMode(AndroidTvVideoPath.copy, 'decoder'), 'decoder+vo');
    expect(androidTvFrameDropMode(AndroidTvVideoPath.embed, 'decoder'), 'decoder');
    expect(androidTvFrameDropMode(AndroidTvVideoPath.software, 'decoder'), 'decoder+vo');
    expect(androidTvFrameDropMode(null, null), isNull);
  });

  test('old first-frame-only Copy preference is invalidated', () {
    expect(androidTvCopyPreferenceKey, 'androidTvCopyConfirmedAtMsV2');
  });

  test('Haier Copy drift triggers fallback despite ample buffer and output', () {
    final guard = AndroidTvFallbackSyncGuard();
    expect(guard.observe(eligible: true, avsync: 3.547945,
        positionDeltaMs: 3800, expectedDeltaMs: 5000), isFalse);
    expect(guard.stable, isFalse);
    expect(guard.observe(eligible: true, avsync: 7.124699,
        positionDeltaMs: 3800, expectedDeltaMs: 5000), isTrue);
    expect(guard.stable, isFalse);
  });

  test('Copy is learned only after three healthy full-speed intervals', () {
    final guard = AndroidTvFallbackSyncGuard();
    for (var i = 0; i < 3; i++) {
      expect(guard.observe(eligible: true, avsync: 0.06,
          positionDeltaMs: 4950, expectedDeltaMs: 5000), isFalse);
      expect(guard.stable, i == 2);
    }
    expect(guard.observe(eligible: true, avsync: 0.03,
        positionDeltaMs: 3800, expectedDeltaMs: 5000), isFalse);
    expect(guard.stable, isFalse);
  });

  test('buffering, seek jumps, missing properties and pause break drift streak', () {
    final guard = AndroidTvFallbackSyncGuard();
    bool sample({bool eligible = true, double? avsync = 2.0,
        int? delta = 3600, int? expected = 5000}) =>
        guard.observe(eligible: eligible, avsync: avsync,
            positionDeltaMs: delta, expectedDeltaMs: expected);
    expect(sample(), isFalse);
    expect(sample(eligible: false), isFalse);
    expect(sample(), isFalse);
    expect(sample(delta: 30000), isFalse);
    expect(sample(), isFalse);
    expect(sample(avsync: null), isFalse);
    expect(sample(), isFalse);
    expect(sample(expected: 20000), isFalse);
    expect(sample(), isFalse);
    guard.reset();
    expect(sample(), isFalse);
    expect(sample(), isTrue);
  });

  test('constrained software uses a static blur and avoids double texture sampling', () {
    AndroidTvBlurMode mode(AndroidTvVideoPath? path, {
      bool constrained = true, bool lowMemory = false, bool suppressed = false,
    }) => androidTvBlurMode(path, constrained: constrained,
        lowMemory: lowMemory, performanceSuppressed: suppressed);
    expect(mode(AndroidTvVideoPath.software), AndroidTvBlurMode.poster);
    expect(mode(AndroidTvVideoPath.copy), AndroidTvBlurMode.disabled);
    expect(mode(AndroidTvVideoPath.embed), AndroidTvBlurMode.normal);
    expect(mode(null), AndroidTvBlurMode.normal);
    expect(mode(AndroidTvVideoPath.software, constrained: false), AndroidTvBlurMode.normal);
    expect(mode(AndroidTvVideoPath.copy, constrained: false), AndroidTvBlurMode.normal);
    expect(mode(AndroidTvVideoPath.software, lowMemory: true), AndroidTvBlurMode.disabled);
    expect(mode(AndroidTvVideoPath.software, suppressed: true), AndroidTvBlurMode.disabled);
  });

  test('learned software is source scoped, expires, and respects manual hardware', () {
    expect(androidTvSoftwarePreferenceKey('hongguo'),
        isNot(androidTvSoftwarePreferenceKey('duoduo')));
    const saved = 10000;
    expect(androidTvSoftwarePreferenceValid(saved, nowMs: saved), isTrue);
    expect(androidTvSoftwarePreferenceValid(saved, nowMs: saved - 1), isFalse);
    expect(androidTvSoftwarePreferenceValid(saved, nowMs:
        saved + androidTvSoftwarePreferenceLifetime.inMilliseconds), isFalse);
    expect(androidTvInitialVideoPath(TelevisionDecoder.automatic,
        preferCopy: true, preferSoftware: true), AndroidTvVideoPath.software);
    expect(androidTvInitialVideoPath(TelevisionDecoder.hardware,
        preferSoftware: true), AndroidTvVideoPath.embed);
    expect(androidTvInitialVideoPath(TelevisionDecoder.optimized,
        preferSoftware: true), AndroidTvVideoPath.embed);
    expect(androidTvSoftwareOutputConfirmed(hwdec: 'no', vo: 'gpu'), isTrue);
    expect(androidTvSoftwareOutputConfirmed(hwdec: 'mediacodec-copy', vo: 'gpu'), isFalse);
  });

  test('light blur stays on for stable Haier samples but stops on sustained trouble', () {
    final guard = AndroidTvBlurPerformanceGuard();
    bool sample({double avsync = .035, int delta = 4980, int dropped = 4,
        bool eligible = true}) =>
        guard.observe(eligible: eligible, avsync: avsync,
            positionDeltaMs: delta, expectedDeltaMs: 5000,
            droppedFrames: dropped, fps: 25);
    expect(sample(), isFalse);
    expect(sample(dropped: 19), isFalse);
    expect(sample(avsync: .4), isFalse);
    expect(sample(), isFalse);
    expect(sample(dropped: 40), isFalse);
    expect(sample(eligible: false), isFalse);
    expect(sample(delta: 3800), isFalse);
    expect(sample(delta: 3800), isTrue);
  });

  test('native SurfaceView is manual candidate-only and falls back to Embed', () {
    expect(AndroidTvVideoPath.nativeSurface.hwdec, 'mediacodec');
    expect(AndroidTvVideoPath.nativeSurface.vo, 'mediacodec_embed');
    expect(AndroidTvVideoPath.nativeSurface.next, AndroidTvVideoPath.embed);
    expect(androidTvNativeSurfaceOutputConfirmed(hwdec: 'mediacodec', vo: 'mediacodec_embed'), isTrue);
    expect(androidTvNativeSurfaceOutputConfirmed(hwdec: 'no', vo: 'gpu'), isFalse);
    bool allowed({bool candidate = true, bool android = true, bool tv = true,
        bool emulator = false, bool mpv = true, bool custom = false}) =>
        androidTvNativeSurfaceAllowed(candidateBuild: candidate, android: android,
            television: tv, emulator: emulator, mpv: mpv, customPlayer: custom);
    expect(allowed(), isTrue);
    expect(allowed(candidate: false), isFalse);
    expect(allowed(android: false), isFalse);
    expect(allowed(tv: false), isFalse);
    expect(allowed(emulator: true), isFalse);
    expect(allowed(mpv: false), isFalse);
    expect(allowed(custom: true), isFalse);
    for (final decoder in TelevisionDecoder.values) {
      expect(androidTvInitialVideoPath(decoder), isNot(AndroidTvVideoPath.nativeSurface));
      expect(androidTvInitialVideoPath(decoder, preferCopy: true, preferSoftware: true),
          isNot(AndroidTvVideoPath.nativeSurface));
    }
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
