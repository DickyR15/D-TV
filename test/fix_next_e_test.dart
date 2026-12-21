import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

void main() {
  group('fix-next-e huaduys feifeicms shapes', () {
    final huaduys = humanVerificationConfigs['huaduys']!;

    test('seed is the verified .org family with real category shapes', () {
      expect(huaduys.url, 'https://www.huaduys.org/');
      expect(huaduys.categories.map((c) => c.url).toList(), [
        'https://www.huaduys.org/vodshow/zhongwenzimu-----------.html',
        'https://www.huaduys.org/vodshow/wuzimu-----------.html',
        'https://www.huaduys.org/vodshow/guochan-----------.html',
        'https://www.huaduys.org/vodshow/dongman-----------.html',
        'https://www.huaduys.org/vodshow/oumei-----------.html',
      ]);
      expect(
        huaduys.detailUrl('1820'),
        'https://www.huaduys.org/voddetail1820.html',
      );
      // Mirrors stay source URLs for saved cards.
      expect(
        verificationIsSourceUrl(
          huaduys,
          'https://skbf.huaduys.vip/voddetail1820.html',
        ),
        isTrue,
      );
      expect(
        verificationIsSourceUrl(
          huaduys,
          'https://rb.huaduys.org/voddetail1820.html',
        ),
        isTrue,
      );
    });

    test('voddetail<id>.html is a work, vodshow/vodtype are not', () {
      expect(
        isVerificationCatalogCard(
          '某部作品標題',
          'https://www.huaduys.org/voddetail1820.html',
          cover: 'https://img.example/p.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '中字無碼',
          'https://www.huaduys.org/vodshow/zhongziwuma-----------.html',
          cover: 'https://img.example/p.jpg',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '中文字幕',
          'https://www.huaduys.org/vodtype/zhongwenzimu.html',
          cover: 'https://img.example/p.jpg',
        ),
        isFalse,
      );
      expect(
        verificationCardSourceId(
          huaduys,
          'https://www.huaduys.org/voddetail1820.html',
        ),
        '1820',
      );
    });

    test('vodshow dash-field pagination', () {
      expect(
        verificationNextPageUrl(
          huaduys,
          'https://www.huaduys.org/vodshow/zhongziwuma-----------.html',
          2,
        ),
        'https://www.huaduys.org/vodshow/zhongziwuma--------2---.html',
      );
      // Category page pages through its vodshow listing.
      expect(
        verificationNextPageUrl(
          huaduys,
          'https://www.huaduys.org/vodtype/zhongwenzimu.html',
          2,
        ),
        'https://www.huaduys.org/vodshow/zhongwenzimu--------2---.html',
      );
      expect(
        verificationListingPageNumber(
          'https://www.huaduys.org/vodshow/zhongziwuma--------3---.html',
        ),
        3,
      );
      expect(
        verificationListingPageNumber(
          'https://www.huaduys.org/vodshow/zhongziwuma-----------.html',
        ),
        isNull,
      );
      // vodtype page and its vodshow pages are one listing;
      // a subcategory or letter filter is a different one.
      expect(
        verificationSameListing(
          'https://www.huaduys.org/vodshow/zhongwenzimu--------2---.html',
          'https://www.huaduys.org/vodtype/zhongwenzimu.html',
        ),
        isTrue,
      );
      expect(
        verificationSameListing(
          'https://www.huaduys.org/vodshow/zhongziwuma--------2---.html',
          'https://www.huaduys.org/vodtype/zhongwenzimu.html',
        ),
        isFalse,
      );
      expect(
        verificationSameListing(
          'https://www.huaduys.org/vodshow/zhongziwuma-----A------.html',
          'https://www.huaduys.org/vodshow/zhongziwuma-----------.html',
        ),
        isFalse,
      );
    });

    test('subcategory + letter filter groups from vodshow links', () {
      final groups = verificationHuaduysFilterGroups(
        huaduys,
        [
          {
            'name': '中字无码',
            'url':
                'https://www.huaduys.org/vodshow/zhongziwuma-----------.html',
          },
          {
            'name': '中字有码',
            'url':
                'https://www.huaduys.org/vodshow/zhongziyouma-----------.html',
          },
        ],
        selectedCategory: '中文字幕',
        selectedCategoryUrl:
            'https://www.huaduys.org/vodtype/zhongwenzimu.html',
      );
      final type = groups.firstWhere((g) => g.$1 == '按類型');
      expect(type.$2.map((c) => c.name).toList(), ['全部', '中字無碼', '中字有碼']);
      final letters = groups.firstWhere((g) => g.$1 == '按字母');
      expect(
        letters.$2.firstWhere((c) => c.name == 'A').url,
        'https://www.huaduys.org/vodshow/zhongwenzimu-----A------.html',
      );
    });
  });

  group('fix-next-e GetAV', () {
    test('字幕/4K seeds use reference listing slugs, not landing', () {
      final getav = humanVerificationConfigs['getav']!;
      final byName = {for (final c in getav.categories) c.name: c.url};
      expect(byName['字幕'], 'https://getav.net/zh-TW/subtitle');
      expect(byName['4K'], 'https://getav.net/zh-TW/4k');
    });

    test('videoSources preference never takes preview', () {
      final payload = {
        'previewVideoUrl': 'https://cdn.example/preview.mp4',
        'videoSources': [
          {'type': 'uc-u_1080p', 'url': 'https://cdn.example/uc.txt'},
          {'type': 'raw_720p', 'url': 'https://cdn.example/720.txt'},
          {'type': 'raw_1080p', 'url': 'https://cdn.example/1080.txt'},
          {'type': 'raw_4k', 'url': 'https://cdn.example/4k.txt'},
        ],
      };
      expect(
        verificationGetavPreferredStream(payload),
        'https://cdn.example/1080.txt',
      );
      // Preview-only payload: formal failure, never the trailer.
      expect(
        verificationGetavPreferredStream({
          'previewVideoUrl': 'https://cdn.example/preview.mp4',
        }),
        '',
      );
      // deliveries shape (other reference) also resolves.
      expect(
        verificationGetavPreferredStream({
          'deliveries': [
            {'type': 'raw_480p', 'url': 'https://cdn.example/480.txt'},
          ],
        }),
        'https://cdn.example/480.txt',
      );
    });

    test('getav-api capture is identity-bound, preview stays held', () {
      expect(
        verificationWeakCaptureHeld(
          sourceId: 'getav',
          bound: true,
          lineCount: 0,
        ),
        isFalse,
      );
      expect(
        verificationGuardAccepts(
          kind: 'stream',
          origin: 'getav-api',
          sourceId: 'getav',
          pageHost: 'getav.net',
          pagePath: '/zh-TW/videos/abc-123',
          stage: 'detail',
          detailUrl: 'https://getav.net/zh-TW/videos/abc-123',
          embedHost: '',
          messageGeneration: 1,
          resolveGeneration: 1,
          streamUrl: 'https://cdn.example/1080.txt',
          requestHost: 'getav.net',
          capturedAtMs: 3000,
          playStartedAtMs: 1000,
          detailNavCompletedAtMs: 2000,
          sourceHost: 'getav.net',
        ),
        isTrue,
      );
    });

    test('guard + harvest scripts carry api/localImg paths', () {
      final guard = verificationGuardScript(humanVerificationConfigs['getav']!);
      expect(guard, contains('/api/movies/'));
      expect(guard, contains('previewVideoUrl'));
      expect(guard, contains('getav-api'));
    });
  });

  group('fix-next-e xo async pager', () {
    test('in-page script carries KVS get_block path for target page', () {
      final script = verificationInPageLoadMoreScript(3, 1);
      expect(script, contains('mode=async&format=json&function=get_block'));
      expect(script, contains('from=3'));
      expect(script, contains('list_videos_latest_videos_list'));
      expect(script, contains('clicked-async'));
    });
  });
}
