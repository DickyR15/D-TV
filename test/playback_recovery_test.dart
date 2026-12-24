import 'package:hgtv/models.dart';
import 'package:hgtv/playback_recovery.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('manual restart discards the failed seek; ordinary retry resumes', () {
    expect(playbackRetryPosition(42.5), 42.5);
    expect(playbackRetryPosition(42.5, fromBeginning: true), 0.0);
    expect(playbackRetryPosition(0, fromBeginning: true), 0.0);
  });

  test('unverified public media does not inherit full episode resume', () {
    final clip = PlaybackPlan.fromJson({
      'url': 'https://media.test/clip.mp4',
      'fullEpisodeUnverified': true,
    });
    final ordinary = PlaybackPlan.fromJson({
      'url': 'https://media.test/episode.mp4',
    });
    expect(clip.fullEpisodeUnverified, isTrue);
    expect(ordinary.fullEpisodeUnverified, isFalse);
    expect(playbackInitialPosition(clip, 42.5), 0.0);
    expect(playbackInitialPosition(ordinary, 42.5), 42.5);
  });

  test('unknown-duration completion is valid after playback has progressed', () {
    expect(
      playbackCompletionNeedsRecovery(
        duration: Duration.zero,
        position: Duration.zero,
      ),
      isTrue,
    );
    expect(
      playbackCompletionNeedsRecovery(
        duration: Duration.zero,
        position: const Duration(seconds: 12),
      ),
      isFalse,
    );
    expect(
      playbackCompletionNeedsRecovery(
        duration: const Duration(seconds: 100),
        position: const Duration(seconds: 97),
      ),
      isTrue,
    );
    expect(
      playbackCompletionNeedsRecovery(
        duration: const Duration(seconds: 100),
        position: const Duration(seconds: 99),
      ),
      isFalse,
    );
  });

  PlaybackPlan route(int index, {int count = 3}) => PlaybackPlan(
    url: 'https://media.test/$index.mp4',
    session: 'session-$index',
    routeIndex: index,
    routeCount: count,
  );

  test('refreshes a failed route list once before recreating the player', () {
    final recovery = PlaybackRecovery();
    for (var i = 0; i < 9; i++) {
      expect(
        recovery.next(route(i, count: 10)),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(recovery.next(route(9, count: 10)), PlaybackRecoveryAction.refresh);

    // The refreshed URL list gets its own bounded pass.
    for (var i = 0; i < 9; i++) {
      expect(
        recovery.next(route(i, count: 10)),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(
      recovery.next(route(9, count: 10)),
      PlaybackRecoveryAction.recreatePlayer,
    );

    // After one player replacement, a second refresh is allowed, but stop
    // remains the terminal state when a second route list is exhausted.
    final replacement = PlaybackRecovery();
    for (var i = 0; i < 9; i++) {
      expect(
        replacement.next(route(i, count: 10)),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(
      replacement.next(route(9, count: 10), allowPlayerRecreate: false),
      PlaybackRecoveryAction.refresh,
    );
    for (var i = 0; i < 9; i++) {
      expect(
        replacement.next(route(i, count: 10), allowPlayerRecreate: false),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(
      replacement.next(route(9, count: 10), allowPlayerRecreate: false),
      PlaybackRecoveryAction.stop,
    );
  });

  test('Android Red Fruit route policy limits each pass to two alternatives', () {
    final recovery = PlaybackRecovery();
    for (var i = 0; i < PlaybackRecovery.androidMaxAlternativeAttempts; i++) {
      expect(
        recovery.next(
          route(i, count: 8),
          allowPlayerRecreate: false,
          alternativeAttemptLimit: PlaybackRecovery.androidMaxAlternativeAttempts,
        ),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(
      recovery.next(
        route(2, count: 8),
        allowPlayerRecreate: false,
        alternativeAttemptLimit: PlaybackRecovery.androidMaxAlternativeAttempts,
      ),
      PlaybackRecoveryAction.refresh,
    );
    for (var i = 0; i < PlaybackRecovery.androidMaxAlternativeAttempts; i++) {
      expect(
        recovery.next(
          route(i, count: 8),
          allowPlayerRecreate: false,
          alternativeAttemptLimit: PlaybackRecovery.androidMaxAlternativeAttempts,
        ),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(
      recovery.next(
        route(2, count: 8),
        allowPlayerRecreate: false,
        alternativeAttemptLimit: PlaybackRecovery.androidMaxAlternativeAttempts,
      ),
      PlaybackRecoveryAction.stop,
    );
  });

  test('one-route sources force one fresh URL before terminal recovery', () {
    final recovery = PlaybackRecovery();
    expect(
      recovery.next(route(0, count: 1)),
      PlaybackRecoveryAction.refresh,
    );
    expect(
      recovery.next(route(0, count: 1)),
      PlaybackRecoveryAction.recreatePlayer,
    );

    final replacement = PlaybackRecovery();
    expect(
      replacement.next(route(0, count: 1), allowPlayerRecreate: false),
      PlaybackRecoveryAction.refresh,
    );
    expect(
      replacement.next(route(0, count: 1), allowPlayerRecreate: false),
      PlaybackRecoveryAction.stop,
    );
  });

  test('sustained buffering permits one opt-in lower quality attempt', () {
    final recovery = PlaybackRecovery();
    final only = route(0, count: 1);
    PlaybackRecoveryAction next() => recovery.next(
      only,
      allowPlayerRecreate: false,
      allowLowerQuality: true,
    );
    expect(next(), PlaybackRecoveryAction.refresh);
    expect(next(), PlaybackRecoveryAction.lowerQuality);
    expect(next(), PlaybackRecoveryAction.stop);
    recovery.reset();
    expect(next(), PlaybackRecoveryAction.refresh);
    expect(next(), PlaybackRecoveryAction.lowerQuality);
    expect(next(), PlaybackRecoveryAction.stop);
  });

  test('large route lists get at most twelve attempts per resolution', () {
    final recovery = PlaybackRecovery();
    for (var i = 0; i < PlaybackRecovery.maxAlternativeAttempts; i++) {
      expect(
        recovery.next(route(i, count: 100)),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(recovery.next(route(12, count: 100)), PlaybackRecoveryAction.refresh);
    for (var i = 0; i < PlaybackRecovery.maxAlternativeAttempts; i++) {
      expect(
        recovery.next(route(i, count: 100)),
        PlaybackRecoveryAction.alternative,
      );
    }
    expect(
      recovery.next(route(12, count: 100)),
      PlaybackRecoveryAction.recreatePlayer,
    );
    expect(
      recovery.next(
        route(12, count: 100),
        allowPlayerRecreate: false,
      ),
      PlaybackRecoveryAction.stop,
    );
  });

  test('recovery continues beyond 45 seconds but remains bounded at three minutes', () {
    final start = DateTime(2026, 10, 25, 12);
    var now = start;
    final recovery = PlaybackRecovery(now: () => now);
    final plan = route(0, count: 20);

    expect(recovery.next(plan), PlaybackRecoveryAction.alternative);
    now = start.add(const Duration(seconds: 30));
    expect(recovery.next(plan), PlaybackRecoveryAction.alternative);
    now = start.add(const Duration(seconds: 46));
    // The previous 45-second limit stopped before all candidate routes ran.
    expect(recovery.next(plan), PlaybackRecoveryAction.alternative);
    now = start.add(PlaybackRecovery.maxRecoveryDuration);
    expect(recovery.next(plan), PlaybackRecoveryAction.stop);

    recovery.reset();
    expect(recovery.next(plan), PlaybackRecoveryAction.alternative);
  });

  test(
    'a stalled foreground stream fails over after a bounded resume window',
    () {
      final health = PlaybackHealth();
      final start = DateTime(2026, 9, 18);
      bool stalled(
        int seconds, {
        bool intendedToPlay = true,
        bool foreground = true,
        int position = 5,
      }) => health.stalled(
        position: Duration(seconds: position),
        intendedToPlay: intendedToPlay,
        foreground: foreground,
        now: start.add(Duration(seconds: seconds)),
      );
      expect(stalled(0), isFalse);
      expect(stalled(31), isFalse);
      expect(stalled(32), isTrue);
      expect(stalled(33, position: 6), isFalse);
      expect(stalled(64, position: 6), isFalse);
      expect(stalled(65, position: 6), isTrue);
      expect(stalled(60, intendedToPlay: false, position: 6), isFalse);
      expect(stalled(80, intendedToPlay: false, position: 6), isFalse);
      expect(stalled(100, foreground: false, position: 6), isFalse);
      expect(stalled(101, position: 6), isFalse);
      health.reset();
      expect(stalled(200, position: 6), isFalse);
    },
  );

  test('startup uses 16 seconds first, 14 seconds on alternates, and respects progress', () {
    final health = PlaybackHealth();
    final start = DateTime(2026, 10, 24);

    bool stalled(
      int seconds, {
      int buffer = 0,
      int duration = 0,
      int position = 0,
      int routeIndex = 0,
    }) => health.stalled(
      position: Duration(seconds: position),
      duration: Duration(seconds: duration),
      buffer: Duration(seconds: buffer),
      intendedToPlay: true,
      foreground: true,
      now: start.add(Duration(seconds: seconds)),
      routeIndex: routeIndex,
    );

    expect(PlaybackHealth.startupTimeoutForRoute(0), const Duration(seconds: 16));
    expect(PlaybackHealth.startupTimeoutForRoute(1), const Duration(seconds: 8));
    expect(PlaybackHealth.startupTimeoutForSource('duoduo', 0), const Duration(seconds: 8));
    expect(PlaybackHealth.startupTimeoutForSource('guipian', 0), const Duration(seconds: 16));
    expect(PlaybackHealth.startupTimeoutForSource('other', 0), const Duration(seconds: 16));
    expect(PlaybackHealth.startupTimeoutForSource('duoduo', 1), const Duration(seconds: 8));
    // Multi-line site sources switch to the next line quickly.
    // Maple routes are pre-probed in parallel, so its startup
    // stall judgement is 5s on every route (2026-12-22 speed).
    expect(PlaybackHealth.startupTimeoutForSource('maple', 0), const Duration(seconds: 5));
    expect(PlaybackHealth.startupTimeoutForSource('maple', 3), const Duration(seconds: 5));
    expect(PlaybackHealth.stallTimeoutForSource('maple'), const Duration(seconds: 15));
    expect(PlaybackHealth.stallTimeoutForSource('gimyai'), const Duration(seconds: 32));
    expect(PlaybackHealth.stallTimeoutForSource('other'), const Duration(seconds: 32));
    expect(PlaybackHealth.startupTimeoutForSource('gimyai', 0), const Duration(seconds: 8));
    expect(PlaybackHealth.startupTimeoutForSource('kkys', 0), const Duration(seconds: 16));
    expect(stalled(0), isFalse);
    expect(stalled(10), isFalse);
    expect(stalled(15), isFalse);
    expect(stalled(16), isTrue);

    health.reset();
    expect(stalled(100, routeIndex: 1), isFalse);
    expect(stalled(107, routeIndex: 1), isFalse);
    expect(stalled(108, routeIndex: 1), isTrue);

    health.reset();
    expect(stalled(200, routeIndex: 1), isFalse);
    expect(stalled(207, buffer: 1, routeIndex: 1), isFalse);
    expect(stalled(214, buffer: 1, routeIndex: 1), isFalse);
    expect(stalled(215, buffer: 1, routeIndex: 1), isTrue);

    health.reset();
    expect(stalled(300, duration: 120), isFalse); // Duration discovery is progress.
    expect(stalled(331, duration: 120), isFalse);
    expect(stalled(332, duration: 120), isTrue); // Mid-playback timeout remains 32s.
  });

  test('maple mid-playback stall switches line at 15s, others stay 32s', () {
    final health = PlaybackHealth();
    final start = DateTime(2026, 12, 22, 12);
    bool stalled(int seconds, String source) => health.stalled(
      position: const Duration(minutes: 10),
      duration: const Duration(minutes: 40),
      intendedToPlay: true,
      foreground: true,
      now: start.add(Duration(seconds: seconds)),
      source: source,
    );
    expect(stalled(0, 'maple'), isFalse);
    expect(stalled(14, 'maple'), isFalse);
    expect(stalled(15, 'maple'), isTrue);
    health.reset();
    expect(stalled(0, 'gimyai'), isFalse);
    expect(stalled(15, 'gimyai'), isFalse);
    expect(stalled(31, 'gimyai'), isFalse);
    expect(stalled(32, 'gimyai'), isTrue);
  });

  test('buffer oscillation cannot keep a stalled startup alive forever', () {
    final health = PlaybackHealth();
    final start = DateTime(2026, 10, 24, 1);

    bool stalled(int seconds, {int buffer = 0}) => health.stalled(
      position: Duration.zero,
      duration: Duration.zero,
      buffer: Duration(seconds: buffer),
      intendedToPlay: true,
      foreground: true,
      now: start.add(Duration(seconds: seconds)),
      routeIndex: 0,
    );

    expect(stalled(0), isFalse);
    expect(stalled(7, buffer: 5), isFalse); // Forward buffer growth.
    expect(stalled(10, buffer: 4), isFalse); // Buffer shrank.
    expect(stalled(20, buffer: 5), isFalse); // Same high-water mark.
    expect(stalled(22, buffer: 4), isFalse);
    expect(stalled(23, buffer: 5), isTrue); // 16 seconds without real progress.
  });

  test('continuous buffer growth cannot hide 32 seconds without playback movement', () {
    final health = PlaybackHealth();
    final start = DateTime(2026, 10, 24, 3);

    bool stalled(int seconds) => health.stalled(
      position: Duration.zero,
      duration: const Duration(minutes: 90),
      buffer: Duration(seconds: seconds),
      intendedToPlay: true,
      foreground: true,
      now: start.add(Duration(seconds: seconds)),
    );

    for (var second = 0; second < PlaybackHealth.stallTimeout.inSeconds; second++) {
      expect(stalled(second), isFalse);
    }
    expect(stalled(PlaybackHealth.stallTimeout.inSeconds), isTrue);
  });

  test('duration metadata jitter cannot reset an already-started stall timer', () {
    final health = PlaybackHealth();
    final start = DateTime(2026, 10, 24, 2);

    bool stalled(int seconds, {int duration = 120}) => health.stalled(
      position: Duration.zero,
      duration: Duration(seconds: duration),
      intendedToPlay: true,
      foreground: true,
      now: start.add(Duration(seconds: seconds)),
    );

    expect(stalled(0), isFalse); // First duration discovery is useful progress.
    expect(stalled(15, duration: 121), isFalse);
    expect(stalled(31, duration: 119), isFalse);
    expect(stalled(32, duration: 122), isTrue);
  });

  test('recovery budget resets only after 30 seconds of progressing playback', () {
    final tracker = PlaybackRecoveryStability();
    final start = DateTime(2026, 10, 25, 12);
    var becameStable = false;

    for (var second = 0; second <= 30; second++) {
      becameStable = tracker.observe(
        position: Duration(seconds: second + 1),
        playing: true,
        buffering: false,
        intendedToPlay: true,
        foreground: true,
        completed: false,
        now: start.add(Duration(seconds: second)),
      );
      if (second < 30) expect(becameStable, isFalse);
    }
    expect(becameStable, isTrue);
  });

  test('buffering, pause, and stalled position restart recovery stability window', () {
    final tracker = PlaybackRecoveryStability();
    final start = DateTime(2026, 10, 25, 13);

    bool observe(
      int second, {
      int position = 1,
      bool playing = true,
      bool buffering = false,
      bool intendedToPlay = true,
      bool foreground = true,
    }) => tracker.observe(
      position: Duration(seconds: position),
      playing: playing,
      buffering: buffering,
      intendedToPlay: intendedToPlay,
      foreground: foreground,
      completed: false,
      now: start.add(Duration(seconds: second)),
    );

    for (var second = 0; second <= 10; second++) {
      expect(observe(second, position: second + 1), isFalse);
    }
    expect(observe(11, position: 12, buffering: true), isFalse);
    for (var second = 12; second <= 41; second++) {
      expect(observe(second, position: second + 1), isFalse);
    }
    expect(observe(42, position: 43), isTrue);

    tracker.reset();
    expect(observe(50, position: 10), isFalse);
    expect(observe(51, position: 10, playing: false), isFalse);
    expect(observe(52, position: 10), isFalse);
    expect(observe(55, position: 10), isFalse);
    expect(observe(56, position: 11), isFalse);
    for (var second = 57; second <= 86; second++) {
      final stable = observe(second, position: second - 45);
      if (second < 86) expect(stable, isFalse);
      if (second == 86) expect(stable, isTrue);
    }
  });

  test('Android Red Fruit recovery tries two alternates and one refresh then stops', () {
    final recovery = PlaybackRecovery();
    const compactLimit = 2;
    const compactDuration = Duration(seconds: 75);

    expect(
      recovery.next(
        route(0, count: 8),
        alternativeAttemptLimit: compactLimit,
        recoveryDurationLimit: compactDuration,
        allowPlayerRecreate: false,
      ),
      PlaybackRecoveryAction.alternative,
    );
    expect(
      recovery.next(
        route(1, count: 8),
        alternativeAttemptLimit: compactLimit,
        recoveryDurationLimit: compactDuration,
        allowPlayerRecreate: false,
      ),
      PlaybackRecoveryAction.alternative,
    );
    expect(
      recovery.next(
        route(2, count: 8),
        alternativeAttemptLimit: compactLimit,
        recoveryDurationLimit: compactDuration,
        allowPlayerRecreate: false,
      ),
      PlaybackRecoveryAction.refresh,
    );

    // Freshly resolved URLs receive the same small bounded pass.
    expect(
      recovery.next(
        route(0, count: 8),
        alternativeAttemptLimit: compactLimit,
        recoveryDurationLimit: compactDuration,
        allowPlayerRecreate: false,
      ),
      PlaybackRecoveryAction.alternative,
    );
    expect(
      recovery.next(
        route(1, count: 8),
        alternativeAttemptLimit: compactLimit,
        recoveryDurationLimit: compactDuration,
        allowPlayerRecreate: false,
      ),
      PlaybackRecoveryAction.alternative,
    );
    expect(
      recovery.next(
        route(2, count: 8),
        alternativeAttemptLimit: compactLimit,
        recoveryDurationLimit: compactDuration,
        allowPlayerRecreate: false,
      ),
      PlaybackRecoveryAction.stop,
    );
  });

  test('recovery duration override stops Android route loop earlier', () {
    final start = DateTime(2026, 11, 6, 12);
    var now = start;
    final recovery = PlaybackRecovery(now: () => now);
    expect(
      recovery.next(
        route(0, count: 8),
        recoveryDurationLimit: const Duration(seconds: 75),
      ),
      PlaybackRecoveryAction.alternative,
    );
    now = start.add(const Duration(seconds: 75));
    expect(
      recovery.next(
        route(1, count: 8),
        recoveryDurationLimit: const Duration(seconds: 75),
      ),
      PlaybackRecoveryAction.stop,
    );
  });


  test('Duoduo and Guipian get bounded retries then one clean player recreation', () {
    for (final source in ['多多影視', '鬼片網']) {
      final recovery = PlaybackRecovery();
      const alternativeLimit = 2;
      const durationLimit = Duration(seconds: 60);

      expect(
        recovery.next(
          route(0, count: 5),
          alternativeAttemptLimit: alternativeLimit,
          recoveryDurationLimit: durationLimit,
          allowPlayerRecreate: true,
        ),
        PlaybackRecoveryAction.alternative,
        reason: '$source first alternate',
      );
      expect(
        recovery.next(
          route(1, count: 5),
          alternativeAttemptLimit: alternativeLimit,
          recoveryDurationLimit: durationLimit,
          allowPlayerRecreate: true,
        ),
        PlaybackRecoveryAction.alternative,
        reason: '$source second alternate',
      );
      expect(
        recovery.next(
          route(2, count: 5),
          alternativeAttemptLimit: alternativeLimit,
          recoveryDurationLimit: durationLimit,
          allowPlayerRecreate: true,
        ),
        PlaybackRecoveryAction.refresh,
        reason: '$source refreshes URLs once',
      );
      expect(
        recovery.next(
          route(0, count: 5),
          alternativeAttemptLimit: alternativeLimit,
          recoveryDurationLimit: durationLimit,
          allowPlayerRecreate: true,
        ),
        PlaybackRecoveryAction.alternative,
      );
      expect(
        recovery.next(
          route(1, count: 5),
          alternativeAttemptLimit: alternativeLimit,
          recoveryDurationLimit: durationLimit,
          allowPlayerRecreate: true,
        ),
        PlaybackRecoveryAction.alternative,
      );
      expect(
        recovery.next(
          route(2, count: 5),
          alternativeAttemptLimit: alternativeLimit,
          recoveryDurationLimit: durationLimit,
          allowPlayerRecreate: true,
        ),
        PlaybackRecoveryAction.recreatePlayer,
        reason: '$source recreates once after refreshed routes fail',
      );
    }
  });

  test('a dead single route stops after one refresh, no recreate retry', () {
    final recovery = PlaybackRecovery();
    final dead = route(0, count: 1);
    expect(
      recovery.next(dead, routeDead: true),
      PlaybackRecoveryAction.refresh,
    );
    expect(recovery.next(dead, routeDead: true), PlaybackRecoveryAction.stop);
  });
}
