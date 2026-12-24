// R14-A: ppnix/5lxtv episode counts and poster badges
// (Chen 2026-12-24: ppnix 電視劇外面共1集、詳情集數不穩；
// 5lxtv H動漫畫 3 集顯示 1 集）. Generic shapes only.
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/ui_localization.dart';

import 'fixtures.dart';

class _CoreDetailRepository extends FixtureRepository {
  _CoreDetailRepository(this.result);
  final DramaDetail result;

  @override
  Future<DramaDetail> detail(Drama drama) async => result;
}

Episode _ppnixEpisode(int order, {int infoid = 8945}) => Episode({
  'id': 'ppnix:tv/8945:$order',
  'source': 'ppnix',
  'title': '第$order集',
  'currentEpisode': order,
  'pageUrl': 'https://www.ppnix.com/info/m3u8/$infoid/$order.m3u8',
  'videoUrl': 'https://www.ppnix.com/info/m3u8/$infoid/$order.m3u8',
}, order);

const _ppnixCard = Drama(
  id: 'ppnix:tw/tv/8945.html',
  source: 'ppnix',
  sourceId: 'tw/tv/8945.html',
  title: '範例劇',
);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() async {
    // 簡繁 title normalization uses the app's OpenCC tables.
    await initializeUiLocalization();
  });

  group('ppnix catalog badge', () {
    final config = humanVerificationConfigs['ppnix']!;
    Drama card(String duration) => verificationCardDrama(
      config,
      VerificationCard(
        '範例劇',
        'https://www.ppnix.com/tw/tv/8945.html',
        'https://img.example/a.jpg',
        duration: duration,
      ),
    );

    test('fraction denominator rides duration as 共N集', () {
      // Extraction harvests 「2026 8 / 30」 denominator.
      expect(verificationExtractCardsScript, contains('ppnixTotal'));
      expect(verificationExtractCardsScript, contains('fractionOf'));
      expect(card('共30集').episodes, 30);
      expect(card('共30集').badge, '共30集');
    });

    test('unknown count is 0, never a fabricated 共1集', () {
      expect(card('').episodes, 0);
      expect(card('').badge, '');
      expect(card('2026').episodes, 0);
    });
  });

  group('5lxtv catalog badge', () {
    final config = humanVerificationConfigs['5lxtv']!;

    test('episodes take max of folded and remark count', () {
      final drama = verificationCardDrama(
        config,
        const VerificationCard(
          '範例動漫',
          'https://5lxtv.com/videos/work-1',
          'https://img.example/a.jpg',
          duration: '共3集',
          episodes: [
            VerificationEpisodeRef(
              number: 1,
              title: '範例動漫 第1集',
              url: 'https://5lxtv.com/videos/work-1',
            ),
            VerificationEpisodeRef(
              number: 2,
              title: '範例動漫 第2集',
              url: 'https://5lxtv.com/videos/work-2',
            ),
          ],
        ),
      );
      expect(drama.episodes, 3);
      expect(drama.badge, '共3集');
    });

    test('grouping keeps the series remark and folds 第N話 meta', () {
      // Extraction appends a dateless 第N話 meta as 第N集 for
      // grouping (H動漫畫 shape).
      expect(verificationExtractCardsScript, contains('[話话回]'));
      final grouped = verificationGroupEpisodeCards(const [
        VerificationCard(
          '範例動漫 第1集',
          'https://5lxtv.com/videos/work-1',
          '',
          duration: '共3集',
        ),
        VerificationCard('範例動漫 第2集', 'https://5lxtv.com/videos/work-2', ''),
      ]);
      expect(grouped.length, 1);
      expect(grouped.single.episodes.length, 2);
      expect(grouped.single.duration, '共3集');
      expect(verificationCardDrama(config, grouped.single).episodes, 3);
    });

    test('core id accepts uppercase and longer slugs', () {
      final slug = 'Work-${'Ab1-' * 30}Z9';
      expect(slug.length, greaterThan(81));
      expect(verificationCoreDetailId('5lxtv', 'videos/$slug'), slug);
      expect(verificationCoreDetailId('5lxtv', 'videos/$slug/'), slug);
      expect(verificationCoreDetailId('5lxtv', 'videos/a/b'), isEmpty);
    });
  });

  group('detail core adoption', () {
    test('core wait covers the Go fetch bound', () {
      expect(
        verificationCoreDetailTimeout,
        greaterThanOrEqualTo(const Duration(seconds: 13)),
      );
    });

    test('ppnix adopts the bound subset, title spelling aside', () async {
      final repository = VerificationDetailRepository(
        _CoreDetailRepository(
          DramaDetail(
            const Drama(
              id: 'ppnix:tv/8945',
              source: 'ppnix',
              sourceId: 'tv/8945',
              // 簡體 core title vs 繁體 card title: infoid
              // binding is trusted for adopted episodes.
              title: '范例剧',
              episodes: 3,
            ),
            [
              _ppnixEpisode(1),
              _ppnixEpisode(2),
              _ppnixEpisode(3, infoid: 9999),
            ],
          ),
        ),
      );
      final detail = await repository.detail(_ppnixCard);
      expect(detail.episodes.map((e) => e.number), [1, 2]);
      expect(detail.drama.episodes, 2);
      expect(detail.drama.badge, '共2集');
      expect(repository.adoptedEpisodeCount, 2);
    });

    test('ppnix lone bound episode among unbound is not adopted', () async {
      final repository = VerificationDetailRepository(
        _CoreDetailRepository(
          DramaDetail(
            const Drama(
              id: 'ppnix:tv/8945',
              source: 'ppnix',
              sourceId: 'tv/8945',
              title: '範例劇',
              episodes: 3,
            ),
            [
              _ppnixEpisode(1),
              _ppnixEpisode(2, infoid: 9999),
              _ppnixEpisode(3, infoid: 9999),
            ],
          ),
        ),
      );
      final detail = await repository.detail(_ppnixCard);
      expect(detail.episodes.length, 1);
      expect(repository.adoptedEpisodeCount, 0);
    });

    test('title normalization matches 簡繁 spellings', () {
      expect(verificationTitlesMatch('範例劇', '范例剧'), isTrue);
      expect(verificationTitlesMatch('範例劇', '另一部劇'), isFalse);
      expect(verificationTitlesMatch('', '另一部劇'), isTrue);
    });

    test('5lxtv adopts bound subset without own slug in segment', () async {
      Episode ep(int n, String slug) => Episode({
        'id': '5lxtv:$slug',
        'title': '第$n集',
        'currentEpisode': n,
        'pageUrl': 'https://5lxtv.com/videos/$slug',
      }, n);
      final repository = VerificationDetailRepository(
        _CoreDetailRepository(
          DramaDetail(
            const Drama(
              id: '5lxtv:work-1',
              source: '5lxtv',
              sourceId: 'work-1',
              title: '範例動漫',
              episodes: 3,
            ),
            [ep(2, 'work-2'), ep(3, 'work-3'), ep(3, 'work-3')],
          ),
        ),
      );
      const card = Drama(
        id: '5lxtv:videos/work-1',
        source: '5lxtv',
        sourceId: 'videos/work-1',
        title: '範例動漫',
        episodes: 3,
        badge: '共3集',
      );
      final detail = await repository.detail(card);
      expect(detail.episodes.map((e) => e.number), [2, 3]);
      expect(repository.adoptedEpisodeCount, 2);
    });
  });

  group('catalog badge write-back', () {
    test('adopted count upgrades, never downgrades', () {
      const card = VerificationCard(
        '範例劇',
        'https://www.ppnix.com/tw/tv/8945.html',
        '',
      );
      expect(verificationCardWithEpisodeBadge(card, 30).duration, '共30集');
      const known = VerificationCard(
        '範例劇',
        'https://www.ppnix.com/tw/tv/8945.html',
        '',
        duration: '共30集',
      );
      // Bound subset smaller than the denominator keeps 共30集.
      expect(
        identical(verificationCardWithEpisodeBadge(known, 29), known),
        isTrue,
      );
      expect(
        identical(verificationCardWithEpisodeBadge(card, 1), card),
        isTrue,
      );
    });
  });
}
