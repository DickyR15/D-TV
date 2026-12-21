import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/human_verification_browse.dart';
import 'package:hgtv/supjav_verification.dart';

// Chen #2979: huaduys 動漫作品很多但沒顯示完全. Live .org audit
// 2026-12-22: /vodtype/<slug>.html is a section page (latest 40
// per subcategory, no pager; 動漫 120 cards), the aggregated
// catalog is /vodshow/<slug>-----------.html at 40/page
// （中文字幕 506 pages, 無字幕 31, 國產 164, 動漫 62 = 中字裡番 33
// + 3D動漫 23 + AI短劇 6, 歐美 39), and responses frequently
// truncate mid-page (27-35 of 40 works, pager cut off).
void main() {
  final huaduys = humanVerificationConfigs['huaduys']!;

  group('huaduys aggregate listing', () {
    test('five chips seed the vodshow aggregate in site order', () {
      expect(huaduys.categories.map((c) => c.name).toList(), [
        '中文字幕',
        '無字幕',
        '國產',
        '動漫',
        '歐美',
      ]);
      expect(huaduys.categories.map((c) => c.url).toList(), [
        'https://www.huaduys.org/vodshow/zhongwenzimu-----------.html',
        'https://www.huaduys.org/vodshow/wuzimu-----------.html',
        'https://www.huaduys.org/vodshow/guochan-----------.html',
        'https://www.huaduys.org/vodshow/dongman-----------.html',
        'https://www.huaduys.org/vodshow/oumei-----------.html',
      ]);
    });

    test('vodtype section page normalizes to the aggregate', () {
      expect(
        verificationHuaduysListingUrl(
          'https://www.huaduys.org/vodtype/dongman.html',
        ),
        'https://www.huaduys.org/vodshow/dongman-----------.html',
      );
      // Mirror hosts keep their host; subcategory and letter
      // listings pass through; other sites are untouched.
      expect(
        verificationHuaduysListingUrl(
          'https://rb.huaduys.org/vodtype/guochan.html',
        ),
        'https://rb.huaduys.org/vodshow/guochan-----------.html',
      );
      expect(
        verificationHuaduysListingUrl(
          'https://www.huaduys.org/vodshow/zhongzilifan-----------.html',
        ),
        'https://www.huaduys.org/vodshow/zhongzilifan-----------.html',
      );
      expect(
        verificationHuaduysListingUrl(
          'https://www.huaduys.org/vodshow/dongman-----A------.html',
        ),
        'https://www.huaduys.org/vodshow/dongman-----A------.html',
      );
      expect(
        verificationHuaduysListingUrl('https://example.com/vodtype/x.html'),
        'https://example.com/vodtype/x.html',
      );
    });

    test('harvested vodtype chips load the aggregate, 動漫 displays', () {
      final site = verificationSiteCategories(huaduys, [
        {
          'name': '中文字幕',
          'url': 'https://www.huaduys.org/vodtype/zhongwenzimu.html',
        },
        {'name': '无字幕', 'url': 'https://www.huaduys.org/vodtype/wuzimu.html'},
        {'name': '国产', 'url': 'https://www.huaduys.org/vodtype/guochan.html'},
        {'name': '动漫', 'url': 'https://www.huaduys.org/vodtype/dongman.html'},
        {'name': '欧美', 'url': 'https://www.huaduys.org/vodtype/oumei.html'},
      ]);
      expect(site.map((c) => c.name).toList(), [
        '中文字幕',
        '無字幕',
        '國產',
        '動漫',
        '歐美',
      ]);
      expect(
        site.every((c) => c.url.contains('/vodshow/')),
        isTrue,
        reason: site.map((c) => c.url).join(','),
      );
    });

    test('動漫 filter: 全部 aggregates, subcategories in panel order', () {
      final groups = verificationHuaduysFilterGroups(
        huaduys,
        [
          {
            'name': '中字里番',
            'url':
                'https://www.huaduys.org/vodshow/zhongzilifan-----------.html',
          },
          {
            'name': '3D动漫',
            'url': 'https://www.huaduys.org/vodshow/3Ddongman-----------.html',
          },
          {
            'name': 'AI短剧',
            'url': 'https://www.huaduys.org/vodshow/AIduanju-----------.html',
          },
        ],
        selectedCategory: '動漫',
        selectedCategoryUrl: 'https://www.huaduys.org/vodtype/dongman.html',
      );
      final type = groups.firstWhere((g) => g.$1 == '按類型');
      expect(type.$2.map((c) => c.name).toList(), [
        '全部',
        '中字裡番',
        '3D動漫',
        'AI短劇',
      ]);
      expect(
        type.$2.first.url,
        'https://www.huaduys.org/vodshow/dongman-----------.html',
      );
    });
  });

  group('huaduys pagination completeness', () {
    test('next page moves only dash field 9, filter fields survive', () {
      expect(
        verificationNextPageUrl(
          huaduys,
          'https://www.huaduys.org/vodshow/dongman-----------.html',
          2,
        ),
        'https://www.huaduys.org/vodshow/dongman--------2---.html',
      );
      // Letter-filtered listing must not page into the
      // unfiltered aggregate.
      expect(
        verificationNextPageUrl(
          huaduys,
          'https://www.huaduys.org/vodshow/dongman-----A------.html',
          2,
        ),
        'https://www.huaduys.org/vodshow/dongman-----A---2---.html',
      );
      expect(
        verificationNextPageUrl(
          huaduys,
          'https://www.huaduys.org/vodshow/zhongzilifan--------33---.html',
          34,
        ),
        'https://www.huaduys.org/vodshow/zhongzilifan--------34---.html',
      );
    });

    test('candidates are only the site link and dash derivation', () {
      final candidates = verificationNextPageCandidates(
        huaduys,
        'https://www.huaduys.org/vodshow/dongman-----------.html',
        2,
      );
      expect(candidates, [
        'https://www.huaduys.org/vodshow/dongman--------2---.html',
      ]);
    });

    test('sparse page never ends the catalog on card count', () {
      expect(verificationHasMore(huaduys, 3, ''), isTrue);
      expect(verificationHasMore(huaduys, 27, ''), isTrue);
      expect(verificationHasMore(huaduys, 0, ''), isFalse);
    });

    test('page cap covers the 506-page 中文字幕 aggregate', () {
      expect(verificationCatalogPageCap(huaduys), greaterThan(506));
      expect(
        verificationCatalogPageCap(humanVerificationConfigs['jable']!),
        200,
      );
    });

    test('mirror-host duplicates are not distinct new cards', () {
      const shown = [
        VerificationCard(
          '作品甲',
          'https://www.huaduys.org/voddetail101.html',
          '',
        ),
        VerificationCard(
          '作品乙',
          'https://www.huaduys.org/voddetail102.html',
          '',
        ),
      ];
      const mirrored = [
        VerificationCard(
          '作品甲',
          'https://skbf.huaduys.vip/voddetail101.html',
          '',
        ),
        VerificationCard('作品乙', 'https://rb.huaduys.org/voddetail102.html', ''),
        VerificationCard(
          '作品丙',
          'https://skbf.huaduys.vip/voddetail103.html',
          '',
        ),
      ];
      expect(verificationNewCardCount(shown, mirrored), 1);
      expect(verificationMergeCards([...shown, ...mirrored]).length, 3);
    });
  });

  group('huaduys short response', () {
    const aggregate = 'https://www.huaduys.org/vodshow/dongman-----------.html';

    test('truncated aggregate page is short, not finished', () {
      // Live shape: 27 of 40 works, pager cut off, no next.
      expect(
        verificationHuaduysShortPage(
          url: aggregate,
          itemCount: 27,
          nextUrl: '',
          pagerExhausted: false,
        ),
        isTrue,
      );
      expect(
        verificationHuaduysShortPage(
          url: 'https://www.huaduys.org/vodshow/dongman--------2---.html',
          itemCount: 35,
          nextUrl: '',
          pagerExhausted: false,
        ),
        isTrue,
      );
    });

    test('full page and genuine last page are not short', () {
      expect(
        verificationHuaduysShortPage(
          url: aggregate,
          itemCount: 40,
          nextUrl: 'https://www.huaduys.org/vodshow/dongman--------2---.html',
          pagerExhausted: false,
        ),
        isFalse,
      );
      // 動漫 last page: 5 works with the pager showing no
      // page past 62 (live 2026-12-22).
      expect(
        verificationHuaduysShortPage(
          url: 'https://www.huaduys.org/vodshow/dongman--------62---.html',
          itemCount: 5,
          nextUrl: '',
          pagerExhausted: true,
        ),
        isFalse,
      );
    });

    test('letter listing: small catalog ok, short with next is not', () {
      const letter = 'https://www.huaduys.org/vodshow/dongman-----A------.html';
      expect(
        verificationHuaduysShortPage(
          url: letter,
          itemCount: 12,
          nextUrl: '',
          pagerExhausted: false,
        ),
        isFalse,
      );
      expect(
        verificationHuaduysShortPage(
          url: letter,
          itemCount: 12,
          nextUrl: 'https://www.huaduys.org/vodshow/dongman-----A---2---.html',
          pagerExhausted: false,
        ),
        isTrue,
      );
    });
  });
}
