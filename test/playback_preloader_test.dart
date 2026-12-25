import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/diary_service.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/playback_preloader.dart';

import 'fixtures.dart';

class FailingPreloadRepository extends FixtureRepository {
  int preloadCalls = 0;

  @override
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) async {
    preloadCalls++;
    throw TimeoutException('next episode resolver timed out');
  }
}

class DelayedPreloadRepository extends FixtureRepository {
  final completer = Completer<PlaybackPlan?>();
  int preloadCalls = 0;
  int cancelPreloadCalls = 0;

  @override
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) {
    preloadCalls++;
    return completer.future;
  }

  @override
  Future<void> cancelPreload() async {
    cancelPreloadCalls++;
  }
}

class FlakyPreloadRepository extends FixtureRepository {
  int preloadCalls = 0;

  @override
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) async {
    preloadCalls++;
    if (preloadCalls == 1) throw TimeoutException('warming empty response');
    return const PlaybackPlan(
      url: 'https://example.test/retried.m3u8',
      session: 'retried',
    );
  }
}

class DetailPreloadRepository extends FixtureRepository {
  DetailPreloadRepository(this.plan);

  final PlaybackPlan plan;
  final released = <String>[];
  int preloadCalls = 0;
  int cancelPreloadCalls = 0;
  String lastDramaId = '';
  int lastEpisodeNumber = 0;
  int lastQuality = 0;

  @override
  Future<PlaybackPlan?> preload(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool online = false,
  }) async {
    preloadCalls++;
    lastDramaId = drama.id;
    lastEpisodeNumber = episode.number;
    lastQuality = quality;
    return plan;
  }

  @override
  Future<void> cancelPreload() async {
    cancelPreloadCalls++;
  }

  @override
  Future<void> release(String session) async {
    released.add(session);
  }
}

