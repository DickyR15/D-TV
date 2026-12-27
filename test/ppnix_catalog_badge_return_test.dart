// ppnix 集數進詳情退出仍不顯示 (Chen device 51969048544;
// earlier 51960192617: 進詳情才顯示、切源回來又消失）.
//
// Root cause: single-source ppnix browses the WebView catalog,
// not the Go native catalog, so the Go partial-Fresh catalog
// fix never reached this grid. The detail-adopted count lived
// only in the _openDetail write-back onto the current _cards
// list; switching source away and back rebuilds the catalog
// view state (keyed per source) and re-extracts site cards
// whose duration states no count, so the badge vanished. The
// WebView card identity (ppnix:tw/tv/<id>.html) also differs
// from the Go/native identity (ppnix:tv/<id>) that
// rememberDetailEpisodeCount/saveDetailMetadata key on, so a
// count proven from the native catalog （全部站源） never
// healed the WebView card either.
//
// Regression chain: catalog card (0 集） -> detail proves N 集
// -> return shows N 集 -> switch source away and back (fresh
// catalog state, re-extracted card) still shows N 集.
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/catalog_updates.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fixtures.dart';

class _CoreRepo extends FixtureRepository {
  /// First-paint count backfill fake: records every request and
  /// answers only when the test completes [countsCompleter]
  /// (empty counts when unset, like an older core).
  Completer<Map<String, int>>? countsCompleter;
  final List<List<String>> countRequests = [];

  @override
  Future<Map<String, int>> catalogEpisodeCounts(
    String source,
    List<String> sourceIds,
  ) {
    countRequests.add(List.of(sourceIds));
    return countsCompleter?.future ?? Future.value(const {});
  }

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<DramaDetail> detail(Drama drama) async {
    detailCalls++;
    // The core detail answers under the native identity
    // ppnix:tv/8945, while the WebView card is
    // ppnix:tw/tv/8945.html.
    return DramaDetail(
      const Drama(
        id: 'ppnix:tv/8945',
        source: 'ppnix',
        sourceId: 'tv/8945',
        title: '範例劇',
        episodes: 3,
      ),
      [
        for (var i = 1; i <= 3; i++)
          Episode({
            'id': 'ppnix:tv/8945:$i',
            'source': 'ppnix',
            'title': '第$i集',
            'currentEpisode': i,
            'pageUrl': 'https://www.ppnix.com/info/m3u8/8945/$i.m3u8',
            'videoUrl': 'https://www.ppnix.com/info/m3u8/8945/$i.m3u8',
          }, i),
      ],
    );
  }
}

