import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/human_verification.dart';

import 'fixtures.dart';

// Chen 2026-12-22: (1) GetAV 無碼多部看不到圖片；
// (2) 5lxtv 同一部影片多集分卡在分類，應一卡一作品、
// 集數進詳情。Generic shapes only.
void main() {
  group('5lxtv episode grouping', () {
    VerificationCard ep(String title, String id, {String cover = ''}) =>
        VerificationCard(
          title,
          'https://5lxtv.com/videos/$id',
          cover.isEmpty ? 'https://img.example/$id.jpg' : cover,
          duration: '2:06',
        );

    test('same work episodes fold into one card, sorted by number', () {
      final merged = verificationMergeCards([
        ep('《作品甲》第2集', 'a2'),
        ep('《作品乙》第1集', 'b1'),
        ep('《作品甲》第3集', 'a3'),
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲》第7集', 'a7'),
      ], sourceId: '5lxtv');
      expect(merged.length, 2);
      final work = merged.first;
      expect(work.title, '作品甲');
      expect(work.url, 'https://5lxtv.com/videos/a1');
      expect(work.cover, 'https://img.example/a1.jpg');
      expect(work.episodes.map((e) => e.number), [1, 2, 3, 7]);
      expect(work.episodes.map((e) => e.url), [
        'https://5lxtv.com/videos/a1',
        'https://5lxtv.com/videos/a2',
        'https://5lxtv.com/videos/a3',
        'https://5lxtv.com/videos/a7',
      ]);
      // The lone episode of another work stays its own card.
      expect(merged.last.title, '《作品乙》第1集');
      expect(merged.last.episodes, isEmpty);
    });

    test('grouped card drama badges episode count, not runtime', () {
      final merged = verificationMergeCards([
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲》第2集', 'a2'),
      ], sourceId: '5lxtv');
      final drama = verificationCardDrama(
        humanVerificationConfigs['5lxtv']!,
        merged.single,
      );
      expect(drama.title, '作品甲');
      expect(drama.episodes, 2);
      expect(drama.badge, '共2集');
      expect(drama.sourceId, 'videos/a1');
    });

    test('different seasons and works never fold together', () {
      final merged = verificationMergeCards([
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲第二季》第1集', 'a2'),
        ep('《作品甲》第2集', 'a3'),
        ep('《作品甲第二季》第2集', 'a4'),
      ], sourceId: '5lxtv');
      expect(merged.length, 2);
      expect(merged.map((c) => c.title), ['作品甲', '作品甲第2季']);
      expect(merged.every((c) => c.episodes.length == 2), isTrue);
    });

    test('repeated episode number folds first, absorbs re-listing', () {
      // Round8-d: refusing the whole group over one duplicate
      // left every episode ungrouped on Chen's device. The
      // first listing of each number folds into the work; an
      // identical re-listing is absorbed.
      final merged = verificationMergeCards([
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲》第1集', 'x1'),
        ep('《作品甲》第2集', 'a2'),
      ], sourceId: '5lxtv');
      expect(merged.length, 1);
      expect(merged.single.episodes.map((e) => e.number), [1, 2]);
      expect(merged.single.episodes.first.url, 'https://5lxtv.com/videos/a1');
    });

    test('non-episode cards and other sources are untouched', () {
      final cards = [
        ep('普通影片標題', 'a1'),
        ep('《作品甲》第1集', 'a2'),
        ep('《作品甲》第2集', 'a3'),
      ];
      final lx = verificationMergeCards(cards, sourceId: '5lxtv');
      expect(lx.length, 2);
      expect(lx.first.title, '普通影片標題');
      final other = verificationMergeCards(cards, sourceId: 'getav');
      expect(other.length, 3);
    });

    test('later page episodes join the grouped work', () {
      final page1 = verificationMergeCards([
        ep('《作品甲》第2集', 'a2'),
        ep('《作品甲》第3集', 'a3'),
      ], sourceId: '5lxtv');
      final page2 = verificationMergeCards([
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲》第4集', 'a4'),
      ], sourceId: '5lxtv');
      // New episodes of a shown work count as new, or the
      // page reads as a duplicate and pagination stops.
      expect(verificationNewCardCount(page1, page2), 2);
      final merged = verificationMergeCards([
        ...page1,
        ...page2,
      ], sourceId: '5lxtv');
      expect(merged.length, 1);
      expect(merged.single.episodes.map((e) => e.number), [1, 2, 3, 4]);
      expect(merged.single.url, 'https://5lxtv.com/videos/a1');
    });

    test('episode title shapes parse, plain titles do not', () {
      expect(verificationEpisodeTitle('《作品甲》第12集')?.number, 12);
      expect(verificationEpisodeTitle('《作品甲》 第 3 話')?.base, '作品甲');
      expect(verificationEpisodeTitle('作品甲 EP02')?.number, 2);
      expect(verificationEpisodeTitle('普通影片標題'), isNull);
      expect(verificationEpisodeTitle('第1集'), isNull);
    });

    test('detail lists grouped episodes with their own pages', () async {
      final merged = verificationMergeCards([
        ep('《作品甲》第2集', 'a2'),
        ep('《作品甲》第1集', 'a1'),
      ], sourceId: '5lxtv');
      final card = merged.single;
      final drama = verificationCardDrama(
        humanVerificationConfigs['5lxtv']!,
        card,
      );
      final repository = VerificationDetailRepository(
        FixtureRepository(),
        episodes: card.episodes,
      );
      final detail = await repository.detail(drama);
      expect(detail.episodes.map((e) => e.number), [1, 2]);
      expect(detail.episodes.map((e) => e.title), ['第1集', '第2集']);
      expect(
        verificationEpisodePageUrl(
          '5lxtv',
          detail.episodes.last.raw['pageUrl'],
        ),
        'https://5lxtv.com/videos/a2',
      );
      // Foreign or non-episode addresses never become a play page.
      expect(
        verificationEpisodePageUrl('5lxtv', 'https://example.com/videos/a2'),
        isEmpty,
      );
      expect(
        verificationEpisodePageUrl('5lxtv', 'https://5lxtv.com/uncensored'),
        isEmpty,
      );
      expect(
        verificationEpisodePageUrl('getav', 'https://5lxtv.com/videos/a2'),
        isEmpty,
      );
    });
  });

  group('getav uncensored poster pairing shapes', () {
    final script = verificationExtractCardsScript;

    test('RSC fragments stitch before pairing', () {
      expect(script, contains('__next_f'));
      expect(script, contains('JSON.parse(pm[1])'));
      expect(script, contains('stitched: stitched ? 1 : 0'));
      // stitched is read by posterDiag after the GetAV block:
      // a block-scoped const there threw ReferenceError on
      // every extraction, collapsing diag to {error} and
      // hiding capFetchPending (Chen log 2027-01-01).
      expect(script, contains('let stitched = false;'));
      expect(script, isNot(contains('const stitched =')));
    });

    test('enclosing object is brace-matched, not first-close', () {
      expect(script, contains('enclosingSpan'));
      expect(script, contains('matchClose'));
      expect(script, isNot(contains("text.indexOf('}', img.pos)")));
    });

    test('nested ids do not veto the direct id, ambiguity refuses', () {
      expect(script, contains('found.direct.size === 1'));
      expect(script, contains('ambiguous++'));
      expect(script, contains('ambig: ambiguous'));
      // Fallback crossing counts only another work's id.
      expect(script, contains('other.slug !== id.slug'));
    });

    test('slug variants and relative covers resolve', () {
      expect(script, contains('decodeURIComponent'));
      expect(script, contains(r'replace(/[-_.+\s]/g'));
      expect(
        script,
        contains("cover.indexOf('/') === 0 ? cover : '/' + cover"),
      );
    });
  });
}