void main() {
  Episode episode(int number) =>
      Episode({'id': 'episode-$number', 'currentEpisode': number}, number);

  test(
    'next-episode preparation uses remaining real time and buffer headroom',
    () {
      bool ready(int duration, int position, int buffered, {double rate = 1}) =>
          PlaybackPreloader.shouldPrepareNext(
            duration: Duration(milliseconds: duration),
            position: Duration(milliseconds: position),
            bufferedUntil: Duration(milliseconds: buffered),
            rate: rate,
          );

      expect(ready(120000, 1000, 120000), isFalse);
      // Phase 12: the window widened from the final 20s to the final 30s of
      // real playback time; the buffer gate is unchanged.
      expect(ready(120000, 89000, 120000), isFalse);
      expect(ready(120000, 90000, 120000), isTrue);
      expect(ready(120000, 99000, 120000), isTrue);
      expect(ready(120000, 90000, 95000), isFalse);
      expect(ready(120000, 100000, 108000), isTrue);
      expect(ready(120000, 100000, 105000), isFalse);
      expect(ready(120000, 80000, 96000, rate: 2), isTrue);
      expect(ready(120000, 116000, 120000), isTrue);
      expect(ready(120000, 116000, 117000), isFalse);
      expect(ready(120000, 120000, 120000), isFalse);
      expect(ready(0, 0, 0), isFalse);
    },
  );

  testWidgets('player can schedule preparation after 50 milliseconds', (
    tester,
  ) async {
    final repository = DetailPreloadRepository(
      const PlaybackPlan(
        url: 'https://example.test/prepared.m3u8',
        session: 'fast',
      ),
    );
    final preloader = PlaybackPreloader(
      repository,
      prepareDelay: const Duration(milliseconds: 50),
    );
    addTearDown(preloader.dispose);
    preloader.prepare(FixtureRepository.free, episode(2));
    await tester.pump(const Duration(milliseconds: 49));
    expect(repository.preloadCalls, 0);
    await tester.pump(const Duration(milliseconds: 1));
    await tester.pump();
    expect(repository.preloadCalls, 1);
    expect(preloader.take(FixtureRepository.free, episode(2))?.session, 'fast');
  });

  testWidgets('hongguo detail warming prepares the resume episode', (
    tester,
  ) async {
    // Phase 12: Hongguo detail-page warming is no longer deferred to
    // foreground playback; its measured 2.2-4.2s play resolve is exactly
    // what detail warming exists to hide.
    DiaryService.clear();
    final repository = DetailPreloadRepository(
      const PlaybackPlan(
        url: 'https://example.test/prepared.m3u8',
        session: 'detail-hongguo',
      ),
    );
    final preloader = PlaybackPreloader(
      repository,
      prepareDelay: const Duration(milliseconds: 200),
    );
    addTearDown(preloader.dispose);
    expect(FixtureRepository.free.source, 'hongguo');
    preloader.prepare(FixtureRepository.free, episode(1));
    await tester.pump(const Duration(milliseconds: 199));
    expect(repository.preloadCalls, 0);
    await tester.pump(const Duration(milliseconds: 1));
    await tester.pump();
    expect(repository.preloadCalls, 1);
    expect(preloader.loading, isFalse);
    expect(
      preloader.take(FixtureRepository.free, episode(1))?.session,
      'detail-hongguo',
    );
    expect(
      DiaryService.fullText,
      isNot(contains('reason=foreground_playback_required')),
    );
  });

  testWidgets('hongguo detail and next-episode warming both preload', (
    tester,
  ) async {
    const pure = Drama(
      id: 'hongguo:1234567890',
      source: 'hongguo',
      sourceId: '1234567890',
      title: '紅果合成劇',
    );
    final repository = DetailPreloadRepository(
      const PlaybackPlan(url: 'https://example.test/pure-next.m3u8'),
    );
    final detailPreloader = PlaybackPreloader(
      repository,
      prepareDelay: const Duration(milliseconds: 200),
    );
    addTearDown(detailPreloader.dispose);
    detailPreloader.prepare(pure, episode(1));
    await tester.pump(const Duration(milliseconds: 200));
    await tester.pump();
    expect(repository.preloadCalls, 1);
    expect(
      detailPreloader.take(pure, episode(1))?.url,
      'https://example.test/pure-next.m3u8',
    );

    final playerPreloader = PlaybackPreloader(repository);
    addTearDown(playerPreloader.dispose);
    playerPreloader.prepare(pure, episode(2));
    await tester.pump(const Duration(milliseconds: 600));
    await tester.pump();
    expect(repository.preloadCalls, 2);
    expect(
      playerPreloader.take(pure, episode(2))?.url,
      'https://example.test/pure-next.m3u8',
    );
  });

  testWidgets('hongguo next-episode warming remains enabled in the player', (
    tester,
  ) async {
    final repository = DetailPreloadRepository(
      const PlaybackPlan(
        url: 'https://example.test/prepared.m3u8',
        session: 'next-episode',
      ),
    );
    final preloader = PlaybackPreloader(repository);
    addTearDown(preloader.dispose);
    preloader.prepare(FixtureRepository.free, episode(2));
    await tester.pump(const Duration(milliseconds: 600));
    await tester.pump();
    expect(repository.preloadCalls, 1);
    expect(
      preloader.take(FixtureRepository.free, episode(2))?.session,
      'next-episode',
    );
  });

  testWidgets(
    'detail preload prepares and transfers only the selected episode',
    (tester) async {
      DiaryService.clear();
      final repository = DetailPreloadRepository(
        const PlaybackPlan(
          url: 'https://example.test/prepared.m3u8',
          session: 'detail-prepared',
        ),
      );
      final preloader = PlaybackPreloader(repository);
      addTearDown(preloader.dispose);

      preloader.prepare(FixtureRepository.free, episode(2), quality: 1080);

      // The player may request the prepared session before the scheduled
      // preload has started. That early miss must not cancel the pending work.
      expect(
        preloader.take(FixtureRepository.free, episode(2), quality: 1080),
        isNull,
      );
      expect(DiaryService.fullText, contains('reason=still_loading'));

      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump();

      expect(repository.preloadCalls, 1);
      expect(repository.lastDramaId, FixtureRepository.free.id);
      expect(repository.lastEpisodeNumber, 2);
      expect(repository.lastQuality, 1080);

      final transferred = preloader.take(
        FixtureRepository.free,
        episode(2),
        quality: 1080,
      );
      expect(transferred?.session, 'detail-prepared');
      expect(preloader.lastTakeResolveMs, greaterThanOrEqualTo(0));
      expect(repository.released, isEmpty);
      expect(DiaryService.fullText, contains('[NextEpisodePreload] scheduled'));
      expect(DiaryService.fullText, contains('[NextEpisodePreload] start'));
      expect(DiaryService.fullText, contains('[NextEpisodePreload] complete'));
      expect(
        DiaryService.fullText,
        contains('[NextEpisodePreload] take hit=true'),
      );
      expect(DiaryService.fullText, contains('preloadResolveMs='));
    },
  );

  testWidgets('a different episode never receives the prepared session', (
    tester,
  ) async {
    final repository = DetailPreloadRepository(
      const PlaybackPlan(
        url: 'https://example.test/prepared.m3u8',
        session: 'wrong-episode',
      ),
    );
    final preloader = PlaybackPreloader(repository);
    addTearDown(preloader.dispose);

    preloader.prepare(FixtureRepository.free, episode(1));
    await tester.pump(const Duration(milliseconds: 600));
    await tester.pump();

    expect(preloader.take(FixtureRepository.free, episode(2)), isNull);
    expect(repository.released, ['wrong-episode']);
  });

  testWidgets('an expired detail plan is released instead of transferred', (
    tester,
  ) async {
    DiaryService.clear();
    var now = DateTime(2026, 11, 13, 12);
    final repository = DetailPreloadRepository(
      const PlaybackPlan(
        url: 'https://example.test/prepared.m3u8',
        session: 'expired-detail-plan',
      ),
    );
    final preloader = PlaybackPreloader(repository, now: () => now);
    addTearDown(preloader.dispose);

    preloader.prepare(FixtureRepository.free, episode(1));
    await tester.pump(const Duration(milliseconds: 600));
    await tester.pump();

    now = now.add(const Duration(minutes: 3));
    expect(preloader.take(FixtureRepository.free, episode(1)), isNull);
    // A second query for the same episode should not become an identity
    // mismatch just because the previous session expired.
    expect(preloader.take(FixtureRepository.free, episode(1)), isNull);
    expect(DiaryService.fullText, contains('reason=expired'));
    expect(DiaryService.fullText, contains('reason=not_ready'));
    expect(DiaryService.fullText, isNot(contains('reason=identity_mismatch')));
    expect(repository.released, ['expired-detail-plan']);
  });

  testWidgets('unverified public clip is released instead of preloaded', (
    tester,
  ) async {
    final repository = DetailPreloadRepository(
      PlaybackPlan.fromJson({
        'url': 'https://example.test/clip.mp4',
        'session': 'public-clip',
        'fullEpisodeUnverified': true,
      }),
    );
    final preloader = PlaybackPreloader(repository);
    addTearDown(preloader.dispose);

    preloader.prepare(FixtureRepository.free, episode(2));
    await tester.pump(const Duration(milliseconds: 600));
    await tester.pump();

    expect(repository.released, ['public-clip']);
    expect(preloader.loading, isFalse);
    expect(preloader.error, contains('尚未確認為完整正片'));
    expect(preloader.take(FixtureRepository.free, episode(2)), isNull);
  });

  testWidgets('invalid preload URL releases its allocated session', (
    tester,
  ) async {
    final repository = DetailPreloadRepository(
      const PlaybackPlan(url: '', session: 'invalid-plan'),
    );
    final preloader = PlaybackPreloader(repository);
    addTearDown(preloader.dispose);

    preloader.prepare(FixtureRepository.free, episode(2));
    await tester.pump(const Duration(milliseconds: 600));
    await tester.pump();

    expect(repository.released, ['invalid-plan']);
    expect(preloader.error, isNotEmpty);
    expect(preloader.take(FixtureRepository.free, episode(2)), isNull);
  });

  testWidgets(
    'failed next-episode preload records elapsed time and error type',
    (tester) async {
      DiaryService.clear();
      final repository = FailingPreloadRepository();
      final preloader = PlaybackPreloader(repository);
      addTearDown(preloader.dispose);

      preloader.prepare(FixtureRepository.free, episode(2));
      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump();

      expect(repository.preloadCalls, 1);
      expect(preloader.error, isNotEmpty);
      expect(DiaryService.fullText, contains('[NextEpisodePreload] start'));
      expect(DiaryService.fullText, contains('[NextEpisodePreload] failed'));
      expect(DiaryService.fullText, contains('errorType=TimeoutException'));
    },
  );

  test(
    'an empty preloader reports not_prepared rather than identity_mismatch',
    () {
      DiaryService.clear();
      final repository = DetailPreloadRepository(
        const PlaybackPlan(
          url: 'https://example.test/prepared.m3u8',
          session: 'unused',
        ),
      );
      final preloader = PlaybackPreloader(repository);
      addTearDown(preloader.dispose);

      expect(preloader.take(FixtureRepository.free, episode(1)), isNull);
      expect(DiaryService.fullText, contains('reason=not_prepared'));
      expect(
        DiaryService.fullText,
        isNot(contains('reason=identity_mismatch')),
      );
    },
  );

  testWidgets('takeWhenReady joins an in-flight preload with a head start', (
    tester,
  ) async {
    DiaryService.clear();
    final repository = DelayedPreloadRepository();
    var now = DateTime(2026, 12, 12, 12);
    final preloader = PlaybackPreloader(
      repository,
      now: () => now,
      prepareDelay: const Duration(milliseconds: 200),
    );
    addTearDown(preloader.dispose);
    preloader.prepare(FixtureRepository.free, episode(1));
    await tester.pump(const Duration(milliseconds: 200));
    expect(repository.preloadCalls, 1);
    expect(preloader.loading, isTrue);

    // The user dwelled on the detail page, then tapped play while the
    // preload resolve is still running: join it instead of duplicating.
    now = now.add(const Duration(seconds: 1));
    final joined = preloader.takeWhenReady(FixtureRepository.free, episode(1));
    await tester.pump();
    repository.completer.complete(
      const PlaybackPlan(
        url: 'https://example.test/joined.m3u8',
        session: 'joined',
      ),
    );
    await tester.pump();
    expect((await joined)?.session, 'joined');
    expect(repository.preloadCalls, 1);
    expect(DiaryService.fullText, contains('[NextEpisodePreload] join'));
  });

  testWidgets('takeWhenReady joins even on an instant tap', (tester) async {
    // Chen 2026-12-25: tapping play immediately after the poster used to
    // cancel the warming and start a competing foreground resolve, which
    // intermittently failed; the tap now promotes and joins the warming.
    DiaryService.clear();
    final repository = DelayedPreloadRepository();
    final preloader = PlaybackPreloader(
      repository,
      prepareDelay: const Duration(milliseconds: 200),
    );
    addTearDown(preloader.dispose);
    preloader.prepare(FixtureRepository.free, episode(1));
    // Still in the scheduling delay: promote to an immediate resolve.
    final joined = preloader.takeWhenReady(FixtureRepository.free, episode(1));
    await tester.pump();
    expect(repository.preloadCalls, 1);
    expect(DiaryService.fullText, contains('[NextEpisodePreload] promote'));
    repository.completer.complete(
      const PlaybackPlan(
        url: 'https://example.test/instant.m3u8',
        session: 'instant',
      ),
    );
    await tester.pump();
    expect((await joined)?.session, 'instant');
    expect(repository.preloadCalls, 1);
    expect(repository.cancelPreloadCalls, 0);
  });

  testWidgets('takeWhenReady retries a failed warming once', (tester) async {
    DiaryService.clear();
    final repository = FlakyPreloadRepository();
    final preloader = PlaybackPreloader(
      repository,
      prepareDelay: const Duration(milliseconds: 200),
    );
    addTearDown(preloader.dispose);
    preloader.prepare(FixtureRepository.free, episode(1));
    await tester.pump(const Duration(milliseconds: 200));
    await tester.pump();
    expect(repository.preloadCalls, 1);
    expect(preloader.error, isNotEmpty);
    // The warming already failed before the tap: retry it automatically
    // instead of surfacing the failure or duplicating in the foreground.
    final plan = await preloader.takeWhenReady(
      FixtureRepository.free,
      episode(1),
    );
    expect(plan?.session, 'retried');
    expect(repository.preloadCalls, 2);
    expect(DiaryService.fullText, contains('[NextEpisodePreload] retry'));
  });

  testWidgets('takeWhenReady caps the join wait for a hung preload', (
    tester,
  ) async {
    DiaryService.clear();
    final repository = DelayedPreloadRepository();
    var now = DateTime(2026, 12, 12, 12);
    final preloader = PlaybackPreloader(
      repository,
      now: () => now,
      prepareDelay: const Duration(milliseconds: 200),
    );
    addTearDown(preloader.dispose);
    preloader.prepare(FixtureRepository.free, episode(1));
    await tester.pump(const Duration(milliseconds: 200));
    now = now.add(const Duration(seconds: 1));
    final joined = preloader.takeWhenReady(
      FixtureRepository.free,
      episode(1),
      maxWait: const Duration(seconds: 3),
    );
    await tester.pump(const Duration(seconds: 3));
    expect(await joined, isNull);
    expect(DiaryService.fullText, contains('join timeout'));
    repository.completer.complete(
      const PlaybackPlan(url: 'https://example.test/hung.m3u8'),
    );
    await tester.pump();
  });
}
