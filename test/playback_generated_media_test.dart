import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:media_kit/media_kit.dart';

// Explicitly opt in on the review CI runner. The ordinary Flutter suite
// requires no system libmpv. No plugin import, provider or remote media is
// involved: both clear MP4 fixtures are generated inside this test.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final enabled = Platform.isLinux &&
      Platform.environment['DTV_LOCAL_MEDIA_KIT_TEST'] == '1';

  Future<void> waitFor(bool Function() predicate, String stage) async {
    final clock = Stopwatch()..start();
    while (!predicate()) {
      if (clock.elapsed > const Duration(seconds: 10)) {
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
      '-t', '$seconds', '-c:v', 'mpeg4', '-pix_fmt', 'yuv420p',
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
      await (platform as NativePlayer).setProperty('ao', 'null');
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
      );
      await active.pause();
      await waitFor(() => !active.state.playing, 'pause');
      await active.seek(const Duration(seconds: 2));
      await waitFor(
        () => (active.state.position.inMilliseconds - 2000).abs() < 350,
        'seek while paused',
      );
      await active.play();
      await waitFor(
        () => active.state.position >= const Duration(milliseconds: 2400),
        'resume after seek',
      );
      await active.stop();
      await open(active, second, 6);
      expect(active.state.position, lessThan(const Duration(seconds: 1)));
      await active.play();
      await waitFor(
        () => active.state.position >= const Duration(milliseconds: 500),
        'second episode progress',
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
