import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/models.dart';
import 'package:hgtv/search_aggregation.dart';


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
