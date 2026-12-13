import 'dart:io';

import 'package:hgtv/diary_service.dart';
import 'package:hgtv/playback_diagnostics.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('generated fixture keys are redacted from MPV diagnostics', () {
    const key = '00112233445566778899aabbccddeeff';
    const token = '1234567890abcdef1234567890abcdef1234567890abcdef';
    final message = playbackDiagnosticLogText(
      'demuxer-lavf-o=decryption_key=$key '
      'http://127.0.0.1:51037/$token/media.mp4',
    );
    expect(message, contains('[redacted-id]'));
    expect(message, contains('media.mp4'));
    expect(message, isNot(contains(key)));
    expect(message, isNot(contains(token)));
    expect(playbackDiagnosticError('fixture failure $key'), isNot(contains(key)));
  });

  test('Windows startup rendering hint never overrides an explicit choice', () {
    expect(windowsSoftwareRenderingForStartup(savedPreference: null, previousStartupEglFailure: false), isFalse);
    expect(windowsSoftwareRenderingForStartup(savedPreference: null, previousStartupEglFailure: true), isTrue);
    expect(windowsSoftwareRenderingForStartup(savedPreference: false, previousStartupEglFailure: true), isFalse);
    expect(windowsSoftwareRenderingForStartup(savedPreference: true, previousStartupEglFailure: false), isTrue);
  });

  test('MPV sync and frame-drop policy matches official 1.0.1 defaults', () {
    expect(playbackVideoSyncModeFor(android: true), 'audio');
    expect(
      playbackAfrApplies(android: true, television: true, currentHz: 144),
      isTrue,
    );
    // ONN 60Hz TV and Beelink non-TV never enter the AFR path.
    expect(
      playbackAfrApplies(android: true, television: true, currentHz: 60),
      isFalse,
    );
    expect(
      playbackAfrApplies(android: true, television: false, currentHz: 144),
      isFalse,
    );
    expect(playbackVideoSyncModeFor(android: false), isNull);
    expect(
      playbackFrameDropModeFor(android: true, television: true),
      'decoder',
    );
    expect(
      playbackFrameDropModeFor(android: true, television: false),
      'vo',
    );
    expect(
      playbackFrameDropModeFor(android: false, television: false),
      isNull,
    );
  });

  test('AFR checks advertised high-refresh modes, not just active mode', () {
    expect(
      playbackAfrApplies(android: true, television: true, currentHz: 60.0000038,
          supportedHz: const [50, 60, 100, 120, 144]),
      isTrue,
    );
    expect(
      playbackAfrApplies(android: true, television: true, currentHz: 60.0000038,
          supportedHz: const [59.94, 60.0000038]),
      isFalse,
    );
    expect(
      playbackAfrApplies(android: true, television: false, currentHz: 60,
          supportedHz: const [60, 120]),
      isFalse,
    );
    expect(
      playbackAfrTargetHz(fps: 25, currentHz: 60, supportedHz: const [50, 60, 100, 120]),
      50,
    );
  });

  test('AFR picks smallest integer-multiple refresh rate only if needed', () {
    const tcl = [50.0, 60.0, 100.0, 120.0, 144.0];
    expect(
      playbackAfrTargetHz(fps: 30, supportedHz: tcl, currentHz: 144),
      60,
    );
    expect(
      playbackAfrTargetHz(fps: 25, supportedHz: tcl, currentHz: 144),
      50,
    );
    expect(
      playbackAfrTargetHz(fps: 24, supportedHz: tcl, currentHz: 144),
      isNull,
    );
    expect(
      playbackAfrTargetHz(fps: 24, supportedHz: tcl, currentHz: 60),
      120,
    );
    // Already a multiple: no switch (ONN 60Hz playing 30fps).
    expect(
      playbackAfrTargetHz(fps: 30, supportedHz: [60.0], currentHz: 60),
      isNull,
    );
    expect(
      playbackAfrTargetHz(fps: 0, supportedHz: tcl, currentHz: 144),
      isNull,
    );
    expect(
      playbackAfrTargetHz(fps: 30, supportedHz: [144.0], currentHz: 144),
      isNull,
    );
  });

  test('ExoPlayer buffer headroom is measured without changing cache policy', () {
    expect(
      playbackBufferedAheadMilliseconds(
        position: const Duration(seconds: 8),
        bufferedEnd: const Duration(seconds: 11),
      ),
      3000,
    );
    expect(
      playbackBufferedAheadMilliseconds(
        position: const Duration(seconds: 8),
        bufferedEnd: null,
      ),
      isNull,
    );
    expect(
      playbackBufferedAheadMilliseconds(
        position: const Duration(seconds: 8),
        bufferedEnd: const Duration(seconds: 7),
      ),
      -1000,
    );
  });

  test('expected playback progress follows elapsed time and playback rate', () {
    expect(
      playbackExpectedPositionDeltaMilliseconds(
        elapsed: const Duration(seconds: 2),
        rate: 1.25,
      ),
      2500,
    );
    expect(
      playbackExpectedPositionDeltaMilliseconds(
        elapsed: const Duration(seconds: 2),
        rate: 0,
      ),
      isNull,
    );
    expect(
      playbackExpectedPositionDeltaMilliseconds(
        elapsed: const Duration(seconds: 2),
        rate: double.nan,
      ),
      isNull,
    );
  });

  test('PlaybackVolumeMemory preserves mute and the latest slider value', () async {
    final saved = <double>[];
    final memory = PlaybackVolumeMemory(
      initial: 42,
      debounce: const Duration(days: 1),
      save: (value) async => saved.add(value),
    );
    memory.remember(0);
    expect(memory.value, 0);
    memory.flush();
    await Future<void>.delayed(Duration.zero);
    expect(saved, [0]);
    memory.remember(25);
    memory.remember(38);
    expect(memory.value, 38);
    memory.dispose();
    await Future<void>.delayed(Duration.zero);
    expect(saved, [0, 38]);
  });

  test('localhost session, credentials and query never enter playback logs', () {
    const token = '0123456789abcdef0123456789abcdef0123456789abcdef';
    final safe = playbackDiagnosticUrl(
      'http://user:password@127.0.0.1:51037/$token/media.m3u8?token=secret#private',
    );
    expect(safe, contains('id=${playbackDiagnosticId(token)}'));
    expect(safe, contains('media.m3u8'));
    for (final secret in [token, 'user', 'password', 'secret', 'private']) {
      expect(safe, isNot(contains(secret)));
    }
    final error = playbackDiagnosticError(
      'failed https://user:password@cdn.test/media.ts?token=secret authorization: Bearer private',
    );
    expect(error, contains('cdn.test/media.ts'));
    expect(error, isNot(contains('secret')));
    expect(error, isNot(contains('private')));
    expect(playbackDiagnosticUrl('file:///private/local.mp4'), '[local-file]');
  });

  test('mpv logs are filtered and redacted for playback diagnosis', () {
    expect(
      playbackDiagnosticLogRelevant(
        level: 'info',
        prefix: 'ffmpeg/demuxer',
        text: 'Opening http://127.0.0.1:51037/media.m3u8',
      ),
      isTrue,
    );
    expect(
      playbackDiagnosticLogRelevant(
        level: 'info',
        prefix: 'statusline',
        text: 'AV: 00:00:01',
      ),
      isFalse,
    );
    final text = playbackDiagnosticLogText(
      'Failed http://127.0.0.1:51037/0123456789abcdef0123456789abcdef0123456789abcdef/media.m3u8?token=secret authorization: Bearer private',
    );
    expect(text, contains('127.0.0.1:51037/[id='));
    expect(text, contains('media.m3u8'));
    expect(text, isNot(contains('0123456789abcdef')));
    expect(text, isNot(contains('secret')));
    expect(text, isNot(contains('private')));
  });

  test('windows dxva2-egl probe failure is not general diagnostic noise', () {
    // libmpv probes hwdec interop backends at render-context creation;
    // this error appears before media on some ANGLE/driver combinations
    // while d3d11va-copy playback works. The dedicated Windows handler
    // records it once; the general log must not repeat it as an error.
    expect(
      windowsEglProbeFailureLog(
        prefix: 'libmpv_render/dxva2-egl',
        text: 'Failed to create EGL surface',
      ),
      isTrue,
    );
    expect(
      playbackDiagnosticLogRelevant(
        level: 'error',
        prefix: 'libmpv_render/dxva2-egl',
        text: 'Failed to create EGL surface',
      ),
      isFalse,
    );
    // Other EGL/render errors stay visible.
    expect(
      playbackDiagnosticLogRelevant(
        level: 'error',
        prefix: 'libmpv_render',
        text: 'Failed to create EGL context',
      ),
      isTrue,
    );
    expect(
      windowsEglProbeFailureLog(
        prefix: 'ffmpeg/video',
        text: 'Failed to create EGL surface',
      ),
      isFalse,
    );
  });

  test('warning-level source and MPV diagnostics are not classified as errors', () {
    const samples = [
      '[MPV] level=warn prefix=lavf text=Failed to create file cache.',
      '{"level":"warn","event":"stream.host_cooldown","message":"reason=timeout"}',
      '{"level":"warning","event":"source.health","message":"temporary catalog warning"}',
    ];
    for (final sample in samples) {
      expect(
        DiaryService.matchesFilter(sample, 'errors'),
        isFalse,
        reason: sample,
      );
    }
    expect(
      DiaryService.matchesFilter(
        '[Play] flow_error generation=3 error=HTTP 403',
        'errors',
      ),
      isTrue,
    );
    expect(
      DiaryService.matchesFilter(
        '{"level":"error","event":"playback.route_refresh","message":"state=failed"}',
        'errors',
      ),
      isTrue,
    );
  });

  test('fatal MPV demuxer failures trigger fast route recovery', () {
    for (final sample in [
      (
        level: 'error',
        prefix: 'ffmpeg/demuxer',
        text: 'failed to read the initialization vector; Hit EOF while reading senc',
      ),
      (
        level: 'error',
        prefix: 'ffmpeg/demuxer',
        text: 'stream 1, offset 0x3277e: partial file',
      ),
      (
        level: 'error',
        prefix: 'stream',
        text: 'Failed to open http://127.0.0.1:35309/media.mp4',
      ),
      (
        level: 'error',
        prefix: 'lavf',
        text: 'avformat_open_input() failed',
      ),
    ]) {
      expect(
        playbackDiagnosticLogRequiresRecovery(
          level: sample.level,
          prefix: sample.prefix,
          text: sample.text,
        ),
        isTrue,
        reason: sample.text,
      );
    }
  });

  test('benign MPV property errors do not force route switching', () {
    expect(
      playbackDiagnosticLogRequiresRecovery(
        level: 'error',
        prefix: 'ffmpeg/demuxer',
        text: 'mov,mp4: error reading header',
      ),
      isFalse,
      reason: 'a generic header message can precede a successful first frame',
    );
    expect(
      playbackDiagnosticLogRequiresRecovery(
        level: 'error',
        prefix: 'lavf',
        text: 'avformat_open_input() failed',
      ),
      isTrue,
      reason: 'an explicit libavformat open failure should switch routes immediately',
    );
    expect(
      playbackDiagnosticLogRequiresRecovery(
        level: 'error',
        prefix: 'media_kit',
        text: 'property not found _setProperty(osc, 1)',
      ),
      isFalse,
    );
    expect(
      playbackDiagnosticLogRequiresRecovery(
        level: 'warn',
        prefix: 'ffmpeg/demuxer',
        text: 'error reading header',
      ),
      isFalse,
    );
    expect(
      playbackDiagnosticLogRequiresRecovery(
        level: 'error',
        prefix: 'vd',
        text: 'hardware decoder property rejected',
      ),
      isFalse,
    );
  });

  test('cache creation and unsupported OSC property errors are diagnostic only', () {
    const samples = [
      (level: 'error', prefix: 'lavf', text: 'Failed to create file cache.'),
      (level: 'error', prefix: 'media_kit', text: 'property not found _setProperty(osc, 1)'),
    ];
    for (final sample in samples) {
      expect(
        playbackDiagnosticLogRelevant(
          level: sample.level,
          prefix: sample.prefix,
          text: sample.text,
        ),
        isTrue,
      );
      expect(
        playbackDiagnosticLogRequiresRecovery(
          level: sample.level,
          prefix: sample.prefix,
          text: sample.text,
        ),
        isFalse,
        reason: 'A diagnostic warning alone must not trigger unnecessary source switching.',
      );
    }
  });

  test('mpv warning and network keywords are relevant', () {
    expect(
      playbackDiagnosticLogRelevant(
        level: 'warn',
        prefix: 'cplayer',
        text: 'failed to open stream',
      ),
      isTrue,
    );
    expect(
      playbackDiagnosticLogRelevant(
        level: 'info',
        prefix: 'cache',
        text: 'EOF reached',
      ),
      isTrue,
    );
  });

  test(
    'diary copies bounded native stream events and skips partial records',
    () async {
      final directory = await Directory.systemTemp.createTemp('stream-diary-');
      addTearDown(() async {
        DiaryService.nativeLogPath = null;
        DiaryService.clear();
        await directory.delete(recursive: true);
      });
      final file = File('${directory.path}/app.log');
      DiaryService.nativeLogPath = file.path;
      await file.writeAsString(
        '{"event":"stream.session_cancel","message":"reason=release"}\n',
      );
      await file.rename('${file.path}.1');
      await file.writeAsString(
        '${'x' * (128 * 1024)}\n'
        '{"event":"catalog.other","message":"not a playback event"}\n'
        '{"event":"playback.route_probe","host":"cdn.example.test","message":"state=failed error=probe_budget"}\n'
        '{"event":"playback.route_refresh","host":"cdn.example.test","message":"state=success failed_routes=3"}\n'
        '{"event":"stream.local_response","httpStatus":200}\n'
        '{"event":"stream.incomplete"',
      );
      await DiaryService.refreshNativeLogs();
      expect(DiaryService.fullText, contains('stream.session_cancel'));
      expect(DiaryService.fullText, contains('stream.local_response'));
      expect(DiaryService.fullText, contains('playback.route_probe'));
      expect(DiaryService.fullText, contains('playback.route_refresh'));
      expect(DiaryService.fullText, isNot(contains('catalog.other')));
      expect(DiaryService.fullText, isNot(contains('stream.incomplete')));
      expect(DiaryService.entries.last, contains('stream.local_response'));
    },
  );
  test('frame pacing diagnostic counter deltas handle baselines and resets', () {
    expect(playbackDiagnosticCounterDelta('4', null), 'baseline');
    expect(playbackDiagnosticCounterDelta('7', 4), '+3');
    expect(playbackDiagnosticCounterDelta('7', 7), '+0');
    expect(playbackDiagnosticCounterDelta('0', 7), 'reset');
    expect(playbackDiagnosticCounterDelta('n/a', 7), 'n/a');
  });

  test('MPV frame pacing diagnostics are low overhead and include key signals', () {
    expect(playbackFramePacingSampleInterval, const Duration(seconds: 5));
    expect(playbackFramePacingProperties, contains('hwdec-current'));
    expect(playbackFramePacingProperties, contains('current-vo'));
    expect(playbackFramePacingProperties, contains('decoder-frame-drop-count'));
    expect(playbackFramePacingProperties, contains('vo-delayed-frame-count'));
    expect(playbackFramePacingProperties, contains('demuxer-cache-duration'));
    expect(playbackFramePacingProperties, isNot(contains('total-avsync-change')));
    expect(playbackFramePacingProperties, isNot(contains('vsync-ratio')));
  });

}
