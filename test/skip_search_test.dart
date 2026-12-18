import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/local_store.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/search_aggregation.dart';
import 'package:hgtv/skip_segments.dart';

import 'fixtures.dart';

Drama drama(
  String id,
  String source,
  String title, {
  String cover = '',
  int episodes = 0,
  String onlineDate = '',
  bool vip = false,
}) => Drama(
  id: id,
  source: source,
  title: title,
  cover: cover,
  episodes: episodes,
  onlineDate: onlineDate,
  vip: vip,
);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('skip segments', () {
    test('clamps and round-trips json', () {
      const segments = SkipSegments(introSeconds: 90, outroSeconds: 45);
      expect(SkipSegments.fromJson(segments.toJson()), segments);
      expect(segments.copyWith(introSeconds: 9999).introSeconds, 600);
      expect(segments.copyWith(outroSeconds: -5).outroSeconds, 0);
      expect(SkipSegments.fromJson('junk'), SkipSegments.empty);
    });

    test('intro/outro windows respect short episodes', () {
      const segments = SkipSegments(introSeconds: 90, outroSeconds: 60);
      const duration = Duration(minutes: 40);
      expect(
        shouldSkipIntro(
          segments: segments,
          position: const Duration(seconds: 10),
          duration: duration,
        ),
        isTrue,
      );
      expect(
        shouldSkipIntro(
          segments: segments,
          position: const Duration(seconds: 120),
          duration: duration,
        ),
        isFalse,
      );
      expect(
        reachedOutro(
          segments: segments,
          position: duration - const Duration(seconds: 30),
          duration: duration,
        ),
        isTrue,
      );
      expect(
        reachedOutro(
          segments: segments,
          position: const Duration(minutes: 20),
          duration: duration,
        ),
        isFalse,
      );
      // A 2-minute clip must not be skipped away entirely.
      expect(
        shouldSkipIntro(
          segments: segments,
          position: Duration.zero,
          duration: const Duration(minutes: 2),
        ),
        isFalse,
      );
    });

    test('persists per series locally and clears at zero', () async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final store = testStore(preferences);
      addTearDown(store.dispose);
      const segments = SkipSegments(introSeconds: 80, outroSeconds: 50);
      await store.setSkipSegments('hongguo:group:abc', segments);
      expect(store.skipSegmentsFor('hongguo:group:abc'), segments);
      // Simulated restart reads it back.
      expect(LocalStore(preferences).skipSegmentsFor('hongguo:group:abc'),
          segments);
      await store.setSkipSegments(
        'hongguo:group:abc',
        SkipSegments.empty,
      );
      expect(store.skipSegmentsFor('hongguo:group:abc'), SkipSegments.empty);
    });
  });

  group('search aggregation', () {
    test('dedupes cross-source titles keeping healthiest copy', () {
      final result = aggregateSearchResults(
        [
          drama('kkys:1', 'kkys', '凡人修仙傳', episodes: 10),
          drama('hongguo:1', 'hongguo', '凡人修仙传',
              cover: 'https://example.com/a.jpg', episodes: 30),
          drama('duoduo:1', 'duoduo', '凡人修仙傳外傳'),
        ],
        query: '凡人修仙傳',
        sourceOrder: const ['hongguo', 'duoduo', 'kkys'],
      );
      expect(result.length, 2);
      expect(result.first.source, 'hongguo');
      expect(result.first.cover, isNotEmpty);
      expect(result.last.title, '凡人修仙傳外傳');
    });

    test('failed source is demoted as representative', () {
      final result = aggregateSearchResults(
        [
          drama('hongguo:1', 'hongguo', '長安的荔枝', cover: 'x'),
          drama('kkys:1', 'kkys', '長安的荔枝'),
        ],
        query: '長安的荔枝',
        sourceOrder: const ['hongguo', 'kkys'],
        failedSources: const {'hongguo'},
      );
      expect(result.single.source, 'kkys');
      // Cover still enriched from the failed source copy.
      expect(result.single.cover, 'x');
    });

    test('relevance order: exact, prefix, substring position', () {
      final result = aggregateSearchResults(
        [
          drama('a:1', 'a', '大唐長安'),
          drama('a:2', 'a', '長安十二時辰'),
          drama('a:3', 'a', '長安'),
          drama('a:4', 'a', '夢回長安城'),
        ],
        query: '長安',
        sourceOrder: const ['a'],
      );
      expect(result.map((d) => d.title), [
        '長安',
        '長安十二時辰',
        '大唐長安',
        '夢回長安城',
      ]);
    });

    test('same title different years stay separate', () {
      final result = aggregateSearchResults(
        [
          drama('a:1', 'a', '射鵰英雄傳', onlineDate: '1983'),
          drama('b:1', 'b', '射鵰英雄傳', onlineDate: '2017'),
        ],
        query: '射鵰英雄傳',
        sourceOrder: const ['a', 'b'],
      );
      expect(result.length, 2);
    });
  });
}
