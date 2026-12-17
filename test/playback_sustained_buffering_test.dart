import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/playback_sustained_buffering.dart';

void main() {
  final start = DateTime(2026, 1, 1);
  bool sample(
    PlaybackSustainedBuffering detector, int second, int positionMs, {
    bool buffering = true,
    bool eligible = true,
    int aheadMs = 500,
    double rate = 1.0,
    int durationMs = 180000,
  }) => detector.observe(
    eligible: eligible,
    now: start.add(Duration(seconds: second)),
    position: Duration(milliseconds: positionMs),
    duration: Duration(milliseconds: durationMs),
    buffer: Duration(milliseconds: positionMs + aheadMs),
    buffering: buffering,
    rate: rate,
  );

  test('frequent trickle stalls trigger even with intermittent progress', () {
    final detector = PlaybackSustainedBuffering();
    for (var i = 0; i < 30; i++) {
      expect(sample(detector, i, 1000 + (i ~/ 5) * 1000,
          buffering: i % 5 != 0), isFalse);
    }
    expect(sample(detector, 30, 7000, buffering: false), isTrue);
  });

  test('normal playback and short buffer pauses do not trigger', () {
    final detector = PlaybackSustainedBuffering();
    for (var i = 0; i <= 90; i++) {
      expect(sample(detector, i, 1000 + i * 1000,
          buffering: i % 10 == 0), isFalse);
    }
    detector.reset();
    for (var i = 0; i <= 60; i++) {
      expect(sample(detector, i, 1000 + i * 800,
          buffering: i % 5 == 0), isFalse);
    }
  });

  test('pause, seek, rate change and interrupted sampling reset the window', () {
    final detector = PlaybackSustainedBuffering();
    for (var i = 0; i < 28; i++) {
      expect(sample(detector, i, 1000), isFalse);
    }
    expect(sample(detector, 28, 1000, eligible: false), isFalse);
    for (var i = 29; i < 55; i++) {
      expect(sample(detector, i, 1000), isFalse);
    }
    expect(sample(detector, 55, 50000), isFalse);
    for (var i = 56; i < 80; i++) {
      expect(sample(detector, i, 50000), isFalse);
    }
    expect(sample(detector, 80, 50000, rate: 1.5), isFalse);
    for (var i = 81; i < 107; i++) {
      expect(sample(detector, i, 50000, rate: 1.5), isFalse);
    }
    expect(sample(detector, 112, 50000, rate: 1.5), isFalse);
  });

  test('substantial or unknown buffer and near-completion are excluded', () {
    final detector = PlaybackSustainedBuffering();
    for (var i = 0; i < 60; i++) {
      expect(sample(detector, i, 1000, aheadMs: 8000), isFalse);
    }
    detector.reset();
    for (var i = 0; i < 60; i++) {
      expect(sample(detector, i, 1000, aheadMs: -1000), isFalse);
    }
    detector.reset();
    for (var i = 0; i < 60; i++) {
      expect(sample(detector, i, 179000), isFalse);
    }
  });

  test('lower quality uses advertised choices and preserves explicit preference', () {
    const plan = PlaybackPlan(
      url: 'https://media.test/episode.mp4',
      quality: 1080,
      qualities: [1080, 480, 720, 900],
    );
    expect(lowerBufferRecoveryQuality(plan, requestedQuality: 0), 720);
    expect(lowerBufferRecoveryQuality(plan, requestedQuality: 1080), isNull);
    expect(lowerBufferRecoveryQuality(
      const PlaybackPlan(url: 'https://media.test/episode.mp4', quality: 1080),
      requestedQuality: 0,
    ), isNull);
  });

  test('starved host registry records, matches by host and expires', () {
    var now = DateTime(2026, 12, 17, 19, 0);
    final registry = HongguoStarvedHosts(now: () => now);
    registry.record('https://slow-cdn.example.net/path/episode.mp4?token=x');
    expect(registry.isStarved('https://slow-cdn.example.net/other.mp4'), isTrue);
    expect(registry.isStarved('https://fast-cdn.example.net/episode.mp4'), isFalse);
    expect(registry.isStarved('not a url'), isFalse);
    now = now.add(HongguoStarvedHosts.ttl + const Duration(seconds: 1));
    expect(registry.isStarved('https://slow-cdn.example.net/episode.mp4'), isFalse);
  });
}
