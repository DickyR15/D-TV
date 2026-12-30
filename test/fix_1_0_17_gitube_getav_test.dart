import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/human_verification.dart';
import 'package:hgtv/human_verification_browse.dart';

// Chen 2026-12-30: 劇兔 homepage fully loaded with works, but
// the app sat on 驗證頁已載入但讀不到作品 — the card rule
// guessed /detail/<id>.html while gitube works live at
// /title/<id>.html (verified live). GetAV category load also
// stacked poster/stable/capFetch waits into a long blank grid.
void main() {
  group('gitube （劇兔） card shape', () {
    test('/title/<id>.html is a work, listings/nav are not', () {
      expect(
        isVerificationCatalogCard(
          '我們的藍調時光2026',
          'https://gitube.tv/title/490355.html',
          cover: 'https://cdn.example/p.jpg',
        ),
        isTrue,
      );
      expect(
        isVerificationCatalogCard(
          '電視劇',
          'https://gitube.tv/browse/2.html',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard(
          '台劇',
          'https://gitube.tv/filter/14-----------.html',
        ),
        isFalse,
      );
      expect(
        isVerificationCatalogCard('短劇', 'https://gitube.tv/title/1.html'),
        isFalse,
      );
    });

    test('detail template rebuilds the /title/ shape', () {
      final config = humanVerificationConfigs['xykk']!;
      expect(config.detailUrlTemplate, 'https://gitube.tv/title/{id}.html');
    });

    test('categories match Chen screenshot nav order', () {
      final config = humanVerificationConfigs['xykk']!;
      expect(config.categories.map((c) => c.name).toList(), [
        '全部',
        '電視劇',
        '短劇',
        'AI短劇',
        '電影',
        '動漫',
        '綜藝',
        '陸劇',
        '韓劇',
        '美劇',
        '日劇',
        '台劇',
        '港劇',
        '海外劇',
        '紀錄片',
      ]);
      expect(
        config.categories.firstWhere((c) => c.name == '台劇').url,
        'https://gitube.tv/browse/14.html',
      );
    });

    test('site harvest keeps nav categories, drops filter links', () {
      final config = humanVerificationConfigs['xykk']!;
      final site = verificationSiteCategories(config, [
        {'name': '電視劇', 'url': 'https://gitube.tv/browse/2.html'},
        {'name': '電影', 'url': 'https://gitube.tv/browse/1.html'},
        {'name': '陸劇', 'url': 'https://gitube.tv/browse/13.html'},
        {'name': '2026', 'url': 'https://gitube.tv/filter/2-----------2026.html'},
        {'name': '排行榜', 'url': 'https://gitube.tv/rank.html'},
      ]);
      expect(site.map((c) => c.name), containsAll(['全部', '電視劇', '電影', '陸劇', '台劇']));
      expect(site.map((c) => c.name), isNot(contains('2026')));
    });

    test('filter groups carry subcategories', () {
      final groups = verificationGitubeFilterGroups('電視劇');
      expect(groups.map((g) => g.$1), ['類型', '地區', '年份', '排序']);
      final types = groups.first.$2;
      expect(types.map((c) => c.name), containsAll(['陸劇', '韓劇', '港劇']));
      expect(
        types.firstWhere((c) => c.name == '陸劇').url,
        'https://gitube.tv/filter/13-----------.html',
      );
      final sorts = groups.last.$2;
      expect(
        sorts.firstWhere((c) => c.name == '按更新').url,
        'https://gitube.tv/filter/2--time---------.html',
      );
    });

    test('short drama panel matches site screenshot', () {
      final groups = verificationGitubeFilterGroups('短劇');
      expect(groups.map((g) => g.$1), ['類型', '年份', '排序']);
      expect(groups[0].$2.map((c) => c.name), ['全部', '短劇', 'AI短劇']);
      expect(groups[1].$2.first.name, '全部');
      expect(groups[1].$2[1].name, '2027');
      expect(groups[1].$2.last.name, '2013');
      expect(groups[2].$2.map((c) => c.name), ['按更新', '按上架', '週人氣', '總人氣']);
    });
  });

  group('getav wait bounds (speed)', () {
    test('poster wait ends after 2 polls', () {
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 2,
          waits: 1,
        ),
        isTrue,
      );
      expect(
        verificationGetavPosterWait(
          sourceId: 'getav',
          itemCount: 12,
          withCover: 2,
          waits: 2,
        ),
        isFalse,
      );
    });
  });

  test('huaduys poster bytes wait like GetAV (Chen 2026-12-30)', () {
    expect(
      verificationGetavCapFetchWait(
        sourceId: 'huaduys',
        pending: 5,
        waits: 0,
        maxWaits: 2,
      ),
      isTrue,
    );
    expect(
      verificationGetavCapFetchWait(
        sourceId: 'huaduys',
        pending: 5,
        waits: 2,
        maxWaits: 2,
      ),
      isFalse,
    );
    expect(
      verificationGetavCapFetchWait(
        sourceId: 'jable',
        pending: 5,
        waits: 0,
        maxWaits: 2,
      ),
      isFalse,
    );
  });

  test('fast first frame properties (Chen 2026-12-30)', () {
    expect(playbackFastStartProperties['cache-pause-initial'], 'no');
    expect(playbackFastStartProperties['cache-pause-wait'], '0');
    expect(
      int.parse(playbackFastStartProperties['demuxer-lavf-probesize']!),
      lessThan(1048576),
    );
  });
}
