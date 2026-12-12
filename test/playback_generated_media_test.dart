import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:media_kit/media_kit.dart';

// Explicitly opt in on the review CI runner. The ordinary Flutter suite
// requires no system libmpv. No plugin import, provider or remote media is
// involved: both clear MP4 fixtures are generated inside this test.
// Headless CI success does not validate the packaged Windows app, its video
// output, or audio devices. Use the review-branch Windows portable build
// ([windows-test] commit marker) for those separate manual checks.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final enabled = Platform.isLinux &&
      Platform.environment['DTV_LOCAL_MEDIA_KIT_TEST'] == '1';

  Future<void> waitFor(
    bool Function() predicate,
    String stage, {
    Player? player,
  }) async {
    final clock = Stopwatch()..start();
    while (!predicate()) {
      if (clock.elapsed > const Duration(seconds: 10)) {
        if (player != null) {
          final native = player.platform as NativePlayer;
          for (final name in [
            'pause', 'idle-active', 'eof-reached', 'time-pos',
            'vid', 'aid', 'vo', 'ao', 'speed',
          ]) {
            try {
              final value = await native.getProperty(name).timeout(
                const Duration(seconds: 1),
              );
              print('DTV_LOCAL_MEDIA_STATE: $name=$value');
            } catch (_) {
              print('DTV_LOCAL_MEDIA_STATE: $name=unavailable');
            }
          }
          print('DTV_LOCAL_MEDIA_STATE: position=${player.state.position.inMilliseconds} '
              'duration=${player.state.duration.inMilliseconds} '
              'playing=${player.state.playing}');
        }
        fail('Generated playback timed out: $stage');
      }
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
  }

  Future<PlaybackPlan> generate(
    Directory directory,
    String name,
    int seconds,
    String color,
  ) async {
    final file = File('${directory.path}/$name.mp4');
    final result = await Process.run('ffmpeg', [
      '-hide_banner', '-loglevel', 'error', '-y',
      '-f', 'lavfi', '-i', 'color=c=$color:s=160x120:r=25',
      '-f', 'lavfi', '-i', 'sine=frequency=440:sample_rate=48000',
      '-t', '$seconds', '-c:v', 'mpeg4', '-pix_fmt', 'yuv420p',
      '-c:a', 'aac',
      file.path,
    ]).timeout(const Duration(seconds: 30));
    if (result.exitCode != 0 || !await file.exists()) {
      fail('Could not generate local playback fixture');
    }
    return PlaybackPlan.fromJson({
      'url': file.uri.toString(),
      'local': true,
      'session': name,
    });
  }

  Future<Player> makePlayer() async {
    final player = Player(
      configuration: const PlayerConfiguration(
        vo: 'null',
        muted: true,
        logLevel: MPVLogLevel.error,
      ),
    );
    try {
      final platform = player.platform;
      expect(platform, isA<NativePlayer>());
      final native = platform as NativePlayer;
      // No VideoController is attached in this headless test. Select
      // both synthetic tracks explicitly and use null output devices.
      await native.setProperty('vo', 'null');
      await native.setProperty('ao', 'null');
      await native.setProperty('vid', 'auto');
      await native.setProperty('aid', 'auto');
      return player;
    } catch (_) {
      await player.dispose();
      rethrow;
    }
  }

  Future<void> open(Player player, PlaybackPlan plan, int seconds) async {
    expect(plan.local, isTrue);
    expect(Uri.parse(plan.url).scheme, 'file');
    expect(plan.decryptionKey, isEmpty);
    await player.open(
      Media(plan.url, httpHeaders: plan.headers),
      play: false,
    ).timeout(const Duration(seconds: 15));
    await waitFor(
      () => (player.state.duration.inMilliseconds - seconds * 1000).abs() < 250,
      'fixture duration $seconds',
      player: player,
    );
    await waitFor(() => !player.state.playing, 'paused on open');
  }

  test('real media_kit local playback pause seek switch and recreate', () async {
    MediaKit.ensureInitialized();
    final dir = await Directory.systemTemp.createTemp('dtv-local-media-');
    Player? player;
    try {
      final first = await generate(dir, 'episode-one', 4, 'red');
      final second = await generate(dir, 'episode-two', 6, 'blue');
      player = await makePlayer();
      final active = player;
      await open(active, first, 4);
      await active.play();
      await waitFor(
        () => active.state.position >= const Duration(milliseconds: 500),
        'first episode progress',
        player: active,
      );
      await active.pause();
      await waitFor(() => !active.state.playing, 'pause', player: active);
      await active.seek(const Duration(seconds: 2));
      await waitFor(
        () => (active.state.position.inMilliseconds - 2000).abs() < 350,
        'seek while paused',
        player: active,
      );
      await active.play();
      await waitFor(
        () => active.state.position >= const Duration(milliseconds: 2400),
        'resume after seek',
        player: active,
      );
      await active.stop();
      await open(active, second, 6);
      expect(active.state.position, lessThan(const Duration(seconds: 1)));
      await active.play();
      await waitFor(
        () => active.state.position >= const Duration(milliseconds: 500),
        'second episode progress',
        player: active,
      );
      await active.stop();
      await active.dispose();
      player = null;
      player = await makePlayer();
      final recreated = player;
      await open(recreated, first, 4);
      await recreated.play();
      await waitFor(
        () => recreated.state.position >= const Duration(milliseconds: 500),
        'recreated player progress',
        player: recreated,
      );
      await recreated.stop();
      // A success marker only after all native playback checks completed.
      print('DTV_FLUTTER_LOCAL_MEDIA: play pause seek resume switch recreate');
    } finally {
      try {
        await player?.dispose();
      } finally {
        await dir.delete(recursive: true);
      }
    }
  }, skip: !enabled, timeout: const Timeout(Duration(minutes: 3)));
}
