import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

import 'fixtures.dart';

// Chen 2026-12-22 round8-d: (1) GetAV 無碼 whole grid of
// placeholders again; (2) 5lxtv ten episodes of one work as
// ten cards. Generic shapes only.
void main() {
  group('getav uncensored poster chain', () {
    test('next/image relative inner unwraps to its own cover', () {
      // Site-hosted （無碼/FC2 local) covers ride the optimizer
      // as a site-relative inner path; keeping the optimizer
      // address gave every card one shared /_next/image path.
      expect(
        verificationCoverCandidates([
          '/_next/image?url=%2Fcovers%2Ffc2-ppv-411201.jpg&w=640&q=75',
        ], 'https://getav.net/zh-TW/uncensored'),
        ['https://getav.net/covers/fc2-ppv-411201.jpg'],
      );
      expect(
        verificationCoverCandidates([
          'https://getav.net/_next/image?url='
              '%2F%2Fimg.example%2Fcovers%2Fa.jpg&w=640&q=75',
        ], 'https://getav.net/zh-TW/uncensored'),
        ['https://img.example/covers/a.jpg'],
      );
      // Absolute inner keeps unwrapping as before.
      expect(
        verificationCoverCandidates([
          '/_next/image?url=https%3A%2F%2Fstatic.example%2Fimages%2F'
              'cover%2FABC-123_hash.jpg&w=640&q=75',
        ], 'https://getav.net/zh-TW/censored'),
        ['https://static.example/images/cover/ABC-123_hash.jpg'],
      );
    });

    test('comma transform URL is one address, not a srcset', () {
      expect(
        verificationCoverCandidates([
          'https://img.example/w_400,h_600/covers/a.jpg',
        ], 'https://getav.net/zh-TW/uncensored'),
        ['https://img.example/w_400,h_600/covers/a.jpg'],
      );
      // A real srcset still splits into its entries.
      expect(
        verificationCoverCandidates([
          'https://img.example/a-480.jpg 480w, '
              'https://img.example/a-800.jpg 800w',
        ], 'https://getav.net/zh-TW/uncensored'),
        ['https://img.example/a-480.jpg', 'https://img.example/a-800.jpg'],
      );
    });

    test('optimizer addresses bind by inner image, not shared path', () {
      final bound = verificationBindSharedCovers(const [
        VerificationCard(
          '作品A',
          'https://getav.net/zh-TW/videos/fc2-ppv-1',
          'https://getav.net/_next/image?url=%2Fcovers%2Fa.jpg&w=640',
        ),
        VerificationCard(
          '作品B',
          'https://getav.net/zh-TW/videos/fc2-ppv-2',
          'https://getav.net/_next/image?url=%2Fcovers%2Fb.jpg&w=640',
        ),
        // The same inner image claimed by two works is still
        // shared artwork and rejected for both.
        VerificationCard(
          '作品C',
          'https://getav.net/zh-TW/videos/fc2-ppv-3',
          'https://getav.net/_next/image?url=%2Fcovers%2Fad.jpg&w=640',
        ),
        VerificationCard(
          '作品D',
          'https://getav.net/zh-TW/videos/fc2-ppv-4',
          'https://getav.net/_next/image?url=%2Fcovers%2Fad.jpg&w=320',
        ),
      ]);
      expect(bound[0].cover, contains('a.jpg'));
      expect(bound[1].cover, contains('b.jpg'));
      expect(bound[2].cover, isEmpty);
      expect(bound[3].cover, isEmpty);
    });

    test('harvest pairs sibling image fields strictly, never preview', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('altImgs'));
      expect(script, contains('directFieldInSpan'));
      expect(script, contains('altBound'));
      expect(script, contains("lower.includes('preview')"));
      // localImg remains the primary field.
      expect(script, contains(r'"localImg"'));
    });
  });

  group('5lxtv episode shapes', () {
    VerificationCard ep(String title, String id) => VerificationCard(
      title,
      'https://5lxtv.com/videos/$id',
      'https://img.example/$id.jpg',
      duration: '2:06',
    );

    test('title shape variants parse to base and number', () {
      final cases = <String, (String, int)>{
        '《作品甲》第1集': ('作品甲', 1),
        '《作品甲》【第2集】': ('作品甲', 2),
        '《作品甲》第3集【中字】': ('作品甲', 3),
        '《作品甲》第4集：副標題': ('作品甲', 4),
        '《作品甲》第5集 共10集': ('作品甲', 5),
        '《作品甲》第六集': ('作品甲', 6),
        '《作品甲》第十一集': ('作品甲', 11),
        '《作品甲》第０８集': ('作品甲', 8),
        '【短劇】《作品甲》第9集': ('作品甲', 9),
        '作品甲 EP10': ('作品甲', 10),
        '作品甲 E11': ('作品甲', 11),
        '作品甲 Part 12': ('作品甲', 12),
        '《作品甲》13集': ('作品甲', 13),
        '作品甲-14': ('作品甲', 14),
        '作品甲_15': ('作品甲', 15),
        '《作品甲》上集': ('作品甲', 1),
        '《作品甲》中集': ('作品甲', 2),
        '《作品甲》下集': ('作品甲', 3),
        '《作品甲》第2季第1集': ('作品甲第2季', 1),
        '《作品甲第二季》第1集': ('作品甲第2季', 1),
        '作品甲 S02E03': ('作品甲第2季', 3),
      };
      cases.forEach((title, expected) {
        final parsed = verificationEpisodeTitle(title);
        expect(parsed?.base, expected.$1, reason: title);
        expect(parsed?.number, expected.$2, reason: title);
      });
    });

    test('total counts and 番號 shapes are not episodes', () {
      for (final title in [
        '《作品甲》全10集',
        '《作品甲》共10集',
        'ABC-123',
        'FC2-PPV-411201',
        '普通影片標題',
        '第1集',
        '2026年最新作品',
      ]) {
        expect(verificationEpisodeTitle(title), isNull, reason: title);
      }
    });

    test('ten mixed-shape episodes fold into one work card', () async {
      final merged = verificationMergeCards([
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲》【第2集】', 'a2'),
        ep('《作品甲》第三集', 'a3'),
        ep('作品甲 EP04', 'a4'),
        ep('【短劇】《作品甲》第5集【中字】', 'a5'),
        ep('作品甲-06', 'a6'),
        ep('《作品甲》第7集：副標題', 'a7'),
        ep('《作品甲》8集', 'a8'),
        ep('《作品甲》第9集 共10集', 'a9'),
        ep('作品甲 第10話', 'a10'),
        ep('《作品乙》第1集', 'b1'),
      ], sourceId: '5lxtv');
      expect(merged.length, 2);
      final work = merged.first;
      expect(work.title, '作品甲');
      expect(work.episodes.map((e) => e.number), [
        1,
        2,
        3,
        4,
        5,
        6,
        7,
        8,
        9,
        10,
      ]);
      final drama = verificationCardDrama(
        humanVerificationConfigs['5lxtv']!,
        work,
      );
      expect(drama.episodes, 10);
      expect(drama.badge, '共10集');
      final detail = await VerificationDetailRepository(
        FixtureRepository(),
        episodes: work.episodes,
      ).detail(drama);
      expect(detail.episodes.length, 10);
      expect(
        verificationEpisodePageUrl('5lxtv', detail.episodes[6].raw['pageUrl']),
        'https://5lxtv.com/videos/a7',
      );
    });

    test('real meta-episode shape folds (identical heading)', () {
      // Verified live 2026-12-22: search/home/anime cards carry
      // the identical heading per episode （沉淪之血 ×10) with the
      // episode only in the meta line 更新中第 N 集 · date (or
      // 第 N 集 · date, heading ending in a dangling 【). The
      // harvest appends that meta episode to the title; these
      // are the titles Dart then folds.
      final script = verificationExtractCardsScript;
      expect(script, contains(r'第\s*(\d{1,4})\s*集\s*[·・]'));
      expect(script, contains('lxHost'));
      final merged = verificationMergeCards([
        for (var i = 1; i <= 10; i++) ep('沉淪之血 第$i集', 'ai-clzx-$i'),
        ep('孤獨人妻 第1集', 'g1'),
        ep('孤獨人妻 第2集', 'g2'),
      ], sourceId: '5lxtv');
      expect(merged.length, 2);
      expect(merged.first.title, '沉淪之血');
      expect(merged.first.episodes.length, 10);
      final drama = verificationCardDrama(
        humanVerificationConfigs['5lxtv']!,
        merged.first,
      );
      expect(drama.episodes, 10);
      expect(drama.badge, '共10集');
      expect(merged.last.episodes.map((e) => e.number), [1, 2]);
      // A series card badges its site total （沉淪之血 10 集 ▶
      // views, no runtime) as 共N集, never an episode number.
      final series = verificationCardDrama(
        humanVerificationConfigs['5lxtv']!,
        const VerificationCard(
          '沉淪之血',
          'https://5lxtv.com/videos/ai-clzx-01',
          '',
          duration: '共10集',
        ),
      );
      expect(series.badge, '共10集');
      expect(verificationEpisodeTitle('沉淪之血'), isNull);
    });

    test('seasons never fold together across shape variants', () {
      final merged = verificationMergeCards([
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲》第2集', 'a2'),
        ep('《作品甲第二季》第1集', 'b1'),
        ep('作品甲 S02E02', 'b2'),
        ep('《作品甲》第3季第1集', 'c1'),
        ep('《作品甲》第3季第2集', 'c2'),
      ], sourceId: '5lxtv');
      expect(merged.length, 3);
      expect(merged.every((c) => c.episodes.length == 2), isTrue);
    });

    test('duplicate number: re-listing absorbed, variant stays', () {
      final merged = verificationMergeCards([
        ep('《作品甲》第1集', 'a1'),
        ep('《作品甲》第1集', 'x1'),
        ep('《作品甲》第1集【無字】', 'x2'),
        ep('《作品甲》第2集', 'a2'),
      ], sourceId: '5lxtv');
      expect(merged.length, 2);
      expect(merged.first.episodes.map((e) => e.number), [1, 2]);
      expect(merged.last.title, '《作品甲》第1集【無字】');
      expect(merged.last.episodes, isEmpty);
    });

    test('grouped episodes survive poster binding and regroup', () {
      final page1 = verificationBindSharedCovers(
        verificationMergeCards([
          ep('《作品甲》第1集', 'a1'),
          ep('《作品甲》第2集', 'a2'),
        ], sourceId: '5lxtv'),
      );
      expect(page1.single.episodes.map((e) => e.number), [1, 2]);
      final page2 = verificationMergeCards([
        ep('《作品甲》第三集', 'a3'),
        ep('作品甲 EP04', 'a4'),
      ], sourceId: '5lxtv');
      final merged = verificationBindSharedCovers(
        verificationMergeCards([...page1, ...page2], sourceId: '5lxtv'),
      );
      expect(merged.length, 1);
      expect(merged.single.episodes.map((e) => e.number), [1, 2, 3, 4]);
      expect(merged.single.cover, 'https://img.example/a1.jpg');
    });
  });
}