void main() {
  group('proven count heals re-extracted card', () {
    final config = humanVerificationConfigs['ppnix']!;
    const card = VerificationCard(
      '範例劇',
      'https://www.ppnix.com/tw/tv/8945.html',
      '',
    );

    test('count proven under the WebView card identity', () {
      final updates = CatalogUpdates()
        ..publish(
          const Drama(
            id: 'ppnix:tw/tv/8945.html',
            source: 'ppnix',
            sourceId: 'tw/tv/8945.html',
            title: '範例劇',
            episodes: 30,
            badge: '共30集',
          ),
        );
      final healed = verificationCardWithProvenEpisodeCount(
        config,
        card,
        updates,
      );
      expect(healed.duration, '共30集');
      expect(verificationCardDrama(config, healed).displayBadge, '共30集');
    });

    test('count proven under the core/native identity', () {
      // Detail opened from the native catalog （全部站源）
      // publishes ppnix:tv/8945; the WebView card must heal.
      final updates = CatalogUpdates()
        ..publish(
          const Drama(
            id: 'ppnix:tv/8945',
            source: 'ppnix',
            sourceId: 'tv/8945',
            title: '範例劇',
            episodes: 30,
          ),
        );
      expect(
        verificationCardWithProvenEpisodeCount(config, card, updates).duration,
        '共30集',
      );
    });

    test('proven single episode badges a ppnix movie card', () {
      const movie = VerificationCard(
        '範例電影',
        'https://www.ppnix.com/tw/movie/8946.html',
        '',
        duration: '2026',
      );
      final updates = CatalogUpdates()
        ..publish(
          const Drama(
            id: 'ppnix:movie/8946',
            source: 'ppnix',
            sourceId: 'movie/8946',
            title: '範例電影',
            episodes: 1,
          ),
        );
      // The movie/ path itself proves the single episode at
      // first paint now, so the card badges 共1集 without any
      // proven-count heal.
      final healed = verificationCardWithProvenEpisodeCount(
        config,
        movie,
        updates,
      );
      expect(verificationCardDrama(config, healed).episodes, 1);
      expect(verificationCardDrama(config, healed).displayBadge, '共1集');
    });

    test('movie year-only card badges 共1集, TV year-only stays unknown', () {
      const movie = VerificationCard(
        '範例電影',
        'https://www.ppnix.com/tw/movie/8946.html',
        '',
        duration: '2026',
      );
      final movieDrama = verificationCardDrama(config, movie);
      expect(movieDrama.episodes, 1);
      expect(movieDrama.displayBadge, '共1集');
      const series = VerificationCard(
        '範例劇',
        'https://www.ppnix.com/tw/tv/8945.html',
        '',
        duration: '2026',
      );
      final seriesDrama = verificationCardDrama(config, series);
      expect(seriesDrama.episodes, 0);
      expect(seriesDrama.displayBadge, '2026');
    });

    test('never downgrades the card known count', () {
      const known = VerificationCard(
        '範例劇',
        'https://www.ppnix.com/tw/tv/8945.html',
        '',
        duration: '共30集',
      );
      final updates = CatalogUpdates()
        ..publish(
          const Drama(
            id: 'ppnix:tv/8945',
            source: 'ppnix',
            sourceId: 'tv/8945',
            title: '範例劇',
            episodes: 29,
          ),
        );
      expect(
        identical(
          verificationCardWithProvenEpisodeCount(config, known, updates),
          known,
        ),
        isTrue,
      );
    });

    test('other verification sources pass through untouched', () {
      final jable = humanVerificationConfigs['jable']!;
      const jableCard = VerificationCard(
        'ABC-123',
        'https://jable.tv/videos/abc-123/',
        '',
        duration: '1:23:45',
      );
      final updates = CatalogUpdates()
        ..publish(
          const Drama(
            id: 'jable:abc-123',
            source: 'jable',
            sourceId: 'abc-123',
            title: 'ABC-123',
            episodes: 30,
          ),
        );
      expect(
        identical(
          verificationCardWithProvenEpisodeCount(jable, jableCard, updates),
          jableCard,
        ),
        isTrue,
      );
    });
  });

  testWidgets(
    'catalog 0集 -> detail proves 3集 -> return and switch-back show badge',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final store = testStore(preferences);
      final repo = _CoreRepo();
      Widget app(String source) => MaterialApp(
        home: Scaffold(
          body: source == 'ppnix'
              ? HumanVerificationCatalogView(
                  key: const ValueKey('verification-catalog-ppnix'),
                  repository: repo,
                  store: store,
                  sourceId: 'ppnix',
                  debugInitialCards: const [
                    VerificationCard(
                      '範例劇',
                      'https://www.ppnix.com/tw/tv/8945.html',
                      '',
                    ),
                  ],
                )
              : const Text('other source'),
        ),
      );
      await tester.pumpWidget(app('ppnix'));
      await tester.pump();
      expect(find.byType(DramaTile), findsOneWidget);
      expect(find.textContaining('共3集'), findsNothing);
      // Enter detail: the core proves 3 bound episodes.
      await tester.tap(find.byType(DramaTile));
      await tester.pumpAndSettle();
      expect(find.byType(DetailScreen), findsOneWidget);
      expect(find.textContaining('共 3 集'), findsWidgets);
      // Exit detail: the catalog card shows the proven count.
      await tester.pageBack();
      await tester.pumpAndSettle();
      expect(find.byType(DetailScreen), findsNothing);
      expect(
        find.textContaining('共3集'),
        findsOneWidget,
        reason: 'badge after returning from detail',
      );
      // Switch source away and back: the catalog view state is
      // rebuilt and the card re-extracted with no duration;
      // the proven count must still badge it.
      await tester.pumpWidget(app('other'));
      await tester.pump();
      await tester.pumpWidget(app('ppnix'));
      await tester.pump();
      expect(find.byType(DramaTile), findsOneWidget);
      expect(
        find.textContaining('共3集'),
        findsOneWidget,
        reason: 'badge after switching source away and back',
      );
    },
  );

  // First paint (no detail visit): the fraction/score card and
  // the year-only movie badge immediately; the year-only TV
  // card badges once the catalogEpisodeCounts backfill answers,
  // and only that unknown TV work is ever requested.
  testWidgets('first load badges score/movie now, TV after backfill', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final preferences = await SharedPreferences.getInstance();
    final store = testStore(preferences);
    final repo = _CoreRepo()..countsCompleter = Completer<Map<String, int>>();
    tester.view.physicalSize = const Size(1600, 1200);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: HumanVerificationCatalogView(
            key: const ValueKey('verification-catalog-ppnix'),
            repository: repo,
            store: store,
            sourceId: 'ppnix',
            debugInitialCards: const [
              VerificationCard(
                '分數劇',
                'https://www.ppnix.com/tw/tv/9101.html',
                '',
                duration: '共36集',
              ),
              VerificationCard(
                '範例電影',
                'https://www.ppnix.com/tw/movie/9102.html',
                '',
                duration: '2026',
              ),
              VerificationCard(
                '年份劇',
                'https://www.ppnix.com/tw/tv/9103.html',
                '',
                duration: '2026',
              ),
            ],
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.byType(DramaTile), findsNWidgets(3));
    expect(
      find.textContaining('共36集'),
      findsOneWidget,
      reason: 'fraction/score card badges on the first frame',
    );
    expect(
      find.textContaining('共1集'),
      findsOneWidget,
      reason: 'year-only movie badges 共1集 on the first frame',
    );
    expect(find.textContaining('共30集'), findsNothing);
    expect(repo.countRequests, [
      ['tv/9103'],
    ], reason: 'only the unknown TV work is requested');
    expect(repo.detailCalls, 0);
    // The core proves the TV count from detail; the badge
    // appears without opening the work.
    repo.countsCompleter!.complete({'tv/9103': 30});
    await tester.pump();
    await tester.pump();
    expect(
      find.textContaining('共30集'),
      findsOneWidget,
      reason: 'TV badge after the backfill answers',
    );
    expect(repo.detailCalls, 0);
  });
}
