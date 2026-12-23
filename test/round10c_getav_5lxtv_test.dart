import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen iOS 2026-12-23: GetAV 無碼海報依舊看不到；5lxtv
// 合卡依舊分卡. Generic shapes only, no work identifiers.
void main() {
  group('getav poster identity and capture', () {
    test('query-named covers separate under any parameter name', () {
      final bound = verificationBindSharedCovers(const [
        VerificationCard(
          '作品A',
          'https://getav.net/zh-TW/videos/aaa-111',
          'https://getav.net/cover?f=alpha',
        ),
        VerificationCard(
          '作品B',
          'https://getav.net/zh-TW/videos/bbb-222',
          'https://getav.net/cover?f=beta',
        ),
        VerificationCard(
          '作品C',
          'https://getav.net/zh-TW/videos/ccc-333',
          'https://getav.net/cover?name=gamma&w=320',
        ),
        VerificationCard(
          '作品D',
          'https://getav.net/zh-TW/videos/ddd-444',
          'https://getav.net/cover?name=delta&w=640',
        ),
        // Same named image, signed/sized variants: still one
        // shared creative, rejected for both.
        VerificationCard(
          '作品E',
          'https://getav.net/zh-TW/videos/eee-555',
          'https://img.example/ad.jpg?token=one&w=320',
        ),
        VerificationCard(
          '作品F',
          'https://getav.net/zh-TW/videos/fff-666',
          'https://img.example/ad.jpg?token=two&w=640',
        ),
      ]);
      expect(bound[0].cover, contains('f=alpha'));
      expect(bound[1].cover, contains('f=beta'));
      expect(bound[2].cover, contains('name=gamma'));
      expect(bound[3].cover, contains('name=delta'));
      expect(bound[4].cover, isEmpty);
      expect(bound[5].cover, isEmpty);
    });

    test('captured poster bytes bind per work, shared capture drops', () {
      final dataA = '/9j/${'A' * 2000}';
      final dataShared = '/9j/${'B' * 2000}';
      expect(verificationValidCoverData(dataA), isTrue);
      expect(verificationValidCoverData('not-base64!!'), isFalse);
      expect(verificationValidCoverData('/9j/short'), isFalse);
      final bound = verificationBindSharedCovers([
        VerificationCard(
          '作品A',
          'https://getav.net/zh-TW/videos/aaa-111',
          'https://getav.net/cover?f=alpha',
          coverData: dataA,
        ),
        VerificationCard(
          '作品B',
          'https://getav.net/zh-TW/videos/bbb-222',
          'https://getav.net/cover?f=beta',
          coverData: dataShared,
        ),
        VerificationCard(
          '作品C',
          'https://getav.net/zh-TW/videos/ccc-333',
          'https://getav.net/cover?f=gamma',
          coverData: dataShared,
        ),
        // Primary rejected as shared: its capture depicts
        // that shared image and must drop with it.
        VerificationCard(
          '作品D',
          'https://getav.net/zh-TW/videos/ddd-444',
          'https://img.example/ad.jpg',
          coverData: '/9j/${'C' * 2000}',
        ),
        const VerificationCard(
          '作品E',
          'https://getav.net/zh-TW/videos/eee-555',
          'https://img.example/ad.jpg',
        ),
      ]);
      expect(bound[0].coverData, dataA);
      expect(bound[1].coverData, isEmpty);
      expect(bound[2].coverData, isEmpty);
      expect(bound[3].cover, isEmpty);
      expect(bound[3].coverData, isEmpty);
      // The capture rides onto the tile drama, unserialized.
      final drama = verificationCardDrama(
        humanVerificationConfigs['getav']!,
        bound[0],
      );
      expect(drama.coverData, dataA);
      expect(drama.toJson().containsKey('coverData'), isFalse);
    });

    test('extraction captures own rendered poster, strict alt pairing', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('ownImgByUrl'));
      expect(script, contains("canvas.toDataURL('image/jpeg'"));
      expect(script, contains('card.coverData = data'));
      expect(script, contains('captured: captured'));
      // Extensionless site-hosted alt covers reach pairing.
      expect(script, isNot(contains(r'/\.(jpe?g|png|webp|avif|gif)')));
    });
  });

  group('5lxtv episode grouping', () {
    VerificationCard ep(String title, String slug) => VerificationCard(
      title,
      'https://5lxtv.com/videos/$slug',
      'https://img.example/$slug.jpg',
    );

    test('identical heading folds by series slug stem, no meta needed', () {
      final merged = verificationMergeCards([
        ep('作品甲', 'series-a-01'),
        ep('作品甲', 'series-a-02'),
        ep('作品甲', 'series-a-03'),
        // Same heading, different series stem: distinct work.
        ep('作品甲', 'series-b-01'),
        // 番號-shaped neighbours with different titles: no fold.
        ep('作品乙', 'abc-123'),
        ep('作品丙', 'abc-124'),
      ], sourceId: '5lxtv');
      expect(merged.length, 4);
      expect(merged.first.title, '作品甲');
      expect(merged.first.episodes.map((e) => e.number), [1, 2, 3]);
      expect(merged.first.episodes.last.title, '作品甲 第3集');
    });

    test('series badge card folds with its episode cards', () {
      final merged = verificationMergeCards([
        const VerificationCard(
          '作品甲',
          'https://5lxtv.com/videos/series-a-01',
          '',
          duration: '共3集',
        ),
        ep('作品甲 第2集', 'series-a-02'),
        ep('作品甲 第3集', 'series-a-03'),
      ], sourceId: '5lxtv');
      expect(merged.length, 1);
      expect(merged.single.episodes.map((e) => e.number), [1, 2, 3]);
    });

    test('episode-marked duplicate title beats markerless heading', () {
      final merged = verificationMergeCards([
        ep('作品甲', 'series-a-01'),
        ep('作品甲 第1集', 'series-a-01'),
        ep('作品甲', 'series-a-02'),
        ep('作品甲 第2集', 'series-a-02'),
      ], sourceId: '5lxtv');
      expect(merged.length, 1);
      expect(merged.single.episodes.map((e) => e.number), [1, 2]);
    });

    test('meta variants harvest, total marker never appends', () {
      final script = verificationExtractCardsScript;
      expect(script, contains('更新中'));
      expect(script, contains('episodeMarked'));
      expect(script, contains('更新至|更新到|共|全'));
    });
  });
}
